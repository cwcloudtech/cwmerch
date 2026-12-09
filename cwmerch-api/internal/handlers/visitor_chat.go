package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/assistant"
	"cwmerch-api/internal/clientip"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/woo"
)

// The storefront chatbot: an option (off by default) that lets visitors ask
// the shop's assistant about the catalogue. It is answered with the first AI
// subscription an administrator owns, under the visitor skill, with a single
// read-only tool limited to the public shop endpoints, and rate limited per IP
// (shop managers and administrators aren't limited) because every prompt is
// paid in tokens by the shop.

const (
	visitorChatSetting    = "visitorChat"
	toolShopAPIName       = "cwmerch_shop_api"
	visitorMaxHistory     = 10
	visitorMaxMessageLen  = 1000
	visitorMaxToolRounds  = 3
	visitorDefaultTokens  = 800
	codeVisitorChatOff    = "errors.visitorChatDisabled"
	codeVisitorChatLimit  = "errors.visitorChatRateLimited"
	codeVisitorChatNoSub  = "errors.visitorChatNoSubscription"
	codeVisitorChatTooBig = "errors.visitorChatTooLong"
)

// VisitorChatSettings is the option as the back office edits it.
type VisitorChatSettings struct {
	Enabled bool   `json:"enabled"`
	Title   string `json:"title"`
	Welcome string `json:"welcome"`
}

// visitorLimiter allows max prompts per window per key (an IP address).
type visitorLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
	sweep  time.Time
}

func newVisitorLimiter(max int, window time.Duration) *visitorLimiter {
	if max < 1 {
		max = 1
	}
	if window <= 0 {
		window = 10 * time.Minute
	}
	return &visitorLimiter{max: max, window: window, hits: map[string][]time.Time{}}
}

// allow records a prompt for key when allowed, else answers how long to wait.
func (l *visitorLimiter) allow(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.sweep) > l.window {
		for k, ts := range l.hits {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= l.window {
				delete(l.hits, k)
			}
		}
		l.sweep = now
	}
	recent := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.max {
		l.hits[key] = recent
		return false, l.window - now.Sub(recent[0])
	}
	l.hits[key] = append(recent, now)
	return true, 0
}

// WithVisitorChat sets the visitor chatbot's rate limit (prompts per window per IP).
func (h *AIHandler) WithVisitorChat(maxPrompts int, window time.Duration) *AIHandler {
	h.visitorLimit = newVisitorLimiter(maxPrompts, window)
	return h
}

func (h *AIHandler) visitorSettings(ctx context.Context) VisitorChatSettings {
	var s VisitorChatSettings
	_, _, _ = h.woo.Setting(ctx, visitorChatSetting, &s)
	return s
}

// visitorConnection is the subscription visitors' prompts are spent on: the
// first one (in its owner's order) owned by a shop manager or an administrator.
func (h *AIHandler) visitorConnection(ctx context.Context) (models.AIConnection, bool) {
	all, err := h.connections.All(ctx)
	if err != nil {
		return models.AIConnection{}, false
	}
	roles := map[string]bool{}
	for _, c := range all {
		ok, seen := roles[c.OwnerID]
		if !seen {
			if u, err := h.users.FindByID(ctx, c.OwnerID); err == nil {
				ok = models.CanManageShop(u.Role)
			}
			roles[c.OwnerID] = ok
		}
		if ok && c.Configured() {
			return c, true
		}
	}
	return models.AIConnection{}, false
}

// visitorAllow counts a visitor's prompt in the database (one limit for every
// instance), else in this process when the database can't be used.
func (h *AIHandler) visitorAllow(ctx context.Context, key string) (bool, time.Duration) {
	l := h.limiter()
	if h.Infra != nil {
		if allowed, handled, wait := h.Infra.Allow(ctx, "visitor-chat:"+key, l.max, l.window); handled {
			return allowed, wait
		}
	}
	return l.allow(key, time.Now())
}

func (h *AIHandler) limiter() *visitorLimiter {
	if h.visitorLimit == nil {
		h.visitorLimit = newVisitorLimiter(1, 10*time.Minute)
	}
	return h.visitorLimit
}

type visitorChatAdmin struct {
	VisitorChatSettings
	// Subscription is the one visitors' prompts are spent on (empty: none yet).
	Subscription *visitorSubscription `json:"subscription,omitempty"`
	MaxPrompts   int                  `json:"maxPrompts"`
	WindowSecs   int                  `json:"windowSeconds"`
}

type visitorSubscription struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (h *AIHandler) visitorAdminView(ctx context.Context) visitorChatAdmin {
	l := h.limiter()
	out := visitorChatAdmin{VisitorChatSettings: h.visitorSettings(ctx), MaxPrompts: l.max, WindowSecs: int(l.window.Seconds())}
	if c, ok := h.visitorConnection(ctx); ok {
		out.Subscription = &visitorSubscription{Name: c.Name, Provider: c.Provider, Model: c.Model}
	}
	return out
}

// VisitorChatAdmin is GET /v1/admin/ai/visitor-chat.
func (h *AIHandler) VisitorChatAdmin(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.visitorAdminView(r.Context()))
}

// SaveVisitorChat is PUT /v1/admin/ai/visitor-chat {enabled, title, welcome}.
func (h *AIHandler) SaveVisitorChat(w http.ResponseWriter, r *http.Request) {
	var p VisitorChatSettings
	if !decodeAIBody(w, r, &p) {
		return
	}
	p.Title = truncateText(strings.TrimSpace(p.Title), 80)
	p.Welcome = truncateText(strings.TrimSpace(p.Welcome), 500)
	if p.Enabled {
		if _, ok := h.visitorConnection(r.Context()); !ok {
			writeError(w, http.StatusPreconditionRequired, "Add an AI subscription (owned by an administrator) first", codeVisitorChatNoSub)
			return
		}
	}
	userID, _ := middleware.UserIDFromContext(r.Context())
	if err := h.woo.SaveSetting(r.Context(), visitorChatSetting, p, parseUintID(userID)); err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, visitorChatSetting, map[string]any{"enabled": p.Enabled})
	writeJSON(w, http.StatusOK, h.visitorAdminView(r.Context()))
}

// VisitorChatConfig is GET /v1/shop/chat: whether the chatbot is on, and its texts.
func (h *AIHandler) VisitorChatConfig(w http.ResponseWriter, r *http.Request) {
	s := h.visitorSettings(r.Context())
	if !s.Enabled {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	if _, ok := h.visitorConnection(r.Context()); !ok {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "title": s.Title, "welcome": s.Welcome})
}

type visitorChatPayload struct {
	Messages []struct {
		Role    string `json:"role"`
		Message string `json:"message"`
	} `json:"messages"`
}

// VisitorChat is POST /v1/shop/chat {messages:[{role, message}]}: the visitor's
// conversation (kept by the browser), answered by the assistant. 403 for
// everyone, administrators included, while the option is off or has no AI
// subscription: the assistant of the signed-in users is /v1/ai/chat.
func (h *AIHandler) VisitorChat(w http.ResponseWriter, r *http.Request) {
	if !h.visitorSettings(r.Context()).Enabled {
		writeError(w, http.StatusForbidden, "The chatbot is not enabled", codeVisitorChatOff)
		return
	}
	var p visitorChatPayload
	if !decodeAIBody(w, r, &p) {
		return
	}
	if len(p.Messages) > visitorMaxHistory {
		p.Messages = p.Messages[len(p.Messages)-visitorMaxHistory:]
	}
	turns := []ai.Turn{}
	for _, m := range p.Messages {
		text := strings.TrimSpace(m.Message)
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > visitorMaxMessageLen {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("Messages are limited to %d characters", visitorMaxMessageLen), codeVisitorChatTooBig)
			return
		}
		role := models.AIChatRoleUser
		if m.Role == models.AIChatRoleAssistant {
			role = models.AIChatRoleAssistant
		}
		turns = append(turns, ai.Turn{Role: role, Text: text})
	}
	if len(turns) == 0 || turns[len(turns)-1].Role != models.AIChatRoleUser {
		writeError(w, http.StatusBadRequest, "Ask something", codeAIEmptyMessage)
		return
	}

	// Shop managers and administrators aren't limited; everyone else is, per IP.
	ip := clientip.From(r.Context())
	if !h.callerManagesShop(r) {
		key := ip
		if key == "" {
			key = "unknown"
		}
		if ok, wait := h.visitorAllow(r.Context(), key); !ok {
			secs := int(wait.Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"message": "Too many questions, please try again later", "i18n_code": codeVisitorChatLimit, "retryAfter": secs,
			})
			return
		}
	}

	connection, ok := h.visitorConnection(r.Context())
	if !ok {
		writeError(w, http.StatusForbidden, "The chatbot is not enabled", codeVisitorChatOff)
		return
	}
	maxTokens := connection.MaxTokens
	if maxTokens <= 0 || maxTokens > visitorDefaultTokens {
		maxTokens = visitorDefaultTokens
	}
	locale := normalizeLocale(r.URL.Query().Get("lng"))
	request := ai.Request{
		System: assistant.VisitorSkill + "\n\nToday is " + time.Now().UTC().Format("2006-01-02") + ".\n\n" +
			currencyContext(h.woo.ShopSettings(r.Context())) + "\n" + chatLanguageRule(locale),
		Messages:  turns,
		MaxTokens: maxTokens,
		Tools:     []ai.Tool{shopAPITool()},
	}
	var answer ai.Response
	var err error
	// a shop manager trying the chatbot gets the request to reproduce a failure
	ctx, trace := ai.WithTrace(r.Context())
	r = r.WithContext(ctx)
	for round := 0; ; round++ {
		if round == visitorMaxToolRounds {
			request.Tools = nil // answer with what was gathered
		}
		answer, err = h.client.Ask(r.Context(), connection, request)
		if err != nil {
			h.writeProviderErrorTrace(w, r, connection, err, h.callerManagesShop(r), trace)
			return
		}
		if len(answer.ToolCalls) == 0 || request.Tools == nil {
			break
		}
		request.Messages = append(request.Messages, ai.Turn{Role: models.AIChatRoleAssistant, Text: answer.Message, ToolCalls: answer.ToolCalls})
		for _, call := range answer.ToolCalls {
			request.Messages = append(request.Messages, ai.Turn{Role: ai.RoleTool, ToolCallID: call.ID, ToolName: call.Name, Text: h.runShopTool(r.Context(), call)})
		}
	}

	who := "a visitor"
	if ip != "" {
		who = "visitor " + ip
	}
	notifyDiscord(h.disc, fmt.Sprintf("[AI] :speech_balloon: %s prompted the shop chatbot (%s / %s) — tokens consumed: %d input + %d output (%d cached)",
		who, connection.Provider, answeredWith(answer.Model, connection.Model), answer.Tokens.Input, answer.Tokens.Output, answer.Tokens.Cached))
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": answer.Message})
}

// callerManagesShop: the request is authenticated as a shop manager or an administrator.
func (h *AIHandler) callerManagesShop(r *http.Request) bool {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok || userID == "" {
		return false
	}
	u, err := h.users.FindByID(r.Context(), userID)
	return err == nil && models.CanManageShop(u.Role)
}

func shopAPITool() ai.Tool {
	return ai.Tool{
		Name: toolShopAPIName,
		Description: "Read the shop's PUBLIC catalogue API, as an anonymous visitor (GET only, paths under /v1/shop/): " +
			"products (search, category, promotions, newest, best sellers, price range, stock), one product, its reviews, " +
			"categories, tags and the shop settings. The skill lists the useful calls.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string", "description": "e.g. '/v1/shop/products?search=rose&perPage=5'"},
			},
			"required": []string{"path"},
		},
	}
}

// visitorPaths are the public endpoints the chatbot may read.
var visitorPaths = []string{"/v1/shop/products", "/v1/shop/categories", "/v1/shop/tags", "/v1/shop/settings"}

// runShopTool reads one public shop endpoint, anonymously (no credential is
// forwarded, whoever is chatting), and returns the result as JSON.
func (h *AIHandler) runShopTool(ctx context.Context, call ai.ToolCall) string {
	if call.Name != toolShopAPIName {
		return aiToolJSON(map[string]any{"error": "unknown tool"})
	}
	var args struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(call.Args, &args)
	parsed, err := url.Parse(strings.TrimSpace(args.Path))
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.Opaque != "" || !strings.HasPrefix(parsed.Path, "/") {
		return aiToolJSON(map[string]any{"error": "path must be a relative API path under /v1/shop/"})
	}
	allowed := false
	for _, p := range visitorPaths {
		if parsed.Path == p || parsed.Path == p+"/" || strings.HasPrefix(parsed.Path, p+"/") {
			allowed = true
		}
	}
	// No cart, checkout, order or review writing: reading only.
	if !allowed || strings.Contains(parsed.Path, "..") {
		return aiToolJSON(map[string]any{"error": "only the public catalogue is available: /v1/shop/products, /v1/shop/categories, /v1/shop/tags, /v1/shop/settings"})
	}
	if h.apiBaseURL == "" {
		return aiToolJSON(map[string]any{"error": "the shop API is unavailable"})
	}
	target := strings.TrimRight(h.apiBaseURL, "/") + parsed.EscapedPath()
	if parsed.RawQuery != "" {
		target += "?" + parsed.RawQuery
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return aiToolJSON(map[string]any{"error": "could not build the request"})
	}
	req.Header.Set("Accept", "application/json")
	resp, err := apiToolClient.Do(req)
	if err != nil {
		slog.Warn("visitor chat: shop API call failed", "error", err)
		return aiToolJSON(map[string]any{"error": "the shop API could not be reached"})
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, apiToolMaxBytes))
	text, truncated := aiCapText(raw)
	// The prices in body are bare numbers in the shop currency: say which one.
	set := h.woo.ShopSettings(ctx)
	return aiToolJSON(map[string]any{"status": resp.StatusCode, "currency": set.Currency, "currencySymbol": set.CurrencySymbol,
		"body": text, "truncated": truncated})
}

func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func parseUintID(s string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return n
}

// currencyContext tells the model the shop's currency and how prices are
// written, so it never quotes them in another currency (the API's prices are
// bare numbers in the shop currency, e.g. Tunisian dinars, never euros by default).
func currencyContext(set woo.ShopSettings) string {
	example := formatShopPrice(set, 1234.5)
	return fmt.Sprintf("## This shop's currency\n\n"+
		"- Every price returned by the API (price, regularPrice, salePrice, priceMin, priceMax, totals) is a bare number in the shop currency: "+
		"**%s** (symbol %q). It is never euros or dollars unless that *is* the shop currency.\n"+
		"- Always write prices in %s, the way the shop writes them: %d decimal(s), %q as decimal separator, %q as thousand separator, symbol %s "+
		"— e.g. 1234.5 is written **%s**. Never convert prices to another currency, and never write € or $ for another currency.\n"+
		"- Prices are entered %s tax.\n",
		set.Currency, set.CurrencySymbol, set.Currency, set.Decimals, set.DecimalSeparator, set.ThousandSeparator,
		map[string]string{"left": "before the amount", "right": "after the amount", "left_space": "before the amount, with a space",
			"right_space": "after the amount, with a space"}[set.CurrencyPosition],
		example, map[bool]string{true: "including", false: "excluding"}[set.PricesIncludeTax])
}

// formatShopPrice writes an amount the way the shop's settings say.
func formatShopPrice(set woo.ShopSettings, amount float64) string {
	decimals := set.Decimals
	if decimals < 0 || decimals > 6 {
		decimals = 2
	}
	s := strconv.FormatFloat(amount, 'f', decimals, 64)
	intPart, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, frac = s[:i], s[i+1:]
	}
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteString(set.ThousandSeparator)
		}
		b.WriteRune(c)
	}
	num := b.String()
	if frac != "" {
		num += set.DecimalSeparator + frac
	}
	switch set.CurrencyPosition {
	case "right":
		return num + set.CurrencySymbol
	case "left_space":
		return set.CurrencySymbol + " " + num
	case "right_space":
		return num + " " + set.CurrencySymbol
	default:
		return set.CurrencySymbol + num
	}
}

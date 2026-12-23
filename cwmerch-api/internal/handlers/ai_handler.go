package handlers

import (
	"context"
	"cwmerch-api/internal/infra"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/aidownload"
	"cwmerch-api/internal/assistant"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/notify"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/utils"
	"cwmerch-api/internal/woo"
)

// i18n error codes the AI endpoints return (the frontends key their messages/
// empty-states on these). errors.aiNotConfigured is the one the chat UI watches
// for: a 428 with it means the caller has no usable connection, so the chat shows
// its "add a subscription first" state.
const (
	codeAINotConfigured = "errors.aiNotConfigured"
	codeAIRefused       = "errors.aiProviderRefused"
	codeAIUpstream      = "errors.aiUpstream"
	codeAIKeyRequired   = "errors.aiKeyRequired"
	codeAIProvider      = "errors.aiInvalidProvider"
	codeAIBaseURL       = "errors.aiInvalidBaseUrl"
	codeAIRole          = "errors.aiInvalidRole"
	codeAIEmptyMessage  = "errors.aiEmptyMessage"
	codeAIShareTarget   = "errors.aiShareTarget"
	codeAICredentials   = "errors.aiInvalidCredentials"
	codeAIHeaders       = "errors.aiInvalidHeaders"
	codeAIModel         = "errors.aiModelRequired"
)

// AIHandler serves the AI assistant (ai-instruct-132): a user's connections
// (subscriptions) to a language model, who else may spend them, and the questions
// they put through them with the cwmerch API offered as a tool.
//
// A connection is a shared resource: an account holds a credential and decides who
// else may spend it. Editing, deleting and sharing a connection are the owner's
// alone (a non-owner gets 404, never 403 — whether somebody else's connection
// exists is not a question this answers). The credential is the user's own stored
// token; there is no global provider key.
type AIHandler struct {
	// Infra shares locks and rate limits between instances (in the database).
	Infra *infra.Service
	auditor
	connections *store.AIStore
	users       *store.UserStore
	woo         *woo.Store
	// apiBaseURL is the loopback base the cwmerch_api tool calls this very API with
	// (e.g. http://127.0.0.1:8080), so a self-call never leaves the host.
	apiBaseURL string
	client     *ai.Client
	// downloads is where a generated report/invoice PDF is parked so the agent can
	// hand the user a download link. Nil disables that (the tool then just names the
	// generated file, as before).
	downloads *aidownload.Store
	// disc posts an [AI] alert per chat question with the token spend, so the running
	// cost is visible without opening the audit trail. Optional and best-effort (a
	// nil/disabled transport is a no-op and never affects the answer).
	disc *notify.Discord
	// seo backs the SEO suggestions (POST /v1/admin/seo/suggest).
	seo *SEOService
	// visitorLimit rate limits the storefront chatbot per IP.
	visitorLimit *visitorLimiter
	// toolKeys mints the per-prompt ai-agent-* API key the tools authenticate
	// with (never the caller's own credential), toolKeyTTL its lifetime.
	toolKeys   toolKeyStore
	toolKeyTTL time.Duration
	// promptKeys renews the external prompt's key, publicURL is the API's
	// public address it gives.
	promptKeys promptKeyStore
	publicURL  string
	// Version is the API's, announced to the MCP clients.
	Version string
	// lookups replaces the store's provider/connection lookups (tests); nil
	// means connections.
	lookups aiLookup
	// alert replaces the Discord notice of a failed test or save (tests); nil
	// means notifyDiscord(disc).
	alert func(text string)
}

// aiLookup is what validating a subscription and finding the edited one read.
type aiLookup interface {
	FindProvider(ctx context.Context, name string) (models.AIProvider, error)
	FindByID(ctx context.Context, id string) (models.AIConnection, error)
}

func (h *AIHandler) lookup() aiLookup {
	if h.lookups != nil {
		return h.lookups
	}
	return h.connections
}

// NewAIHandler builds the /v1/ai handler. users resolves a share target and its
// account; orgs feeds the account context the chat injects so the model knows which
// organization ids to target; apiBaseURL backs the cwmerch_api tool; downloads (may
// be nil) parks generated report/invoice PDFs so the agent can share a link; audit
// records each chat question's token spend in the superadmin trail.
func NewAIHandler(connections *store.AIStore, users *store.UserStore, shop *woo.Store, apiBaseURL string, downloads *aidownload.Store, audit *store.AuditStore) *AIHandler {
	return &AIHandler{auditor: newAuditor(audit), connections: connections, users: users, woo: shop, apiBaseURL: apiBaseURL, client: ai.New(), downloads: downloads}
}

// WithNotifier wires the Discord transport so each chat question posts an [AI]
// alert naming the asker, the provider/model and the tokens it spent. Optional
// and best-effort (a nil/disabled transport never affects the answer).
func (h *AIHandler) WithNotifier(disc *notify.Discord) *AIHandler {
	h.disc = disc
	return h
}

func aiUserID(r *http.Request) (string, bool) {
	id, ok := middleware.UserIDFromContext(r.Context())
	return id, ok && utils.IsNotBlank(id)
}

func decodeAIBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body", CodeInvalidRequestBody)
		return false
	}
	return true
}

// --- connections CRUD ---

type aiConnectionPayload struct {
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	BaseURL   string `json:"baseUrl"`
	Model     string `json:"model"`
	MaxTokens int    `json:"maxTokens"`
	// Token is the API key; for litellm-oidc-pkjwt, the credentials (a PKCS#12
	// bundle in base64, a credentials JSON or a PEM private key, auto-detected);
	// for litellm, an optional API key sent as a Bearer. Blank on update keeps
	// the stored one.
	Token string `json:"token"`
	// litellm and litellm-oidc-pkjwt: the gateway's API standard (openai |
	// anthropic, default openai). litellm-oidc-pkjwt only: the OIDC token endpoint (optional: empty sends the signed JWT directly
	// as Bearer), client ID and key ID (optional when the
	// credentials JSON has them), the PKCS#12 password (write-only, blank on
	// update keeps it) and the scopes (space or comma separated, optional).
	Standard    string `json:"standard,omitempty"`
	TokenURL    string `json:"tokenUrl,omitempty"`
	ClientID    string `json:"clientId,omitempty"`
	KeyID       string `json:"keyId,omitempty"`
	P12Password string `json:"p12Password,omitempty"`
	Scopes      string `json:"scopes,omitempty"`
	// Headers are optional extra HTTP headers sent with every request to the
	// model API (at most 20; not Authorization, x-api-key, x-goog-api-key,
	// anthropic-version, Content-Type, Accept nor X-Auth-Token). Values are
	// write-only: a blank value on update keeps the one stored under that name.
	Headers []aiHeaderPayload `json:"headers,omitempty"`
}

type aiHeaderPayload struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// normalize fills in what the user left blank and refuses what cannot work. The URL
// and the model come from the provider catalogue when left alone; both stay
// editable because pointing a connection at a local gateway is why the fields exist.
func (h *AIHandler) normalize(w http.ResponseWriter, r *http.Request, p aiConnectionPayload) (models.AIConnection, bool) {
	provider, err := h.lookup().FindProvider(r.Context(), strings.ToLower(strings.TrimSpace(p.Provider)))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "Pick a provider", codeAIProvider)
			return models.AIConnection{}, false
		}
		writeStoreError(w, err)
		return models.AIConnection{}, false
	}

	baseURL := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if baseURL == "" {
		baseURL = provider.BaseURL
	}
	if !strings.HasPrefix(baseURL, "https://") && !strings.HasPrefix(baseURL, "http://") {
		writeError(w, http.StatusBadRequest, "The address must be an http or https URL", codeAIBaseURL)
		return models.AIConnection{}, false
	}

	model := strings.TrimSpace(p.Model)
	if model == "" {
		model = provider.DefaultModel
	}

	maxTokens := p.MaxTokens
	if maxTokens <= 0 {
		maxTokens = models.DefaultMaxTokens
	}
	if maxTokens > models.MaxMaxTokens {
		maxTokens = models.MaxMaxTokens
	}

	connection := models.AIConnection{
		Name: strings.TrimSpace(p.Name), Provider: provider.Name, Format: provider.Format,
		BaseURL: baseURL, Model: model, MaxTokens: maxTokens,
		Token: strings.TrimSpace(p.Token),
	}
	headers := make([]models.AIHeader, 0, len(p.Headers))
	for _, h := range p.Headers {
		headers = append(headers, models.AIHeader{Name: h.Name, Value: h.Value})
	}
	if connection.Headers, err = ai.NormalizeHeaders(headers); err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeAIHeaders)
		return models.AIConnection{}, false
	}
	if models.HasStandard(provider.Format) {
		connection.Standard = strings.ToLower(strings.TrimSpace(p.Standard))
		if connection.Standard == "" {
			connection.Standard = models.AIStandardOpenAI
		}
		if connection.Standard != models.AIStandardOpenAI && connection.Standard != models.AIStandardAnthropic {
			writeError(w, http.StatusBadRequest, "The standard must be openai or anthropic", codeAICredentials)
			return models.AIConnection{}, false
		}
		if connection.Model == "" {
			// A gateway's models are its own: no default.
			writeError(w, http.StatusBadRequest, "A model is required", codeAIModel)
			return models.AIConnection{}, false
		}
	}
	if provider.Format == models.AIFormatLiteLLMOIDC {
		connection.TokenURL = strings.TrimSpace(p.TokenURL)
		connection.ClientID = strings.TrimSpace(p.ClientID)
		connection.KeyID = strings.TrimSpace(p.KeyID)
		connection.Scopes = strings.Join(ai.ParseOIDCScopes(p.Scopes), " ")
		connection.P12Password = p.P12Password
	}
	return connection, true
}

// validOIDC checks that a litellm-oidc-pkjwt connection's credentials decode and,
// merged with its settings, are complete; stored holds the secrets a blank field
// keeps (zero on create). Other providers pass.
func validOIDC(w http.ResponseWriter, connection, stored models.AIConnection) bool {
	if connection.Format != models.AIFormatLiteLLMOIDC {
		return true
	}
	if connection.Token == "" {
		connection.Token = stored.Token
	}
	if connection.P12Password == "" && stored.Provider == connection.Provider {
		connection.P12Password = stored.P12Password
	}
	if _, err := ai.ParseOIDCConfig(connection); err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeAICredentials)
		return false
	}
	return true
}

// List is every connection the caller may spend, their own first, without tokens —
// what the settings screen renders, and what the chat nav item is gated on (>=1 row).
func (h *AIHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	connections, err := h.connections.ListFor(r.Context(), userID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, connections)
}

// Providers is the catalogue: what this deployment can talk to, the address and
// model each defaults to, and the models worth suggesting.
func (h *AIHandler) Providers(w http.ResponseWriter, r *http.Request) {
	providers, err := h.connections.ListProviders(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, providers)
}

// Create stores a new connection. A key is required here (unlike an update).
// A refused or failing save is logged and notified (see watchSave).
func (h *AIHandler) Create(w http.ResponseWriter, r *http.Request) {
	h.watchSave(w, r, "creating", h.create)
}

func (h *AIHandler) create(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	var p aiConnectionPayload
	if !decodeAIBody(w, r, &p) {
		return
	}
	connection, ok := h.normalize(w, r, p)
	if !ok {
		return
	}
	if strings.TrimSpace(connection.Token) == "" && !models.KeyOptional(connection.Format) {
		writeError(w, http.StatusBadRequest, "A key is required", codeAIKeyRequired)
		return
	}
	if !validOIDC(w, connection, models.AIConnection{}) {
		return
	}

	created, err := h.connections.Create(r.Context(), userID, connection)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	created.Token, created.P12Password = "", ""
	writeJSON(w, http.StatusCreated, created)
}

// Update replaces an owned connection's settings. A blank token keeps the stored one.
// A refused or failing save is logged and notified (see watchSave).
func (h *AIHandler) Update(w http.ResponseWriter, r *http.Request) {
	h.watchSave(w, r, "updating", h.update)
}

func (h *AIHandler) update(w http.ResponseWriter, r *http.Request) {
	owned, ok := h.ownConnection(w, r)
	if !ok {
		return
	}
	var p aiConnectionPayload
	if !decodeAIBody(w, r, &p) {
		return
	}
	connection, ok := h.normalize(w, r, p)
	if !ok {
		return
	}
	if owned.Provider != connection.Provider && connection.Token == "" && connection.Format == models.AIFormatLiteLLMOIDC {
		// Switching to this provider: the stored API key is no credentials.
		writeError(w, http.StatusBadRequest, "A key is required", codeAIKeyRequired)
		return
	}
	if !validOIDC(w, connection, owned) {
		return
	}
	updated, err := h.connections.Update(r.Context(), owned.ID, connection)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	updated.Token, updated.P12Password = "", ""
	writeJSON(w, http.StatusOK, updated)
}

type aiOrderPayload struct {
	ConnectionIDs []string `json:"connectionIds"`
}

// Reorder sets which connection is first — the default, and the first row of every
// "ask with" menu. Returns the list in its new order.
func (h *AIHandler) Reorder(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	var p aiOrderPayload
	if !decodeAIBody(w, r, &p) {
		return
	}
	if err := h.connections.Reorder(r.Context(), userID, p.ConnectionIDs); err != nil {
		writeStoreError(w, err)
		return
	}
	connections, err := h.connections.ListFor(r.Context(), userID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, connections)
}

// Delete removes an owned connection.
func (h *AIHandler) Delete(w http.ResponseWriter, r *http.Request) {
	owned, ok := h.ownConnection(w, r)
	if !ok {
		return
	}
	if err := h.connections.Delete(r.Context(), owned.ID); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": owned.ID})
}

// ownConnection resolves the addressed connection and refuses anybody but its owner
// with a 404. Shared access is the right to spend a connection, never to edit it.
func (h *AIHandler) ownConnection(w http.ResponseWriter, r *http.Request) (models.AIConnection, bool) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return models.AIConnection{}, false
	}
	connection, err := h.lookup().FindByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, err)
		return models.AIConnection{}, false
	}
	if connection.OwnerID != userID {
		writeError(w, http.StatusNotFound, "Connection not found", CodeNotFound)
		return models.AIConnection{}, false
	}
	return connection, true
}

// --- sharing ---

// ListShares is everybody an owner has shared this connection with.
func (h *AIHandler) ListShares(w http.ResponseWriter, r *http.Request) {
	owned, ok := h.ownConnection(w, r)
	if !ok {
		return
	}
	grants, err := h.connections.ListGrants(r.Context(), owned.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, grants)
}

type aiGrantPayload struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Share lets another user put questions through this connection. The target is given
// by email (resolved to their account), which is friendlier than an opaque id.
func (h *AIHandler) Share(w http.ResponseWriter, r *http.Request) {
	owned, ok := h.ownConnection(w, r)
	if !ok {
		return
	}
	var p aiGrantPayload
	if !decodeAIBody(w, r, &p) {
		return
	}
	role := strings.TrimSpace(p.Role)
	if role == "" {
		role = models.AIRoleUser
	}
	if !models.IsValidAIRole(role) {
		writeError(w, http.StatusBadRequest, "Invalid role", codeAIRole)
		return
	}

	email := strings.ToLower(strings.TrimSpace(p.Email))
	if email == "" {
		writeError(w, http.StatusBadRequest, "Enter the email of the user to share with", codeAIShareTarget)
		return
	}
	target, err := h.users.FindByEmail(r.Context(), email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "No user with this email", codeAIShareTarget)
			return
		}
		writeStoreError(w, err)
		return
	}
	if target.ID == owned.OwnerID {
		writeError(w, http.StatusBadRequest, "This connection is already yours", codeAIShareTarget)
		return
	}

	if err := h.connections.Grant(r.Context(), owned.ID, target.ID, role); err != nil {
		writeStoreError(w, err)
		return
	}
	grants, err := h.connections.ListGrants(r.Context(), owned.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, grants)
}

// Unshare revokes a user's access.
func (h *AIHandler) Unshare(w http.ResponseWriter, r *http.Request) {
	owned, ok := h.ownConnection(w, r)
	if !ok {
		return
	}
	targetID := chi.URLParam(r, "userId")
	if utils.IsBlank(targetID) {
		writeError(w, http.StatusBadRequest, "Invalid user id", CodeInvalidRequestBody)
		return
	}
	if err := h.connections.Revoke(r.Context(), owned.ID, targetID); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"userId": targetID})
}

// aiShareableContact is one autocomplete suggestion for the share picker: an
// email the caller is allowed to share a subscription with, plus a display name.
type aiShareableContact struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Surname string `json:"surname"`
}

// ShareableEmails powers the share picker's autocomplete, restricted to the people
// the caller actually knows (ai-instruct-132): a superuser may share with ANY
// account, so it searches every user; anyone else may only share with the members
// of the organizations THEY own, so it searches those. Free text is still accepted
// by Share itself — this only bounds the suggestions.
func (h *AIHandler) ShareableEmails(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))

	user, err := h.users.FindByID(r.Context(), userID)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	contacts := []aiShareableContact{}
	if models.CanManageShop(user.Role) {
		// An admin can reach everyone, but only once they've typed something — an
		// empty term must not dump the whole user table.
		if query == "" {
			writeJSON(w, http.StatusOK, contacts)
			return
		}
		users, err := h.users.SearchByEmail(r.Context(), query, 10)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		for _, u := range users {
			if u.ID == userID {
				continue
			}
			contacts = append(contacts, aiShareableContact{Email: u.Email, Name: u.Name, Surname: u.Surname})
		}
	} else if strings.Contains(query, "@") {
		// A customer shares with an address they already know: an exact match
		// only, so the picker cannot be used to enumerate the shop's customers.
		if u, err := h.users.FindByEmail(r.Context(), query); err == nil && u.ID != userID {
			contacts = append(contacts, aiShareableContact{Email: u.Email, Name: u.Name, Surname: u.Surname})
		}
	}
	writeJSON(w, http.StatusOK, contacts)
}

// --- asking ---

type chatSettings struct {
	MaxTokens int `json:"max_tokens"`
}

type chatPayload struct {
	Settings chatSettings `json:"settings"`
	Message  string       `json:"message"`
	// Messages is a client-held thread, used only when ConversationID is blank.
	Messages []models.AIMessage `json:"messages"`
	// ConversationID continues a stored thread; blank starts one.
	ConversationID string `json:"conversationId"`
	// ConnectionID is which connection to spend; blank is the caller's default.
	ConnectionID string `json:"connectionId"`
	// OrgID is the organization the user is currently looking at, injected into the
	// assistant's context so it can target /v1/organizations/{orgId}/... paths.
	OrgID string `json:"orgId"`
}

type chatResponse struct {
	Status         string         `json:"status"`
	Message        string         `json:"message"`
	Usage          map[string]any `json:"usage"`
	Model          string         `json:"model"`
	ConversationID string         `json:"conversationId"`
	Title          string         `json:"title"`
	// DownloadTTLSeconds lets the chat show a download link as expired once the
	// message carrying it is older than this (0 / omitted when downloads are off).
	DownloadTTLSeconds int `json:"downloadTtlSeconds,omitempty"`
}

// downloadTTLSeconds is the lifetime of a generated-file download link, in whole
// seconds, or 0 when downloads aren't wired.
func (h *AIHandler) downloadTTLSeconds() int {
	if h.downloads == nil {
		return 0
	}
	return int(h.downloads.TTL().Seconds())
}

// maxChatHistory bounds how much of a conversation is sent back to the model.
const maxChatHistory = 20

// Chat answers a question as the cwmerch assistant and keeps the exchange. The
// connection spent is the caller's own, or the one they named, or the first shared
// with them. Every question and answer is stored so a chat survives a reload.
func (h *AIHandler) Chat(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	var p chatPayload
	if !decodeAIBody(w, r, &p) {
		return
	}

	var conversation models.AIConversation
	history := p.Messages
	if strings.TrimSpace(p.ConversationID) != "" {
		stored, err := h.connections.FindConversation(r.Context(), p.ConversationID, userID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		conversation = stored
		history = historyOf(stored)
	}

	question := strings.TrimSpace(p.Message)
	if question != "" {
		history = append(history, models.AIMessage{Role: models.AIChatRoleUser, Message: question})
	}
	if len(history) == 0 {
		writeError(w, http.StatusBadRequest, "Ask something", codeAIEmptyMessage)
		return
	}
	if question == "" {
		question = lastQuestion(history)
	}
	if len(history) > maxChatHistory {
		history = history[len(history)-maxChatHistory:]
	}

	// The skill, then who is asking and which organizations they can act in, then
	// the language. The model is given the cwmerch_api tool and may call it before
	// it answers (the agent loop below).
	locale := normalizeLocale(r.URL.Query().Get("lng"))
	context := h.accountContext(r, userID, strings.TrimSpace(p.OrgID))
	answer, connection, ok := h.chatAnswer(w, r, userID, p.ConnectionID, ai.Request{
		System:    assistant.Skill + "\n\n" + context + "\n\n" + chatLanguageRule(locale),
		Messages:  turnsOf(history),
		MaxTokens: p.Settings.MaxTokens,
	})
	if !ok {
		return
	}

	if conversation.ID == "" {
		id, err := h.connections.CreateConversation(r.Context(), userID, models.AIConversationTitle(question))
		if err != nil {
			writeStoreError(w, err)
			return
		}
		conversation.ID, conversation.Title = id, models.AIConversationTitle(question)
	}

	if err := h.connections.AppendExchange(r.Context(), conversation.ID, models.AIPrompt{
		Question: question, Answer: answer.Message,
		Provider: connection.Provider, Model: answeredWith(answer.Model, connection.Model),
		Connection: connection.Name, Usage: answer.Usage,
	}); err != nil {
		writeStoreError(w, err)
		return
	}

	// One entry per question: the agent loop may have called the provider
	// several times, but answer carries the totals it settled on, and that is
	// also what the conversation stores. Recorded once the exchange is
	// persisted, so the trail never names a call the user's history lacks.
	h.record(r, models.AuditAICall, models.AuditSubjectAIConnection, connection.ID, map[string]any{
		"provider":   connection.Provider,
		"model":      answeredWith(answer.Model, connection.Model),
		"input":      answer.Tokens.Input,
		"output":     answer.Tokens.Output,
		"cached":     answer.Tokens.Cached,
		"connection": connection.Name,
	})

	// Mirror the token spend to Discord so the running cost is visible without
	// opening the audit trail: same totals the audit entry and the conversation
	// carry. Best-effort and off the request path.
	notifyDiscord(h.disc, fmt.Sprintf("[AI] :robot: %s prompted the assistant (%s / %s) — tokens consumed: %d input + %d output (%d cached)",
		actingEmail(r), connection.Provider, answeredWith(answer.Model, connection.Model),
		answer.Tokens.Input, answer.Tokens.Output, answer.Tokens.Cached))

	writeJSON(w, http.StatusOK, chatResponse{
		Status: "ok", Message: answer.Message, Usage: answer.Usage, Model: answer.Model,
		ConversationID: conversation.ID, Title: conversation.Title,
		DownloadTTLSeconds: h.downloadTTLSeconds(),
	})
}

// usable is the connection a question goes through: the one asked for, or the
// caller's default.
func (h *AIHandler) usable(r *http.Request, userID, connectionID string) (models.AIConnection, error) {
	if strings.TrimSpace(connectionID) == "" {
		return h.connections.Usable(r.Context(), userID)
	}
	return h.connections.UsableByID(r.Context(), userID, strings.TrimSpace(connectionID))
}

// maxToolRounds bounds the agent loop: how many times the model may call tools
// before it must answer. Each round is one more provider call, so it is small. After
// the cap one final call is made with tools withheld, so the loop ends in prose.
const maxToolRounds = 4

// chatAnswer runs the question through the model as an agent: it offers the
// cwmerch_api tool, and whenever the model answers with a tool call rather than
// prose it executes the tool, feeds the result back and asks again, up to
// maxToolRounds times. Every format runs this loop, CWCloud (CWAI) included.
func (h *AIHandler) chatAnswer(w http.ResponseWriter, r *http.Request, userID, connectionID string,
	request ai.Request) (ai.Response, models.AIConnection, bool) {
	connection, err := h.usable(r, userID, connectionID)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound) && strings.TrimSpace(connectionID) != "":
			writeError(w, http.StatusNotFound, "Connection not found", CodeNotFound)
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusPreconditionRequired, "Add an AI subscription first", codeAINotConfigured)
		default:
			writeStoreError(w, err)
		}
		return ai.Response{}, models.AIConnection{}, false
	}

	answer, ok := h.answerTraced(w, r, userID, connection, request)
	if !ok {
		return ai.Response{}, models.AIConnection{}, false
	}
	return answer, connection, true
}

// answerTraced runs the agent loop with a trace of the calls it sends attached
// to the request's context, so a failure upstream answers with the request to
// reproduce it (global/ai-instruct-5), its secrets masked.
func (h *AIHandler) answerTraced(w http.ResponseWriter, r *http.Request, userID string,
	connection models.AIConnection, request ai.Request) (ai.Response, bool) {
	ctx, trace := ai.WithTrace(r.Context())
	r = r.WithContext(ctx)
	answer, err := h.runAgent(r, userID, connection, request)
	if err != nil {
		h.writeProviderErrorTrace(w, r, connection, err, true, trace)
		return ai.Response{}, false
	}
	return answer, true
}

// runAgent is chatAnswer's agent loop over a resolved connection. The tools
// authenticate with an ai-agent-* key minted for this prompt only — never the
// caller's own credential — deleted once the model has answered (success, error
// or panic alike: the deletion is deferred).
func (h *AIHandler) runAgent(r *http.Request, userID string, connection models.AIConnection,
	request ai.Request) (ai.Response, error) {
	toolKey, releaseToolKey := h.mintToolKey(r.Context(), userID)
	defer releaseToolKey()
	// the tool key travels in tool results: masked in a request to reproduce
	ai.TraceFrom(r.Context()).AddSecret(toolKey)

	request.Tools = h.aiTools()
	for round := 0; round < maxToolRounds; round++ {
		answer, err := h.client.Ask(r.Context(), connection, request)
		if err != nil {
			return ai.Response{}, err
		}
		if len(answer.ToolCalls) == 0 {
			return answer, nil
		}
		request.Messages = append(request.Messages,
			ai.Turn{Role: models.AIChatRoleAssistant, Text: answer.Message, ToolCalls: answer.ToolCalls})
		for _, call := range answer.ToolCalls {
			slog.Info("ai: tool call", "tool", call.Name, "provider", connection.Provider)
			request.Messages = append(request.Messages, ai.Turn{
				Role: ai.RoleTool, ToolCallID: call.ID, ToolName: call.Name,
				Text: h.runTool(r, toolKey, call),
			})
		}
	}

	// Rounds exhausted: one last call with the tools withheld, so the model must turn
	// what it has gathered into an answer rather than keep searching.
	request.Tools = nil
	return h.client.Ask(r.Context(), connection, request)
}

// aiErrorDetail is what the troubleshooting console shows under a failed AI
// call: the provider's own HTTP status and answer (the subscription's key masked).
type aiErrorDetail struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Status   int    `json:"status,omitempty"`
	Body     string `json:"body,omitempty"`
	Error    string `json:"error,omitempty"`
	CID      string `json:"cid,omitempty"`
}

var urlQuery = regexp.MustCompile(`\?[^\s"']*`)

// redactAI masks the connection's key and extra header values (and any URL
// query string, where some providers take it) in what is shown.
func redactAI(s string, connection models.AIConnection) string {
	for _, secret := range []string{connection.Token, connection.P12Password} {
		if t := strings.TrimSpace(secret); len(t) >= 6 {
			s = strings.ReplaceAll(s, t, "***")
		}
	}
	// The extra headers' values may be secrets too (a gateway's own key...).
	for _, h := range connection.Headers {
		if t := strings.TrimSpace(h.Value); len(t) >= 4 {
			s = strings.ReplaceAll(s, t, "***")
		}
	}
	return s
}

// writeProviderError maps a provider-call failure to the code the clients
// translate; with detail, the response also carries what the provider said.
func (h *AIHandler) writeProviderError(w http.ResponseWriter, r *http.Request, connection models.AIConnection, err error, detail bool) {
	h.writeProviderErrorTrace(w, r, connection, err, detail, nil)
}

// writeProviderErrorTrace is writeProviderError for a traced prompt: with
// detail, the answer also carries the call that failed, as sent, every secret
// masked ("request", or "token_request" when the OIDC token request failed).
// It is the 502 every upstream failure answers with (written as is, not through
// writeError: the provider's answer is the user's to see, and the [ERROR] alert
// only gets the route and the cid). Returned to the prompt's caller only, never
// logged nor notified: the log lines below keep their own masking.
func (h *AIHandler) writeProviderErrorTrace(w http.ResponseWriter, r *http.Request, connection models.AIConnection, err error,
	detail bool, trace *ai.Trace) {
	var refused ai.ErrRefused
	d := aiErrorDetail{Provider: connection.Provider, Model: connection.Model}
	if r != nil {
		d.CID = firstNonBlankStr(w.Header().Get("X-Cid"), r.Header.Get("X-Cid"))
	}
	switch {
	case errors.Is(err, ai.ErrNotConfigured):
		writeError(w, http.StatusPreconditionRequired, "Add an AI subscription first", codeAINotConfigured)
		return
	case errors.As(err, &refused):
		slog.Error("ai: the provider refused", "provider", connection.Provider, "model", connection.Model, "status", refused.Status, "err", redactAI(err.Error(), connection))
		d.Status, d.Endpoint = refused.Status, redactAI(refused.Endpoint, connection)
		d.Body = redactAI(refused.Body, connection)
		if d.Body == "" {
			d.Body = redactAI(refused.Detail, connection)
		}
		body := map[string]any{"message": "The AI provider refused the request: " + redactAI(refused.Detail, connection), "i18n_code": codeAIRefused}
		if detail {
			body["detail"] = d
			withReproduce(body, trace, connection)
		}
		writeJSON(w, http.StatusBadGateway, body)
	default:
		msg := redactAI(urlQuery.ReplaceAllString(err.Error(), ""), connection)
		slog.Error("ai: the provider could not be reached", "provider", connection.Provider, "err", msg)
		d.Error = msg
		body := map[string]any{"message": "The AI provider could not be reached", "i18n_code": codeAIUpstream}
		if detail {
			body["detail"] = d
			withReproduce(body, trace, connection)
		}
		writeJSON(w, http.StatusBadGateway, body)
	}
}

// aiChatErrorBody documents a failed chat prompt's answer (OpenAPI only).
type aiChatErrorBody struct {
	Message      string           `json:"message"`
	I18nCode     string           `json:"i18n_code,omitempty"`
	Detail       *aiErrorDetail   `json:"detail,omitempty"`
	Request      *ai.ReproRequest `json:"request,omitempty"`
	TokenRequest *ai.ReproRequest `json:"token_request,omitempty"`
}

// withReproduce adds the masked request to reproduce to an upstream error body.
func withReproduce(body map[string]any, trace *ai.Trace, connection models.AIConnection) {
	request, tokenRequest := trace.Reproduce(connection)
	if request != nil {
		body["request"] = request
	}
	if tokenRequest != nil {
		body["token_request"] = tokenRequest
	}
}

func firstNonBlankStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// --- account context ---

// accountContext tells the model who is asking and which organizations they can act
// in, so it can target /v1/organizations/{orgId}/... paths without guessing. Built
// fresh each question (never stored) so it is always current. Failures are skipped,
// never fatal.
func (h *AIHandler) accountContext(r *http.Request, userID, currentOrgID string) string {
	var out strings.Builder
	out.WriteString("# Your cwmerch account\n\n")

	// Today's date, so the model can resolve relative periods ("this month", "last
	// week") correctly — see the date-range rules in the API skill.
	fmt.Fprintf(&out, "- Today's date is %s.\n", time.Now().Format("2006-01-02"))

	if user, err := h.users.FindByID(r.Context(), userID); err == nil {
		if name := strings.TrimSpace(user.Name + " " + user.Surname); name != "" {
			fmt.Fprintf(&out, "- You are helping %s (%s).\n", name, user.Email)
		} else {
			fmt.Fprintf(&out, "- You are helping %s.\n", user.Email)
		}
	}

	if h.woo != nil {
		set := h.woo.ShopSettings(r.Context())
		fmt.Fprintf(&out, "- The shop is %q.\n\n%s\n", set.Name, currencyContext(set))
	}
	if user, err := h.users.FindByID(r.Context(), userID); err == nil {
		switch {
		case user.Role == models.GlobalRoleSuperuser:
			out.WriteString("- Their role: administrator. Every endpoint is available, including /v1/admin/users, audit and IP bans.\n")
		case user.Role == models.GlobalRoleManager:
			out.WriteString("- Their role: shop manager. The /v1/admin/* shop endpoints are available (not user administration).\n")
		default:
			out.WriteString("- Their role: customer. Only the public /v1/shop/* endpoints and their own /v1/users/me/* data are available; /v1/admin/* will be refused.\n")
		}
	}
	out.WriteString("\nUse the cwmerch_api tool to read real data before answering.\n")
	return out.String()
}

// --- transcript helpers ---

func turnsOf(history []models.AIMessage) []ai.Turn {
	turns := make([]ai.Turn, 0, len(history))
	for _, message := range history {
		turns = append(turns, ai.Turn{Role: message.Role, Text: message.Message})
	}
	return turns
}

func answeredWith(reported, configured string) string {
	for _, candidate := range []string{reported, configured} {
		if strings.TrimSpace(candidate) != "" {
			return strings.TrimSpace(candidate)
		}
	}
	return ""
}

func historyOf(conversation models.AIConversation) []models.AIMessage {
	history := make([]models.AIMessage, 0, len(conversation.Exchanges)*2)
	for _, exchange := range conversation.Exchanges {
		history = append(history,
			models.AIMessage{Role: models.AIChatRoleUser, Message: exchange.Question},
			models.AIMessage{Role: models.AIChatRoleAssistant, Message: exchange.Answer})
	}
	return history
}

func lastQuestion(history []models.AIMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == models.AIChatRoleUser {
			return history[i].Message
		}
	}
	return history[len(history)-1].Message
}

// --- language ---

// normalizeLocale keeps only the leading language subtag ("fr-FR" -> "fr").
func normalizeLocale(locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if i := strings.IndexAny(locale, "-_"); i > 0 {
		locale = locale[:i]
	}
	return locale
}

// chatLanguageRule lets the user's own words lead: answer in the language of their
// latest message, falling back to their UI language only when that is unclear.
func chatLanguageRule(locale string) string {
	return "Answer in the language of the user's latest message. " +
		"If that is unclear, answer in " + languageName(locale) + "."
}

// languageName names the locale's language in English (cwmerch is English-first,
// with French).
func languageName(locale string) string {
	switch normalizeLocale(locale) {
	case "fr":
		return "French"
	case "ar":
		return "Arabic"
	case "en":
		return "English"
	}
	return "English"
}

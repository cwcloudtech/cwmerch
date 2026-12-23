package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	pathpkg "path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"cwmerch-api/internal/ai"
)

// The assistant's tool (ai-instruct-132). The model is handed cwmerch's own API and
// expected to call it — read the user's data, and generate reports and invoices —
// before it answers, rather than telling the user how to click through the UI. One
// tool: cwmerch_api, a call against this very API as the signed-in user, with a
// short-lived ai-agent-* API key minted for the prompt (its own Auth / RequireRole
// gates decide what comes back).
const (
	toolCwclockAPIName = "cwmerch_api"
	// toolSEOName runs the SEO and readability analysis of a page.
	toolSEOName = "cwmerch_seo_analyze"
	// toolUserCopyName copies an account (same password) to another instance.
	toolUserCopyName = "cwmerch_user_copy"
	// toolPreprodName reads or switches the preprod mode (storefront reserved
	// to the shop's administrators).
	toolPreprodName = "cwmerch_preprod"

	// apiToolTimeout bounds one cwmerch_api call. Generous: a report over a long
	// range, or an invoice render, takes a moment.
	apiToolTimeout = 30 * time.Second
	// apiToolMaxBytes caps how much of a response is read into memory.
	apiToolMaxBytes = 2 << 20
	// apiToolTextCap caps the text body handed back to the model, so a large report
	// grounds an answer without blowing the prompt budget.
	apiToolTextCap = 64 * 1024
)

// toolKeyRevokedNote is what the model reads when its temporary access key was
// refused mid-prompt (deleted from the API keys screen, most likely by the user).
const toolKeyRevokedNote = "your temporary access key (ai-agent-*) was revoked, probably by the user: " +
	"stop calling the cwmerch API for this question, do not retry, and tell the user that the assistant's " +
	"access was revoked so you could not finish; answer with what you already have"

// apiToolClient is the HTTP client the cwmerch_api tool calls this very API with.
// Its proxy is pinned off: the call is to the loopback self-base, and routing a
// self-call through a corporate proxy would hang, then fail.
var apiToolClient = &http.Client{
	Timeout:   apiToolTimeout,
	Transport: &http.Transport{Proxy: nil},
}

// aiTools is the tool catalogue offered to the model each chat turn.
func (h *AIHandler) aiTools() []ai.Tool {
	return []ai.Tool{
		{
			Name: toolCwclockAPIName,
			Description: "Call cwmerch's own HTTP API (the shop: products, orders, customers, coupons, " +
				"reports, accounting exports, settings) AS THE SIGNED-IN USER, to ground every answer in real data. " +
				"It runs with the user's OWN permissions: a customer only reaches /v1/shop/* and their own " +
				"/v1/users/me/*; shop managers reach /v1/admin/*. A forbidden result means the user is not allowed: " +
				"say so and do not retry. Use GET to read. POST/PUT/PATCH/DELETE change the shop (create a product, " +
				"change an order status, refund, add a note, edit a coupon...): ONLY after you described the exact " +
				"change and the user explicitly agreed, and then pass confirmed=true — a write without it is refused. " +
				"Read-only POSTs (pricing a cart, testing a payment provider, testing a database connection for the " +
				"clone) need no confirmation. Cloning data between databases (MySQL/MariaDB <-> PostgreSQL, export or " +
				"import, administrators only) always starts with POST /v1/admin/clone/test, then the user's explicit yes, " +
				"then POST /v1/admin/clone with confirm=true, then GET /v1/admin/clone/job until it is done. " +
				"A PDF export (accounting turnover / balance / grand livre with ?format=pdf) comes back as a " +
				"temporary download link to give the user verbatim. The skill lists the useful paths.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"method": map[string]any{
						"type":        "string",
						"enum":        []string{"GET", "POST", "PUT", "PATCH", "DELETE"},
						"description": "GET to read (default). POST/PUT/PATCH/DELETE to change data, only once the user confirmed.",
					},
					"path": map[string]any{
						"type": "string",
						"description": "The API path, starting with '/v1/', with its own query, e.g. " +
							"'/v1/admin/orders/?status=processing', '/v1/admin/reports/summary?from=2026-01-01&to=2026-01-31', " +
							"'/v1/admin/accounting/ledger?year=2026&format=pdf'.",
					},
					"body": map[string]any{
						"type":        "object",
						"description": "JSON body for POST/PUT/PATCH. Omit for GET/DELETE.",
					},
					"confirmed": map[string]any{
						"type":        "boolean",
						"description": "true only when the user explicitly approved this exact write in the conversation.",
					},
				},
				"required": []string{"path"},
			},
		},
		{
			Name: toolSEOName,
			Description: "Run the SEO analysis (the classic WordPress SEO checks: focus keyphrase in title, introduction, meta description, slug, " +
				"subheadings and image alts, keyphrase density, title width, meta description length, text length, links, images, " +
				"product short description / SKU / GTIN) and the readability analysis (sentence and paragraph length, subheadings, " +
				"transition words, passive voice, Flesch reading ease) of a storefront page, as the signed-in shop manager. " +
				"Returns the page's SEO data (focus keyphrase, SEO title and meta description templates, robots, social), the resolved " +
				"head (title, description as Google shows them), the template variables and every assessment with its rating " +
				"(good / ok / bad). Use it to audit a product, a category, a tag, the home page or the shop page, then suggest concrete " +
				"improvements (an SEO title under ~60 characters starting with the keyphrase, a 120-156 character meta description " +
				"containing it, a better focus keyphrase, text changes...). To apply them, write with cwmerch_api PUT " +
				"/v1/admin/seo/products/{id} or /v1/admin/seo/terms/{product_cat|product_tag}/{id} (the full SEO object) or PUT " +
				"/v1/admin/products/{id} for the product's text, only after the user agreed.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind": map[string]any{"type": "string", "enum": []string{"product", "category", "tag", "home", "shop"},
						"description": "What to analyse (with id for product/category/tag). Omit when giving a path."},
					"id":   map[string]any{"type": "integer", "description": "The product's or term's id."},
					"path": map[string]any{"type": "string", "description": "Or the storefront path, e.g. '/product/oak-chair/'."},
				},
			},
		},
		{
			Name: toolUserCopyName,
			Description: "Administrators only. Copy an account of this shop to another cwmerch instance with the same password: this " +
				"instance sends the account (e-mail, names, role superuser/manager/customer, password hash) straight to the other " +
				"instance's POST /v1/admin/users/import, so the password hash is never shown. Needs the other instance's API address " +
				"(https://api.other-shop.tld) and the API key of one of ITS administrators, both given by the user — use that key for " +
				"this call only, never repeat nor keep it, and tell the user to revoke it afterwards. The account's MFA is not copied. " +
				"An account with this e-mail already there is refused (targetCode errors.duplicateEmail): ask the user, then retry with " +
				"update=true to give it this password and role. Describe the copy (account, role, target) and get an explicit yes first.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"email":     map[string]any{"type": "string", "description": "The account's e-mail on this instance."},
					"targetApi": map[string]any{"type": "string", "description": "The other instance's API address, https only."},
					"targetKey": map[string]any{"type": "string", "description": "An API key of an administrator of the other instance."},
					"update":    map[string]any{"type": "boolean", "description": "true: an existing account there takes the password and role."},
					"confirmed": map[string]any{"type": "boolean", "description": "true only when the user explicitly approved this copy."},
				},
				"required": []string{"email", "targetApi", "targetKey"},
			},
		},
		{
			Name: toolPreprodName,
			Description: "Shop managers. Read or switch the shop's preprod mode. On, the whole storefront (pages, catalogue, cart, " +
				"checkout, sitemap) is reserved to the shop's administrators (WordPress administrators and shop managers): signed-out " +
				"visitors only get the sign-in screen, any other account a 403 page, robots.txt disallows everything and nothing is " +
				"indexed; the back office is unchanged. Use it to prepare or check a shop (an import, a redesign) before opening it. " +
				"Without 'enabled', returns the current state. To switch, say what changes for visitors and get an explicit yes first.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"enabled":   map[string]any{"type": "boolean", "description": "true: turn the preprod mode on, false: off. Omit to read it."},
					"confirmed": map[string]any{"type": "boolean", "description": "true only when the user explicitly approved this switch."},
				},
			},
		},
		newsletterTool(),
	}
}

// runTool executes one tool call and returns its result as a JSON string. It never
// returns an error: a failed tool reports the failure to the model as data, so the
// agent loop and the chat carry on.
func (h *AIHandler) runTool(r *http.Request, toolKey string, call ai.ToolCall) string {
	switch call.Name {
	case toolCwclockAPIName:
		var args struct {
			Method    string          `json:"method"`
			Path      string          `json:"path"`
			Body      json.RawMessage `json:"body"`
			Confirmed bool            `json:"confirmed"`
		}
		_ = json.Unmarshal(call.Args, &args)
		m := strings.ToUpper(strings.TrimSpace(args.Method))
		if m != "" && m != http.MethodGet && !args.Confirmed && !(m == http.MethodPost && readOnlyPost(args.Path)) {
			return aiToolJSON(map[string]any{"error": "write refused: describe the exact change to the user, ask for their explicit " +
				"agreement, and only then call again with confirmed=true"})
		}
		return h.toolCwclockAPI(r, toolKey, args.Method, args.Path, args.Body)
	case toolSEOName:
		var args struct {
			Kind string `json:"kind"`
			ID   uint64 `json:"id"`
			Path string `json:"path"`
		}
		_ = json.Unmarshal(call.Args, &args)
		body, _ := json.Marshal(map[string]any{"kind": args.Kind, "id": args.ID, "path": args.Path})
		return h.toolCwclockAPI(r, toolKey, http.MethodPost, "/v1/admin/seo/analyze", body)
	case toolUserCopyName:
		var args struct {
			Email     string `json:"email"`
			TargetAPI string `json:"targetApi"`
			TargetKey string `json:"targetKey"`
			Update    bool   `json:"update"`
			Confirmed bool   `json:"confirmed"`
		}
		_ = json.Unmarshal(call.Args, &args)
		if !args.Confirmed {
			return aiToolJSON(map[string]any{"error": "copy refused: describe the account, its role and the target instance to the user, " +
				"ask for their explicit agreement, and only then call again with confirmed=true"})
		}
		body, _ := json.Marshal(map[string]any{"email": args.Email, "targetApi": args.TargetAPI, "targetKey": args.TargetKey, "update": args.Update})
		return h.toolCwclockAPI(r, toolKey, http.MethodPost, "/v1/admin/users/copy", body)
	case toolNewsletterName:
		return h.toolNewsletter(r, toolKey, call.Args)
	case toolPreprodName:
		var args struct {
			Enabled   *bool `json:"enabled"`
			Confirmed bool  `json:"confirmed"`
		}
		_ = json.Unmarshal(call.Args, &args)
		if args.Enabled == nil {
			return h.toolCwclockAPI(r, toolKey, http.MethodGet, "/v1/admin/shop-config", nil)
		}
		if !args.Confirmed {
			return aiToolJSON(map[string]any{"error": "switch refused: tell the user what changes for visitors (preprod on: storefront " +
				"for the shop's administrators only; off: open to everyone), ask for their explicit agreement, and only then call " +
				"again with confirmed=true"})
		}
		// a partial update of the shop config: only the switch changes
		body, _ := json.Marshal(map[string]any{"preprod": *args.Enabled})
		return h.toolCwclockAPI(r, toolKey, http.MethodPut, "/v1/admin/shop-config", body)
	default:
		return aiToolErrorJSON("unknown tool")
	}
}

// toolCwclockAPI performs one call against cwmerch's own API as the signed-in user
// and returns the response as a JSON string the model reads. It authenticates with
// toolKey, the short-lived ai-agent-* API key minted for this prompt (ai_tool_key.go)
// and sent as X-Api-Key — NEVER the caller's own credential (their session JWT or
// API key is not forwarded). The key belongs to the caller, so the API's own
// authorization decides what comes back: a manager reaches the admin endpoints, a
// customer is refused (403), surfaced here as data so the model says "you don't have
// permission". With no key (minting failed) the call is unauthenticated and refused
// (401) — fail closed. The path is pinned to this API (relative, under /v1/), so the
// key can never be pointed somewhere else. Every failure is returned as JSON, not an
// error, so a bad tool call never breaks the chat.
func (h *AIHandler) toolCwclockAPI(r *http.Request, toolKey, method, path string, body json.RawMessage) string {
	if h.apiBaseURL == "" {
		return aiToolJSON(map[string]any{"error": "cwmerch api access unavailable"})
	}

	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return aiToolJSON(map[string]any{"error": "method must be GET, POST, PUT, PATCH or DELETE"})
	}

	// The model supplies a server-relative path under /v1/ only. Reject anything that
	// could reach off this API — an absolute URL, a scheme, a protocol-relative
	// //host, or an opaque/host component.
	path = strings.TrimSpace(path)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return aiToolJSON(map[string]any{"error": "path must be an absolute path on this API, e.g. /v1/admin/orders/"})
	}
	parsed, err := url.Parse(path)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.Opaque != "" {
		return aiToolJSON(map[string]any{"error": "path must be a relative API path, not a full URL"})
	}
	if !strings.HasPrefix(parsed.EscapedPath(), "/v1/") {
		return aiToolJSON(map[string]any{"error": "path must start with /v1/"})
	}
	if strings.EqualFold(pathpkg.Clean(parsed.Path), externalPromptPath) {
		return aiToolJSON(map[string]any{"error": "this path isn't available to the assistant: the user opens the External prompt tab themself"})
	}

	requestURI := parsed.EscapedPath()
	if parsed.RawQuery != "" {
		requestURI += "?" + parsed.RawQuery
	}
	endpoint := strings.TrimRight(h.apiBaseURL, "/") + requestURI

	var reqBody io.Reader
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		if len(bytes.TrimSpace(body)) == 0 || !json.Valid(body) {
			body = json.RawMessage("{}")
		}
		reqBody = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(r.Context(), method, endpoint, reqBody)
	if err != nil {
		return aiToolJSON(map[string]any{"error": "could not build the request"})
	}
	// The prompt's own short-lived key, never the caller's credential (no
	// Authorization, no caller X-Api-Key is copied). No key: no credential (401).
	if toolKey != "" {
		req.Header.Set("X-Api-Key", toolKey)
	}
	if cid := r.Header.Get("X-Cid"); cid != "" {
		req.Header.Set("X-Cid", cid)
	}
	req.Header.Set("Accept", "application/json, application/pdf, text/csv, text/plain")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := apiToolClient.Do(req)
	if err != nil {
		return aiToolJSON(map[string]any{"error": "the cwmerch API could not be reached"})
	}
	defer resp.Body.Close()
	contentType := resp.Header.Get("Content-Type")

	if resp.StatusCode == http.StatusUnauthorized {
		if toolKey != "" {
			// The key was valid when minted: it was deleted (or expired) since,
			// most likely the user revoking the assistant's access mid-prompt.
			return aiToolJSON(map[string]any{
				"status": resp.StatusCode, "forbidden": true, "revoked": true,
				"note": toolKeyRevokedNote,
			})
		}
		return aiToolJSON(map[string]any{
			"status": resp.StatusCode, "forbidden": true,
			"note": "the assistant could not authenticate this call; tell the user the request could not " +
				"be made right now and do not retry",
		})
	}
	if resp.StatusCode == http.StatusForbidden {
		return aiToolJSON(map[string]any{
			"status": resp.StatusCode, "forbidden": true,
			"note": "the signed-in user is not allowed to do this; tell them they do not have " +
				"permission for it and do not retry",
		})
	}

	// A JSON/text body is read small — just enough to ground an answer. A generated
	// file (PDF/CSV) is binary and must be read whole so it can be parked for the
	// user to download, hence the larger cap when a download store is wired.
	binary := !aiLooksTextual(contentType)
	limit := int64(apiToolMaxBytes)
	if binary && h.downloads != nil && h.downloads.MaxBytes() > 0 {
		limit = h.downloads.MaxBytes()
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, limit))

	if binary || !utf8.Valid(raw) {
		return h.toolFileResult(r, method, resp.StatusCode, contentType, resp.Header.Get("Content-Disposition"), raw)
	}

	text, truncated := aiCapText(redactPasswordHashes(raw))
	return aiToolJSON(map[string]any{
		"status": resp.StatusCode, "contentType": contentType, "body": text, "truncated": truncated,
	})
}

// toolFileResult handles a binary (file) response — an invoice or an exported
// report PDF/CSV. When a download store is wired and the caller is known, it parks
// the bytes and hands the model a `downloadUrl` to post as a clickable link;
// otherwise it just names the file. Either way the model never sees the bytes.
func (h *AIHandler) toolFileResult(r *http.Request, method string, status int, contentType, disposition string, raw []byte) string {
	filename := aiDispositionFilename(disposition)
	result := map[string]any{"status": status, "contentType": contentType}
	if filename != "" {
		result["filename"] = filename
	}

	if status < 300 && len(raw) > 0 && h.downloads != nil {
		if userID, ok := aiUserID(r); ok {
			name := filename
			if name == "" {
				name = aiFallbackFilename(contentType)
			}
			if url, _, err := h.downloads.Save(r.Context(), userID, name, raw); err == nil {
				result["filename"] = name
				result["downloadUrl"] = url
				result["note"] = "a file was generated. Give the user this exact downloadUrl as a clickable " +
					"Markdown link — [" + name + "](" + url + ") — and tell them the link is temporary. " +
					"Never invent, alter or guess a download URL; only ever use one a tool returned."
				return aiToolJSON(result)
			}
		}
	}

	if method == http.MethodPost && status < 300 {
		result["note"] = "a file was generated; its name is the filename above " +
			"and it is available in the app. The file's contents are not shown here."
	} else {
		result["note"] = "binary response, not shown"
	}
	return aiToolJSON(result)
}

// aiLooksTextual is true for the content types whose body is worth returning
// verbatim (JSON, plain text, CSV, XML).
func aiLooksTextual(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "json") || strings.Contains(ct, "text") ||
		strings.Contains(ct, "csv") || strings.Contains(ct, "xml")
}

// aiCapText bounds one text field handed to the model, flagging when it was cut.
func aiCapText(b []byte) (string, bool) {
	if len(b) > apiToolTextCap {
		return string(b[:apiToolTextCap]), true
	}
	return string(b), false
}

// aiDispositionFilename pulls the filename out of a Content-Disposition header (e.g.
// `attachment; filename="2026-0001.pdf"`), so an invoice generation can be reported
// by its number. "" when there is none.
func aiDispositionFilename(disposition string) string {
	if disposition == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(disposition)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(params["filename"])
}

// aiFallbackFilename names a generated file when the response carried no
// Content-Disposition, from its content type.
func aiFallbackFilename(contentType string) string {
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "pdf"):
		return "document.pdf"
	case strings.Contains(ct, "csv"):
		return "export.csv"
	default:
		return "download"
	}
}

// aiToolJSON encodes a tool result; a marshalling failure still comes back as a JSON
// error the model can read.
func aiToolJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return aiToolErrorJSON("could not encode tool result")
	}
	return string(encoded)
}

// aiToolErrorJSON is a tool's failure, reported to the model as data.
func aiToolErrorJSON(message string) string {
	encoded, _ := json.Marshal(map[string]string{"error": message})
	return string(encoded)
}

// readOnlyPost tells the POSTs that change nothing (they only compute or
// check), which the assistant may run without asking for a confirmation.
func readOnlyPost(path string) bool {
	p := strings.TrimSpace(path)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimSuffix(p, "/")
	switch {
	case p == "/v1/shop/cart", p == "/v1/admin/clone/test", p == "/v1/admin/seo/analyze":
		return true
	case strings.HasPrefix(p, "/v1/admin/payment-providers/") && strings.HasSuffix(p, "/test") && strings.Count(p, "/") == 5:
		return true
	}
	return false
}

// passwordHashField matches a "passwordHash" JSON value (an account export).
var passwordHashField = regexp.MustCompile(`("passwordHash"\s*:\s*)"(?:[^"\\]|\\.)*"`)

// redactPasswordHashes hides password hashes from the model (an export read
// with cwmerch_api): copying an account goes through cwmerch_user_copy,
// server to server.
func redactPasswordHashes(raw []byte) []byte {
	return passwordHashField.ReplaceAll(raw, []byte(`$1"*******"`))
}

package handlers

// Testing an AI subscription and troubleshooting a failed save
// (global/ai-instruct-3): POST /v1/ai/connections/test sends one minimal request
// to the model with the values of the form (unsaved), and a failed test or save
// is logged and notified on Discord, every secret masked.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
)

// bearerPattern finds a Bearer token quoted in a body, to mask it.
var bearerPattern = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]+`)

// alertBodyLimit caps the response body quoted in a log line or a notice.
const alertBodyLimit = 2000

// aiTestPayload is a create/update payload plus the id of the edited
// subscription, whose stored secrets fill the blank ones.
type aiTestPayload struct {
	// ID is the edited subscription (optional): its stored API key/credentials,
	// P12 password and header values are used where the form left them blank.
	ID string `json:"id,omitempty"`
	aiConnectionPayload
}

// aiTestResponse is the outcome of a test: ok, the HTTP code, the duration, the
// endpoint and, on failure, the step (token | model) and the response body
// (secrets masked); request (and token_request) is the request sent, to
// reproduce it, the static secrets as placeholders.
type aiTestResponse struct {
	ai.ProbeResult
	CID string `json:"cid,omitempty"`
}

// TestConnection tests a subscription without saving it: validated like a save
// (same 400s), then one minimal prompt through the same code path as a chat.
// The provider's refusal is a 200 with ok=false: the test itself worked.
func (h *AIHandler) TestConnection(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	var p aiTestPayload
	if !decodeAIBody(w, r, &p) {
		return
	}
	connection, ok := h.normalize(w, r, p.aiConnectionPayload)
	if !ok {
		return
	}
	var stored models.AIConnection
	if id := strings.TrimSpace(p.ID); id != "" {
		owned, err := h.lookup().FindByID(r.Context(), id)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if owned.OwnerID != userID {
			writeError(w, http.StatusNotFound, "Connection not found", CodeNotFound)
			return
		}
		if owned.Provider != connection.Provider && connection.Token == "" && connection.Format == models.AIFormatLiteLLMOIDC {
			writeError(w, http.StatusBadRequest, "A key is required", codeAIKeyRequired)
			return
		}
		stored = owned
	}
	connection = store.KeepSecrets(connection, stored)
	connection.ID, connection.OwnerID = stored.ID, userID
	if connection.Token == "" && !models.KeyOptional(connection.Format) {
		writeError(w, http.StatusBadRequest, "A key is required", codeAIKeyRequired)
		return
	}
	if !validOIDC(w, connection, stored) {
		return
	}

	result := h.client.Probe(r.Context(), connection)
	mask := func(s string) string {
		s = redactAI(s, connection)
		for _, secret := range result.Secrets {
			if strings.TrimSpace(secret) != "" {
				s = strings.ReplaceAll(s, secret, "***")
			}
		}
		return bearerPattern.ReplaceAllString(s, "Bearer ***")
	}
	result.Body, result.Endpoint = mask(result.Body), mask(result.Endpoint)
	cid := requestCID(w, r)
	if !result.OK {
		h.alertFailure(fmt.Sprintf("[AI] :warning: %s — testing the AI subscription failed", actingEmail(r)), alertDetails{
			name: connection.Name, provider: connection.Provider, endpoint: result.Endpoint,
			step: result.Step, code: result.HTTPCode, body: result.Body, cid: cid,
		})
	}
	writeJSON(w, http.StatusOK, aiTestResponse{ProbeResult: result, CID: cid})
}

// alertDetails is what a failed test or save logs and notifies; every field is
// already masked. Never the request to reproduce.
type alertDetails struct {
	name, provider, endpoint, step, body, cid string
	code                                      *int
}

// alertFailure logs and notifies (Discord) a failed test or save.
func (h *AIHandler) alertFailure(title string, d alertDetails) {
	body := truncateRunes(strings.TrimSpace(d.body), alertBodyLimit)
	code := "none"
	if d.code != nil {
		code = strconv.Itoa(*d.code)
	}
	slog.Warn("ai: "+strings.TrimPrefix(title, "[AI] :warning: "), "name", d.name, "provider", d.provider,
		"endpoint", d.endpoint, "step", d.step, "http_code", code, "cid", d.cid, "body", body)
	var text strings.Builder
	text.WriteString(title)
	fmt.Fprintf(&text, "\nsubscription: %s (%s)", d.name, d.provider)
	if d.endpoint != "" {
		fmt.Fprintf(&text, "\nendpoint: %s", d.endpoint)
	}
	if d.step != "" {
		fmt.Fprintf(&text, "\nstep: %s", d.step)
	}
	fmt.Fprintf(&text, "\nhttp code: %s\ncid: %s", code, d.cid)
	if body != "" {
		fmt.Fprintf(&text, "\nbody: %s", body)
	}
	if h.alert != nil {
		h.alert(text.String())
		return
	}
	notifyDiscord(h.disc, text.String())
}

// watchSave runs a create/update and, when it is refused or fails, logs and
// notifies it with the subscription's name, provider and endpoint, the status
// and the error body (the payload's secrets masked).
func (h *AIHandler) watchSave(w http.ResponseWriter, r *http.Request, verb string, save http.HandlerFunc) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body", CodeInvalidRequestBody)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	rec := &statusRecorder{ResponseWriter: w}
	save(rec, r)
	if rec.status < http.StatusBadRequest || rec.status == http.StatusUnauthorized {
		return
	}
	var p aiConnectionPayload
	_ = json.Unmarshal(raw, &p)
	secrets := models.AIConnection{Token: p.Token, P12Password: p.P12Password}
	for _, header := range p.Headers {
		secrets.Headers = append(secrets.Headers, models.AIHeader{Name: header.Name, Value: header.Value})
	}
	code := rec.status
	h.alertFailure(fmt.Sprintf("[AI] :warning: %s — %s the AI subscription failed", actingEmail(r), verb), alertDetails{
		name: strings.TrimSpace(p.Name), provider: strings.TrimSpace(p.Provider),
		endpoint: redactAI(strings.TrimSpace(p.BaseURL), secrets), code: &code,
		body: bearerPattern.ReplaceAllString(redactAI(rec.body.String(), secrets), "Bearer ***"),
		cid:  requestCID(w, r),
	})
}

// statusRecorder keeps the status and the error body of a response.
type statusRecorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	if s.status >= http.StatusBadRequest && s.body.Len() < 64<<10 {
		s.body.Write(b)
	}
	return s.ResponseWriter.Write(b)
}

// requestCID is the request's correlation id.
func requestCID(w http.ResponseWriter, r *http.Request) string {
	return firstNonBlankStr(middleware.CIDFromContext(r.Context()), w.Header().Get("X-Cid"), r.Header.Get("X-Cid"))
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "... (truncated)"
}

package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"cwmerch-api/internal/assistant"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
)

// externalPromptTTL is the lifetime of the external prompt's API key.
const externalPromptTTL = 24 * time.Hour

// externalPromptPath serves the external prompt. It gives a working API key in
// clear: the assistant's tools can't call it (mcpAllowed refuses all of /v1/ai).
const externalPromptPath = "/v1/ai/prompt-template"

// promptKeyStore is what the external prompt needs from *store.ApiKeyStore.
type promptKeyStore interface {
	RenewPromptKey(ctx context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error)
}

// WithExternalPrompt wires the store of the external prompt's key and the
// public URL of the API, the one an external LLM calls.
func (h *AIHandler) WithExternalPrompt(keys promptKeyStore, publicURL string) *AIHandler {
	h.promptKeys = keys
	h.publicURL = strings.TrimRight(publicURL, "/")
	return h
}

type externalPromptResponse struct {
	Lng       string     `json:"lng"`
	Prompt    string     `json:"prompt"`
	KeyID     string     `json:"keyId"`
	KeyName   string     `json:"keyName"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// PromptTemplate is GET /v1/ai/prompt-template?lng=fr: the beginning of a
// prompt that lets any chat use the shop through the MCP server, with a new
// 24-hour API key of the caller. The previous prompt's key expires at once.
func (h *AIHandler) PromptTemplate(w http.ResponseWriter, r *http.Request) {
	userID, ok := aiUserID(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Authentication required", CodeInvalidCredentials)
		return
	}
	key, token, err := h.promptKeys.RenewPromptKey(r.Context(), userID, externalPromptTTL)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditApiKeyCreated, models.AuditSubjectApiKey, key.ID,
		map[string]any{"description": store.PromptKeyName})
	lng := assistant.PromptLanguage(r.URL.Query().Get("lng"))
	prompt, err := assistant.ExternalPrompt(lng, h.publicURL+"/v1/ai/mcp", token)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, externalPromptResponse{Lng: lng, Prompt: prompt, KeyID: key.ID, KeyName: key.Description, ExpiresAt: key.ExpiresAt})
}

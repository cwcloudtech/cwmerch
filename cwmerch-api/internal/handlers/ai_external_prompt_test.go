package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestApiKeyCreateRefusesTheExternalPromptName(t *testing.T) {
	h := NewApiKeyHandler(nil, nil)
	for _, name := range []string{"cwmerch-mcp-prompt", " CWMERCH-MCP-Prompt "} {
		w := httptest.NewRecorder()
		h.Create(w, httptest.NewRequest(http.MethodPost, "/v1/users/me/api-keys", strings.NewReader(`{"description":"`+name+`"}`)))
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), CodeApiKeyReservedPromptName) {
			t.Errorf("Create(%q) = %d %s; want 409 %s", name, w.Code, w.Body.String(), CodeApiKeyReservedPromptName)
		}
	}
}

// The prompt holds an API key in clear: neither the chat's tool nor MCP reach it.
func TestToolsCannotReadTheExternalPrompt(t *testing.T) {
	called := false
	api := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer api.Close()
	h := NewAIHandler(nil, nil, nil, api.URL, nil, nil)
	r := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)
	for _, p := range []string{externalPromptPath, externalPromptPath + "/", externalPromptPath + "?lng=fr", "/v1/ai/../ai/prompt-template", "/v1/ai//prompt-template", "/v1/ai/%70rompt-template"} {
		if out := h.toolCwclockAPI(r, "key", http.MethodGet, p, nil); called || !strings.Contains(out, "available to the assistant") {
			t.Errorf("%s: called=%v, answer %s", p, called, out)
		}
		if mcpAllowed(http.MethodGet, p) {
			t.Errorf("%s: allowed through MCP", p)
		}
	}
}

package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A plain litellm subscription: base URL and model required, the standard
// openai | anthropic (anything else refused), the key optional.
func TestLiteLLMValidation(t *testing.T) {
	h, _ := probeHandler(openAIStored)
	cases := []struct {
		name    string
		payload map[string]any
		code    string
	}{
		{"invalid standard", map[string]any{"provider": "litellm", "baseUrl": "https://gw.example.com", "model": "m", "standard": "gemini"}, codeAICredentials},
		{"no model", map[string]any{"provider": "litellm", "baseUrl": "https://gw.example.com"}, codeAIModel},
		{"no base URL", map[string]any{"provider": "litellm", "model": "m"}, codeAIBaseURL},
	}
	for _, c := range cases {
		w, out := probeCall(t, h, h.TestConnection, "u1", c.payload)
		if w.Code != 400 || out["i18n_code"] != c.code {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
}

// No key: the test goes through (no 400 "key required") without Authorization.
func TestLiteLLMTestWithoutKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok || r.URL.Path != "/v1/messages" {
			t.Errorf("path %s, headers %v", r.URL.Path, r.Header)
		}
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}]}`)
	}))
	defer srv.Close()
	h, _ := probeHandler(openAIStored)
	w, out := probeCall(t, h, h.TestConnection, "u1", map[string]any{"provider": "litellm", "baseUrl": srv.URL,
		"model": "m", "standard": "anthropic"})
	if w.Code != 200 || out["ok"] != true {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

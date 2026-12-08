package ai

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwmerch-api/internal/models"
)

// litellmServer answers both standards and records the last request.
func litellmServer(t *testing.T, seen *http.Request) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r.Clone(r.Context())
		if strings.HasSuffix(r.URL.Path, "/messages") {
			_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"pong"}}]}`)
	}))
}

func litellmConnection(base, standard, key string) models.AIConnection {
	return models.AIConnection{Provider: "litellm", Format: models.AIFormatLiteLLM, BaseURL: base,
		Model: "m", Standard: standard, Token: key}
}

// OpenAI standard: {base}/v1/chat/completions (one /v1, whatever the base
// ends with) and the key as a Bearer.
func TestLiteLLMOpenAI(t *testing.T) {
	var seen http.Request
	srv := litellmServer(t, &seen)
	defer srv.Close()
	for _, base := range []string{srv.URL, srv.URL + "/", srv.URL + "/v1", srv.URL + "/v1/"} {
		answer, err := New().Ask(t.Context(), litellmConnection(base, models.AIStandardOpenAI, "sk-gw"), Request{
			Messages: []Turn{TurnOf(models.AIChatRoleUser, "ping")}})
		if err != nil || answer.Message != "pong" {
			t.Fatalf("%s: %v %+v", base, err, answer)
		}
		if seen.URL.Path != "/v1/chat/completions" || seen.Header.Get("Authorization") != "Bearer sk-gw" {
			t.Errorf("%s: path %s, headers %v", base, seen.URL.Path, seen.Header)
		}
	}
}

// Anthropic standard: {base}/v1/messages, anthropic-version, the key as a
// Bearer (not x-api-key).
func TestLiteLLMAnthropic(t *testing.T) {
	var seen http.Request
	srv := litellmServer(t, &seen)
	defer srv.Close()
	answer, err := New().Ask(t.Context(), litellmConnection(srv.URL, models.AIStandardAnthropic, "sk-gw"), Request{
		Messages: []Turn{TurnOf(models.AIChatRoleUser, "ping")}})
	if err != nil || answer.Message != "pong" {
		t.Fatalf("%v %+v", err, answer)
	}
	if seen.URL.Path != "/v1/messages" || seen.Header.Get("Authorization") != "Bearer sk-gw" ||
		seen.Header.Get("anthropic-version") == "" || seen.Header.Get("x-api-key") != "" {
		t.Errorf("path %s, headers %v", seen.URL.Path, seen.Header)
	}
}

// No key: no Authorization header at all, for both standards; the extra
// headers carry the gateway's own authentication.
func TestLiteLLMNoKeyNoAuthorization(t *testing.T) {
	var seen http.Request
	srv := litellmServer(t, &seen)
	defer srv.Close()
	for _, standard := range []string{models.AIStandardOpenAI, models.AIStandardAnthropic} {
		connection := litellmConnection(srv.URL, standard, "")
		connection.Headers = []models.AIHeader{{Name: "x-litellm-api-key", Value: "gw-key"}}
		if !connection.Configured() {
			t.Fatalf("%s: a litellm connection without key is configured", standard)
		}
		if _, err := New().Ask(t.Context(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "ping")}}); err != nil {
			t.Fatalf("%s: %v", standard, err)
		}
		if _, ok := seen.Header["Authorization"]; ok || seen.Header.Get("x-litellm-api-key") != "gw-key" {
			t.Errorf("%s: headers %v", standard, seen.Header)
		}
	}
	// The other providers still need their key.
	if (models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI, BaseURL: srv.URL}).Configured() {
		t.Error("an openai connection without key must not be configured")
	}
}

// The connection test shows the key as a placeholder.
func TestLiteLLMProbeMasksKey(t *testing.T) {
	var seen http.Request
	srv := litellmServer(t, &seen)
	defer srv.Close()
	result := New().Probe(t.Context(), litellmConnection(srv.URL, models.AIStandardOpenAI, "sk-gw-secret"))
	if !result.OK || result.Request == nil || result.Request.Headers["Authorization"] != "Bearer "+PlaceholderAPIKey ||
		result.Request.URL != srv.URL+"/v1/chat/completions" {
		t.Fatalf("result = %+v", result)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "sk-gw-secret") || len(result.Secrets) != 0 {
		t.Errorf("secret leaked: %s", raw)
	}
}

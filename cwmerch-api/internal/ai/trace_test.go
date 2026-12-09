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

// A failed traced prompt: the model request as sent, every secret masked.
func TestTraceReproduceModelFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"boom"}`)
	}))
	defer srv.Close()
	connection := models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI, BaseURL: srv.URL, Model: "gpt",
		Token: "sk-secret-key-123", Headers: []models.AIHeader{{Name: "X-Tenant", Value: "tenant-secret"}}}
	ctx, trace := WithTrace(t.Context())
	trace.AddSecret("cwmerch_tool_key_42")
	_, err := New().Ask(ctx, connection, Request{
		System: "Call with Bearer mcp-token-9999abc; Bearer authentication is used.",
		Messages: []Turn{TurnOf(models.AIChatRoleUser, "hello"),
			{Role: models.AIChatRoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: "mcp",
				Args: json.RawMessage(`{"path":"/x","api_key":"tool-arg-secret-1"}`)}}},
			{Role: RoleTool, ToolCallID: "c1", ToolName: "mcp",
				Text: `{"access_token":"tool-result-secret-2","key":"cwmerch_tool_key_42","echo":"tenant-secret","url":"https://g/x?key=AIzaQuery1"}`}},
		Tools: []Tool{{Name: "mcp", Description: "token: sk-secret-key-123", Parameters: map[string]any{"type": "object"}}},
	})
	if err == nil {
		t.Fatal("expected a failure")
	}
	req, tokenReq := trace.Reproduce(connection)
	if req == nil || tokenReq != nil {
		t.Fatalf("request = %+v / %+v", req, tokenReq)
	}
	if req.Headers["Authorization"] != "Bearer "+Mask || req.Headers["X-Tenant"] != Mask || req.Headers["Content-Type"] != "application/json" {
		t.Errorf("headers = %v", req.Headers)
	}
	if req.URL != srv.URL+"/chat/completions" || req.Method != "POST" {
		t.Errorf("url = %s %s", req.Method, req.URL)
	}
	raw, _ := json.Marshal(req)
	for _, secret := range []string{"sk-secret-key-123", "tenant-secret", "cwmerch_tool_key_42", "mcp-token-9999abc",
		"tool-arg-secret-1", "tool-result-secret-2", "AIzaQuery1"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%s leaked: %s", secret, raw)
		}
	}
	for _, kept := range []string{`"model":"gpt"`, "hello", "Bearer authentication", `\"path\":\"/x\"`, `"name":"mcp"`} {
		if !strings.Contains(req.Body, kept) {
			t.Errorf("%s missing from the body: %s", kept, req.Body)
		}
	}
	if len(req.HeaderOrder) != len(req.Headers) || req.HeaderOrder[len(req.HeaderOrder)-1] != "X-Tenant" {
		t.Errorf("header order = %v", req.HeaderOrder)
	}
}

// A key in the query string (Gemini) is masked.
func TestTraceReproduceQueryKey(t *testing.T) {
	if got := maskURL("https://g.test/v1/models/m:generateContent?alt=sse&key=AIza-secret", nil); got !=
		"https://g.test/v1/models/m:generateContent?alt=sse&key="+Mask {
		t.Errorf("url = %s", got)
	}
}

// The OIDC token request failed: it is the one to reproduce, the signed
// assertion masked.
func TestTraceReproduceTokenFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
	}))
	defer srv.Close()
	connection := models.AIConnection{ID: "trace-token-error", Provider: "litellm-oidc-pkjwt",
		Format: models.AIFormatLiteLLMOIDC, BaseURL: srv.URL, Model: "m", Token: pemCredentials(t),
		ClientID: "client", KeyID: "kid", TokenURL: srv.URL + "/token", Standard: models.AIStandardOpenAI}
	ctx, trace := WithTrace(t.Context())
	if _, err := New().Ask(ctx, connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}); err == nil {
		t.Fatal("expected a failure")
	}
	req, tokenReq := trace.Reproduce(connection)
	if req != nil || tokenReq == nil || tokenReq.URL != srv.URL+"/token" {
		t.Fatalf("request = %+v / %+v", req, tokenReq)
	}
	if !strings.Contains(tokenReq.Body, "client_assertion="+Mask) || strings.Contains(tokenReq.Body, "client_assertion=ey") ||
		!strings.Contains(tokenReq.Body, "grant_type=client_credentials") {
		t.Errorf("token body = %s", tokenReq.Body)
	}
}

// No trace, nothing sent: no request.
func TestTraceNothingSent(t *testing.T) {
	var none *Trace
	if a, b := none.Reproduce(models.AIConnection{}); a != nil || b != nil {
		t.Error("nil trace")
	}
	_, trace := WithTrace(t.Context())
	if a, b := trace.Reproduce(models.AIConnection{}); a != nil || b != nil {
		t.Error("empty trace")
	}
}

func TestMaskBodySecretFields(t *testing.T) {
	body := `{"password": "p@ss-1", "max_tokens":10, "token":"abc", "props":{"secret":{"type":"string"}},` +
		`"args":"{\"x-auth-token\":\"esc-secret\",\"q\":\"v\"}"}`
	got := MaskBody(body, nil)
	if strings.Contains(got, "p@ss-1") || strings.Contains(got, `"abc"`) || strings.Contains(got, "esc-secret") ||
		!strings.Contains(got, `"max_tokens":10`) || !strings.Contains(got, `"secret":{"type":"string"}`) ||
		!strings.Contains(got, `\"q\":\"v\"`) {
		t.Errorf("masked = %s", got)
	}
}

// Secret fields nested two JSON strings deep, a value ending with an escaped
// backslash or holding an escaped quote.
func TestMaskBodyNestedFields(t *testing.T) {
	inner, _ := json.Marshal(map[string]string{"token": `deep"secret`, "q": "v"})
	middle, _ := json.Marshal(map[string]string{"body": string(inner)})
	outer, _ := json.Marshal(map[string]any{"content": string(middle), "password": `ends\`, "after": "kept"})
	got := MaskBody(string(outer), nil)
	if strings.Contains(got, "deep") || strings.Contains(got, "secret") || strings.Contains(got, "ends") ||
		!strings.Contains(got, `"after":"kept"`) || !strings.Contains(got, "q") {
		t.Errorf("masked = %s", got)
	}
	var check map[string]any
	if err := json.Unmarshal([]byte(got), &check); err != nil {
		t.Errorf("no longer JSON: %v %s", err, got)
	}
}

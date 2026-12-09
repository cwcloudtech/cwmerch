package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/trace/noop"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
)

// global/ai-instruct-5: a chat prompt failing upstream answers with the request
// to reproduce it, every secret masked (the API key, the extra header's value,
// the per-prompt ai-agent tool key and the secret fields of the tools payload),
// and neither the log nor the [ERROR] alert carry it.
func TestChatFailureRequestToReproduce(t *testing.T) {
	const (
		apiKey      = "sk-provider-secret-1"
		headerValue = "gateway-header-secret"
		mcpToken    = "mcp-token-777secret"
	)
	// cwmerch's own API, answering the tool call with what a tool result may
	// carry: the tool key, a token, the extra header's value.
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"`+r.Header.Get("X-Api-Key")+`","access_token":"`+mcpToken+`","note":"`+headerValue+`"}`)
	}))
	defer apiSrv.Close()
	var mu sync.Mutex
	round := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		round++
		n := round
		mu.Unlock()
		if n > 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"boom"}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function",`+
			`"function":{"name":"cwmerch_api","arguments":"{\"path\":\"/v1/admin/products/\"}"}}]}}]}`)
	}))
	defer provider.Close()

	h := NewAIHandler(nil, nil, nil, apiSrv.URL, nil, nil)
	h.WithToolKeys(&fakeToolKeys{}, 0)
	connection := models.AIConnection{Provider: "openai", BaseURL: provider.URL, Token: apiKey, Model: "m",
		Headers: []models.AIHeader{{Name: "X-Gateway", Value: headerValue}}}

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	var alerts []string
	onError := func(method, route string, status int, cid, detail string) {
		alerts = append(alerts, method+" "+route+" "+cid+" "+detail)
	}
	chat := middleware.Instrument(noop.NewTracerProvider().Tracer("test"), slog.Default(), nil, onError)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.answerTraced(w, r, "42", connection, ai.Request{
				Messages: []ai.Turn{ai.TurnOf(models.AIChatRoleUser, "list my products")}})
		}))
	w := httptest.NewRecorder()
	chat.ServeHTTP(w, callerRequest())

	if w.Code != http.StatusBadGateway {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var got struct {
		Detail       aiErrorDetail    `json:"detail"`
		Request      *ai.ReproRequest `json:"request"`
		TokenRequest *ai.ReproRequest `json:"token_request"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	req := got.Request
	if req == nil || got.TokenRequest != nil || got.Detail.Status != 500 {
		t.Fatalf("answer = %s", w.Body.String())
	}
	if req.Method != "POST" || req.URL != provider.URL+"/chat/completions" ||
		req.Headers["Authorization"] != "Bearer "+ai.Mask || req.Headers["X-Gateway"] != ai.Mask {
		t.Errorf("request = %+v", req)
	}
	// the failing call is the second round: it carries the tool call and its result
	if !strings.Contains(req.Body, "list my products") || !strings.Contains(req.Body, `"name":"cwmerch_api"`) ||
		!strings.Contains(req.Body, `key\\\":\\\"`+ai.Mask) || !strings.Contains(req.Body, `access_token\\\":\\\"`+ai.Mask) {
		t.Errorf("body = %s", req.Body)
	}
	for _, secret := range []string{apiKey, headerValue, mcpToken, mintedToken} {
		if strings.Contains(w.Body.String(), secret) {
			t.Errorf("%s leaked in the answer: %s", secret, w.Body.String())
		}
	}
	// never logged nor notified
	trail := logs.String() + strings.Join(alerts, "\n")
	if len(alerts) != 1 {
		t.Errorf("alerts = %v", alerts)
	}
	for _, s := range []string{"list my products", `"messages"`, ai.Mask, apiKey, headerValue, mintedToken, mcpToken} {
		if strings.Contains(trail, s) {
			t.Errorf("%q in the logs/alert: %s", s, trail)
		}
	}
}

// A failure with nothing sent upstream carries no request, nor does a visitor's.
func TestNoRequestToReproduce(t *testing.T) {
	h := &AIHandler{}
	connection := models.AIConnection{Provider: "openai", Model: "m", Token: "sk-x"}
	r := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)
	_, trace := ai.WithTrace(r.Context())
	w := httptest.NewRecorder()
	h.writeProviderErrorTrace(w, r, connection, ai.ErrOIDCCredentials{Reason: "bad"}, true, trace)
	if strings.Contains(w.Body.String(), `"request"`) || strings.Contains(w.Body.String(), "token_request") {
		t.Errorf("answer = %s", w.Body.String())
	}

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer provider.Close()
	connection.BaseURL = provider.URL
	ctx, trace := ai.WithTrace(r.Context())
	_, err := ai.New().Ask(ctx, connection, ai.Request{Messages: []ai.Turn{ai.TurnOf(models.AIChatRoleUser, "hi")}})
	w = httptest.NewRecorder()
	h.writeProviderErrorTrace(w, r, connection, err, false, trace)
	if strings.Contains(w.Body.String(), `"request"`) {
		t.Errorf("visitor answer = %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	h.writeProviderErrorTrace(w, r, connection, err, true, trace)
	if !strings.Contains(w.Body.String(), `"request"`) {
		t.Errorf("manager answer = %s", w.Body.String())
	}
}

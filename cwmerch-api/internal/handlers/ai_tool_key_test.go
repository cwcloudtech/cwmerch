package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
)

const (
	callerJWT    = "Bearer caller-session-jwt"
	callerAPIKey = "cwmerch_caller_own_key"
	mintedToken  = "cwmerch_minted_tool_key"
)

// fakeToolKeys records what the per-prompt key flow does to the store.
type fakeToolKeys struct {
	mu        sync.Mutex
	calls     []string
	ttl       time.Duration
	userID    string
	createErr error
	deleted   []string
	// gone: the user already deleted the key (the store answers nil for it)
	gone bool
}

func (f *fakeToolKeys) PurgeExpiredToolKeys(_ context.Context, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "purge:"+userID)
	return nil
}

func (f *fakeToolKeys) CreateToolKey(_ context.Context, userID string, ttl time.Duration) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "create:"+userID)
	f.ttl, f.userID = ttl, userID
	if f.createErr != nil {
		return "", "", f.createErr
	}
	return "key-1", mintedToken, nil
}

func (f *fakeToolKeys) DeleteToolKey(ctx context.Context, userID, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	f.calls = append(f.calls, "delete:"+userID+":"+id)
	if f.gone {
		return nil
	}
	f.deleted = append(f.deleted, id)
	return nil
}

// toolAPI stands in for cwmerch's own API: it records the credentials each tool
// call came with and answers 401 without the minted key.
type toolAPI struct {
	// revoked: the minted key was deleted by the user mid-prompt, every call 401s
	revoked bool
	mu      sync.Mutex
	apiKeys []string
	auths   []string
}

func (a *toolAPI) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.apiKeys = append(a.apiKeys, r.Header.Get("X-Api-Key"))
		a.auths = append(a.auths, r.Header.Get("Authorization"))
		a.mu.Unlock()
		if a.revoked || r.Header.Get("X-Api-Key") != mintedToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"products":[]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeProvider is an OpenAI-compatible model: first a cwmerch_api tool call, then
// either prose or (failAfterTool) a refusal.
func fakeProvider(t *testing.T, failAfterTool bool, toolResults *[]string) *httptest.Server {
	var mu sync.Mutex
	round := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		round++
		n := round
		mu.Unlock()
		if n > 1 {
			var body struct {
				Messages []struct {
					Role    string `json:"role"`
					Content any    `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, m := range body.Messages {
				if m.Role == "tool" {
					s, _ := m.Content.(string)
					*toolResults = append(*toolResults, s)
				}
			}
			if failAfterTool {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"boom"}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"done"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function",` +
			`"function":{"name":"cwmerch_api","arguments":"{\"path\":\"/v1/admin/products/\"}"}}]}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// callerRequest is a chat request authenticated with BOTH of the caller's own
// credentials, so a forward of either would show.
func callerRequest() *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)
	r.Header.Set("Authorization", callerJWT)
	r.Header.Set("X-Api-Key", callerAPIKey)
	return r
}

func runPrompt(t *testing.T, keys *fakeToolKeys, ttl time.Duration, failAfterTool bool) (*toolAPI, []string, error) {
	t.Helper()
	return runPromptWith(t, &toolAPI{}, keys, ttl, failAfterTool)
}

func runPromptWith(t *testing.T, api *toolAPI, keys *fakeToolKeys, ttl time.Duration, failAfterTool bool) (*toolAPI, []string, error) {
	t.Helper()
	apiSrv := api.server(t)
	var toolResults []string
	provider := fakeProvider(t, failAfterTool, &toolResults)

	h := NewAIHandler(nil, nil, nil, apiSrv.URL, nil, nil)
	if keys != nil {
		h.WithToolKeys(keys, ttl)
	}
	connection := models.AIConnection{Provider: "openai", BaseURL: provider.URL, Token: "provider-token", Model: "m"}
	_, err := h.runAgent(callerRequest(), "42", connection, ai.Request{
		Messages: []ai.Turn{ai.TurnOf(models.AIChatRoleUser, "list my products")},
	})
	return api, toolResults, err
}

func TestToolKeyMintedWithTTLAndDeletedAfterSuccess(t *testing.T) {
	keys := &fakeToolKeys{}
	api, _, err := runPrompt(t, keys, 3*time.Hour, false)
	if err != nil {
		t.Fatalf("runAgent: %v", err)
	}
	want := []string{"purge:42", "create:42", "delete:42:key-1"}
	if strings.Join(keys.calls, ",") != strings.Join(want, ",") {
		t.Fatalf("store calls = %v; want %v (purge the leftovers, mint, delete once answered)", keys.calls, want)
	}
	if keys.ttl != 3*time.Hour {
		t.Errorf("ttl = %v; want 3h", keys.ttl)
	}
	if len(api.apiKeys) != 1 || api.apiKeys[0] != mintedToken {
		t.Errorf("tool call X-Api-Key = %v; want the minted key", api.apiKeys)
	}
}

func TestToolKeyDefaultTTLIsTwoHours(t *testing.T) {
	keys := &fakeToolKeys{}
	if _, _, err := runPrompt(t, keys, 0, false); err != nil {
		t.Fatalf("runAgent: %v", err)
	}
	if keys.ttl != 2*time.Hour {
		t.Errorf("ttl = %v; want the 2h default", keys.ttl)
	}
}

func TestToolKeyDeletedAfterProviderError(t *testing.T) {
	keys := &fakeToolKeys{}
	_, _, err := runPrompt(t, keys, time.Hour, true)
	if err == nil {
		t.Fatal("runAgent: want the provider's error")
	}
	if len(keys.deleted) != 1 || keys.deleted[0] != "key-1" {
		t.Errorf("deleted = %v; want the key deleted after a failed prompt", keys.deleted)
	}
}

func TestToolKeyDeletedAfterPanic(t *testing.T) {
	keys := &fakeToolKeys{}
	h := NewAIHandler(nil, nil, nil, "http://127.0.0.1:0", nil, nil).WithToolKeys(keys, time.Hour)
	func() {
		defer func() { _ = recover() }()
		_, release := h.mintToolKey(context.Background(), "42")
		defer release()
		panic("tool blew up")
	}()
	if len(keys.deleted) != 1 {
		t.Errorf("deleted = %v; want the key deleted even on a panic", keys.deleted)
	}
}

func TestToolKeyDeletedEvenWhenRequestCancelled(t *testing.T) {
	keys := &fakeToolKeys{}
	h := NewAIHandler(nil, nil, nil, "http://127.0.0.1:0", nil, nil).WithToolKeys(keys, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	_, release := h.mintToolKey(ctx, "42")
	cancel()
	release()
	if len(keys.deleted) != 1 {
		t.Errorf("deleted = %v; want the key deleted after the client went away", keys.deleted)
	}
}

func TestToolCallsNeverCarryTheCallersCredential(t *testing.T) {
	api, _, err := runPrompt(t, &fakeToolKeys{}, time.Hour, false)
	if err != nil {
		t.Fatalf("runAgent: %v", err)
	}
	for i := range api.apiKeys {
		if api.apiKeys[i] == callerAPIKey || api.auths[i] != "" {
			t.Errorf("tool call %d carried the caller's credential (X-Api-Key %q, Authorization %q)", i, api.apiKeys[i], api.auths[i])
		}
	}
}

func TestToolKeyMintFailureFailsClosed(t *testing.T) {
	for name, keys := range map[string]*fakeToolKeys{
		"mint error":     {createErr: errors.New("db down")},
		"no store wired": nil,
	} {
		t.Run(name, func(t *testing.T) {
			api, toolResults, err := runPrompt(t, keys, time.Hour, false)
			if err != nil {
				t.Fatalf("runAgent: %v", err)
			}
			if len(api.apiKeys) != 1 || api.apiKeys[0] != "" || api.auths[0] != "" {
				t.Fatalf("tool call credentials = X-Api-Key %v, Authorization %v; want none at all", api.apiKeys, api.auths)
			}
			if len(toolResults) != 1 || !strings.Contains(toolResults[0], `"status":401`) {
				t.Errorf("tool result = %v; want the 401 relayed to the model as data", toolResults)
			}
			if keys != nil && len(keys.deleted) != 0 {
				t.Errorf("deleted = %v; nothing was minted", keys.deleted)
			}
		})
	}
}

// A user can't create a key under the assistant's reserved ai-agent- prefix
// (those are hidden from the listing and purged).
func TestApiKeyCreateRefusesTheToolKeyPrefix(t *testing.T) {
	h := NewApiKeyHandler(nil, nil)
	r := httptest.NewRequest(http.MethodPost, "/v1/users/me/api-keys", strings.NewReader(`{"description":"ai-agent-abc123"}`))
	w := httptest.NewRecorder()
	h.Create(w, r)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), CodeApiKeyReservedDescription) {
		t.Errorf("Create(ai-agent-abc123) = %d %s; want 400 %s", w.Code, w.Body.String(), CodeApiKeyReservedDescription)
	}
}

// The user deleted the agent's key mid-prompt: the next tool call 401s and the
// model is told the key was revoked, to stop and say so — not to retry.
func TestToolKeyRevokedMidPromptNote(t *testing.T) {
	keys := &fakeToolKeys{gone: true}
	_, toolResults, err := runPromptWith(t, &toolAPI{revoked: true}, keys, time.Hour, false)
	if err != nil {
		t.Fatalf("runAgent: %v", err)
	}
	if len(toolResults) != 1 {
		t.Fatalf("tool results = %v; want one", toolResults)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(toolResults[0]), &result); err != nil {
		t.Fatalf("tool result %q: %v", toolResults[0], err)
	}
	note, _ := result["note"].(string)
	if result["revoked"] != true || !strings.Contains(note, "revoked") || !strings.Contains(note, "do not retry") ||
		!strings.Contains(note, "stop calling") {
		t.Errorf("tool result = %v; want the revoked-key note", result)
	}
}

// The deferred delete of a key the user already deleted is silent (no error or
// warning in the logs).
func TestToolKeyAlreadyDeletedIsNotAnError(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	keys := &fakeToolKeys{gone: true}
	h := NewAIHandler(nil, nil, nil, "http://127.0.0.1:0", nil, nil).WithToolKeys(keys, time.Hour)
	_, release := h.mintToolKey(context.Background(), "42")
	release()
	if strings.Contains(logs.String(), "level=ERROR") || strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("logs = %q; want nothing above DEBUG for an already-deleted key", logs.String())
	}
}

// fakeApiKeys is the API keys screen's store.
type fakeApiKeys struct {
	keys    []models.ApiKey
	deleted []string
}

func (f *fakeApiKeys) ListByUser(context.Context, string) ([]models.ApiKey, error) {
	return f.keys, nil
}
func (f *fakeApiKeys) Create(context.Context, string, string, *time.Time) (models.ApiKey, string, error) {
	return models.ApiKey{}, "", errors.New("not used")
}
func (f *fakeApiKeys) Delete(_ context.Context, _ string, id string) error {
	f.deleted = append(f.deleted, id)
	return nil
}

// The agent's keys are listed (flagged aiAgent) and the user deletes one with
// the normal endpoint, even while the assistant is still answering.
func TestApiKeysListAndDeleteTheAgentKey(t *testing.T) {
	exp := time.Now().Add(2 * time.Hour)
	agent := models.ApiKey{ID: "k-agent", Description: "ai-agent-a1b2c3", ExpiresAt: &exp,
		AIAgent: store.IsToolKeyName("ai-agent-a1b2c3")}
	keys := &fakeApiKeys{keys: []models.ApiKey{{ID: "k-user", Description: "backup script"}, agent}}
	h := NewApiKeyHandler(keys, nil)

	w := httptest.NewRecorder()
	h.List(w, httptest.NewRequest(http.MethodGet, "/v1/users/me/api-keys", nil))
	var listed []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil || len(listed) != 2 {
		t.Fatalf("List = %d %s; want both keys", w.Code, w.Body.String())
	}
	if listed[1]["description"] != "ai-agent-a1b2c3" || listed[1]["aiAgent"] != true || listed[1]["expiresAt"] == nil {
		t.Errorf("agent key listed as %v; want it shown, flagged aiAgent, with its expiration", listed[1])
	}
	if _, flagged := listed[0]["aiAgent"]; flagged {
		t.Errorf("user key listed as %v; want no aiAgent flag", listed[0])
	}

	r := httptest.NewRequest(http.MethodDelete, "/v1/users/me/api-keys/k-agent", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "k-agent")
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
	w = httptest.NewRecorder()
	h.Delete(w, r)
	if w.Code != http.StatusOK || len(keys.deleted) != 1 || keys.deleted[0] != "k-agent" {
		t.Errorf("Delete(agent key) = %d, deleted %v; want 200 and the key deleted", w.Code, keys.deleted)
	}
}

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/models"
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
	f.deleted = append(f.deleted, id)
	return nil
}

// toolAPI stands in for cwmerch's own API: it records the credentials each tool
// call came with and answers 401 without the minted key.
type toolAPI struct {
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
		if r.Header.Get("X-Api-Key") != mintedToken {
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
	api := &toolAPI{}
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

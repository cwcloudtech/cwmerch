package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwmerch-api/internal/authtoken"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/utils"
)

func mcpPost(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	(&AIHandler{Version: "1.2.3"}).MCP(w, httptest.NewRequest(http.MethodPost, "/v1/ai/mcp", strings.NewReader(body)))
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestMCPProtocol(t *testing.T) {
	code, out := mcpPost(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	res, _ := out["result"].(map[string]any)
	if code != 200 || res["protocolVersion"] != "2025-03-26" {
		t.Errorf("initialize: %d %v", code, out)
	}
	if code, _ := mcpPost(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Errorf("notification: %d", code)
	}
	_, out = mcpPost(t, `{"jsonrpc":"2.0","id":"a","method":"tools/list"}`)
	names := ""
	for _, x := range out["result"].(map[string]any)["tools"].([]any) {
		names += x.(map[string]any)["name"].(string) + " "
	}
	if names != "cwmerch_skill cwmerch_api cwmerch_seo_analyze cwmerch_user_copy cwmerch_preprod cwmerch_newsletter " || out["id"] != "a" {
		t.Errorf("tools: %s %v", names, out["id"])
	}
	for _, body := range []string{`{"jsonrpc":"2.0","id":1,"method":"nope"}`, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x"}}`, `{"id":1,"method":"ping"}`, `{`} {
		if _, out := mcpPost(t, body); out["error"] == nil {
			t.Errorf("%s: %v", body, out)
		}
	}
	// no signed-in user: no tool runs
	_, out = mcpPost(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"cwmerch_api","arguments":{"path":"/v1/shop/settings"}}}`)
	if out["result"].(map[string]any)["isError"] != true {
		t.Errorf("anonymous: %v", out)
	}
}

func TestMCPAllowed(t *testing.T) {
	for in, want := range map[string]bool{
		"GET /v1/admin/orders/?x=1": true, "POST /v1/admin/products/": true, "GET /v1/users/me/api-keys": true,
		"POST /v1/users/me/api-keys": false, "DELETE /v1/users/me/api-keys/3": false, "POST /v1/users/me/api%2Dkeys": false,
		"POST /v1/shop/../users/me/api-keys": false, "POST /v1/ai/chat": false, "GET /v1/ai/connections/": false, "POST /v1/ai/mcp": false,
	} {
		method, path, _ := strings.Cut(in, " ")
		if got := mcpAllowed(method, path); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
}

func TestMCPBearerKey(t *testing.T) {
	for auth, want := range map[string][2]string{"Bearer cwm_abc": {"cwm_abc", ""}, "Bearer a.b.c": {"", "Bearer a.b.c"}, "": {"", ""}} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		MCPBearerKey(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if got := [2]string{r.Header.Get("X-Api-Key"), r.Header.Get("Authorization")}; got != want {
				t.Errorf("%q: %v", auth, got)
			}
		})).ServeHTTP(httptest.NewRecorder(), r)
	}
}

// oneKey knows a single API key, of user 7.
type oneKey struct{}

func (oneKey) VerifyHash(_ context.Context, hash string) (string, error) {
	if hash == utils.HashToken(callerAPIKey) {
		return "7", nil
	}
	return "", errors.New("unknown key")
}

// The same identities as the rest of the API, and the chat's harness: a
// temporary key of the caller, deleted after the call; never their credential.
func TestMCPAuthAndHarness(t *testing.T) {
	api := &toolAPI{}
	keys := &fakeToolKeys{}
	h := &AIHandler{apiBaseURL: api.server(t).URL}
	h.WithToolKeys(keys, 0)
	srv := MCPBearerKey(middleware.Auth("test-secret", oneKey{})(http.HandlerFunc(h.MCP)))
	call := func(headers map[string]string, args string) (int, string, bool) {
		r := httptest.NewRequest(http.MethodPost, "/v1/ai/mcp", strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"cwmerch_api","arguments":`+args+`}}`))
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		var out struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		text := ""
		if len(out.Result.Content) > 0 {
			text = out.Result.Content[0].Text
		}
		return w.Code, text, out.Result.IsError
	}
	session, err := authtoken.Generate("test-secret", "7")
	if err != nil {
		t.Fatal(err)
	}
	const read = `{"path":"/v1/admin/products/"}`
	for name, headers := range map[string]map[string]string{"none": {}, "bad key": {"X-Api-Key": "x"}, "bad bearer": {"Authorization": "Bearer x"},
		"bad jwt": {"Authorization": "Bearer a.b.c"}, "bad key beats a good jwt": {"X-Api-Key": "x", "Authorization": "Bearer " + session}} {
		if code, _, _ := call(headers, read); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, code)
		}
	}
	if len(api.apiKeys) != 0 || len(keys.calls) != 0 {
		t.Fatalf("something ran without an identity: %v %v", api.apiKeys, keys.calls)
	}
	for name, headers := range map[string]map[string]string{"api key": {"X-Api-Key": callerAPIKey}, "api key as bearer": {"Authorization": "Bearer " + callerAPIKey},
		"jwt": {"Authorization": "Bearer " + session}} {
		code, text, isError := call(headers, read)
		if code != http.StatusOK || isError || !strings.Contains(text, "products") {
			t.Errorf("%s: %d %s", name, code, text)
		}
	}
	if len(keys.deleted) != 3 || keys.userID != "7" {
		t.Errorf("temporary keys: %v of user %s", keys.calls, keys.userID)
	}
	for i := range api.apiKeys {
		if api.apiKeys[i] != mintedToken || api.auths[i] != "" {
			t.Error("the caller's own credential was forwarded")
		}
	}
	before := len(api.apiKeys)
	for _, args := range []string{`{"method":"DELETE","path":"/v1/admin/products/1"}`, `{"method":"POST","path":"/v1/users/me/api-keys","confirmed":true}`} {
		if _, _, isError := call(map[string]string{"X-Api-Key": callerAPIKey}, args); !isError || len(api.apiKeys) != before {
			t.Errorf("%s should be refused", args)
		}
	}
}

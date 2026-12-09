package ai

// Testing a connection (global/ai-instruct-3): one minimal request to the model
// through the same code path as a prompt (same URL building, auth, OIDC token or
// direct JWT, extra headers), recorded on the wire so the caller can be shown
// what failed and the request to reproduce it. In-process only, nothing stored.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"cwmerch-api/internal/models"
)

const (
	// probeTimeout bounds a connection test (token request and model call each).
	probeTimeout = 30 * time.Second
	// probeMaxTokens keeps the test answer tiny.
	probeMaxTokens = 16
	probePrompt    = "ping"
	// probeAnswerLen is how much of the answer a test returns.
	probeAnswerLen = 200
	probeBodyLimit = 16 << 10

	// ProbeStepToken / ProbeStepModel say which call of a test failed.
	ProbeStepToken = "token"
	ProbeStepModel = "model"

	// Placeholders written in place of the write-only secrets in a ProbeRequest.
	PlaceholderAPIKey = "<API key>"
)

// PlaceholderHeader is what an extra header's value is replaced with.
func PlaceholderHeader(name string) string { return "<value of " + name + ">" }

// ProbeRequest is a request a test sent, ready to replay: the static secrets
// are placeholders (the API key, the extra headers' values); the Bearer of a
// litellm-oidc-pkjwt connection and its signed assertion stay in clear (short-
// lived, and the only way to replay it). Returned to the tester only: never
// logged nor notified.
type ProbeRequest struct {
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers"`
	Body            string            `json:"body"`
	BearerExpiresAt *time.Time        `json:"bearer_expires_at,omitempty"`
}

// ProbeResult is the outcome of a connection test. Body and Endpoint are
// unmasked here: the caller masks the connection's secrets (and Secrets).
type ProbeResult struct {
	OK           bool          `json:"ok"`
	HTTPCode     *int          `json:"http_code"`
	DurationMS   int64         `json:"duration_ms"`
	Model        string        `json:"model,omitempty"`
	Endpoint     string        `json:"endpoint,omitempty"`
	Step         string        `json:"step,omitempty"`
	Body         string        `json:"body,omitempty"`
	Answer       string        `json:"answer,omitempty"`
	Request      *ProbeRequest `json:"request,omitempty"`
	TokenRequest *ProbeRequest `json:"token_request,omitempty"`
	// Secrets are the short-lived ones the test produced (Bearer, signed
	// assertion): to be masked wherever the result is logged or notified.
	Secrets []string `json:"-"`
}

// exchange is one recorded request/response of a test.
type exchange struct {
	method, url string
	header      http.Header
	body        []byte
	token       bool
	status      int // 0: no response (network error, timeout)
	response    []byte
	err         error
}

// recorder is a RoundTripper keeping every exchange of a test.
type recorder struct {
	base      http.RoundTripper
	mu        sync.Mutex
	exchanges []*exchange
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	return r.through(r.base, req)
}

// through sends req with base, keeping the exchange.
func (r *recorder) through(base http.RoundTripper, req *http.Request) (*http.Response, error) {
	e := &exchange{method: req.Method, url: req.URL.String(), header: req.Header.Clone(),
		token: strings.HasPrefix(req.Header.Get("Content-Type"), "application/x-www-form-urlencoded")}
	if req.Body != nil {
		raw, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		e.body = raw
		req.Body = io.NopCloser(bytes.NewReader(raw))
	}
	r.mu.Lock()
	r.exchanges = append(r.exchanges, e)
	r.mu.Unlock()
	resp, err := base.RoundTrip(req)
	if err != nil {
		e.err = err
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	e.status, e.response = resp.StatusCode, raw
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil {
		e.err = err
	}
	return resp, nil
}

func (r *recorder) last(token bool) *exchange {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.exchanges) - 1; i >= 0; i-- {
		if r.exchanges[i].token == token {
			return r.exchanges[i]
		}
	}
	return nil
}

func (r *recorder) final() *exchange {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.exchanges) == 0 {
		return nil
	}
	return r.exchanges[len(r.exchanges)-1]
}

// Probe tests a connection: one tiny prompt, the same way a chat asks. The
// connection must hold its secrets (the blank ones taken from the stored
// connection by the caller). A 2xx with an empty answer is a success.
func (c *Client) Probe(ctx context.Context, connection models.AIConnection) ProbeResult {
	base := http.DefaultTransport
	if c != nil && c.http != nil && c.http.Transport != nil {
		base = c.http.Transport
	}
	rec := &recorder{base: base}
	probe := &Client{http: &http.Client{Timeout: probeTimeout, Transport: rec}, probe: true}

	start := time.Now()
	answer, err := probe.Ask(ctx, connection, Request{
		Messages:  []Turn{TurnOf(models.AIChatRoleUser, probePrompt)},
		MaxTokens: probeMaxTokens,
	})
	result := ProbeResult{DurationMS: time.Since(start).Milliseconds(), Model: connection.Model}

	model, token := rec.last(false), rec.last(true)
	if token != nil {
		result.TokenRequest = probeRequestOf(token, connection, nil)
		if v := tokenAssertion(token.body); v != "" {
			result.Secrets = append(result.Secrets, v)
		}
	}
	if model != nil {
		var expires *time.Time
		if probe.oidc != nil && !probe.oidc.expiry.IsZero() {
			at := probe.oidc.expiry.UTC()
			expires = &at
		}
		result.Request = probeRequestOf(model, connection, expires)
		if connection.Format == models.AIFormatLiteLLMOIDC {
			if bearer := strings.TrimSpace(strings.TrimPrefix(model.header.Get("Authorization"), "Bearer")); bearer != "" {
				result.Secrets = append(result.Secrets, bearer)
			}
		}
	}

	last := rec.final()
	if last != nil {
		result.Endpoint = endpointOfURL(last.method, last.url)
		if last.status != 0 {
			code := last.status
			result.HTTPCode = &code
		}
	}
	if err == nil || errors.Is(err, ErrNoAnswer) {
		result.OK = true
		if answer.Model != "" {
			result.Model = answer.Model
		}
		if a := []rune(answer.Message); len(a) > probeAnswerLen {
			result.Answer = string(a[:probeAnswerLen]) + "..."
		} else {
			result.Answer = answer.Message
		}
		return result
	}

	result.Step = ProbeStepModel
	if last != nil && last.token {
		result.Step = ProbeStepToken
	}
	var credentials ErrOIDCCredentials
	switch {
	case last == nil && errors.As(err, &credentials):
		result.Step = ProbeStepToken
		result.Body = err.Error()
	case last == nil || last.status == 0:
		// Nothing answered: the error says why (DNS, refused, timeout...).
		result.Body = err.Error()
	case last.status >= 200 && last.status < 300:
		// Answered, but not usable (no access_token, a ko on a 2xx, bad JSON).
		result.Body = bodyDump(last.response)
		if result.Body == "" {
			result.Body = err.Error()
		}
	default:
		result.Body = bodyDump(last.response)
		if result.Body == "" {
			result.Body = err.Error()
		}
	}
	if last != nil && last.token {
		// The token request failed: it's what there is to reproduce.
		result.Request = nil
	}
	return result
}

// probeRequestOf renders a recorded request with the static secrets replaced
// by placeholders.
func probeRequestOf(e *exchange, connection models.AIConnection, expires *time.Time) *ProbeRequest {
	out := &ProbeRequest{Method: e.method, URL: e.url, Headers: map[string]string{}, Body: string(e.body),
		BearerExpiresAt: expires}
	for name, values := range e.header {
		value := strings.Join(values, ", ")
		switch strings.ToLower(name) {
		case "authorization":
			if connection.Format != models.AIFormatLiteLLMOIDC {
				value = "Bearer " + PlaceholderAPIKey
			}
		case "x-api-key", "x-goog-api-key", "x-auth-token":
			value = PlaceholderAPIKey
		default:
			for _, h := range connection.Headers {
				if strings.EqualFold(strings.TrimSpace(h.Name), name) {
					value = PlaceholderHeader(strings.TrimSpace(h.Name))
					name = strings.TrimSpace(h.Name)
					break
				}
			}
		}
		out.Headers[name] = value
	}
	return out
}

// tokenAssertion reads the signed client assertion of a token request's form.
func tokenAssertion(body []byte) string {
	for _, pair := range strings.Split(string(body), "&") {
		if v, ok := strings.CutPrefix(pair, "client_assertion="); ok {
			return v
		}
	}
	return ""
}

func endpointOfURL(method, raw string) string {
	req, err := http.NewRequest(method, raw, nil)
	if err != nil {
		return method + " " + raw
	}
	return endpointOf(req)
}

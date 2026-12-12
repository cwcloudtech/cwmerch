package ai

// The "request to reproduce" of a failed chat prompt (global/ai-instruct-5).
// A chat attaches a Trace to its context; the client's transport then records
// every call the prompt actually sends (model calls of the agent loop, OIDC
// token request) with the same recorder a connection test uses (probe.go). When
// the prompt fails upstream, Reproduce renders the call that failed with EVERY
// secret replaced by Mask: the headers carrying a key, the extra headers'
// values, a key in the query string, and in the body the secret-named JSON
// fields, Bearer values, the per-prompt ai-agent tool key and any occurrence of
// the connection's own secrets. It is returned to the prompt's caller only:
// never logged nor notified.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"

	"cwmerch-api/internal/models"
)

// Mask is what every secret of a request to reproduce is replaced with.
const Mask = "*******"

// ReproRequest is a request a prompt sent, ready to replay once the Mask are
// replaced. HeaderOrder lists the headers' names in a stable order.
type ReproRequest struct {
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	HeaderOrder []string          `json:"header_order,omitempty"`
	Body        string            `json:"body,omitempty"`
}

// Trace records the calls of one prompt; nil-safe.
type Trace struct {
	rec     recorder
	mu      sync.Mutex
	secrets []string
}

type traceKey struct{}

// WithTrace attaches a new trace to ctx: the calls the client sends with that
// context are recorded on it.
func WithTrace(ctx context.Context) (context.Context, *Trace) {
	t := &Trace{}
	return context.WithValue(ctx, traceKey{}, t), t
}

// TraceFrom is the trace attached to ctx, or nil.
func TraceFrom(ctx context.Context) *Trace {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

// AddSecret registers values to mask wherever they appear (e.g. the per-prompt
// ai-agent tool key, which travels in tool results).
func (t *Trace) AddSecret(values ...string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			t.secrets = append(t.secrets, strings.TrimSpace(v))
		}
	}
}

// tracingTransport records a request on the trace of its context, if any.
type tracingTransport struct{ base http.RoundTripper }

func (t *tracingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	if tr := TraceFrom(req.Context()); tr != nil {
		return tr.rec.through(base, req)
	}
	return base.RoundTrip(req)
}

// Reproduce renders the call that failed, masked: the model request, or the
// OIDC token request when that is the one that failed (request is then nil).
// Both nil when nothing was sent (e.g. unreadable OIDC credentials).
func (t *Trace) Reproduce(connection models.AIConnection) (request, tokenRequest *ReproRequest) {
	if t == nil {
		return nil, nil
	}
	last := t.rec.final()
	if last == nil {
		return nil, nil
	}
	secrets := t.secretsOf(connection)
	if last.token {
		return nil, reproOf(last, connection, secrets)
	}
	return reproOf(last, connection, secrets), nil
}

// secretsOf gathers every value to mask: the connection's own secrets, the
// registered ones, and those the recorded calls carried (Bearer / API key
// headers, signed client assertion).
func (t *Trace) secretsOf(connection models.AIConnection) []string {
	t.mu.Lock()
	out := append([]string{}, t.secrets...)
	t.mu.Unlock()
	out = append(out, connection.Token, connection.P12Password)
	for _, h := range connection.Headers {
		out = append(out, h.Value)
	}
	t.rec.mu.Lock()
	for _, e := range t.rec.exchanges {
		for name, values := range e.header {
			if !secretHeaders[strings.ToLower(name)] {
				continue
			}
			for _, v := range values {
				out = append(out, v, strings.TrimSpace(stripScheme(v)))
			}
		}
		if e.token {
			out = append(out, tokenAssertion(e.body))
		}
	}
	t.rec.mu.Unlock()

	seen := map[string]bool{}
	kept := out[:0]
	for _, s := range out {
		s = strings.TrimSpace(s)
		if len(s) < 4 || seen[s] {
			continue
		}
		seen[s] = true
		kept = append(kept, s)
	}
	// longest first, so a secret containing another one is masked whole
	sort.SliceStable(kept, func(i, j int) bool { return len(kept[i]) > len(kept[j]) })
	return kept
}

// secretHeaders carry a key or a secret: their value is masked.
var secretHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"x-api-key":           true,
	"x-goog-api-key":      true,
	"api-key":             true,
	"x-auth-token":        true,
	"x-litellm-api-key":   true,
	"cookie":              true,
}

// stripScheme drops an auth scheme ("Bearer ", "Basic "...) from a header value.
func stripScheme(v string) string {
	if scheme, rest, ok := strings.Cut(strings.TrimSpace(v), " "); ok && !strings.ContainsAny(scheme, "=:") {
		return rest
	}
	return v
}

func reproOf(e *exchange, connection models.AIConnection, secrets []string) *ReproRequest {
	out := &ReproRequest{Method: e.method, URL: maskURL(e.url, secrets), Headers: map[string]string{}}
	extras := map[string]string{} // lower name -> the connection's spelling
	var extraOrder []string
	for _, h := range connection.Headers {
		if name := strings.TrimSpace(h.Name); name != "" {
			extras[strings.ToLower(name)] = name
			extraOrder = append(extraOrder, name)
		}
	}
	var own []string
	for name, values := range e.header {
		value := strings.Join(values, ", ")
		lower := strings.ToLower(name)
		switch {
		case secretHeaders[lower]:
			if scheme, _, ok := strings.Cut(strings.TrimSpace(value), " "); ok && lower == "authorization" {
				value = scheme + " " + Mask
			} else {
				value = Mask
			}
		case extras[lower] != "":
			name, value = extras[lower], Mask
		default:
			value = maskSecrets(value, secrets)
		}
		out.Headers[name] = value
		if extras[lower] == "" {
			own = append(own, name)
		}
	}
	sort.Strings(own)
	out.HeaderOrder = own
	for _, name := range extraOrder {
		if _, ok := out.Headers[name]; ok {
			out.HeaderOrder = append(out.HeaderOrder, name)
		}
	}
	if e.token {
		out.Body = maskForm(string(e.body), secrets)
	} else {
		out.Body = MaskBody(string(e.body), secrets)
	}
	return out
}

// secretName says whether a JSON field, query or form parameter name is a secret.
func secretName(name string) bool {
	n := strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(name)))
	switch n {
	case "apikey", "xapikey", "xgoogapikey", "xlitellmapikey", "token", "accesstoken", "refreshtoken", "idtoken",
		"authtoken", "xauthtoken", "apitoken", "bearertoken", "sessiontoken", "mcptoken", "secret", "clientsecret",
		"secretkey", "privatekey", "password", "passwd", "p12password", "pkcs12password", "authorization",
		"bearer", "clientassertion", "assertion":
		return true
	}
	return false
}

// maskURL masks the secret-named query parameters (Gemini's ?key=...), the
// userinfo password and any secret occurring in the URL.
func maskURL(raw string, secrets []string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return maskSecrets(raw, secrets)
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), Mask)
		}
	}
	if u.RawQuery != "" {
		pairs := strings.Split(u.RawQuery, "&")
		for i, pair := range pairs {
			name, _, _ := strings.Cut(pair, "=")
			decoded, _ := url.QueryUnescape(name)
			if strings.EqualFold(decoded, "key") || secretName(decoded) {
				pairs[i] = name + "=" + Mask
			}
		}
		u.RawQuery = strings.Join(pairs, "&")
	}
	return maskSecrets(u.String(), secrets)
}

// maskForm masks a form-encoded body's secret fields (client secret, signed
// assertion, password...) and any secret in it.
func maskForm(body string, secrets []string) string {
	if body == "" {
		return ""
	}
	pairs := strings.Split(body, "&")
	for i, pair := range pairs {
		name, _, _ := strings.Cut(pair, "=")
		decoded, _ := url.QueryUnescape(name)
		if secretName(decoded) || strings.EqualFold(decoded, "code") {
			pairs[i] = name + "=" + Mask
		}
	}
	return maskSecrets(strings.Join(pairs, "&"), secrets)
}

const secretFieldNames = `(?:x[-_]?)?(?:api[-_]?key|goog[-_]?api[-_]?key|litellm[-_]?api[-_]?key|auth[-_]?token|access[-_]?token|refresh[-_]?token|id[-_]?token|api[-_]?token|bearer[-_]?token|session[-_]?token|mcp[-_]?token|client[-_]?secret|client[-_]?assertion|secret[-_]?key|private[-_]?key|target[-_]?key|password[-_]?hash|p12[-_]?password|pkcs12[-_]?password|token|secret|password|passwd|authorization|bearer)`

var (
	// "name": "value", at the body's level or inside a JSON string (tool call
	// arguments, a tool result, itself wrapping an API answer...): group 2 is
	// the value's opening quote's escape (none, \, \\\...).
	secretField = regexp.MustCompile(`(?i)(\\*)"` + secretFieldNames + `\\*"\s*:\s*(\\*)"`)
	// Bearer values in prose, tool definitions or results.
	bearerValue = regexp.MustCompile(`(?i)\b(bearer\s+)([A-Za-z0-9\-._~+/]{8,}=*)`)
	// a key in a URL query string inside the body.
	queryKey = regexp.MustCompile(`(?i)([?&](?:key|api[-_]?key|apikey|token|access[-_]?token|secret|password)=)[^&\s"'\\]+`)
)

// MaskBody masks a JSON body as sent (bytes kept, so it can be replayed): the
// secret-named fields, at the top level and inside JSON-encoded strings, the
// Bearer values, the keys in URLs, then every occurrence of secrets.
func MaskBody(body string, secrets []string) string {
	if body == "" {
		return ""
	}
	body = maskSecrets(body, secrets)
	body = maskSecretFields(body)
	body = bearerValue.ReplaceAllStringFunc(body, func(m string) string {
		parts := bearerValue.FindStringSubmatch(m)
		// a word of prose ("Bearer authentication") is no secret: a key has a digit
		if len(parts) < 3 || !strings.ContainsAny(parts[2], "0123456789") {
			return m
		}
		return parts[1] + Mask
	})
	return queryKey.ReplaceAllString(body, `${1}`+Mask)
}

// maskSecretFields masks the string values of the secret-named fields, whatever
// the JSON string nesting they are written at: a value opened by a quote
// escaped k times ends at the first quote escaped k times again.
func maskSecretFields(body string) string {
	var out strings.Builder
	last := 0
	for _, m := range secretField.FindAllStringSubmatchIndex(body, -1) {
		if m[0] < last {
			continue
		}
		k := m[5] - m[4] // the value's opening quote escape
		start := m[1]    // just after the opening quote
		end := -1
		for i := start; i < len(body); i++ {
			if body[i] != '"' {
				continue
			}
			run := 0
			for j := i - 1; j >= start && body[j] == '\\'; j-- {
				run++
			}
			if run == k || (k == 0 && run%2 == 0) {
				end = i - run // where the closing quote's escape starts
				break
			}
		}
		if end < 0 {
			break
		}
		out.WriteString(body[last:start])
		out.WriteString(Mask)
		last = end
	}
	out.WriteString(body[last:])
	return out.String()
}

// maskSecrets replaces every occurrence of secrets (as is, and as encoded in a
// JSON string and in a JSON string nested in a JSON string).
func maskSecrets(s string, secrets []string) string {
	for _, secret := range secrets {
		if len(secret) < 4 {
			continue
		}
		s = strings.ReplaceAll(s, secret, Mask)
		once := jsonEscaped(secret)
		if once != secret {
			s = strings.ReplaceAll(s, once, Mask)
		}
		if twice := jsonEscaped(once); twice != once {
			s = strings.ReplaceAll(s, twice, Mask)
		}
	}
	return s
}

func jsonEscaped(s string) string {
	raw, err := json.Marshal(s)
	if err != nil || len(raw) < 2 {
		return s
	}
	return string(raw[1 : len(raw)-1])
}

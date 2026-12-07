package ai

// Optional extra HTTP headers on a connection (global/ai-instruct-2): sent with
// every request to the model API, never to the OIDC token endpoint, and never in
// place of the headers this package sets itself.

import (
	"fmt"
	"net/http"
	"strings"

	"cwmerch-api/internal/models"
)

// reservedHeaders are the headers the app sets itself: an extra header can't
// override them (compared case-insensitively).
var reservedHeaders = map[string]bool{
	"authorization":     true,
	"x-api-key":         true,
	"x-goog-api-key":    true,
	"anthropic-version": true,
	"content-type":      true,
	"accept":            true,
	"x-auth-token":      true,
}

// ReservedHeader reports whether name is one of the headers the app sets itself.
func ReservedHeader(name string) bool {
	return reservedHeaders[strings.ToLower(strings.TrimSpace(name))]
}

// ErrInvalidHeaders is an extra-headers list that can't be saved; Reason never
// carries a header value.
type ErrInvalidHeaders struct{ Reason string }

func (e ErrInvalidHeaders) Error() string { return "ai: invalid headers: " + e.Reason }

// validHeaderName: an RFC 7230 token.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r > 0x7e || r <= 0x20 || strings.ContainsRune("\"(),/:;<=>?@[\\]{}", r) {
			return false
		}
	}
	return true
}

// NormalizeHeaders trims the names and refuses a list that can't be sent: more
// than MaxAIHeaders, an empty or invalid name, a reserved or duplicate name, a
// value with a CR or LF.
func NormalizeHeaders(headers []models.AIHeader) ([]models.AIHeader, error) {
	if len(headers) > models.MaxAIHeaders {
		return nil, ErrInvalidHeaders{Reason: fmt.Sprintf("at most %d headers", models.MaxAIHeaders)}
	}
	out := make([]models.AIHeader, 0, len(headers))
	seen := map[string]bool{}
	for _, h := range headers {
		name := strings.TrimSpace(h.Name)
		if !validHeaderName(name) {
			return nil, ErrInvalidHeaders{Reason: fmt.Sprintf("invalid header name %q", name)}
		}
		key := strings.ToLower(name)
		if reservedHeaders[key] {
			return nil, ErrInvalidHeaders{Reason: fmt.Sprintf("the header %s is set by the application and can't be overridden", name)}
		}
		if seen[key] {
			return nil, ErrInvalidHeaders{Reason: fmt.Sprintf("duplicate header %s", name)}
		}
		if strings.ContainsAny(h.Value, "\r\n") {
			return nil, ErrInvalidHeaders{Reason: fmt.Sprintf("the value of %s contains a line break", name)}
		}
		seen[key] = true
		out = append(out, models.AIHeader{Name: name, Value: h.Value, HasValue: h.Value != ""})
	}
	return out, nil
}

// setExtraHeaders puts the connection's extra headers on a request to the model
// API. Called before the app's own headers are set, and skipping the reserved
// ones, so they can never override them.
func setExtraHeaders(req *http.Request, connection models.AIConnection) {
	for _, h := range connection.Headers {
		name := strings.TrimSpace(h.Name)
		if !validHeaderName(name) || ReservedHeader(name) || strings.ContainsAny(h.Value, "\r\n") {
			continue
		}
		req.Header.Set(name, h.Value)
	}
}

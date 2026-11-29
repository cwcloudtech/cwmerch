// Package clientip carries the caller's address (as the reverse proxy reports
// it) in the request context, so what is recorded deep down - the audit trail -
// can name where an act came from.
package clientip

import "context"

type key struct{}

// With stores ip in ctx.
func With(ctx context.Context, ip string) context.Context {
	if ip == "" {
		return ctx
	}
	return context.WithValue(ctx, key{}, ip)
}

// From reads the caller's address ("" when unknown).
func From(ctx context.Context) string {
	ip, _ := ctx.Value(key{}).(string)
	return ip
}

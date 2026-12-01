package handlers

import (
	"context"
	"log/slog"
	"time"
)

// The assistant's tools call cwmerch's own API as the caller. They never get
// the caller's own credential (session JWT or API key): each chat prompt mints a
// dedicated API key named ai-agent-<6 random characters>, the tools send it as
// X-Api-Key, and it is deleted as soon as the model has answered, whatever the
// outcome (success, provider error, panic). Should the deletion never happen, the
// key expires by itself after CWMERCH_AI_TOOL_KEY_TTL_HOURS (2 by default) and is
// purged the next time the user prompts. These keys are listed with the user's
// own, so the user can delete one at any time — even mid-prompt, which revokes the
// assistant's access: the next tool call gets a 401 the model is told to stop on.

// defaultToolKeyTTL is the key's lifetime when none was wired.
const defaultToolKeyTTL = 2 * time.Hour

// toolKeyCleanupTimeout bounds the deletion, which runs even when the request
// context is already cancelled (the client went away).
const toolKeyCleanupTimeout = 10 * time.Second

// toolKeyStore is what the per-prompt key needs from the API key store
// (*store.ApiKeyStore), narrowed so the flow is testable.
type toolKeyStore interface {
	PurgeExpiredToolKeys(ctx context.Context, userID string) error
	CreateToolKey(ctx context.Context, userID string, ttl time.Duration) (id, token string, err error)
	DeleteToolKey(ctx context.Context, userID, id string) error
}

// WithToolKeys wires the store the per-prompt ai-agent-* keys are minted in, and
// their lifetime (<= 0: 2 hours). Without it the tools get no credential (401).
func (h *AIHandler) WithToolKeys(keys toolKeyStore, ttl time.Duration) *AIHandler {
	h.toolKeys = keys
	if ttl <= 0 {
		ttl = defaultToolKeyTTL
	}
	h.toolKeyTTL = ttl
	return h
}

// mintToolKey creates the prompt's key and returns its plaintext token plus the
// function that deletes it, to defer. It fails closed: when nothing could be
// minted the token is "" and the tools are refused (401, relayed to the model as
// data) — the caller's own credential is never used instead.
func (h *AIHandler) mintToolKey(ctx context.Context, userID string) (string, func()) {
	noop := func() {}
	if h.toolKeys == nil {
		slog.Error("ai: no tool key store wired, the assistant's tools get no credential")
		return "", noop
	}
	ttl := h.toolKeyTTL
	if ttl <= 0 {
		ttl = defaultToolKeyTTL
	}
	if err := h.toolKeys.PurgeExpiredToolKeys(ctx, userID); err != nil {
		slog.Warn("ai: could not purge expired tool keys", "user", userID, "error", err)
	}
	id, token, err := h.toolKeys.CreateToolKey(ctx, userID, ttl)
	if err != nil || token == "" {
		slog.Error("ai: could not mint the tool key, the assistant's tools get no credential", "user", userID, "error", err)
		return "", noop
	}
	return token, func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), toolKeyCleanupTimeout)
		defer cancel()
		// an already-deleted key (revoked by the user) is not an error: the store
		// answers nil for it
		if err := h.toolKeys.DeleteToolKey(cleanup, userID, id); err != nil {
			slog.Error("ai: could not delete the tool key (it expires by itself)", "user", userID, "id", id, "error", err)
		}
	}
}

package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"cwmerch-api/internal/db"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/utils"
)

// ApiKeyStore holds the long-term API keys (X-Api-Key). Only the SHA-256 of a
// token is kept; the plaintext is returned once, at creation.
type ApiKeyStore struct {
	db *db.DB
}

func NewApiKeyStore(d *db.DB) *ApiKeyStore { return &ApiKeyStore{db: d} }

func generateToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return utils.EMPTY, err
	}
	return "cwmerch_" + hex.EncodeToString(buf), nil
}

func (s *ApiKeyStore) get(ctx context.Context, id string) (models.ApiKey, error) {
	var k models.ApiKey
	var uid uint64
	err := s.db.QueryRowContext(ctx, `SELECT id, user_id, description, expires_at, created_at, updated_at FROM `+
		s.db.T("cwmerch_api_keys")+` WHERE id = ?`, id).Scan(&k.ID, &uid, &k.Description, &k.ExpiresAt, &k.CreatedAt, &k.UpdatedAt)
	k.UserID = idString(uid)
	return k, notFound(err)
}

// Create mints a key for userID; the plaintext token is only returned here.
func (s *ApiKeyStore) Create(ctx context.Context, userID, description string, expiresAt *time.Time) (models.ApiKey, string, error) {
	token, err := generateToken()
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	id := newID()
	var exp any
	if expiresAt != nil {
		exp = expiresAt.UTC()
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO `+s.db.T("cwmerch_api_keys")+
		` (id, user_id, key_hash, description, expires_at) VALUES (?, ?, ?, ?, ?)`,
		id, userIDArg(userID), utils.HashToken(token), description, exp); err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	k, err := s.get(ctx, id)
	return k, token, err
}

func (s *ApiKeyStore) ListByUser(ctx context.Context, userID string) ([]models.ApiKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, user_id, description, expires_at, created_at, updated_at FROM `+
		s.db.T("cwmerch_api_keys")+` WHERE user_id = ? ORDER BY created_at DESC`, userIDArg(userID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []models.ApiKey{}
	for rows.Next() {
		var k models.ApiKey
		var uid uint64
		if err := rows.Scan(&k.ID, &uid, &k.Description, &k.ExpiresAt, &k.CreatedAt, &k.UpdatedAt); err != nil {
			return nil, err
		}
		k.UserID = idString(uid)
		k.AIAgent = IsToolKeyName(k.Description)
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func (s *ApiKeyStore) Delete(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM `+s.db.T("cwmerch_api_keys")+` WHERE id = ? AND user_id = ?`, id, userIDArg(userID))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// VerifyHash answers the user a still-valid key belongs to.
func (s *ApiKeyStore) VerifyHash(ctx context.Context, hash string) (string, error) {
	var uid uint64
	err := s.db.QueryRowContext(ctx, `SELECT user_id FROM `+s.db.T("cwmerch_api_keys")+
		` WHERE key_hash = ? AND (expires_at IS NULL OR expires_at > UTC_TIMESTAMP())`, hash).Scan(&uid)
	if err != nil {
		return utils.EMPTY, notFound(err)
	}
	return idString(uid), nil
}

// ToolKeyPrefix names the short-lived API keys minted for the AI assistant's
// tool calls: one per chat prompt, deleted as soon as the model has answered
// (it expires by itself otherwise). They are listed like any key, so the user
// sees them and can delete one (revoking the assistant's access mid-prompt); a
// user can't create a key whose description starts with it.
const ToolKeyPrefix = "ai-agent-"

const toolKeyAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// toolKeySuffixLen is the number of random characters after ToolKeyPrefix.
const toolKeySuffixLen = 6

// NewToolKeyName is ToolKeyPrefix + 6 crypto-random [a-z0-9] characters.
func NewToolKeyName() (string, error) {
	var b strings.Builder
	b.WriteString(ToolKeyPrefix)
	max := big.NewInt(int64(len(toolKeyAlphabet)))
	for range toolKeySuffixLen {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return utils.EMPTY, err
		}
		b.WriteByte(toolKeyAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// IsToolKeyName tells the assistant's per-prompt keys apart (case-insensitive,
// like the PostgreSQL citext column): flagged in the listing, reserved on create.
func IsToolKeyName(description string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(description)), ToolKeyPrefix)
}

// CreateToolKey mints a key for the assistant's tool calls of one prompt,
// named ai-agent-xxxxxx and expiring ttl from now (second precision, UTC, the
// same clock VerifyHash compares with). The plaintext token is only returned here.
func (s *ApiKeyStore) CreateToolKey(ctx context.Context, userID string, ttl time.Duration) (string, string, error) {
	name, err := NewToolKeyName()
	if err != nil {
		return utils.EMPTY, utils.EMPTY, err
	}
	expiresAt := time.Now().UTC().Add(ttl).Truncate(time.Second)
	key, token, err := s.Create(ctx, userID, name, &expiresAt)
	if err != nil {
		return utils.EMPTY, utils.EMPTY, err
	}
	return key.ID, token, nil
}

// DeleteToolKey removes one of the assistant's per-prompt keys (and only one
// of those). A key already gone — the user deleted it mid-prompt — is not an
// error.
func (s *ApiKeyStore) DeleteToolKey(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM `+s.db.T("cwmerch_api_keys")+
		` WHERE id = ? AND user_id = ? AND description LIKE ?`, id, userIDArg(userID), ToolKeyPrefix+"%")
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		slog.Debug("ai: the tool key was already deleted", "user", userID, "id", id)
	}
	return nil
}

// PurgeExpiredToolKeys deletes the user's expired ai-agent-* leftovers (a key
// whose deletion failed); the keys the user created are never touched.
func (s *ApiKeyStore) PurgeExpiredToolKeys(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM `+s.db.T("cwmerch_api_keys")+
		` WHERE user_id = ? AND description LIKE ? AND expires_at IS NOT NULL AND expires_at <= UTC_TIMESTAMP()`,
		userIDArg(userID), ToolKeyPrefix+"%")
	return err
}

// PromptKeyName names the API key of the external prompt (the start of a
// prompt to paste in any chat). A user has one valid at most: each new prompt
// mints a new key and expires the previous one. A user can't create a key with
// this name.
const PromptKeyName = "cwmerch-mcp-prompt"

// IsPromptKeyName is case-insensitive, like the PostgreSQL citext column.
func IsPromptKeyName(description string) bool {
	return strings.EqualFold(strings.TrimSpace(description), PromptKeyName)
}

// RenewPromptKey mints the user's external prompt key, valid for ttl, expires
// the previous one at once and deletes the older ones. The user's row is locked
// meanwhile: prompts opened at the same time leave a single valid key.
func (s *ApiKeyStore) RenewPromptKey(ctx context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error) {
	token, err := generateToken()
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	id, uid := newID(), userIDArg(userID)
	// whole seconds, and a minute ago for the previous key: PostgreSQL rounds a
	// fraction up, which would leave that key valid for up to half a second
	now := time.Now().UTC().Truncate(time.Second)
	expiresAt := now.Add(ttl)
	table := s.db.T("cwmerch_api_keys")
	err = s.db.InTx(ctx, func(tx *sql.Tx) error {
		var locked uint64
		if err := tx.QueryRowContext(ctx, `SELECT ID FROM `+s.db.T("users")+` WHERE ID = ? FOR UPDATE`, uid).Scan(&locked); err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+
			` WHERE user_id = ? AND description = ? AND expires_at <= UTC_TIMESTAMP()`, uid, PromptKeyName); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+
			` SET expires_at = ? WHERE user_id = ? AND description = ?`, now.Add(-time.Minute), uid, PromptKeyName); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (id, user_id, key_hash, description, expires_at) VALUES (?, ?, ?, ?, ?)`,
			id, uid, utils.HashToken(token), PromptKeyName, expiresAt)
		return err
	})
	if err != nil {
		return models.ApiKey{}, utils.EMPTY, err
	}
	// not read again: other prompts opened since may already have deleted it
	return models.ApiKey{ID: id, UserID: userID, Description: PromptKeyName, ExpiresAt: &expiresAt, CreatedAt: now, UpdatedAt: now}, token, nil
}

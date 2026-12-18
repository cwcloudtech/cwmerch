package dbclone

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// The preprod switch (cwmerch_settings "shop" → preprod) is the
// destination's own: a clone copies the source's settings, so it is read
// before and written back after (or forced by the clone's preprod option).
// Importing the live shop into a preprod one never opens the preprod to the
// public, and an export can turn the copy into a preprod.

// preprod reads the destination's switch (false when never set).
func (s *side) preprod(ctx context.Context) bool {
	var raw string
	err := s.conn.QueryRowContext(ctx, `SELECT data FROM `+s.quote(s.prefix+"cwmerch_settings")+` WHERE name = `+s.ph(1), "shop").Scan(&raw)
	if err != nil {
		return false
	}
	var doc struct {
		Preprod *bool `json:"preprod"`
	}
	return json.Unmarshal([]byte(raw), &doc) == nil && doc.Preprod != nil && *doc.Preprod
}

// setPreprod writes the destination's switch, keeping the rest of its "shop"
// setting.
func (s *side) setPreprod(ctx context.Context, v bool) error {
	table := s.quote(s.prefix + "cwmerch_settings")
	var raw string
	err := s.conn.QueryRowContext(ctx, `SELECT data FROM `+table+` WHERE name = `+s.ph(1), "shop").Scan(&raw)
	doc := map[string]any{}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		out, _ := json.Marshal(map[string]any{"preprod": v})
		_, err = s.conn.ExecContext(ctx, `INSERT INTO `+table+` (name, data) VALUES (`+s.ph(1)+`, `+s.ph(2)+`)`, "shop", string(out))
		return err
	case err != nil:
		return err
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		doc = map[string]any{}
	}
	doc["preprod"] = v
	out, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = s.conn.ExecContext(ctx, `UPDATE `+table+` SET data = `+s.ph(1)+` WHERE name = `+s.ph(2), string(out), "shop")
	return err
}

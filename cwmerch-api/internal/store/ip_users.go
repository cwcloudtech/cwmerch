package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/db"
)

// Address <-> account links outside the visits (cwmerch_ip_users): the orders'
// customer addresses, the reviewers' and the audit trail's. The visits keep
// their own link (cwmerch_sessions); the IP management screen reads both.

const (
	IPSourceVisit  = "visit"
	IPSourceOrder  = "order"
	IPSourceReview = "review"
	IPSourceAudit  = "audit"
)

// LinkIPUser records that userID was seen behind ip (source: order, review,
// audit), or refreshes when. Best-effort: nothing for an anonymous caller or
// an unparsable address.
func (s *SessionStore) LinkIPUser(ctx context.Context, ip string, userID uint64, source string, at time.Time) {
	ip = strings.TrimSpace(ip)
	if userID == 0 || net.ParseIP(ip) == nil {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	at = at.UTC()
	var updated time.Time
	err := s.db.QueryRowContext(ctx, `SELECT updated_at FROM `+s.db.T("cwmerch_ip_users")+` WHERE ip = ? AND user_id = ? AND source = ?`,
		ip, userID, source).Scan(&updated)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = s.db.ExecContext(ctx, `INSERT INTO `+s.db.T("cwmerch_ip_users")+` (ip, user_id, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			ip, userID, source, at, at)
		if db.IsDuplicate(err) {
			err = nil
		}
	case err == nil && at.After(updated):
		_, err = s.db.ExecContext(ctx, `UPDATE `+s.db.T("cwmerch_ip_users")+` SET updated_at = ? WHERE ip = ? AND user_id = ? AND source = ?`,
			at, ip, userID, source)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not link an address to a user", "ip", ip, "user", userID, "source", source, "error", err)
	}
}

type ipLink struct {
	ip     string
	userID uint64
	source string
	at     time.Time
}

// SyncIPUsers backfills the links from what is already recorded: orders
// (HPOS and legacy), product reviews and audit entries. Answers how many were
// added. A missing table (no HPOS...) is skipped.
func (s *SessionStore) SyncIPUsers(ctx context.Context) (int, error) {
	existing := map[string]time.Time{}
	key := func(ip string, uid uint64, src string) string {
		return ip + "|" + strconv.FormatUint(uid, 10) + "|" + src
	}
	rows, err := s.db.QueryContext(ctx, `SELECT ip, user_id, source, updated_at FROM `+s.db.T("cwmerch_ip_users"))
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var ip, src string
		var uid uint64
		var at time.Time
		if rows.Scan(&ip, &uid, &src, &at) == nil {
			existing[key(ip, uid, src)] = at
		}
	}
	rows.Close()

	t := s.db.T
	found := []ipLink{}
	collect := func(source, q string) {
		rows, err := s.db.QueryContext(ctx, q)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var ip, uid sql.NullString
			var at sql.NullTime
			if rows.Scan(&ip, &uid, &at) != nil {
				continue
			}
			id, _ := strconv.ParseUint(strings.TrimSpace(uid.String), 10, 64)
			if id != 0 && net.ParseIP(strings.TrimSpace(ip.String)) != nil {
				found = append(found, ipLink{ip: strings.TrimSpace(ip.String), userID: id, source: source, at: at.Time})
			}
		}
	}
	collect(IPSourceOrder, `SELECT ip_address, CAST(customer_id AS CHAR), date_created_gmt FROM `+t("wc_orders")+
		` WHERE customer_id > 0 AND ip_address IS NOT NULL AND ip_address <> ''`)
	collect(IPSourceOrder, `SELECT ip.meta_value, cu.meta_value, p.post_date_gmt FROM `+t("posts")+` p
		JOIN `+t("postmeta")+` ip ON ip.post_id = p.ID AND ip.meta_key = '_customer_ip_address'
		JOIN `+t("postmeta")+` cu ON cu.post_id = p.ID AND cu.meta_key = '_customer_user'
		WHERE p.post_type = 'shop_order' AND ip.meta_value <> '' AND cu.meta_value <> '' AND cu.meta_value <> '0'`)
	collect(IPSourceReview, `SELECT c.comment_author_IP, CAST(c.user_id AS CHAR), c.comment_date_gmt FROM `+t("comments")+` c
		JOIN `+t("posts")+` p ON p.ID = c.comment_post_ID AND p.post_type = 'product'
		WHERE c.user_id > 0 AND c.comment_author_IP <> ''`)
	// The audit trail keeps the caller's address in its JSON data.
	if rows, err := s.db.QueryContext(ctx, `SELECT user_id, data, created_at FROM `+t("cwmerch_audit_log")+
		` WHERE user_id IS NOT NULL AND data LIKE '%"ip":"%'`); err == nil {
		for rows.Next() {
			var uid sql.NullInt64
			var raw string
			var at time.Time
			var d struct {
				IP string `json:"ip"`
			}
			if rows.Scan(&uid, &raw, &at) == nil && uid.Int64 > 0 && json.Unmarshal([]byte(raw), &d) == nil && net.ParseIP(d.IP) != nil {
				found = append(found, ipLink{ip: d.IP, userID: uint64(uid.Int64), source: IPSourceAudit, at: at})
			}
		}
		rows.Close()
	}

	// Keep the latest occurrence of each link, then write what is new/newer.
	latest := map[string]ipLink{}
	for _, l := range found {
		k := key(l.ip, l.userID, l.source)
		if cur, ok := latest[k]; !ok || l.at.After(cur.at) {
			latest[k] = l
		}
	}
	added := 0
	for k, l := range latest {
		if at, ok := existing[k]; ok && !l.at.After(at) {
			continue
		}
		if _, ok := existing[k]; !ok {
			added++
		}
		s.LinkIPUser(ctx, l.ip, l.userID, l.source, l.at)
	}
	return added, nil
}

// ipUserLink is one link as the roster reads it.
type ipUserLink struct {
	ip, source, email, display, login string
	userID                            uint64
	created, updated                  time.Time
}

func (s *SessionStore) ipUserLinks(ctx context.Context, where string, args ...any) []ipUserLink {
	rows, err := s.db.QueryContext(ctx, `SELECT l.ip, l.user_id, l.source, l.created_at, l.updated_at,
		COALESCE(u.user_email, ''), COALESCE(u.display_name, ''), COALESCE(u.user_login, '')
		FROM `+s.db.T("cwmerch_ip_users")+` l LEFT JOIN `+s.db.T("users")+` u ON u.ID = l.user_id`+where, args...)
	if err != nil {
		return nil // the table may not exist yet (migration pending)
	}
	defer rows.Close()
	out := []ipUserLink{}
	for rows.Next() {
		var l ipUserLink
		if rows.Scan(&l.ip, &l.userID, &l.source, &l.created, &l.updated, &l.email, &l.display, &l.login) == nil {
			out = append(out, l)
		}
	}
	return out
}

// UsersBehindIP lists the accounts seen behind ip (visits and links).
func (s *SessionStore) UsersBehindIP(ctx context.Context, ip string) ([]uint64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id FROM `+s.db.T("cwmerch_sessions")+` WHERE ip = ? AND user_id > 0
		UNION SELECT user_id FROM `+s.db.T("cwmerch_ip_users")+` WHERE ip = ?`, ip, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uint64{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

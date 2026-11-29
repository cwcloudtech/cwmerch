// Package geoip keeps what an IP geolocation lookup made of each recorded
// address (cwmerch_ip_geo), for every place cwmerch shows an address: the IP
// administration (visitors), the orders' and reviews' customer addresses and
// the audit trail. WordPress / WooCommerce tables are only read: the address
// stays where they store it, its location lives in cwmerch's own table.
//
// Lookups go through one rate limiter (the free ip-api.com tier allows 45 a
// minute) and are cached: found locations for good, misses for a day. A
// background worker resolves the addresses queued by the screens and, at
// start and every few hours, the recorded addresses still without a location.
package geoip

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"cwmerch-api/internal/db"
)

// Lookup resolves an address (enrich.Geo.Enrich): nil info when nothing found.
type Lookup func(ctx context.Context, ip string) (map[string]string, error)

const (
	// minInterval spaces the provider calls (ip-api.com: 45 a minute).
	minInterval = 1400 * time.Millisecond
	// retryAfter: an address the providers found nothing for is retried after.
	retryAfter = 24 * time.Hour
	// backfillEvery: how often the recorded addresses are scanned.
	backfillEvery = 6 * time.Hour
	maxQueue      = 50000
)

// Service is the geolocation cache and its worker.
type Service struct {
	db     *db.DB
	lookup Lookup

	callMu   sync.Mutex
	lastCall time.Time

	mu     sync.Mutex
	queue  []string
	queued map[string]bool
	wake   chan struct{}
}

func New(d *db.DB, lookup Lookup) *Service {
	return &Service{db: d, lookup: lookup, queued: map[string]bool{}, wake: make(chan struct{}, 1)}
}

// Locatable: a public address (private, loopback and link-local ones have no
// location).
func Locatable(ip string) bool {
	p := net.ParseIP(strings.TrimSpace(ip))
	return p != nil && !p.IsPrivate() && !p.IsLoopback() && !p.IsLinkLocalUnicast() && !p.IsUnspecified() && !p.IsMulticast()
}

type cached struct {
	info    map[string]string
	updated time.Time
}

func (s *Service) read(ctx context.Context, ips []string) map[string]cached {
	out := map[string]cached{}
	if s == nil || len(ips) == 0 {
		return out
	}
	for start := 0; start < len(ips); start += 500 {
		chunk := ips[start:min(start+500, len(ips))]
		args := make([]any, len(chunk))
		for i, ip := range chunk {
			args[i] = ip
		}
		rows, err := s.db.QueryContext(ctx, `SELECT ip, data, updated_at FROM `+s.db.T("cwmerch_ip_geo")+
			` WHERE ip IN (`+strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")+`)`, args...)
		if err != nil {
			return out // the table may not exist yet (migration pending)
		}
		for rows.Next() {
			var ip, raw string
			var updated time.Time
			if rows.Scan(&ip, &raw, &updated) == nil {
				c := cached{updated: updated}
				_ = json.Unmarshal([]byte(raw), &c.info)
				out[ip] = c
			}
		}
		rows.Close()
	}
	return out
}

// Cached answers the known locations of ips (no lookup).
func (s *Service) Cached(ctx context.Context, ips []string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for ip, c := range s.read(ctx, uniq(ips)) {
		if len(c.info) > 0 {
			out[ip] = c.info
		}
	}
	return out
}

// Known answers the cached locations of ips and queues the others for the
// background worker (a screen never waits for a provider).
func (s *Service) Known(ctx context.Context, ips []string) map[string]map[string]string {
	if s == nil {
		return map[string]map[string]string{}
	}
	ips = uniq(ips)
	all := s.read(ctx, ips)
	out := map[string]map[string]string{}
	missing := []string{}
	for _, ip := range ips {
		c, ok := all[ip]
		switch {
		case ok && len(c.info) > 0:
			out[ip] = c.info
		case !ok || time.Since(c.updated) > retryAfter:
			missing = append(missing, ip)
		}
	}
	s.Enqueue(missing...)
	return out
}

// Resolve answers ip's location: cached, else looked up now (rate limited)
// and cached. Its signature is the visitor guard's enricher.
func (s *Service) Resolve(ctx context.Context, ip string) (map[string]string, error) {
	ip = strings.TrimSpace(ip)
	if s == nil || !Locatable(ip) {
		return nil, nil
	}
	if c, ok := s.read(ctx, []string{ip})[ip]; ok && (len(c.info) > 0 || time.Since(c.updated) < retryAfter) {
		return c.info, nil
	}
	if err := s.wait(ctx); err != nil {
		return nil, err
	}
	info, err := s.lookup(ctx, ip)
	if err != nil {
		return nil, err
	}
	s.store(ctx, ip, info)
	return info, nil
}

// wait spaces the provider calls.
func (s *Service) wait(ctx context.Context) error {
	s.callMu.Lock()
	defer s.callMu.Unlock()
	if d := minInterval - time.Since(s.lastCall); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	s.lastCall = time.Now()
	return nil
}

func (s *Service) store(ctx context.Context, ip string, info map[string]string) {
	if info == nil {
		info = map[string]string{}
	}
	raw, _ := json.Marshal(info)
	now := time.Now().UTC()
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM `+s.db.T("cwmerch_ip_geo")+` WHERE ip = ?`, ip).Scan(&one)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = s.db.ExecContext(ctx, `INSERT INTO `+s.db.T("cwmerch_ip_geo")+` (ip, data, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			ip, string(raw), now, now)
		if db.IsDuplicate(err) {
			err = nil
		}
	case err == nil:
		_, err = s.db.ExecContext(ctx, `UPDATE `+s.db.T("cwmerch_ip_geo")+` SET data = ?, updated_at = ? WHERE ip = ?`, string(raw), now, ip)
	}
	if err != nil {
		slog.WarnContext(ctx, "geo: could not store a location", "ip", ip, "error", err)
	}
}

// Enqueue asks the worker to resolve ips.
func (s *Service) Enqueue(ips ...string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	added := false
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		if !Locatable(ip) || s.queued[ip] || len(s.queue) >= maxQueue {
			continue
		}
		s.queued[ip] = true
		s.queue = append(s.queue, ip)
		added = true
	}
	s.mu.Unlock()
	if added {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// Pending is how many addresses wait for the worker.
func (s *Service) Pending() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

func (s *Service) next() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return "", false
	}
	ip := s.queue[0]
	s.queue = s.queue[1:]
	delete(s.queued, ip)
	return ip, true
}

// Start runs the worker and the periodic backfill until ctx ends.
func (s *Service) Start(ctx context.Context) {
	if s == nil {
		return
	}
	go func() {
		for {
			ip, ok := s.next()
			if !ok {
				select {
				case <-ctx.Done():
					return
				case <-s.wake:
				}
				continue
			}
			func() {
				defer func() {
					if p := recover(); p != nil {
						slog.Error("geo: lookup panicked", "ip", ip, "panic", p)
					}
				}()
				lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				if _, err := s.Resolve(lctx, ip); err != nil && ctx.Err() == nil {
					slog.Warn("geo: lookup failed", "ip", ip, "error", err)
				}
			}()
		}
	}()
	go func() {
		t := time.NewTicker(backfillEvery)
		defer t.Stop()
		for {
			if n, err := s.Backfill(ctx); err != nil {
				slog.Warn("geo: backfill failed", "error", err)
			} else if n > 0 {
				slog.Info("geo: addresses queued for a location", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// RecordedIPs lists every address cwmerch shows: visitors, bans, orders,
// reviews and audit entries (a missing table is skipped).
func (s *Service) RecordedIPs(ctx context.Context) []string {
	t := s.db.T
	queries := []string{
		`SELECT DISTINCT ip FROM ` + t("cwmerch_sessions"),
		`SELECT DISTINCT ip FROM ` + t("cwmerch_ip_bans"),
		`SELECT DISTINCT ip_address FROM ` + t("wc_orders") + ` WHERE ip_address IS NOT NULL AND ip_address <> ''`,
		`SELECT DISTINCT meta_value FROM ` + t("postmeta") + ` WHERE meta_key = '_customer_ip_address' AND meta_value <> ''`,
		`SELECT DISTINCT c.comment_author_IP FROM ` + t("comments") + ` c JOIN ` + t("posts") +
			` p ON p.ID = c.comment_post_ID AND p.post_type = 'product' WHERE c.comment_author_IP <> ''`,
	}
	ips := []string{}
	for _, q := range queries {
		rows, err := s.db.QueryContext(ctx, q)
		if err != nil {
			continue
		}
		for rows.Next() {
			var ip sql.NullString
			if rows.Scan(&ip) == nil && ip.String != "" {
				ips = append(ips, ip.String)
			}
		}
		rows.Close()
	}
	// The audit trail keeps the caller's address in its JSON data.
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM `+t("cwmerch_audit_log")+` WHERE data LIKE '%"ip":"%'`)
	if err == nil {
		for rows.Next() {
			var raw string
			var d struct {
				IP string `json:"ip"`
			}
			if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &d) == nil && d.IP != "" {
				ips = append(ips, d.IP)
			}
		}
		rows.Close()
	}
	return uniq(ips)
}

// Backfill queues the recorded addresses without a location (nor a recent
// miss) and answers how many.
func (s *Service) Backfill(ctx context.Context) (int, error) {
	if s == nil {
		return 0, nil
	}
	ips := []string{}
	for _, ip := range s.RecordedIPs(ctx) {
		if Locatable(ip) {
			ips = append(ips, ip)
		}
	}
	known := s.read(ctx, ips)
	missing := []string{}
	for _, ip := range ips {
		if c, ok := known[ip]; !ok || (len(c.info) == 0 && time.Since(c.updated) > retryAfter) {
			missing = append(missing, ip)
		}
	}
	s.Enqueue(missing...)
	return len(missing), nil
}

func uniq(ips []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		if ip != "" && !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	return out
}

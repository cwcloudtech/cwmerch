package infra

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"sync"
	"time"

	"cwmerch-api/internal/db"
)

// ErrLocked: another instance (or this one) holds the lock.
var ErrLocked = errors.New("infra: locked")

// Lease is a held lock.
type Lease struct {
	once    sync.Once
	release func()
}

// Release frees the lock (safe to call twice, and on nil).
func (l *Lease) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if l.release != nil {
			l.release()
		}
	})
}

// ReleaseWhen releases the lock once done() reports true (polled every two
// seconds): for a background job whose end the caller can only observe.
func (l *Lease) ReleaseWhen(done func() bool) {
	if l == nil {
		return
	}
	go func() {
		for !done() {
			time.Sleep(2 * time.Second)
		}
		l.Release()
	}()
}

func randomToken() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// onDeadlock runs fn again (a few times, after a short random pause) while the
// database reports a deadlock: several instances racing for the same row.
func onDeadlock[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	for attempt := 0; ; attempt++ {
		v, err := fn()
		if err == nil || !db.IsRetryable(err) || attempt == 5 {
			return v, err
		}
		pause := make([]byte, 1)
		_, _ = rand.Read(pause)
		select {
		case <-ctx.Done():
			return v, ctx.Err()
		case <-time.After(time.Duration(5+int(pause[0])%20) * time.Millisecond):
		}
	}
}

func (s *Service) database() *db.DB {
	if s.woo == nil {
		return nil
	}
	return s.woo.DB
}

// Acquire takes the named lock for every instance: a row of cwmerch_locks,
// renewed while held, so that an instance that died frees it after ttl. When
// the database can't be used (no table yet, an error) the lock falls back to
// this process.
func (s *Service) Acquire(ctx context.Context, name string, ttl time.Duration) (*Lease, error) {
	if ttl <= 0 {
		ttl = time.Minute
	}
	if d := s.database(); d != nil {
		l, err := onDeadlock(ctx, func() (*Lease, error) { return s.acquireDB(ctx, d, name, ttl) })
		if err == nil || errors.Is(err, ErrLocked) {
			return l, err
		}
		slog.Warn("database lock unavailable: locking this instance only", "lock", name, "error", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locals[name] {
		return nil, ErrLocked
	}
	s.locals[name] = true
	return &Lease{release: func() {
		s.mu.Lock()
		delete(s.locals, name)
		s.mu.Unlock()
	}}, nil
}

func (s *Service) acquireDB(ctx context.Context, d *db.DB, name string, ttl time.Duration) (*Lease, error) {
	table := d.T("cwmerch_locks")
	now := time.Now().UTC()
	// a lock whose holder stopped renewing it is free again
	if _, err := d.ExecContext(ctx, `DELETE FROM `+table+` WHERE name = ? AND expires_at < ?`, name, now); err != nil {
		return nil, err
	}
	token := randomToken()
	if _, err := d.ExecContext(ctx, `INSERT INTO `+table+` (name, token, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		name, token, now.Add(ttl), now); err != nil {
		if db.IsDuplicate(err) {
			return nil, ErrLocked
		}
		return nil, err
	}
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(ttl / 3)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				_, _ = d.ExecContext(context.Background(), `UPDATE `+table+` SET expires_at = ? WHERE name = ? AND token = ?`,
					time.Now().UTC().Add(ttl), name, token)
			}
		}
	}()
	return &Lease{release: func() {
		close(stop)
		_, _ = d.ExecContext(context.Background(), `DELETE FROM `+table+` WHERE name = ? AND token = ?`, name, token)
	}}, nil
}

// LockWait is Acquire, retried until wait has passed.
func (s *Service) LockWait(ctx context.Context, name string, ttl, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		l, err := s.Acquire(ctx, name, ttl)
		if err == nil {
			return l.Release, nil
		}
		if !errors.Is(err, ErrLocked) || time.Now().After(deadline) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Allow counts a hit on key for every instance (a fixed window, in
// cwmerch_rate_limits): handled is false when the database can't be used,
// then the caller applies its own, per-instance limit.
func (s *Service) Allow(ctx context.Context, key string, max int, window time.Duration) (allowed, handled bool, retry time.Duration) {
	d := s.database()
	if d == nil || window <= 0 {
		return true, false, 0
	}
	var slotEnd time.Time
	n, err := onDeadlock(ctx, func() (n int64, err error) {
		n, slotEnd, err = s.hit(ctx, d, key, window)
		return n, err
	})
	if err != nil {
		slog.Warn("database rate limit unavailable: limiting per instance", "error", err)
		return true, false, 0
	}
	if n > int64(max) {
		return false, true, time.Until(slotEnd)
	}
	return true, true, 0
}

func (s *Service) hit(ctx context.Context, d *db.DB, key string, window time.Duration) (int64, time.Time, error) {
	table := d.T("cwmerch_rate_limits")
	now := time.Now().UTC()
	slot := now.UnixNano() / int64(window)
	end := time.Unix(0, (slot+1)*int64(window)).UTC()
	if len(key) > 191 {
		key = key[:191]
	}
	// increment and read under the row's lock: the count read is this hit's
	inc := func() (hits int64, found bool, err error) {
		err = d.InTx(ctx, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `UPDATE `+table+` SET hits = hits + 1 WHERE rate_key = ? AND slot = ?`, key, slot)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return err
			}
			found = true
			return tx.QueryRowContext(ctx, `SELECT hits FROM `+table+` WHERE rate_key = ? AND slot = ?`, key, slot).Scan(&hits)
		})
		return hits, found, err
	}
	hits, found, err := inc()
	if err != nil || found {
		return hits, end, err
	}
	// a new slot: create its counter (another instance may do it meanwhile),
	// let the expired ones go, then count the hit
	if _, err := d.ExecContext(ctx, `INSERT INTO `+table+` (rate_key, slot, hits, expires_at) VALUES (?, ?, 0, ?)`, key, slot, end); err != nil {
		if !db.IsDuplicate(err) {
			return 0, end, err
		}
	} else {
		_, _ = d.ExecContext(ctx, `DELETE FROM `+table+` WHERE expires_at < ?`, now)
	}
	hits, _, err = inc()
	return hits, end, err
}

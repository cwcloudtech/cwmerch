package newsletter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"cwmerch-api/internal/email"
	"cwmerch-api/internal/infra"
)

// The job's timings.
const (
	tick = 15 * time.Second
	// syncEvery: the customers list's refresh.
	syncEvery = time.Hour
	// maxConsecutiveFailures: the transport looks down, the run stops (the
	// emails are tried again later).
	maxConsecutiveFailures = 5
	lockName               = "newsletter.sender"
)

// Wake makes the job look at the campaigns now (one just started).
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Start runs the job until ctx ends: every few seconds, the instance that
// holds the lock starts the due campaigns and sends what the limits allow.
func (s *Service) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			s.run(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-s.wake:
			}
		}
	}()
}

func (s *Service) run(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("newsletter: job panicked", "panic", r)
		}
	}()
	lease, err := s.locker.Acquire(ctx, lockName, 2*time.Minute)
	if err != nil {
		if !errors.Is(err, infra.ErrLocked) {
			slog.Warn("newsletter: lock unavailable", "error", err)
		}
		return
	}
	defer lease.Release()
	st := s.Settings(ctx)
	if st.SyncCustomers && time.Since(s.syncedAt()) > syncEvery {
		s.sync(ctx)
	}
	if err := s.startDue(ctx, st); err != nil {
		slog.Warn("newsletter: starting the due campaigns failed", "error", err)
	}
	if err := s.sendBatch(ctx, st); err != nil && ctx.Err() == nil {
		slog.Warn("newsletter: sending failed", "error", err)
	}
	if err := s.finish(ctx); err != nil {
		slog.Warn("newsletter: closing the campaigns failed", "error", err)
	}
}

func (s *Service) syncedAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastSync
}

func (s *Service) sync(ctx context.Context) {
	s.mu.Lock()
	s.lastSync = time.Now()
	s.mu.Unlock()
	res, err := s.SyncCustomers(ctx)
	if err != nil {
		slog.Warn("newsletter: customers sync failed", "error", err)
		return
	}
	if res.Added > 0 || res.Joined > 0 {
		slog.Info("newsletter: customers list updated", "customers", res.Customers, "added", res.Added, "joined", res.Joined)
	}
}

// startDue queues the recipients of the scheduled campaigns whose time has
// come and marks them sending.
func (s *Service) startDue(ctx context.Context, st Settings) error {
	now := time.Now().UTC()
	due, err := s.scanCampaigns(ctx, `status = 'scheduled' AND scheduled_at <= ? ORDER BY scheduled_at, id`, now)
	if err != nil {
		return err
	}
	if len(due) == 0 {
		return nil
	}
	customers, _ := s.systemList(ctx, ListCustomers)
	for _, c := range due {
		res, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_campaigns")+` SET status = 'sending', started_at = ? WHERE id = ? AND status = 'scheduled'`, now, c.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		for _, l := range c.Lists {
			if l == customers && st.SyncCustomers {
				s.sync(ctx)
				break
			}
		}
		n, err := s.enqueue(ctx, c)
		if err != nil {
			return err
		}
		slog.Info("newsletter: campaign started", "campaign", c.ID, "recipients", n)
		s.notify(fmt.Sprintf("[NEWSLETTER] :incoming_envelope: campaign #%d %q started: %d recipient(s), about %d min",
			c.ID, c.Subject, n, st.Minutes(int(n))))
	}
	return nil
}

type queued struct {
	id, campaign, subscriber uint64
	email                    string
	attempts                 int
}

// sendBatch sends, within about a minute, what the limits still allow,
// spacing the emails evenly (with a random part) over the minute.
func (s *Service) sendBatch(ctx context.Context, st Settings) error {
	now := time.Now().UTC()
	q := s.t("cwmerch_mail_queue")
	count := func(since time.Time) (int, error) {
		var n int
		err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+q+` WHERE attempted_at >= ?`, since).Scan(&n)
		return n, err
	}
	lastMin, err := count(now.Add(-time.Minute))
	if err != nil {
		return err
	}
	lastHour, err := count(now.Add(-time.Hour))
	if err != nil {
		return err
	}
	lastDay, err := count(now.Add(-24 * time.Hour))
	if err != nil {
		return err
	}
	budget := min(st.PerMinute-lastMin, st.PerHour-lastHour, st.PerDay-lastDay)
	if budget <= 0 {
		return nil
	}
	rows, err := s.db().QueryContext(ctx, `SELECT q.id, q.campaign_id, q.subscriber_id, q.email, q.attempts FROM `+q+` q JOIN `+s.t("cwmerch_mail_campaigns")+
		` c ON c.id = q.campaign_id WHERE q.status = 'pending' AND c.status = 'sending' AND (q.next_at IS NULL OR q.next_at <= ?) ORDER BY q.campaign_id, q.id LIMIT ?`, now, budget)
	if err != nil {
		return err
	}
	batch := []queued{}
	for rows.Next() {
		var x queued
		if err := rows.Scan(&x.id, &x.campaign, &x.subscriber, &x.email, &x.attempts); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(batch) == 0 {
		return nil
	}
	gap := time.Minute / time.Duration(st.PerMinute)
	from, replyTo := s.from(ctx, st)
	campaigns, files := map[uint64]Campaign{}, map[uint64][]email.Attachment{}
	failures := 0
	for i, x := range batch {
		if i > 0 {
			// 70% to 130% of the even gap: no regular beat
			wait := time.Duration(float64(gap) * (0.7 + 0.6*rand.Float64()))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		// paused or cancelled meanwhile?
		var status string
		if err := s.db().QueryRowContext(ctx, `SELECT status FROM `+s.t("cwmerch_mail_campaigns")+` WHERE id = ?`, x.campaign).Scan(&status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return err
		}
		if status != CampaignSending {
			continue
		}
		c, ok := campaigns[x.campaign]
		if !ok {
			if c, err = s.Campaign(ctx, x.campaign); err != nil {
				return err
			}
			// read once per batch, not per email
			if files[x.campaign], err = s.emailAttachments(ctx, c); err != nil {
				return err
			}
			campaigns[x.campaign] = c
		}
		sub, err := s.Subscriber(ctx, x.subscriber)
		if err != nil || sub.Status != StatusSubscribed {
			_, _ = s.db().ExecContext(ctx, `UPDATE `+q+` SET status = 'skipped', error = 'unsubscribed' WHERE id = ? AND status = 'pending'`, x.id)
			continue
		}
		// claim it: counted by the limits from now on
		at := time.Now().UTC()
		res, err := s.db().ExecContext(ctx, `UPDATE `+q+` SET attempted_at = ?, attempts = attempts + 1 WHERE id = ? AND status = 'pending'`, at, x.id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		subject, html := s.Render(ctx, c, sub, st)
		if err := s.mailer.Sender().SendBulk(ctx, from, sub.Email, replyTo, subject, html, files[x.campaign]); err != nil {
			failures++
			attempts := x.attempts + 1
			if attempts >= MaxAttempts {
				_, _ = s.db().ExecContext(ctx, `UPDATE `+q+` SET status = 'failed', error = ? WHERE id = ?`, cut(err.Error(), 500), x.id)
			} else {
				// 5 then 20 minutes later
				next := at.Add(time.Duration(5*attempts*attempts) * time.Minute)
				_, _ = s.db().ExecContext(ctx, `UPDATE `+q+` SET next_at = ?, error = ? WHERE id = ?`, next, cut(err.Error(), 500), x.id)
			}
			if failures >= maxConsecutiveFailures {
				slog.Warn("newsletter: the email transport keeps failing, sending again later", "error", err)
				return nil
			}
			continue
		}
		failures = 0
		if _, err := s.db().ExecContext(ctx, `UPDATE `+q+` SET status = 'sent', error = '' WHERE id = ?`, x.id); err != nil {
			return err
		}
	}
	return nil
}

// finish closes the sending campaigns with nothing left to send.
func (s *Service) finish(ctx context.Context) error {
	done, err := s.scanCampaigns(ctx, `status = 'sending' AND NOT EXISTS (SELECT 1 FROM `+s.t("cwmerch_mail_queue")+
		` q WHERE q.campaign_id = `+s.t("cwmerch_mail_campaigns")+`.id AND q.status = 'pending')`)
	if err != nil {
		return err
	}
	for _, c := range done {
		res, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_campaigns")+` SET status = 'sent', finished_at = ? WHERE id = ? AND status = 'sending'`, time.Now().UTC(), c.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		slog.Info("newsletter: campaign sent", "campaign", c.ID, "sent", c.Stats.Sent, "failed", c.Stats.Failed)
		s.notify(fmt.Sprintf("[NEWSLETTER] :white_check_mark: campaign #%d %q sent: %d sent, %d failed, %d skipped",
			c.ID, c.Subject, c.Stats.Sent, c.Stats.Failed, c.Stats.Skipped))
	}
	return nil
}

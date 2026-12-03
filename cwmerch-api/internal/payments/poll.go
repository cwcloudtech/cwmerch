package payments

import (
	"context"
	"log/slog"
	"time"

	"cwmerch-api/internal/woo"
)

// noCallback marks an adapter whose provider does not notify the API: its
// pending payments are re-read in the background, for the customer who pays
// and never comes back to the shop.
type noCallback interface{ NoCallback() }

const (
	pollEvery  = 5 * time.Minute
	pollWindow = 3 * 24 * time.Hour // orders older than this are left alone
)

// pollOnly reports a provider without callbacks.
func pollOnly(a Adapter) bool { _, ok := a.(noCallback); return ok }

// StartPolling runs SyncPending every few minutes until ctx is done.
func (s *Service) StartPolling(ctx context.Context) {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.SyncPending(ctx)
		}
	}
}

// SyncPending re-reads the pending orders started with a provider that does
// not notify; Sync is idempotent.
func (s *Service) SyncPending(ctx context.Context) {
	polled := map[string]bool{}
	for id, a := range s.adapters {
		if pollOnly(a) {
			if _, cfg, _ := s.config(ctx, id); a.Configured(cfg) {
				polled[id] = true
			}
		}
	}
	if len(polled) == 0 {
		return
	}
	from := time.Now().UTC().Add(-pollWindow)
	ids := []uint64{}
	for page := 1; ; page++ {
		orders, err := s.woo.Orders(ctx, woo.OrderQuery{Status: "pending", From: &from, Page: page, PerPage: 100})
		if err != nil {
			slog.WarnContext(ctx, "pending payments could not be listed", "error", err)
			return
		}
		for _, o := range orders.Items {
			if polled[o.PaymentMethod] {
				ids = append(ids, o.ID)
			}
		}
		if len(orders.Items) == 0 || int64(page*100) >= orders.Total {
			break
		}
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, _, err := s.Sync(ctx, id); err != nil {
			slog.WarnContext(ctx, "pending payment could not be checked", "order", id, "error", err)
		}
	}
}

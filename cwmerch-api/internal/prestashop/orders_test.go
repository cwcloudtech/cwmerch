package prestashop

import (
	"testing"
	"time"
)

func TestWooStatus(t *testing.T) {
	r := &Reader{}
	special := map[string]int64{"PS_OS_CANCELED": 6, "PS_OS_REFUND": 7, "PS_OS_ERROR": 8}
	cases := []struct {
		id     int64
		st     orderState
		module string
		want   string
	}{
		{6, orderState{}, "ps_checkpayment", "cancelled"},
		{7, orderState{paid: true}, "", "refunded"},
		{8, orderState{}, "", "failed"},
		{5, orderState{delivered: true, paid: true}, "", "completed"},
		{4, orderState{shipped: true}, "", "completed"},
		{2, orderState{paid: true, logable: true}, "", "processing"},
		{10, orderState{}, "ps_wirepayment", "on-hold"},
		{13, orderState{logable: true}, "stripe_official", "on-hold"},
		{20, orderState{}, "stripe_official", "pending"},
	}
	for _, c := range cases {
		if got := r.wooStatus(c.id, c.st, c.module, special); got != c.want {
			t.Errorf("state %d %+v %s: %s, want %s", c.id, c.st, c.module, got, c.want)
		}
	}
}

func TestLocalDate(t *testing.T) {
	paris, _ := time.LoadLocation("Europe/Paris")
	got, ok := localDate("2026-12-14 16:12:42", paris)
	if !ok || !got.Equal(time.Date(2026, 12, 14, 15, 12, 42, 0, time.UTC)) {
		t.Fatalf("got %v %v", got, ok)
	}
	if _, ok := localDate("0000-00-00 00:00:00", paris); ok {
		t.Fatal("a zero date is no date")
	}
}

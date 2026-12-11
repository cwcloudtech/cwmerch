package woo

import (
	"strconv"
	"testing"
	"time"
)

func TestDeliveryCalendarDates(t *testing.T) {
	c := DefaultDeliveryCalendar()
	c.MaxDays = 9
	// Friday 2026-12-11
	at := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, time.UTC) }
	before := c.AvailableDates(at(10, 59))
	if before[0] != "2026-12-11" {
		t.Fatalf("before 11:00: first day %s, want today", before[0])
	}
	after := c.AvailableDates(at(11, 0))
	if after[0] != "2026-12-12" {
		t.Fatalf("at 11:00: first day %s, want tomorrow", after[0])
	}
	for _, d := range after {
		if d == "2026-12-13" || d == "2026-12-20" {
			t.Fatalf("a Sunday is offered: %v", after)
		}
	}
	if last := after[len(after)-1]; last != "2026-12-19" { // 20 is a Sunday
		t.Fatalf("horizon: last %s", last)
	}
	c.OpenDates, c.ClosedDates = []string{"2026-12-13"}, []string{"2026-12-14"}
	got := c.AvailableDates(at(12, 0))
	if got[1] != "2026-12-13" || got[2] != "2026-12-15" {
		t.Fatalf("exceptions: %v", got)
	}
	c.SameDayCutoff, c.MinDays = "", 1
	if d := c.AvailableDates(at(8, 0))[0]; d != "2026-12-13" {
		t.Fatalf("no same day + 1 day: first %s", d)
	}
}

func TestNormalizeDeliveryCalendar(t *testing.T) {
	out, err := NormalizeDeliveryCalendar(DeliveryCalendar{Enabled: true, ClosedWeekdays: []int{0, 0, 6},
		OpenDates: []string{"2026-12-20", "2026-01-01"}, SameDayCutoff: "11:00"}, "2026-12-11")
	if err != nil || len(out.ClosedWeekdays) != 2 || len(out.OpenDates) != 1 || out.MaxDays != 60 {
		t.Fatalf("%+v %v", out, err)
	}
	for _, bad := range []DeliveryCalendar{{SameDayCutoff: "25:00"}, {ClosedWeekdays: []int{7}}, {OpenDates: []string{"20-12-2026"}},
		{OpenDates: []string{"2026-12-20"}, ClosedDates: []string{"2026-12-20"}}, {MaxDays: 400}} {
		if _, err := NormalizeDeliveryCalendar(bad, "2026-12-11"); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestOrderDeliveryDay(t *testing.T) {
	if d := orderDeliveryDay(map[string]string{metaDeliveryDate: "2026-12-24"}); d != "2026-12-24" {
		t.Fatal(d)
	}
	// placed on WordPress with the plugin: 00:01 UTC that day
	ts := time.Date(2026, 12, 24, 0, 1, 0, 0, time.UTC).Unix()
	if d := orderDeliveryDay(map[string]string{metaOrdddLiteTimestamp: strconv.FormatInt(ts, 10)}); d != "2026-12-24" {
		t.Fatal(d)
	}
	if d := orderDeliveryDay(map[string]string{}); d != "" {
		t.Fatal(d)
	}
}

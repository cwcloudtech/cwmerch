package woo

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DeliveryCalendar is the delivery date the customer picks at checkout (a
// cwmerch setting; WooCommerce has none of its own, the WordPress plugins
// such as Order Delivery Date by Tyche have theirs, see orderMetaDeliveryDate).
//
// A day is available when it is within MaxDays, not before the earliest day
// (today until SameDayCutoff in the shop's timezone, else tomorrow; plus
// MinDays), and either open by default (its weekday not in ClosedWeekdays)
// and not in ClosedDates, or in OpenDates (exceptionally open). No quota.
type DeliveryCalendar struct {
	Enabled  bool   `json:"enabled"`
	Required bool   `json:"required"`
	Label    string `json:"label"`
	// ClosedWeekdays: 0 = Sunday … 6 = Saturday.
	ClosedWeekdays []int `json:"closedWeekdays"`
	// SameDayCutoff: "11:00" = same day delivery for orders placed before
	// 11:00; "" = no same day delivery.
	SameDayCutoff string `json:"sameDayCutoff"`
	// MinDays: days added to the earliest day (0 = none).
	MinDays int `json:"minDays"`
	// MaxDays: how far ahead a day can be picked (days from today).
	MaxDays int `json:"maxDays"`
	// OpenDates are exceptionally open ("2026-12-20", a Sunday); ClosedDates
	// are blocked (holidays). "2006-01-02", sorted.
	OpenDates   []string `json:"openDates"`
	ClosedDates []string `json:"closedDates"`
}

const (
	deliveryCalendarSetting = "deliveryCalendar"
	deliveryCalendarMaxDays = 366
)

var cutoffRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// DefaultDeliveryCalendar: off; Sundays closed, same day before 11:00, 60 days.
func DefaultDeliveryCalendar() DeliveryCalendar {
	return DeliveryCalendar{ClosedWeekdays: []int{0}, SameDayCutoff: "11:00", MaxDays: 60, OpenDates: []string{}, ClosedDates: []string{}}
}

// DeliveryCalendarConfig is the saved calendar (DefaultDeliveryCalendar when none).
func (s *Store) DeliveryCalendarConfig(ctx context.Context) DeliveryCalendar {
	c := DefaultDeliveryCalendar()
	_, _, _ = s.Setting(ctx, deliveryCalendarSetting, &c)
	if c.ClosedWeekdays == nil {
		c.ClosedWeekdays = []int{}
	}
	if c.OpenDates == nil {
		c.OpenDates = []string{}
	}
	if c.ClosedDates == nil {
		c.ClosedDates = []string{}
	}
	return c
}

// NormalizeDeliveryCalendar validates c; dates already past are dropped.
func NormalizeDeliveryCalendar(c DeliveryCalendar, today string) (DeliveryCalendar, error) {
	out := DeliveryCalendar{Enabled: c.Enabled, Required: c.Required, Label: strings.TrimSpace(c.Label),
		SameDayCutoff: strings.TrimSpace(c.SameDayCutoff), MinDays: c.MinDays, MaxDays: c.MaxDays,
		ClosedWeekdays: []int{}, OpenDates: []string{}, ClosedDates: []string{}}
	if len([]rune(out.Label)) > 100 {
		return out, refuse(400, "errors.deliveryCalendarInvalid", "The label is too long (100 characters at most)")
	}
	if out.SameDayCutoff != "" && !cutoffRe.MatchString(out.SameDayCutoff) {
		return out, refuse(400, "errors.deliveryCalendarInvalid", "The same day cut-off must be a time (11:00)")
	}
	if out.MinDays < 0 || out.MinDays > 60 {
		return out, refuse(400, "errors.deliveryCalendarInvalid", "The minimum delay must be between 0 and 60 days")
	}
	if out.MaxDays <= 0 {
		out.MaxDays = 60
	}
	if out.MaxDays > deliveryCalendarMaxDays || out.MaxDays < out.MinDays {
		return out, refuse(400, "errors.deliveryCalendarInvalid", "The booking horizon must be between the minimum delay and 366 days")
	}
	seenDay := map[int]bool{}
	for _, d := range c.ClosedWeekdays {
		if d < 0 || d > 6 {
			return out, refuse(400, "errors.deliveryCalendarInvalid", "Weekdays go from 0 (Sunday) to 6 (Saturday)")
		}
		if !seenDay[d] {
			seenDay[d] = true
			out.ClosedWeekdays = append(out.ClosedWeekdays, d)
		}
	}
	sort.Ints(out.ClosedWeekdays)
	dates := func(in []string) ([]string, error) {
		set := map[string]bool{}
		res := []string{}
		for _, v := range in {
			v = strings.TrimSpace(v)
			if _, err := time.Parse("2006-01-02", v); err != nil {
				return nil, refuse(400, "errors.invalidDate", "Dates must be days (2026-12-24)")
			}
			if v >= today && !set[v] {
				set[v] = true
				res = append(res, v)
			}
		}
		if len(res) > 500 {
			return nil, refuse(400, "errors.deliveryCalendarInvalid", "500 exceptional dates at most")
		}
		sort.Strings(res)
		return res, nil
	}
	var err error
	if out.OpenDates, err = dates(c.OpenDates); err != nil {
		return out, err
	}
	if out.ClosedDates, err = dates(c.ClosedDates); err != nil {
		return out, err
	}
	for _, d := range out.OpenDates {
		for _, x := range out.ClosedDates {
			if d == x {
				return out, refuse(400, "errors.deliveryCalendarInvalid", "A date can't be both open and closed: "+d)
			}
		}
	}
	return out, nil
}

// SaveDeliveryCalendar saves the calendar.
func (s *Store) SaveDeliveryCalendar(ctx context.Context, c DeliveryCalendar, by uint64) (DeliveryCalendar, error) {
	out, err := NormalizeDeliveryCalendar(c, s.ShopNow(ctx).Format("2006-01-02"))
	if err != nil {
		return out, err
	}
	if err := s.SaveSetting(ctx, deliveryCalendarSetting, out, by); err != nil {
		return DeliveryCalendar{}, err
	}
	return out, nil
}

// ShopNow is now as a wall time in the shop's timezone.
func (s *Store) ShopNow(ctx context.Context) time.Time { return s.localTime(ctx, now()) }

// AvailableDates lists the days that can be picked, now being the shop's
// wall time.
func (c DeliveryCalendar) AvailableDates(nowLocal time.Time) []string {
	out := []string{}
	today := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, time.UTC)
	first := 1
	if c.SameDayCutoff != "" {
		h, _ := strconv.Atoi(c.SameDayCutoff[:2])
		m, _ := strconv.Atoi(c.SameDayCutoff[3:])
		if nowLocal.Hour()*60+nowLocal.Minute() < h*60+m {
			first = 0
		}
	}
	first += c.MinDays
	maxDays := c.MaxDays
	if maxDays <= 0 {
		maxDays = 60
	}
	closedDay := map[int]bool{}
	for _, d := range c.ClosedWeekdays {
		closedDay[d] = true
	}
	open, closed := map[string]bool{}, map[string]bool{}
	for _, d := range c.OpenDates {
		open[d] = true
	}
	for _, d := range c.ClosedDates {
		closed[d] = true
	}
	for i := first; i <= maxDays; i++ {
		day := today.AddDate(0, 0, i)
		k := day.Format("2006-01-02")
		if open[k] || (!closedDay[int(day.Weekday())] && !closed[k]) {
			out = append(out, k)
		}
	}
	return out
}

// DeliveryDateAvailable: can this day be picked now?
func (c DeliveryCalendar) DeliveryDateAvailable(day string, nowLocal time.Time) bool {
	for _, d := range c.AvailableDates(nowLocal) {
		if d == day {
			return true
		}
	}
	return false
}

// CheckDeliveryDate validates the day picked at checkout ("" when none was
// asked or given); the error explains why.
func (s *Store) CheckDeliveryDate(ctx context.Context, day string) (string, error) {
	c := s.DeliveryCalendarConfig(ctx)
	day = strings.TrimSpace(day)
	if !c.Enabled {
		return "", nil
	}
	if day == "" {
		if c.Required {
			return "", refuse(400, "errors.deliveryDateRequired", "Pick a delivery date")
		}
		return "", nil
	}
	if !c.DeliveryDateAvailable(day, s.ShopNow(ctx)) {
		return "", refuse(400, "errors.deliveryDateUnavailable", "This delivery date is not available, pick another one")
	}
	return day, nil
}

// The order meta of the delivery date: ours (metaDeliveryDate, "Y-m-d") and
// the ones of the Order Delivery Date plugin (Tyche), so that a WordPress on
// the same database shows a date picked on cwmerch and cwmerch shows one
// picked on WordPress: the timestamp (00:01 UTC that day; "_orddd_lite_" for
// the free version, "_orddd_" for the Pro one) and the formatted date under
// the plugin's label ("Delivery Date" by default).
const (
	metaOrdddTimestamp     = "_orddd_timestamp"
	metaOrdddLiteTimestamp = "_orddd_lite_timestamp"
)

// ordddLabel is the meta key under which the plugin keeps the formatted date.
func (s *Store) ordddLabel(ctx context.Context) string {
	for _, k := range []string{"orddd_delivery_date_field_label", "orddd_lite_delivery_date_field_label"} {
		if v := strings.TrimSpace(s.Option(ctx, k)); v != "" {
			return v
		}
	}
	return "Delivery Date"
}

// deliveryDateMeta is the order meta that records a delivery day.
func (s *Store) deliveryDateMeta(ctx context.Context, day string) map[string]string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return nil
	}
	ts := strconv.FormatInt(t.Add(time.Minute).Unix(), 10)
	return map[string]string{
		metaDeliveryDate:       day,
		metaOrdddTimestamp:     ts,
		metaOrdddLiteTimestamp: ts,
		s.ordddLabel(ctx):      t.Format("2 January, 2006"),
	}
}

// orderDeliveryDay reads an order's delivery day: ours, else the plugin's
// timestamp (an order placed on WordPress).
func orderDeliveryDay(meta map[string]string) string {
	if d := deliveryDay(meta[metaDeliveryDate]); d != "" {
		return d
	}
	for _, k := range []string{metaOrdddTimestamp, metaOrdddLiteTimestamp} {
		if ts, err := strconv.ParseInt(strings.TrimSpace(meta[k]), 10, 64); err == nil && ts > 0 {
			return time.Unix(ts, 0).UTC().Format("2006-01-02")
		}
	}
	return ""
}

// PublicDeliveryCalendar is what the checkout needs.
type PublicDeliveryCalendar struct {
	Enabled  bool     `json:"enabled"`
	Required bool     `json:"required"`
	Label    string   `json:"label,omitempty"`
	Dates    []string `json:"dates"`
}

// PublicDeliveryCalendar is the calendar with the days that can be picked now.
func (s *Store) PublicDeliveryCalendar(ctx context.Context) PublicDeliveryCalendar {
	c := s.DeliveryCalendarConfig(ctx)
	if !c.Enabled {
		return PublicDeliveryCalendar{Dates: []string{}}
	}
	return PublicDeliveryCalendar{Enabled: true, Required: c.Required, Label: c.Label, Dates: c.AvailableDates(s.ShopNow(ctx))}
}

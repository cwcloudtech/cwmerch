// Package newsletter is cwmerch's own newsletter, after WordPress' MailPoet:
// mailing lists, their subscribers and the campaigns (one email to one or
// more lists), sent through the shop's email transport (the one its other
// emails use: CWCloud, Brevo, SendGrid or SMTP).
//
// A campaign is never sent at once: starting it queues one row per recipient
// (cwmerch_mail_queue), and a background job sends them one by one, spaced
// out (the "newsletter" settings: at most so many per minute, per hour and
// per day, with a random gap between two emails), so that neither the
// provider nor the mailboxes take the campaign for spam. A failed email is
// retried later (3 attempts); one instance sends at a time (a shared lock).
//
// The "customers" list is the shop's customers (accounts and guest orders),
// kept up to date by the job; every email carries its recipient's
// unsubscribe link, and an unsubscribed address gets no campaign any more.
package newsletter

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"cwmerch-api/internal/db"
	"cwmerch-api/internal/infra"
	"cwmerch-api/internal/woo"
	"cwmerch-api/internal/wooemail"
)

// The built-in lists (system_key).
const (
	ListCustomers  = "customers"
	ListNewsletter = "newsletter"
)

// Subscriber statuses.
const (
	StatusSubscribed   = "subscribed"
	StatusUnsubscribed = "unsubscribed"
	StatusBounced      = "bounced"
)

// Campaign statuses.
const (
	CampaignDraft     = "draft"
	CampaignScheduled = "scheduled"
	CampaignSending   = "sending"
	CampaignPaused    = "paused"
	CampaignSent      = "sent"
	CampaignCancelled = "cancelled"
)

// Queue statuses.
const (
	QueuePending = "pending"
	QueueSent    = "sent"
	QueueFailed  = "failed"
	QueueSkipped = "skipped"
)

// MaxAttempts is how many times an email is tried before it is failed.
const MaxAttempts = 3

// Settings is the "newsletter" document of cwmerch_settings.
type Settings struct {
	// PerMinute, PerHour, PerDay cap the emails sent (every attempt counts),
	// whatever the campaigns: the job spaces them evenly within the minute.
	PerMinute int `json:"perMinute"`
	PerHour   int `json:"perHour"`
	PerDay    int `json:"perDay"`
	// FromEmail replaces the shop's sender address ("" = WooCommerce's
	// "From" address, else the administration email, else CWMERCH_MAIL_FROM); ReplyTo is where the answers go ("" = the sender).
	FromEmail string `json:"fromEmail"`
	ReplyTo   string `json:"replyTo"`
	// Footer is added under every campaign (e.g. the company's postal
	// address), above the unsubscribe link.
	Footer string `json:"footer"`
	// BannerColor is the emails' banner (#rrggbb; "" = the shop's main colour).
	BannerColor string `json:"bannerColor"`
	// SyncCustomers keeps the "customers" list up to date (every hour and
	// before a campaign sent to it starts).
	SyncCustomers bool `json:"syncCustomers"`
	// FormEnabled shows the subscription form in the storefront's footer.
	FormEnabled bool `json:"formEnabled"`
}

// DefaultSettings are careful limits that suit a new sending domain.
func DefaultSettings() Settings {
	return Settings{PerMinute: 10, PerHour: 300, PerDay: 2000, SyncCustomers: true}
}

func (s *Settings) normalize() {
	clamp := func(v, lo, hi, def int) int {
		if v <= 0 {
			return def
		}
		return max(lo, min(hi, v))
	}
	d := DefaultSettings()
	s.PerMinute = clamp(s.PerMinute, 1, 600, d.PerMinute)
	s.PerHour = clamp(s.PerHour, 1, 20000, d.PerHour)
	s.PerDay = clamp(s.PerDay, 1, 200000, d.PerDay)
	s.FromEmail, s.ReplyTo = strings.TrimSpace(s.FromEmail), strings.TrimSpace(s.ReplyTo)
	s.Footer, s.BannerColor = strings.TrimSpace(s.Footer), strings.TrimSpace(s.BannerColor)
}

// Minutes estimates how long n emails take within the three limits: a full
// day's (hour's) quota waits for the next day (hour).
func (s Settings) Minutes(n int) int64 {
	if n <= 0 {
		return 0
	}
	days := (n - 1) / max(s.PerDay, 1)
	n -= days * s.PerDay
	hours := (n - 1) / max(s.PerHour, 1)
	n -= hours * s.PerHour
	perMin := max(s.PerMinute, 1)
	return int64(days*1440 + hours*60 + (n+perMin-1)/perMin)
}

// Locker takes a lock every instance sees (infra.Service).
type Locker interface {
	Acquire(ctx context.Context, name string, ttl time.Duration) (*infra.Lease, error)
}

// Service holds the newsletter's data and sends its campaigns.
type Service struct {
	woo    *woo.Store
	mailer *wooemail.Mailer
	locker Locker
	// APIBaseURL builds the unsubscribe links and absolute image addresses;
	// UIBaseURL the links to the shop.
	APIBaseURL, UIBaseURL string
	// Notify posts a campaign's start and end (Discord), optional.
	Notify func(text string)

	wake     chan struct{}
	mu       sync.Mutex
	lastSync time.Time
}

// New builds the service; Start runs its job.
func New(w *woo.Store, mailer *wooemail.Mailer, locker Locker, apiBaseURL, uiBaseURL string) *Service {
	return &Service{woo: w, mailer: mailer, locker: locker, APIBaseURL: strings.TrimRight(apiBaseURL, "/"),
		UIBaseURL: strings.TrimRight(uiBaseURL, "/"), wake: make(chan struct{}, 1)}
}

func (s *Service) db() *db.DB { return s.woo.DB }

func (s *Service) t(name string) string { return s.woo.DB.T(name) }

func (s *Service) notify(text string) {
	if s.Notify != nil {
		s.Notify(text)
	}
}

// Settings reads the newsletter settings (defaults when never saved).
func (s *Service) Settings(ctx context.Context) Settings {
	st := DefaultSettings()
	_, _, _ = s.woo.Setting(ctx, "newsletter", &st)
	st.normalize()
	return st
}

// SettingsView is the settings plus what the screen shows next to them.
type SettingsView struct {
	Settings
	// Transport is how the emails go out (cwcloud, brevo, sendgrid, smtp;
	// "" = none: no campaign can start).
	Transport string `json:"transport"`
	// ShopFrom is the sender when FromEmail is empty: the shop's "From"
	// address, else its administration email, else CWMERCH_MAIL_FROM.
	ShopFrom string `json:"shopFrom"`
	// ShopColor is the shop's main colour (when BannerColor is empty).
	ShopColor string `json:"shopColor"`
}

// View is the settings for the screen.
func (s *Service) View(ctx context.Context) SettingsView {
	st := s.Settings(ctx)
	return SettingsView{Settings: st, Transport: s.mailer.Sender().Transport(ctx), ShopFrom: s.defaultFrom(ctx), ShopColor: s.mailer.BrandColor(ctx)}
}

// SaveSettings writes them, decoded over the current ones by the caller.
func (s *Service) SaveSettings(ctx context.Context, st Settings, by uint64) (SettingsView, error) {
	st.normalize()
	for _, a := range []string{st.FromEmail, st.ReplyTo} {
		if a != "" && !validEmail(a) {
			return SettingsView{}, refuse(http.StatusBadRequest, "errors.invalidEmail", "Invalid email address: "+a)
		}
	}
	if st.BannerColor != "" && !wooemail.IsHexColor(st.BannerColor) {
		return SettingsView{}, refuse(http.StatusBadRequest, "errors.invalidColor", "The colour must be like #1f6feb")
	}
	if err := s.woo.SaveSetting(ctx, "newsletter", st, by); err != nil {
		return SettingsView{}, err
	}
	return s.View(ctx), nil
}

func refuse(status int, code, message string) error {
	return &woo.Error{Status: status, Code: code, Message: message}
}

// normEmail is an address as stored: trimmed, lower case ("" when invalid).
func normEmail(v string) string {
	v = strings.TrimSpace(v)
	if a, err := mail.ParseAddress(v); err == nil {
		v = a.Address
	}
	v = strings.ToLower(v)
	if !validEmail(v) {
		return ""
	}
	return v
}

func validEmail(v string) bool {
	if len(v) > 190 || strings.ContainsAny(v, " \t\r\n<>,;") {
		return false
	}
	at := strings.LastIndexByte(v, '@')
	if at < 1 || at == len(v)-1 || !strings.Contains(v[at:], ".") {
		return false
	}
	_, err := mail.ParseAddress(v)
	return err == nil
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func likeEscape(v string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
}

func nullIfZero(n uint64) any {
	if n == 0 {
		return nil
	}
	return n
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

func cut(v string, n int) string {
	r := []rune(strings.TrimSpace(v))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

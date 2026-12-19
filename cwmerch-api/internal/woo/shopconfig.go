package woo

import (
	"context"
	"regexp"
	"strings"
)

// Languages the storefront, account, back office and emails are available in.
// PDF exports (invoices, accounting) stay in English or French.
var SupportedLanguages = []string{"en", "fr", "ar"}

// DefaultLanguageFlags is the flag (ISO country code) shown for each language
// in the language menu unless the shop picks another one.
var DefaultLanguageFlags = map[string]string{"en": "GB", "fr": "FR", "ar": "TN"}

var countryCodeRe = regexp.MustCompile(`^[A-Z]{2}$`)

// ShopConfig switches the public shop (cwmerch can run as an internal
// information system only: back office, accounting, AI, no storefront) and
// lists the languages the shop offers.
type ShopConfig struct {
	ShopEnabled         bool     `json:"shopEnabled"`
	ClosedMessage       string   `json:"closedMessage"`
	RegistrationEnabled bool     `json:"registrationEnabled"`
	Languages           []string `json:"languages"`
	DefaultLanguage     string   `json:"defaultLanguage"`
	// LanguageFlags is the flag of each language in the language menu (ISO
	// country code: "fr": "BE"); read, every supported language has one (the
	// default where none was picked); saved, only the ones differing from
	// DefaultLanguageFlags are kept. Omitted in an update: unchanged.
	LanguageFlags map[string]string `json:"languageFlags"`
	// HidePoweredBy hides the storefront footer's "Powered by cwmerch <version>"
	// (shown by default). Omitted in an update: unchanged.
	HidePoweredBy *bool `json:"hidePoweredBy"`
	// RequireShipping: the checkout always asks for a delivery address, after
	// the billing one (before it with ShippingFirst). Omitted in an update:
	// unchanged.
	RequireShipping *bool `json:"requireShippingAddress"`
	// ShippingFirst puts that delivery address before the billing one (with
	// RequireShipping only). Omitted in an update: unchanged.
	ShippingFirst *bool `json:"shippingAddressFirst"`
	// HideShippingCalculator removes the cart's "Calculate shipping" form
	// (shown by default). Omitted in an update: unchanged.
	HideShippingCalculator *bool `json:"hideShippingCalculator"`
	// PaymentOrder is the order of the payment methods at checkout (gateway
	// ids, online ones included: "flouci", "cod"…); the first one offered is
	// preselected, those not listed follow. Omitted in an update: unchanged.
	PaymentOrder *[]string `json:"paymentOrder"`
	// WhatsApp is the shop's WhatsApp number (international format); set, the
	// storefront shows a WhatsApp button. Omitted in an update: unchanged. It is
	// the one of the appearance's social networks (kept there).
	WhatsApp *string `json:"whatsapp"`
	// CurrencySymbol is how every amount in the shop currency shows it
	// (storefront, back office, emails, invoices, accounting): one of the
	// currency's labels (cwmerch_currency_labels: "TND", "DT", "د.ت"); "" =
	// its usual symbol. Omitted in an update: unchanged.
	CurrencySymbol *string `json:"currencySymbol"`
	// OrderReceivedMessage is the shop's text on the "Order received" page
	// (placeholders {order_number}, {delivery_date}, {customer_first_name},
	// {phone}); it replaces "We will call you…" when the order is confirmed by
	// phone. "" = the usual texts. Omitted in an update: unchanged.
	OrderReceivedMessage *string `json:"orderReceivedMessage"`
	// PauseStatusEmails: a status changed in the back office (or the API)
	// sends no email to the customer — to use temporarily while updating late
	// orders. Checkout and payments still send theirs. Omitted in an update:
	// unchanged.
	PauseStatusEmails *bool `json:"pauseStatusEmails"`
	// Preprod: the whole storefront is reserved to the shop's administrators
	// (WordPress administrators and shop managers): signed out, only the
	// sign-in screen shows; any other account gets a 403. The data API answers
	// 401/403 the same way, nothing is indexed. Omitted in an update: unchanged.
	Preprod *bool `json:"preprod"`
}

// orderReceivedMessageMax bounds the "Order received" text.
const orderReceivedMessageMax = 2000

var whatsAppRe = regexp.MustCompile(`^(?:\+|00)[\d .()-]+$`)

// validWhatsApp: wa.me links need the country code.
func validWhatsApp(v string) bool {
	n := len(strings.TrimPrefix(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, v), "00"))
	return whatsAppRe.MatchString(v) && n >= 8 && n <= 15
}

var whatsAppLink = regexp.MustCompile(`(?i)^(?:https?://)?(?:wa\.me/|(?:api|web)\.whatsapp\.com/send/?\?(?:.*&)?phone=)\+?(\d{8,15})\b`)

// WhatsAppNumber is the number of the shop's WhatsApp field, which may also
// hold a wa.me link ("" when it isn't an international number).
func WhatsAppNumber(v string) string {
	v = strings.TrimSpace(v)
	if m := whatsAppLink.FindStringSubmatch(v); m != nil {
		return "+" + m[1]
	}
	if validWhatsApp(v) {
		return v
	}
	return ""
}

// socialWhatsApp is the WhatsApp field of the appearance's social networks.
func (s *Store) socialWhatsApp(ctx context.Context) string {
	var a struct {
		Social map[string]string `json:"social"`
	}
	_, _, _ = s.Setting(ctx, "appearance", &a)
	return strings.TrimSpace(a.Social["whatsapp"])
}

// legacyWhatsApp is a number saved by 1.4.67 with the shop's own settings.
func (s *Store) legacyWhatsApp(ctx context.Context) string {
	var c struct {
		WhatsApp string `json:"whatsapp"`
	}
	_, _, _ = s.Setting(ctx, "shop", &c)
	return strings.TrimSpace(c.WhatsApp)
}

// dropLegacyWhatsApp forgets it, once the appearance holds the number.
func (s *Store) dropLegacyWhatsApp(ctx context.Context, by uint64) error {
	if s.legacyWhatsApp(ctx) == "" {
		return nil
	}
	doc := map[string]any{}
	if _, _, err := s.Setting(ctx, "shop", &doc); err != nil {
		return err
	}
	delete(doc, "whatsapp")
	return s.SaveSetting(ctx, "shop", doc, by)
}

// saveSocialWhatsApp changes only that field of the stored appearance.
func (s *Store) saveSocialWhatsApp(ctx context.Context, v string, by uint64) error {
	if v == s.socialWhatsApp(ctx) {
		return nil
	}
	doc := map[string]any{}
	if _, _, err := s.Setting(ctx, "appearance", &doc); err != nil {
		return err
	}
	social, _ := doc["social"].(map[string]any)
	if social == nil {
		social = map[string]any{}
	}
	social["whatsapp"] = v
	doc["social"] = social
	return s.SaveSetting(ctx, "appearance", doc, by)
}

func supportedLanguage(l string) bool {
	for _, s := range SupportedLanguages {
		if s == l {
			return true
		}
	}
	return false
}

// ShopConfig reads the switch (open, every language, by default).
func (s *Store) ShopConfig(ctx context.Context) ShopConfig {
	c := ShopConfig{ShopEnabled: true, RegistrationEnabled: true}
	_, _, _ = s.Setting(ctx, "shop", &c)
	if len(c.Languages) == 0 {
		c.Languages = append([]string{}, SupportedLanguages...)
	}
	c.LanguageFlags = effectiveFlags(c.LanguageFlags)
	if c.HidePoweredBy == nil {
		hide := false
		c.HidePoweredBy = &hide
	}
	if c.ShippingFirst == nil {
		c.ShippingFirst = new(bool)
	}
	if c.HideShippingCalculator == nil {
		c.HideShippingCalculator = new(bool)
	}
	if c.PaymentOrder == nil {
		c.PaymentOrder = &[]string{}
	}
	if c.RequireShipping == nil {
		c.RequireShipping = new(bool)
	}
	if c.CurrencySymbol == nil {
		c.CurrencySymbol = new(string)
	}
	if c.OrderReceivedMessage == nil {
		c.OrderReceivedMessage = new(string)
	}
	if c.PauseStatusEmails == nil {
		c.PauseStatusEmails = new(bool)
	}
	if c.Preprod == nil {
		c.Preprod = new(bool)
	}

	if v := s.socialWhatsApp(ctx); v != "" || c.WhatsApp == nil {
		c.WhatsApp = &v // else one saved by 1.4.67, before it was shared
	}
	if c.DefaultLanguage == "" || !contains(strings.Join(c.Languages, ","), c.DefaultLanguage) {
		c.DefaultLanguage = c.Languages[0]
		if wp := strings.ToLower(s.Option(ctx, "WPLANG")); wp != "" {
			for _, l := range c.Languages {
				if strings.HasPrefix(wp, l) {
					c.DefaultLanguage = l
				}
			}
		}
	}
	return c
}

// SaveShopConfig validates and writes the switch and the languages.
func (s *Store) SaveShopConfig(ctx context.Context, c ShopConfig, by uint64) (ShopConfig, error) {
	cur := s.ShopConfig(ctx)
	if c.Languages == nil {
		// languages omitted (a partial update): keep the current ones
		c.Languages = cur.Languages
		if c.DefaultLanguage == "" {
			c.DefaultLanguage = cur.DefaultLanguage
		}
	}
	if c.HidePoweredBy == nil {
		c.HidePoweredBy = cur.HidePoweredBy
	}
	if c.ShippingFirst == nil {
		c.ShippingFirst = cur.ShippingFirst
	}
	if c.HideShippingCalculator == nil {
		c.HideShippingCalculator = cur.HideShippingCalculator
	}
	if c.PaymentOrder == nil {
		c.PaymentOrder = cur.PaymentOrder
	} else {
		ids, seen := []string{}, map[string]bool{}
		for _, id := range *c.PaymentOrder {
			if id = strings.ToLower(strings.TrimSpace(id)); id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		c.PaymentOrder = &ids
	}
	if c.RequireShipping == nil {
		c.RequireShipping = cur.RequireShipping
	}
	if c.CurrencySymbol == nil {
		c.CurrencySymbol = cur.CurrencySymbol
	} else if v := strings.TrimSpace(*c.CurrencySymbol); v != *cur.CurrencySymbol {
		if v != "" {
			labels, _ := s.CurrencyLabels(ctx, s.Currency(ctx))
			known := false
			for _, l := range labels {
				known = known || l == v
			}
			if !known {
				return ShopConfig{}, refuse(400, "errors.currencyLabelUnknown", "Pick one of the currency's labels: "+strings.Join(labels, ", "))
			}
		}
		c.CurrencySymbol = &v
	}
	if c.Preprod == nil {
		c.Preprod = cur.Preprod
	}
	if c.PauseStatusEmails == nil {
		c.PauseStatusEmails = cur.PauseStatusEmails
	}
	if c.OrderReceivedMessage == nil {
		c.OrderReceivedMessage = cur.OrderReceivedMessage
	} else {
		v := strings.TrimSpace(*c.OrderReceivedMessage)
		if len([]rune(v)) > orderReceivedMessageMax {
			return ShopConfig{}, refuse(400, "errors.orderReceivedMessageTooLong", "The \"Order received\" text is limited to 2000 characters")
		}
		c.OrderReceivedMessage = &v
	}
	if c.WhatsApp == nil {
		c.WhatsApp = cur.WhatsApp
	} else {
		v := strings.TrimSpace(*c.WhatsApp)
		if v != "" && v != *cur.WhatsApp && WhatsAppNumber(v) == "" {
			return ShopConfig{}, refuse(400, "errors.invalidWhatsapp", "The WhatsApp number must be in the international format (+216 12 345 678)")
		}
		c.WhatsApp = &v
	}
	if c.LanguageFlags == nil {
		c.LanguageFlags = cur.LanguageFlags
	}
	flags := map[string]string{}
	for l, cc := range c.LanguageFlags {
		l, cc = strings.ToLower(strings.TrimSpace(l)), strings.ToUpper(strings.TrimSpace(cc))
		if !supportedLanguage(l) {
			return ShopConfig{}, refuse(400, "errors.unsupportedLanguage", "Unsupported language: "+l)
		}
		if cc == "" || cc == DefaultLanguageFlags[l] {
			continue // the default flag
		}
		if !countryCodeRe.MatchString(cc) {
			return ShopConfig{}, refuse(400, "errors.invalidLanguageFlag", "A language's flag is a country's ISO code (2 letters): "+cc)
		}
		flags[l] = cc
	}
	c.LanguageFlags = flags
	seen := map[string]bool{}
	langs := []string{}
	for _, l := range c.Languages {
		l = strings.ToLower(strings.TrimSpace(l))
		if !supportedLanguage(l) {
			return ShopConfig{}, refuse(400, "errors.unsupportedLanguage", "Unsupported language: "+l)
		}
		if !seen[l] {
			seen[l] = true
			langs = append(langs, l)
		}
	}
	if len(langs) == 0 {
		return ShopConfig{}, refuse(400, "errors.languageRequired", "At least one language must be enabled")
	}
	c.Languages = langs
	if c.DefaultLanguage == "" {
		c.DefaultLanguage = langs[0]
	}
	if !seen[c.DefaultLanguage] {
		return ShopConfig{}, refuse(400, "errors.invalidDefaultLanguage", "The default language must be one of the enabled languages")
	}
	if err := s.saveSocialWhatsApp(ctx, *c.WhatsApp, by); err != nil {
		return ShopConfig{}, err
	}
	c.WhatsApp = nil
	if err := s.SaveSetting(ctx, "shop", c, by); err != nil {
		return ShopConfig{}, err
	}
	return s.ShopConfig(ctx), nil
}

// effectiveFlags is every supported language's flag: the one picked, else
// the default.
func effectiveFlags(picked map[string]string) map[string]string {
	out := make(map[string]string, len(SupportedLanguages))
	for _, l := range SupportedLanguages {
		out[l] = DefaultLanguageFlags[l]
		if cc := strings.ToUpper(strings.TrimSpace(picked[l])); countryCodeRe.MatchString(cc) {
			out[l] = cc
		}
	}
	return out
}

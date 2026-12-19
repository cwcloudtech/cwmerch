package woo

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
)

// CheckoutField is an extra field of the checkout form ("Message to go with
// the bouquet"...), on top of WooCommerce's addresses and order notes. Its
// value is saved in the order's meta under Key (a visible key, so that
// WordPress shows it in the order's "Custom fields" box), shown in the back
// office, the customer's order, the emails and the invoice / purchase order.
type CheckoutField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Placeholder string `json:"placeholder,omitempty"`
	// Type is text (one line) or textarea (several lines).
	Type     string `json:"type"`
	Required bool   `json:"required"`
	// MaxLength in characters (default and at most 2000).
	MaxLength int `json:"maxLength"`
}

// OrderField is the value of one checkout field in an order.
type OrderField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

const (
	checkoutFieldsSetting  = "checkoutFields"
	checkoutFieldMaxLength = 2000
	checkoutFieldsMax      = 20
)

// checkoutFieldReserved are order meta keys WooCommerce, its plugins or
// cwmerch already use.
var checkoutFieldReserved = []string{metaDeliveryDate, metaOrdddTimestamp, metaOrdddLiteTimestamp, "Delivery Date", "is_vat_exempt", "order_comments", "customer_note", "payment_method"}

// checkoutDoc is the checkoutFields setting: the extra fields, the standard
// address fields' layout and the phone check.
type checkoutDoc struct {
	Fields  []CheckoutField `json:"fields"`
	Address []AddressField  `json:"address,omitempty"`
	// ShippingAddress is the delivery address's own layout (since 1.5.18);
	// none = the same as the billing one (Address).
	ShippingAddress []AddressField `json:"shippingAddress,omitempty"`
	PhoneValidation string         `json:"phoneValidation,omitempty"`
}

func (s *Store) checkoutDoc(ctx context.Context) checkoutDoc {
	var doc checkoutDoc
	_, _, _ = s.Setting(ctx, checkoutFieldsSetting, &doc)
	if doc.Fields == nil {
		doc.Fields = []CheckoutField{}
	}
	return doc
}

// CheckoutFields are the shop's extra checkout fields, in order.
func (s *Store) CheckoutFields(ctx context.Context) []CheckoutField {
	return s.checkoutDoc(ctx).Fields
}

// AddressField is one standard field of the checkout's addresses: its place
// (the list's order), whether it is asked for, required, and its title.
type AddressField struct {
	Key string `json:"key"`
	// Label replaces the usual title ("" = the storefront's wording, in
	// the visitor's language).
	Label    string `json:"label,omitempty"`
	Required bool   `json:"required"`
	// Hidden: not asked for (never a required field).
	Hidden bool `json:"hidden,omitempty"`
}

// AddressFieldKeys are the standard address fields, in their usual order.
// The email and the country are always asked for and required (order
// emails, taxes and shipping); the state is required whenever the shop
// delivers to some states only; the phone whenever the order is confirmed
// by phone.
var AddressFieldKeys = []string{"firstName", "lastName", "company", "country", "address1", "address2", "postcode", "city", "state", "email", "phone"}

var addressRequiredByDefault = map[string]bool{"firstName": true, "lastName": true, "country": true, "address1": true, "postcode": true, "city": true, "email": true}

// addressLocked are always shown and required.
var addressLocked = map[string]bool{"email": true, "country": true}

// Phone checks: basic (8 to 15 digits) or international (a number valid in
// the customer's country, or in any country when written with its +code).
const (
	PhoneBasic         = "basic"
	PhoneInternational = "international"
)

// normalizeAddressFields completes and fixes a layout: every standard field
// once, in the order given then the usual one for those left out.
func normalizeAddressFields(in []AddressField) []AddressField {
	out := make([]AddressField, 0, len(AddressFieldKeys))
	seen := map[string]bool{}
	add := func(f AddressField) {
		f.Label = strings.TrimSpace(f.Label)
		if utf8.RuneCountInString(f.Label) > 120 {
			f.Label = string([]rune(f.Label)[:120])
		}
		if addressLocked[f.Key] {
			f.Required, f.Hidden = true, false
		}
		if f.Hidden {
			f.Required = false
		}
		out = append(out, f)
		seen[f.Key] = true
	}
	for _, f := range in {
		if slices.Contains(AddressFieldKeys, f.Key) && !seen[f.Key] {
			add(f)
		}
	}
	for _, k := range AddressFieldKeys {
		if !seen[k] {
			add(AddressField{Key: k, Required: addressRequiredByDefault[k]})
		}
	}
	return out
}

// AddressFields is the checkout's address layout (every standard field).
func (s *Store) AddressFields(ctx context.Context) []AddressField {
	return normalizeAddressFields(s.checkoutDoc(ctx).Address)
}

// ShippingAddressFields is the delivery address's layout: its own when the
// shop set one, else the billing one; own reports which.
func (s *Store) ShippingAddressFields(ctx context.Context) (layout []AddressField, own bool) {
	doc := s.checkoutDoc(ctx)
	if len(doc.ShippingAddress) > 0 {
		return normalizeAddressFields(doc.ShippingAddress), true
	}
	return normalizeAddressFields(doc.Address), false
}

// PhoneValidation is the shop's phone check (basic by default).
func (s *Store) PhoneValidation(ctx context.Context) string {
	if s.checkoutDoc(ctx).PhoneValidation == PhoneInternational {
		return PhoneInternational
	}
	return PhoneBasic
}

// SaveCheckoutLayout saves the address layout and the phone check (the
// extra fields are left as they are). A nil address keeps the saved one,
// "" phone validation too. shipping: nil keeps the delivery address's
// layout, an empty list makes it the billing one again, a list is its own.
func (s *Store) SaveCheckoutLayout(ctx context.Context, address []AddressField, shipping *[]AddressField, phone string, by uint64) ([]AddressField, string, error) {
	doc := s.checkoutDoc(ctx)
	if address != nil {
		doc.Address = normalizeAddressFields(address)
	}
	if shipping != nil {
		doc.ShippingAddress = nil
		if len(*shipping) > 0 {
			doc.ShippingAddress = normalizeAddressFields(*shipping)
		}
	}
	switch phone {
	case "":
	case PhoneBasic, PhoneInternational:
		doc.PhoneValidation = phone
	default:
		return nil, "", refuse(400, "errors.invalidPhoneValidation", "Phone validation: basic or international")
	}
	if err := s.SaveSetting(ctx, checkoutFieldsSetting, doc, by); err != nil {
		return nil, "", err
	}
	if doc.PhoneValidation != PhoneInternational {
		doc.PhoneValidation = PhoneBasic
	}
	return normalizeAddressFields(doc.Address), doc.PhoneValidation, nil
}

// SaveCheckoutFields replaces the definitions (values already saved in
// orders stay).
func (s *Store) SaveCheckoutFields(ctx context.Context, fields []CheckoutField, by uint64) ([]CheckoutField, error) {
	if len(fields) > checkoutFieldsMax {
		return nil, refuse(400, "errors.checkoutFieldsTooMany", "20 checkout fields at most")
	}
	out := make([]CheckoutField, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		f.Key, f.Label, f.Placeholder = strings.TrimSpace(f.Key), strings.TrimSpace(f.Label), strings.TrimSpace(f.Placeholder)
		if f.Label == "" {
			return nil, refuse(400, "errors.checkoutFieldLabel", "Each checkout field needs a title")
		}
		if !productFieldKeyRe.MatchString(f.Key) || slices.Contains(checkoutFieldReserved, f.Key) {
			return nil, refuse(400, "errors.checkoutFieldKey", "Invalid key for the checkout field "+f.Label+" (letters, digits, - and _)")
		}
		if seen[f.Key] {
			return nil, refuse(400, "errors.checkoutFieldDuplicate", "Two checkout fields have the key "+f.Key)
		}
		seen[f.Key] = true
		if f.Type != "textarea" {
			f.Type = "text"
		}
		if f.MaxLength <= 0 || f.MaxLength > checkoutFieldMaxLength {
			f.MaxLength = checkoutFieldMaxLength
		}
		out = append(out, f)
	}
	doc := s.checkoutDoc(ctx)
	doc.Fields = out
	if err := s.SaveSetting(ctx, checkoutFieldsSetting, doc, by); err != nil {
		return nil, err
	}
	return out, nil
}

// CheckoutFieldValues validates what the customer typed (unknown keys are
// ignored) and answers the meta to save with the order.
func CheckoutFieldValues(defs []CheckoutField, in map[string]string, partial bool) (map[string]string, error) {
	out := map[string]string{}
	for _, f := range defs {
		v, sent := in[f.Key]
		if partial && !sent {
			continue
		}
		v = strings.TrimSpace(strings.ReplaceAll(v, "\r\n", "\n"))
		if f.Type == "text" {
			v = strings.Join(strings.Fields(v), " ")
		}
		if v == "" && f.Required && !partial {
			return nil, refuse(400, "errors.checkoutFieldRequired", f.Label+" is required")
		}
		max := f.MaxLength
		if max <= 0 {
			max = checkoutFieldMaxLength
		}
		if utf8.RuneCountInString(v) > max {
			return nil, refuse(400, "errors.checkoutFieldTooLong", f.Label+" is too long")
		}
		if v != "" || partial {
			out[f.Key] = v
		}
	}
	return out, nil
}

// orderFields are the checkout fields an order carries, in the order of the
// definitions (a field removed since then is no longer shown; its meta stays).
func orderFields(defs []CheckoutField, meta map[string]string) []OrderField {
	var out []OrderField
	for _, f := range defs {
		if v := strings.TrimSpace(meta[f.Key]); v != "" {
			out = append(out, OrderField{Key: f.Key, Label: f.Label, Value: v})
		}
	}
	return out
}

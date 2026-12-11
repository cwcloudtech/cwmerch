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

// CheckoutFields are the shop's extra checkout fields, in order.
func (s *Store) CheckoutFields(ctx context.Context) []CheckoutField {
	var doc struct {
		Fields []CheckoutField `json:"fields"`
	}
	_, _, _ = s.Setting(ctx, checkoutFieldsSetting, &doc)
	if doc.Fields == nil {
		return []CheckoutField{}
	}
	return doc.Fields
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
	if err := s.SaveSetting(ctx, checkoutFieldsSetting, map[string]any{"fields": out}, by); err != nil {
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

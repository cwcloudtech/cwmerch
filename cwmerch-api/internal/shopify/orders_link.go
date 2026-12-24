package shopify

import (
	"context"
	"html"
	"strings"
)

// platformOf names the shop an order's source mark comes from.
func platformOf(source string) string {
	prefix, _, _ := strings.Cut(source, ":")
	if name, ok := map[string]string{"shopify": "Shopify", "prestashop": "PrestaShop", "magento": "Magento", "odoo": "Odoo",
		"woocommerce": "WooCommerce"}[prefix]; ok {
		return name
	}
	return "another shop"
}

// nameKey compares product names whatever their case, spaces, dashes and
// HTML entities.
func nameKey(name string) string {
	return normText(strings.NewReplacer("–", "-", "—", "-", "’", "'", "\u00a0", " ").Replace(html.UnescapeString(name)))
}

// productNames are the shop's products by name; 0 when several share it.
func (s *Service) productNames(ctx context.Context) (map[string]uint64, error) {
	names := map[string]uint64{}
	err := s.Woo.EachProductName(ctx, func(id uint64, name string) {
		k := nameKey(name)
		if k == "" {
			return
		}
		if _, twice := names[k]; twice {
			id = 0
		}
		names[k] = id
	})
	return names, err
}

// nameSplits are the ways to read a line's name as a product and a variant
// ("Pull - Bleu - Rouge / M"): the shortest variant first.
func nameSplits(name string) [][2]string {
	out := [][2]string{}
	key := nameKey(name)
	for end := len(key); ; {
		i := strings.LastIndex(key[:end], " - ")
		if i < 0 {
			return out
		}
		out = append(out, [2]string{key[:i], key[i+3:]})
		end = i
	}
}

// linkByName finds the products of an order's lines by their name, then the
// variation by its options. Only sure matches: a name shared by two products,
// or a variant the product doesn't have, leaves the line as it is.
func (s *Service) linkByName(ctx context.Context, names map[string]uint64, o *Order) {
	for i := range o.Lines {
		l := &o.Lines[i]
		if id, ok := names[nameKey(l.Name)]; ok {
			l.ProductID = id
			continue
		}
		for _, sp := range nameSplits(l.Name) {
			id := names[sp[0]]
			if id == 0 {
				continue
			}
			if t, found, err := s.variationOf(ctx, id, strings.Split(sp[1], " / ")); err == nil && found && t.ParentID != 0 {
				l.ProductID, l.VariationID = id, t.ID
				break
			}
		}
	}
}

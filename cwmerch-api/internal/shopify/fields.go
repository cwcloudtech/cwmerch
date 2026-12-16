package shopify

import (
	"context"
	"fmt"
	"strings"

	"cwmerch-api/internal/woo"
)

// importFields copies a product's extra sections (Shopify's metafields) to
// its product fields, creating the fields the shop lacks (foldable sections
// under the description). overwrite: a value already set is replaced, else
// only the empty ones are filled. It answers how many values changed.
func (s *Service) importFields(ctx context.Context, id uint64, p Product, overwrite bool, by uint64) int {
	if len(p.Fields) == 0 || id == 0 {
		return 0
	}
	defs := make([]woo.ProductField, 0, len(p.Fields))
	for _, f := range p.Fields {
		defs = append(defs, woo.ProductField{Key: f.Key, Label: f.Label, Type: f.Type, Placement: "accordion", Visible: true, Source: "shopify"})
	}
	if _, skipped, err := s.Woo.EnsureProductFields(ctx, defs, by); err != nil {
		s.warn(fmt.Sprintf("%s: product fields: %v", p.Title, err))
		return 0
	} else if len(skipped) > 0 {
		s.warn(fmt.Sprintf("%s: %d product field(s) left out, the shop has %d already (%s)", p.Title, len(skipped), woo.ProductFieldsMax, strings.Join(skipped, ", ")))
	}
	current, err := s.Woo.ProductFieldValues(ctx, id)
	if err != nil {
		s.warn(fmt.Sprintf("%s: product fields: %v", p.Title, err))
		return 0
	}
	values := map[string]string{}
	for _, f := range p.Fields {
		old, defined := current[f.Key]
		v := strings.TrimSpace(strings.ReplaceAll(f.Value, "\r\n", "\n"))
		switch {
		case !defined || v == old || (!overwrite && old != ""):
			continue
		case len([]rune(v)) > woo.ProductFieldMaxValue:
			s.warn(fmt.Sprintf("%s: %s is too long for a product field, left out", p.Title, f.Label))
			continue
		}
		values[f.Key] = v
	}
	if len(values) == 0 {
		return 0
	}
	if _, err := s.Woo.SaveProductFieldValues(ctx, id, values); err != nil {
		s.warn(fmt.Sprintf("%s: product fields: %v", p.Title, err))
		return 0
	}
	return len(values)
}

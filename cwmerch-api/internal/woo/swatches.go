package woo

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"cwmerch-api/internal/php"
)

// The shop's color swatches: a color name ("Gris") gives one shade, or two
// for a two-tone, whichever product or attribute uses it. The product pages
// then show the options as swatches instead of a dropdown. The palette is
// cwmerch's own option: neither the products nor their attributes change, and
// without a shade for any of its options an attribute keeps its dropdown.

const optionSwatches = "cwmerch_swatches"

const maxSwatches, maxSwatchName = 1000, 120

// Swatch is a color name and its shades (#rrggbb, one or two).
type Swatch struct {
	Name   string   `json:"name"`
	Colors []string `json:"colors"`
}

// SwatchesInput is the body of PUT /v1/admin/swatches: the colors to add or
// change (no shade: taken out); the others are kept.
type SwatchesInput struct {
	Swatches []Swatch `json:"swatches"`
}

// SwatchUse is a line of the swatches' settings: a color of the palette or a
// value the products offer as an option, with where it is used.
type SwatchUse struct {
	Swatch
	Attributes []string `json:"attributes"`
	Products   int      `json:"products"`
}

// swatchKey compares names whatever their case, accents and separators.
func swatchKey(name string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Swatches is the palette, sorted by name.
func (s *Store) Swatches(ctx context.Context) []Swatch {
	out := []Swatch{}
	if raw := s.Option(ctx, optionSwatches); raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func swatchPalette(list []Swatch) map[string][]string {
	out := make(map[string][]string, len(list))
	for _, sw := range list {
		if k := swatchKey(sw.Name); k != "" && len(sw.Colors) > 0 {
			out[k] = sw.Colors
		}
	}
	return out
}

// optionSwatchesOf gives the shades of the options that have some (nil: none).
func optionSwatchesOf(options []string, palette map[string][]string) map[string][]string {
	var out map[string][]string
	for _, o := range options {
		if c := palette[swatchKey(o)]; len(c) > 0 {
			if out == nil {
				out = map[string][]string{}
			}
			out[o] = c
		}
	}
	return out
}

// mergeSwatches applies the given colors to the palette: a name without a
// shade is taken out, the names not given are kept.
func mergeSwatches(cur, in []Swatch) ([]Swatch, error) {
	byKey := map[string]Swatch{}
	for _, sw := range cur {
		byKey[swatchKey(sw.Name)] = sw
	}
	for _, sw := range in {
		name := strings.Join(strings.Fields(sw.Name), " ")
		k := swatchKey(name)
		if k == "" || len([]rune(name)) > maxSwatchName {
			return nil, refuse(400, "errors.swatchName", "Each color needs a name (120 characters at most)")
		}
		colors := []string{}
		for _, c := range sw.Colors {
			if c = strings.ToLower(strings.TrimSpace(c)); c == "" {
				continue
			}
			if !tagHexColor.MatchString(c) {
				return nil, refuse(400, "errors.invalidColor", "A color is written #rrggbb")
			}
			colors = append(colors, c)
		}
		if len(colors) > 2 {
			return nil, refuse(400, "errors.swatchColors", "A swatch has one or two colors")
		}
		if len(colors) == 0 {
			delete(byKey, k)
			continue
		}
		byKey[k] = Swatch{Name: name, Colors: colors}
	}
	if len(byKey) > maxSwatches {
		return nil, refuse(400, "errors.swatchTooMany", "Too many colors (1000 at most)")
	}
	out := make([]Swatch, 0, len(byKey))
	for _, sw := range byKey {
		out = append(out, sw)
	}
	sort.Slice(out, func(i, j int) bool { return swatchKey(out[i].Name) < swatchKey(out[j].Name) })
	return out, nil
}

// SaveSwatches adds, changes or removes (no shade) the colors given.
func (s *Store) SaveSwatches(ctx context.Context, in []Swatch) error {
	next, err := mergeSwatches(s.Swatches(ctx), in)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return s.SetOption(ctx, optionSwatches, string(raw))
}

// SwatchUses lists the palette and every value the products offer as an
// option (sizes included: nothing says which attribute is a color).
func (s *Store) SwatchUses(ctx context.Context) ([]SwatchUse, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.ID, m.meta_value FROM `+s.T("posts")+` p JOIN `+s.T("postmeta")+` m ON m.post_id = p.ID AND m.meta_key = '_product_attributes'
		WHERE p.post_type = 'product' AND p.post_status NOT IN ('trash', 'auto-draft') ORDER BY p.ID`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	raws, ids := map[uint64]string{}, []uint64{}
	for rows.Next() {
		var id uint64
		var v string
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		if len(php.UnmarshalArray(v).Keys) > 0 {
			raws[id], ids = v, append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	attrs, err := s.Attributes(ctx)
	if err != nil {
		return nil, err
	}
	bySlug, taxes := map[string]Attribute{}, []string{}
	for _, a := range attrs {
		bySlug[a.Taxonomy()] = a
		taxes = append(taxes, a.Taxonomy())
	}
	terms := map[uint64]map[string][]TermRef{}
	if len(taxes) > 0 && len(ids) > 0 {
		if terms, err = s.objectTerms(ctx, s.DB, ids, taxes...); err != nil {
			return nil, err
		}
	}
	products := make([][]ProductAttribute, 0, len(ids))
	for _, id := range ids {
		products = append(products, s.decodeAttributes(raws[id], bySlug, terms[id]))
	}
	return swatchUses(s.Swatches(ctx), products), nil
}

func swatchUses(palette []Swatch, products [][]ProductAttribute) []SwatchUse {
	byKey := map[string]*SwatchUse{}
	for _, sw := range palette {
		byKey[swatchKey(sw.Name)] = &SwatchUse{Swatch: sw, Attributes: []string{}}
	}
	for _, list := range products {
		counted := map[string]bool{}
		for _, a := range list {
			if !a.Variation {
				continue
			}
			for _, o := range a.Options {
				k := swatchKey(o)
				if k == "" {
					continue
				}
				u := byKey[k]
				if u == nil {
					u = &SwatchUse{Swatch: Swatch{Name: o, Colors: []string{}}, Attributes: []string{}}
					byKey[k] = u
				}
				if u.Products == 0 {
					u.Name = o // as the products write it
				}
				if !slices.Contains(u.Attributes, a.Name) {
					u.Attributes = append(u.Attributes, a.Name)
				}
				if !counted[k] {
					counted[k] = true
					u.Products++
				}
			}
		}
	}
	out := make([]SwatchUse, 0, len(byKey))
	for _, u := range byKey {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return swatchKey(out[i].Name) < swatchKey(out[j].Name) })
	return out
}

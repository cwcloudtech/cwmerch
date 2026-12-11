package woo

import (
	"context"
	"sort"
)

// Category visibility on the storefront. Like WooCommerce, an empty category
// (no product in it nor in its subcategories) isn't listed; on top of that the
// shop managers can hide categories (and with them their subcategories) from
// the storefront: the list is kept in cwmerch_settings, WordPress' tables
// aren't touched and the products stay where they are.

const categoryVisibilitySetting = "categoryVisibility"

type categoryVisibility struct {
	Hidden []uint64 `json:"hidden"`
}

// HiddenCategories is the categories hidden by hand.
func (s *Store) HiddenCategories(ctx context.Context) []uint64 {
	var v categoryVisibility
	_, _, _ = s.Setting(ctx, categoryVisibilitySetting, &v)
	if v.Hidden == nil {
		return []uint64{}
	}
	return v.Hidden
}

// SetHiddenCategories saves the categories hidden by hand (unknown ids dropped).
func (s *Store) SetHiddenCategories(ctx context.Context, ids []uint64, by uint64) ([]uint64, error) {
	terms, err := s.Terms(ctx, TaxCategory)
	if err != nil {
		return nil, err
	}
	known := map[uint64]bool{}
	for _, t := range terms {
		known[t.ID] = true
	}
	seen := map[uint64]bool{}
	kept := []uint64{}
	for _, id := range ids {
		if known[id] && !seen[id] {
			seen[id] = true
			kept = append(kept, id)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i] < kept[j] })
	return kept, s.SaveSetting(ctx, categoryVisibilitySetting, categoryVisibility{Hidden: kept}, by)
}

// PublicCategories is the product categories the storefront lists: neither
// hidden (nor under a hidden one) nor empty (no product in them or in a listed
// subcategory).
func (s *Store) PublicCategories(ctx context.Context) ([]Term, error) {
	terms, err := s.Terms(ctx, TaxCategory)
	if err != nil {
		return nil, err
	}
	return visibleCategories(terms, s.HiddenCategories(ctx)), nil
}

func visibleCategories(terms []Term, hiddenIDs []uint64) []Term {
	children := map[uint64][]uint64{}
	byID := map[uint64]Term{}
	for _, t := range terms {
		byID[t.ID] = t
		children[t.Parent] = append(children[t.Parent], t.ID)
	}
	hidden := map[uint64]bool{}
	var hide func(id uint64)
	hide = func(id uint64) {
		if hidden[id] {
			return
		}
		hidden[id] = true
		for _, c := range children[id] {
			hide(c)
		}
	}
	for _, id := range hiddenIDs {
		hide(id)
	}
	// A category is shown when it has products itself or a shown subcategory
	// does — or a text (a presentation page with no products: "Moquettes",
	// "Stores" of a former site).
	shown := map[uint64]bool{}
	var visit func(id uint64, depth int) bool
	visit = func(id uint64, depth int) bool {
		if depth > 64 || hidden[id] {
			return false
		}
		ok := byID[id].Count > 0 || !isBlankHTML(byID[id].Description)
		for _, c := range children[id] {
			if visit(c, depth+1) {
				ok = true
			}
		}
		shown[id] = ok
		return ok
	}
	for _, t := range terms {
		if _, done := shown[t.ID]; !done && (t.Parent == 0 || byID[t.Parent].ID == 0) {
			visit(t.ID, 0)
		}
	}
	out := []Term{}
	for _, t := range terms {
		if shown[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

package woo

import (
	"reflect"
	"sort"
	"testing"
)

func TestVisibleCategories(t *testing.T) {
	terms := []Term{
		{ID: 1, Name: "Cosmetics", Count: 0},               // no product itself, but a child has
		{ID: 2, Name: "Face", Parent: 1, Count: 4},         //
		{ID: 3, Name: "Old categories", Count: 6},          // hidden by hand
		{ID: 4, Name: "Shampoos", Parent: 3, Count: 0},     // under a hidden one, empty
		{ID: 5, Name: "Conditioners", Parent: 3, Count: 2}, // under a hidden one
		{ID: 6, Name: "Gift boxes", Count: 0},              // empty
		{ID: 7, Name: "Table", Count: 0},                   // its only child is empty
		{ID: 8, Name: "Jams", Parent: 7, Count: 0},
		{ID: 9, Name: "Honey", Count: 1},
	}
	ids := func(ts []Term) []uint64 {
		out := []uint64{}
		for _, t := range ts {
			out = append(out, t.ID)
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		return out
	}
	if got := ids(visibleCategories(terms, nil)); !reflect.DeepEqual(got, []uint64{1, 2, 3, 5, 9}) {
		t.Errorf("only the empty ones hidden: %v", got)
	}
	if got := ids(visibleCategories(terms, []uint64{3})); !reflect.DeepEqual(got, []uint64{1, 2, 9}) {
		t.Errorf("a hidden category hides its subcategories: %v", got)
	}
	if got := ids(visibleCategories(terms, []uint64{2})); !reflect.DeepEqual(got, []uint64{3, 5, 9}) {
		t.Errorf("hiding the only non-empty child empties the parent: %v", got)
	}
}

func TestVisibleCategoriesWithText(t *testing.T) {
	terms := []Term{
		{ID: 1, Name: "Moquettes", Description: "<p>Nos moquettes sur mesure…</p>"},
		{ID: 2, Name: "Baroque"},
		{ID: 3, Name: "Vide", Description: "<p> &nbsp; </p>"},
		{ID: 4, Name: "Galerie", Description: `<img src="https://a.test/x.jpg">`},
	}
	var got []uint64
	for _, c := range visibleCategories(terms, nil) {
		got = append(got, c.ID)
	}
	if !reflect.DeepEqual(got, []uint64{1, 4}) {
		t.Fatalf("got %v", got)
	}
	if len(visibleCategories(terms, []uint64{1})) != 1 {
		t.Fatal("a hidden category stays hidden, text or not")
	}
}

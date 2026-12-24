package woo

import (
	"reflect"
	"testing"
)

func TestRankedOrder(t *testing.T) {
	const def = "p.menu_order ASC, p.post_title ASC, p.ID"
	if got := rankedOrder(nil); got != def {
		t.Errorf("no saved order: %s", got)
	}
	if got, want := rankedOrder([]uint64{9, 4}), "CASE p.ID WHEN 9 THEN 0 WHEN 4 THEN 1 ELSE 2 END, "+def; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestWithAncestors(t *testing.T) {
	// 1 > 2 > 3, 4 alone, 5 and 6 each other's parent
	parents := map[uint64]uint64{2: 1, 3: 2, 5: 6, 6: 5}
	if got, want := withAncestors([]uint64{3, 5}, parents), map[uint64]bool{1: true, 2: true, 3: true, 5: true, 6: true}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWithoutIDKeepsTheOrder(t *testing.T) {
	if got, want := withoutID([]uint64{7, 3, 9, 1}, 3), []uint64{7, 9, 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

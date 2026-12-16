package shopify

import (
	"reflect"
	"testing"
)

func TestOnlyHandles(t *testing.T) {
	if (Options{}).OnlyHandles() != nil || (Options{Only: []string{" ", ""}}).OnlyHandles() != nil {
		t.Fatal("no product asked for: every product")
	}
	got := Options{Only: []string{"https://primoshop.tn/products/Kidilo-6600F?variant=42#x", "poussette-m9, /product/kidilo-d8/\ncanne%C3%A9"}}.OnlyHandles()
	want := map[string]bool{"kidilo-6600f": true, "poussette-m9": true, "kidilo-d8": true, "canneé": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

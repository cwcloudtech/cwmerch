package woo

import "testing"

func TestEffectiveFlags(t *testing.T) {
	f := effectiveFlags(nil)
	if f["en"] != "GB" || f["fr"] != "FR" || f["ar"] != "TN" {
		t.Fatal("defaults", f)
	}
	f = effectiveFlags(map[string]string{"fr": "be", "ar": "xyz", "de": "DE"})
	if f["fr"] != "BE" || f["ar"] != "TN" || len(f) != 3 {
		t.Fatal("picked", f)
	}
}

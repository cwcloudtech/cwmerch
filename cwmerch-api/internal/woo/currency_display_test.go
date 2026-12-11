package woo

import "testing"

func TestCurrencyDisplayed(t *testing.T) {
	str := func(v string) *string { return &v }
	for _, c := range []struct {
		sym  *string
		want string
	}{{nil, "د.ت"}, {str(""), "د.ت"}, {str("TND"), "TND"}, {str("DT"), "DT"}} {
		if got := CurrencyDisplayed("TND", ShopConfig{CurrencySymbol: c.sym}); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestNormalizeCurrencyLabels(t *testing.T) {
	code, labels, err := NormalizeCurrencyLabels("tnd", []string{" TND ", "DT", "د.ت"})
	if err != nil || code != "TND" || len(labels) != 3 || labels[0] != "TND" {
		t.Fatalf("%s %v %v", code, labels, err)
	}
	for _, bad := range [][]string{{"DT", "DT"}, {""}, {"a very long label that has more than 32 characters"}} {
		if _, _, err := NormalizeCurrencyLabels("TND", bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if _, _, err := NormalizeCurrencyLabels("TN", nil); err == nil {
		t.Error("accepted a 2-letter code")
	}
	if l := defaultCurrencyLabels("EUR"); len(l) != 2 || l[1] != "€" {
		t.Errorf("default %v", l)
	}
}

package woo

import "testing"

func TestCurrencyDisplayed(t *testing.T) {
	str := func(v string) *string { return &v }
	cases := []struct {
		c    ShopConfig
		want string
	}{
		{ShopConfig{}, "د.ت"},
		{ShopConfig{CurrencyDisplay: str("symbol"), CurrencySymbol: str("DT")}, "د.ت"},
		{ShopConfig{CurrencyDisplay: str("code")}, "TND"},
		{ShopConfig{CurrencyDisplay: str("custom"), CurrencySymbol: str("DT")}, "DT"},
		{ShopConfig{CurrencyDisplay: str("custom"), CurrencySymbol: str("")}, "د.ت"},
	}
	for _, c := range cases {
		if got := CurrencyDisplayed("TND", c.c); got != c.want {
			t.Errorf("%v %v: got %q, want %q", c.c.CurrencyDisplay, c.c.CurrencySymbol, got, c.want)
		}
	}
}

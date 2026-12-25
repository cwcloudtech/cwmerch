package woo

import "testing"

func TestPageLang(t *testing.T) {
	fr := ShopConfig{Languages: []string{"fr"}, DefaultLanguage: "fr"}
	all := ShopConfig{Languages: []string{"en", "fr", "ar"}, DefaultLanguage: "fr"}
	for _, c := range []struct {
		lang string
		cfg  ShopConfig
		want string
	}{{"en", fr, "fr"}, {"fr", fr, "fr"}, {"en", all, "en"}, {"ar", all, "ar"}, {"en", ShopConfig{}, "en"}} {
		if got := pageLang(c.lang, c.cfg); got != c.want {
			t.Errorf("pageLang(%q, %v) = %q, want %q", c.lang, c.cfg.Languages, got, c.want)
		}
	}
}

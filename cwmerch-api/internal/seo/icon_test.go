package seo

import (
	"strings"
	"testing"
)

func TestInjectShopIcons(t *testing.T) {
	tpl := `<html><head><link rel="icon" href="/favicon.ico" sizes="any" />
<link rel="apple-touch-icon" href="/apple-touch-icon.png" /></head><body><div id="root"></div></body></html>`
	out := Inject(tpl, Head{Title: "Shop", IconBase: "https://api.example/v1/shop/icon/", IconVersion: "?v=ab12"})
	for _, want := range []string{
		`<link rel="icon" type="image/png" sizes="48x48" href="https://api.example/v1/shop/icon/48?v=ab12">`,
		`sizes="192x192" href="https://api.example/v1/shop/icon/192?v=ab12"`,
		`<link rel="apple-touch-icon" sizes="180x180" href="https://api.example/v1/shop/icon/180?v=ab12">`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in\n%s", want, out)
		}
	}
	if strings.Contains(out, "/favicon.ico") || strings.Contains(out, "/apple-touch-icon.png") {
		t.Fatal("cwmerch's icons must be replaced")
	}
	// No image: cwmerch's icons stay.
	if out := Inject(tpl, Head{Title: "Shop"}); !strings.Contains(out, "/favicon.ico") {
		t.Fatal("no shop icon: cwmerch's stays")
	}
}

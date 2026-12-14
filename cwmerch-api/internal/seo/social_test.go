package seo

import (
	"strings"
	"testing"

	"cwmerch-api/internal/woo"
)

func TestRenderHeadSocialTags(t *testing.T) {
	h := Head{Title: "Konefa", Description: "Gâteau", Canonical: "https://shop.tn/product/konefa", Image: "https://api.shop.tn/v1/files/3/k.webp",
		Type: "product", Lang: "fr", SiteName: "Rosa", Locales: []string{"en_US", "ar_AR"}, TwitterSite: "rosa",
		Extra: map[string]string{"product:price:currency": "TND", "product:price:amount": "12.00"}}
	out := RenderHead(h)
	for _, want := range []string{
		`<meta property="og:site_name" content="Rosa">`,
		`<meta property="og:image:secure_url" content="https://api.shop.tn/v1/files/3/k.webp">`,
		`<meta property="og:image:type" content="image/webp">`,
		`<meta property="og:image:alt" content="Konefa">`,
		`<meta property="og:locale" content="fr_FR">`,
		`<meta property="og:locale:alternate" content="en_US">`,
		`<meta property="og:locale:alternate" content="ar_AR">`,
		`<meta name="twitter:image:alt" content="Konefa">`,
		`<meta name="twitter:site" content="@rosa">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	// the extra tags in a stable order
	if strings.Index(out, "product:price:amount") > strings.Index(out, "product:price:currency") {
		t.Error("extra tags not sorted")
	}
	if imageType("https://x/y.svg") != "" || imageType("https://x/a.b/c") != "" || imageType("https://x/y.JPG?v=1") != "image/jpeg" {
		t.Error("imageType")
	}
}

func TestInjectFaviconAndThemeColor(t *testing.T) {
	tpl := `<html lang="en"><head><meta name="theme-color" content="#3b8fe0" /><link rel="icon" href="/favicon.ico" sizes="any" /><link rel="apple-touch-icon" href="/apple-touch-icon.png" /><!--cwmerch-seo-start--><!--cwmerch-seo-end--></head></html>`
	out := Inject(tpl, Head{Title: "x", Lang: "fr", Favicon: "https://api/v1/files/9/icon.png", ThemeColor: "#c8a24a"})
	for _, want := range []string{`<link rel="icon" href="https://api/v1/files/9/icon.png" sizes="any" />`, `<link rel="apple-touch-icon" href="https://api/v1/files/9/icon.png" />`,
		`<meta name="theme-color" content="#c8a24a" />`, `<html lang="fr">`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	// nothing known: the template's own
	if out := Inject(tpl, Head{Title: "x"}); !strings.Contains(out, `href="/favicon.ico"`) || !strings.Contains(out, `#3b8fe0`) {
		t.Error("template icons changed without a favicon")
	}
}

func TestTwitterCardForFavicon(t *testing.T) {
	icon := "https://api/v1/files/9/icon.png"
	if out := RenderHead(Head{Title: "x", Image: icon, Favicon: icon}); !strings.Contains(out, `twitter:card" content="summary"`) {
		t.Error("the favicon should get the small card")
	}
	if out := RenderHead(Head{Title: "x", Image: "https://api/v1/files/3/photo.jpg", Favicon: icon}); !strings.Contains(out, `summary_large_image`) {
		t.Error("a photo should get the large card")
	}
}

func TestSharableImage(t *testing.T) {
	if woo.SharableImage("https://x/logo.svg") || woo.SharableImage("https://x/favicon.ico?v=2") || !woo.SharableImage("https://x/logo.png") {
		t.Error("SharableImage")
	}
}

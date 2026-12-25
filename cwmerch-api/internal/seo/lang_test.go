package seo

import (
	"strings"
	"testing"
)

func TestPreprodPageDeclaresTheShopLanguage(t *testing.T) {
	tpl := `<html lang="en"><head></head><body><div id="root"></div></body></html>`
	out := Inject(tpl, PreprodHead("Shop", "fr"))
	if !strings.Contains(out, `<html lang="fr">`) || !strings.Contains(out, "noindex") {
		t.Fatalf("preprod page: %s", out)
	}
	if out := Inject(tpl, PreprodHead("Shop", "ar")); !strings.Contains(out, `lang="ar"`) || !strings.Contains(out, `dir="rtl"`) {
		t.Fatalf("arabic preprod page: %s", out)
	}
}

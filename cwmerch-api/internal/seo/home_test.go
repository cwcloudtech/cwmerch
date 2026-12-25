package seo

import (
	"strings"
	"testing"

	"cwmerch-api/internal/woo"
)

func TestMarkdownHTML(t *testing.T) {
	got := markdownHTML("Imprimerie à **Sousse**.\n\n![Décathlon](/logo.png)\n\n<script>alert(1)</script>\n\n| a | b |\n|---|---|\n| 1 | 2 |")
	for _, want := range []string{"<strong>Sousse</strong>", `<img src="/logo.png" alt="Décathlon"/>`, "<table>"} {
		if !strings.Contains(got, want) {
			t.Errorf("markdownHTML: %q missing in %s", want, got)
		}
	}
	if strings.Contains(got, "<script") {
		t.Errorf("raw HTML must be left out: %s", got)
	}
	if markdownHTML("  ") != "" {
		t.Error("empty text: no HTML")
	}
}

func TestMarkdownLinks(t *testing.T) {
	if got := markdownHTML("[Appeler](tel:+21600000000)"); !strings.Contains(got, `href="tel:+21600000000"`) {
		t.Errorf("a phone link is kept: %s", got)
	}
	if got := markdownHTML("[x](javascript:alert(1))"); strings.Contains(got, "javascript:") {
		t.Errorf("a script address is dropped: %s", got)
	}
}

func TestChosenCategories(t *testing.T) {
	cats := []woo.Term{{ID: 1, Slug: "a"}, {ID: 2, Slug: "b", Parent: 1}, {ID: 3, Slug: "uncategorized"}, {ID: 4, Slug: "c"}, {ID: 5, Slug: "d"}}
	ids := func(ts []woo.Term) (out []uint64) {
		for _, t := range ts {
			out = append(out, t.ID)
		}
		return
	}
	if got := ids(chosenCategories(cats, []string{"4", "2", "99"}, 1)); len(got) != 2 || got[0] != 4 || got[1] != 2 {
		t.Errorf("chosen ones in their order: %v", got)
	}
	if got := ids(chosenCategories(cats, nil, 2)); len(got) != 2 || got[0] != 1 || got[1] != 4 {
		t.Errorf("top-level ones up to the limit, no uncategorized: %v", got)
	}
}

func TestContentBody(t *testing.T) {
	got := contentBody("FAQ", `<details><summary>Délais ?</summary><p>48 h</p></details></div></div>`, "content-page")
	if !strings.Contains(got, "<h1>FAQ</h1>") || !strings.Contains(got, "<summary>Délais ?</summary>") || strings.Count(got, "</div>") != 1 {
		t.Errorf("contentBody: %s", got)
	}
	if contentBody("", " ", "x") != "" {
		t.Error("nothing to show: no body")
	}
}

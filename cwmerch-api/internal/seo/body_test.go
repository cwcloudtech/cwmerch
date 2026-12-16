package seo

import (
	"net/url"
	"strings"
	"testing"
)

func TestBalancedHTML(t *testing.T) {
	cases := map[string]string{
		"":                             "",
		"<p>Guidon <b>réversible</p>":  "<p>Guidon <b>réversible</b></p>",
		"<p>a</p></div></div><p>b</p>": "<p>a</p><p>b</p>",
		`<p>x<script>alert(1)</script></p><base href="//evil">`: "<p>x</p>",
		"<details><summary>T</summary>v</details>":              "<details><summary>T</summary>v</details>",
	}
	for in, want := range cases {
		if got := balancedHTML(in); got != want {
			t.Errorf("balancedHTML(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInjectBody(t *testing.T) {
	tpl := `<html><head></head><body><div id="root"></div><script src="/a.js"></script></body></html>`
	got := Inject(tpl, Head{Title: "M9", Body: "<main>M9</main>"})
	if !strings.Contains(got, `<div id="root"><main>M9</main></div><script`) {
		t.Fatalf("body not in the mount point: %s", got)
	}
	if got := Inject(tpl, Head{Title: "Home"}); !strings.Contains(got, `<div id="root"></div>`) {
		t.Fatalf("no body: the mount point stays empty: %s", got)
	}
}

func TestPageOfAndURL(t *testing.T) {
	for raw, want := range map[string]int{"/c/x": 1, "/c/x?page=3": 3, "/c/x?page=0": 1, "/c/x?page=abc": 1, "/c/x?page=-2": 1} {
		u, _ := url.Parse(raw)
		if got := pageOf(u); got != want {
			t.Errorf("pageOf(%s) = %d, want %d", raw, got, want)
		}
	}
	if pageURL("/c/x", 1) != "/c/x" || pageURL("/c/x", 2) != "/c/x?page=2" {
		t.Fatal("page 1 has no ?page, the others do")
	}
}

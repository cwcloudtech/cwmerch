package woo

import "testing"

func TestCleanMenu(t *testing.T) {
	ok := []MenuItem{
		{Label: "Nouveautés", Type: "link", URL: "/shop?orderby=date"},
		{Type: "category", ID: 12, Slug: "dropped", Children: []MenuItem{{Label: "Corps", Type: "category", ID: 13}, {Label: "Gamme rose", Type: "tag", Slug: "rose"}}},
		{Label: "Bien-être", Children: []MenuItem{{Label: "Charte", Type: "page", ID: 5, URL: "/charte-qualite"}, {Label: "Blog", Type: "link", URL: "https://example.com/blog"}}},
	}
	got, err := cleanMenu(ok)
	if err != nil {
		t.Fatal(err)
	}
	if got[1].Slug != "" || len(got[1].Children) != 2 {
		t.Fatalf("category entry not cleaned: %+v", got[1])
	}
	if m, err := cleanMenu(nil); err != nil || m == nil || len(m) != 0 {
		t.Fatalf("nil menu: %v %v", m, err)
	}
	bad := map[string][]MenuItem{
		"menuTooDeep":          {{Label: "A", Children: []MenuItem{{Label: "B", Type: "link", URL: "/b", Children: []MenuItem{{Label: "C", Type: "link", URL: "/c"}}}}}},
		"menuUrlInvalid":       {{Label: "A", Type: "link", URL: "//evil.example"}},
		"menuUrlInvalid ":      {{Label: "A", Type: "link", URL: "javascript:alert(1)"}},
		"menuLabelRequired":    {{Type: "link", URL: "/a"}},
		"menuTargetRequired":   {{Label: "A"}},
		"menuTargetRequired ":  {{Label: "A", Children: []MenuItem{{Label: "B"}}}},
		"menuCategoryRequired": {{Label: "A", Type: "category"}},
		"menuTypeInvalid":      {{Label: "A", Type: "product", ID: 3}},
	}
	for name, m := range bad {
		if _, err := cleanMenu(m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

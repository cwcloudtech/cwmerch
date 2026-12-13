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
	// Three levels: Cosmétiques naturels > Visage (a heading without a link,
	// or a category) > Sérums. The two-level menus stay valid as they are.
	three := []MenuItem{{Label: "Cosmétiques naturels", Children: []MenuItem{
		{Label: "Visage", Type: "category", ID: 20, Children: []MenuItem{{Type: "category", ID: 21}, {Label: "Sérums", Type: "category", ID: 22}}},
		{Label: "Corps", Children: []MenuItem{{Label: "Déodorants", Type: "category", ID: 23}}},
		{Label: "Savons", Type: "category", ID: 24},
	}}}
	if got, err := cleanMenu(three); err != nil || len(got[0].Children[0].Children) != 2 {
		t.Fatalf("three levels: %+v %v", got, err)
	}
	// sameColumn stays on the sub-entries of a mega-menu only
	cols := []MenuItem{{Label: "Salé", SameColumn: true, Children: []MenuItem{
		{Label: "Plateaux", Type: "category", ID: 48, Children: []MenuItem{{Type: "category", ID: 59, SameColumn: true}}},
		{Label: "Ingrédients", SameColumn: true, Children: []MenuItem{{Type: "category", ID: 23}}},
	}}}
	if got, err := cleanMenu(cols); err != nil || got[0].SameColumn || got[0].Children[0].SameColumn ||
		!got[0].Children[1].SameColumn || got[0].Children[0].Children[0].SameColumn {
		t.Fatalf("sameColumn: %+v %v", got, err)
	}
	big := []MenuItem{}
	for i := 0; i < 11; i++ {
		kids := []MenuItem{}
		for j := 0; j < 27; j++ {
			kids = append(kids, MenuItem{Label: "x", Type: "link", URL: "/x"})
		}
		big = append(big, MenuItem{Label: "A", Children: kids})
	}
	if _, err := cleanMenu(big); err == nil {
		t.Error("more than 300 entries accepted")
	}
	if m, err := cleanMenu(nil); err != nil || m == nil || len(m) != 0 {
		t.Fatalf("nil menu: %v %v", m, err)
	}
	bad := map[string][]MenuItem{
		"menuTooDeep":          {{Label: "A", Children: []MenuItem{{Label: "B", Type: "link", URL: "/b", Children: []MenuItem{{Label: "C", Type: "link", URL: "/c", Children: []MenuItem{{Label: "D", Type: "link", URL: "/d"}}}}}}}},
		"menuTargetRequired  ": {{Label: "A", Children: []MenuItem{{Label: "B", Children: []MenuItem{{Label: "C"}}}}}},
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

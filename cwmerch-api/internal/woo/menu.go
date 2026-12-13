package woo

import (
	"strings"
	"unicode/utf8"
)

// The storefront's main menu (Appearance > Main menu). Empty: the automatic
// menu (home, shop, the visible top-level categories, contact). Otherwise its
// entries, in order, on three levels at most: an entry, its sub-entries and
// theirs (e.g. Cosmétiques naturels > Visage > Sérums).

// MenuItem is an entry of the main menu.
type MenuItem struct {
	Label string `json:"label,omitempty"`
	// Type is what the entry opens: a product category (ID), a product tag
	// (Slug), a page or article (ID, URL = its path), a link (URL: a path of
	// the shop or an http(s) address), or nothing ("": an entry that only
	// opens its sub-menu).
	Type string `json:"type,omitempty"`
	ID   uint64 `json:"id,omitempty"`
	Slug string `json:"slug,omitempty"`
	URL  string `json:"url,omitempty"`
	// SameColumn: in a mega-menu, this sub-entry (second level) stands in
	// the column of the previous one, under it, instead of its own column.
	SameColumn bool       `json:"sameColumn,omitempty"`
	Children   []MenuItem `json:"children,omitempty"`
}

const (
	menuMaxItems    = 20
	menuMaxChildren = 30
	menuMaxTotal    = 300
	menuMaxLabel    = 80
	// menuMaxDepth: the levels below the top one (2 = three levels).
	menuMaxDepth = 2
)

// menuURL accepts a path of the shop ("/…", not "//…") or an http(s) address.
func menuURL(u string) bool {
	if strings.HasPrefix(u, "/") {
		return !strings.HasPrefix(u, "//")
	}
	l := strings.ToLower(u)
	return (strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")) && len(u) > 8 && !strings.ContainsAny(u, " \t\n\"<>")
}

func cleanMenuItem(it *MenuItem, depth int, total *int) error {
	*total++
	it.Label = strings.TrimSpace(it.Label)
	it.Type = strings.TrimSpace(it.Type)
	it.Slug = strings.TrimSpace(it.Slug)
	it.URL = strings.TrimSpace(it.URL)
	if utf8.RuneCountInString(it.Label) > menuMaxLabel {
		return refuse(400, "errors.menuLabelTooLong", "A menu label is 80 characters at most")
	}
	switch it.Type {
	case "category":
		if it.ID == 0 {
			return refuse(400, "errors.menuCategoryRequired", "Choose the category of each category entry")
		}
		it.Slug, it.URL = "", "" // the label may stay empty: the category's name
	case "tag":
		if it.Slug == "" {
			return refuse(400, "errors.menuTagRequired", "Choose the tag of each tag entry")
		}
		it.ID, it.URL = 0, ""
	case "page", "link":
		if it.URL == "" || !menuURL(it.URL) {
			return refuse(400, "errors.menuUrlInvalid", "A menu link is a path of the shop (/…) or an http(s) address")
		}
		if it.Type == "link" {
			it.ID = 0
		}
		it.Slug = ""
	case "":
		it.ID, it.Slug, it.URL = 0, "", ""
		if depth == menuMaxDepth {
			return refuse(400, "errors.menuTargetRequired", "Each last-level entry opens a category, a tag, a page or a link")
		}
	default:
		return refuse(400, "errors.menuTypeInvalid", "A menu entry opens a category, a tag, a page or a link")
	}
	if it.Label == "" && it.Type != "category" {
		return refuse(400, "errors.menuLabelRequired", "Each menu entry needs a label")
	}
	if depth >= menuMaxDepth && len(it.Children) > 0 {
		return refuse(400, "errors.menuTooDeep", "The menu has three levels at most")
	}
	if it.Type == "" && len(it.Children) == 0 {
		return refuse(400, "errors.menuTargetRequired", "An entry without a link needs sub-entries")
	}
	if len(it.Children) > menuMaxChildren {
		return refuse(400, "errors.menuTooLarge", "A menu entry has 30 sub-entries at most")
	}
	if depth != 1 {
		it.SameColumn = false // only the sub-entries of a mega-menu have columns
	}
	for i := range it.Children {
		if err := cleanMenuItem(&it.Children[i], depth+1, total); err != nil {
			return err
		}
	}
	if len(it.Children) == 0 {
		it.Children = nil
	}
	return nil
}

// cleanMenu validates the main menu (nil and [] are the automatic menu).
func cleanMenu(menu []MenuItem) ([]MenuItem, error) {
	if len(menu) > menuMaxItems {
		return nil, refuse(400, "errors.menuTooLarge", "The menu has 20 entries at most")
	}
	total := 0
	for i := range menu {
		if err := cleanMenuItem(&menu[i], 0, &total); err != nil {
			return nil, err
		}
	}
	if total > menuMaxTotal {
		return nil, refuse(400, "errors.menuTooLarge", "The menu has 300 entries at most, every level included")
	}
	if menu == nil {
		menu = []MenuItem{}
	}
	return menu, nil
}

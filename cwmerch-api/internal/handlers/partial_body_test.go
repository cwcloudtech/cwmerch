package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type partialT struct {
	Title string   `json:"title"`
	Desc  string   `json:"desc"`
	List  []string `json:"list"`
}

func runOnto(body string) (partialT, int) {
	dst := partialT{Title: "t", Desc: "d", List: []string{"a"}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
	if !decodeOnto(w, r, &dst, "settings") {
		return dst, w.Code
	}
	return dst, http.StatusOK
}

func TestDecodeOnto(t *testing.T) {
	if got, code := runOnto(`{"desc":"new"}`); code != 200 || got.Title != "t" || got.Desc != "new" || len(got.List) != 1 {
		t.Fatalf("partial: %+v %d", got, code)
	}
	if got, code := runOnto(`{"settings":{"title":"w"},"separators":[]}`); code != 200 || got.Title != "w" || got.Desc != "d" {
		t.Fatalf("wrapped: %+v %d", got, code)
	}
	if got, code := runOnto(`{"list":[]}`); code != 200 || len(got.List) != 0 {
		t.Fatalf("empty list: %+v %d", got, code)
	}
	for _, b := range []string{`{}`, `{"foo":1}`, `{"settings":{"foo":1}}`, `[]`, `null`, `x`} {
		if got, code := runOnto(b); code != http.StatusBadRequest || got.Title != "t" {
			t.Fatalf("%s: %+v %d", b, got, code)
		}
	}
}

func TestDecodeOntoMapMerges(t *testing.T) {
	type look struct {
		Theme  string            `json:"theme"`
		Social map[string]string `json:"social"`
	}
	dst := look{Theme: "a", Social: map[string]string{"facebook": "fb", "instagram": ""}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"social":{"instagram":"ig"},"detected":{}}`))
	if !decodeOnto(w, r, &dst, "") || dst.Theme != "a" || dst.Social["facebook"] != "fb" || dst.Social["instagram"] != "ig" {
		t.Fatalf("%+v %d", dst, w.Code)
	}
}

// A list the body sends replaces the current one: an element leaving a field
// out doesn't inherit it from the element that stood at its position.
func TestDecodeOntoReplacesLists(t *testing.T) {
	type entry struct {
		Label    string  `json:"label,omitempty"`
		Children []entry `json:"children,omitempty"`
	}
	type doc struct {
		Name  string  `json:"name"`
		Menu  []entry `json:"menu"`
		Inner struct {
			Items []entry `json:"items"`
			Note  string  `json:"note"`
		} `json:"inner"`
	}
	cur := doc{Name: "shop", Menu: []entry{{Label: "A"}, {Label: "Cakes", Children: []entry{{Label: "Entremets"}}}}}
	cur.Inner.Items = []entry{{Label: "x", Children: []entry{{Label: "y"}}}}
	cur.Inner.Note = "kept"
	body := `{"menu":[{"label":"A"},{"label":"Konefa"},{"label":"Cakes","children":[{"label":"Entremets"}]}],"inner":{"items":[{"label":"z"}]}}`
	r := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
	w := httptest.NewRecorder()
	if !decodeOnto(w, r, &cur, "") {
		t.Fatalf("refused: %s", w.Body.String())
	}
	if cur.Name != "shop" || len(cur.Menu) != 3 || len(cur.Menu[1].Children) != 0 || len(cur.Menu[2].Children) != 1 {
		t.Fatalf("menu = %+v", cur.Menu)
	}
	if len(cur.Inner.Items) != 1 || len(cur.Inner.Items[0].Children) != 0 || cur.Inner.Note != "kept" {
		t.Fatalf("inner = %+v", cur.Inner)
	}
}

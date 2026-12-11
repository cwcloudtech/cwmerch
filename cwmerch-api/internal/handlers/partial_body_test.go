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

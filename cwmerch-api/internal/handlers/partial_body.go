package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
)

// CodeNoKnownField refuses a body none of whose fields the endpoint knows.
const CodeNoKnownField = "errors.noKnownField"

// jsonFields lists the JSON names of a struct's fields.
func jsonFields(v any) map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out[name] = true
		}
	}
	return out
}

// decodeOnto reads a JSON object onto dst, which holds the current values:
// a field the body leaves out keeps its value. The body may also come wrapped
// as the GET returns it ({"<wrapper>": {…}}). A body with no field dst knows
// is refused (400) instead of being saved as an empty object.
func decodeOnto(w http.ResponseWriter, r *http.Request, dst any, wrapper string) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	var obj map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &obj) != nil || obj == nil {
		writeError(w, http.StatusBadRequest, "Invalid request body", CodeInvalidRequestBody)
		return false
	}
	known := jsonFields(dst)
	hasKnown := func(m map[string]json.RawMessage) bool {
		for k := range m {
			if known[k] {
				return true
			}
		}
		return false
	}
	if wrapper != "" && !hasKnown(obj) {
		var inner map[string]json.RawMessage
		if w2, ok := obj[wrapper]; ok && json.Unmarshal(w2, &inner) == nil && inner != nil {
			raw, obj = w2, inner
		}
	}
	if !hasKnown(obj) {
		writeError(w, http.StatusBadRequest, "The body has none of this endpoint's fields", CodeNoKnownField)
		return false
	}
	resetLists(reflect.ValueOf(dst), obj)
	if err := json.Unmarshal(raw, dst); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body", CodeInvalidRequestBody)
		return false
	}
	return true
}

// resetLists empties, in dst, every list the body sends (at any depth of the
// objects it sends), so that it is replaced, not decoded element by element
// over the current one: encoding/json reuses a slice's elements in place, and
// a field an element leaves out would keep the value of the element that
// stood at the same position (a menu entry inheriting another one's
// sub-entries). Objects are still merged field by field, maps key by key.
func resetLists(v reflect.Value, obj map[string]json.RawMessage) {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		raw, ok := obj[name]
		if name == "" || name == "-" || !ok || !t.Field(i).IsExported() {
			continue
		}
		f := v.Field(i)
		switch f.Kind() {
		case reflect.Slice:
			f.SetZero()
		case reflect.Struct, reflect.Pointer:
			var inner map[string]json.RawMessage
			if json.Unmarshal(raw, &inner) == nil && inner != nil {
				resetLists(f, inner)
			}
		}
	}
}

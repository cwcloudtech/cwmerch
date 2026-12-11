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
	if err := json.Unmarshal(raw, dst); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body", CodeInvalidRequestBody)
		return false
	}
	return true
}

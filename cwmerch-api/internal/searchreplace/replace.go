// Package searchreplace is the back office's "Search and Replace": replace a
// string everywhere in the database tables cwmerch works on (a domain change,
// http:// → https://, a renamed brand...), with a dry run first.
//
// Values are rewritten safely:
//   - PHP serialized data (WordPress options and meta) is rewritten in place,
//     string by string, with each s:N: length recomputed; everything else
//     (arrays, objects and their class names, numbers) is kept byte for byte;
//   - JSON documents are rewritten string literal by string literal (escaped
//     slashes "https:\/\/" are matched too), the rest kept as is;
//   - any other text is a plain replacement.
//
// Serialized and JSON strings that themselves hold serialized data or JSON are
// handled recursively.
package searchreplace

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Replacer replaces one string, counting the occurrences.
type Replacer struct {
	search, replace string
	re              *regexp.Regexp // case-insensitive
	// Count is the number of occurrences replaced so far.
	Count int64
	// Unsafe counts serialized values left alone because they could not be
	// parsed (a plain replacement would have broken their lengths).
	Unsafe int64
}

func NewReplacer(search, replace string, caseInsensitive bool) *Replacer {
	r := &Replacer{search: search, replace: replace}
	if caseInsensitive {
		r.re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(search))
	}
	return r
}

// Matches reports whether s holds the search string (plain text check, used
// before the full rewrite: also true for a JSON-escaped occurrence).
func (r *Replacer) Matches(s string) bool {
	if r.re != nil {
		return r.re.MatchString(s) || (strings.Contains(s, `\/`) && r.re.MatchString(strings.ReplaceAll(s, `\/`, "/")))
	}
	return strings.Contains(s, r.search) || (strings.Contains(s, `\/`) && strings.Contains(strings.ReplaceAll(s, `\/`, "/"), r.search))
}

func (r *Replacer) plain(s string) string {
	if r.re != nil {
		n := len(r.re.FindAllStringIndex(s, -1))
		if n == 0 {
			return s
		}
		r.Count += int64(n)
		return r.re.ReplaceAllLiteralString(s, r.replace)
	}
	n := strings.Count(s, r.search)
	if n == 0 {
		return s
	}
	r.Count += int64(n)
	return strings.ReplaceAll(s, r.search, r.replace)
}

// Value rewrites one column value (serialized, JSON or plain text).
func (r *Replacer) Value(s string) string {
	if !r.Matches(s) {
		return s
	}
	if looksSerialized(s) {
		out, ok := r.serialized(s)
		if ok {
			return out
		}
		// Looked serialized but isn't parseable: never break its lengths.
		r.Unsafe++
		return s
	}
	if looksJSON(s) {
		if out, ok := r.jsonText(s); ok {
			return out
		}
	}
	return r.plain(s)
}

// ------------------------------------------------------------------ serialized

var serializedHead = regexp.MustCompile(`^(?:[aOC]:\d+:|s:\d+:"|[bid]:[^;]*;|N;)`)

func looksSerialized(s string) bool {
	t := strings.TrimSpace(s)
	return len(t) >= 4 && serializedHead.MatchString(t) && (strings.HasSuffix(t, ";") || strings.HasSuffix(t, "}"))
}

type serWriter struct {
	r   *Replacer
	s   string
	pos int
	out strings.Builder
}

func (r *Replacer) serialized(s string) (string, bool) {
	before := r.Count
	w := &serWriter{r: r, s: s}
	// Leading/trailing spaces are kept as they are.
	lead := len(s) - len(strings.TrimLeft(s, " \t\r\n"))
	w.out.WriteString(s[:lead])
	w.pos = lead
	if !w.value(false) {
		r.Count = before
		return s, false
	}
	rest := s[w.pos:]
	if strings.TrimSpace(rest) != "" {
		r.Count = before
		return s, false
	}
	w.out.WriteString(rest)
	return w.out.String(), true
}

func (w *serWriter) until(c byte) (string, bool) {
	i := strings.IndexByte(w.s[w.pos:], c)
	if i < 0 {
		return "", false
	}
	v := w.s[w.pos : w.pos+i]
	w.pos += i + 1
	return v, true
}

// copyUntil copies through (and including) the next c.
func (w *serWriter) copyUntil(c byte) (string, bool) {
	start := w.pos
	v, ok := w.until(c)
	if ok {
		w.out.WriteString(w.s[start:w.pos])
	}
	return v, ok
}

// value rewrites one serialized value; key: an array key (copied as is).
func (w *serWriter) value(key bool) bool {
	if w.pos+1 >= len(w.s) {
		return false
	}
	t := w.s[w.pos]
	switch t {
	case 'N':
		if w.s[w.pos+1] != ';' {
			return false
		}
		w.out.WriteString("N;")
		w.pos += 2
		return true
	case 'b', 'i', 'd', 'r', 'R':
		if w.s[w.pos+1] != ':' {
			return false
		}
		_, ok := w.copyUntil(';')
		return ok
	case 's':
		if w.s[w.pos+1] != ':' {
			return false
		}
		w.pos += 2
		n, ok := w.until(':')
		if !ok {
			return false
		}
		size, err := strconv.Atoi(n)
		if err != nil || size < 0 || w.pos+size+3 > len(w.s) || w.s[w.pos] != '"' {
			return false
		}
		str := w.s[w.pos+1 : w.pos+1+size]
		if w.s[w.pos+1+size] != '"' || w.s[w.pos+2+size] != ';' {
			return false
		}
		w.pos += size + 3
		if !key {
			str = w.r.Value(str)
		}
		w.out.WriteString("s:" + strconv.Itoa(len(str)) + `:"` + str + `";`)
		return true
	case 'a':
		if w.s[w.pos+1] != ':' {
			return false
		}
		w.out.WriteString("a:")
		w.pos += 2
		n, ok := w.copyUntil(':')
		if !ok {
			return false
		}
		return w.members(n)
	case 'O':
		// O:<len>:"<class>":<count>:{...}
		if w.s[w.pos+1] != ':' {
			return false
		}
		w.out.WriteString("O:")
		w.pos += 2
		if _, ok := w.copyUntil(':'); !ok { // "<len>:"
			return false
		}
		if _, ok := w.copyUntil(':'); !ok { // `"<class>":`
			return false
		}
		n, ok := w.copyUntil(':')
		if !ok {
			return false
		}
		return w.members(n)
	case 'C':
		// Custom serialization: C:<len>:"<class>":<len>:{<opaque>} — copied.
		if w.s[w.pos+1] != ':' {
			return false
		}
		w.out.WriteString("C:")
		w.pos += 2
		if _, ok := w.copyUntil(':'); !ok {
			return false
		}
		if _, ok := w.copyUntil(':'); !ok {
			return false
		}
		n, ok := w.copyUntil(':')
		if !ok {
			return false
		}
		size, err := strconv.Atoi(n)
		if err != nil || w.pos+size+2 > len(w.s) {
			return false
		}
		w.out.WriteString(w.s[w.pos : w.pos+size+2])
		w.pos += size + 2
		return true
	}
	return false
}

// members rewrites "{key value ...}" for count pairs.
func (w *serWriter) members(count string) bool {
	n, err := strconv.Atoi(count)
	if err != nil || n < 0 || w.pos >= len(w.s) || w.s[w.pos] != '{' {
		return false
	}
	w.out.WriteByte('{')
	w.pos++
	for i := 0; i < n; i++ {
		if !w.value(true) || !w.value(false) {
			return false
		}
	}
	if w.pos >= len(w.s) || w.s[w.pos] != '}' {
		return false
	}
	w.out.WriteByte('}')
	w.pos++
	return true
}

// ------------------------------------------------------------------ JSON

func looksJSON(s string) bool {
	t := strings.TrimSpace(s)
	return len(t) >= 2 && (t[0] == '{' && t[len(t)-1] == '}' || t[0] == '[' && t[len(t)-1] == ']') && json.Valid([]byte(t))
}

// jsonText rewrites every string literal of a JSON document (keys included,
// as a plain text replacement would), keeping the rest byte for byte.
func (r *Replacer) jsonText(s string) (string, bool) {
	var out strings.Builder
	i := 0
	for i < len(s) {
		c := s[i]
		if c != '"' {
			out.WriteByte(c)
			i++
			continue
		}
		// Find the end of the literal.
		j := i + 1
		for j < len(s) {
			if s[j] == '\\' {
				j += 2
				continue
			}
			if s[j] == '"' {
				break
			}
			j++
		}
		if j >= len(s) {
			return s, false
		}
		lit := s[i : j+1]
		var str string
		if err := json.Unmarshal([]byte(lit), &str); err != nil {
			return s, false
		}
		changed := r.Value(str)
		if changed == str {
			out.WriteString(lit)
		} else {
			out.WriteString(encodeJSONString(changed))
		}
		i = j + 1
	}
	return out.String(), true
}

// encodeJSONString is a JSON string literal without HTML escaping.
func encodeJSONString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range s {
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if c < 0x20 || c == 0x2028 || c == 0x2029 {
				b.WriteString(`\u` + leftPad(strconv.FormatInt(int64(c), 16), 4))
			} else if c == utf8.RuneError {
				b.WriteString(`\ufffd`)
			} else {
				b.WriteRune(c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func leftPad(s string, n int) string {
	for len(s) < n {
		s = "0" + s
	}
	return s
}

// Excerpt is the text around the first occurrence of needle (for the report).
func Excerpt(s, needle string, caseInsensitive bool, width int) string {
	i := -1
	if caseInsensitive {
		i = strings.Index(strings.ToLower(s), strings.ToLower(needle))
	} else {
		i = strings.Index(s, needle)
	}
	if i < 0 {
		i = 0
	}
	start, end := i-width, i+len(needle)+width
	if start < 0 {
		start = 0
	}
	if end > len(s) {
		end = len(s)
	}
	for start > 0 && !utf8.RuneStart(s[start]) {
		start--
	}
	for end < len(s) && !utf8.RuneStart(s[end]) {
		end++
	}
	out := s[start:end]
	if start > 0 {
		out = "…" + out
	}
	if end < len(s) {
		out += "…"
	}
	return out
}

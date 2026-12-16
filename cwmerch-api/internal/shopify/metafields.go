package shopify

import (
	"encoding/json"
	"html"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A product's metafields ("Ce qui est inclus", "Caractéristiques
// techniques"…) become cwmerch product fields: one field per metafield (key
// mf_<namespace>_<key>), shown as foldable sections (accordion) under the
// description, the values copied on each product.

type gqlMetafield struct {
	Namespace  string `json:"namespace"`
	Key        string `json:"key"`
	Type       string `json:"type"`
	Value      string `json:"value"`
	Definition *struct {
		Name           string `json:"name"`
		PinnedPosition *int   `json:"pinnedPosition"`
	} `json:"definition"`
}

// The metafield types shown as text (references to files, products or
// metaobjects, JSON, colours, booleans… are left out).
var metafieldTypes = map[string]string{
	"single_line_text_field":      "text",
	"multi_line_text_field":       "textarea",
	"rich_text_field":             "html",
	"number_integer":              "text",
	"number_decimal":              "text",
	"url":                         "text",
	"date":                        "text",
	"dimension":                   "text",
	"weight":                      "text",
	"volume":                      "text",
	"list.single_line_text_field": "textarea",
	"list.number_integer":         "textarea",
	"list.number_decimal":         "textarea",
	"list.url":                    "textarea",
	"list.dimension":              "textarea",
	"list.weight":                 "textarea",
	"list.volume":                 "textarea",
}

var nonKeyChars = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// metafieldFieldKey is the product field's key: mf_<namespace>_<key>, 64
// characters at most.
func metafieldFieldKey(namespace, key string) string {
	k := "mf_" + nonKeyChars.ReplaceAllString(namespace+"_"+key, "_")
	if len(k) > 64 {
		k = k[:64]
	}
	return strings.TrimRight(k, "_-")
}

// metafieldLabel: the definition's name, else the key made readable
// ("ce_qui_est_inclus" → "Ce qui est inclus").
func metafieldLabel(m gqlMetafield) string {
	if m.Definition != nil && strings.TrimSpace(m.Definition.Name) != "" {
		return strings.TrimSpace(m.Definition.Name)
	}
	words := strings.Fields(strings.NewReplacer("_", " ", "-", " ", ".", " ").Replace(m.Key))
	label := strings.Join(words, " ")
	if label == "" {
		return m.Key
	}
	r := []rune(label)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// metafieldValues keeps the metafields the merchant defined (those with a
// definition — shown in Shopify's product page — or, on an API without
// definitions, the "custom" namespace) of a text type, in their pinned order.
func metafieldValues(nodes []gqlMetafield) []FieldValue {
	type item struct {
		f      FieldValue
		pinned int
	}
	items := []item{}
	for i, m := range nodes {
		typ, ok := metafieldTypes[m.Type]
		if !ok || (m.Definition == nil && m.Namespace != "custom") {
			continue
		}
		v := metafieldText(m.Type, m.Value)
		if strings.TrimSpace(v) == "" {
			continue
		}
		pinned := math.MaxInt32
		if m.Definition != nil && m.Definition.PinnedPosition != nil {
			pinned = *m.Definition.PinnedPosition
		}
		items = append(items, item{FieldValue{Key: metafieldFieldKey(m.Namespace, m.Key), Label: metafieldLabel(m), Type: typ, Value: v, Position: i}, pinned})
	}
	// pinned definitions first (Shopify's order), then the others as read
	sort.SliceStable(items, func(a, b int) bool { return items[a].pinned < items[b].pinned })
	out := make([]FieldValue, len(items))
	for i, it := range items {
		it.f.Position = i
		out[i] = it.f
	}
	return out
}

// metafieldText is a metafield's value as text (or HTML for rich text).
func metafieldText(typ, value string) string {
	switch {
	case typ == "rich_text_field":
		return richTextHTML(value)
	case typ == "dimension" || typ == "weight" || typ == "volume":
		return measure(json.RawMessage(value))
	case strings.HasPrefix(typ, "list."):
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(value), &items); err != nil {
			return value
		}
		lines := []string{}
		for _, it := range items {
			var s string
			switch {
			case json.Unmarshal(it, &s) == nil:
			case strings.HasPrefix(strings.TrimSpace(string(it)), "{"):
				s = measure(it)
			default:
				s = strings.TrimSpace(string(it))
			}
			if s = strings.TrimSpace(s); s != "" {
				lines = append(lines, s)
			}
		}
		return strings.Join(lines, "\n")
	}
	return value
}

// measure: {"value": 12.5, "unit": "cm"} → "12.5 cm" (Shopify's units are
// upper case words: CENTIMETERS, KILOGRAMS…).
func measure(raw json.RawMessage) string {
	var m struct {
		Value float64 `json:"value"`
		Unit  string  `json:"unit"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return strings.TrimSpace(string(raw))
	}
	units := map[string]string{"MILLIMETERS": "mm", "CENTIMETERS": "cm", "METERS": "m", "INCHES": "in", "FEET": "ft", "YARDS": "yd",
		"GRAMS": "g", "KILOGRAMS": "kg", "OUNCES": "oz", "POUNDS": "lb", "MILLILITERS": "ml", "CENTILITERS": "cl", "LITERS": "l",
		"CUBIC_METERS": "m³", "FLUID_OUNCES": "fl oz", "GALLONS": "gal"}
	unit := units[strings.ToUpper(m.Unit)]
	if unit == "" {
		unit = strings.ToLower(m.Unit)
	}
	return strings.TrimSpace(strconv.FormatFloat(m.Value, 'f', -1, 64) + " " + unit)
}

// richNode is a node of Shopify's rich text JSON (root, paragraph, heading,
// list, list-item, link, text).
type richNode struct {
	Type     string     `json:"type"`
	Level    int        `json:"level"`
	ListType string     `json:"listType"`
	URL      string     `json:"url"`
	Title    string     `json:"title"`
	Target   string     `json:"target"`
	Value    string     `json:"value"`
	Bold     bool       `json:"bold"`
	Italic   bool       `json:"italic"`
	Children []richNode `json:"children"`
}

// richTextHTML converts a rich_text_field value to HTML (escaped text, safe
// links only).
func richTextHTML(value string) string {
	var root richNode
	if err := json.Unmarshal([]byte(value), &root); err != nil {
		return "<p>" + html.EscapeString(value) + "</p>"
	}
	var b strings.Builder
	writeRich(&b, root)
	return strings.TrimSpace(b.String())
}

func writeRich(b *strings.Builder, n richNode) {
	children := func() {
		for _, c := range n.Children {
			writeRich(b, c)
		}
	}
	switch n.Type {
	case "root":
		children()
	case "paragraph":
		b.WriteString("<p>")
		children()
		b.WriteString("</p>")
	case "heading":
		level := n.Level
		if level < 1 || level > 6 {
			level = 3
		}
		tag := "h" + strconv.Itoa(level)
		b.WriteString("<" + tag + ">")
		children()
		b.WriteString("</" + tag + ">")
	case "list":
		tag := "ul"
		if n.ListType == "ordered" {
			tag = "ol"
		}
		b.WriteString("<" + tag + ">")
		children()
		b.WriteString("</" + tag + ">")
	case "list-item":
		b.WriteString("<li>")
		children()
		b.WriteString("</li>")
	case "link":
		u := strings.TrimSpace(n.URL)
		if !safeURL(u) {
			children()
			return
		}
		b.WriteString(`<a href="` + html.EscapeString(u) + `"`)
		if n.Title != "" {
			b.WriteString(` title="` + html.EscapeString(n.Title) + `"`)
		}
		if n.Target == "_blank" {
			b.WriteString(` target="_blank" rel="noopener noreferrer"`)
		}
		b.WriteString(">")
		children()
		b.WriteString("</a>")
	case "text":
		t := strings.ReplaceAll(html.EscapeString(n.Value), "\n", "<br>")
		if n.Italic {
			t = "<em>" + t + "</em>"
		}
		if n.Bold {
			t = "<strong>" + t + "</strong>"
		}
		b.WriteString(t)
	default:
		children()
	}
}

func safeURL(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "mailto:") || strings.HasPrefix(l, "tel:") ||
		(strings.HasPrefix(l, "/") && !strings.HasPrefix(l, "//"))
}

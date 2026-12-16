package seo

import (
	"context"
	"html"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"cwmerch-api/internal/woo"
)

// rootDiv is the storefront's mount point in index.html.
const rootDiv = `<div id="root"></div>`

// bodyLabels are the prerendered product page's headings, per language.
var bodyLabels = map[string]map[string]string{
	"en": {"description": "Description", "additional": "Additional information", "weight": "Weight", "dimensions": "Dimensions"},
	"fr": {"description": "Description", "additional": "Informations complémentaires", "weight": "Poids", "dimensions": "Dimensions"},
	"ar": {"description": "الوصف", "additional": "معلومات إضافية", "weight": "الوزن", "dimensions": "الأبعاد"},
}

// productBody is a product page's content as plain HTML (name, short
// description, description, extra fields, attributes), put in index.html's
// mount point so that the page's text is in the HTML the server sends,
// folded sections included: search engines and link previews read it
// without running the storefront. The storefront replaces it when it starts
// (same text, its own layout).
func (r *Renderer) productBody(ctx context.Context, p woo.Product, lang string) string {
	l := bodyLabels[lang]
	if l == nil {
		l = bodyLabels["en"]
	}
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<main class="container product-page cwmerch-prerender">`)
	b.WriteString(`<h1>` + e(p.Name) + `</h1>`)
	var details, accordion, additional []woo.ProductFieldValue
	for _, f := range p.Fields {
		switch f.Placement {
		case "summary":
			b.WriteString(`<p class="product-field-summary product-field-` + e(f.Key) + `">` + e(f.Value) + `</p>`)
		case "accordion":
			accordion = append(accordion, f)
		case "additional":
			additional = append(additional, f)
		default:
			details = append(details, f)
		}
	}
	if s := balancedHTML(p.ShortDescription); s != "" {
		b.WriteString(`<div class="product-short-description">` + s + `</div>`)
	}
	fieldValue := func(f woo.ProductFieldValue) string {
		if f.Type == "html" {
			return `<div class="product-field-value">` + balancedHTML(f.Value) + `</div>`
		}
		return `<p class="product-field-value">` + e(f.Value) + `</p>`
	}
	folded := func(fs []woo.ProductFieldValue) {
		if len(fs) == 0 {
			return
		}
		b.WriteString(`<div class="product-accordion">`)
		for _, f := range fs {
			open := ""
			if f.Open {
				open = " open"
			}
			b.WriteString(`<details class="product-accordion-item product-field-` + e(f.Key) + `"` + open + `><summary class="product-accordion-title">` +
				e(f.Label) + `</summary><div class="product-accordion-body">` + fieldValue(f) + `</div></details>`)
		}
		b.WriteString(`</div>`)
	}
	desc := balancedHTML(p.Description)
	if desc != "" || len(details) > 0 || len(accordion) > 0 {
		b.WriteString(`<section class="tab-panel tab-panel-description"><h2>` + e(l["description"]) + `</h2>`)
		if desc != "" {
			b.WriteString(`<div class="description">` + desc + `</div>`)
		}
		if len(details) > 0 {
			b.WriteString(`<div class="product-fields">`)
			for _, f := range details {
				b.WriteString(`<section class="product-field product-field-` + e(f.Key) + `"><h4 class="product-field-title">` + e(f.Label) + `</h4>` + fieldValue(f) + `</section>`)
			}
			b.WriteString(`</div>`)
		}
		folded(accordion)
		b.WriteString(`</section>`)
	}
	var rows [][2]string
	if p.Weight != "" {
		rows = append(rows, [2]string{l["weight"], p.Weight + " " + r.woo.OptionOr(ctx, "woocommerce_weight_unit", "kg")})
	}
	if dims := nonEmpty(p.Length, p.Width, p.Height); len(dims) > 0 {
		rows = append(rows, [2]string{l["dimensions"], strings.Join(dims, " × ") + " " + r.woo.OptionOr(ctx, "woocommerce_dimension_unit", "cm")})
	}
	for _, a := range p.Attributes {
		if a.Visible {
			rows = append(rows, [2]string{a.Name, strings.Join(a.Options, ", ")})
		}
	}
	if len(rows) > 0 || len(additional) > 0 {
		b.WriteString(`<section class="tab-panel tab-panel-additional"><h2>` + e(l["additional"]) + `</h2>`)
		if len(rows) > 0 {
			b.WriteString(`<table class="table attributes-table"><tbody>`)
			for _, row := range rows {
				b.WriteString(`<tr><th scope="row">` + e(row[0]) + `</th><td>` + e(row[1]) + `</td></tr>`)
			}
			b.WriteString(`</tbody></table>`)
		}
		folded(additional)
		b.WriteString(`</section>`)
	}
	b.WriteString(`</main>`)
	return b.String()
}

func nonEmpty(vs ...string) []string {
	out := []string{}
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// dropped are the elements left out of the prerendered HTML: scripts would
// run there (the storefront inserts the same HTML without running them),
// and <base>, <link>, <meta> and <title> belong to the head.
var dropped = map[atom.Atom]bool{atom.Script: true, atom.Base: true, atom.Link: true, atom.Meta: true, atom.Title: true}

// balancedHTML re-serialises an HTML fragment (a description, a field):
// every tag closed, so that it can't close the mount point early.
func balancedHTML(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	ctx := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), ctx)
	if err != nil {
		return html.EscapeString(PlainText(s, 1<<20))
	}
	var b strings.Builder
	for _, n := range nodes {
		strip(n)
		if n.Type == xhtml.ElementNode && dropped[n.DataAtom] {
			continue
		}
		_ = xhtml.Render(&b, n)
	}
	return b.String()
}

// strip removes the dropped elements under n.
func strip(n *xhtml.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == xhtml.ElementNode && dropped[c.DataAtom] {
			n.RemoveChild(c)
		} else {
			strip(c)
		}
		c = next
	}
}

// injectBody puts the page's prerendered content in the mount point.
func injectBody(template, body string) string {
	if body == "" {
		return template
	}
	return strings.Replace(template, rootDiv, `<div id="root">`+body+`</div>`, 1)
}

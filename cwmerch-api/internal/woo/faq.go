package woo

import (
	"context"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A FAQ lives in a page (WordPress' posts, type page), as plain HTML that
// WordPress shows too (double run) and that the page editor's FAQ mode
// reads and writes:
//
//	<div class="cwmerch-faq">
//	  <details class="cwmerch-faq-item" open>
//	    <summary class="cwmerch-faq-question">Which payment methods?</summary>
//	    <div class="cwmerch-faq-answer"><p>Card, cash on delivery…</p></div>
//	  </details>
//	</div>
//
// A home "faq" section shows the questions of such a page (Page = its id),
// and the page's head gets the FAQPage structured data.

// FAQItem is one question of a FAQ: the answer is HTML.
type FAQItem struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Open     bool   `json:"open,omitempty"`
}

// FAQ is a page's questions, as a home section shows them.
type FAQ struct {
	PageID uint64    `json:"pageId"`
	Title  string    `json:"title"`
	Path   string    `json:"path"`
	Items  []FAQItem `json:"items"`
	// Total is how many questions the page has (Items may hold fewer: the
	// section's limit)
	Total int `json:"total"`
}

func hasClass(n *xhtml.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == class {
					return true
				}
			}
		}
	}
	return false
}

func hasAttr(n *xhtml.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func nodeText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// ParseFAQ reads the questions of a page's HTML: the <details> of its
// cwmerch FAQ block (class cwmerch-faq); marked says whether there was one.
// Without it, all: the page's accordions (a Divi toggle converted, a
// hand-written <details>) count as questions.
func ParseFAQ(content string, all bool) (items []FAQItem, marked bool) {
	nodes, err := xhtml.ParseFragment(strings.NewReader(content), &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"})
	if err != nil {
		return nil, false
	}
	root := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	var blocks []*xhtml.Node
	var find func(*xhtml.Node)
	find = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && hasClass(n, "cwmerch-faq") {
			blocks = append(blocks, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(root)
	if len(blocks) == 0 {
		if !all {
			return nil, false
		}
		blocks = []*xhtml.Node{root}
	}
	for _, b := range blocks {
		var walk func(*xhtml.Node)
		walk = func(n *xhtml.Node) {
			if n.Type == xhtml.ElementNode && n.DataAtom == atom.Details {
				if it, ok := faqItem(n); ok {
					items = append(items, it)
				}
				return // a nested accordion belongs to the answer
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(b)
	}
	return items, len(blocks) > 0 && blocks[0] != root
}

func faqItem(d *xhtml.Node) (FAQItem, bool) {
	it := FAQItem{Open: hasAttr(d, "open")}
	var answer strings.Builder
	for c := d.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && c.DataAtom == atom.Summary && it.Question == "" {
			it.Question = nodeText(c)
			continue
		}
		// the answer: the wrapper's inside when it is one, else the node
		if c.Type == xhtml.ElementNode && hasClass(c, "cwmerch-faq-answer") {
			for cc := c.FirstChild; cc != nil; cc = cc.NextSibling {
				_ = xhtml.Render(&answer, cc)
			}
			continue
		}
		_ = xhtml.Render(&answer, c)
	}
	it.Answer = strings.TrimSpace(answer.String())
	return it, it.Question != ""
}

// FAQHTML writes the questions as the page's FAQ block.
func FAQHTML(items []FAQItem) string {
	var b strings.Builder
	b.WriteString(`<div class="cwmerch-faq">` + "\n")
	for _, it := range items {
		q := strings.TrimSpace(it.Question)
		if q == "" {
			continue
		}
		open := ""
		if it.Open {
			open = " open"
		}
		b.WriteString(`<details class="cwmerch-faq-item"` + open + `><summary class="cwmerch-faq-question">` + xhtml.EscapeString(q) +
			`</summary><div class="cwmerch-faq-answer">` + strings.TrimSpace(it.Answer) + "</div></details>\n")
	}
	b.WriteString("</div>")
	return b.String()
}

// PageFAQ is the questions of a published page (its FAQ block, else its
// accordions), at most limit of them (0: all).
func (s *Store) PageFAQ(ctx context.Context, id uint64, limit int) (FAQ, error) {
	c, err := s.Content(ctx, id)
	if err != nil {
		return FAQ{}, err
	}
	if c.Type != TypePage || c.Status != "publish" || c.Locked {
		return FAQ{}, ErrNotFound
	}
	items, _ := ParseFAQ(c.Content, true)
	if items == nil {
		items = []FAQItem{}
	}
	out := FAQ{PageID: c.ID, Title: c.Title, Items: items, Total: len(items)}
	if p, err := s.pagePath(ctx, c.ID); err == nil {
		out.Path = p
	}
	if limit > 0 && len(out.Items) > limit {
		out.Items = out.Items[:limit]
	}
	s.WithHTMLCopiesFAQ(ctx, out.Items)
	return out, nil
}

// WithHTMLCopiesFAQ shows the answers' images from their database copies,
// as the page does.
func (s *Store) WithHTMLCopiesFAQ(ctx context.Context, items []FAQItem) {
	for i := range items {
		s.WithHTMLCopies(ctx, &items[i].Answer)
	}
}

// WithHomeFAQ fills the "faq" home sections' questions (never stored); a
// section whose page is gone or unpublished shows nothing.
func (s *Store) WithHomeFAQ(ctx context.Context, a *Appearance) {
	for i := range a.HomeSections {
		sec := &a.HomeSections[i]
		if sec.Type != "faq" {
			continue
		}
		id, _ := strconv.ParseUint(strings.TrimSpace(sec.Page), 10, 64)
		if id == 0 {
			continue
		}
		if f, err := s.PageFAQ(ctx, id, sec.Limit); err == nil {
			sec.FAQ = &f
		}
	}
}

// FAQStructuredData is the schema.org FAQPage of a page with a cwmerch FAQ
// block (nil without one).
func FAQStructuredData(content string) map[string]any {
	items, marked := ParseFAQ(content, false)
	if !marked || len(items) == 0 {
		return nil
	}
	entities := make([]any, 0, len(items))
	for _, it := range items {
		entities = append(entities, map[string]any{"@type": "Question", "name": it.Question,
			"acceptedAnswer": map[string]any{"@type": "Answer", "text": it.Answer}})
	}
	return map[string]any{"@context": "https://schema.org", "@type": "FAQPage", "mainEntity": entities}
}

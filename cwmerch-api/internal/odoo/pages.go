package odoo

import (
	"bytes"
	"context"
	"regexp"
	"strings"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// PageCount is the number of website pages and blog posts.
func (r *Reader) PageCount(ctx context.Context) int64 {
	n, err := r.b.counts(ctx, r.m.website)
	if err != nil {
		return 0
	}
	return n.pages + n.posts
}

// Pages streams the website's own pages (not its home, contact or shop
// pages), then the blog posts.
func (r *Reader) Pages(ctx context.Context, fn func(shopify.Page) error) error {
	pages, err := r.b.pages(ctx)
	if err != nil {
		return err
	}
	for _, p := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		slug := strings.Trim(p.URL, "/")
		if i := strings.LastIndex(slug, "/"); i >= 0 {
			slug = slug[i+1:]
		}
		title := strings.TrimSpace(p.Name)
		if title == "" {
			title = slug
		}
		out := shopify.Page{SourceID: r.PageSourceID("page", p.ID), Type: "page", Title: title, Slug: slug, HTML: r.absolute(qwebHTML(p.Arch)),
			Published: p.Published, PublishedAt: p.Date, SEOTitle: p.MetaTitle, SEODescription: p.MetaDesc}
		if err := fn(out); err != nil {
			return err
		}
	}
	posts, err := r.b.posts(ctx)
	if err != nil {
		return err
	}
	for _, p := range posts {
		if err := ctx.Err(); err != nil {
			return err
		}
		out := shopify.Page{SourceID: r.PageSourceID("post", p.ID), Type: "post", Title: strings.TrimSpace(p.Name), Slug: woo.Slugify(p.Name),
			HTML: r.absolute(cleanHTML(p.Content)), Excerpt: strings.TrimSpace(p.Subtitle), Published: p.Published, PublishedAt: p.Date,
			SEOTitle: p.MetaTitle, SEODescription: p.MetaDesc}
		if b := strings.TrimSpace(p.Blog); b != "" {
			out.Categories = []string{b}
		}
		if m := coverRe.FindStringSubmatch(p.Cover); m != nil {
			if src := r.absolute(` src="` + m[1] + `"`); src != "" {
				out.Image = strings.TrimSuffix(strings.TrimPrefix(src, ` src="`), `"`)
			}
		}
		if err := fn(out); err != nil {
			return err
		}
	}
	return nil
}

var coverRe = regexp.MustCompile(`url\(\s*['"]?([^'")]+)['"]?\s*\)`)

// qwebHTML is a website page's content: the inside of its "wrap" block,
// without QWeb's own tags and attributes.
func qwebHTML(arch string) string {
	nodes, err := html.ParseFragment(strings.NewReader(arch), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return ""
	}
	var wrap *html.Node
	var find func(n *html.Node)
	find = func(n *html.Node) {
		if wrap != nil {
			return
		}
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "id" && a.Val == "wrap" {
					wrap = n
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	for _, n := range nodes {
		find(n)
	}
	var buf bytes.Buffer
	if wrap != nil {
		for c := wrap.FirstChild; c != nil; c = c.NextSibling {
			render(&buf, c)
		}
	} else {
		for _, n := range nodes {
			render(&buf, n)
		}
	}
	return strings.TrimSpace(buf.String())
}

// cleanHTML drops QWeb's tags and attributes from an HTML field.
func cleanHTML(h string) string {
	if emptyHTML(h) {
		return ""
	}
	nodes, err := html.ParseFragment(strings.NewReader(h), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return h
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		render(&buf, n)
	}
	return strings.TrimSpace(buf.String())
}

// render writes a node without <t> wrappers, scripts and QWeb attributes.
func render(buf *bytes.Buffer, n *html.Node) {
	switch n.Type {
	case html.CommentNode:
		return
	case html.ElementNode:
		switch n.Data {
		case "t":
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				render(buf, c)
			}
			return
		case "script", "style", "link", "meta":
			return
		}
		attrs := n.Attr[:0:0]
		for _, a := range n.Attr {
			k := strings.ToLower(a.Key)
			if strings.HasPrefix(k, "t-") || strings.HasPrefix(k, "data-oe-") || strings.HasPrefix(k, "on") {
				continue
			}
			attrs = append(attrs, a)
		}
		saved := n.Attr
		kids := []*html.Node{}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			kids = append(kids, c)
		}
		// render the element alone, then its children cleaned
		clone := &html.Node{Type: html.ElementNode, Data: n.Data, DataAtom: n.DataAtom, Attr: attrs}
		var open bytes.Buffer
		_ = html.Render(&open, clone)
		s := open.String()
		n.Attr = saved
		if i := strings.LastIndex(s, "</"); i > 0 && strings.HasSuffix(s, ">") {
			buf.WriteString(s[:i])
			for _, c := range kids {
				render(buf, c)
			}
			buf.WriteString(s[i:])
		} else {
			buf.WriteString(s) // a void element
		}
		return
	}
	_ = html.Render(buf, n)
}

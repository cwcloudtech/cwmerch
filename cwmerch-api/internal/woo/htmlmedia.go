package woo

import (
	"context"
	"database/sql"
	"strconv"

	"cwmerch-api/internal/php"
	"html"
	"regexp"
	"strings"
)

// Images written inside HTML (product descriptions, category descriptions,
// announcements): their addresses usually point at the former WordPress
// uploads. A database copy wins over the address wherever the HTML is served,
// so the content keeps working once WordPress is switched off, without
// rewriting the stored HTML.

// imageAttrRe matches the attributes that carry an image address: src, srcset,
// data-src/data-srcset/data-lazy-src (lazy loading plugins), href (lightbox
// links to the full size, kept only when it points at an image), poster.
var imageAttrRe = regexp.MustCompile(`(?i)(\s(?:src|srcset|data-src|data-srcset|data-lazy-src|data-lazy-srcset|data-large_image|data-orig-file|href|poster)\s*=\s*)("[^"]*"|'[^']*')`)

// cssURLRe matches url(...) in inline styles (background images).
var cssURLRe = regexp.MustCompile(`(?i)url\(\s*(&quot;|["']?)([^"')&]+)(&quot;|["']?)\s*\)`)

// wpSizeRe is a WordPress generated size suffix (photo-300x200.jpg).
var wpSizeRe = regexp.MustCompile(`-\d{2,5}x\d{2,5}(\.[A-Za-z0-9]+)$`)

var imageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true, ".svg": true, ".ico": true, ".bmp": true}

func looksLikeImage(u string) bool {
	p := u
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if i := strings.LastIndexByte(p, '.'); i >= 0 {
		return imageExts[strings.ToLower(p[i:])]
	}
	return false
}

// srcsetURLs splits a srcset ("a.jpg 300w, b.jpg 600w") into its addresses.
func srcsetURLs(v string) []string {
	out := []string{}
	for _, part := range strings.Split(v, ",") {
		if f := strings.Fields(part); len(f) > 0 {
			out = append(out, f[0])
		}
	}
	return out
}

func isSrcset(attr string) bool { return strings.Contains(strings.ToLower(attr), "srcset") }
func isHref(attr string) bool {
	a := strings.ToLower(strings.TrimSpace(strings.TrimRight(strings.TrimSpace(attr), "=")))
	return a == "href"
}

// HTMLImageURLs lists the external image addresses used in an HTML fragment.
func HTMLImageURLs(fragment, apiBase string) []string {
	if !strings.Contains(fragment, "http") {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	add := func(u string, needExt bool) {
		u = strings.TrimSpace(html.UnescapeString(u))
		if u == "" || seen[u] || !isExternal(u, apiBase) || (needExt && !looksLikeImage(u)) {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	for _, m := range imageAttrRe.FindAllStringSubmatch(fragment, -1) {
		val := m[2][1 : len(m[2])-1]
		switch {
		case isSrcset(m[1]):
			for _, u := range srcsetURLs(html.UnescapeString(val)) {
				add(u, false)
			}
		default:
			add(val, isHref(m[1]))
		}
	}
	for _, m := range cssURLRe.FindAllStringSubmatch(fragment, -1) {
		add(m[2], true)
	}
	return out
}

// copyCandidates: the address itself, then (for a WordPress generated size
// whose own file wasn't copied) the original upload it was cut from.
func copyCandidates(u string) []string {
	c := []string{u}
	if strings.Contains(u, "/wp-content/uploads/") {
		p, q := u, ""
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p, q = p[:i], p[i:]
		}
		if orig := wpSizeRe.ReplaceAllString(p, "$1"); orig != p {
			c = append(c, orig+q)
		}
	}
	return c
}

// htmlCopies resolves the database copies of the images used in fragments.
func (s *Store) htmlCopies(ctx context.Context, fragments ...string) map[string]string {
	if s.APIBase == "" {
		return nil
	}
	urls := []string{}
	for _, f := range fragments {
		for _, u := range HTMLImageURLs(f, s.APIBase) {
			urls = append(urls, copyCandidates(u)...)
		}
	}
	if len(urls) == 0 {
		return nil
	}
	copies := s.DBCopies(ctx, urls)
	if len(copies) == 0 {
		return nil
	}
	return copies
}

func lookupCopy(copies map[string]string, raw string) (string, bool) {
	u := strings.TrimSpace(html.UnescapeString(raw))
	for _, c := range copyCandidates(u) {
		if to, ok := copies[c]; ok {
			return to, true
		}
	}
	return "", false
}

// rewriteHTMLImages points the fragment's images at their database copies.
func rewriteHTMLImages(fragment string, copies map[string]string) string {
	if len(copies) == 0 || fragment == "" {
		return fragment
	}
	fragment = imageAttrRe.ReplaceAllStringFunc(fragment, func(m string) string {
		sub := imageAttrRe.FindStringSubmatch(m)
		quote := sub[2][:1]
		val := sub[2][1 : len(sub[2])-1]
		if isSrcset(sub[1]) {
			parts := strings.Split(val, ",")
			changed := false
			for i, part := range parts {
				f := strings.Fields(part)
				if len(f) == 0 {
					continue
				}
				if to, ok := lookupCopy(copies, f[0]); ok {
					f[0] = html.EscapeString(to)
					lead := ""
					if i > 0 {
						lead = " "
					}
					parts[i] = lead + strings.Join(f, " ")
					changed = true
				}
			}
			if !changed {
				return m
			}
			return sub[1] + quote + strings.Join(parts, ",") + quote
		}
		if to, ok := lookupCopy(copies, val); ok {
			return sub[1] + quote + html.EscapeString(to) + quote
		}
		return m
	})
	return cssURLRe.ReplaceAllStringFunc(fragment, func(m string) string {
		sub := cssURLRe.FindStringSubmatch(m)
		if to, ok := lookupCopy(copies, sub[2]); ok {
			return "url(" + sub[1] + to + sub[3] + ")"
		}
		return m
	})
}

// WithHTMLCopies rewrites HTML fragments in place (one lookup for all).
func (s *Store) WithHTMLCopies(ctx context.Context, fragments ...*string) {
	vals := make([]string, len(fragments))
	for i, f := range fragments {
		vals[i] = *f
	}
	copies := s.htmlCopies(ctx, vals...)
	if copies == nil {
		return
	}
	for _, f := range fragments {
		*f = rewriteHTMLImages(*f, copies)
	}
}

// withImageCopy points a single image address at its database copy.
func withImageCopy(copies map[string]string, p *string) {
	if to, ok := lookupCopy(copies, *p); ok && strings.TrimSpace(*p) != "" {
		*p = to
	}
}

// withHeadCopies points the social images of a page head at their copies.
func (s *Store) withHeadCopies(ctx context.Context, h *SEOHead) {
	urls := append(copyCandidates(strings.TrimSpace(h.OGImage)), copyCandidates(strings.TrimSpace(h.TwitterImage))...)
	copies := s.DBCopies(ctx, urls)
	if len(copies) == 0 {
		return
	}
	withImageCopy(copies, &h.OGImage)
	withImageCopy(copies, &h.TwitterImage)
}

// SharingImageCopy is a sharing image's address, its database copy's when
// it has one (as withHeadCopies does for the SEO heads).
func (s *Store) SharingImageCopy(ctx context.Context, url string) string {
	h := SEOHead{OGImage: url}
	s.withHeadCopies(ctx, &h)
	return h.OGImage
}

// ------------------------------------------------------------------ import

// ContentImage is an image used in some content, still served from elsewhere.
type ContentImage struct {
	Where string `json:"where"` // product 12, variation 34, product_cat 5, announcement 2, seo …
	URL   string `json:"url"`
}

// ContentImages lists the external images used in the content cwmerch serves
// (product, variation, category/tag descriptions, announcements, social
// images), without a database copy yet. Each address is listed once.
func (s *Store) ContentImages(ctx context.Context) ([]ContentImage, error) {
	found := []ContentImage{}
	seen := map[string]bool{}
	add := func(where string, urls ...string) {
		for _, u := range urls {
			if u = strings.TrimSpace(u); u != "" && !seen[u] && isExternal(u, s.APIBase) {
				seen[u] = true
				found = append(found, ContentImage{Where: where, URL: u})
			}
		}
	}
	// Products (keyset over the id).
	var after uint64
	for {
		rows, err := s.DB.QueryContext(ctx, `SELECT ID, post_content, post_excerpt FROM `+s.T("posts")+`
			WHERE post_type = 'product' AND post_status <> 'trash' AND ID > ? ORDER BY ID LIMIT 500`, after)
		if err != nil {
			return nil, err
		}
		n := 0
		for rows.Next() {
			var id uint64
			var content, excerpt sql.NullString
			if err := rows.Scan(&id, &content, &excerpt); err != nil {
				rows.Close()
				return nil, err
			}
			n++
			after = id
			add("product "+idStr(id), HTMLImageURLs(content.String+"\n"+excerpt.String, s.APIBase)...)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if n == 0 {
			break
		}
	}
	// WordPress pages and blog posts (as cwmerch shows them: a page builder's
	// images included).
	if err := s.eachContent(ctx, func(c Content) {
		add(c.Type+" "+idStr(c.ID), HTMLImageURLs(c.Content, s.APIBase)...)
	}); err != nil {
		return nil, err
	}
	// Post meta: variation descriptions, social images of products/terms.
	rows, err := s.DB.QueryContext(ctx, `SELECT post_id, meta_key, meta_value FROM `+s.T("postmeta")+`
		WHERE meta_key IN ('_variation_description', '`+wpseoPrefix+`opengraph-image', '`+wpseoPrefix+`twitter-image')
		AND meta_value LIKE '%http%'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uint64
		var key string
		var val sql.NullString
		if err := rows.Scan(&id, &key, &val); err != nil {
			rows.Close()
			return nil, err
		}
		if key == "_variation_description" {
			add("variation "+idStr(id), HTMLImageURLs(val.String, s.APIBase)...)
		} else {
			add("seo "+idStr(id), val.String)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Category / tag descriptions.
	rows, err = s.DB.QueryContext(ctx, `SELECT term_id, taxonomy, description FROM `+s.T("term_taxonomy")+`
		WHERE taxonomy IN ('product_cat', 'product_tag', 'category', 'post_tag') AND description LIKE '%http%'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uint64
		var tax string
		var desc sql.NullString
		if err := rows.Scan(&id, &tax, &desc); err != nil {
			rows.Close()
			return nil, err
		}
		add(tax+" "+idStr(id), HTMLImageURLs(desc.String, s.APIBase)...)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Announcements (the table may not exist on an old schema).
	if as, err := s.scanAnnouncements(ctx, `1 = 1`); err == nil {
		for _, a := range as {
			add("announcement "+idStr(a.ID), HTMLImageURLs(a.Content, s.APIBase)...)
		}
	}
	// Social images of the terms and the site (settings).
	set := s.SEOSettings(ctx)
	add("seo settings", set.OGDefaultImage, set.OGHomeImage)
	taxMeta := s.OptionArray(ctx, WPSEOTaxonomyMeta)
	for _, tax := range []string{TaxCategory, TaxTag, TaxPostCategory, TaxPostTag} {
		terms := taxMeta.Arr(tax)
		if terms == nil {
			continue
		}
		for _, k := range terms.Keys {
			m := terms.Arr(k)
			if m == nil {
				continue
			}
			add(tax+" "+php.ToString(k), m.String("wpseo_opengraph-image"), m.String("wpseo_twitter-image"))
		}
	}
	// Drop those already served from a copy (a WordPress generated size whose
	// original was copied is served from the original's copy).
	urls := []string{}
	for _, f := range found {
		urls = append(urls, copyCandidates(f.URL)...)
	}
	copies := s.DBCopies(ctx, urls)
	out := []ContentImage{}
	for _, f := range found {
		if _, ok := lookupCopy(copies, f.URL); !ok {
			out = append(out, f)
		}
	}
	return out, nil
}

func idStr(id uint64) string { return strconv.FormatUint(id, 10) }

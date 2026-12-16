package magento

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"
)

// Magento's own pages, not imported (the home page, the 404, the cookie
// notice's).
var systemPages = map[string]bool{"home": true, "no-route": true, "enable-cookies": true, "service-unavailable": true,
	"private-sales": true, "reward-points": true}

// blogModule is a blog extension's tables and columns (the columns each
// version has are looked up).
type blogModule struct {
	name, post, store, category, postCategory string
	id, title, slug, content, excerpt, image  []string
	active, date, metaTitle, metaDesc         []string
	catID, catTitle, catPost, catCat          string
	imageDir                                  string
}

var blogModules = []blogModule{
	{name: "magefan", post: "magefan_blog_post", store: "magefan_blog_post_store", category: "magefan_blog_category", postCategory: "magefan_blog_post_category",
		id: []string{"post_id"}, title: []string{"title"}, slug: []string{"identifier"}, content: []string{"content"},
		excerpt: []string{"short_content", "content_heading"}, image: []string{"featured_img", "featured_list_img"}, active: []string{"is_active"},
		date: []string{"publish_time", "creation_time"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		catID: "category_id", catTitle: "title", catPost: "post_id", catCat: "category_id", imageDir: ""},
	{name: "mageplaza", post: "mageplaza_blog_post", store: "", category: "mageplaza_blog_category", postCategory: "mageplaza_blog_post_category",
		id: []string{"post_id"}, title: []string{"name"}, slug: []string{"url_key"}, content: []string{"post_content"},
		excerpt: []string{"short_description"}, image: []string{"image"}, active: []string{"enabled"},
		date: []string{"publish_date", "created_at"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		catID: "category_id", catTitle: "name", catPost: "post_id", catCat: "category_id", imageDir: "mageplaza/blog/post/"},
	{name: "aheadworks", post: "aw_blog_post", store: "aw_blog_post_store", category: "aw_blog_category", postCategory: "aw_blog_post_category",
		id: []string{"id"}, title: []string{"title"}, slug: []string{"url_key"}, content: []string{"content"},
		excerpt: []string{"short_content"}, image: []string{"featured_image_file"}, active: []string{"status"},
		date: []string{"publish_date", "created_at"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		catID: "id", catTitle: "name", catPost: "post_id", catCat: "category_id", imageDir: "aw_blog/"},
}

// pick is the first of the candidate columns the table has, else "".
func pick(alias string, cols map[string]bool, candidates []string) string {
	for _, c := range candidates {
		if cols[c] {
			return alias + ".`" + c + "`"
		}
	}
	return ""
}

func orEmpty(expr string) string {
	if expr == "" {
		return "''"
	}
	return "COALESCE(" + expr + ", '')"
}

// blogs are the blog modules installed.
func (r *Reader) blogs(ctx context.Context) []blogModule {
	out := []blogModule{}
	for _, m := range blogModules {
		if cols := r.columns(ctx, m.post); pick("p", cols, m.id) != "" && pick("p", cols, m.title) != "" {
			out = append(out, m)
		}
	}
	return out
}

// Blogs names the blog modules found.
func (r *Reader) Blogs(ctx context.Context) []string {
	out := []string{}
	for _, m := range r.blogs(ctx) {
		out = append(out, m.name)
	}
	return out
}

func (r *Reader) cmsWhere() string {
	return `p.identifier NOT IN ('home', 'no-route', 'enable-cookies', 'service-unavailable', 'private-sales', 'reward-points')
		AND EXISTS (SELECT 1 FROM ` + r.t("cms_page_store") + ` s WHERE s.page_id = p.page_id AND s.store_id IN (0, ?))`
}

// PageCount is the number of CMS pages and blog posts to import.
func (r *Reader) PageCount(ctx context.Context) int64 {
	var n int64
	_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("cms_page")+` p WHERE `+r.cmsWhere(), r.store).Scan(&n)
	for _, m := range r.blogs(ctx) {
		var c int64
		if r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t(m.post)).Scan(&c) == nil {
			n += c
		}
	}
	return n
}

var (
	// {{media url="wysiwyg/a.jpg"}} (also HTML-escaped in Page Builder's
	// attributes)
	mediaDirRe = regexp.MustCompile(`\{\{media\s+url=(?:"|'|&quot;|&#039;)?([^"'}&]+?)(?:"|'|&quot;|&#039;)?\s*\}\}`)
	storeDirRe = regexp.MustCompile(`\{\{store\s+(?:direct_)?url=(?:"|'|&quot;|&#039;)?([^"'}&]*?)(?:"|'|&quot;|&#039;)?\s*\}\}`)
	anyDirRe   = regexp.MustCompile(`\{\{[^{}]*\}\}`)
	dataAttrRe = regexp.MustCompile(`\s(?:data-(?:content-type|appearance|element|pb-style|enable-parallax|parallax-speed|background-images|background-type|video-[a-z-]+)|x-magento-[a-z-]+)="[^"]*"`)
	srcAttrRe  = regexp.MustCompile(`(?i)(\s(?:src|href)\s*=\s*["'])([^"']*)(["'])`)
)

// content turns Magento content into plain HTML: its {{media}} and
// {{store}} directives resolved, the others (widgets, blocks) dropped, Page
// Builder's attributes removed, the relative links made absolute.
func (r *Reader) content(h string) string {
	h = mediaDirRe.ReplaceAllStringFunc(h, func(m string) string {
		p := mediaDirRe.FindStringSubmatch(m)
		if r.mediaURL == "" {
			return ""
		}
		return r.mediaURL + "/" + strings.TrimLeft(html.UnescapeString(p[1]), "/")
	})
	h = storeDirRe.ReplaceAllStringFunc(h, func(m string) string {
		p := storeDirRe.FindStringSubmatch(m)
		return "/" + strings.TrimLeft(html.UnescapeString(p[1]), "/")
	})
	h = anyDirRe.ReplaceAllString(h, "")
	h = dataAttrRe.ReplaceAllString(h, "")
	return strings.TrimSpace(r.absolute(h))
}

// absolute makes the links and images of an HTML fragment absolute (the
// shop's address).
func (r *Reader) absolute(h string) string {
	base := r.conn.ImagesURL
	if base == "" || h == "" {
		return h
	}
	b, err := url.Parse(base + "/")
	if err != nil {
		return h
	}
	return srcAttrRe.ReplaceAllStringFunc(h, func(m string) string {
		p := srcAttrRe.FindStringSubmatch(m)
		v := strings.TrimSpace(p[2])
		lv := strings.ToLower(v)
		if v == "" || strings.HasPrefix(v, "#") || strings.Contains(v, "://") || strings.HasPrefix(v, "//") ||
			strings.HasPrefix(lv, "mailto:") || strings.HasPrefix(lv, "tel:") || strings.HasPrefix(lv, "data:") {
			return m
		}
		if !strings.HasPrefix(lv, "/media/") && !strings.HasPrefix(lv, "media/") && !strings.HasPrefix(lv, "/pub/media/") {
			return m // a page of the shop: kept relative (the new shop's)
		}
		ref, err := url.Parse(v)
		if err != nil {
			return m
		}
		return p[1] + b.ResolveReference(ref).String() + p[3]
	})
}

// Pages streams the CMS pages of the store view, then the blog posts.
func (r *Reader) Pages(ctx context.Context, fn func(shopify.Page) error) error {
	if err := r.cmsPages(ctx, fn); err != nil {
		return err
	}
	for _, m := range r.blogs(ctx) {
		if err := r.blogPosts(ctx, m, fn); err != nil {
			return fmt.Errorf("%s blog: %w", m.name, err)
		}
	}
	return nil
}

func (r *Reader) cmsPages(ctx context.Context, fn func(shopify.Page) error) error {
	cols := r.columns(ctx, "cms_page")
	rows, err := r.db.QueryContext(ctx, `SELECT p.page_id, COALESCE(p.title, ''), COALESCE(p.identifier, ''), COALESCE(p.content_heading, ''),
		COALESCE(p.content, ''), p.is_active, `+orEmpty(pick("p", cols, []string{"meta_title"}))+`, COALESCE(p.meta_description, ''),
		p.creation_time, `+orEmpty(pick("p", cols, []string{"sort_order"}))+`
		FROM `+r.t("cms_page")+` p WHERE `+r.cmsWhere()+` ORDER BY p.page_id`, r.store)
	if err != nil {
		return err
	}
	pages := []shopify.Page{}
	for rows.Next() {
		var id int64
		var title, ident, heading, body, metaTitle, metaDesc, order string
		var active bool
		var created sql.NullTime
		if err := rows.Scan(&id, &title, &ident, &heading, &body, &active, &metaTitle, &metaDesc, &created, &order); err != nil {
			rows.Close()
			return err
		}
		if systemPages[ident] {
			continue
		}
		h := r.content(body)
		if heading = strings.TrimSpace(heading); heading != "" && !strings.EqualFold(heading, strings.TrimSpace(title)) && !strings.Contains(h, heading) {
			h = "<h1>" + html.EscapeString(heading) + "</h1>\n" + h
		}
		pg := shopify.Page{SourceID: r.PageSourceID("page", id), Type: "page", Title: strings.TrimSpace(title),
			Slug: strings.ReplaceAll(strings.TrimSuffix(strings.Trim(ident, "/"), ".html"), "/", "-"), HTML: h, Published: active,
			SEOTitle: strings.TrimSpace(metaTitle), SEODescription: strings.TrimSpace(metaDesc)}
		if created.Valid {
			t := created.Time
			pg.PublishedAt = &t
		}
		fmt.Sscan(order, &pg.MenuOrder)
		pages = append(pages, pg)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, pg := range pages {
		if err := fn(pg); err != nil {
			return err
		}
	}
	return nil
}

// blogImage is a post's cover address.
func (r *Reader) blogImage(m blogModule, v string) string {
	v = strings.TrimSpace(v)
	switch {
	case v == "" || r.mediaURL == "":
		return ""
	case httpURL(v):
		return v
	case strings.HasPrefix(v, "/"):
		return r.categoryImage(v)
	case m.imageDir != "" && !strings.Contains(v, "/"):
		return r.mediaURL + "/" + m.imageDir + v
	}
	return r.mediaURL + "/" + v
}

func (r *Reader) blogPosts(ctx context.Context, m blogModule, fn func(shopify.Page) error) error {
	cols := r.columns(ctx, m.post)
	idCol := pick("p", cols, m.id)
	where := "1 = 1"
	args := []any{}
	if m.store != "" && len(r.columns(ctx, m.store)) > 0 {
		where = `EXISTS (SELECT 1 FROM ` + r.t(m.store) + ` s WHERE s.post_id = ` + idCol + ` AND s.store_id IN (0, ?))`
		args = append(args, r.store)
	}
	active := pick("p", cols, m.active)
	if active == "" {
		active = "1"
	}
	date := pick("p", cols, m.date)
	if date == "" {
		date = "NULL"
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+idCol+`, `+orEmpty(pick("p", cols, m.title))+`, `+orEmpty(pick("p", cols, m.slug))+`,
		`+orEmpty(pick("p", cols, m.content))+`, `+orEmpty(pick("p", cols, m.excerpt))+`, `+orEmpty(pick("p", cols, m.image))+`,
		COALESCE(`+active+`, 0), `+date+`, `+orEmpty(pick("p", cols, m.metaTitle))+`, `+orEmpty(pick("p", cols, m.metaDesc))+`
		FROM `+r.t(m.post)+` p WHERE `+where+` ORDER BY `+idCol, args...)
	if err != nil {
		return err
	}
	type post struct {
		id int64
		pg shopify.Page
	}
	posts := []post{}
	for rows.Next() {
		var x post
		var title, slug, body, excerpt, image, metaTitle, metaDesc string
		var activeV int64
		var at sql.NullTime
		if err := rows.Scan(&x.id, &title, &slug, &body, &excerpt, &image, &activeV, &at, &metaTitle, &metaDesc); err != nil {
			rows.Close()
			return err
		}
		x.pg = shopify.Page{SourceID: r.PageSourceID(m.name, x.id), Type: "post", Title: strings.TrimSpace(title), Slug: strings.TrimSpace(slug),
			HTML: r.content(body), Excerpt: stripTags(r.content(excerpt)), Published: activeV == 1, Image: r.blogImage(m, image),
			SEOTitle: strings.TrimSpace(metaTitle), SEODescription: strings.TrimSpace(metaDesc)}
		if at.Valid && !at.Time.IsZero() {
			t := at.Time
			x.pg.PublishedAt = &t
			if t.After(time.Now()) {
				x.pg.Published = false // scheduled: stays a draft
			}
		}
		posts = append(posts, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// categories
	cats := map[int64][]string{}
	if m.category != "" && m.postCategory != "" {
		if crows, err := r.db.QueryContext(ctx, `SELECT pc.`+m.catPost+`, c.`+m.catTitle+` FROM `+r.t(m.postCategory)+` pc
			JOIN `+r.t(m.category)+` c ON c.`+m.catID+` = pc.`+m.catCat+` ORDER BY pc.`+m.catPost); err == nil {
			for crows.Next() {
				var id int64
				var name string
				if crows.Scan(&id, &name) == nil && strings.TrimSpace(name) != "" {
					cats[id] = append(cats[id], strings.TrimSpace(name))
				}
			}
			crows.Close()
		}
	}
	for _, x := range posts {
		x.pg.Categories = cats[x.id]
		if err := fn(x.pg); err != nil {
			return err
		}
	}
	return nil
}

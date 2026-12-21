package woo

import (
	"context"
	"database/sql"
	"errors"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"cwmerch-api/internal/db"
)

// The editorial content: WordPress' own pages and blog posts (wp_posts), read
// and edited in place, at the same addresses as on WordPress. A content made
// with a page builder (Divi, Elementor, WPBakery, shortcodes) is shown
// converted to HTML; editing it saves cwmerch's version beside (a post meta),
// so WordPress keeps the builder's layout and the change can be undone.

// The blog's taxonomies.
const (
	TaxPostCategory = "category"
	TaxPostTag      = "post_tag"
)

const (
	TypePage = "page"
	TypePost = "post"

	metaContent           = "_cwmerch_content"
	metaContentHidden     = "_cwmerch_hidden"
	metaContentProducts   = "_cwmerch_products"
	metaContentCategories = "_cwmerch_product_categories"
)

// KindOfPostTax is the SEO kind of a blog taxonomy.
func KindOfPostTax(taxonomy string) string {
	if taxonomy == TaxPostTag {
		return "post_tag"
	}
	return "post_category"
}

// Content is a WordPress page or blog post.
type Content struct {
	ID      uint64 `json:"id"`
	Type    string `json:"type"` // page, post
	Title   string `json:"title"`
	Slug    string `json:"slug"`
	Status  string `json:"status"` // publish, draft, pending, private, future
	Excerpt string `json:"excerpt"`
	// Content is the HTML shown (a builder's converted, or cwmerch's version).
	Content string `json:"content,omitempty"`
	// Builder is what WordPress shows it with ("" = classic, Gutenberg).
	Builder string `json:"builder"`
	// Overridden: cwmerch has its own version of a builder's content.
	Overridden bool `json:"overridden"`
	// Reserved: an address cwmerch has its own page for (cart, account, shop,
	// front page...); such a page isn't published by cwmerch.
	Reserved   bool      `json:"reserved"`
	Empty      bool      `json:"empty"`
	Locked     bool      `json:"locked"` // password protected: not published by cwmerch
	Parent     uint64    `json:"parent"`
	MenuOrder  int       `json:"menuOrder"`
	Image      *Image    `json:"image"`
	Categories []TermRef `json:"categories"`
	Tags       []TermRef `json:"tags"`
	// ShopTags are the shop's tags (the products' product_tag, with their
	// color), shown as badges on pages and posts too.
	ShopTags []TermRef `json:"shopTags"`
	// Hidden: turned off in cwmerch (its WordPress status is kept).
	Hidden bool `json:"hidden"`
	// Products and ProductCategories are shown under the content.
	Products          []uint64  `json:"products"`
	ProductCategories []uint64  `json:"productCategories"`
	Path              string    `json:"path"`
	Author            string    `json:"author,omitempty"`
	PublishedAt       time.Time `json:"publishedAt"`
	UpdatedAt         time.Time `json:"updatedAt"`

	imageID uint64
	date    time.Time // local, for the permalink
	meta    Meta
}

// Public tells whether visitors may read it.
func (c Content) Public() bool {
	return c.Status == "publish" && !c.Reserved && !c.Empty && !c.Locked && !c.Hidden
}

// ------------------------------------------------------------------ permalinks

// BlogPermalinks are WordPress' own permalinks (Settings → Permalinks).
type BlogPermalinks struct {
	Structure    string // "%postname%", "%year%/%monthnum%/%postname%"
	CategoryBase string
	TagBase      string
	BlogPath     string // the posts page's
}

// BlogPermalinks reads them.
func (s *Store) BlogPermalinks(ctx context.Context) BlogPermalinks {
	st := trimSlashes(strings.TrimPrefix(strings.TrimSpace(s.Option(ctx, "permalink_structure")), "/index.php"))
	if !strings.Contains(st, "%postname%") && !strings.Contains(st, "%post_id%") {
		st = "%postname%" // plain permalinks (?p=12)
	}
	front := ""
	if i := strings.Index(st, "%"); i > 0 {
		front = trimSlashes(st[:i])
	}
	base := func(option, def string) string {
		if v := trimSlashes(s.Option(ctx, option)); v != "" {
			return v
		}
		return trimSlashes(front + "/" + def)
	}
	out := BlogPermalinks{Structure: st, CategoryBase: base("category_base", "category"), TagBase: base("tag_base", "tag"), BlogPath: "/blog"}
	if id := s.postsPageID(ctx); id != 0 {
		if p, err := s.pagePath(ctx, id); err == nil && p != "" {
			out.BlogPath = p
		}
	}
	return out
}

func (s *Store) postsPageID(ctx context.Context) uint64 {
	if s.Option(ctx, "show_on_front") != "page" {
		return 0
	}
	return ParseID(s.Option(ctx, "page_for_posts"))
}

// pagePath is a page's hierarchical path.
func (s *Store) pagePath(ctx context.Context, id uint64) (string, error) {
	segs := []string{}
	for depth := 0; id != 0 && depth < 10; depth++ {
		var slug string
		var parent uint64
		err := s.DB.QueryRowContext(ctx, `SELECT post_name, post_parent FROM `+s.T("posts")+` WHERE ID = ? AND post_type = 'page'`, id).Scan(&slug, &parent)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return "", err
		}
		segs = append([]string{slug}, segs...)
		id = parent
	}
	if len(segs) == 0 {
		return "", nil
	}
	return "/" + strings.Join(segs, "/"), nil
}

func (bp BlogPermalinks) postPath(c Content, cat string) string {
	if cat == "" {
		cat = "uncategorized"
	}
	slug := c.Slug
	if slug == "" {
		slug = idStr(c.ID)
	}
	return "/" + trimSlashes(strings.NewReplacer("%postname%", slug, "%post_id%", idStr(c.ID), "%category%", cat, "%author%", "author",
		"%year%", c.date.Format("2006"), "%monthnum%", c.date.Format("01"), "%day%", c.date.Format("02"),
		"%hour%", c.date.Format("15"), "%minute%", c.date.Format("04"), "%second%", c.date.Format("05")).Replace(bp.Structure))
}

// wpSlug is a path segment the way WordPress stores it: non-ASCII characters
// percent-encoded in lowercase.
func wpSlug(seg string) string {
	if d, err := url.PathUnescape(seg); err == nil {
		seg = d
	}
	var b strings.Builder
	for _, r := range strings.ToLower(seg) {
		if r < utf8.RuneSelf {
			b.WriteRune(r)
			continue
		}
		b.WriteString(strings.ToLower(url.PathEscape(string(r))))
	}
	return b.String()
}

var slugPunct = regexp.MustCompile(`[\s!-,./:-@\[-` + "`" + `{-~،؟؛«»…]+`)

// contentSlug is a title's slug; a title without Latin letters (Arabic)
// keeps its own, like WordPress.
func contentSlug(title string) string {
	hasOther := false
	for _, r := range title {
		if r >= 0x370 {
			hasOther = true
		}
	}
	if sl := Slugify(title); sl != "" && !hasOther {
		return sl
	}
	t := strings.Trim(slugPunct.ReplaceAllString(strings.ToLower(strings.TrimSpace(title)), "-"), "-")
	out := ""
	for _, r := range t {
		next := wpSlug(string(r))
		if len(out)+len(next) > 190 {
			break
		}
		out += next
	}
	return strings.Trim(out, "-")
}

// cwmerchPaths are the first path segments cwmerch has its own pages at.
var cwmerchPaths = map[string]bool{"admin": true, "cart": true, "checkout": true, "contact": true, "my-account": true,
	"forgot-password": true, "reset-password": true, "confirm-email": true, "oidc": true, "assistant": true, "v1": true}

// reservedPages are the pages WordPress and WooCommerce use for something else
// than their content.
func (s *Store) reservedPages(ctx context.Context) map[uint64]bool {
	out := map[uint64]bool{}
	for _, o := range []string{"woocommerce_shop_page_id", "woocommerce_cart_page_id", "woocommerce_checkout_page_id",
		"woocommerce_myaccount_page_id", "woocommerce_view_order_page_id"} {
		if id := ParseID(s.Option(ctx, o)); id != 0 {
			out[id] = true
		}
	}
	if s.Option(ctx, "show_on_front") == "page" {
		for _, o := range []string{"page_on_front", "page_for_posts"} {
			if id := ParseID(s.Option(ctx, o)); id != 0 {
				out[id] = true
			}
		}
	}
	return out
}

// samplePosts are the ones a new WordPress comes with.
var samplePosts = map[string]bool{"hello-world": true, "bonjour-tout-le-monde": true, "sample-page": true, "page-d-exemple": true}

// ------------------------------------------------------------------ reading

func (s *Store) contentSource(ctx context.Context) ContentSource {
	return ContentSource{
		Image: func(id uint64) (string, string) {
			imgs, err := s.images(ctx, []uint64{id})
			if err != nil {
				return "", ""
			}
			return imgs[id].Src, imgs[id].Alt
		},
		Post: func(id uint64) string {
			var raw sql.NullString
			_ = s.DB.QueryRowContext(ctx, `SELECT post_content FROM `+s.T("posts")+` WHERE ID = ? AND post_status = 'publish'
				AND post_type IN ('wp_block', 'et_pb_layout')`, id).Scan(&raw)
			return raw.String
		},
	}
}

// contentsWhere loads contents; the HTML is converted but its links and
// images are still as stored.
func (s *Store) contentsWhere(ctx context.Context, where, tail string, args ...any) ([]Content, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.ID, p.post_type, p.post_title, p.post_name, p.post_status, p.post_excerpt, p.post_content,
		p.post_parent, p.menu_order, p.post_password, p.post_date, p.post_date_gmt, p.post_modified_gmt, u.display_name
		FROM `+s.T("posts")+` p LEFT JOIN `+s.T("users")+` u ON u.ID = p.post_author
		WHERE p.post_type IN ('page', 'post') AND p.post_status NOT IN ('trash', 'auto-draft', 'inherit') AND `+where+` `+tail, args...)
	if err != nil {
		return nil, err
	}
	out := []Content{}
	ids := []uint64{}
	for rows.Next() {
		var c Content
		var title, slug, excerpt, content, pass, author sql.NullString
		var date, dateGMT, modGMT sql.NullTime
		if err := rows.Scan(&c.ID, &c.Type, &title, &slug, &c.Status, &excerpt, &content, &c.Parent, &c.MenuOrder, &pass,
			&date, &dateGMT, &modGMT, &author); err != nil {
			rows.Close()
			return nil, err
		}
		c.Title, c.Slug, c.Excerpt, c.Content, c.Author = html.UnescapeString(title.String), slug.String, excerpt.String, content.String, author.String
		c.Locked, c.date, c.PublishedAt, c.UpdatedAt = pass.String != "", date.Time, dateGMT.Time, modGMT.Time
		if c.PublishedAt.Year() < 1970 { // a draft has no GMT date
			c.PublishedAt = c.date
		}
		if c.UpdatedAt.Year() < 1970 {
			c.UpdatedAt = c.PublishedAt
		}
		out = append(out, c)
		ids = append(ids, c.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	metas, err := s.postMetas(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	terms, err := s.objectTerms(ctx, s.DB, ids, TaxPostCategory, TaxPostTag, TaxTag)
	if err != nil {
		return nil, err
	}
	thumbs := []uint64{}
	for i := range out {
		out[i].meta = metas[out[i].ID]
		if id := ParseID(out[i].meta["_thumbnail_id"]); id != 0 {
			out[i].imageID = id
			thumbs = append(thumbs, id)
		}
	}
	images, err := s.images(ctx, thumbs)
	if err != nil {
		return nil, err
	}
	bp := s.BlogPermalinks(ctx)
	var catPaths map[uint64]string
	if strings.Contains(bp.Structure, "%category%") {
		if catPaths, _, err = s.termPaths(ctx, TaxPostCategory); err != nil {
			return nil, err
		}
	}
	reserved := s.reservedPages(ctx)
	src := s.contentSource(ctx)
	for i := range out {
		c := &out[i]
		t := terms[c.ID]
		c.Categories, c.Tags, c.ShopTags = orEmpty(t[TaxPostCategory]), orEmpty(t[TaxPostTag]), orEmpty(t[TaxTag])
		if img, ok := images[c.imageID]; ok && img.Src != "" {
			c.Image = &img
		}
		c.Hidden = c.meta[metaContentHidden] == "1"
		c.Products, c.ProductCategories = parseIDList(c.meta[metaContentProducts]), parseIDList(c.meta[metaContentCategories])
		c.Content, c.Builder = ConvertWPContent(c.Content, src)
		if c.meta["_elementor_edit_mode"] == "builder" {
			c.Builder = BuilderElementor
		}
		if v := c.meta[metaContent]; v != "" && c.Builder != "" {
			c.Content, c.Overridden = v, true
		}
		c.Empty = noContent(c.Content)
		if c.Type == TypePage {
			if c.Path, err = s.pagePath(ctx, c.ID); err != nil {
				return nil, err
			}
			c.Reserved = reserved[c.ID] || (c.Parent == 0 && cwmerchPaths[c.Slug])
		} else {
			cat := ""
			if len(c.Categories) > 0 {
				lowest := c.Categories[0]
				for _, x := range c.Categories {
					if x.ID < lowest.ID {
						lowest = x
					}
				}
				cat = catPaths[lowest.ID]
			}
			c.Path = bp.postPath(*c, cat)
		}
	}
	return out, nil
}

var headings = regexp.MustCompile(`(?is)<h[1-6]\b[^>]*>.*?</h[1-6]\s*>`)
var embeds = regexp.MustCompile(`(?i)<(?:img|iframe|video|audio|picture|embed|object)\b`)

// noContent tells a content with nothing to read or see: titles alone aren't
// content.
func noContent(h string) bool {
	return !embeds.MatchString(h) && strings.Trim(stripTags(headings.ReplaceAllString(h, " ")), " \u00a0\u200b") == ""
}

func parseIDList(v string) []uint64 {
	out := []uint64{}
	for _, f := range strings.Split(v, ",") {
		if id := ParseID(f); id != 0 {
			out = append(out, id)
		}
	}
	return out
}

func contentIDs(ids []uint64) string {
	parts := []string{}
	for _, id := range uniqueIDs(ids) {
		parts = append(parts, idStr(id))
	}
	return strings.Join(parts, ",")
}

// eachContent goes through every page and post.
func (s *Store) eachContent(ctx context.Context, f func(Content)) error {
	var after uint64
	for {
		list, err := s.contentsWhere(ctx, "p.ID > ?", "ORDER BY p.ID LIMIT 200", after)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return nil
		}
		for _, c := range list {
			f(c)
		}
		after = list[len(list)-1].ID
	}
}

// PublicContents are the pages and posts visitors may read (with their SEO
// data), for the sitemap.
func (s *Store) PublicContents(ctx context.Context) ([]Content, error) {
	out := []Content{}
	set := s.ContentSettings(ctx)
	err := s.eachContent(ctx, func(c Content) {
		if c.Public() && set.serves(c.Type) && !samplePosts[c.Slug] {
			out = append(out, c)
		}
	})
	return out, err
}

// SEO is the content's SEO data.
func (c Content) SEO() SEOMeta { return seoFromPostMeta(c.meta) }

// Content is a page or post by id, as the back office edits it.
func (s *Store) Content(ctx context.Context, id uint64) (Content, error) {
	list, err := s.contentsWhere(ctx, "p.ID = ?", "", id)
	if err != nil {
		return Content{}, err
	}
	if len(list) == 0 {
		return Content{}, ErrNotFound
	}
	return list[0], nil
}

// ContentQuery filters a list of contents.
type ContentQuery struct {
	Type     string
	Status   string
	Search   string
	Category string // slug or id
	Tag      string
	Page     int
	PerPage  int
	Public   bool
}

// Contents lists pages or posts (without their HTML).
func (s *Store) Contents(ctx context.Context, q ContentQuery) (Paged[Content], error) {
	page, perPage, offset := Page(q.Page, q.PerPage)
	if q.Type != TypePost {
		q.Type = TypePage
	}
	where := []string{"p.post_type = ?"}
	args := []any{q.Type}
	if q.Public {
		// neither hidden, nor empty, nor protected: the header's own list
		ids := s.contentMenu(ctx).postIDs
		if q.Type == TypePage || len(ids) == 0 {
			return NewPaged([]Content{}, 0, page, perPage), nil
		}
		where = append(where, "p.post_status = 'publish'", "p.ID IN ("+inList(ids)+")")
	} else if q.Status != "" {
		where = append(where, "p.post_status = ?")
		args = append(args, q.Status)
	}
	if v := strings.ToLower(strings.TrimSpace(q.Search)); v != "" {
		where = append(where, "(LOWER(p.post_title) LIKE ? OR LOWER(p.post_content) LIKE ? OR p.post_name LIKE ?)")
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(v) + "%"
		args = append(args, like, like, like)
	}
	for _, f := range [][2]string{{TaxPostCategory, q.Category}, {TaxPostTag, q.Tag}} {
		if f[1] == "" {
			continue
		}
		ids, err := s.termAndChildren(ctx, f[0], f[1])
		if errors.Is(err, ErrNotFound) {
			return NewPaged([]Content{}, 0, page, perPage), nil
		}
		if err != nil {
			return Paged[Content]{}, err
		}
		ttIDs, err := s.termTaxonomyIDs(ctx, s.DB, f[0], ids)
		if err != nil {
			return Paged[Content]{}, err
		}
		where = append(where, `p.ID IN (SELECT object_id FROM `+s.T("term_relationships")+` WHERE term_taxonomy_id IN (`+inList(ttIDs)+`))`)
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("posts")+` p WHERE p.post_type IN ('page', 'post')
		AND p.post_status NOT IN ('trash', 'auto-draft', 'inherit') AND `+cond, args...).Scan(&total); err != nil {
		return Paged[Content]{}, err
	}
	order := "p.post_date DESC, p.ID DESC"
	if q.Type == TypePage {
		order = "p.menu_order, p.post_title, p.ID"
	}
	list, err := s.contentsWhere(ctx, cond, "ORDER BY "+order+" LIMIT "+strconv.Itoa(perPage)+" OFFSET "+strconv.Itoa(offset), args...)
	if err != nil {
		return Paged[Content]{}, err
	}
	for i := range list {
		if list[i].Excerpt = plain(list[i].Excerpt, 220); list[i].Excerpt == "" {
			list[i].Excerpt = plain(list[i].Content, 220)
		}
		if list[i].Image == nil {
			list[i].Image = firstImage(list[i].Content)
		}
		if list[i].Image != nil {
			img := *list[i].Image
			img.Src = s.SharingImageCopy(ctx, img.Src)
			list[i].Image = &img
		}
		list[i].Content = ""
	}
	return NewPaged(list, total, page, perPage), nil
}

var firstImg = regexp.MustCompile(`(?i)<img\b[^>]*?\ssrc="([^"]+)"`)

func firstImage(h string) *Image {
	if m := firstImg.FindStringSubmatch(h); m != nil {
		return &Image{Src: html.UnescapeString(m[1])}
	}
	return nil
}

// ------------------------------------------------------------------ storefront

// ContentRoute is what a storefront path shows: a page, a post, the blog or
// one of its categories / tags.
type ContentRoute struct {
	Kind    string   `json:"kind"` // page, post, blog, post_category, post_tag; "moved": a shop page, at Path
	Path    string   `json:"path"` // the canonical one
	Content *Content `json:"content,omitempty"`
	Term    *Term    `json:"term,omitempty"`
}

// ResolveContent finds what's at a path (ErrNotFound when nothing public is).
func (s *Store) ResolveContent(ctx context.Context, rawPath string) (ContentRoute, error) {
	if i := strings.IndexAny(rawPath, "?#"); i >= 0 {
		rawPath = rawPath[:i]
	}
	p := trimSlashes(rawPath)
	if p == "" {
		return ContentRoute{}, ErrNotFound
	}
	segs := strings.Split(p, "/")
	for i := range segs {
		segs[i] = wpSlug(segs[i])
	}
	p = strings.Join(segs, "/")
	set := s.ContentSettings(ctx)
	bp := s.BlogPermalinks(ctx)
	if set.BlogEnabled {
		if p == trimSlashes(bp.BlogPath) {
			if len(s.contentMenu(ctx).postIDs) == 0 {
				return ContentRoute{}, ErrNotFound
			}
			return ContentRoute{Kind: "blog", Path: bp.BlogPath}, nil
		}
		for _, b := range [][2]string{{bp.CategoryBase, TaxPostCategory}, {bp.TagBase, TaxPostTag}} {
			if ref, ok := strings.CutPrefix(p, b[0]+"/"); ok && ref != "" {
				if t, err := s.TermBySlug(ctx, b[1], ref); err == nil {
					return ContentRoute{Kind: KindOfPostTax(b[1]), Path: t.Path, Term: &t}, nil
				}
			}
		}
	}
	last := segs[len(segs)-1]
	list, err := s.contentsWhere(ctx, "p.post_status = 'publish' AND p.post_name = ?", "ORDER BY p.ID", last)
	if err != nil {
		return ContentRoute{}, err
	}
	if id := ParseID(last); id != 0 && strings.HasSuffix(bp.Structure, "%post_id%") {
		byID, err := s.contentsWhere(ctx, "p.post_status = 'publish' AND p.post_type = 'post' AND p.ID = ?", "", id)
		if err != nil {
			return ContentRoute{}, err
		}
		list = append(list, byID...)
	}
	// the exact address first, else the post that moved (other permalinks)
	var found *Content
	for i := range list {
		c := &list[i]
		if !c.Public() || !set.serves(c.Type) {
			continue
		}
		if trimSlashes(c.Path) == p {
			found = c
			break
		}
		if found == nil && c.Type == TypePost {
			found = c
		}
	}
	if found == nil {
		if found, err = s.movedContent(ctx, last, set); err != nil {
			return ContentRoute{}, err
		}
	}
	s.publish(ctx, found)
	return ContentRoute{Kind: found.Type, Path: found.Path, Content: found}, nil
}

// movedContent finds the content a former slug belonged to (WordPress keeps
// them in _wp_old_slug).
func (s *Store) movedContent(ctx context.Context, slug string, set ContentSettings) (*Content, error) {
	list, err := s.contentsWhere(ctx, `p.post_status = 'publish' AND p.ID IN (SELECT post_id FROM `+s.T("postmeta")+`
		WHERE meta_key = '_wp_old_slug' AND meta_value = ?)`, "ORDER BY p.ID", slug)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Public() && set.serves(list[i].Type) {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// publish readies a content for visitors: images from their database copies,
// links to the WordPress site turned into the shop's own.
func (s *Store) publish(ctx context.Context, c *Content) {
	s.WithHTMLCopies(ctx, &c.Content)
	c.Content = localLinks(c.Content, s.siteHosts(ctx))
	if c.Image != nil {
		img := *c.Image
		img.Src = s.SharingImageCopy(ctx, img.Src)
		c.Image = &img
	}
}

func (s *Store) siteHosts(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	for _, v := range []string{s.Option(ctx, "home"), s.Option(ctx, "siteurl"), s.SiteURL} {
		if u, err := url.Parse(v); err == nil && u.Host != "" {
			out[strings.TrimPrefix(strings.ToLower(u.Host), "www.")] = true
		}
	}
	return out
}

var hrefAttr = regexp.MustCompile(`(?i)(<a\b[^>]*?\shref\s*=\s*)("[^"]*"|'[^']*')`)

func localLinks(h string, hosts map[string]bool) string {
	return hrefAttr.ReplaceAllStringFunc(h, func(m string) string {
		sub := hrefAttr.FindStringSubmatch(m)
		u, err := url.Parse(html.UnescapeString(strings.TrimSpace(sub[2][1 : len(sub[2])-1])))
		if err != nil || u.Host == "" || !hosts[strings.TrimPrefix(strings.ToLower(u.Host), "www.")] ||
			strings.Contains(u.Path, "/wp-content/") || strings.Contains(u.Path, "/wp-admin") {
			return m
		}
		u.Scheme, u.Host, u.User = "", "", nil
		if u.Path == "" {
			u.Path = "/"
		}
		return sub[1] + `"` + html.EscapeString(u.String()) + `"`
	})
}

// ------------------------------------------------------------------ settings

// ContentSettings is how the storefront shows the pages and the blog.
type ContentSettings struct {
	PagesEnabled bool `json:"pagesEnabled"`
	BlogEnabled  bool `json:"blogEnabled"`
	// BlogTitle / BlogIntro head the blog ("" = the posts page's title, "Blog").
	BlogTitle string `json:"blogTitle"`
	BlogIntro string `json:"blogIntro"`
	// PagesTitle names the header's Pages menu ("" = "Pages").
	PagesTitle string `json:"pagesTitle"`
	// HiddenPages aren't in the header's Pages menu (still at their address).
	HiddenPages []uint64 `json:"hiddenPages"`
	// FooterPages are linked from the footer.
	FooterPages []uint64 `json:"footerPages"`
}

func (c ContentSettings) serves(typ string) bool {
	if typ == TypePost {
		return c.BlogEnabled
	}
	return c.PagesEnabled
}

// ContentSettings reads them (everything on by default).
func (s *Store) ContentSettings(ctx context.Context) ContentSettings {
	out := ContentSettings{PagesEnabled: true, BlogEnabled: true}
	_, _, _ = s.Setting(ctx, "content", &out)
	if out.HiddenPages == nil {
		out.HiddenPages = []uint64{}
	}
	if out.FooterPages == nil {
		out.FooterPages = []uint64{}
	}
	return out
}

// SaveContentSettings writes them.
func (s *Store) SaveContentSettings(ctx context.Context, in ContentSettings, by uint64) (ContentSettings, error) {
	in.BlogTitle, in.PagesTitle, in.BlogIntro = strings.TrimSpace(in.BlogTitle), strings.TrimSpace(in.PagesTitle), strings.TrimSpace(in.BlogIntro)
	in.HiddenPages, in.FooterPages = uniqueIDs(in.HiddenPages), uniqueIDs(in.FooterPages)
	if err := s.SaveSetting(ctx, "content", in, by); err != nil {
		return ContentSettings{}, err
	}
	s.forgetContentMenu()
	return s.ContentSettings(ctx), nil
}

// ContentLink is a page in the header's menu or the footer.
type ContentLink struct {
	Title string `json:"title"`
	Path  string `json:"path"`
}

// ContentNav is what the storefront links to (nothing when there's nothing to
// read).
type ContentNav struct {
	PagesTitle string        `json:"pagesTitle"`
	Pages      []ContentLink `json:"pages"`
	Footer     []ContentLink `json:"footer"`
	Blog       *ContentLink  `json:"blog"`
}

type contentMenu struct {
	nav     ContentNav
	postIDs []uint64        // the posts visitors may read
	terms   map[uint64]bool // their categories and tags
	at      time.Time
}

func (s *Store) forgetContentMenu() {
	s.menuMu.Lock()
	s.menu = nil
	s.menuMu.Unlock()
}

// contentMenu is cached for a while: it reads every page.
func (s *Store) contentMenu(ctx context.Context) contentMenu {
	s.menuMu.Lock()
	if s.menu != nil && time.Since(s.menu.at) < time.Minute {
		defer s.menuMu.Unlock()
		return *s.menu
	}
	s.menuMu.Unlock()
	set := s.ContentSettings(ctx)
	m := contentMenu{at: time.Now(), terms: map[uint64]bool{}, nav: ContentNav{PagesTitle: set.PagesTitle, Pages: []ContentLink{}, Footer: []ContentLink{}}}
	hidden, footer := map[uint64]bool{}, map[uint64]bool{}
	for _, id := range set.HiddenPages {
		hidden[id] = true
	}
	for _, id := range set.FooterPages {
		footer[id] = true
	}
	list := []Content{}
	all, err := s.PublicContents(ctx)
	for _, c := range all {
		if c.Type == TypePost {
			m.postIDs = append(m.postIDs, c.ID)
			for _, l := range [][]TermRef{c.Categories, c.Tags} {
				for _, t := range l {
					m.terms[t.ID] = true
				}
			}
		} else {
			list = append(list, c)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].MenuOrder != list[j].MenuOrder {
			return list[i].MenuOrder < list[j].MenuOrder
		}
		return strings.ToLower(list[i].Title) < strings.ToLower(list[j].Title)
	})
	for _, c := range list {
		l := ContentLink{Title: c.Title, Path: c.Path}
		if !hidden[c.ID] {
			m.nav.Pages = append(m.nav.Pages, l)
		}
		if footer[c.ID] {
			m.nav.Footer = append(m.nav.Footer, l)
		}
	}
	if len(m.postIDs) > 0 {
		m.nav.Blog = &ContentLink{Title: s.blogTitle(ctx, set), Path: s.BlogPermalinks(ctx).BlogPath}
	}
	if err == nil {
		s.menuMu.Lock()
		s.menu = &m
		s.menuMu.Unlock()
	}
	return m
}

// ContentNav is the storefront's links to the pages and the blog.
func (s *Store) ContentNav(ctx context.Context) ContentNav { return s.contentMenu(ctx).nav }

func (s *Store) blogTitle(ctx context.Context, set ContentSettings) string {
	if set.BlogTitle != "" {
		return set.BlogTitle
	}
	if id := s.postsPageID(ctx); id != 0 {
		var title sql.NullString
		if s.DB.QueryRowContext(ctx, `SELECT post_title FROM `+s.T("posts")+` WHERE ID = ?`, id).Scan(&title) == nil && title.String != "" {
			return html.UnescapeString(title.String)
		}
	}
	return "Blog"
}

// Blog is the blog listing's title, introduction and categories.
type Blog struct {
	Title      string `json:"title"`
	Intro      string `json:"intro"`
	Path       string `json:"path"`
	Categories []Term `json:"categories"`
}

// Blog reads it (only the categories with posts).
func (s *Store) Blog(ctx context.Context) (Blog, error) {
	set := s.ContentSettings(ctx)
	if !set.BlogEnabled {
		return Blog{}, ErrNotFound
	}
	out := Blog{Title: s.blogTitle(ctx, set), Intro: set.BlogIntro, Path: s.BlogPermalinks(ctx).BlogPath, Categories: []Term{}}
	var err error
	out.Categories, err = s.BlogTerms(ctx, TaxPostCategory)
	return out, err
}

// BlogTerms are the blog's categories or tags with posts visitors may read.
func (s *Store) BlogTerms(ctx context.Context, taxonomy string) ([]Term, error) {
	terms, err := s.Terms(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	used := s.contentMenu(ctx).terms
	out := []Term{}
	for _, t := range terms {
		if used[t.ID] {
			out = append(out, t)
		}
	}
	return out, nil
}

// ------------------------------------------------------------------ writing

// ContentInput creates or edits a page or post (nil = unchanged).
type ContentInput struct {
	Type              *string    `json:"type"` // page (default), post; on creation
	Title             *string    `json:"title"`
	Slug              *string    `json:"slug"`
	Status            *string    `json:"status"`
	Public            *bool      `json:"public"` // false: hidden in cwmerch only; true: shown (and published)
	Excerpt           *string    `json:"excerpt"`
	Content           *string    `json:"content"`
	Parent            *uint64    `json:"parent"`
	MenuOrder         *int       `json:"menuOrder"`
	ImageID           *uint64    `json:"imageId"` // 0 = no image
	Categories        *[]uint64  `json:"categories"`
	Tags              *[]string  `json:"tags"`     // names
	ShopTags          *[]uint64  `json:"shopTags"` // the shop's tags (product_tag ids), pages and posts
	Products          *[]uint64  `json:"products"`
	ProductCategories *[]uint64  `json:"productCategories"`
	PublishedAt       *time.Time `json:"publishedAt"`
}

var contentStatuses = map[string]bool{"publish": true, "draft": true, "pending": true, "private": true}

// uniqueContentSlug: with the usual permalinks a page and a post can't share
// an address, so the slug is unique over both.
func (s *Store) uniqueContentSlug(ctx context.Context, q db.Querier, slug, typ string, parent, exclude uint64) (string, error) {
	base := slug
	for i := 2; i < 10000; i++ {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("posts")+` WHERE post_name = ? AND ID <> ?
			AND (post_type = 'post' OR (post_type = 'page' AND post_parent = ?))`, slug, exclude, parent).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 && !(typ == TypePage && parent == 0 && cwmerchPaths[slug]) && !(parent == 0 && slug == "blog") {
			return slug, nil
		}
		slug = base + "-" + strconv.Itoa(i)
	}
	return slug, nil
}

// SaveContent creates (id 0) or edits a page or post.
func (s *Store) SaveContent(ctx context.Context, id uint64, in ContentInput, by uint64) (Content, error) {
	cur := Content{Type: TypePage, Status: "draft"}
	rawTitle, rawContent := "", ""
	if id != 0 {
		var err error
		if cur, err = s.Content(ctx, id); err != nil {
			return Content{}, err
		}
		if cur.Reserved {
			return Content{}, refuse(400, "errors.contentReserved", "This page is used by the shop itself and can't be edited here")
		}
		if err := s.DB.QueryRowContext(ctx, `SELECT post_title, post_content FROM `+s.T("posts")+` WHERE ID = ?`, id).Scan(&rawTitle, &rawContent); err != nil {
			return Content{}, err
		}
	} else if in.Type != nil && *in.Type == TypePost {
		cur.Type = TypePost
	}
	title := strings.TrimSpace(str(in.Title, cur.Title))
	if title == "" {
		return Content{}, refuse(400, "errors.titleRequired", "A title is required")
	}
	if utf8.RuneCountInString(title) > 200 {
		return Content{}, refuse(400, "errors.pageTitleTooLong", "The title is too long (200 characters at most)")
	}
	status := cur.Status
	if in.Status != nil && *in.Status != cur.Status {
		if !contentStatuses[*in.Status] {
			return Content{}, refuse(400, "errors.invalidStatus", "Unknown status")
		}
		status = *in.Status
	}
	if in.Public != nil && *in.Public && in.Status == nil {
		status = "publish"
	}
	parent := cur.Parent
	if in.Parent != nil && cur.Type == TypePage {
		parent = *in.Parent
		for p, depth := parent, 0; p != 0 && depth < 20; depth++ {
			if p == id {
				return Content{}, refuse(400, "errors.invalidParent", "A page cannot be its own parent")
			}
			if err := s.DB.QueryRowContext(ctx, `SELECT post_parent FROM `+s.T("posts")+` WHERE ID = ? AND post_type = 'page'`, p).Scan(&p); err != nil {
				return Content{}, refuse(400, "errors.invalidParent", "Unknown parent page")
			}
		}
	}
	slug := cur.Slug
	if in.Slug != nil && strings.TrimSpace(*in.Slug) != "" {
		if want := wpSlug(strings.TrimSpace(*in.Slug)); want != cur.Slug {
			slug = contentSlug(strings.ReplaceAll(*in.Slug, "/", "-"))
		}
	}
	if slug == "" {
		slug = contentSlug(title)
	}
	if slug == "" {
		slug = cur.Type
	}
	// The content: untouched unless it was really edited (what the editor was
	// given is the converted HTML); a builder's goes beside.
	content, override := rawContent, ""
	shown := cur.Content
	s.WithHTMLCopies(ctx, &shown)
	edited := in.Content != nil && strings.TrimSpace(*in.Content) != strings.TrimSpace(cur.Content) && strings.TrimSpace(*in.Content) != strings.TrimSpace(shown)
	if edited {
		if cur.Builder != "" {
			override = strings.TrimSpace(*in.Content)
			if override == "" {
				override = "<p></p>"
			}
		} else {
			content = strings.TrimSpace(*in.Content)
		}
	}
	if strings.TrimSpace(title) == cur.Title && id != 0 {
		title = rawTitle // keep WordPress' own entities
	}
	err := s.DB.InTx(ctx, func(tx *sql.Tx) error {
		var err error
		if id == 0 || slug != cur.Slug || parent != cur.Parent {
			if slug, err = s.uniqueContentSlug(ctx, tx, slug, cur.Type, parent, id); err != nil {
				return err
			}
		}
		if id == 0 {
			comment := "closed"
			if id, err = s.insertPost(ctx, tx, cur.Type, status, title, slug, content, str(in.Excerpt, ""), parent, by, intPtrOr(in.MenuOrder, 0), comment); err != nil {
				return err
			}
		} else {
			if content != rawContent || title != rawTitle {
				// WordPress' own history: the previous version is a revision
				if _, err = s.insertPost(ctx, tx, "revision", "inherit", rawTitle, idStr(id)+"-revision-v1", rawContent, cur.Excerpt, id, by, 0, "closed"); err != nil {
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, `UPDATE `+s.T("posts")+` SET post_title = ?, post_name = ?, post_status = ?, post_content = ?,
				post_excerpt = ?, post_parent = ?, menu_order = ? WHERE ID = ?`, title, slug, status, content, str(in.Excerpt, cur.Excerpt), parent,
				intPtrOr(in.MenuOrder, cur.MenuOrder), id); err != nil {
				return err
			}
			if err = s.touchPost(ctx, tx, id); err != nil {
				return err
			}
		}
		if cur.Slug != "" && slug != cur.Slug && cur.Status == "publish" {
			// the former address keeps leading here
			if _, err = tx.ExecContext(ctx, `DELETE FROM `+s.T("postmeta")+` WHERE post_id = ? AND meta_key = '_wp_old_slug' AND meta_value IN (?, ?)`,
				id, slug, cur.Slug); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO `+s.T("postmeta")+` (post_id, meta_key, meta_value) VALUES (?, '_wp_old_slug', ?)`, id, cur.Slug); err != nil {
				return err
			}
		}
		when := in.PublishedAt
		if when == nil && status == "publish" && cur.ID != 0 && cur.Status != "publish" && cur.Status != "private" {
			t := now() // a draft is dated from its publication
			when = &t
		}
		if when != nil {
			t := when.UTC().Truncate(time.Second)
			if _, err = tx.ExecContext(ctx, `UPDATE `+s.T("posts")+` SET post_date = ?, post_date_gmt = ? WHERE ID = ?`, s.localTime(ctx, t), t, id); err != nil {
				return err
			}
		}
		if override != "" {
			if err = s.setPostMeta(ctx, tx, id, metaContent, override); err != nil {
				return err
			}
		}
		metaOr := func(key, v string) error {
			if v == "" {
				return s.deletePostMeta(ctx, tx, id, key)
			}
			return s.setPostMeta(ctx, tx, id, key, v)
		}
		if in.Public != nil {
			if err = metaOr(metaContentHidden, map[bool]string{false: "1"}[*in.Public]); err != nil {
				return err
			}
		}
		if in.ImageID != nil {
			v := ""
			if *in.ImageID != 0 {
				v = idStr(*in.ImageID)
			}
			if err = metaOr("_thumbnail_id", v); err != nil {
				return err
			}
		}
		if in.Products != nil {
			if err = metaOr(metaContentProducts, contentIDs(*in.Products)); err != nil {
				return err
			}
		}
		if in.ProductCategories != nil {
			if err = metaOr(metaContentCategories, contentIDs(*in.ProductCategories)); err != nil {
				return err
			}
		}
		if in.ShopTags != nil {
			tts, err := s.termTaxonomyIDs(ctx, tx, TaxTag, *in.ShopTags)
			if err != nil {
				return err
			}
			if err := s.setObjectTerms(ctx, tx, id, TaxTag, tts); err != nil {
				return err
			}
		}
		if cur.Type != TypePost {
			return nil
		}
		return s.saveContentTerms(ctx, tx, id, cur, in)
	})
	if err != nil {
		return Content{}, err
	}
	s.forgetContentMenu()
	return s.Content(ctx, id)
}

func (s *Store) saveContentTerms(ctx context.Context, tx *sql.Tx, id uint64, cur Content, in ContentInput) error {
	catIDs := []uint64{}
	for _, c := range cur.Categories {
		catIDs = append(catIDs, c.ID)
	}
	if in.Categories != nil {
		catIDs = *in.Categories
	}
	if len(catIDs) == 0 { // WordPress: a post always has one
		if def := ParseID(s.Option(ctx, "default_category")); def != 0 {
			catIDs = []uint64{def}
		}
	}
	tts, err := s.termTaxonomyIDs(ctx, tx, TaxPostCategory, catIDs)
	if err != nil {
		return err
	}
	if err := s.setObjectTerms(ctx, tx, id, TaxPostCategory, tts); err != nil {
		return err
	}
	names := []string{}
	for _, t := range cur.Tags {
		names = append(names, t.Name)
	}
	if in.Tags != nil {
		names = *in.Tags
	}
	tts = []uint64{}
	for _, name := range names {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		_, tt, err := s.ensureTerm(ctx, tx, TaxPostTag, name, contentSlug(name))
		if err != nil {
			return err
		}
		tts = append(tts, tt)
	}
	return s.setObjectTerms(ctx, tx, id, TaxPostTag, tts)
}

func intPtrOr(v *int, def int) int {
	if v == nil {
		return def
	}
	return *v
}

// ResetContent drops cwmerch's version of a builder's content: WordPress' is
// shown again.
func (s *Store) ResetContent(ctx context.Context, id uint64) (Content, error) {
	if _, err := s.Content(ctx, id); err != nil {
		return Content{}, err
	}
	if err := s.deletePostMeta(ctx, s.DB, id, metaContent); err != nil {
		return Content{}, err
	}
	s.forgetContentMenu()
	return s.Content(ctx, id)
}

// DeleteContent moves a page or post to WordPress' trash.
func (s *Store) DeleteContent(ctx context.Context, id uint64) error {
	c, err := s.Content(ctx, id)
	if err != nil {
		return err
	}
	if c.Reserved {
		return refuse(400, "errors.contentReserved", "This page is used by the shop itself and can't be deleted here")
	}
	err = s.DB.InTx(ctx, func(tx *sql.Tx) error {
		if err := s.setPostMetas(ctx, tx, id, map[string]string{"_wp_trash_meta_status": c.Status,
			"_wp_trash_meta_time": strconv.FormatInt(time.Now().Unix(), 10), "_wp_desired_post_slug": c.Slug}); err != nil {
			return err
		}
		slug := c.Slug
		if len(slug) > 190 {
			slug = slug[:190]
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+s.T("posts")+` SET post_status = 'trash', post_name = ? WHERE ID = ?`, slug+"__trashed", id); err != nil {
			return err
		}
		ids := []uint64{}
		for _, l := range [][]TermRef{c.Categories, c.Tags} {
			for _, t := range l {
				ids = append(ids, t.ID)
			}
		}
		tts := []uint64{}
		for _, tax := range []string{TaxPostCategory, TaxPostTag} {
			x, err := s.termTaxonomyIDs(ctx, tx, tax, ids)
			if err != nil {
				return err
			}
			tts = append(tts, x...)
		}
		return s.updateTermCounts(ctx, tx, tts)
	})
	s.forgetContentMenu()
	return err
}

// ------------------------------------------------------------------ SEO

// seoTemplates are the plugin's templates of a content type ("page", "post",
// "tax-category"...).
func (s *Store) seoTemplates(ctx context.Context, typ string) (title, description string, noindex bool) {
	t := s.OptionArray(ctx, wpseoTitles)
	if v, ok := phpBool(t.Get("noindex-" + typ)); ok {
		noindex = v
	}
	return t.String("title-" + typ), t.String("metadesc-" + typ), noindex
}

// ContentSEOVars are a page's or post's variables.
func (s *Store) ContentSEOVars(ctx context.Context, set SEOSettings, c Content, meta SEOMeta) SEOVars {
	v := s.baseSEOVars(ctx, set)
	v["title"] = c.Title
	if v["excerpt"] = plain(c.Excerpt, 155); v["excerpt"] == "" {
		v["excerpt"] = plain(c.Content, 155)
	}
	v["focuskw"] = meta.FocusKeyphrase
	v["name"] = c.Author
	v["date"], v["modified"] = c.date.Format("2006-01-02"), c.UpdatedAt.Format("2006-01-02")
	if len(c.Categories) > 0 {
		v["category"], v["primary_category"] = c.Categories[0].Name, c.Categories[0].Name
	}
	return v
}

// ContentHead resolves a page's or post's head.
func (s *Store) ContentHead(ctx context.Context, set SEOSettings, c Content, meta SEOMeta) SEOHead {
	vars := s.ContentSEOVars(ctx, set, c, meta)
	tpl, desc, noindex := s.seoTemplates(ctx, c.Type)
	h := SEOHead{Kind: c.Type, ID: c.ID, Canonical: s.SiteURL + c.Path}
	h.Title = ReplaceSEOVars(firstNonBlank(meta.Title, tpl, defProductTitle), vars)
	h.Description = ReplaceSEOVars(firstNonBlank(meta.Description, desc), vars)
	if h.Description == "" {
		h.Description, h.DescriptionIsAuto = vars["excerpt"], true
	}
	h.NoIndex = resolveNoIndex(meta.NoIndex, noindex) || (c.Status != "" && c.Status != "publish")
	image := ""
	if c.Image != nil {
		image = c.Image.Src
	} else if img := firstImage(c.Content); img != nil {
		image = img.Src
	}
	h.finish(set, meta, image, vars)
	// the former WordPress address is cwmerch's own
	if u, err := url.Parse(h.Canonical); err == nil && s.siteHosts(ctx)[strings.TrimPrefix(strings.ToLower(u.Host), "www.")] {
		h.Canonical = s.SiteURL + strings.TrimRight(u.EscapedPath(), "/")
	}
	s.withShareFallback(ctx, &h)
	s.withHeadCopies(ctx, &h)
	return h
}

// BlogHead resolves the blog listing's head (the posts page's SEO data when
// WordPress has one).
func (s *Store) BlogHead(ctx context.Context, set SEOSettings) SEOHead {
	cs := s.ContentSettings(ctx)
	c := Content{ID: s.postsPageID(ctx), Type: TypePage, Title: s.blogTitle(ctx, cs), Excerpt: cs.BlogIntro, Path: s.BlogPermalinks(ctx).BlogPath, Status: "publish"}
	meta := SEOMeta{}
	if c.ID != 0 {
		meta, _ = s.ProductSEO(ctx, c.ID)
	}
	h := s.ContentHead(ctx, set, c, meta)
	h.Kind = "blog"
	return h
}

// ContentIndexable tells whether a content goes to search engines.
func (s *Store) ContentIndexable(ctx context.Context, typ string, m SEOMeta) bool {
	_, _, noindex := s.seoTemplates(ctx, typ)
	return !resolveNoIndex(m.NoIndex, noindex)
}

// TaggedContents are the published pages and blog posts carrying one of the
// shop's tags (product_tag), newest first, without their HTML: the tag's
// page lists them beside its products.
func (s *Store) TaggedContents(ctx context.Context, slug string) ([]Content, error) {
	tag, err := s.TermBySlug(ctx, TaxTag, slug)
	if err != nil {
		return nil, err
	}
	list, err := s.contentsWhere(ctx, `p.post_status = 'publish' AND p.ID IN (SELECT object_id FROM `+s.T("term_relationships")+
		` WHERE term_taxonomy_id = ?)`, "ORDER BY p.post_date DESC, p.ID DESC LIMIT 60", tag.taxonomyID)
	if err != nil {
		return nil, err
	}
	out := []Content{}
	for _, c := range list {
		if !c.Public() {
			continue
		}
		if c.Excerpt = plain(c.Excerpt, 220); c.Excerpt == "" {
			c.Excerpt = plain(c.Content, 220)
		}
		if c.Image == nil {
			c.Image = firstImage(c.Content)
		}
		if c.Image != nil {
			img := *c.Image
			img.Src = s.SharingImageCopy(ctx, img.Src)
			c.Image = &img
		}
		c.Content = ""
		out = append(out, c)
	}
	return out, nil
}

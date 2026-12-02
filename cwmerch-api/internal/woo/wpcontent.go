package woo

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// WordPress keeps a page as classic HTML, Gutenberg blocks (HTML with
// comments) or a page builder's shortcodes ([et_pb_text]...). ConvertWPContent
// turns any of them into plain HTML that cwmerch shows and edits: the text,
// headings, images, links, columns, buttons and accordions are kept, the
// builder's own styling is not.

// ContentSource looks up what a content refers to by id (the media library,
// reusable blocks, the builder's library).
type ContentSource struct {
	Image func(id uint64) (src, alt string)
	Post  func(id uint64) string
}

// Builders a content may come from ("" = classic HTML or Gutenberg).
const (
	BuilderDivi       = "divi"
	BuilderElementor  = "elementor"
	BuilderWPBakery   = "wpbakery"
	BuilderShortcodes = "shortcodes"
)

type scNode struct {
	name     string // "" = text
	text     string
	attrs    map[string]string
	children []*scNode
}

// knownShortcodes are those without attributes to recognise them by
// (anything else in brackets is text: "[1]", "[sic]").
var knownShortcodes = map[string]bool{"caption": true, "wp_caption": true, "gallery": true, "embed": true, "audio": true, "video": true,
	"playlist": true, "products": true, "product": true, "product_page": true, "product_category": true, "product_categories": true,
	"recent_products": true, "sale_products": true, "best_selling_products": true, "featured_products": true, "top_rated_products": true,
	"add_to_cart": true, "add_to_cart_url": true, "shop_messages": true, "contact-form-7": true, "contact-form": true, "mc4wp_form": true,
	"wpforms": true, "gravityform": true, "ninja_form": true, "rev_slider": true, "yith_wcwl_wishlist": true}

var shortcodePrefixes = []string{"et_pb_", "et_", "vc_", "woocommerce_", "fusion_", "av_", "elementor", "wpseo_", "yoast"}

var scName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*`)
var scAttr = regexp.MustCompile(`([a-zA-Z_][\w:-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"']+))`)

func isShortcodeName(name string) bool {
	n := strings.ToLower(name)
	if knownShortcodes[n] {
		return true
	}
	for _, p := range shortcodePrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// scanTag reads the bracketed tag at s[0]=='['; n is its length (0 = none).
func scanTag(s string) (name, attrs string, closing, selfClosing bool, n int) {
	i := 1
	if i < len(s) && s[i] == '/' {
		closing = true
		i++
	}
	name = scName.FindString(s[i:])
	if name == "" {
		return "", "", false, false, 0
	}
	i += len(name)
	start := i
	var quote byte
	for ; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case (c == '"' || c == '\'') && s[i-1] == '=':
			quote = c
		case c == '[':
			return "", "", false, false, 0
		case c == ']':
			attrs = s[start:i]
			if attrs != "" && !strings.ContainsAny(attrs[:1], " \t\r\n/ ") {
				return "", "", false, false, 0
			}
			if strings.HasSuffix(strings.TrimSpace(attrs), "/") {
				selfClosing = true
				attrs = strings.TrimSuffix(strings.TrimSpace(attrs), "/")
			}
			return name, attrs, closing, selfClosing, i + 1
		}
	}
	return "", "", false, false, 0
}

// parseShortcodes builds the tree; found tells whether there was any.
func parseShortcodes(s string) (root *scNode, found bool) {
	root = &scNode{name: "#root"}
	stack := []*scNode{root}
	top := func() *scNode { return stack[len(stack)-1] }
	text := func(t string) {
		if t == "" {
			return
		}
		p := top()
		if k := len(p.children); k > 0 && p.children[k-1].name == "" {
			p.children[k-1].text += t
			return
		}
		p.children = append(p.children, &scNode{text: t})
	}
	// unwind: nodes never closed are self-closing, what follows is beside them
	unwind := func(to int) {
		for len(stack) > to {
			n := top()
			stack = stack[:len(stack)-1]
			kids := n.children
			n.children = nil
			p := top()
			p.children = append(p.children, kids...)
		}
	}
	for s != "" {
		i := strings.IndexByte(s, '[')
		if i < 0 {
			text(s)
			break
		}
		text(s[:i])
		s = s[i:]
		name, attrs, closing, self, n := scanTag(s)
		if n == 0 {
			text("[")
			s = s[1:]
			continue
		}
		if closing {
			at := -1
			for k := len(stack) - 1; k > 0; k-- {
				if strings.EqualFold(stack[k].name, name) {
					at = k
					break
				}
			}
			if at < 0 {
				if !isShortcodeName(name) {
					text(s[:n])
				}
			} else {
				unwind(at + 1)
				stack = stack[:at]
			}
			s = s[n:]
			continue
		}
		pairs := scAttr.FindAllStringSubmatch(attrs, -1)
		if !isShortcodeName(name) && len(pairs) == 0 {
			text(s[:n])
			s = s[n:]
			continue
		}
		found = true
		node := &scNode{name: strings.ToLower(name), attrs: map[string]string{}}
		for _, m := range pairs {
			v := m[2]
			if v == "" {
				v = m[3]
			}
			if v == "" {
				v = m[4]
			}
			node.attrs[strings.ToLower(m[1])] = scDecode(v)
		}
		p := top()
		p.children = append(p.children, node)
		if !self {
			stack = append(stack, node)
		}
		s = s[n:]
	}
	unwind(1)
	return root, found
}

// scDecode undoes the escaping of attribute values (Divi: %22 = ", %91/%93 = []).
func scDecode(v string) string {
	v = strings.NewReplacer("%22", `"`, "%91", "[", "%93", "]", "%92", `\`, "&#8220;", `"`, "&#8221;", `"`, "&#8243;", `"`).Replace(v)
	return html.UnescapeString(v)
}

type converter struct {
	src   ContentSource
	depth int
}

var wpComment = regexp.MustCompile(`(?s)<!--.*?-->`)
var wpBlockRef = regexp.MustCompile(`<!--\s*wp:block\s+\{[^}]*"ref"\s*:\s*(\d+)[^}]*\}\s*/?-->`)
var divi5Block = regexp.MustCompile(`(?s)<!--\s*wp:divi/([a-z0-9-]+)\s+(\{.*?\})\s*/?-->`)
var scriptTag = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>`)
var emptyPara = regexp.MustCompile(`(?i)<p[^>]*>(?:\s|&nbsp;|\x{00a0}|<br\s*/?>)*</p>`)
var manyBlank = regexp.MustCompile(`\n{3,}`)

// ConvertWPContent is the HTML of a WordPress content, and the builder it was
// made with. Converting its own output changes nothing.
func ConvertWPContent(raw string, src ContentSource) (out, builder string) {
	c := &converter{src: src}
	return c.convert(raw)
}

func (c *converter) convert(raw string) (string, string) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	builder := ""
	gutenberg := strings.Contains(raw, "<!-- wp:")
	if strings.Contains(raw, "<!-- wp:divi/") {
		builder = BuilderDivi
		raw = divi5Block.ReplaceAllStringFunc(raw, func(m string) string {
			sub := divi5Block.FindStringSubmatch(m)
			return divi5HTML(sub[1], sub[2])
		})
	}
	if gutenberg && c.src.Post != nil && c.depth < 4 {
		raw = wpBlockRef.ReplaceAllStringFunc(raw, func(m string) string { return c.other(ParseID(wpBlockRef.FindStringSubmatch(m)[1])) })
	}
	raw = scriptTag.ReplaceAllString(wpComment.ReplaceAllString(raw, ""), "")
	root, found := parseShortcodes(raw)
	if found {
		switch {
		case strings.Contains(raw, "[et_pb_"):
			builder = BuilderDivi
		case strings.Contains(raw, "[vc_"):
			builder = BuilderWPBakery
		case builder == "":
			builder = BuilderShortcodes
		}
		if builder == BuilderShortcodes && !gutenberg {
			// classic text around a few shortcodes: paragraphs over the whole
			raw = autop(c.kids(root, false))
		} else {
			raw = c.kids(root, builder != BuilderShortcodes)
		}
	} else if !gutenberg {
		raw = autop(raw)
	}
	if found || gutenberg {
		raw = emptyPara.ReplaceAllString(raw, "")
	}
	return strings.TrimSpace(manyBlank.ReplaceAllString(raw, "\n\n")), builder
}

func (c *converter) other(id uint64) string {
	if id == 0 || c.src.Post == nil || c.depth >= 4 {
		return ""
	}
	raw := c.src.Post(id)
	if raw == "" {
		return ""
	}
	c.depth++
	defer func() { c.depth-- }()
	out, _ := c.convert(raw)
	return out
}

func (c *converter) kids(n *scNode, paragraphs bool) string {
	var b strings.Builder
	for _, k := range n.children {
		if k.name == "" {
			if paragraphs {
				b.WriteString(autop(k.text))
			} else {
				b.WriteString(k.text)
			}
			continue
		}
		b.WriteString(c.node(k))
	}
	return b.String()
}

func esc(s string) string { return html.EscapeString(strings.TrimSpace(s)) }

// safeURL drops javascript: addresses.
func safeURL(u string) string {
	u = strings.TrimSpace(u)
	if l := strings.ToLower(u); strings.HasPrefix(l, "javascript:") || strings.HasPrefix(l, "data:text") {
		return ""
	}
	return u
}

func imgHTML(src, alt, link string) string {
	if src = safeURL(src); src == "" {
		return ""
	}
	img := `<img src="` + esc(src) + `" alt="` + esc(alt) + `">`
	if link = safeURL(link); link != "" {
		img = `<a href="` + esc(link) + `">` + img + `</a>`
	}
	return "\n<p>" + img + "</p>\n"
}

func headingHTML(level, title, link string) string {
	if strings.TrimSpace(stripTags(title)) == "" {
		return ""
	}
	switch level {
	case "h2", "h3", "h4", "h5", "h6":
	default: // the page's title is the only h1
		level = "h2"
	}
	if link = safeURL(link); link != "" {
		title = `<a href="` + esc(link) + `">` + title + `</a>`
	}
	return "\n<" + level + ">" + strings.TrimSpace(title) + "</" + level + ">\n"
}

func buttonHTML(text, link string) string {
	if link = safeURL(link); strings.TrimSpace(text) == "" || link == "" {
		return ""
	}
	return "\n<p><a class=\"btn btn-primary\" href=\"" + esc(link) + "\">" + esc(text) + "</a></p>\n"
}

func videoHTML(src string) string {
	src = safeURL(src)
	u, err := url.Parse(src)
	if err != nil || src == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Host), "www."), "m.")
	id := ""
	switch {
	case host == "youtu.be":
		id = strings.Trim(u.Path, "/")
	case strings.HasSuffix(host, "youtube.com") || strings.HasSuffix(host, "youtube-nocookie.com"):
		if id = u.Query().Get("v"); id == "" {
			id = u.Path[strings.LastIndex(u.Path, "/")+1:]
		}
	case host == "vimeo.com":
		return "\n<div class=\"wp-video\"><iframe src=\"https://player.vimeo.com/video/" + esc(strings.Trim(u.Path, "/")) + "\" allowfullscreen loading=\"lazy\" title=\"Vimeo\"></iframe></div>\n"
	}
	if id != "" {
		return "\n<div class=\"wp-video\"><iframe src=\"https://www.youtube-nocookie.com/embed/" + esc(id) + "\" allowfullscreen loading=\"lazy\" title=\"YouTube\"></iframe></div>\n"
	}
	return "\n<video controls preload=\"metadata\" src=\"" + esc(src) + "\"></video>\n"
}

func (c *converter) gallery(ids string) string {
	var b strings.Builder
	for _, f := range strings.Split(ids, ",") {
		if id := ParseID(f); id != 0 && c.src.Image != nil {
			if src, alt := c.src.Image(id); src != "" {
				b.WriteString(`<img src="` + esc(src) + `" alt="` + esc(alt) + `">`)
			}
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n<div class=\"wp-gallery\">" + b.String() + "</div>\n"
}

func firstAttr(a map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(a[k]); v != "" {
			return v
		}
	}
	return ""
}

func countKids(n *scNode, names ...string) int {
	total := 0
	for _, k := range n.children {
		for _, name := range names {
			if k.name == name {
				total++
			}
		}
	}
	return total
}

func band(image, inner string) string {
	if image = safeURL(image); image == "" || strings.TrimSpace(inner) == "" {
		return inner
	}
	return "\n<div class=\"wp-band\" style=\"background-image:url('" + esc(strings.NewReplacer("'", "%27", "(", "%28", ")", "%29").Replace(image)) + "')\"><div>" + inner + "</div></div>\n"
}

// node converts a shortcode; the unknown ones leave their content.
func (c *converter) node(n *scNode) string {
	a := n.attrs
	if a["disabled"] == "on" || a["disabled_on"] == "on|on|on" {
		return "" // hidden everywhere in Divi
	}
	if id := ParseID(a["global_module"]); id != 0 && len(n.children) == 0 && strings.HasPrefix(n.name, "et_pb_") {
		return c.other(id)
	}
	inner := func() string { return c.kids(n, true) }
	link := firstAttr(a, "url", "button_url", "link")
	switch n.name {
	case "et_pb_section", "vc_section":
		return band(a["background_image"], inner())
	case "et_pb_row", "et_pb_row_inner", "vc_row", "vc_row_inner":
		if cols := countKids(n, "et_pb_column", "et_pb_column_inner", "vc_column", "vc_column_inner"); cols > 1 {
			var b strings.Builder
			used := 0
			for _, k := range n.children {
				if s := strings.TrimSpace(c.nodeOrText(k)); s != "" {
					used++
					b.WriteString("\n<div>\n" + s + "\n</div>\n")
				}
			}
			if used > 1 {
				return band(a["background_image"], "\n<div class=\"wp-cols wp-cols-"+strconv.Itoa(min(used, 4))+"\">"+b.String()+"</div>\n")
			}
		}
		return band(a["background_image"], inner())
	case "et_pb_text", "vc_column_text", "et_pb_code", "et_pb_fullwidth_code":
		if strings.Contains(n.name, "code") {
			return c.kids(n, false)
		}
		return "\n" + inner() + "\n"
	case "et_pb_heading", "vc_custom_heading":
		return headingHTML(firstAttr(a, "title_level"), firstAttr(a, "title", "text"), firstAttr(a, "title_link_url"))
	case "et_pb_image", "et_pb_fullwidth_image":
		return imgHTML(a["src"], firstAttr(a, "alt", "title_text"), a["url"])
	case "vc_single_image":
		if c.src.Image != nil {
			src, alt := c.src.Image(ParseID(a["image"]))
			return imgHTML(src, alt, "")
		}
		return ""
	case "et_pb_button", "vc_btn":
		return buttonHTML(firstAttr(a, "button_text", "title"), vcLink(link))
	case "et_pb_blurb":
		return imgHTML(a["image"], firstAttr(a, "alt", "title"), a["url"]) + headingHTML(firstAttr(a, "header_level", "h4"), a["title"], a["url"]) + inner()
	case "et_pb_cta", "et_pb_promo", "et_pb_slide", "et_pb_fullwidth_header":
		image := firstAttr(a, "header_image_url", "image", "logo_image_url")
		body := imgHTML(image, firstAttr(a, "image_alt", "logo_alt_text"), "") +
			headingHTML(a["header_level"], firstAttr(a, "title", "heading"), "")
		if s := strings.TrimSpace(a["subhead"]); s != "" {
			body += "\n<p>" + s + "</p>\n"
		}
		body += inner() + buttonHTML(firstAttr(a, "button_text", "button_one_text"), firstAttr(a, "button_url", "button_one_url", "button_link")) +
			buttonHTML(a["button_two_text"], a["button_two_url"])
		return band(a["background_image"], body)
	case "et_pb_toggle", "et_pb_accordion_item", "vc_toggle", "vc_tta_section":
		open := ""
		if a["open"] == "on" || a["open"] == "true" {
			open = " open"
		}
		return "\n<details" + open + "><summary>" + esc(a["title"]) + "</summary>" + inner() + "</details>\n"
	case "et_pb_tab":
		return headingHTML("h3", a["title"], "") + inner()
	case "et_pb_testimonial":
		who := firstAttr(a, "author")
		if j := firstAttr(a, "job_title", "company_name"); j != "" && who != "" {
			who += ", " + j
		}
		out := "\n<blockquote>" + inner()
		if who != "" {
			out += "<p><strong>" + esc(who) + "</strong></p>"
		}
		return out + "</blockquote>\n"
	case "et_pb_team_member":
		out := imgHTML(firstAttr(a, "image_url"), a["name"], "") + headingHTML("h4", a["name"], "")
		if p := a["position"]; p != "" {
			out += "<p><em>" + esc(p) + "</em></p>"
		}
		return out + inner()
	case "et_pb_number_counter", "et_pb_circle_counter", "et_pb_counter":
		number := firstAttr(a, "number", "percent")
		if number == "" {
			return inner()
		}
		if a["percent_sign"] != "off" && !strings.HasSuffix(number, "%") {
			number += "%"
		}
		return "\n<p><strong>" + esc(number) + "</strong> " + esc(a["title"]) + "</p>\n" + inner()
	case "et_pb_pricing_table":
		return headingHTML("h3", a["title"], "") + "<p><strong>" + esc(a["currency"]+a["sum"]) + "</strong></p>" + inner() + buttonHTML(a["button_text"], a["button_url"])
	case "et_pb_divider", "vc_separator":
		if a["show_divider"] == "off" {
			return ""
		}
		return "\n<hr>\n"
	case "et_pb_video", "et_pb_video_slider_item":
		return videoHTML(a["src"])
	case "vc_video":
		return videoHTML(a["link"])
	case "et_pb_audio":
		return headingHTML("h4", a["title"], "") + audioHTML(a["audio"])
	case "et_pb_gallery":
		return c.gallery(a["gallery_ids"])
	case "vc_gallery", "vc_images_carousel":
		return c.gallery(a["images"])
	case "gallery":
		return c.gallery(a["ids"])
	case "caption", "wp_caption":
		body := strings.TrimSpace(c.kids(n, false))
		text := a["caption"]
		if i := strings.LastIndex(strings.ToLower(body), "<img"); i >= 0 && text == "" {
			if j := strings.IndexByte(body[i:], '>'); j >= 0 {
				end := i + j + 1
				if strings.HasPrefix(strings.ToLower(body[end:]), "</a>") {
					end += 4
				}
				body, text = body[:end], strings.TrimSpace(body[end:])
			}
		}
		if text != "" {
			text = "<figcaption>" + text + "</figcaption>"
		}
		return "\n\n<figure>" + body + text + "</figure>\n\n"
	case "embed":
		return videoHTML(stripTags(c.kids(n, false)))
	case "video":
		return videoHTML(firstAttr(a, "src", "mp4", "webm", "ogv", "m4v"))
	case "audio":
		return audioHTML(firstAttr(a, "src", "mp3", "ogg", "wav", "m4a"))
	case "et_pb_contact_form", "et_pb_signup", "et_pb_login", "et_pb_menu", "et_pb_fullwidth_menu", "et_pb_post_title", "et_pb_fullwidth_post_title",
		"et_pb_map", "et_pb_fullwidth_map", "et_pb_search", "et_pb_sidebar", "et_pb_countdown_timer", "et_pb_social_media_follow", "et_pb_comments":
		return "" // interactive modules, which cwmerch has its own version of
	}
	return inner()
}

func (c *converter) nodeOrText(n *scNode) string {
	if n.name == "" {
		return autop(n.text)
	}
	return c.node(n)
}

// vcLink reads WPBakery's "url:https%3A%2F%2F…|title:…".
func vcLink(v string) string {
	for _, part := range strings.Split(v, "|") {
		if u, ok := strings.CutPrefix(part, "url:"); ok {
			if d, err := url.QueryUnescape(u); err == nil {
				return d
			}
		}
	}
	return v
}

func audioHTML(src string) string {
	if src = safeURL(src); src == "" {
		return ""
	}
	return "\n<audio controls preload=\"none\" src=\"" + esc(src) + "\"></audio>\n"
}

// divi5HTML reads a Divi 5 module (block attributes, {"title":{"innerContent":
// {"desktop":{"value":…}}}}).
func divi5HTML(name, raw string) string {
	var attrs map[string]any
	if json.Unmarshal([]byte(raw), &attrs) != nil {
		return ""
	}
	get := func(part string) (string, map[string]any) {
		var v any = attrs[part]
		for _, k := range []string{"innerContent", "desktop", "value"} {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		switch x := v.(type) {
		case string:
			return x, nil
		case map[string]any:
			return "", x
		}
		return "", nil
	}
	str := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if s, _ := m[k].(string); s != "" {
				return s
			}
		}
		return ""
	}
	var b strings.Builder
	_, img := get("image")
	if img == nil {
		_, img = get("imageIcon")
	}
	b.WriteString(imgHTML(str(img, "src", "url"), str(img, "alt", "titleText"), str(img, "linkUrl")))
	title, tm := get("title")
	if title == "" {
		title = str(tm, "text")
	}
	content, _ := get("content")
	content = autop(content)
	if name == "toggle" || name == "accordion-item" {
		return b.String() + "\n<details><summary>" + esc(title) + "</summary>" + content + "</details>\n"
	}
	b.WriteString(headingHTML("h2", title, str(tm, "url")))
	b.WriteString(content)
	_, btn := get("button")
	b.WriteString(buttonHTML(str(btn, "text"), str(btn, "linkUrl")))
	return b.String()
}

var inlineTags = map[atom.Atom]bool{atom.A: true, atom.Abbr: true, atom.B: true, atom.Bdi: true, atom.Bdo: true, atom.Br: true, atom.Cite: true,
	atom.Code: true, atom.Del: true, atom.Em: true, atom.I: true, atom.Img: true, atom.Ins: true, atom.Kbd: true, atom.Mark: true, atom.Q: true,
	atom.S: true, atom.Small: true, atom.Span: true, atom.Strong: true, atom.Sub: true, atom.Sup: true, atom.Time: true, atom.U: true, atom.Font: true,
	atom.Strike: true, atom.Big: true, atom.Tt: true, atom.Var: true}

var textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\u00a0", "&nbsp;")

var blankLine = regexp.MustCompile(`\n[ \t]*\n\s*`)

// autop makes paragraphs of the text not yet in a block, like WordPress'
// wpautop: a blank line ends a paragraph, a line break is a <br>. Text
// already in blocks is answered as is.
func autop(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), &xhtml.Node{Type: xhtml.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return s
	}
	var out, run strings.Builder
	loose := false
	flush := func() {
		t := run.String()
		run.Reset()
		for _, part := range strings.Split(t, "\x00") {
			part = strings.Trim(part, " \t\n")
			if part == "" {
				continue
			}
			loose = true
			part = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(part, "<br/>\n", "<br>"), "<br/>", "<br>"), "\n", "<br>\n")
			out.WriteString("<p>" + part + "</p>\n")
		}
	}
	for _, n := range nodes {
		switch {
		case n.Type == xhtml.TextNode:
			run.WriteString(blankLine.ReplaceAllString(textEscaper.Replace(n.Data), "\x00"))
		case n.Type == xhtml.ElementNode && inlineTags[n.DataAtom]:
			_ = xhtml.Render(&run, n)
		default:
			flush()
			_ = xhtml.Render(&out, n)
			out.WriteString("\n")
		}
	}
	flush()
	if !loose {
		return s
	}
	return strings.TrimRight(out.String(), "\n")
}

package woo

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"image"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "image/gif"  // DecodeConfig of an uploaded GIF
	_ "image/jpeg" // ... JPEG
	_ "image/png"  // ... PNG

	_ "golang.org/x/image/webp" // ... WebP

	"cwmerch-api/internal/db"
	"cwmerch-api/internal/php"
)

// The media library (since 1.4.154): the shop's images are WordPress' own
// attachments (shared with a WordPress still running on the database), listed
// with their file, type, dimensions, weight and date, searched, filtered by
// month, type and folder, sorted; each one tells where it is shown, and one
// nothing shows can be deleted. Folders are the terms of a taxonomy of their
// own (cwmerch_media_folder): no table is added to WordPress' schema.

// TaxMediaFolder is the media library's folders.
const TaxMediaFolder = "cwmerch_media_folder"

// metaFolderHidden is the term meta ("1") of a folder whose images are left
// out of the general view (since 1.7.1; a folder without it shows them).
const metaFolderHidden = "cwmerch_folder_hidden"

// MediaItem is an image of the media library.
type MediaItem struct {
	Image
	File    string    `json:"file"` // its file name
	Mime    string    `json:"mime"`
	Width   int       `json:"width,omitempty"`
	Height  int       `json:"height,omitempty"`
	Size    int64     `json:"size,omitempty"` // bytes (0: unknown)
	Date    time.Time `json:"date"`
	Folders []uint64  `json:"folders"`
	// Model: a 3D model (.glb, since 1.4.158), Poster its preview image.
	Model  bool   `json:"model,omitempty"`
	Poster string `json:"poster,omitempty"`
}

// MediaUse is a place an image is shown.
type MediaUse struct {
	Kind  string `json:"kind"` // product, page, post, category, tag, appearance, settings, wordpress
	ID    uint64 `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
	Role  string `json:"role,omitempty"` // featured, gallery, content, thumbnail, logo, icon
}

// MediaDetail is an image with the places it is shown.
type MediaDetail struct {
	MediaItem
	Usage []MediaUse `json:"usage"`
}

// MediaQuery filters the media library.
type MediaQuery struct {
	Search string
	Month  string // YYYY-MM
	From   string // YYYY-MM-DD: added on or after that day (since 1.4.158)
	To     string // YYYY-MM-DD: added on or before that day
	Type   string // jpeg, png, gif, webp, svg, avif, ico
	Folder string // a folder's id, "none" (in no folder), "" (all but the hidden folders'), "all" (theirs too)
	Models bool   // the 3D models too (the media library; not the image pickers)
	Sort   string // newest (default), oldest, name, name-desc
	Page   int
	Per    int
}

var monthRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// mediaTypes are the type filter's values.
var mediaTypes = map[string][]string{
	"jpeg": {"image/jpeg", "image/jpg", "image/pjpeg"}, "png": {"image/png"}, "gif": {"image/gif"}, "webp": {"image/webp"},
	"svg": {"image/svg+xml"}, "avif": {"image/avif"}, "ico": {"image/x-icon", "image/vnd.microsoft.icon"},
	"glb": {ModelContentType},
}

// mediaKinds is what a media list holds: images, and the 3D models too.
func mediaKinds(models bool) string {
	if models {
		return `(p.post_mime_type LIKE 'image/%' OR p.post_mime_type = '` + ModelContentType + `')`
	}
	return `p.post_mime_type LIKE 'image/%'`
}

// mediaTypeName is a MIME type's filter value.
func mediaTypeName(mime string) string {
	for name, types := range mediaTypes {
		for _, t := range types {
			if t == mime {
				return name
			}
		}
	}
	return strings.TrimPrefix(mime, "image/")
}

func (s *Store) mediaWhere(q MediaQuery) (string, []any, error) {
	where := `p.post_type = 'attachment' AND ` + mediaKinds(q.Models || q.Type == "glb")
	args := []any{}
	if v := strings.TrimSpace(q.Search); v != "" {
		like := "%" + likeEscape(v) + "%"
		where += ` AND (p.post_title LIKE ? OR p.post_name LIKE ? OR EXISTS (SELECT 1 FROM ` + s.T("postmeta") + ` sm WHERE sm.post_id = p.ID
			AND sm.meta_key IN ('_wp_attached_file', '_wp_attachment_image_alt') AND sm.meta_value LIKE ?))`
		args = append(args, like, like, like)
	}
	if q.Month != "" {
		if !monthRe.MatchString(q.Month) {
			return "", nil, refuse(http.StatusBadRequest, "errors.invalidMonth", "month must be YYYY-MM")
		}
		start, _ := time.Parse("2006-01", q.Month)
		where += ` AND p.post_date >= ? AND p.post_date < ?`
		args = append(args, start.Format("2006-01-02 15:04:05"), start.AddDate(0, 1, 0).Format("2006-01-02 15:04:05"))
	}
	for i, v := range []string{strings.TrimSpace(q.From), strings.TrimSpace(q.To)} {
		if v == "" {
			continue
		}
		day, err := time.Parse("2006-01-02", v)
		if err != nil {
			return "", nil, refuse(http.StatusBadRequest, "errors.invalidDate", "dates must be YYYY-MM-DD")
		}
		if i == 0 {
			where += ` AND p.post_date >= ?`
		} else {
			where += ` AND p.post_date < ?`
			day = day.AddDate(0, 0, 1)
		}
		args = append(args, day.Format("2006-01-02 15:04:05"))
	}
	if q.Type != "" {
		types, ok := mediaTypes[q.Type]
		if !ok {
			return "", nil, refuse(http.StatusBadRequest, "errors.invalidMediaType", "Unknown image type")
		}
		where += ` AND p.post_mime_type IN (?` + strings.Repeat(", ?", len(types)-1) + `)`
		for _, t := range types {
			args = append(args, t)
		}
	}
	inFolder := `SELECT 1 FROM ` + s.T("term_relationships") + ` fr JOIN ` + s.T("term_taxonomy") + ` ft ON ft.term_taxonomy_id = fr.term_taxonomy_id
		WHERE fr.object_id = p.ID AND ft.taxonomy = '` + TaxMediaFolder + `'`
	switch q.Folder {
	case "all":
	case "":
		where += ` AND NOT EXISTS (SELECT 1 FROM ` + s.T("term_relationships") + ` hr JOIN ` + s.T("term_taxonomy") + ` ht ON ht.term_taxonomy_id = hr.term_taxonomy_id
			JOIN ` + s.T("termmeta") + ` hm ON hm.term_id = ht.term_id AND hm.meta_key = '` + metaFolderHidden + `' AND hm.meta_value = '1'
			WHERE hr.object_id = p.ID AND ht.taxonomy = '` + TaxMediaFolder + `')`
	case "none":
		where += ` AND NOT EXISTS (` + inFolder + `)`
	default:
		id := ParseID(q.Folder)
		if id == 0 {
			return "", nil, refuse(http.StatusBadRequest, "errors.invalidFolder", "Unknown folder")
		}
		where += ` AND EXISTS (` + inFolder + ` AND ft.term_id = ?)`
		args = append(args, id)
	}
	return where, args, nil
}

// MediaSearch pages through the media library.
func (s *Store) MediaSearch(ctx context.Context, q MediaQuery) (Paged[MediaItem], error) {
	if q.Models || q.Type == "glb" {
		s.syncModelAttachments(ctx)
	}
	page, per, offset := Page(q.Page, q.Per)
	where, args, err := s.mediaWhere(q)
	if err != nil {
		return Paged[MediaItem]{}, err
	}
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("posts")+` p WHERE `+where, args...).Scan(&total); err != nil {
		return Paged[MediaItem]{}, err
	}
	order := map[string]string{
		"oldest": "p.post_date_gmt ASC, p.ID ASC", "name": "p.post_title ASC, p.ID ASC", "name-desc": "p.post_title DESC, p.ID DESC",
	}[q.Sort]
	if order == "" {
		order = "p.post_date_gmt DESC, p.ID DESC"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT p.ID FROM `+s.T("posts")+` p WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, per, offset)...)
	if err != nil {
		return Paged[MediaItem]{}, err
	}
	ids := []uint64{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return Paged[MediaItem]{}, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	items, err := s.mediaItems(ctx, ids)
	if err != nil {
		return Paged[MediaItem]{}, err
	}
	return NewPaged(items, total, page, per), nil
}

// mediaItems loads images in the given order.
func (s *Store) mediaItems(ctx context.Context, ids []uint64) ([]MediaItem, error) {
	out := []MediaItem{}
	if len(ids) == 0 {
		return out, nil
	}
	imgs, err := s.images(ctx, ids)
	if err != nil {
		return nil, err
	}
	type row struct {
		mime string
		date time.Time
	}
	rowsBy := map[uint64]row{}
	rows, err := s.DB.QueryContext(ctx, `SELECT ID, post_mime_type, post_date_gmt, post_date FROM `+s.T("posts")+` WHERE ID IN (`+inList(ids)+`)`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uint64
		var mime string
		var gmt, local sql.NullTime
		if err := rows.Scan(&id, &mime, &gmt, &local); err != nil {
			rows.Close()
			return nil, err
		}
		d := gmt.Time
		if !gmt.Valid || d.Year() < 1971 {
			d = local.Time
		}
		rowsBy[id] = row{mime, d.UTC()}
	}
	rows.Close()
	metas, err := s.postMetas(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	folders, err := s.mediaFoldersOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	modelFiles := map[uint64]uint64{}
	for _, id := range ids {
		if rowsBy[id].mime == ModelContentType {
			if f := storedFileID(metas[id]["_wp_attached_file"]); f != 0 {
				modelFiles[id] = f
			}
		}
	}
	posters, err := s.modelPosters(ctx, modelFiles)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		img, ok := imgs[id]
		if !ok {
			continue
		}
		m := metas[id]
		it := MediaItem{Image: img, Mime: rowsBy[id].mime, Date: rowsBy[id].date, Folders: folders[id]}
		if it.Mime == ModelContentType {
			it.Model, it.Poster = true, posters[id]
		}
		if it.Folders == nil {
			it.Folders = []uint64{}
		}
		file := m["_wp_attached_file"]
		it.File = path.Base(strings.SplitN(file, "?", 2)[0])
		if strings.Contains(file, "/v1/files/") {
			it.File = mediaFileName(file)
		}
		meta := php.UnmarshalArray(m["_wp_attachment_metadata"])
		it.Width, _ = strconv.Atoi(meta.String("width"))
		it.Height, _ = strconv.Atoi(meta.String("height"))
		it.Size, _ = strconv.ParseInt(meta.String("filesize"), 10, 64)
		if it.Size == 0 && file != "" && !strings.Contains(file, "://") {
			if full, ok := s.MediaFile(file); ok {
				if st, err := os.Stat(full); err == nil {
					it.Size = st.Size()
				}
			}
		}
		out = append(out, it)
	}
	return out, nil
}

// mediaFileName is a stored file's name from its address (/v1/files/{id}/{name}).
func mediaFileName(u string) string {
	name := path.Base(strings.SplitN(u, "?", 2)[0])
	if un, err := url.PathUnescape(name); err == nil {
		return un
	}
	return name
}

// mediaFoldersOf are the folders of each image.
func (s *Store) mediaFoldersOf(ctx context.Context, ids []uint64) (map[uint64][]uint64, error) {
	out := map[uint64][]uint64{}
	rows, err := s.DB.QueryContext(ctx, `SELECT tr.object_id, tt.term_id FROM `+s.T("term_relationships")+` tr JOIN `+s.T("term_taxonomy")+
		` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id WHERE tt.taxonomy = ? AND tr.object_id IN (`+inList(ids)+`) ORDER BY tr.term_order`, TaxMediaFolder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var obj, term uint64
		if err := rows.Scan(&obj, &term); err != nil {
			return nil, err
		}
		out[obj] = append(out[obj], term)
	}
	return out, rows.Err()
}

// MediaFacet is a filter value with its number of images.
type MediaFacet struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// MediaFacets are the values of the media library's filters.
type MediaFacets struct {
	Total   int64        `json:"total"`
	Months  []MediaFacet `json:"months"`  // newest first
	Types   []MediaFacet `json:"types"`   // most used first
	Folders []MediaFacet `json:"folders"` // folder id → images; "none" for the images in no folder
}

// MediaLibraryFacets counts the images per month, type and folder.
func (s *Store) MediaLibraryFacets(ctx context.Context, models bool) (MediaFacets, error) {
	out := MediaFacets{Months: []MediaFacet{}, Types: []MediaFacet{}, Folders: []MediaFacet{}}
	if models {
		s.syncModelAttachments(ctx)
	}
	base := ` FROM ` + s.T("posts") + ` p WHERE p.post_type = 'attachment' AND ` + mediaKinds(models)
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+base).Scan(&out.Total); err != nil {
		return out, err
	}
	collect := func(query string, add func(v string, n int64)) error {
		rows, err := s.DB.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v sql.NullString
			var n int64
			if err := rows.Scan(&v, &n); err != nil {
				return err
			}
			add(v.String, n)
		}
		return rows.Err()
	}
	if err := collect(`SELECT DATE_FORMAT(p.post_date, '%Y-%m') m, COUNT(*)`+base+` GROUP BY m ORDER BY m DESC`, func(v string, n int64) {
		if monthRe.MatchString(v) {
			out.Months = append(out.Months, MediaFacet{v, n})
		}
	}); err != nil {
		return out, err
	}
	types := map[string]int64{}
	order := []string{}
	if err := collect(`SELECT p.post_mime_type, COUNT(*) n`+base+` GROUP BY p.post_mime_type ORDER BY n DESC`, func(v string, n int64) {
		name := mediaTypeName(v)
		if _, seen := types[name]; !seen {
			order = append(order, name)
		}
		types[name] += n
	}); err != nil {
		return out, err
	}
	for _, name := range order {
		out.Types = append(out.Types, MediaFacet{name, types[name]})
	}
	var inFolders int64
	if err := collect(`SELECT tt.term_id, COUNT(DISTINCT p.ID) FROM `+s.T("term_taxonomy")+` tt JOIN `+s.T("term_relationships")+
		` tr ON tr.term_taxonomy_id = tt.term_taxonomy_id JOIN `+s.T("posts")+` p ON p.ID = tr.object_id AND p.post_type = 'attachment'
		WHERE tt.taxonomy = '`+TaxMediaFolder+`' GROUP BY tt.term_id`, func(v string, n int64) {
		out.Folders = append(out.Folders, MediaFacet{v, n})
	}); err != nil {
		return out, err
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT p.ID)`+base+` AND EXISTS (SELECT 1 FROM `+s.T("term_relationships")+` tr JOIN `+
		s.T("term_taxonomy")+` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id WHERE tr.object_id = p.ID AND tt.taxonomy = '`+TaxMediaFolder+`')`).
		Scan(&inFolders); err != nil {
		return out, err
	}
	out.Folders = append(out.Folders, MediaFacet{"none", out.Total - inFolders})
	return out, nil
}

// MediaFolders lists the folders with their number of images (WordPress'
// count only counts published posts, an attachment is "inherit").
func (s *Store) MediaFolders(ctx context.Context) ([]Term, error) {
	terms, err := s.Terms(ctx, TaxMediaFolder)
	if err != nil {
		return nil, err
	}
	facets, err := s.MediaLibraryFacets(ctx, true)
	if err != nil {
		return nil, err
	}
	counts := map[string]int64{}
	for _, f := range facets.Folders {
		counts[f.Value] = f.Count
	}
	for i := range terms {
		terms[i].Count = counts[strconv.FormatUint(terms[i].ID, 10)]
	}
	return terms, nil
}

// MediaByID is one image.
func (s *Store) MediaByID(ctx context.Context, id uint64) (MediaItem, error) {
	items, err := s.mediaItems(ctx, []uint64{id})
	if err != nil {
		return MediaItem{}, err
	}
	if len(items) == 0 || !(strings.HasPrefix(items[0].Mime, "image/") || items[0].Model) {
		return MediaItem{}, ErrNotFound
	}
	return items[0], nil
}

// MediaDetails is an image with where it is shown.
func (s *Store) MediaDetails(ctx context.Context, id uint64) (MediaDetail, error) {
	it, err := s.MediaByID(ctx, id)
	if err != nil {
		return MediaDetail{}, err
	}
	usage, err := s.MediaUsage(ctx, s.DB, id)
	if err != nil {
		return MediaDetail{}, err
	}
	return MediaDetail{MediaItem: it, Usage: usage}, nil
}

// mediaUsageMax bounds the places listed.
const mediaUsageMax = 100

// MediaUsage lists where an image is shown: a product's, page's or post's
// featured image, a product's gallery, an image in a content (by attachment
// id or by address), a category's or tag's thumbnail, the appearance
// (cwmerch's settings), WordPress' site icon or theme logo.
func (s *Store) MediaUsage(ctx context.Context, q db.Querier, id uint64) ([]MediaUse, error) {
	out := []MediaUse{}
	seen := map[string]bool{}
	add := func(u MediaUse) {
		k := fmt.Sprintf("%s/%d/%s", u.Kind, u.ID, u.Role)
		if !seen[k] && len(out) < mediaUsageMax {
			seen[k] = true
			out = append(out, u)
		}
	}
	n := strconv.FormatUint(id, 10)
	m, err := s.postMeta(ctx, q, id)
	if err != nil {
		return nil, err
	}
	addr := mediaAddressLike(m["_wp_attached_file"])
	posts := func(query string, role string, args ...any) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var pid, parent uint64
			var typ, title string
			if err := rows.Scan(&pid, &typ, &title, &parent); err != nil {
				return err
			}
			kind := typ
			if typ == "product_variation" {
				kind, pid = "product", parent
				title = ""
			}
			switch kind {
			case "product", "page", "post":
			default:
				continue // revisions, menus, other plugins' posts
			}
			add(MediaUse{Kind: kind, ID: pid, Title: title, Role: role})
		}
		return rows.Err()
	}
	sel := `SELECT p.ID, p.post_type, p.post_title, p.post_parent FROM ` + s.T("posts") + ` p `
	live := ` AND p.post_status NOT IN ('trash', 'auto-draft', 'inherit')`
	if err := posts(sel+`JOIN `+s.T("postmeta")+` pm ON pm.post_id = p.ID WHERE pm.meta_key = '_thumbnail_id' AND pm.meta_value = ?`+live, "featured", n); err != nil {
		return nil, err
	}
	if err := posts(sel+`JOIN `+s.T("postmeta")+` pm ON pm.post_id = p.ID WHERE pm.meta_key = '_product_image_gallery'
		AND CONCAT(',', REPLACE(pm.meta_value, ' ', ''), ',') LIKE ?`+live, "gallery", "%,"+n+",%"); err != nil {
		return nil, err
	}
	contentArgs := []any{"%wp-image-" + n + "\"%", "%wp-image-" + n + " %", `%"id":` + n + ",%", `%"id":` + n + "}%"}
	contentWhere := `(p.post_content LIKE ? OR p.post_content LIKE ? OR p.post_content LIKE ? OR p.post_content LIKE ?`
	if addr != "" {
		contentWhere += ` OR p.post_content LIKE ? OR p.post_excerpt LIKE ?`
		contentArgs = append(contentArgs, addr, addr)
	}
	if err := posts(sel+`WHERE `+contentWhere+`)`+live, "content", contentArgs...); err != nil {
		return nil, err
	}
	// a product's 3D model (or the preview image of one)
	if f := storedFileID(m["_wp_attached_file"]); f != 0 {
		if err := posts(sel+`JOIN `+s.modelsTable()+` pm ON pm.product_id = p.ID WHERE (pm.media_id = ? OR pm.poster_id = ?)`+live, "model", f, f); err != nil {
			return nil, err
		}
	}
	// a category's or tag's thumbnail
	rows, err := q.QueryContext(ctx, `SELECT t.term_id, t.name, tt.taxonomy FROM `+s.T("termmeta")+` tm JOIN `+s.T("terms")+` t ON t.term_id = tm.term_id
		JOIN `+s.T("term_taxonomy")+` tt ON tt.term_id = t.term_id WHERE tm.meta_key = 'thumbnail_id' AND tm.meta_value = ?`, n)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tid uint64
		var name, tax string
		if err := rows.Scan(&tid, &name, &tax); err != nil {
			rows.Close()
			return nil, err
		}
		kind := "category"
		if tax == TaxTag || tax == TaxPostTag {
			kind = "tag"
		}
		add(MediaUse{Kind: kind, ID: tid, Title: name, Role: "thumbnail"})
	}
	rows.Close()
	// cwmerch's appearance and settings
	setArgs := []any{`%"id":` + n + ",%", `%"id":` + n + "}%"}
	setWhere := `CAST(data AS CHAR) LIKE ? OR CAST(data AS CHAR) LIKE ?`
	if addr != "" {
		setWhere += ` OR CAST(data AS CHAR) LIKE ?`
		setArgs = append(setArgs, addr)
	}
	rows, err = q.QueryContext(ctx, `SELECT name FROM `+s.T("cwmerch_settings")+` WHERE `+setWhere, setArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		kind := "settings"
		if name == "appearance" {
			kind = "appearance"
		}
		add(MediaUse{Kind: kind, Title: name})
	}
	rows.Close()
	// WordPress' site icon and the theme's logo
	if s.Option(ctx, "site_icon") == n {
		add(MediaUse{Kind: "wordpress", Role: "icon"})
	}
	var mods int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("options")+` WHERE option_name LIKE 'theme\_mods\_%' AND (option_value LIKE ? OR option_value LIKE ?)`,
		`%"custom_logo";i:`+n+";%", `%"custom_logo";s:%:"`+n+`";%`).Scan(&mods); err != nil {
		return nil, err
	}
	if mods > 0 {
		add(MediaUse{Kind: "wordpress", Role: "logo"})
	}
	return out, nil
}

// mediaAddressLike matches an image's address in a text: a stored file by
// its /v1/files/{id}/ path, a WordPress upload by its path without its
// extension (its resized copies, photo-300x200.jpg, show it too). "" when
// too short to be told apart.
func mediaAddressLike(file string) string {
	file = strings.SplitN(file, "?", 2)[0]
	if i := strings.Index(file, "/v1/files/"); i >= 0 {
		rest := file[i+len("/v1/files/"):]
		if j := strings.IndexByte(rest, '/'); j > 0 {
			return "%/v1/files/" + likeEscape(rest[:j]) + "/%"
		}
		return ""
	}
	if i := strings.Index(file, "/wp-content/uploads/"); i >= 0 {
		file = file[i+len("/wp-content/uploads/"):]
	}
	stem := strings.TrimSuffix(file, path.Ext(file))
	if len(path.Base(stem)) < 3 {
		return ""
	}
	return "%" + likeEscape(stem) + "%"
}

// MediaUpdate edits an image (nil: unchanged).
type MediaUpdate struct {
	Alt     *string   `json:"alt"`
	Title   *string   `json:"title"`
	Folders *[]uint64 `json:"folders"`
}

// UpdateMedia edits an image's alternative text, title and folders.
func (s *Store) UpdateMedia(ctx context.Context, id uint64, in MediaUpdate) (MediaItem, error) {
	if _, err := s.MediaByID(ctx, id); err != nil {
		return MediaItem{}, err
	}
	if in.Alt != nil {
		if _, err := s.SetImageAlts(ctx, []ImageAltUpdate{{ID: id, Alt: *in.Alt}}); err != nil {
			return MediaItem{}, err
		}
	}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return MediaItem{}, refuse(http.StatusBadRequest, "errors.nameRequired", "A name is required")
		}
		if len([]rune(title)) > 200 {
			return MediaItem{}, refuse(http.StatusBadRequest, "errors.nameTooLong", "200 characters at most")
		}
		t := now()
		if _, err := s.DB.ExecContext(ctx, `UPDATE `+s.T("posts")+` SET post_title = ?, post_modified = ?, post_modified_gmt = ? WHERE ID = ?`,
			title, s.localTime(ctx, t), t, id); err != nil {
			return MediaItem{}, err
		}
	}
	if in.Folders != nil {
		if err := s.setMediaFolders(ctx, []uint64{id}, *in.Folders, true); err != nil {
			return MediaItem{}, err
		}
	}
	return s.MediaByID(ctx, id)
}

// MediaMoveMax bounds the images moved at once.
const MediaMoveMax = 500

// FileMedia files images in a folder: replacing their folders (folder 0: in
// none), or adding it (add).
func (s *Store) FileMedia(ctx context.Context, ids []uint64, folder uint64, add bool) (int, error) {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	if len(ids) > MediaMoveMax {
		return 0, refuse(http.StatusBadRequest, "errors.tooManyImages", "500 images at most per call")
	}
	folders := []uint64{}
	if folder != 0 {
		folders = append(folders, folder)
	}
	return len(ids), s.setMediaFolders(ctx, ids, folders, !add)
}

func (s *Store) setMediaFolders(ctx context.Context, ids, folders []uint64, replace bool) error {
	folders = uniqueIDs(folders)
	tts, err := s.termTaxonomyIDs(ctx, s.DB, TaxMediaFolder, folders)
	if err != nil {
		return err
	}
	if len(tts) != len(folders) {
		return refuse(http.StatusBadRequest, "errors.invalidFolder", "Unknown folder")
	}
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("posts")+` WHERE post_type = 'attachment' AND ID IN (`+inList(ids)+`)`).Scan(&n); err != nil {
		return err
	}
	if n != len(ids) {
		return ErrNotFound
	}
	return s.DB.InTx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if replace {
				// a subquery, not MySQL's DELETE ... JOIN: PostgreSQL has none
				// (every move failed there with a 500)
				if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("term_relationships")+` WHERE object_id = ? AND term_taxonomy_id IN (SELECT term_taxonomy_id FROM `+
					s.T("term_taxonomy")+` WHERE taxonomy = ?)`, id, TaxMediaFolder); err != nil {
					return err
				}
			}
			for i, tt := range tts {
				if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO `+s.T("term_relationships")+` (object_id, term_taxonomy_id, term_order) VALUES (?, ?, ?)`,
					id, tt, i); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// DeleteMedia deletes an image nothing shows: its attachment post, and its
// stored file when cwmerch stores it (a WordPress upload's file stays on
// WordPress' disk, cwmerch never deletes under wp-content). 409 when it is
// shown somewhere (usage) or may be (an id in a plugin's data).
func (s *Store) DeleteMedia(ctx context.Context, id uint64) error {
	if _, err := s.MediaByID(ctx, id); err != nil {
		return err
	}
	var fileID uint64
	err := s.DB.InTx(ctx, func(tx *sql.Tx) error {
		var found uint64
		if err := tx.QueryRowContext(ctx, `SELECT ID FROM `+s.T("posts")+` WHERE ID = ? AND post_type = 'attachment' FOR UPDATE`, id).Scan(&found); err != nil {
			if err == sql.ErrNoRows {
				return ErrNotFound
			}
			return err
		}
		usage, err := s.MediaUsage(ctx, tx, id)
		if err != nil {
			return err
		}
		used := len(usage) > 0
		if !used {
			if used, err = s.attachmentInUse(ctx, tx, id); err != nil {
				return err
			}
		}
		if used {
			return refuse(http.StatusConflict, "errors.mediaInUse", "This image is still shown: remove it from where it is shown first")
		}
		m, err := s.postMeta(ctx, tx, id)
		if err != nil {
			return err
		}
		fileID = storedFileID(m["_wp_attached_file"])
		return s.deletePostHard(ctx, tx, id)
	})
	if err != nil {
		return err
	}
	if fileID != 0 {
		s.cleanFiles(ctx, fileID) // unless another attachment or a text still shows it
	}
	return nil
}

var storedFileRe = regexp.MustCompile(`/v1/files/(\d+)/`)

// storedFileID is the stored file of an address (/v1/files/{id}/...), 0 for
// another one.
func storedFileID(u string) uint64 {
	if m := storedFileRe.FindStringSubmatch(u); m != nil {
		id, _ := strconv.ParseUint(m[1], 10, 64)
		return id
	}
	return 0
}

// imageSize reads an image's dimensions (0, 0 when its format is not read).
func imageSize(data []byte) (int, int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// modelPosters are the preview images of 3D models (attachment → stored
// file): the poster of a product showing the file.
func (s *Store) modelPosters(ctx context.Context, files map[uint64]uint64) (map[uint64]string, error) {
	out := map[uint64]string{}
	if len(files) == 0 {
		return out, nil
	}
	ids := []uint64{}
	for _, f := range files {
		ids = append(ids, f)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT pm.media_id, pp.id, pp.filename FROM `+s.modelsTable()+` pm
		JOIN `+s.T("cwmerch_media")+` pp ON pp.id = pm.poster_id WHERE pm.media_id IN (`+inList(ids)+`) ORDER BY pm.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byFile := map[uint64]string{}
	for rows.Next() {
		var media, poster uint64
		var name string
		if err := rows.Scan(&media, &poster, &name); err != nil {
			return nil, err
		}
		if _, ok := byFile[media]; !ok {
			byFile[media] = DBMediaURL(s.APIBase, poster, name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for att, f := range files {
		if src, ok := byFile[f]; ok {
			out[att] = src
		}
	}
	return out, nil
}

// ensureModelAttachment lists a 3D model's file in the media library (a
// WordPress attachment of type model/gltf-binary), once.
func (s *Store) ensureModelAttachment(ctx context.Context, mediaID uint64, filename string, size int64, by uint64) error {
	if s.APIBase == "" {
		return nil
	}
	atts, err := s.fileAttachments(ctx, s.DB, mediaID)
	if err != nil || len(atts) > 0 {
		return err
	}
	_, err = s.insertAttachment(ctx, DBMediaURL(s.APIBase, mediaID, filename), strings.TrimSuffix(filename, ".glb"), ModelContentType, size, by, nil)
	return err
}

// syncModelAttachments lists the 3D models stored before 1.4.158 in the
// media library (once per process; the new ones are listed when added).
func (s *Store) syncModelAttachments(ctx context.Context) {
	s.modelSync.Do(func() {
		rows, err := s.DB.QueryContext(ctx, `SELECT m.id, m.filename, m.size, COALESCE(MIN(pm.created_by), 0) FROM `+s.modelsTable()+` pm
			JOIN `+s.T("cwmerch_media")+` m ON m.id = pm.media_id GROUP BY m.id, m.filename, m.size`)
		if err != nil {
			slog.WarnContext(ctx, "3D models: media library sync failed", "error", err)
			return
		}
		type file struct {
			id, by uint64
			name   string
			size   int64
		}
		files := []file{}
		for rows.Next() {
			var f file
			if rows.Scan(&f.id, &f.name, &f.size, &f.by) == nil {
				files = append(files, f)
			}
		}
		rows.Close()
		for _, f := range files {
			if err := s.ensureModelAttachment(ctx, f.id, f.name, f.size, f.by); err != nil {
				slog.WarnContext(ctx, "3D model left out of the media library", "media", f.id, "error", err)
			}
		}
	})
}

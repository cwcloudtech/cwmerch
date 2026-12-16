package woo

import (
	"context"
	"database/sql"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"cwmerch-api/internal/php"
)

// images loads attachment posts as Images.
func (s *Store) images(ctx context.Context, ids []uint64) (map[uint64]Image, error) {
	out := map[uint64]Image{}
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT ID, post_title, guid FROM `+s.T("posts")+
		` WHERE ID IN (`+inList(ids)+`) AND post_type = 'attachment'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var img Image
		var guid sql.NullString
		if err := rows.Scan(&img.ID, &img.Name, &guid); err != nil {
			rows.Close()
			return nil, err
		}
		img.Src = guid.String
		out[img.ID] = img
	}
	rows.Close()
	metas, err := s.postMetas(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	for id, img := range out {
		m := metas[id]
		if file := m["_wp_attached_file"]; file != "" {
			img.Src = s.uploadURL(file)
		}
		img.Alt = m["_wp_attachment_image_alt"]
		out[id] = img
	}
	srcs := make([]string, 0, len(out))
	for _, img := range out {
		srcs = append(srcs, img.Src)
	}
	if copies := s.DBCopies(ctx, srcs); len(copies) > 0 {
		for id, img := range out {
			if c, ok := copies[img.Src]; ok {
				img.Src = c
				out[id] = img
			}
		}
	}
	return out, nil
}

// uploadURL is the public URL of a file relative to wp-content/uploads.
func (s *Store) uploadURL(rel string) string {
	if strings.HasPrefix(rel, "http://") || strings.HasPrefix(rel, "https://") {
		return rel
	}
	rel = strings.TrimLeft(rel, "/")
	// A shared uploads folder serves only what it has: cwmerch keeps nothing
	// on disk, the rest is still online on the former WordPress.
	if s.UploadsURL != "" && (s.UploadsDir == "" || s.localUpload(rel)) {
		return s.UploadsURL + "/" + rel
	}
	if wp := s.WordPressBase(context.Background()); wp != "" {
		return wp + "/wp-content/uploads/" + rel
	}
	if s.UploadsURL != "" {
		return s.UploadsURL + "/" + rel
	}
	return s.SiteURL + "/wp-content/uploads/" + rel
}

// MediaList pages through image attachments, newest first.
func (s *Store) MediaList(ctx context.Context, page, perPage int) (Paged[Image], error) {
	page, perPage, offset := Page(page, perPage)
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("posts")+` WHERE post_type = 'attachment' AND post_mime_type LIKE 'image/%'`).Scan(&total); err != nil {
		return Paged[Image]{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT ID FROM `+s.T("posts")+` WHERE post_type = 'attachment' AND post_mime_type LIKE 'image/%'
		ORDER BY post_date_gmt DESC, ID DESC LIMIT ? OFFSET ?`, perPage, offset)
	if err != nil {
		return Paged[Image]{}, err
	}
	ids := []uint64{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return Paged[Image]{}, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	imgs, err := s.images(ctx, ids)
	if err != nil {
		return Paged[Image]{}, err
	}
	items := []Image{}
	for _, id := range ids {
		items = append(items, imgs[id])
	}
	return NewPaged(items, total, page, perPage), nil
}

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "image/svg+xml": ".svg", "image/avif": ".avif",
	// favicons (a PrestaShop or WordPress favicon.ico)
	"image/x-icon": ".ico", "image/vnd.microsoft.icon": ".ico",
}

// UploadMedia stores an uploaded image in the database (cwmerch_media, served
// at /v1/files/{id}/{name}: nothing is written to a filesystem) and creates its
// attachment post, whose file is that address, so WooCommerce and WordPress
// see it as any other attachment.
func (s *Store) UploadMedia(ctx context.Context, filename, contentType string, r io.Reader, authorID uint64, maxBytes int64) (Image, error) {
	return s.UploadMediaIn(ctx, filename, contentType, r, authorID, maxBytes, 0)
}

// UploadMediaIn is UploadMedia filing the image in a media library folder
// (0: none); its dimensions are recorded (WordPress' attachment metadata).
func (s *Store) UploadMediaIn(ctx context.Context, filename, contentType string, r io.Reader, authorID uint64, maxBytes int64, folder uint64) (Image, error) {
	if s.APIBase == "" {
		return Image{}, refuse(503, "errors.uploadsNotConfigured", "The API's public URL (CWMERCH_API_URL) is not configured")
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return Image{}, err
	}
	if int64(len(data)) > maxBytes {
		return Image{}, refuse(400, "errors.imageTooLarge", "Image is too large")
	}
	ctype := imageType(contentType, data)
	ext, ok := allowedImageTypes[ctype]
	if !ok {
		if byExt := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename))); byExt == "image/svg+xml" && ctype == "image/svg+xml" {
			ext = ".svg"
		} else {
			return Image{}, refuse(400, "errors.unsupportedImage", "Only JPEG, PNG, GIF, WebP, AVIF and SVG images are accepted")
		}
	}
	base := Slugify(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	if base == "" {
		base = "image"
	}
	if folder != 0 {
		if tts, err := s.termTaxonomyIDs(ctx, s.DB, TaxMediaFolder, []uint64{folder}); err != nil {
			return Image{}, err
		} else if len(tts) == 0 {
			return Image{}, refuse(400, "errors.invalidFolder", "Unknown folder")
		}
	}
	name, ctype, data := webpAsPNG(base+ext, ctype, data)
	mediaID, err := s.SaveDBMedia(ctx, name, ctype, "", data, authorID)
	if err != nil {
		return Image{}, err
	}
	url := DBMediaURL(s.APIBase, mediaID, name)
	id, err := s.insertAttachment(ctx, url, base, ctype, int64(len(data)), authorID, data)
	if err != nil {
		return Image{}, err
	}
	if folder != 0 {
		if err := s.setMediaFolders(ctx, []uint64{id}, []uint64{folder}, true); err != nil {
			return Image{}, err
		}
	}
	return Image{ID: id, Src: url, Name: base}, nil
}

// insertAttachment creates the attachment post of a database file (its
// address is the attached file), as WordPress would for an upload.
func (s *Store) insertAttachment(ctx context.Context, url, base, ctype string, size int64, authorID uint64, data []byte) (uint64, error) {
	t := now()
	local := s.localTime(ctx, t)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO `+s.T("posts")+` (post_author, post_date, post_date_gmt, post_content, post_title, post_excerpt,
		post_status, comment_status, ping_status, post_name, to_ping, pinged, post_modified, post_modified_gmt, post_content_filtered,
		post_parent, guid, menu_order, post_type, post_mime_type, comment_count)
		VALUES (?, ?, ?, '', ?, '', 'inherit', 'open', 'closed', ?, '', '', ?, ?, '', 0, ?, 0, 'attachment', ?, 0)`,
		authorID, local, t, base, Slugify(base), local, t, url, ctype)
	if err != nil {
		return 0, err
	}
	id64, _ := res.LastInsertId()
	id := uint64(id64)
	meta := php.NewArray()
	if w, h := imageSize(data); w > 0 && h > 0 {
		meta.Set("width", w).Set("height", h)
	}
	meta.Set("file", url).Set("filesize", size).Set("sizes", php.NewArray()).Set("image_meta", php.NewArray())
	if err := s.setPostMetas(ctx, s.DB, id, map[string]string{"_wp_attached_file": url, "_wp_attachment_metadata": php.Marshal(meta)}); err != nil {
		return 0, err
	}
	return id, nil
}

// MediaFile resolves a path under the uploads folder (for GET /v1/media/*),
// refusing anything that escapes it.
func (s *Store) MediaFile(rel string) (string, bool) {
	if s.UploadsDir == "" {
		return "", false
	}
	clean := filepath.Clean("/" + rel)
	full := filepath.Join(s.UploadsDir, clean)
	if !strings.HasPrefix(full, filepath.Clean(s.UploadsDir)+string(os.PathSeparator)) {
		return "", false
	}
	if st, err := os.Stat(full); err != nil || st.IsDir() {
		return "", false
	}
	return full, true
}

// MediaBytes reads an attachment's PNG file (database first, else the
// uploads folder of a WordPress running alongside).
func (s *Store) MediaBytes(id uint64) ([]byte, bool) {
	m, err := s.postMeta(context.Background(), s.DB, id)
	if err != nil {
		return nil, false
	}
	if raw, ok := s.DBMediaPNG(context.Background(), m["_wp_attached_file"]); ok {
		return raw, true
	}
	path, ok := s.MediaFile(m["_wp_attached_file"])
	if !ok || !strings.HasSuffix(strings.ToLower(path), ".png") {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	return raw, err == nil
}

package woo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// Images kept in the database (cwmerch_media), served by the API at
// /v1/files/{id}/{name}: what the appearance's external images (logo, favicon,
// banner slides, typically on the former WordPress) are re-imported into.

// DBMedia is a stored file.
type DBMedia struct {
	ID          uint64
	Filename    string
	ContentType string
	Data        []byte
	CreatedAt   time.Time
}

// SaveDBMedia stores a file (the same bytes are stored once, in the database
// or on S3 per the media storage) and answers its id.
func (s *Store) SaveDBMedia(ctx context.Context, filename, contentType, sourceURL string, data []byte, by uint64) (uint64, error) {
	hash := hashOf(data)
	var id uint64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+s.T("cwmerch_media")+` WHERE sha256 = ?`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		nid, ierr := s.storeBytes(ctx, filename, contentType, hash, data, by)
		if ierr != nil {
			// Stored meanwhile by another request: use that one.
			if s.DB.QueryRowContext(ctx, `SELECT id FROM `+s.T("cwmerch_media")+` WHERE sha256 = ?`, hash).Scan(&id) != nil {
				return 0, ierr
			}
		} else {
			id = nid
		}
	} else if err != nil {
		return 0, err
	}
	if sourceURL = strings.TrimSpace(sourceURL); sourceURL != "" {
		key := sourceKey(sourceURL)
		var exists int
		if s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media_sources")+` WHERE source_key = ?`, key).Scan(&exists) == nil && exists == 0 {
			_, _ = s.DB.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_media_sources")+` (source_key, source_url, media_id) VALUES (?, ?, ?)`, key, sourceURL, id)
		}
	}
	return id, nil
}

// sourceKey identifies an address: a WordPress upload by its path under
// wp-content/uploads (whatever the host, and whether it is served by WordPress
// or by cwmerch's /v1/media/, so the copy is still found once the WordPress
// site is gone or moved), anything else by its full address.
func sourceKey(u string) string {
	u = strings.TrimSpace(u)
	if rel, ok := UploadRel(u); ok {
		u = "wp-upload:" + rel
	}
	sum := sha256.Sum256([]byte(u))
	return hex.EncodeToString(sum[:])
}

// SourceKey is sourceKey for the handlers: two addresses of the same source
// (a WordPress upload on any host) have the same key.
func SourceKey(u string) string { return sourceKey(u) }

// DBCopies answers, for the addresses that have a copy in the database, the
// copy's URL: a copy always wins over the address it was imported from.
func (s *Store) DBCopies(ctx context.Context, urls []string) map[string]string {
	out := map[string]string{}
	keys := map[string][]string{}
	args := []any{}
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" || !isExternal(u, s.APIBase) {
			continue
		}
		k := sourceKey(u)
		if _, seen := keys[k]; !seen {
			args = append(args, k)
		}
		keys[k] = append(keys[k], u)
	}
	if len(args) == 0 || s.APIBase == "" {
		return out
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, m.filename, src.source_key FROM `+s.T("cwmerch_media_sources")+` src
		JOIN `+s.T("cwmerch_media")+` m ON m.id = src.media_id WHERE src.source_key IN (`+placeholders(len(args))+`)`, args...)
	if err != nil {
		return out // the table may not exist yet (migration pending)
	}
	defer rows.Close()
	for rows.Next() {
		var id uint64
		var name, k string
		if rows.Scan(&id, &name, &k) == nil {
			for _, u := range keys[k] {
				out[u] = DBMediaURL(s.APIBase, id, name)
			}
		}
	}
	return out
}

// withDBCopies points the appearance's images at their database copies.
func (s *Store) withDBCopies(ctx context.Context, a *Appearance) {
	urls := []string{a.Favicon}
	if a.Background != nil {
		urls = append(urls, a.Background.Src)
	}
	if a.Logo != nil {
		urls = append(urls, a.Logo.Src)
	}
	for _, sl := range a.Banner.Slides {
		urls = append(urls, sl.Image, sl.MobileImage)
	}
	copies := s.DBCopies(ctx, urls)
	if len(copies) == 0 {
		return
	}
	swap := func(p *string) {
		if c, ok := copies[strings.TrimSpace(*p)]; ok {
			*p = c
		}
	}
	swap(&a.Favicon)
	if a.Background != nil {
		b := *a.Background
		swap(&b.Src)
		a.Background = &b
	}
	if a.Logo != nil {
		l := *a.Logo
		swap(&l.Src)
		a.Logo = &l
	}
	slides := append([]Slide(nil), a.Banner.Slides...)
	for i := range slides {
		swap(&slides[i].Image)
		swap(&slides[i].MobileImage)
	}
	a.Banner.Slides = slides
}

// DBMedia reads a stored file.
func (s *Store) DBMedia(ctx context.Context, id uint64) (DBMedia, error) {
	m := DBMedia{ID: id}
	err := s.DB.QueryRowContext(ctx, `SELECT filename, content_type, data, created_at FROM `+s.T("cwmerch_media")+` WHERE id = ?`, id).
		Scan(&m.Filename, &m.ContentType, &m.Data, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DBMedia{}, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	return m, s.loadBytes(ctx, &m)
}

// DBMediaURL is a stored file's public URL.
func DBMediaURL(apiBase string, id uint64, filename string) string {
	return strings.TrimRight(apiBase, "/") + "/v1/files/" + strconv.FormatUint(id, 10) + "/" + url.PathEscape(filename)
}

// ------------------------------------------------------------------ import

// ExternalImage is an appearance image served from elsewhere.
type ExternalImage struct {
	Field string `json:"field"` // logo, favicon, banner.slides.N.image, banner.slides.N.mobileImage
	URL   string `json:"url"`
	// Detected: the logo comes from WordPress (not saved in cwmerch's settings).
	Detected bool `json:"detected,omitempty"`
}

// ImportResult is one image's import.
type ImportResult struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to,omitempty"`
	Error string `json:"error,omitempty"`
}

// IsExternalURL tells whether src is served from elsewhere (not one of
// cwmerch's database files).
func IsExternalURL(src, apiBase string) bool { return isExternal(src, apiBase) }

// isExternal: an absolute http(s) address that isn't one of cwmerch's own
// stored files.
func isExternal(src, apiBase string) bool {
	src = strings.TrimSpace(src)
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		return false
	}
	return !strings.HasPrefix(src, strings.TrimRight(apiBase, "/")+"/v1/files/")
}

// ExternalAppearanceImages lists the appearance's images served from
// elsewhere (the effective logo included, even when only detected).
func (s *Store) ExternalAppearanceImages(ctx context.Context, apiBase string) ([]ExternalImage, error) {
	a, _, err := s.storedAppearance(ctx)
	if err != nil {
		return nil, err
	}
	all := s.externalImages(ctx, a, apiBase)
	copies := s.DBCopies(ctx, func() []string {
		u := []string{}
		for _, e := range all {
			u = append(u, e.URL)
		}
		return u
	}())
	out := []ExternalImage{}
	for _, e := range all {
		if _, copied := copies[e.URL]; !copied {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Store) externalImages(ctx context.Context, a Appearance, apiBase string) []ExternalImage {
	out := []ExternalImage{}
	if a.Logo != nil && strings.TrimSpace(a.Logo.Src) != "" {
		if isExternal(a.Logo.Src, apiBase) {
			out = append(out, ExternalImage{Field: "logo", URL: a.Logo.Src})
		}
	} else if look := s.DetectedLook(ctx); look.Logo != nil && isExternal(look.Logo.Src, apiBase) {
		out = append(out, ExternalImage{Field: "logo", URL: look.Logo.Src, Detected: true})
	}
	look := s.DetectedLook(ctx)
	if strings.TrimSpace(a.Favicon) != "" {
		if isExternal(a.Favicon, apiBase) {
			out = append(out, ExternalImage{Field: "favicon", URL: a.Favicon})
		}
	} else if isExternal(look.Favicon, apiBase) {
		out = append(out, ExternalImage{Field: "favicon", URL: look.Favicon, Detected: true})
	}
	if a.Background != nil && strings.TrimSpace(a.Background.Src) != "" {
		if isExternal(a.Background.Src, apiBase) {
			out = append(out, ExternalImage{Field: "background", URL: a.Background.Src})
		}
	} else if look.Background != nil && isExternal(look.Background.Src, apiBase) {
		out = append(out, ExternalImage{Field: "background", URL: look.Background.Src, Detected: true})
	}
	for i, sl := range a.Banner.Slides {
		if isExternal(sl.Image, apiBase) {
			out = append(out, ExternalImage{Field: fmt.Sprintf("banner.slides.%d.image", i), URL: sl.Image})
		}
		if isExternal(sl.MobileImage, apiBase) {
			out = append(out, ExternalImage{Field: fmt.Sprintf("banner.slides.%d.mobileImage", i), URL: sl.MobileImage})
		}
	}
	return out
}

// Importer downloads external images into the database.
type Importer struct {
	APIBase  string
	MaxBytes int64
	// MaxModelBytes is a 3D model's limit (0: MaxBytes).
	MaxModelBytes int64
	Client        *http.Client
	// WordPress, when set, is where WordPress uploads are downloaded from
	// (whatever host their address names): the former WordPress, still online.
	WordPress string
	// Local, when set, reads a file from the source's own database instead of
	// downloading it (another cwmerch shop: its /v1/files/... addresses and the
	// addresses it had copied): found, it is used as is, never downloaded.
	Local func(ctx context.Context, src string) (DBMedia, bool)
}

// local is the file read from the source's database, if any.
func (im Importer) local(ctx context.Context, src string) (DBMedia, bool) {
	if im.Local == nil {
		return DBMedia{}, false
	}
	m, ok := im.Local(ctx, strings.TrimSpace(src))
	return m, ok && len(m.Data) > 0
}

// fetch downloads src in memory (nothing is written to a filesystem).
func (im Importer) fetch(ctx context.Context, src string) (string, string, []byte, error) {
	if m, ok := im.local(ctx, src); ok {
		ctype := imageType(m.ContentType, m.Data)
		if _, ok := allowedImageTypes[ctype]; ok {
			return m.Filename, ctype, m.Data, nil
		}
	}
	src = WordPressSource(src, im.WordPress)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return "", "", nil, err
	}
	req.Header.Set("User-Agent", "cwmerch-image-import")
	req.Header.Set("Accept", "image/*")
	client := im.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", nil, fmt.Errorf("the address answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, im.MaxBytes+1))
	if err != nil {
		return "", "", nil, err
	}
	if int64(len(data)) > im.MaxBytes {
		return "", "", nil, fmt.Errorf("the image is larger than %d bytes", im.MaxBytes)
	}
	ctype := imageType(resp.Header.Get("Content-Type"), data)
	ext, ok := allowedImageTypes[ctype]
	if !ok {
		return "", "", nil, fmt.Errorf("not an image (%s)", ctype)
	}
	name := path.Base(resp.Request.URL.Path)
	base := Slugify(strings.TrimSuffix(name, path.Ext(name)))
	if base == "" || base == "." {
		base = "image"
	}
	name, ctype, data = webpAsPNG(base+ext, ctype, data)
	return name, ctype, data, nil
}

// imageType is the image's type: sniffed (the header can lie), SVG by content.
func imageType(header string, data []byte) string {
	sniffed := http.DetectContentType(data)
	if _, ok := allowedImageTypes[sniffed]; ok {
		return sniffed
	}
	head := bytes.ToLower(data[:min(len(data), 1024)])
	if bytes.Contains(head, []byte("<svg")) {
		return "image/svg+xml"
	}
	if strings.HasPrefix(strings.ToLower(header), "image/avif") || bytes.Contains(head, []byte("ftypavif")) {
		return "image/avif"
	}
	return strings.TrimSpace(strings.SplitN(sniffed, ";", 2)[0])
}

// ImportAppearanceImages re-imports the appearance's external images (all, or
// the listed fields) into the database and points the appearance at the copies.
// The detected logo is copied but not saved (the copy wins over its address).
func (s *Store) ImportAppearanceImages(ctx context.Context, im Importer, fields []string, by uint64) ([]ImportResult, error) {
	external, err := s.ExternalAppearanceImages(ctx, im.APIBase)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, f := range fields {
		want[f] = true
	}
	a, _, err := s.storedAppearance(ctx)
	if err != nil {
		return nil, err
	}
	results := []ImportResult{}
	changed := false
	cache := map[string]string{} // the same address used twice is fetched once
	for _, e := range external {
		if len(want) > 0 && !want[e.Field] {
			continue
		}
		r := ImportResult{Field: e.Field, From: e.URL}
		to, ok := cache[e.URL]
		if !ok {
			name, ctype, data, err := im.fetch(ctx, e.URL)
			if err == nil {
				var id uint64
				if id, err = s.SaveDBMedia(ctx, name, ctype, e.URL, data, by); err == nil {
					to = DBMediaURL(im.APIBase, id, name)
					cache[e.URL] = to
				}
			}
			if err != nil {
				r.Error = err.Error()
				results = append(results, r)
				continue
			}
		}
		r.To = to
		switch {
		case e.Detected:
			// A detected image (logo, favicon, background) isn't saved in
			// cwmerch's settings: its database copy wins over its address.
		case e.Field == "background":
			if a.Background != nil {
				a.Background.Src = to
			}
		case e.Field == "logo" && e.Detected:
			// The detected logo isn't saved in cwmerch's settings: its database
			// copy wins over its address wherever it is shown.
		case e.Field == "logo":
			if a.Logo == nil {
				a.Logo = &Image{}
			}
			a.Logo.Src, a.Logo.ID = to, 0
		case e.Field == "favicon":
			a.Favicon = to
		default:
			var i int
			var which string
			if _, err := fmt.Sscanf(e.Field, "banner.slides.%d.%s", &i, &which); err == nil && i >= 0 && i < len(a.Banner.Slides) {
				if which == "mobileImage" {
					a.Banner.Slides[i].MobileImage = to
				} else {
					a.Banner.Slides[i].Image = to
				}
			}
		}
		changed = true
		results = append(results, r)
	}
	if changed {
		a.UpdatedAt = time.Time{}
		if err := s.SaveSetting(ctx, "appearance", a, by); err != nil {
			return results, err
		}
	}
	return results, nil
}

// dbMediaID is the id of a /v1/files/{id}/... address of this API (0 if not one).
func (s *Store) dbMediaID(u string) uint64 {
	prefix := strings.TrimRight(s.APIBase, "/") + "/v1/files/"
	if s.APIBase == "" || !strings.HasPrefix(u, prefix) {
		return 0
	}
	rest := strings.TrimPrefix(u, prefix)
	if i := strings.IndexByte(rest, '/'); i > 0 {
		rest = rest[:i]
	}
	n, _ := strconv.ParseUint(rest, 10, 64)
	return n
}

// DBMediaPNG reads a database file by its address when it is a PNG (the
// invoices' logo).
func (s *Store) DBMediaPNG(ctx context.Context, u string) ([]byte, bool) {
	id := s.dbMediaID(strings.TrimSpace(u))
	if id == 0 {
		return nil, false
	}
	m, err := s.DBMedia(ctx, id)
	if err != nil || m.ContentType != "image/png" {
		return nil, false
	}
	return m.Data, true
}

// ------------------------------------------------------------------ media library

// PendingAttachment is a media library image not copied into the database yet.
type PendingAttachment struct {
	ID  uint64
	URL string
}

// AttachmentsToImport lists (after afterID, at most limit) the image
// attachments whose file isn't in the database yet, and counts them all.
func (s *Store) AttachmentsToImport(ctx context.Context, afterID uint64, limit int) ([]PendingAttachment, error) {
	// The first _wp_attached_file only (a duplicated meta row must not list
	// the attachment twice).
	rows, err := s.DB.QueryContext(ctx, `SELECT p.ID, COALESCE((SELECT m.meta_value FROM `+s.T("postmeta")+` m
		WHERE m.post_id = p.ID AND m.meta_key = '_wp_attached_file' ORDER BY m.meta_id LIMIT 1), ''), p.guid FROM `+s.T("posts")+` p
		WHERE p.post_type = 'attachment' AND p.post_mime_type LIKE 'image/%' AND p.ID > ? ORDER BY p.ID LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []PendingAttachment
	for rows.Next() {
		var a PendingAttachment
		var file, guid sql.NullString
		if err := rows.Scan(&a.ID, &file, &guid); err != nil {
			return nil, err
		}
		switch {
		case file.String != "":
			a.URL = s.uploadURL(file.String)
		default:
			a.URL = guid.String
		}
		all = append(all, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return all, nil
}

// CountImageAttachments counts the media library's images, and how many are
// still served from elsewhere (no database copy).
func (s *Store) CountImageAttachments(ctx context.Context) (total, pending int64, err error) {
	var after uint64
	for {
		batch, err := s.AttachmentsToImport(ctx, after, 500)
		if err != nil {
			return 0, 0, err
		}
		if len(batch) == 0 {
			return total, pending, nil
		}
		urls := make([]string, len(batch))
		for i, a := range batch {
			urls[i] = a.URL
		}
		copies := s.DBCopies(ctx, urls)
		for _, a := range batch {
			total++
			if _, ok := copies[a.URL]; !ok && isExternal(a.URL, s.APIBase) {
				pending++
			}
		}
		after = batch[len(batch)-1].ID
	}
}

// ImportURL copies one address into the database (no-op when it already
// has a copy) and answers the copy's address.
func (s *Store) ImportURL(ctx context.Context, im Importer, src string, by uint64) (string, error) {
	// a file of the source's database first: its address may look like one
	// of this shop's (the same shop moved to a new database), with other ids
	if m, ok := im.local(ctx, src); ok {
		ctype := imageType(m.ContentType, m.Data)
		if _, ok := allowedImageTypes[ctype]; ok {
			source := src
			if strings.Contains(src, "/v1/files/") {
				source = "" // the other shop's file address: not an address to map
			}
			id, err := s.SaveDBMedia(ctx, m.Filename, ctype, source, m.Data, by)
			if err != nil {
				return "", err
			}
			return DBMediaURL(im.APIBase, id, m.Filename), nil
		}
	}
	if c, ok := s.DBCopies(ctx, []string{src})[src]; ok {
		return c, nil
	}
	name, ctype, data, err := im.fetch(ctx, src)
	if err != nil {
		return "", err
	}
	id, err := s.SaveDBMedia(ctx, name, ctype, src, data, by)
	if err != nil {
		return "", err
	}
	return DBMediaURL(im.APIBase, id, name), nil
}

// ------------------------------------------------------------------ refresh

// MediaSource is an address a stored file was imported from (WordPress,
// Shopify, any address).
type MediaSource struct {
	Key     string
	URL     string
	MediaID uint64
}

// CountMediaSources counts the addresses files were imported from.
func (s *Store) CountMediaSources(ctx context.Context) (int64, error) {
	var n int64
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media_sources")).Scan(&n)
	return n, err
}

// MediaSources pages through the sources (by key, after afterKey).
func (s *Store) MediaSources(ctx context.Context, afterKey string, limit int) ([]MediaSource, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT source_key, source_url, media_id FROM `+s.T("cwmerch_media_sources")+
		` WHERE source_key > ? ORDER BY source_key LIMIT ?`, afterKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaSource
	for rows.Next() {
		var m MediaSource
		if err := rows.Scan(&m.Key, &m.URL, &m.MediaID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RefreshSource downloads a source again, while it is still online, and puts
// what it serves now in its file: the same id, so every product, category,
// page or setting showing it gets the new image. changed is false when the
// bytes are the same.
func (s *Store) RefreshSource(ctx context.Context, im Importer, src MediaSource) (to string, changed bool, err error) {
	name, ctype, data, err := im.fetch(ctx, src.URL)
	if err != nil {
		return "", false, err
	}
	var filename, current string
	if err := s.DB.QueryRowContext(ctx, `SELECT filename, sha256 FROM `+s.T("cwmerch_media")+` WHERE id = ?`, src.MediaID).
		Scan(&filename, &current); err != nil {
		return "", false, err
	}
	hash := hashOf(data)
	if hash == current {
		return DBMediaURL(im.APIBase, src.MediaID, filename), false, nil
	}
	var other uint64
	err = s.DB.QueryRowContext(ctx, `SELECT id FROM `+s.T("cwmerch_media")+` WHERE sha256 = ?`, hash).Scan(&other)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	var shared int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media_sources")+` WHERE media_id = ?`, src.MediaID).Scan(&shared); err != nil {
		return "", false, err
	}
	target := src.MediaID
	switch {
	case other != 0:
		// Those bytes are already stored: this address now shows that file.
		target = other
	case shared > 1:
		// The file is also another address' copy: this one gets its own.
		if target, err = s.storeBytes(ctx, name, ctype, hash, data, 0); err != nil {
			return "", false, err
		}
	default:
		// Same id; the name follows the type (a WebP now stored as PNG).
		if path.Ext(filename) != path.Ext(name) {
			filename = withExt(filename, path.Ext(name))
		}
		if err := s.replaceBytes(ctx, src.MediaID, filename, ctype, hash, data); err != nil {
			return "", false, err
		}
	}
	if target != src.MediaID {
		if _, err := s.DB.ExecContext(ctx, `UPDATE `+s.T("cwmerch_media_sources")+` SET media_id = ? WHERE source_key = ?`, target, src.Key); err != nil {
			return "", false, err
		}
		_ = s.DB.QueryRowContext(ctx, `SELECT filename FROM `+s.T("cwmerch_media")+` WHERE id = ?`, target).Scan(&filename)
	}
	return DBMediaURL(im.APIBase, target, filename), true, nil
}

// MediaSourceFor is the recorded source of an address (found false when it
// was never imported).
func (s *Store) MediaSourceFor(ctx context.Context, u string) (MediaSource, bool, error) {
	m := MediaSource{Key: sourceKey(u)}
	err := s.DB.QueryRowContext(ctx, `SELECT source_url, media_id FROM `+s.T("cwmerch_media_sources")+` WHERE source_key = ?`, m.Key).
		Scan(&m.URL, &m.MediaID)
	if errors.Is(err, sql.ErrNoRows) {
		return MediaSource{}, false, nil
	}
	return m, err == nil, err
}

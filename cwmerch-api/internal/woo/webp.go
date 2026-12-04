package woo

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"path"
	"strconv"
	"strings"

	"golang.org/x/image/webp"
)

// webpAsPNG converts a WebP image to PNG (lossless, transparency kept), so
// every image cwmerch stores opens everywhere (e-mails, PDFs, social
// previews, old browsers). Anything else, or a WebP the decoder can't read
// (an animated one), is answered unchanged.
func webpAsPNG(filename, contentType string, data []byte) (string, string, []byte) {
	if contentType != "image/webp" && http.DetectContentType(data) != "image/webp" {
		return filename, contentType, data
	}
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return filename, contentType, data
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return filename, contentType, data
	}
	return withExt(filename, ".png"), "image/png", buf.Bytes()
}

// withExt replaces a file name's extension.
func withExt(filename, ext string) string {
	base := strings.TrimSuffix(filename, path.Ext(filename))
	if base == "" {
		base = "image"
	}
	return base + ext
}

// CountStoredWebP counts the stored files still in WebP.
func (s *Store) CountStoredWebP(ctx context.Context) (int64, error) {
	var n int64
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media")+` WHERE content_type = 'image/webp'`).Scan(&n)
	return n, err
}

// ConvertStoredWebP converts every stored WebP file to PNG, in place (same
// id: every address of the file, the old .webp one included, now serves the
// PNG), without downloading it again. progress is called after each file
// with whether it was converted (an animated WebP is kept) and its error.
func (s *Store) ConvertStoredWebP(ctx context.Context, progress func(total int64, id uint64, converted bool, err error)) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM `+s.T("cwmerch_media")+` WHERE content_type = 'image/webp' ORDER BY id`)
	if err != nil {
		return err
	}
	var ids []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		converted, err := s.convertWebP(ctx, id)
		progress(int64(len(ids)), id, converted, err)
	}
	return nil
}

func (s *Store) convertWebP(ctx context.Context, id uint64) (bool, error) {
	m, err := s.DBMedia(ctx, id)
	if err != nil {
		return false, err
	}
	name, ctype, data := webpAsPNG(m.Filename, m.ContentType, m.Data)
	if ctype != "image/png" {
		return false, nil // animated (or unreadable): kept as it is
	}
	hash := hashOf(data)
	var other uint64
	err = s.DB.QueryRowContext(ctx, `SELECT id FROM `+s.T("cwmerch_media")+` WHERE sha256 = ? AND id <> ?`, hash, id).Scan(&other)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if other != 0 {
		// The same picture is already stored as PNG: its sources now point
		// there; this file stays (its address is still used) as WebP.
		_, _ = s.DB.ExecContext(ctx, `UPDATE `+s.T("cwmerch_media_sources")+` SET media_id = ? WHERE media_id = ?`, other, id)
		return false, fmt.Errorf("the same image is already stored as PNG (file %d)", other)
	}
	if err := s.replaceBytes(ctx, id, name, ctype, hash, data); err != nil {
		return false, err
	}
	// Its attachment post (an image uploaded from the back office) says PNG.
	_, _ = s.DB.ExecContext(ctx, `UPDATE `+s.T("posts")+` SET post_mime_type = 'image/png'
		WHERE post_type = 'attachment' AND post_mime_type = 'image/webp' AND guid LIKE ?`,
		"%/v1/files/"+strconv.FormatUint(id, 10)+"/%")
	return true, nil
}

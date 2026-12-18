package woo

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
)

// The 3D models of the products (cwmerch_product_models, V17): glTF binary
// files (.glb) a product page shows next to its photos, in an interactive
// viewer (turn, zoom, augmented reality on a phone). Their bytes are files
// like the images (cwmerch_media: in the database or on S3), served at
// /v1/files/{id}/{name}; each may have a preview image (poster). Removing a
// model from a product (or replacing its preview) deletes the files nothing
// shows any more (see fileInUse).

// ModelContentType is the type the .glb files are stored and served with.
const ModelContentType = "model/gltf-binary"

// ProductModel is a 3D model on a product page.
type ProductModel struct {
	ID       uint64 `json:"id"`
	Src      string `json:"src"`              // the .glb file
	Name     string `json:"name"`             // its file name
	Size     int64  `json:"size"`             // its size in bytes
	Poster   string `json:"poster,omitempty"` // its preview image
	Alt      string `json:"alt"`
	Position int    `json:"position"`
}

// ModelInput is a model to add to a product: its bytes (data, or downloaded
// from SourceURL) and, optionally, its preview image's.
type ModelInput struct {
	Filename   string
	Data       []byte
	SourceURL  string // where it was downloaded from (Shopify...): found again by the next import
	Poster     []byte
	PosterName string
	PosterType string
	PosterURL  string
	Alt        string
}

const modelMaxAlt = 255

// isGLB tells whether data is a glTF 2.0 binary file: "glTF", version 2, its
// length.
func isGLB(data []byte) bool {
	if len(data) < 12 || !bytes.Equal(data[:4], []byte("glTF")) {
		return false
	}
	return binary.LittleEndian.Uint32(data[4:8]) == 2 && int(binary.LittleEndian.Uint32(data[8:12])) <= len(data)
}

func (s *Store) modelsTable() string { return s.T("cwmerch_product_models") }

// ProductModels is a product's 3D models, in order.
func (s *Store) ProductModels(ctx context.Context, productID uint64) ([]ProductModel, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT pm.id, pm.media_id, m.filename, m.size, pm.poster_id, COALESCE(pp.filename, ''), pm.alt, pm.position
		FROM `+s.modelsTable()+` pm JOIN `+s.T("cwmerch_media")+` m ON m.id = pm.media_id
		LEFT JOIN `+s.T("cwmerch_media")+` pp ON pp.id = pm.poster_id
		WHERE pm.product_id = ? ORDER BY pm.position, pm.id`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProductModel{}
	for rows.Next() {
		var m ProductModel
		var mediaID uint64
		var posterID sql.NullInt64
		var posterName string
		if err := rows.Scan(&m.ID, &mediaID, &m.Name, &m.Size, &posterID, &posterName, &m.Alt, &m.Position); err != nil {
			return nil, err
		}
		m.Src = DBMediaURL(s.APIBase, mediaID, m.Name)
		if posterID.Valid && posterName != "" {
			m.Poster = DBMediaURL(s.APIBase, uint64(posterID.Int64), posterName)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// productExists refuses an unknown product.
func (s *Store) productExists(ctx context.Context, id uint64) error {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("posts")+` WHERE ID = ? AND post_type = 'product'`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddProductModel stores a .glb file (and its preview image) and shows it on
// the product, after its other models. The same file already on the product
// is not added twice: its alternative text and preview are updated.
func (s *Store) AddProductModel(ctx context.Context, productID uint64, in ModelInput, by uint64) (ProductModel, error) {
	if s.APIBase == "" {
		return ProductModel{}, refuse(503, "errors.uploadsNotConfigured", "The API's public URL (CWMERCH_API_URL) is not configured")
	}
	if err := s.productExists(ctx, productID); err != nil {
		return ProductModel{}, err
	}
	if !isGLB(in.Data) {
		return ProductModel{}, refuse(400, "errors.unsupportedModel", "Only 3D models in glTF binary format (.glb) are accepted")
	}
	alt := strings.TrimSpace(in.Alt)
	if len([]rune(alt)) > modelMaxAlt {
		alt = string([]rune(alt)[:modelMaxAlt])
	}
	base := Slugify(strings.TrimSuffix(path.Base(in.Filename), path.Ext(in.Filename)))
	if base == "" || base == "." {
		base = "model"
	}
	mediaID, err := s.SaveDBMedia(ctx, base+".glb", ModelContentType, in.SourceURL, in.Data, by)
	if err != nil {
		return ProductModel{}, err
	}
	var posterID sql.NullInt64
	if len(in.Poster) > 0 {
		ctype := imageType(in.PosterType, in.Poster)
		ext, ok := allowedImageTypes[ctype]
		if !ok {
			return ProductModel{}, refuse(400, "errors.unsupportedImage", "Only JPEG, PNG, GIF, WebP, AVIF and SVG images are accepted")
		}
		pbase := Slugify(strings.TrimSuffix(path.Base(in.PosterName), path.Ext(in.PosterName)))
		if pbase == "" || pbase == "." {
			pbase = base + "-poster"
		}
		name, ctype, data := webpAsPNG(pbase+ext, ctype, in.Poster)
		pid, err := s.SaveDBMedia(ctx, name, ctype, in.PosterURL, data, by)
		if err != nil {
			return ProductModel{}, err
		}
		posterID = sql.NullInt64{Int64: int64(pid), Valid: true}
	}
	var id uint64
	err = s.DB.QueryRowContext(ctx, `SELECT id FROM `+s.modelsTable()+` WHERE product_id = ? AND media_id = ?`, productID, mediaID).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		var next int
		if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM `+s.modelsTable()+` WHERE product_id = ?`, productID).Scan(&next); err != nil {
			return ProductModel{}, err
		}
		// run twice at once (a double click, two instances): the unique key
		// keeps one row, the other run finds it
		_, insErr := s.DB.ExecContext(ctx, `INSERT INTO `+s.modelsTable()+` (product_id, media_id, poster_id, alt, position, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, productID, mediaID, posterID, alt, next, nullID(by), time.Now().UTC())
		if err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+s.modelsTable()+` WHERE product_id = ? AND media_id = ?`, productID, mediaID).Scan(&id); err != nil {
			if insErr != nil {
				return ProductModel{}, insErr
			}
			return ProductModel{}, err
		}
	case err != nil:
		return ProductModel{}, err
	default:
		if alt != "" {
			if _, err := s.DB.ExecContext(ctx, `UPDATE `+s.modelsTable()+` SET alt = ? WHERE id = ?`, alt, id); err != nil {
				return ProductModel{}, err
			}
		}
		if posterID.Valid {
			_, old, _ := s.modelFiles(ctx, s.DB, id)
			if _, err := s.DB.ExecContext(ctx, `UPDATE `+s.modelsTable()+` SET poster_id = ? WHERE id = ?`, posterID, id); err != nil {
				return ProductModel{}, err
			}
			if old != 0 && old != uint64(posterID.Int64) {
				s.cleanFiles(ctx, old)
			}
		}
	}
	_ = s.touchPost(ctx, s.DB, productID)
	if err := s.ensureModelAttachment(ctx, mediaID, base+".glb", int64(len(in.Data)), by); err != nil {
		slog.WarnContext(ctx, "3D model left out of the media library", "media", mediaID, "error", err)
	}
	models, err := s.ProductModels(ctx, productID)
	if err != nil {
		return ProductModel{}, err
	}
	for _, m := range models {
		if m.ID == id {
			return m, nil
		}
	}
	return ProductModel{}, ErrNotFound
}

// ModelOrder is one model of PUT /v1/admin/products/{id}/models: its id and
// alternative text, in the new order.
type ModelOrder struct {
	ID  uint64 `json:"id"`
	Alt string `json:"alt"`
}

// SaveProductModels sets the order and the alternative texts of a product's
// models; the ones left out are removed from the product.
func (s *Store) SaveProductModels(ctx context.Context, productID uint64, list []ModelOrder) ([]ProductModel, error) {
	if err := s.productExists(ctx, productID); err != nil {
		return nil, err
	}
	current, err := s.ProductModels(ctx, productID)
	if err != nil {
		return nil, err
	}
	have := map[uint64]bool{}
	for _, m := range current {
		have[m.ID] = true
	}
	keep := map[uint64]bool{}
	for _, m := range list {
		if !have[m.ID] {
			return nil, refuse(400, "errors.unknownModel", fmt.Sprintf("Model %d is not on this product", m.ID))
		}
		if keep[m.ID] {
			return nil, refuse(400, "errors.duplicateModel", fmt.Sprintf("Model %d is listed twice", m.ID))
		}
		keep[m.ID] = true
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var files []uint64
	for _, m := range current {
		if !keep[m.ID] {
			media, poster, _ := s.modelFiles(ctx, tx, m.ID)
			files = append(files, media, poster)
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.modelsTable()+` WHERE id = ? AND product_id = ?`, m.ID, productID); err != nil {
				return nil, err
			}
		}
	}
	for i, m := range list {
		alt := strings.TrimSpace(m.Alt)
		if len([]rune(alt)) > modelMaxAlt {
			alt = string([]rune(alt)[:modelMaxAlt])
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+s.modelsTable()+` SET alt = ?, position = ? WHERE id = ? AND product_id = ?`, alt, i, m.ID, productID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.cleanFiles(ctx, files...)
	_ = s.touchPost(ctx, s.DB, productID)
	return s.ProductModels(ctx, productID)
}

// DeleteProductModel removes a model from a product, and its files when
// nothing else shows them.
func (s *Store) DeleteProductModel(ctx context.Context, productID, modelID uint64) error {
	media, poster, err := s.modelFiles(ctx, s.DB, modelID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM `+s.modelsTable()+` WHERE id = ? AND product_id = ?`, modelID, productID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.cleanFiles(ctx, media, poster)
	_ = s.touchPost(ctx, s.DB, productID)
	return nil
}

// ImportProductModel downloads a .glb file (and its preview image) from an
// address and adds it to the product; a file already downloaded from that
// address is not downloaded again.
func (s *Store) ImportProductModel(ctx context.Context, im Importer, productID uint64, src, posterSrc, alt string, by uint64) (ProductModel, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return ProductModel{}, refuse(400, "errors.modelRequired", "No 3D model address")
	}
	in := ModelInput{SourceURL: src, Alt: alt, PosterURL: strings.TrimSpace(posterSrc)}
	if ms, ok, err := s.MediaSourceFor(ctx, src); err == nil && ok {
		if m, err := s.DBMedia(ctx, ms.MediaID); err == nil && isGLB(m.Data) {
			in.Filename, in.Data = m.Filename, m.Data
		}
	}
	if in.Data == nil {
		name, data, err := im.fetchModel(ctx, src)
		if err != nil {
			return ProductModel{}, err
		}
		in.Filename, in.Data = name, data
	}
	if in.PosterURL != "" {
		// the preview is optional: a model without one still shows
		if name, ctype, data, err := im.fetch(ctx, in.PosterURL); err == nil {
			in.PosterName, in.PosterType, in.Poster = name, ctype, data
		}
	}
	return s.AddProductModel(ctx, productID, in, by)
}

// fetchModel downloads a .glb file in memory.
func (im Importer) fetchModel(ctx context.Context, src string) (string, []byte, error) {
	if m, ok := im.local(ctx, src); ok && isGLB(m.Data) {
		return m.Filename, m.Data, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "cwmerch-model-import")
	req.Header.Set("Accept", ModelContentType+", application/octet-stream;q=0.8, */*;q=0.5")
	client := im.Client
	if client == nil {
		client = &http.Client{Timeout: 120 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("the address answered %d", resp.StatusCode)
	}
	limit := im.MaxModelBytes
	if limit <= 0 {
		limit = im.MaxBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", nil, err
	}
	if int64(len(data)) > limit {
		return "", nil, fmt.Errorf("the 3D model is larger than %d bytes", limit)
	}
	if !isGLB(data) {
		return "", nil, errors.New("not a glTF binary 3D model (.glb)")
	}
	return path.Base(resp.Request.URL.Path), data, nil
}

// modelFiles are a model's file and preview ids.
func (s *Store) modelFiles(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, modelID uint64) (media uint64, poster uint64, err error) {
	var p sql.NullInt64
	err = q.QueryRowContext(ctx, `SELECT media_id, poster_id FROM `+s.modelsTable()+` WHERE id = ?`, modelID).Scan(&media, &p)
	if p.Valid {
		poster = uint64(p.Int64)
	}
	return media, poster, err
}

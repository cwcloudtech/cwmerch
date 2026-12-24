package woo

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"strings"
)

// Helpers for the importers (Shopify...): find what an import already
// brought in, so that running it again updates instead of duplicating.

// ProductIDBySlug is the id of the product (not trashed) with this slug, 0
// when there is none.
func (s *Store) ProductIDBySlug(ctx context.Context, slug string) (uint64, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return 0, nil
	}
	var id uint64
	err := s.DB.QueryRowContext(ctx, `SELECT ID FROM `+s.T("posts")+` WHERE post_type = 'product' AND post_name = ?
		AND post_status <> 'trash' ORDER BY ID LIMIT 1`, slug).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// SKUTarget is the product or variation a SKU belongs to.
type SKUTarget struct {
	ID       uint64
	ParentID uint64 // the product of a variation (0 for a product)
}

// PostBySKU finds the product or variation (not trashed) with this SKU.
func (s *Store) PostBySKU(ctx context.Context, sku string) (SKUTarget, bool, error) {
	sku = strings.TrimSpace(sku)
	if sku == "" {
		return SKUTarget{}, false, nil
	}
	var t SKUTarget
	err := s.DB.QueryRowContext(ctx, `SELECT p.ID, p.post_parent FROM `+s.T("postmeta")+` m JOIN `+s.T("posts")+` p ON p.ID = m.post_id
		WHERE m.meta_key = '_sku' AND m.meta_value = ? AND p.post_status <> 'trash'
		AND p.post_type IN ('product', 'product_variation') ORDER BY p.ID LIMIT 1`, sku).Scan(&t.ID, &t.ParentID)
	if errors.Is(err, sql.ErrNoRows) {
		return SKUTarget{}, false, nil
	}
	if err != nil {
		return SKUTarget{}, false, err
	}
	return t, true, nil
}

// ImportImage copies an image address into the database (once: the same
// source is reused) and answers its attachment, created when missing, so
// that products and categories can use it.
func (s *Store) ImportImage(ctx context.Context, im Importer, src, alt string, by uint64) (Image, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return Image{}, refuse(400, "errors.imageRequired", "No image address")
	}
	if s.APIBase == "" {
		return Image{}, refuse(503, "errors.uploadsNotConfigured", "The API's public URL (CWMERCH_API_URL) is not configured")
	}
	copyURL, err := s.ImportURL(ctx, im, src, by)
	if err != nil {
		return Image{}, err
	}
	var id uint64
	err = s.DB.QueryRowContext(ctx, `SELECT m.post_id FROM `+s.T("postmeta")+` m JOIN `+s.T("posts")+` p ON p.ID = m.post_id
		WHERE m.meta_key = '_wp_attached_file' AND m.meta_value = ? AND p.post_type = 'attachment' ORDER BY m.post_id LIMIT 1`, copyURL).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Image{}, err
	}
	name := path.Base(copyURL)
	base := Slugify(strings.TrimSuffix(name, path.Ext(name)))
	if base == "" {
		base = "image"
	}
	if id == 0 {
		ctype, size, data := "image/jpeg", int64(0), []byte(nil)
		if m, err := s.DBMedia(ctx, s.dbMediaID(copyURL)); err == nil {
			ctype, size, data = m.ContentType, int64(len(m.Data)), m.Data
		}
		if id, err = s.insertAttachment(ctx, copyURL, base, ctype, size, by, data); err != nil {
			return Image{}, err
		}
	}
	if alt = strings.TrimSpace(alt); alt != "" {
		if err := s.setPostMeta(ctx, s.DB, id, "_wp_attachment_image_alt", alt); err != nil {
			return Image{}, err
		}
	}
	return Image{ID: id, Src: copyURL, Name: base, Alt: alt}, nil
}

// EnsureCategoryPath finds (or creates) a chain of product categories, each
// under the previous one ("Clothing > Shirts"), and answers the last one's id.
func (s *Store) EnsureCategoryPath(ctx context.Context, names []string) (uint64, bool, error) {
	parent, created := uint64(0), false
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		var id uint64
		err := s.DB.QueryRowContext(ctx, `SELECT t.term_id FROM `+s.T("terms")+` t JOIN `+s.T("term_taxonomy")+` tt ON tt.term_id = t.term_id
			WHERE tt.taxonomy = ? AND tt.parent = ? AND (t.name = ? OR t.slug = ?) ORDER BY t.term_id LIMIT 1`,
			TaxCategory, parent, name, Slugify(name)).Scan(&id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, false, err
		}
		if id == 0 {
			p := parent
			t, err := s.CreateTerm(ctx, TaxCategory, TermInput{Name: name, Slug: Slugify(name), Parent: &p})
			if err != nil {
				return 0, false, err
			}
			id, created = t.ID, true
		}
		parent = id
	}
	return parent, created, nil
}

// UpsertCategory finds a product category by slug and updates its name,
// description and image, or creates it. created tells which.
func (s *Store) UpsertCategory(ctx context.Context, slug, name, description string, image *Image) (Term, bool, error) {
	return s.UpsertCategoryUnder(ctx, slug, name, description, image, nil)
}

// UpsertCategoryUnder is UpsertCategory under a parent category (nil: the
// parent is left as is, a new category at the top).
func (s *Store) UpsertCategoryUnder(ctx context.Context, slug, name, description string, image *Image, parent *uint64) (Term, bool, error) {
	slug = Slugify(slug)
	if slug == "" {
		slug = Slugify(name)
	}
	in := TermInput{Name: strings.TrimSpace(name), Slug: slug}
	if description != "" {
		in.Description = &description
	}
	if image != nil && image.ID != 0 {
		in.ImageID = &image.ID
	}
	if t, err := s.TermBySlug(ctx, TaxCategory, slug); err == nil {
		u, err := s.UpdateTerm(ctx, TaxCategory, t.ID, TermInput{Name: in.Name, Slug: t.Slug, Description: in.Description, ImageID: in.ImageID, Parent: parent})
		return u, false, err
	} else if !errors.Is(err, ErrNotFound) {
		return Term{}, false, err
	}
	in.Parent = parent
	t, err := s.CreateTerm(ctx, TaxCategory, in)
	return t, err == nil, err
}

// ProductIDsByTitle are the products (not trashed) with this exact title,
// case aside (at most 20), for an importer's duplicate check.
func (s *Store) ProductIDsByTitle(ctx context.Context, title string) ([]uint64, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT ID FROM `+s.T("posts")+` WHERE post_type = 'product' AND post_status <> 'trash'
		AND LOWER(post_title) = LOWER(?) ORDER BY ID LIMIT 20`, title)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uint64{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ImportSourceKey is the postmeta naming where an imported product comes
// from ("prestashop:<host>/<database>#<id>"): an import run again finds it
// first by this mark, and never takes over a product another shop's import
// made (a slug or SKU in common on a shop already filled).
const ImportSourceKey = "_cwmerch_import_source"

// ProductIDByImportSource is the product (not trashed) an import made from
// this source, 0 if none.
func (s *Store) ProductIDByImportSource(ctx context.Context, source string) (uint64, error) {
	if strings.TrimSpace(source) == "" {
		return 0, nil
	}
	var id uint64
	err := s.DB.QueryRowContext(ctx, `SELECT p.ID FROM `+s.T("posts")+` p JOIN `+s.T("postmeta")+` m ON m.post_id = p.ID
		WHERE m.meta_key = ? AND m.meta_value = ? AND p.post_type = 'product' AND p.post_status <> 'trash' ORDER BY p.ID LIMIT 1`,
		ImportSourceKey, source).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// SetProductImportSource marks where the product comes from.
// ProductImportedFromSource tells whether product id carries a source mark
// (brought by a PrestaShop import): an import from elsewhere leaves it alone.
func (s *Store) ProductImportedFromSource(ctx context.Context, id uint64) bool {
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("postmeta")+` WHERE post_id = ? AND meta_key = ? AND meta_value <> ''`,
		id, ImportSourceKey).Scan(&n)
	return n > 0
}

// SetProductImportSource marks product id with its import source.
func (s *Store) SetProductImportSource(ctx context.Context, id uint64, source string) error {
	return s.setPostMeta(ctx, s.DB, id, ImportSourceKey, source)
}

// ContentIDByImportSource is the page or post (not trashed) an import made
// from this source, 0 if none.
func (s *Store) ContentIDByImportSource(ctx context.Context, source string) (uint64, error) {
	if strings.TrimSpace(source) == "" {
		return 0, nil
	}
	var id uint64
	err := s.DB.QueryRowContext(ctx, `SELECT p.ID FROM `+s.T("posts")+` p JOIN `+s.T("postmeta")+` m ON m.post_id = p.ID
		WHERE m.meta_key = ? AND m.meta_value = ? AND p.post_type IN ('page', 'post') AND p.post_status <> 'trash' ORDER BY p.ID LIMIT 1`,
		ImportSourceKey, source).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// SetContentImportSource marks page or post id with its import source.
func (s *Store) SetContentImportSource(ctx context.Context, id uint64, source string) error {
	return s.setPostMeta(ctx, s.DB, id, ImportSourceKey, source)
}

// SetContentSEO writes an imported page's or post's SEO title and
// description (an empty value leaves the key as is).
func (s *Store) SetContentSEO(ctx context.Context, id uint64, title, description string) error {
	changed := false
	for k, v := range map[string]string{"title": strings.TrimSpace(title), "metadesc": strings.TrimSpace(description)} {
		if v == "" {
			continue
		}
		if err := s.setPostMeta(ctx, s.DB, id, wpseoPrefix+k, v); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		if m, err := s.postMeta(ctx, s.DB, id); err == nil {
			s.syncSEOIndexable(ctx, "post", id, seoFromPostMeta(m))
		}
	}
	return nil
}

// EnsureBlogCategory is the blog category with this name (created when
// missing), its term id.
func (s *Store) EnsureBlogCategory(ctx context.Context, name string) (uint64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, nil
	}
	id, _, err := s.ensureTerm(ctx, s.DB, TaxPostCategory, name, contentSlug(name))
	return id, err
}

// importHashKey is the postmeta keeping a fingerprint of what an import
// wrote to a page or post: run again with the same source data, it is left
// as is.
const importHashKey = "_cwmerch_import_hash"

// ContentImportHash is that fingerprint ("" when none).
func (s *Store) ContentImportHash(ctx context.Context, id uint64) string {
	var v string
	_ = s.DB.QueryRowContext(ctx, `SELECT meta_value FROM `+s.T("postmeta")+` WHERE post_id = ? AND meta_key = ? LIMIT 1`, id, importHashKey).Scan(&v)
	return v
}

// SetContentImportHash records it.
func (s *Store) SetContentImportHash(ctx context.Context, id uint64, hash string) error {
	return s.setPostMeta(ctx, s.DB, id, importHashKey, hash)
}

// EachProductName gives every product's id and name (not the trash's).
func (s *Store) EachProductName(ctx context.Context, fn func(id uint64, name string)) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT ID, post_title FROM `+s.T("posts")+` WHERE post_type = 'product' AND post_status NOT IN ('trash', 'auto-draft')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uint64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		fn(id, name)
	}
	return rows.Err()
}

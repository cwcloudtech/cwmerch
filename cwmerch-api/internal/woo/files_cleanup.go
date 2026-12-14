package woo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"cwmerch-api/internal/db"
)

// Deleting the stored files nothing shows any more (cwmerch_media, in the
// database or on S3): a product's 3D model removed or its preview replaced,
// an appearance image replaced (logo, favicon, background, banner slides,
// home sections...). An appearance image is also an attachment of the media
// library (see UploadMedia): its attachment post goes with it.
//
// The database is shared with WordPress, which may still run on it (the
// former site, during a migration): a file stays as long as anything may show
// it, whether cwmerch or WordPress wrote the reference, by address or by
// attachment id:
//   - only cwmerch's own files are deleted (/v1/files/{id}/...), never a copy
//     of a WordPress upload (wp-content/uploads, cwmerch_media_sources), nor
//     anything under wp-content;
//   - its address written anywhere (posts, metadata, options, cwmerch's
//     settings, testimonials, announcements, users);
//   - its attachment's id used by WordPress or WooCommerce: featured image,
//     product gallery, category thumbnail, ACF fields (an id or a serialized
//     list), the site icon or a theme's logo (options, theme_mods), an image
//     block or gallery in a content (wp-image-N, "id":N, ids="...");
//   - when in doubt (a reference that may be one, an error), it stays.
// The check and the deletion are one transaction holding the file's row
// (SELECT ... FOR UPDATE): a request adding a reference to it meanwhile (a 3D
// model: foreign key) waits, then fails instead of pointing at nothing; run
// twice, it deletes once.

// fileURLLike matches a stored file's address in a text.
func fileURLLike(id uint64) string { return fmt.Sprintf("%%/v1/files/%d/%%", id) }

// fileRefs are where a stored file's address may be written.
var fileRefs = []struct{ table, column, owner string }{
	{"postmeta", "meta_value", "post_id"}, {"posts", "post_content", "ID"}, {"posts", "post_excerpt", "ID"}, {"posts", "guid", "ID"},
	{"options", "option_value", ""}, {"termmeta", "meta_value", ""}, {"usermeta", "meta_value", ""}, {"comments", "comment_content", ""},
	{"cwmerch_settings", "CAST(data AS CHAR)", ""}, {"cwmerch_testimonials", "CAST(data AS CHAR)", ""},
	{"cwmerch_announcements", "CAST(data AS CHAR)", ""}, {"cwmerch_users", "data", ""},
}

// notIn is " AND col NOT IN (?, ?...)" with its arguments (empty for none).
func notIn(col string, ids []uint64) (string, []any) {
	if len(ids) == 0 || col == "" {
		return "", nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return " AND " + col + " NOT IN (?" + strings.Repeat(", ?", len(ids)-1) + ")", args
}

// fileAttachments are the media library's attachments whose file is this
// stored file.
func (s *Store) fileAttachments(ctx context.Context, q db.Querier, id uint64) ([]uint64, error) {
	rows, err := q.QueryContext(ctx, `SELECT p.ID FROM `+s.T("posts")+` p JOIN `+s.T("postmeta")+` m ON m.post_id = p.ID
		WHERE p.post_type = 'attachment' AND m.meta_key = '_wp_attached_file' AND m.meta_value LIKE ?`, fileURLLike(id))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uint64
	for rows.Next() {
		var a uint64
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// idRefs: an attachment id in a metadata or option value - the value itself,
// in a comma-separated list (_product_image_gallery), or in a PHP-serialized
// one (ACF galleries, theme_mods' custom_logo).
const idRefs = `(%[1]s = ? OR CONCAT(',', REPLACE(%[1]s, ' ', ''), ',') LIKE ? OR (%[1]s LIKE 'a:%%' AND (%[1]s LIKE ? OR %[1]s LIKE ?)))`

func idRefArgs(att uint64) []any {
	n := strconv.FormatUint(att, 10)
	return []any{n, "%," + n + ",%", `%"` + n + `"%`, "%i:" + n + ";%"}
}

// numericKeys are the metadata and options whose value is a number that is
// never an attachment id (prices, stock, sizes, counters, numeric settings):
// a product priced 1500 must not keep the attachment 1500 forever. The keys
// holding a post's id (a page, a product) need not be listed: posts' ids are
// unique, so a page id is never an attachment's.
var numericKeys = map[string][]string{
	"postmeta": {"_price", "_regular_price", "_sale_price", "_stock", "_low_stock_amount", "total_sales", "_wc_average_rating",
		"_wc_review_count", "_length", "_width", "_height", "_weight", "_edit_last", "_edit_lock", "_customer_user",
		"_download_limit", "_download_expiry", "_sale_price_dates_from", "_sale_price_dates_to", "_order_total", "_order_tax",
		"_order_shipping", "_order_shipping_tax", "_cart_discount", "_cart_discount_tax", "_qty", "_line_total",
		"_line_subtotal", "_line_tax", "_line_subtotal_tax", "_menu_item_menu_item_parent", "_wp_old_date"},
	"termmeta": {"order", "product_count_product_cat", "product_count_product_tag", "display_type"},
	"usermeta": {"wp_user_level", "_order_count", "_money_spent", "wc_last_active", "last_update"},
	"options": {"woocommerce_price_num_decimals", "woocommerce_notify_low_stock_amount", "woocommerce_notify_no_stock_amount",
		"woocommerce_hold_stock_minutes", "posts_per_page", "posts_per_rss", "comments_per_page", "thread_comments_depth",
		"close_comments_days_old", "start_of_week", "default_category", "default_product_cat", "thumbnail_size_w", "thumbnail_size_h",
		"medium_size_w", "medium_size_h", "medium_large_size_w", "medium_large_size_h", "large_size_w", "large_size_h",
		"db_version", "initial_db_version", "gmt_offset", "default_comment_status", "page_comments", "blog_public",
		"woocommerce_thumbnail_image_width", "woocommerce_single_image_width", "woocommerce_thumbnail_cropping_custom_width",
		"woocommerce_thumbnail_cropping_custom_height"},
}

// notNumeric is " AND keyCol NOT IN (...)" for a table's numericKeys.
func notNumeric(table, keyCol string) (string, []any) {
	keys := numericKeys[table]
	if len(keys) == 0 {
		return "", nil
	}
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	return " AND " + keyCol + " NOT IN (?" + strings.Repeat(", ?", len(keys)-1) + ")", args
}

// attachmentInUse tells whether WordPress, WooCommerce or cwmerch use an
// attachment by its id (its own metadata aside).
func (s *Store) attachmentInUse(ctx context.Context, q db.Querier, att uint64) (bool, error) {
	n := strconv.FormatUint(att, 10)
	meta := func(table, where, valueCol, keyCol string, first ...any) (string, []any) {
		cond, keys := notNumeric(table, keyCol)
		args := append(append(first, idRefArgs(att)...), keys...)
		return `SELECT COUNT(*) FROM ` + s.T(table) + ` WHERE ` + where + fmt.Sprintf(idRefs, valueCol) + cond, args
	}
	pmQ, pmA := meta("postmeta", "post_id <> ? AND ", "meta_value", "meta_key", att)
	tmQ, tmA := meta("termmeta", "", "meta_value", "meta_key")
	umQ, umA := meta("usermeta", "", "meta_value", "meta_key")
	opQ, opA := meta("options", "", "option_value", "option_name")
	checks := []struct {
		query string
		args  []any
	}{
		{pmQ, pmA}, {tmQ, tmA}, {umQ, umA}, {opQ, opA},
		// image blocks and galleries of the posts and pages (and Divi's)
		{`SELECT COUNT(*) FROM ` + s.T("posts") + ` WHERE ID <> ? AND (post_content LIKE ? OR post_content LIKE ? OR post_content LIKE ? OR post_content LIKE ?)`,
			[]any{att, "%wp-image-" + n + "%", `%"id":` + n + "%", "%ids=%" + n + "%", "%gallery_ids=%" + n + "%"}},
		{`SELECT COUNT(*) FROM ` + s.T("cwmerch_settings") + ` WHERE CAST(data AS CHAR) LIKE ?`, []any{`%"id":` + n + "%"}},
	}
	for _, c := range checks {
		var count int
		if err := q.QueryRowContext(ctx, c.query, c.args...).Scan(&count); err != nil {
			return true, err // when in doubt, it stays
		}
		if count > 0 {
			return true, nil
		}
	}
	return false, nil
}

// fileInUse tells whether a stored file is still shown, its attachments
// `going` (about to be deleted with it) aside.
func (s *Store) fileInUse(ctx context.Context, q db.Querier, id uint64, going []uint64) (bool, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_product_models")+` WHERE media_id = ? OR poster_id = ?`, id, id).Scan(&n); err != nil || n > 0 {
		return true, err
	}
	// a copy of a WordPress upload: shown under its wp-content address
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media_sources")+` WHERE media_id = ? AND source_url LIKE ?`,
		id, "%wp-content%").Scan(&n); err != nil || n > 0 {
		return true, err
	}
	for _, ref := range fileRefs {
		cond, args := notIn(ref.owner, going)
		err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T(ref.table)+` WHERE `+ref.column+` LIKE ?`+cond,
			append([]any{fileURLLike(id)}, args...)...).Scan(&n)
		if err != nil {
			return true, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// deleteFileIfUnused deletes a stored file, its attachments and its S3
// object when nothing shows them any more (true: deleted).
func (s *Store) deleteFileIfUnused(ctx context.Context, id uint64) (bool, error) {
	if id == 0 {
		return false, nil
	}
	var key string
	deleted := false
	err := s.DB.InTx(ctx, func(tx *sql.Tx) error {
		var found uint64
		err := tx.QueryRowContext(ctx, `SELECT id FROM `+s.T("cwmerch_media")+` WHERE id = ? FOR UPDATE`, id).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // already gone (run twice)
		}
		if err != nil {
			return err
		}
		atts, err := s.fileAttachments(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, a := range atts {
			if used, err := s.attachmentInUse(ctx, tx, a); err != nil || used {
				return err
			}
		}
		if used, err := s.fileInUse(ctx, tx, id, atts); err != nil || used {
			return err
		}
		for _, a := range atts {
			if err := s.deletePostHard(ctx, tx, a); err != nil {
				return err
			}
		}
		if key, err = s.mediaObjectQ(ctx, tx, id); err != nil {
			return err
		}
		// its sources and S3 mapping go with it (ON DELETE CASCADE)
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("cwmerch_media")+` WHERE id = ?`, id); err != nil {
			return err
		}
		deleted = true
		return nil
	})
	if err != nil {
		return false, err
	}
	if deleted && key != "" {
		if objects := s.ObjectStore(ctx); objects.Configured() {
			if err := objects.Delete(ctx, key); err != nil {
				slog.WarnContext(ctx, "media cleanup: S3 object left", "media", id, "key", key, "error", err)
			}
		}
	}
	return deleted, nil
}

// cleanFiles deletes the given files nothing shows any more (best effort: a
// failure leaves a file stored, never fails the caller).
func (s *Store) cleanFiles(ctx context.Context, ids ...uint64) {
	for _, id := range ids {
		if ok, err := s.deleteFileIfUnused(ctx, id); err != nil {
			slog.WarnContext(ctx, "media cleanup: file kept", "media", id, "error", err)
		} else if ok {
			slog.InfoContext(ctx, "media cleanup: unused file deleted", "media", id)
		}
	}
}

// fileIDs are the stored files a document shows (its addresses
// <API>/v1/files/{id}/...).
func (s *Store) fileIDs(v any) map[uint64]bool {
	out := map[uint64]bool{}
	base := strings.TrimRight(s.APIBase, "/")
	if base == "" {
		return out
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return out
	}
	re := regexp.MustCompile(regexp.QuoteMeta(base) + `/v1/files/(\d+)/`)
	for _, m := range re.FindAllSubmatch(raw, -1) {
		if id, err := strconv.ParseUint(string(m[1]), 10, 64); err == nil {
			out[id] = true
		}
	}
	return out
}

// sortedIDs is a set's ids, in order.
func sortedIDs(set map[uint64]bool) []uint64 {
	out := make([]uint64, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// missingFiles are the stored files of ids that don't exist (any more).
func (s *Store) missingFiles(ctx context.Context, ids []uint64) ([]uint64, error) {
	var out []uint64
	for _, id := range ids {
		var n int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media")+` WHERE id = ?`, id).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			out = append(out, id)
		}
	}
	return out, nil
}

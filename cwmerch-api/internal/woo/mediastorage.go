package woo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Where the media files' bytes live. cwmerch is stateless: never on a
// filesystem, always in the database (cwmerch_media.data, the default) or,
// with CWMERCH_MEDIA_STORAGE=s3, in an S3 bucket (cwmerch_media_objects maps
// a file to its object; its data column is then empty). Both can coexist: a
// file is read from where it is, written where the storage says.

const (
	StorageDB = "db"
	StorageS3 = "s3"
)

// MediaStorage is the storage new files go to.
func (s *Store) MediaStorage(ctx context.Context) string {
	mode, objects := s.media(ctx)
	if mode == StorageS3 && objects.Configured() {
		return StorageS3
	}
	return StorageDB
}

// media is where new files go and the S3 bucket: the infrastructure settings
// (database over environment) when Resolve is set, else the static fields.
func (s *Store) media(ctx context.Context) (string, *S3) {
	if s.Resolve != nil {
		return s.Resolve(ctx)
	}
	return s.MediaStorageMode, s.Objects
}

// ObjectStore is the S3 bucket the media files go to (maybe not configured).
func (s *Store) ObjectStore(ctx context.Context) *S3 {
	_, objects := s.media(ctx)
	return objects
}

// objectKey names a file's object: its content hash (the same bytes are
// stored once) and its extension.
func objectKey(hash, filename string) string {
	return hash + strings.ToLower(path.Ext(filename))
}

// storeBytes writes a new media row (and its object on S3) and answers its id.
func (s *Store) storeBytes(ctx context.Context, filename, contentType, hash string, data []byte, by uint64) (uint64, error) {
	stored := data
	key := ""
	if s.MediaStorage(ctx) == StorageS3 {
		key = objectKey(hash, filename)
		if err := s.ObjectStore(ctx).Put(ctx, key, contentType, data); err != nil {
			return 0, err
		}
		stored = []byte{}
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_media")+
		` (filename, content_type, size, sha256, data, created_by) VALUES (?, ?, ?, ?, ?, ?)`,
		filename, contentType, len(data), hash, stored, nullIfZero(by))
	if err != nil {
		return 0, err
	}
	n, _ := res.LastInsertId()
	id := uint64(n)
	if key != "" {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_media_objects")+` (media_id, storage, object_key) VALUES (?, ?, ?)`,
			id, StorageS3, key); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// mediaObject is a file's object key ("" when its bytes are in the database).
func (s *Store) mediaObject(ctx context.Context, id uint64) (string, error) {
	return s.mediaObjectQ(ctx, s.DB, id)
}

// mediaObjectQ is mediaObject in a transaction.
func (s *Store) mediaObjectQ(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id uint64) (string, error) {
	var key string
	err := q.QueryRowContext(ctx, `SELECT object_key FROM `+s.T("cwmerch_media_objects")+` WHERE media_id = ?`, id).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return key, err
}

// loadBytes fills a media's data from its object when it lives on S3.
func (s *Store) loadBytes(ctx context.Context, m *DBMedia) error {
	key, err := s.mediaObject(ctx, m.ID)
	if err != nil || key == "" {
		return err
	}
	if !s.ObjectStore(ctx).Configured() {
		return fmt.Errorf("media %d is stored on S3 but S3 is not configured", m.ID)
	}
	m.Data, err = s.ObjectStore(ctx).Get(ctx, key)
	return err
}

// replaceBytes puts new bytes in an existing media row, where its storage
// says, so every address of that file shows them.
func (s *Store) replaceBytes(ctx context.Context, id uint64, filename, contentType, hash string, data []byte) error {
	oldKey, err := s.mediaObject(ctx, id)
	if err != nil {
		return err
	}
	stored, key := data, ""
	if s.MediaStorage(ctx) == StorageS3 {
		key = objectKey(hash, filename)
		if err := s.ObjectStore(ctx).Put(ctx, key, contentType, data); err != nil {
			return err
		}
		stored = []byte{}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE `+s.T("cwmerch_media")+` SET filename = ?, content_type = ?, size = ?, sha256 = ?, data = ? WHERE id = ?`,
		filename, contentType, len(data), hash, stored, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("cwmerch_media_objects")+` WHERE media_id = ?`, id); err != nil {
		return err
	}
	if key != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_media_objects")+` (media_id, storage, object_key) VALUES (?, ?, ?)`,
			id, StorageS3, key); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if oldKey != "" && oldKey != key && s.ObjectStore(ctx).Configured() {
		_ = s.ObjectStore(ctx).Delete(ctx, oldKey)
	}
	return nil
}

// MediaStorageCounts counts the files kept in the database and on S3.
func (s *Store) MediaStorageCounts(ctx context.Context) (inDB, onS3 int64, err error) {
	var total int64
	if err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media")).Scan(&total); err != nil {
		return
	}
	if err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_media_objects")).Scan(&onS3); err != nil {
		return
	}
	return total - onS3, onS3, nil
}

// MoveMedia moves the files not yet in the target storage there, one by one
// (each move is atomic: the object is written before the row points at it,
// the row is updated before the object is removed). progress is called after
// each file with its error.
func (s *Store) MoveMedia(ctx context.Context, to string, progress func(total int64, id uint64, err error)) error {
	if to == StorageS3 && !s.ObjectStore(ctx).Configured() {
		return refuse(400, "errors.s3NotConfigured", "S3 storage is not configured")
	}
	var q string
	if to == StorageS3 {
		q = `SELECT m.id FROM ` + s.T("cwmerch_media") + ` m LEFT JOIN ` + s.T("cwmerch_media_objects") + ` o ON o.media_id = m.id
			WHERE o.media_id IS NULL ORDER BY m.id`
	} else {
		q = `SELECT media_id FROM ` + s.T("cwmerch_media_objects") + ` ORDER BY media_id`
	}
	rows, err := s.DB.QueryContext(ctx, q)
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
	for _, id := range ids {
		progress(int64(len(ids)), id, s.moveOne(ctx, id, to))
	}
	return nil
}

func (s *Store) moveOne(ctx context.Context, id uint64, to string) error {
	m, err := s.DBMedia(ctx, id)
	if err != nil {
		return err
	}
	var hash string
	if err := s.DB.QueryRowContext(ctx, `SELECT sha256 FROM `+s.T("cwmerch_media")+` WHERE id = ?`, id).Scan(&hash); err != nil {
		return err
	}
	if to == StorageS3 {
		key := objectKey(hash, m.Filename)
		if err := s.ObjectStore(ctx).Put(ctx, key, m.ContentType, m.Data); err != nil {
			return err
		}
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_media_objects")+` (media_id, storage, object_key) VALUES (?, ?, ?)`,
			id, StorageS3, key); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+s.T("cwmerch_media")+` SET data = ? WHERE id = ?`, []byte{}, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	key, err := s.mediaObject(ctx, id)
	if err != nil || key == "" {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE `+s.T("cwmerch_media")+` SET data = ? WHERE id = ?`, m.Data, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("cwmerch_media_objects")+` WHERE media_id = ?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_ = s.ObjectStore(ctx).Delete(ctx, key)
	return nil
}

// ------------------------------------------------------------------ WordPress

// WordPressBase is the address of the WordPress the shop came from, while its
// wp-content/uploads is still online: CWMERCH_WORDPRESS_URL, else WordPress'
// own siteurl (then home) option when it isn't cwmerch's address.
func (s *Store) WordPressBase(ctx context.Context) string {
	if u := strings.TrimRight(strings.TrimSpace(s.WordPressURL), "/"); u != "" {
		return u
	}
	for _, opt := range []string{"siteurl", "home"} {
		u := strings.TrimRight(strings.TrimSpace(s.Option(ctx, opt)), "/")
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			continue
		}
		if sameHost(u, s.SiteURL) || sameHost(u, s.APIBase) {
			continue
		}
		return u
	}
	return ""
}

func sameHost(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	return err1 == nil && err2 == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

// UploadRel is the path under wp-content/uploads of a WordPress upload's
// address (or of cwmerch's /v1/media/ for a shared uploads folder).
func UploadRel(u string) (string, bool) {
	for _, marker := range []string{"/wp-content/uploads/", "/v1/media/"} {
		if i := strings.Index(u, marker); i >= 0 {
			rel := u[i+len(marker):]
			if j := strings.IndexAny(rel, "?#"); j >= 0 {
				rel = rel[:j]
			}
			return rel, rel != ""
		}
	}
	return "", false
}

// WordPressSource rewrites a WordPress upload's address to the given
// WordPress (base); any other address is answered unchanged.
func WordPressSource(u, base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if rel, ok := UploadRel(u); ok && base != "" {
		return base + "/wp-content/uploads/" + rel
	}
	return u
}

// localUpload: the file exists in a shared uploads folder (only when one is
// configured, next to a WordPress on the same host).
func (s *Store) localUpload(rel string) bool {
	if s.UploadsDir == "" {
		return false
	}
	full := filepath.Join(s.UploadsDir, filepath.Clean("/"+rel))
	st, err := os.Stat(full)
	return err == nil && !st.IsDir()
}

// hashOf is the hex sha256 of data.
func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

package woo

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Testimonial is a customer's testimonial about the shop (cwmerch_testimonials),
// entered in the back office and shown by the home page's "testimonials"
// section while Displayed. It has nothing to do with the product reviews
// (WooCommerce's comments).
type Testimonial struct {
	ID uint64 `json:"id"`
	// Text is the full testimonial (plain text, line breaks kept).
	Text string `json:"text"`
	// Author is the name shown under it ("Amira B.").
	Author string `json:"author"`
	// Rating is 1 to 5 stars, 0 = none.
	Rating    int       `json:"rating"`
	Displayed bool      `json:"displayed"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TestimonialInput is what the back office sends. Displayed defaults to true
// on a creation and is kept on an update when omitted.
type TestimonialInput struct {
	Text      string `json:"text"`
	Author    string `json:"author"`
	Rating    int    `json:"rating"`
	Displayed *bool  `json:"displayed"`
	Position  *int   `json:"position"`
}

type testimonialData struct {
	Text   string `json:"text"`
	Author string `json:"author"`
}

// Testimonial limits.
const (
	TestimonialMaxText   = 5000
	TestimonialMaxAuthor = 120
)

func (in TestimonialInput) validate() (testimonialData, any, error) {
	d := testimonialData{Text: strings.TrimSpace(strings.ReplaceAll(in.Text, "\r\n", "\n")), Author: strings.Join(strings.Fields(in.Author), " ")}
	if d.Text == "" {
		return d, nil, refuse(http.StatusBadRequest, "errors.testimonialEmpty", "The testimonial has no text")
	}
	if len([]rune(d.Text)) > TestimonialMaxText || len([]rune(d.Author)) > TestimonialMaxAuthor {
		return d, nil, refuse(http.StatusBadRequest, "errors.textTooLong", "The testimonial is too long")
	}
	if in.Rating < 0 || in.Rating > 5 {
		return d, nil, refuse(http.StatusBadRequest, "errors.invalidRating", "The rating must be 1 to 5 stars (0: none)")
	}
	var rating any
	if in.Rating > 0 {
		rating = in.Rating
	}
	return d, rating, nil
}

const testimonialCols = `id, displayed, position, rating, data, created_at, updated_at`

func (s *Store) scanTestimonials(ctx context.Context, where string, args ...any) ([]Testimonial, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+testimonialCols+` FROM `+s.T("cwmerch_testimonials")+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Testimonial{}
	for rows.Next() {
		var t Testimonial
		var displayed int
		var rating sql.NullInt64
		var raw []byte
		if err := rows.Scan(&t.ID, &displayed, &t.Position, &rating, &raw, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		var d testimonialData
		_ = json.Unmarshal(raw, &d)
		t.Text, t.Author, t.Displayed = d.Text, d.Author, displayed != 0
		if rating.Valid {
			t.Rating = int(rating.Int64)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

const testimonialOrder = ` ORDER BY position ASC, id ASC`

// Testimonials lists them for the back office: all of them, or only the
// displayed (displayed "true") or hidden ("false") ones, searched in the text
// and the author.
func (s *Store) Testimonials(ctx context.Context, search, displayed string, page, perPage int) (Paged[Testimonial], error) {
	page, perPage, offset := Page(page, perPage)
	where, args := "1 = 1", []any{}
	switch displayed {
	case "true", "1":
		where += " AND displayed = 1"
	case "false", "0":
		where += " AND displayed = 0"
	}
	for _, word := range strings.Fields(search) {
		where += " AND LOWER(CAST(data AS CHAR)) LIKE ?"
		args = append(args, "%"+likeEscape(strings.ToLower(word))+"%")
	}
	return s.pagedTestimonials(ctx, where, args, page, perPage, offset)
}

// DisplayedTestimonials is what the storefront gets: the displayed ones, in
// order.
func (s *Store) DisplayedTestimonials(ctx context.Context, page, perPage int) (Paged[Testimonial], error) {
	page, perPage, offset := Page(page, perPage)
	return s.pagedTestimonials(ctx, "displayed = 1", nil, page, perPage, offset)
}

func (s *Store) pagedTestimonials(ctx context.Context, where string, args []any, page, perPage, offset int) (Paged[Testimonial], error) {
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("cwmerch_testimonials")+` WHERE `+where, args...).Scan(&total); err != nil {
		return Paged[Testimonial]{}, err
	}
	items, err := s.scanTestimonials(ctx, where+testimonialOrder+` LIMIT ? OFFSET ?`, append(args, perPage, offset)...)
	if err != nil {
		return Paged[Testimonial]{}, err
	}
	return NewPaged(items, total, page, perPage), nil
}

func (s *Store) Testimonial(ctx context.Context, id uint64) (Testimonial, error) {
	ts, err := s.scanTestimonials(ctx, `id = ?`, id)
	if err != nil {
		return Testimonial{}, err
	}
	if len(ts) == 0 {
		return Testimonial{}, ErrNotFound
	}
	return ts[0], nil
}

// SaveTestimonial creates (id 0; at the end of the list unless a position is
// given) or updates a testimonial.
func (s *Store) SaveTestimonial(ctx context.Context, id uint64, in TestimonialInput, by uint64) (Testimonial, error) {
	d, rating, err := in.validate()
	if err != nil {
		return Testimonial{}, err
	}
	raw, _ := json.Marshal(d)
	table := s.T("cwmerch_testimonials")
	if id == 0 {
		displayed := 1
		if in.Displayed != nil && !*in.Displayed {
			displayed = 0
		}
		var position int
		if in.Position != nil {
			position = *in.Position
		} else if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 10 FROM `+table).Scan(&position); err != nil {
			return Testimonial{}, err
		}
		res, err := s.DB.ExecContext(ctx, `INSERT INTO `+table+` (displayed, position, rating, data, created_by, updated_by) VALUES (?, ?, ?, ?, ?, ?)`,
			displayed, position, rating, string(raw), nullIfZero(by), nullIfZero(by))
		if err != nil {
			return Testimonial{}, err
		}
		n, _ := res.LastInsertId()
		return s.Testimonial(ctx, uint64(n))
	}
	cur, err := s.Testimonial(ctx, id)
	if err != nil {
		return Testimonial{}, err
	}
	displayed, position := cur.Displayed, cur.Position
	if in.Displayed != nil {
		displayed = *in.Displayed
	}
	if in.Position != nil {
		position = *in.Position
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE `+table+` SET displayed = ?, position = ?, rating = ?, data = ?, updated_by = ? WHERE id = ?`,
		map[bool]int{true: 1, false: 0}[displayed], position, rating, string(raw), nullIfZero(by), id); err != nil {
		return Testimonial{}, err
	}
	return s.Testimonial(ctx, id)
}

// SetTestimonialDisplayed shows or hides a testimonial (the back office's
// switch).
func (s *Store) SetTestimonialDisplayed(ctx context.Context, id uint64, displayed bool, by uint64) (Testimonial, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE `+s.T("cwmerch_testimonials")+` SET displayed = ?, updated_by = ? WHERE id = ?`,
		map[bool]int{true: 1, false: 0}[displayed], nullIfZero(by), id)
	if err != nil {
		return Testimonial{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Testimonial(ctx, id); err != nil {
			return Testimonial{}, err
		}
	}
	return s.Testimonial(ctx, id)
}

// MoveTestimonial moves a testimonial one place up (delta -1) or down (+1) in
// the order, and numbers them all again (10, 20, ...) so that equal positions
// can't block a move.
func (s *Store) MoveTestimonial(ctx context.Context, id uint64, delta int) error {
	table := s.T("cwmerch_testimonials")
	return s.DB.InTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM `+table+testimonialOrder+` FOR UPDATE`)
		if err != nil {
			return err
		}
		ids := []uint64{}
		for rows.Next() {
			var v uint64
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		at := -1
		for i, v := range ids {
			if v == id {
				at = i
			}
		}
		if at < 0 {
			return ErrNotFound
		}
		to := at + delta
		if to < 0 || to >= len(ids) {
			return nil
		}
		ids[at], ids[to] = ids[to], ids[at]
		for i, v := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET position = ? WHERE id = ? AND position <> ?`, (i+1)*10, v, (i+1)*10); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DeleteTestimonial(ctx context.Context, id uint64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM `+s.T("cwmerch_testimonials")+` WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

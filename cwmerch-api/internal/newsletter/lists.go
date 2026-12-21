package newsletter

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"cwmerch-api/internal/woo"
)

// List is a mailing list.
type List struct {
	ID uint64 `json:"id"`
	// SystemKey marks a built-in list: "customers" (automatic, read-only
	// members) or "newsletter" (the storefront form's); "" otherwise.
	SystemKey   string `json:"systemKey"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Subscribed counts its subscribed members (who a campaign reaches),
	// Members all of them.
	Subscribed int64     `json:"subscribed"`
	Members    int64     `json:"members"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// ListInput is what the back office sends for a list.
type ListInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Service) scanLists(ctx context.Context, where string, args ...any) ([]List, error) {
	members, subs := s.t("cwmerch_mail_list_members"), s.t("cwmerch_mail_subscribers")
	rows, err := s.db().QueryContext(ctx, `SELECT l.id, COALESCE(l.system_key, ''), l.name, l.description, l.created_at, l.updated_at,
		(SELECT COUNT(*) FROM `+members+` m JOIN `+subs+` su ON su.id = m.subscriber_id WHERE m.list_id = l.id AND su.status = 'subscribed'),
		(SELECT COUNT(*) FROM `+members+` m WHERE m.list_id = l.id)
		FROM `+s.t("cwmerch_mail_lists")+` l WHERE `+where+` ORDER BY CASE WHEN l.system_key IS NULL THEN 1 ELSE 0 END, l.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []List{}
	for rows.Next() {
		var l List
		if err := rows.Scan(&l.ID, &l.SystemKey, &l.Name, &l.Description, &l.CreatedAt, &l.UpdatedAt, &l.Subscribed, &l.Members); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Lists is every list, the built-in ones first.
func (s *Service) Lists(ctx context.Context) ([]List, error) { return s.scanLists(ctx, "1 = 1") }

// List is one list.
func (s *Service) List(ctx context.Context, id uint64) (List, error) {
	ls, err := s.scanLists(ctx, "l.id = ?", id)
	if err != nil {
		return List{}, err
	}
	if len(ls) == 0 {
		return List{}, woo.ErrNotFound
	}
	return ls[0], nil
}

func (s *Service) systemList(ctx context.Context, key string) (uint64, error) {
	var id uint64
	err := s.db().QueryRowContext(ctx, `SELECT id FROM `+s.t("cwmerch_mail_lists")+` WHERE system_key = ?`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		// removed by hand: created again
		res, err := s.db().ExecContext(ctx, `INSERT INTO `+s.t("cwmerch_mail_lists")+` (system_key, name, description) VALUES (?, ?, '')`,
			key, map[string]string{ListCustomers: "Customers", ListNewsletter: "Newsletter"}[key])
		if err != nil {
			return 0, err
		}
		n, _ := res.LastInsertId()
		return uint64(n), nil
	}
	return id, err
}

// SaveList creates (id 0) or renames a list.
func (s *Service) SaveList(ctx context.Context, id uint64, in ListInput, by uint64) (List, error) {
	name, desc := cut(in.Name, 190), cut(in.Description, 500)
	if name == "" {
		return List{}, refuse(http.StatusBadRequest, "errors.listNameRequired", "The list needs a name")
	}
	table := s.t("cwmerch_mail_lists")
	if id == 0 {
		res, err := s.db().ExecContext(ctx, `INSERT INTO `+table+` (name, description, created_by) VALUES (?, ?, ?)`, name, desc, nullIfZero(by))
		if err != nil {
			return List{}, err
		}
		n, _ := res.LastInsertId()
		return s.List(ctx, uint64(n))
	}
	if _, err := s.List(ctx, id); err != nil {
		return List{}, err
	}
	if _, err := s.db().ExecContext(ctx, `UPDATE `+table+` SET name = ?, description = ? WHERE id = ?`, name, desc, id); err != nil {
		return List{}, err
	}
	return s.List(ctx, id)
}

// DeleteList removes a list and its memberships (not the subscribers);
// the built-in lists stay.
func (s *Service) DeleteList(ctx context.Context, id uint64) error {
	l, err := s.List(ctx, id)
	if err != nil {
		return err
	}
	if l.SystemKey != "" {
		return refuse(http.StatusBadRequest, "errors.listBuiltIn", "A built-in list can't be deleted")
	}
	_, err = s.db().ExecContext(ctx, `DELETE FROM `+s.t("cwmerch_mail_lists")+` WHERE id = ?`, id)
	return err
}

// existingLists keeps the ids of ids that are lists, in order, without
// duplicates (and without the customers list when manual is set: its
// members are the job's).
func (s *Service) existingLists(ctx context.Context, ids []uint64, manual bool) ([]uint64, error) {
	all, err := s.Lists(ctx)
	if err != nil {
		return nil, err
	}
	known := map[uint64]List{}
	for _, l := range all {
		known[l.ID] = l
	}
	out, seen := []uint64{}, map[uint64]bool{}
	for _, id := range ids {
		l, ok := known[id]
		if !ok || seen[id] || (manual && l.SystemKey == ListCustomers) {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

// Subscriber is an address of the newsletter.
type Subscriber struct {
	ID        uint64 `json:"id"`
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	// UserID is the shop account with this address (0 = none).
	UserID uint64 `json:"userId"`
	// Status: subscribed, unsubscribed or bounced.
	Status string `json:"status"`
	// Source: customer, form, admin or import.
	Source         string     `json:"source"`
	Lists          []uint64   `json:"lists"`
	CreatedAt      time.Time  `json:"createdAt"`
	UnsubscribedAt *time.Time `json:"unsubscribedAt,omitempty"`
	token          string
}

// SubscriberInput is what the back office sends for an address.
type SubscriberInput struct {
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	// Status: subscribed or unsubscribed ("" = subscribed / unchanged).
	Status string `json:"status"`
	// Lists replaces its lists (the customers list aside); nil = unchanged.
	Lists []uint64 `json:"lists"`
}

const subscriberCols = `id, email, first_name, last_name, COALESCE(user_id, 0), status, source, token, created_at, unsubscribed_at`

func (s *Service) scanSubscribers(ctx context.Context, where string, args ...any) ([]Subscriber, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT `+subscriberCols+` FROM `+s.t("cwmerch_mail_subscribers")+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []Subscriber{}
	for rows.Next() {
		var x Subscriber
		var unsub sql.NullTime
		if err := rows.Scan(&x.ID, &x.Email, &x.FirstName, &x.LastName, &x.UserID, &x.Status, &x.Source, &x.token, &x.CreatedAt, &unsub); err != nil {
			rows.Close()
			return nil, err
		}
		if unsub.Valid {
			t := unsub.Time
			x.UnsubscribedAt = &t
		}
		x.Lists = []uint64{}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	ids, at := make([]any, len(out)), map[uint64]int{}
	for i, x := range out {
		ids[i], at[x.ID] = x.ID, i
	}
	mrows, err := s.db().QueryContext(ctx, `SELECT subscriber_id, list_id FROM `+s.t("cwmerch_mail_list_members")+
		` WHERE subscriber_id IN (`+placeholders(len(ids))+`) ORDER BY list_id`, ids...)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var sub, list uint64
		if err := mrows.Scan(&sub, &list); err != nil {
			return nil, err
		}
		out[at[sub]].Lists = append(out[at[sub]].Lists, list)
	}
	return out, mrows.Err()
}

// Subscribers lists the addresses, newest first: of one list (0 = all), of
// one status ("" = all), every word of search in the address or the name.
func (s *Service) Subscribers(ctx context.Context, listID uint64, status, search string, page, perPage int) (woo.Paged[Subscriber], error) {
	page, perPage, offset := woo.Page(page, perPage)
	where, args := "1 = 1", []any{}
	if listID != 0 {
		where += ` AND EXISTS (SELECT 1 FROM ` + s.t("cwmerch_mail_list_members") + ` m WHERE m.subscriber_id = id AND m.list_id = ?)`
		args = append(args, listID)
	}
	switch status {
	case StatusSubscribed, StatusUnsubscribed, StatusBounced:
		where += " AND status = ?"
		args = append(args, status)
	}
	for _, w := range strings.Fields(strings.ToLower(search)) {
		like := "%" + likeEscape(w) + "%"
		where += " AND (LOWER(email) LIKE ? OR LOWER(first_name) LIKE ? OR LOWER(last_name) LIKE ?)"
		args = append(args, like, like, like)
	}
	var total int64
	if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.t("cwmerch_mail_subscribers")+` WHERE `+where, args...).Scan(&total); err != nil {
		return woo.Paged[Subscriber]{}, err
	}
	items, err := s.scanSubscribers(ctx, where+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, perPage, offset)...)
	if err != nil {
		return woo.Paged[Subscriber]{}, err
	}
	return woo.NewPaged(items, total, page, perPage), nil
}

// Subscriber is one address.
func (s *Service) Subscriber(ctx context.Context, id uint64) (Subscriber, error) {
	xs, err := s.scanSubscribers(ctx, "id = ?", id)
	if err != nil {
		return Subscriber{}, err
	}
	if len(xs) == 0 {
		return Subscriber{}, woo.ErrNotFound
	}
	return xs[0], nil
}

func (s *Service) subscriberByEmail(ctx context.Context, email string) (Subscriber, bool, error) {
	xs, err := s.scanSubscribers(ctx, "email = ?", email)
	if err != nil || len(xs) == 0 {
		return Subscriber{}, false, err
	}
	return xs[0], true, nil
}

// SaveSubscriber creates (id 0) or edits an address from the back office.
func (s *Service) SaveSubscriber(ctx context.Context, id uint64, in SubscriberInput) (Subscriber, error) {
	email := normEmail(in.Email)
	if email == "" {
		return Subscriber{}, refuse(http.StatusBadRequest, "errors.invalidEmail", "Invalid email address")
	}
	status := in.Status
	switch status {
	case "", StatusSubscribed, StatusUnsubscribed, StatusBounced:
	default:
		return Subscriber{}, refuse(http.StatusBadRequest, "errors.invalidStatus", "Unknown status: "+status)
	}
	table := s.t("cwmerch_mail_subscribers")
	first, last := cut(in.FirstName, 120), cut(in.LastName, 120)
	if other, found, err := s.subscriberByEmail(ctx, email); err != nil {
		return Subscriber{}, err
	} else if found && other.ID != id {
		return Subscriber{}, refuse(http.StatusConflict, "errors.subscriberExists", "This address is already a subscriber")
	}
	if id == 0 {
		if status == "" {
			status = StatusSubscribed
		}
		res, err := s.db().ExecContext(ctx, `INSERT INTO `+table+` (email, first_name, last_name, status, source, token, unsubscribed_at) VALUES (?, ?, ?, ?, 'admin', ?, ?)`,
			email, first, last, status, newToken(), unsubscribedAt(status))
		if err != nil {
			return Subscriber{}, err
		}
		n, _ := res.LastInsertId()
		id = uint64(n)
	} else {
		cur, err := s.Subscriber(ctx, id)
		if err != nil {
			return Subscriber{}, err
		}
		if status == "" {
			status = cur.Status
		}
		q := `UPDATE ` + table + ` SET email = ?, first_name = ?, last_name = ?, status = ? WHERE id = ?`
		args := []any{email, first, last, status, id}
		if status != cur.Status {
			q = `UPDATE ` + table + ` SET email = ?, first_name = ?, last_name = ?, status = ?, unsubscribed_at = ? WHERE id = ?`
			args = []any{email, first, last, status, unsubscribedAt(status), id}
		}
		if _, err := s.db().ExecContext(ctx, q, args...); err != nil {
			return Subscriber{}, err
		}
		if status != StatusSubscribed {
			if err := s.skipPending(ctx, id); err != nil {
				return Subscriber{}, err
			}
		}
	}
	if in.Lists != nil {
		if err := s.setLists(ctx, id, in.Lists); err != nil {
			return Subscriber{}, err
		}
	}
	return s.Subscriber(ctx, id)
}

func unsubscribedAt(status string) any {
	if status == StatusSubscribed {
		return nil
	}
	return time.Now().UTC()
}

// setLists replaces an address' lists, the customers list aside.
func (s *Service) setLists(ctx context.Context, id uint64, lists []uint64) error {
	ids, err := s.existingLists(ctx, lists, true)
	if err != nil {
		return err
	}
	customers, err := s.systemList(ctx, ListCustomers)
	if err != nil {
		return err
	}
	members := s.t("cwmerch_mail_list_members")
	if _, err := s.db().ExecContext(ctx, `DELETE FROM `+members+` WHERE subscriber_id = ? AND list_id <> ?`, id, customers); err != nil {
		return err
	}
	for _, l := range ids {
		if _, err := s.db().ExecContext(ctx, `INSERT IGNORE INTO `+members+` (list_id, subscriber_id) VALUES (?, ?)`, l, id); err != nil {
			return err
		}
	}
	return nil
}

// skipPending drops an address from the campaigns still sending.
func (s *Service) skipPending(ctx context.Context, subscriberID uint64) error {
	_, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_queue")+` SET status = 'skipped', error = 'unsubscribed' WHERE subscriber_id = ? AND status = 'pending'`, subscriberID)
	return err
}

// DeleteSubscriber removes an address (its lists and queued emails too).
func (s *Service) DeleteSubscriber(ctx context.Context, id uint64) error {
	res, err := s.db().ExecContext(ctx, `DELETE FROM `+s.t("cwmerch_mail_subscribers")+` WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return woo.ErrNotFound
	}
	return nil
}

// ImportResult says what an import did.
type ImportResult struct {
	Added int `json:"added"`
	// Updated counts known addresses whose name fields the import refreshed.
	Updated  int      `json:"updated"`
	Existing int      `json:"existing"`
	Invalid  []string `json:"invalid"`
}

// MaxImportLines caps one import.
const MaxImportLines = 50000

// Import adds pasted addresses to a list, one per line: "email", or
// "email, first name, last name" (comma, semicolon or tab). An address
// already known keeps its status (an unsubscribed one is not subscribed
// again) and joins the list; its name fields are refreshed. It splits the
// text into rows and delegates to ImportRows.
func (s *Service) Import(ctx context.Context, listID uint64, text string) (ImportResult, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	rows := make([][]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
		for i := range parts {
			parts[i] = strings.Trim(parts[i], `"' `)
		}
		rows = append(rows, parts)
	}
	return s.ImportRows(ctx, listID, rows)
}

// importCols maps a parsed sheet/CSV to columns: email + optional first/last.
type importCols struct{ email, first, last int }

func normHeaderCell(v string) string {
	v = strings.ToLower(strings.TrimSpace(strings.Trim(v, `"' `)))
	return strings.NewReplacer(" ", "", "_", "", "-", "", "é", "e", "è", "e").Replace(v)
}

// detectHeader returns the column mapping if the first row looks like a header
// (it has an "email" cell), else positional defaults (email, first, last) and
// false.
func detectHeader(first []string) (importCols, bool) {
	c := importCols{email: 0, first: 1, last: 2}
	hasEmail := false
	for i, cell := range first {
		switch normHeaderCell(cell) {
		case "email", "mail", "courriel", "emailaddress", "adresseemail":
			c.email, hasEmail = i, true
		case "firstname", "first", "prenom", "givenname":
			c.first = i
		case "lastname", "last", "name", "nom", "surname", "familyname":
			c.last = i
		}
	}
	return c, hasEmail
}

// ImportRows adds parsed rows (email + optional first/last) to a list. The
// first row is treated as a header when it carries an "email" column (so a CSV
// exported with headers re-imports cleanly), otherwise columns are positional
// (email, first name, last name). An address already known keeps its status
// (never re-subscribed) and joins the list; its name fields are refreshed from
// the import's non-empty values.
func (s *Service) ImportRows(ctx context.Context, listID uint64, rows [][]string) (ImportResult, error) {
	res := ImportResult{Invalid: []string{}}
	ids, err := s.existingLists(ctx, []uint64{listID}, true)
	if err != nil {
		return res, err
	}
	if len(ids) == 0 {
		return res, refuse(http.StatusBadRequest, "errors.invalidList", "Choose a list (not the customers one)")
	}
	if len(rows) > MaxImportLines {
		return res, refuse(http.StatusBadRequest, "errors.tooManyLines", "Too many lines (50 000 at most)")
	}
	cols := importCols{email: 0, first: 1, last: 2}
	start := 0
	if len(rows) > 0 {
		if c, isHeader := detectHeader(rows[0]); isHeader {
			cols, start = c, 1
		}
	}
	at := func(row []string, i int) string {
		if i < 0 || i >= len(row) {
			return ""
		}
		return strings.Trim(row[i], `"' `)
	}
	memberTable := s.t("cwmerch_mail_list_members")
	seen := map[string]bool{}
	for _, row := range rows[start:] {
		if len(row) == 0 {
			continue
		}
		email := normEmail(at(row, cols.email))
		if email == "" {
			if raw := strings.TrimSpace(strings.Join(row, " ")); raw != "" && len(res.Invalid) < 200 {
				res.Invalid = append(res.Invalid, cut(raw, 120))
			}
			continue
		}
		if seen[email] {
			continue
		}
		seen[email] = true
		first, last := cut(at(row, cols.first), 120), cut(at(row, cols.last), 120)
		x, found, err := s.subscriberByEmail(ctx, email)
		if err != nil {
			return res, err
		}
		id := x.ID
		if found {
			res.Existing++
			// Dedup + update: refresh the name fields when the import provides a
			// non-empty value (each field keeps its current value otherwise). The
			// status is never changed by an import.
			nf, nl := x.FirstName, x.LastName
			if first != "" {
				nf = first
			}
			if last != "" {
				nl = last
			}
			if nf != x.FirstName || nl != x.LastName {
				if _, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_subscribers")+` SET first_name = ?, last_name = ? WHERE id = ?`, nf, nl, id); err != nil {
					return res, err
				}
				res.Updated++
			}
		} else {
			r, err := s.db().ExecContext(ctx, `INSERT INTO `+s.t("cwmerch_mail_subscribers")+` (email, first_name, last_name, status, source, token) VALUES (?, ?, ?, 'subscribed', 'import', ?)`,
				email, first, last, newToken())
			if err != nil {
				return res, err
			}
			n, _ := r.LastInsertId()
			id = uint64(n)
			res.Added++
		}
		if _, err := s.db().ExecContext(ctx, `INSERT IGNORE INTO `+memberTable+` (list_id, subscriber_id) VALUES (?, ?)`, ids[0], id); err != nil {
			return res, err
		}
	}
	return res, nil
}

// Subscribe is the storefront form: the address joins the newsletter list,
// subscribed (again, if it had unsubscribed: it asked for it).
func (s *Service) Subscribe(ctx context.Context, emailAddr, firstName, ip string) error {
	email := normEmail(emailAddr)
	if email == "" {
		return refuse(http.StatusBadRequest, "errors.invalidEmail", "Invalid email address")
	}
	list, err := s.systemList(ctx, ListNewsletter)
	if err != nil {
		return err
	}
	x, found, err := s.subscriberByEmail(ctx, email)
	if err != nil {
		return err
	}
	id := x.ID
	if !found {
		r, err := s.db().ExecContext(ctx, `INSERT IGNORE INTO `+s.t("cwmerch_mail_subscribers")+` (email, first_name, status, source, token, ip) VALUES (?, ?, 'subscribed', 'form', ?, ?)`,
			email, cut(firstName, 120), newToken(), cut(ip, 45))
		if err != nil {
			return err
		}
		n, _ := r.LastInsertId()
		id = uint64(n)
		if id == 0 { // inserted meanwhile
			if x, _, err = s.subscriberByEmail(ctx, email); err != nil {
				return err
			}
			id = x.ID
		}
	} else if x.Status != StatusSubscribed {
		if _, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_subscribers")+` SET status = 'subscribed', unsubscribed_at = NULL, ip = ? WHERE id = ?`, cut(ip, 45), id); err != nil {
			return err
		}
	}
	_, err = s.db().ExecContext(ctx, `INSERT IGNORE INTO `+s.t("cwmerch_mail_list_members")+` (list_id, subscriber_id) VALUES (?, ?)`, list, id)
	return err
}

// ByToken is the address of an unsubscribe link.
func (s *Service) ByToken(ctx context.Context, token string) (Subscriber, error) {
	token = strings.TrimSpace(token)
	if len(token) < 16 {
		return Subscriber{}, woo.ErrNotFound
	}
	xs, err := s.scanSubscribers(ctx, "token = ?", token)
	if err != nil {
		return Subscriber{}, err
	}
	if len(xs) == 0 {
		return Subscriber{}, woo.ErrNotFound
	}
	return xs[0], nil
}

// Unsubscribe is the link of every email: no campaign reaches the address
// any more (its queued emails are dropped).
func (s *Service) Unsubscribe(ctx context.Context, token string) (Subscriber, error) {
	x, err := s.ByToken(ctx, token)
	if err != nil {
		return x, err
	}
	if x.Status == StatusSubscribed {
		if _, err := s.db().ExecContext(ctx, `UPDATE `+s.t("cwmerch_mail_subscribers")+` SET status = 'unsubscribed', unsubscribed_at = ? WHERE id = ?`, time.Now().UTC(), x.ID); err != nil {
			return x, err
		}
		x.Status = StatusUnsubscribed
	}
	return x, s.skipPending(ctx, x.ID)
}

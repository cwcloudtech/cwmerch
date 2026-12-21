package newsletter

import (
	"context"
	"strings"
)

// SyncResult says what a customers sync did.
type SyncResult struct {
	// Customers: the shop's customer addresses found; Added: new
	// subscribers; Joined: addresses added to the customers list.
	Customers int `json:"customers"`
	Added     int `json:"added"`
	Joined    int `json:"joined"`
}

type customer struct {
	email, first, last string
	userID             uint64
}

// SyncCustomers fills the "customers" list with the shop's customers: the
// accounts (not the staff) and the guest orders' addresses (WooCommerce's
// wc_customer_lookup). A new address is subscribed; a known one keeps its
// status, so an unsubscribed customer stays unsubscribed.
func (s *Service) SyncCustomers(ctx context.Context) (SyncResult, error) {
	var res SyncResult
	list, err := s.systemList(ctx, ListCustomers)
	if err != nil {
		return res, err
	}
	found := map[string]customer{}
	add := func(c customer) {
		c.email = normEmail(c.email)
		if c.email == "" {
			return
		}
		cur, ok := found[c.email]
		if !ok {
			found[c.email] = c
			return
		}
		if cur.first == "" && cur.last == "" {
			cur.first, cur.last = c.first, c.last
		}
		if cur.userID == 0 {
			cur.userID = c.userID
		}
		found[c.email] = cur
	}
	rows, err := s.db().QueryContext(ctx, `SELECT email, first_name, last_name, COALESCE(user_id, 0) FROM `+s.t("wc_customer_lookup")+
		` WHERE email IS NOT NULL AND email <> ''`)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var c customer
		if err := rows.Scan(&c.email, &c.first, &c.last, &c.userID); err != nil {
			rows.Close()
			return res, err
		}
		add(c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	um := s.t("usermeta")
	rows, err = s.db().QueryContext(ctx, `SELECT u.ID, u.user_email,
		COALESCE((SELECT meta_value FROM `+um+` f WHERE f.user_id = u.ID AND f.meta_key = 'first_name' LIMIT 1), ''),
		COALESCE((SELECT meta_value FROM `+um+` l WHERE l.user_id = u.ID AND l.meta_key = 'last_name' LIMIT 1), '')
		FROM `+s.t("users")+` u WHERE NOT EXISTS (SELECT 1 FROM `+um+` cm WHERE cm.user_id = u.ID AND cm.meta_key = ?
		AND (cm.meta_value LIKE '%"administrator"%' OR cm.meta_value LIKE '%"shop_manager"%'))`, s.db().Raw("capabilities"))
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var c customer
		if err := rows.Scan(&c.userID, &c.email, &c.first, &c.last); err != nil {
			rows.Close()
			return res, err
		}
		add(c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	res.Customers = len(found)

	known, err := s.subscriberIDs(ctx)
	if err != nil {
		return res, err
	}
	subs := s.t("cwmerch_mail_subscribers")
	batch := []customer{}
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		args := []any{}
		for _, c := range batch {
			args = append(args, c.email, cut(c.first, 120), cut(c.last, 120), nullIfZero(c.userID), newToken())
		}
		r, err := s.db().ExecContext(ctx, `INSERT IGNORE INTO `+subs+` (email, first_name, last_name, user_id, status, source, token) VALUES `+
			strings.TrimSuffix(strings.Repeat("(?, ?, ?, ?, 'subscribed', 'customer', ?), ", len(batch)), ", "), args...)
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		res.Added += int(n)
		batch = batch[:0]
		return nil
	}
	for _, c := range found {
		if _, ok := known[c.email]; ok {
			continue
		}
		batch = append(batch, c)
		if len(batch) == 200 {
			if err := flush(); err != nil {
				return res, err
			}
		}
	}
	if err := flush(); err != nil {
		return res, err
	}
	if res.Added > 0 {
		if known, err = s.subscriberIDs(ctx); err != nil {
			return res, err
		}
	}

	members := s.t("cwmerch_mail_list_members")
	in := map[uint64]bool{}
	mrows, err := s.db().QueryContext(ctx, `SELECT subscriber_id FROM `+members+` WHERE list_id = ?`, list)
	if err != nil {
		return res, err
	}
	for mrows.Next() {
		var id uint64
		if err := mrows.Scan(&id); err != nil {
			mrows.Close()
			return res, err
		}
		in[id] = true
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return res, err
	}
	ids := []uint64{}
	for e := range found {
		if id, ok := known[e]; ok && !in[id] {
			ids = append(ids, id)
		}
	}
	for start := 0; start < len(ids); start += 200 {
		part := ids[start:min(start+200, len(ids))]
		args := []any{}
		for _, id := range part {
			args = append(args, list, id)
		}
		r, err := s.db().ExecContext(ctx, `INSERT IGNORE INTO `+members+` (list_id, subscriber_id) VALUES `+
			strings.TrimSuffix(strings.Repeat("(?, ?), ", len(part)), ", "), args...)
		if err != nil {
			return res, err
		}
		n, _ := r.RowsAffected()
		res.Joined += int(n)
	}
	return res, nil
}

func (s *Service) subscriberIDs(ctx context.Context) (map[string]uint64, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, email FROM `+s.t("cwmerch_mail_subscribers"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]uint64{}
	for rows.Next() {
		var id uint64
		var e string
		if err := rows.Scan(&id, &e); err != nil {
			return nil, err
		}
		out[strings.ToLower(e)] = id
	}
	return out, rows.Err()
}

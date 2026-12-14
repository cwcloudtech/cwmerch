package woo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Orders brought from another shop (PrestaShop): written as they were, with
// their dates, totals and status, and none of an order's side effects (no
// email, no stock change, no payment, no event): the history of the shop
// they come from, not new sales. Each carries its source mark
// (ImportSourceKey, "prestashop:<host>/<database>#order<id>"): an import run
// again finds it and updates it instead of adding it twice.

// ImportedLine is an ordered product.
type ImportedLine struct {
	ProductID   uint64 // 0: the product is not in the shop (deleted since): the line keeps its name
	VariationID uint64
	Name        string
	SKU         string
	Quantity    int64
	// Subtotal is the line before the order's discounts, Total after (both
	// without tax); the taxes are on the same amounts
	Subtotal, SubtotalTax float64
	Total, Tax            float64
}

// ImportedTax is one tax of the order (a rate and what it amounted to).
type ImportedTax struct {
	Label       string
	RatePercent float64
	Amount      float64 // on the products
	ShippingTax float64
}

// ImportedDiscount is a voucher used on the order.
type ImportedDiscount struct {
	Code   string
	Amount float64 // without tax
	Tax    float64
}

// ImportedNote is a note of the order's history (a status change...).
type ImportedNote struct {
	At   time.Time
	Text string
}

// ImportedOrder is an order to write as it was.
type ImportedOrder struct {
	Source       string // its source mark (required)
	Status       string // pending, on-hold, processing, completed, cancelled, refunded, failed
	Currency     string
	CreatedAt    time.Time
	PaidAt       *time.Time
	CompletedAt  *time.Time
	CustomerID   uint64 // 0: a guest
	CustomerNote string
	Billing      Address
	Shipping     Address
	// PaymentMethod is the gateway's id (bacs, cheque, cod...: as is when
	// cwmerch has no such gateway), PaymentTitle what the customer chose
	PaymentMethod, PaymentTitle string
	TransactionID               string
	PricesIncludeTax            bool
	Lines                       []ImportedLine
	ShippingLabel               string
	ShippingTotal, ShippingTax  float64
	Discounts                   []ImportedDiscount
	DiscountTotal, DiscountTax  float64
	Taxes                       []ImportedTax
	TotalTax, Total             float64
	// Notes are written when the order is created (its history), with
	// their own dates
	Notes []ImportedNote
	// Meta are extra order meta written as they are ("_cwmerch_import_ref"...)
	Meta map[string]string
}

// stockTaken tells the statuses for which the shop the order comes from
// took the products from its stock: cwmerch gives them back if the order is
// later cancelled there (the stock imported is already net of them).
func stockTaken(status string) bool {
	switch status {
	case "processing", "completed", "on-hold":
		return true
	}
	return false
}

// OrderIDByImportSource is the order an import made from this source, 0 if
// none.
func (s *Store) OrderIDByImportSource(ctx context.Context, source string) (uint64, error) {
	if strings.TrimSpace(source) == "" {
		return 0, nil
	}
	hpos, _ := s.HPOS(ctx)
	var id uint64
	var err error
	if hpos {
		err = s.DB.QueryRowContext(ctx, `SELECT o.id FROM `+s.T("wc_orders")+` o JOIN `+s.T("wc_orders_meta")+` m ON m.order_id = o.id
			WHERE m.meta_key = ? AND m.meta_value = ? AND o.type = 'shop_order' AND o.status <> 'trash' ORDER BY o.id LIMIT 1`,
			ImportSourceKey, source).Scan(&id)
	} else {
		err = s.DB.QueryRowContext(ctx, `SELECT p.ID FROM `+s.T("posts")+` p JOIN `+s.T("postmeta")+` m ON m.post_id = p.ID
			WHERE m.meta_key = ? AND m.meta_value = ? AND p.post_type = 'shop_order' AND p.post_status <> 'trash' ORDER BY p.ID LIMIT 1`,
			ImportSourceKey, source).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// ImportOrder writes an imported order: created when its source mark is
// not found; else updated (its status, totals, addresses and lines, its
// notes kept) when update, left as is otherwise. It answers the order's id
// and "created", "updated" or "skipped".
func (s *Store) ImportOrder(ctx context.Context, in ImportedOrder, update bool) (uint64, string, error) {
	if strings.TrimSpace(in.Source) == "" {
		return 0, "", errors.New("an imported order needs its source")
	}
	existing, err := s.OrderIDByImportSource(ctx, in.Source)
	if err != nil {
		return 0, "", err
	}
	if existing != 0 && !update {
		return existing, "skipped", nil
	}
	o := Order{ID: existing, Status: orDefault(in.Status, "pending"), Type: "shop_order", Currency: in.Currency, CreatedAt: in.CreatedAt.UTC(),
		PaidAt: in.PaidAt, CompletedAt: in.CompletedAt, CustomerID: in.CustomerID, CustomerNote: in.CustomerNote,
		Billing: in.Billing, Shipping: in.Shipping, PaymentMethod: in.PaymentMethod, PaymentMethodTitle: in.PaymentTitle,
		TransactionID: in.TransactionID, PricesIncludeTax: in.PricesIncludeTax, CreatedVia: "import", OrderKey: "wc_order_" + randomKey(13),
		DiscountTotal: in.DiscountTotal, DiscountTax: in.DiscountTax, ShippingTotal: in.ShippingTotal, ShippingTax: in.ShippingTax,
		TotalTax: in.TotalTax, Total: in.Total, CartHash: randomKey(32),
		// the side effects already happened in the shop it comes from: none here
		StockReduced: stockTaken(in.Status), SalesRecorded: true, CouponsCounted: true, DownloadsGranted: true, NewOrderEmailSent: true,
		Meta: map[string]string{"_cwmerch_source": "import"}}
	o.Shipping.Email = ""
	if existing != 0 {
		if cur, err := s.Order(ctx, existing); err == nil {
			o.OrderKey, o.CartHash = cur.OrderKey, orDefault(cur.CartHash, o.CartHash)
		}
	}
	err = s.DB.InTx(ctx, func(tx *sql.Tx) error {
		if o.ID == 0 {
			id, err := s.allocateOrderID(ctx, tx, "shop_order", 0, o.Status)
			if err != nil {
				return err
			}
			o.ID = id
		} else {
			for _, q := range []string{
				`DELETE FROM ` + s.T("woocommerce_order_itemmeta") + ` WHERE order_item_id IN (SELECT order_item_id FROM ` + s.T("woocommerce_order_items") + ` WHERE order_id = ?)`,
				`DELETE FROM ` + s.T("woocommerce_order_items") + ` WHERE order_id = ?`,
			} {
				if _, err := tx.ExecContext(ctx, q, o.ID); err != nil {
					return err
				}
			}
		}
		if err := s.persistHeader(ctx, tx, &o, existing == 0); err != nil {
			return err
		}
		// persistHeader sets the update time to now: the order's own
		if err := s.importedDates(ctx, tx, o.ID, in.CreatedAt.UTC()); err != nil {
			return err
		}
		meta := map[string]string{ImportSourceKey: in.Source}
		for k, v := range in.Meta {
			meta[k] = v
		}
		if err := s.setOrderMetas(ctx, tx, o.ID, meta); err != nil {
			return err
		}
		empty := lineTaxData(map[uint64]float64{}, map[uint64]float64{})
		for _, l := range in.Lines {
			qty := l.Quantity
			if qty <= 0 {
				qty = 1
			}
			im := [][2]string{{"_product_id", strconv.FormatUint(l.ProductID, 10)}, {"_variation_id", strconv.FormatUint(l.VariationID, 10)},
				{"_qty", strconv.FormatInt(qty, 10)}, {"_tax_class", ""},
				{"_line_subtotal", fmtFloat(l.Subtotal)}, {"_line_subtotal_tax", fmtFloat(l.SubtotalTax)},
				{"_line_total", fmtFloat(l.Total)}, {"_line_tax", fmtFloat(l.Tax)}, {"_line_tax_data", empty}}
			if l.ProductID != 0 && stockTaken(o.Status) {
				// taken from the stock there: given back if cancelled here
				im = append(im, [2]string{"_reduced_stock", strconv.FormatInt(qty, 10)})
			}
			if l.ProductID == 0 && l.SKU != "" {
				im = append(im, [2]string{"SKU", l.SKU}) // shown with the line: the product is no longer there
			}
			if _, err := s.addItem(ctx, tx, o.ID, l.Name, "line_item", im); err != nil {
				return err
			}
		}
		if in.ShippingLabel != "" || in.ShippingTotal != 0 {
			if _, err := s.addItem(ctx, tx, o.ID, orDefault(in.ShippingLabel, "Shipping"), "shipping", [][2]string{{"method_id", "import"},
				{"instance_id", "0"}, {"cost", fmtFloat(in.ShippingTotal)}, {"total_tax", fmtFloat(in.ShippingTax)},
				{"taxes", lineTaxData(map[uint64]float64{}, map[uint64]float64{})}}); err != nil {
				return err
			}
		}
		for _, d := range in.Discounts {
			info := fmt.Sprintf(`[0,%q,"fixed_cart",%s]`, d.Code, fmtFloat(d.Amount))
			if _, err := s.addItem(ctx, tx, o.ID, orDefault(d.Code, "-"), "coupon", [][2]string{{"discount_amount", fmtFloat(d.Amount)},
				{"discount_amount_tax", fmtFloat(d.Tax)}, {"coupon_info", info}}); err != nil {
				return err
			}
		}
		for _, t := range in.Taxes {
			code := strings.ToUpper(strings.Join(strings.Fields(t.Label), "-"))
			if _, err := s.addItem(ctx, tx, o.ID, code, "tax", [][2]string{{"rate_id", "0"}, {"label", t.Label}, {"compound", "0"},
				{"tax_amount", fmtFloat(t.Amount)}, {"shipping_tax_amount", fmtFloat(t.ShippingTax)}, {"rate_code", code},
				{"rate_percent", fmtFloat(t.RatePercent)}}); err != nil {
				return err
			}
		}
		if existing == 0 {
			for _, n := range in.Notes {
				if err := s.addNoteAt(ctx, tx, o.ID, n.Text, n.At); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, "", err
	}
	_ = s.syncAnalytics(ctx, o.ID) // WooCommerce's reports include the history
	if existing != 0 {
		return o.ID, "updated", nil
	}
	return o.ID, "created", nil
}

// importedDates puts the order's own dates back (creation; the last update
// = its creation, persistHeader having set now).
func (s *Store) importedDates(ctx context.Context, tx *sql.Tx, id uint64, created time.Time) error {
	hpos, sync := s.HPOS(ctx)
	if hpos || sync {
		if _, err := tx.ExecContext(ctx, `UPDATE `+s.T("wc_orders")+` SET date_created_gmt = ?, date_updated_gmt = ? WHERE id = ?`, created, created, id); err != nil {
			return err
		}
	}
	local := s.localTime(ctx, created)
	title := "Order &ndash; " + local.Format("January 2, 2006 @ 03:04 PM")
	_, err := tx.ExecContext(ctx, `UPDATE `+s.T("posts")+` SET post_date = ?, post_date_gmt = ?, post_modified = ?, post_modified_gmt = ?, post_title = ?
		WHERE ID = ?`, local, created, local, created, title, id)
	return err
}

// setOrderMetas writes meta as they are, to the order's storage(s).
func (s *Store) setOrderMetas(ctx context.Context, tx *sql.Tx, id uint64, meta map[string]string) error {
	hpos, sync := s.HPOS(ctx)
	if hpos || sync {
		for k, v := range meta {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("wc_orders_meta")+` WHERE order_id = ? AND meta_key = ?`, id, k); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+s.T("wc_orders_meta")+` (order_id, meta_key, meta_value) VALUES (?, ?, ?)`, id, k, v); err != nil {
				return err
			}
		}
	}
	if !hpos || sync {
		return s.setPostMetas(ctx, tx, id, meta)
	}
	return nil
}

// addNoteAt adds a system note dated at (a note of the imported history).
func (s *Store) addNoteAt(ctx context.Context, tx *sql.Tx, orderID uint64, note string, at time.Time) error {
	if at.IsZero() {
		at = now()
	}
	at = at.UTC()
	_, err := tx.ExecContext(ctx, `INSERT INTO `+s.T("comments")+` (comment_post_ID, comment_author, comment_author_email, comment_author_url,
		comment_author_IP, comment_date, comment_date_gmt, comment_content, comment_karma, comment_approved, comment_agent, comment_type, comment_parent, user_id)
		VALUES (?, 'WooCommerce', ?, '', '', ?, ?, ?, 0, '1', 'WooCommerce', 'order_note', 0, 0)`,
		orderID, "woocommerce@"+hostOf(s.SiteURL), s.localTime(ctx, at), at, note)
	return err
}

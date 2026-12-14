package prestashop

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

// The past orders (ps_orders and what goes with them), read by batches of
// orderBatch: their lines (ps_order_detail, with their taxes), vouchers
// (ps_order_cart_rule), status history (ps_order_history), payment and
// addresses. Amounts are taken as they were recorded (never recomputed);
// the status is translated to WooCommerce's.

const orderBatch = 200

// OrderSourceID is an imported order's source mark.
func (r *Reader) OrderSourceID(id int64) string {
	return fmt.Sprintf("prestashop:%s#order%d", r.Label(), id)
}

// OrderCount is the number of the shop's orders.
func (r *Reader) OrderCount(ctx context.Context) int64 {
	var n int64
	_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("orders")+` WHERE id_shop = ?`, r.shop).Scan(&n)
	return n
}

// orderState is a PrestaShop order status.
type orderState struct {
	name                              string
	paid, shipped, delivered, logable bool
}

// gateways are PrestaShop's payment modules with a WooCommerce counterpart.
var gateways = map[string]string{"ps_wirepayment": "bacs", "bankwire": "bacs", "ps_checkpayment": "cheque", "cheque": "cheque",
	"ps_cashondelivery": "cod", "cashondelivery": "cod"}

// wooStatus translates a PrestaShop status (by the shop's own settings,
// then the status' flags).
func (r *Reader) wooStatus(id int64, st orderState, module string, special map[string]int64) string {
	switch {
	case id != 0 && id == special["PS_OS_CANCELED"]:
		return "cancelled"
	case id != 0 && id == special["PS_OS_REFUND"]:
		return "refunded"
	case id != 0 && id == special["PS_OS_ERROR"]:
		return "failed"
	case st.delivered || st.shipped:
		return "completed"
	case st.paid:
		return "processing"
	case st.logable || gateways[module] != "":
		return "on-hold" // validated, the payment awaited (cheque, wire, cash on delivery)
	}
	return "pending"
}

// location is the shop's time zone (its dates are local).
func (r *Reader) location(ctx context.Context) *time.Location {
	if tz := strings.TrimSpace(r.config(ctx, "PS_TIMEZONE")); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.UTC
}

func localDate(s string, loc *time.Location) (time.Time, bool) {
	if s == "" || s < "1000-01-01" {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

type orderRow struct {
	id, customer, currency, delivery, invoice, state, carrier   int64
	reference, module, payment, email, currencyISO, carrierName string
	discountsIncl, discountsExcl, paidIncl, paidExcl            float64
	shippingIncl, shippingExcl, carrierRate                     float64
	created                                                     string
}

// Orders streams the shop's orders, oldest first.
func (r *Reader) Orders(ctx context.Context, fn func(shopify.Order) error) error {
	loc := r.location(ctx)
	special := map[string]int64{}
	for _, k := range []string{"PS_OS_CANCELED", "PS_OS_REFUND", "PS_OS_ERROR"} {
		special[k] = r.configInt(ctx, k, 0)
	}
	states, err := r.orderStates(ctx)
	if err != nil {
		return err
	}
	combos := map[int64]map[int64][]string{} // product → combination → option values
	last := int64(0)
	for {
		rows, err := r.db.QueryContext(ctx, `SELECT o.id_order, COALESCE(o.reference, ''), o.id_customer, o.id_currency, o.id_address_delivery,
			o.id_address_invoice, o.current_state, o.id_carrier, COALESCE(o.module, ''), COALESCE(o.payment, ''), COALESCE(c.email, ''),
			COALESCE(cu.iso_code, ''), COALESCE(ca.name, ''), o.total_discounts_tax_incl, o.total_discounts_tax_excl, o.total_paid_tax_incl,
			o.total_paid_tax_excl, o.total_shipping_tax_incl, o.total_shipping_tax_excl, COALESCE(o.carrier_tax_rate, 0),
			CAST(o.date_add AS CHAR)
			FROM `+r.t("orders")+` o
			LEFT JOIN `+r.t("customer")+` c ON c.id_customer = o.id_customer
			LEFT JOIN `+r.t("currency")+` cu ON cu.id_currency = o.id_currency
			LEFT JOIN `+r.t("carrier")+` ca ON ca.id_carrier = o.id_carrier
			WHERE o.id_shop = ? AND o.id_order > ? ORDER BY o.id_order LIMIT ?`, r.shop, last, orderBatch)
		if err != nil {
			return err
		}
		batch := []orderRow{}
		for rows.Next() {
			var o orderRow
			if err := rows.Scan(&o.id, &o.reference, &o.customer, &o.currency, &o.delivery, &o.invoice, &o.state, &o.carrier, &o.module,
				&o.payment, &o.email, &o.currencyISO, &o.carrierName, &o.discountsIncl, &o.discountsExcl, &o.paidIncl, &o.paidExcl,
				&o.shippingIncl, &o.shippingExcl, &o.carrierRate, &o.created); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, o)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		last = batch[len(batch)-1].id
		out, err := r.orderBatch(ctx, batch, states, special, combos, loc)
		if err != nil {
			return err
		}
		for _, o := range out {
			if err := fn(o); err != nil {
				return err
			}
		}
		if len(batch) < orderBatch {
			return nil
		}
	}
}

func (r *Reader) orderStates(ctx context.Context) (map[int64]orderState, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT s.id_order_state, COALESCE(l.name, ''), COALESCE(s.paid, 0), COALESCE(s.shipped, 0),
		COALESCE(s.delivery, 0), COALESCE(s.logable, 0)
		FROM `+r.t("order_state")+` s LEFT JOIN `+r.t("order_state_lang")+` l ON l.id_order_state = s.id_order_state AND l.id_lang = ?`, r.lang)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]orderState{}
	for rows.Next() {
		var id int64
		var s orderState
		if err := rows.Scan(&id, &s.name, &s.paid, &s.shipped, &s.delivered, &s.logable); err != nil {
			return nil, err
		}
		out[id] = s
	}
	return out, rows.Err()
}

// orderBatch completes a batch of orders (lines, taxes, vouchers, history,
// payments, addresses).
func (r *Reader) orderBatch(ctx context.Context, batch []orderRow, states map[int64]orderState, special map[string]int64,
	combos map[int64]map[int64][]string, loc *time.Location) ([]shopify.Order, error) {
	ids := make([]any, len(batch))
	addrIDs := []any{}
	refs := []any{}
	for i, o := range batch {
		ids[i] = o.id
		addrIDs = append(addrIDs, o.delivery, o.invoice)
		if o.reference != "" {
			refs = append(refs, o.reference)
		}
	}
	in := placeholders(len(ids))

	// lines and their taxes
	lines := map[int64][]shopify.OrderLine{}
	rows, err := r.db.QueryContext(ctx, `SELECT d.id_order, d.id_order_detail, d.product_id, d.product_attribute_id, COALESCE(d.product_name, ''),
		COALESCE(d.product_reference, ''), d.product_quantity, d.total_price_tax_excl, d.total_price_tax_incl
		FROM `+r.t("order_detail")+` d WHERE d.id_order IN (`+in+`) ORDER BY d.id_order, d.id_order_detail`, ids...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var order, detail, product, attr, qty int64
		var name, ref string
		var excl, incl float64
		if err := rows.Scan(&order, &detail, &product, &attr, &name, &ref, &qty, &excl, &incl); err != nil {
			rows.Close()
			return nil, err
		}
		l := shopify.OrderLine{Name: name, SKU: ref, Quantity: qty, Subtotal: round2(excl), Total: round2(excl),
			SubtotalTax: round2(incl - excl), Tax: round2(incl - excl)}
		if product > 0 {
			l.ProductSource = r.SourceID(product)
			if attr > 0 {
				if _, ok := combos[product]; !ok {
					combos[product] = map[int64][]string{}
					if cs, err := r.combinations(ctx, product); err == nil {
						for _, c := range cs.list {
							combos[product][c.id] = c.values
						}
					}
				}
				l.Options = combos[product][attr]
			}
		}
		lines[order] = append(lines[order], l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	type rate struct {
		label   string
		percent float64
		amount  float64
	}
	taxes := map[int64][]*rate{}
	rows, err = r.db.QueryContext(ctx, `SELECT d.id_order, t.id_tax, COALESCE(tl.name, ''), t.rate, SUM(dt.total_amount)
		FROM `+r.t("order_detail_tax")+` dt JOIN `+r.t("order_detail")+` d ON d.id_order_detail = dt.id_order_detail
		JOIN `+r.t("tax")+` t ON t.id_tax = dt.id_tax
		LEFT JOIN `+r.t("tax_lang")+` tl ON tl.id_tax = t.id_tax AND tl.id_lang = ?
		WHERE d.id_order IN (`+in+`) GROUP BY d.id_order, t.id_tax, tl.name, t.rate ORDER BY d.id_order, t.id_tax`, append([]any{r.lang}, ids...)...)
	if err != nil && !isMissingTable(err) {
		return nil, err
	}
	if err == nil {
		for rows.Next() {
			var order, tax int64
			var x rate
			if err := rows.Scan(&order, &tax, &x.label, &x.percent, &x.amount); err != nil {
				rows.Close()
				return nil, err
			}
			taxes[order] = append(taxes[order], &x)
		}
		rows.Close()
	}

	// vouchers
	discounts := map[int64][]woo.ImportedDiscount{}
	rows, err = r.db.QueryContext(ctx, `SELECT ocr.id_order, COALESCE(NULLIF(cr.code, ''), ocr.name, ''), ocr.value, ocr.value_tax_excl
		FROM `+r.t("order_cart_rule")+` ocr LEFT JOIN `+r.t("cart_rule")+` cr ON cr.id_cart_rule = ocr.id_cart_rule
		WHERE ocr.id_order IN (`+in+`) ORDER BY ocr.id_order, ocr.id_order_cart_rule`, ids...)
	if err != nil && !isMissingTable(err) {
		return nil, err
	}
	if err == nil {
		for rows.Next() {
			var order int64
			var code string
			var incl, excl float64
			if err := rows.Scan(&order, &code, &incl, &excl); err != nil {
				rows.Close()
				return nil, err
			}
			discounts[order] = append(discounts[order], woo.ImportedDiscount{Code: code, Amount: round2(excl), Tax: round2(incl - excl)})
		}
		rows.Close()
	}

	// status history
	type change struct {
		state int64
		at    time.Time
	}
	history := map[int64][]change{}
	rows, err = r.db.QueryContext(ctx, `SELECT id_order, id_order_state, CAST(date_add AS CHAR) FROM `+r.t("order_history")+`
		WHERE id_order IN (`+in+`) ORDER BY id_order, date_add, id_order_history`, ids...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var order, state int64
		var at string
		if err := rows.Scan(&order, &state, &at); err != nil {
			rows.Close()
			return nil, err
		}
		if t, ok := localDate(at, loc); ok {
			history[order] = append(history[order], change{state, t})
		}
	}
	rows.Close()

	// payments (their transaction id), by order reference
	transactions := map[string]string{}
	if len(refs) > 0 {
		rows, err = r.db.QueryContext(ctx, `SELECT order_reference, COALESCE(transaction_id, '') FROM `+r.t("order_payment")+`
			WHERE order_reference IN (`+placeholders(len(refs))+`) AND COALESCE(transaction_id, '') <> '' ORDER BY id_order_payment`, refs...)
		if err == nil {
			for rows.Next() {
				var ref, tr string
				if rows.Scan(&ref, &tr) == nil && transactions[ref] == "" {
					transactions[ref] = tr
				}
			}
			rows.Close()
		}
	}

	// the customer's message
	messages := map[int64]string{}
	rows, err = r.db.QueryContext(ctx, `SELECT id_order, message FROM `+r.t("message")+` WHERE id_order IN (`+in+`) AND private = 0
		ORDER BY id_order, date_add, id_message`, ids...)
	if err == nil {
		for rows.Next() {
			var order int64
			var msg string
			if rows.Scan(&order, &msg) == nil && messages[order] == "" {
				messages[order] = strings.TrimSpace(msg)
			}
		}
		rows.Close()
	}

	addrs, err := r.addresses(ctx, addrIDs)
	if err != nil {
		return nil, err
	}

	out := make([]shopify.Order, 0, len(batch))
	for _, o := range batch {
		st := states[o.state]
		created, _ := localDate(o.created, loc)
		so := shopify.Order{SourceID: r.OrderSourceID(o.id), Reference: o.reference, StatusLabel: st.name,
			Status: r.wooStatus(o.state, st, o.module, special), Currency: o.currencyISO, CreatedAt: created,
			Email: strings.ToLower(strings.TrimSpace(o.email)), Billing: addrs[o.invoice], Shipping: addrs[o.delivery],
			PaymentMethod: gateways[o.module], PaymentTitle: o.payment, TransactionID: transactions[o.reference],
			CustomerNote: messages[o.id], Lines: lines[o.id], ShippingLabel: o.carrierName,
			ShippingTotal: round2(o.shippingExcl), ShippingTax: round2(o.shippingIncl - o.shippingExcl),
			Discounts: discounts[o.id], DiscountTotal: round2(o.discountsExcl), DiscountTax: round2(o.discountsIncl - o.discountsExcl),
			Total: round2(o.paidIncl), TotalTax: round2(o.paidIncl - o.paidExcl)}
		if so.PaymentMethod == "" {
			so.PaymentMethod = o.module
		}
		so.Billing.Email = so.Email
		if so.ShippingLabel == "" && so.ShippingTotal > 0 {
			so.ShippingLabel = "Shipping"
		}
		// taxes: by rate, the shipping's added to its own rate
		shipTax := so.ShippingTax
		carrierRate := o.carrierRate
		if carrierRate == 0 && shipTax != 0 && o.shippingExcl > 0 {
			carrierRate = round2(shipTax / o.shippingExcl * 100) // not recorded (older versions): from the amounts
		}
		for _, x := range taxes[o.id] {
			t := woo.ImportedTax{Label: x.label, RatePercent: x.percent, Amount: round2(x.amount)}
			if shipTax != 0 && math.Abs(x.percent-carrierRate) < 0.01 {
				t.ShippingTax, shipTax = shipTax, 0
			}
			so.Taxes = append(so.Taxes, t)
		}
		if shipTax != 0 {
			so.Taxes = append(so.Taxes, woo.ImportedTax{Label: fmt.Sprintf("%g%%", carrierRate), RatePercent: carrierRate, ShippingTax: shipTax})
		}
		for _, h := range history[o.id] {
			hs := states[h.state]
			if hs.paid && so.PaidAt == nil {
				t := h.at
				so.PaidAt = &t
			}
			if (hs.delivered || hs.shipped) && so.Status == "completed" && so.CompletedAt == nil {
				t := h.at
				so.CompletedAt = &t
			}
			so.History = append(so.History, woo.ImportedNote{At: h.at, Text: "PrestaShop status: " + orDash(hs.name)})
		}
		if so.CreatedAt.IsZero() && len(history[o.id]) > 0 {
			so.CreatedAt = history[o.id][0].at
		}
		out = append(out, so)
	}
	return out, nil
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// addresses reads addresses by id (deleted ones too: an order keeps its own).
func (r *Reader) addresses(ctx context.Context, ids []any) (map[int64]woo.Address, error) {
	out := map[int64]woo.Address{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT a.id_address, COALESCE(a.firstname, ''), COALESCE(a.lastname, ''), COALESCE(a.company, ''),
		COALESCE(a.address1, ''), COALESCE(a.address2, ''), COALESCE(a.city, ''), COALESCE(a.postcode, ''),
		COALESCE(NULLIF(a.phone_mobile, ''), a.phone, ''), COALESCE(co.iso_code, ''), COALESCE(st.iso_code, '')
		FROM `+r.t("address")+` a
		LEFT JOIN `+r.t("country")+` co ON co.id_country = a.id_country
		LEFT JOIN `+r.t("state")+` st ON st.id_state = a.id_state
		WHERE a.id_address IN (`+placeholders(len(ids))+`)`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var a woo.Address
		var phone sql.NullString
		if err := rows.Scan(&id, &a.FirstName, &a.LastName, &a.Company, &a.Address1, &a.Address2, &a.City, &a.Postcode, &phone,
			&a.Country, &a.State); err != nil {
			return nil, err
		}
		a.Phone = phone.String
		out[id] = a
	}
	return out, rows.Err()
}

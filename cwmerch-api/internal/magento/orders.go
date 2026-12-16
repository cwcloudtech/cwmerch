package magento

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

const orderBatch = 200

// OrderCount is the number of orders of the website's store views.
func (r *Reader) OrderCount(ctx context.Context) int64 {
	inStores, args := in(r.stores)
	var n int64
	_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("sales_order")+` WHERE store_id `+inStores, args...).Scan(&n)
	return n
}

// wooStatus is an order's WooCommerce status from its Magento state.
func wooStatus(state string) string {
	switch state {
	case "canceled":
		return "cancelled"
	case "complete":
		return "completed"
	case "closed":
		return "refunded"
	case "processing":
		return "processing"
	case "holded", "payment_review":
		return "on-hold"
	}
	return "pending" // new, pending_payment
}

// gateway is the WooCommerce payment method of a Magento one.
func gateway(method string) string {
	switch method {
	case "checkmo":
		return "cheque"
	case "banktransfer":
		return "bacs"
	case "cashondelivery":
		return "cod"
	}
	return method
}

type orderRow struct {
	id                                          int64
	increment, state, status, currency, email   string
	first, last, coupon, discountDesc, shipDesc string
	note                                        string
	created                                     time.Time
	grand, tax, shipping, shippingTax, discount float64
	discountTax                                 float64
	paymentMethod, paymentTitle, transaction    string
}

// Orders streams the website's orders, oldest first.
func (r *Reader) Orders(ctx context.Context, fn func(shopify.Order) error) error {
	refs, err := r.variants(ctx)
	if err != nil {
		return err
	}
	labels := map[string]string{}
	if rows, err := r.db.QueryContext(ctx, `SELECT status, label FROM `+r.t("sales_order_status")); err == nil {
		for rows.Next() {
			var s, l string
			if rows.Scan(&s, &l) == nil {
				labels[s] = l
			}
		}
		rows.Close()
	}
	cols := r.columns(ctx, "sales_order")
	opt := func(col, def string) string {
		if cols[col] {
			return "COALESCE(o." + col + ", " + def + ")"
		}
		return def
	}
	inStores, storeArgs := in(r.stores)
	after := int64(0)
	for {
		args := append([]any{after}, storeArgs...)
		args = append(args, orderBatch)
		rows, err := r.db.QueryContext(ctx, `SELECT o.entity_id, COALESCE(o.increment_id, ''), COALESCE(o.state, ''), COALESCE(o.status, ''),
			COALESCE(o.order_currency_code, ''), COALESCE(o.customer_email, ''), COALESCE(o.customer_firstname, ''), COALESCE(o.customer_lastname, ''),
			COALESCE(o.coupon_code, ''), COALESCE(o.discount_description, ''), COALESCE(o.shipping_description, ''), `+opt("customer_note", "''")+`,
			o.created_at, COALESCE(o.grand_total, 0), COALESCE(o.tax_amount, 0), COALESCE(o.shipping_amount, 0), COALESCE(o.shipping_tax_amount, 0),
			COALESCE(o.discount_amount, 0), `+opt("discount_tax_compensation_amount", "0")+`,
			COALESCE(p.method, ''), COALESCE(p.additional_information, ''), COALESCE(p.last_trans_id, '')
			FROM `+r.t("sales_order")+` o LEFT JOIN `+r.t("sales_order_payment")+` p ON p.parent_id = o.entity_id
			WHERE o.entity_id > ? AND o.store_id `+inStores+` ORDER BY o.entity_id LIMIT ?`, args...)
		if err != nil {
			return err
		}
		list := []orderRow{}
		for rows.Next() {
			var o orderRow
			var created sql.NullTime
			var info string
			if err := rows.Scan(&o.id, &o.increment, &o.state, &o.status, &o.currency, &o.email, &o.first, &o.last, &o.coupon, &o.discountDesc,
				&o.shipDesc, &o.note, &created, &o.grand, &o.tax, &o.shipping, &o.shippingTax, &o.discount, &o.discountTax,
				&o.paymentMethod, &info, &o.transaction); err != nil {
				rows.Close()
				return err
			}
			o.created = created.Time
			var add map[string]any
			if json.Unmarshal([]byte(info), &add) == nil {
				if t, ok := add["method_title"].(string); ok {
					o.paymentTitle = t
				}
			}
			list = append(list, o)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(list) == 0 {
			return nil
		}
		after = list[len(list)-1].id
		out, err := r.orderBatch(ctx, list, refs, labels)
		if err != nil {
			return err
		}
		for _, o := range out {
			if err := fn(o); err != nil {
				return err
			}
		}
	}
}

type itemRow struct {
	order, product                        int64
	sku, name, options                    string
	qty, rowTotal, tax, discount, percent float64
}

// attributesInfo are the chosen options of an order item (product_options,
// JSON since 2.2, PHP-serialized before).
func attributesInfo(s string) []string {
	var po struct {
		AttributesInfo []struct {
			Value any `json:"value"`
		} `json:"attributes_info"`
	}
	if json.Unmarshal([]byte(s), &po) != nil {
		return nil
	}
	out := []string{}
	for _, a := range po.AttributesInfo {
		out = append(out, strings.TrimSpace(fmt.Sprint(a.Value)))
	}
	return out
}

func (r *Reader) orderBatch(ctx context.Context, batch []orderRow, refs map[int64]variantInfo, labels map[string]string) ([]shopify.Order, error) {
	ids := []int64{}
	for _, o := range batch {
		ids = append(ids, o.id)
	}
	inIDs, args := in(ids)
	// items (a configurable's child rows left out: the parent row carries
	// the price and the chosen options)
	rows, err := r.db.QueryContext(ctx, `SELECT order_id, COALESCE(product_id, 0), COALESCE(sku, ''), COALESCE(name, ''), COALESCE(product_options, ''),
		COALESCE(qty_ordered, 0), COALESCE(row_total, 0), COALESCE(tax_amount, 0), COALESCE(discount_amount, 0), COALESCE(tax_percent, 0)
		FROM `+r.t("sales_order_item")+` WHERE order_id `+inIDs+` AND parent_item_id IS NULL ORDER BY order_id, item_id`, args...)
	if err != nil {
		return nil, err
	}
	items := map[int64][]itemRow{}
	for rows.Next() {
		var it itemRow
		if err := rows.Scan(&it.order, &it.product, &it.sku, &it.name, &it.options, &it.qty, &it.rowTotal, &it.tax, &it.discount, &it.percent); err != nil {
			rows.Close()
			return nil, err
		}
		items[it.order] = append(items[it.order], it)
	}
	rows.Close()
	// addresses
	addrs := map[int64]map[string]woo.Address{}
	rows, err = r.db.QueryContext(ctx, `SELECT a.parent_id, a.address_type, COALESCE(a.firstname, ''), COALESCE(a.lastname, ''), COALESCE(a.company, ''),
		COALESCE(a.street, ''), COALESCE(a.city, ''), COALESCE(reg.code, a.region, ''), COALESCE(a.postcode, ''), COALESCE(a.country_id, ''),
		COALESCE(a.email, ''), COALESCE(a.telephone, '')
		FROM `+r.t("sales_order_address")+` a LEFT JOIN `+r.t("directory_country_region")+` reg ON reg.region_id = a.region_id
		WHERE a.parent_id `+inIDs, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var typ, street string
		var a woo.Address
		if err := rows.Scan(&id, &typ, &a.FirstName, &a.LastName, &a.Company, &street, &a.City, &a.State, &a.Postcode, &a.Country, &a.Email, &a.Phone); err != nil {
			rows.Close()
			return nil, err
		}
		lines := strings.Split(strings.ReplaceAll(street, "\r", ""), "\n")
		a.Address1 = strings.TrimSpace(lines[0])
		if len(lines) > 1 {
			a.Address2 = strings.TrimSpace(strings.Join(lines[1:], " "))
		}
		if addrs[id] == nil {
			addrs[id] = map[string]woo.Address{}
		}
		addrs[id][typ] = a
	}
	rows.Close()
	// taxes by rate
	type taxSum struct {
		label   string
		percent float64
		amount  float64
	}
	taxes := map[int64][]taxSum{}
	if rows, err = r.db.QueryContext(ctx, `SELECT order_id, COALESCE(NULLIF(title, ''), code, ''), COALESCE(percent, 0), COALESCE(amount, 0)
		FROM `+r.t("sales_order_tax")+` WHERE order_id `+inIDs+` ORDER BY order_id, priority, tax_id`, args...); err == nil {
		for rows.Next() {
			var id int64
			var t taxSum
			if rows.Scan(&id, &t.label, &t.percent, &t.amount) == nil {
				taxes[id] = append(taxes[id], t)
			}
		}
		rows.Close()
	}
	// history
	history := map[int64][]woo.ImportedNote{}
	if rows, err = r.db.QueryContext(ctx, `SELECT parent_id, COALESCE(comment, ''), COALESCE(status, ''), created_at
		FROM `+r.t("sales_order_status_history")+` WHERE parent_id `+inIDs+` ORDER BY parent_id, created_at, entity_id`, args...); err == nil {
		for rows.Next() {
			var id int64
			var comment, status string
			var at sql.NullTime
			if rows.Scan(&id, &comment, &status, &at) == nil {
				text := strings.TrimSpace(stripTags(comment))
				if l := labels[status]; l != "" {
					status = l
				}
				if status != "" {
					text = strings.TrimSpace(status + ": " + text)
				}
				if text != "" {
					history[id] = append(history[id], woo.ImportedNote{At: at.Time, Text: strings.TrimSuffix(text, ":")})
				}
			}
		}
		rows.Close()
	}
	out := make([]shopify.Order, 0, len(batch))
	for _, o := range batch {
		label := labels[o.status]
		if label == "" {
			label = o.status
		}
		so := shopify.Order{SourceID: r.OrderSourceID(o.id), Reference: o.increment, Status: wooStatus(o.state), StatusLabel: label,
			Currency: o.currency, CreatedAt: o.created, Email: strings.ToLower(strings.TrimSpace(o.email)),
			Billing: addrs[o.id]["billing"], Shipping: addrs[o.id]["shipping"], PaymentMethod: gateway(o.paymentMethod), PaymentTitle: o.paymentTitle,
			TransactionID: o.transaction, CustomerNote: strings.TrimSpace(o.note), Total: round2(o.grand), TotalTax: round2(o.tax)}
		if so.Billing.FirstName == "" && so.Billing.LastName == "" {
			so.Billing.FirstName, so.Billing.LastName = o.first, o.last
		}
		so.Billing.Email, so.Shipping.Email = so.Email, ""
		if so.Shipping == (woo.Address{}) && o.shipping == 0 {
			so.Shipping = woo.Address{}
		}
		for _, it := range items[o.id] {
			ref := refs[it.product]
			ol := shopify.OrderLine{Name: strings.TrimSpace(it.name), SKU: strings.TrimSpace(it.sku), Options: attributesInfo(it.options),
				Quantity: int64(math.Round(it.qty)), Subtotal: round2(it.rowTotal), Tax: round2(it.tax)}
			if ref.parent != 0 {
				ol.ProductSource = r.SourceID(ref.parent)
				if len(ref.options) > 0 {
					ol.Options = ref.options
				}
			}
			// the discount, on the tax excluded total (the tax was computed
			// after it); the tax before it in proportion
			ol.Total = round2(math.Max(it.rowTotal-it.discount, 0))
			ol.SubtotalTax = ol.Tax
			if ol.Total > 0 && ol.Subtotal > ol.Total {
				ol.SubtotalTax = round2(ol.Tax * ol.Subtotal / ol.Total)
			}
			if ol.Quantity <= 0 {
				ol.Quantity = 1
			}
			so.Lines = append(so.Lines, ol)
		}
		so.ShippingTotal, so.ShippingTax = round2(o.shipping), round2(o.shippingTax)
		so.ShippingLabel = strings.TrimSpace(o.shipDesc)
		if so.ShippingLabel == "" && so.ShippingTotal > 0 {
			so.ShippingLabel = "Shipping"
		}
		if d := round2(-o.discount); d > 0 {
			code := o.coupon
			if code == "" {
				code = o.discountDesc
			}
			if code == "" {
				code = "Discount"
			}
			// Magento's discount amount may include tax ("apply discount on
			// prices including tax"): the lines' discounts are the reference
			excl := 0.0
			for _, l := range so.Lines {
				excl += l.Subtotal - l.Total
			}
			if excl <= 0 || excl > d {
				excl = d
			}
			tax := 0.0
			for _, l := range so.Lines {
				tax += l.SubtotalTax - l.Tax
			}
			so.Discounts = append(so.Discounts, woo.ImportedDiscount{Code: code, Amount: round2(excl), Tax: round2(math.Max(tax, 0))})
			so.DiscountTotal, so.DiscountTax = round2(excl), round2(math.Max(tax, 0))
		}
		// taxes by rate: the shipping tax given to the rate that has it
		ts := taxes[o.id]
		sort.SliceStable(ts, func(i, j int) bool { return ts[i].percent > ts[j].percent })
		shipLeft := so.ShippingTax
		for _, t := range ts {
			it := woo.ImportedTax{Label: t.label, RatePercent: t.percent, Amount: round2(t.amount)}
			if shipLeft > 0 {
				it.ShippingTax = math.Min(shipLeft, it.Amount)
				it.Amount = round2(it.Amount - it.ShippingTax)
				shipLeft = round2(shipLeft - it.ShippingTax)
			}
			so.Taxes = append(so.Taxes, it)
		}
		so.History = append(so.History, woo.ImportedNote{At: o.created, Text: "Magento: #" + o.increment + " (" + orDash(label) + ")"})
		so.History = append(so.History, history[o.id]...)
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

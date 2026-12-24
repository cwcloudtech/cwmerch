package shopify

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/woo"
)

// Shopify's orders export: one row per ordered product, the order's own
// columns (date, addresses, amounts) on its first row only. It has no product
// or variant id: a line is its name ("Title - Red / M") and its SKU, if any.

// orderSourceID marks an order of the export. Its name ("#1001") is the
// shop's own unique number; the Id column isn't used, a spreadsheet rounds it
// (1.88E+13) and orders would then be taken for one another.
func orderSourceID(name string) string { return "shopify:#order" + strings.TrimPrefix(name, "#") }

// orderDates are the dates of the export ("2026-12-21 20:15:05 +0100"). A
// spreadsheet's (21/12/2026) isn't read: day and month can't be told apart.
var orderDates = []string{"2006-01-02 15:04:05 -0700", "2006-01-02 15:04:05 MST", time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"}

func orderDate(v string) *time.Time {
	for _, layout := range orderDates {
		if t, err := time.Parse(layout, strings.TrimSpace(v)); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

func amount(v string) float64 {
	f, _ := strconv.ParseFloat(number(v), 64)
	return f
}

func cents(f float64) float64 { return math.Round(f*1e4) / 1e4 }

// textCell is a value Shopify starts with an apostrophe to keep its zeros
// ("'8030", "'+216...").
func textCell(v string) string { return strings.TrimSpace(strings.TrimPrefix(v, "'")) }

// orderStatus is WooCommerce's status of a Shopify order. Cash on delivery is
// unpaid until delivered: to prepare, as cwmerch's own orders.
func orderStatus(financial, fulfillment, method string, cancelled bool) string {
	switch financial {
	case "refunded":
		return "refunded"
	case "voided", "expired":
		return "cancelled"
	}
	switch {
	case cancelled:
		return "cancelled"
	case fulfillment == "fulfilled":
		return "completed"
	case financial == "paid" || financial == "partially_refunded" || method == "cod":
		return "processing"
	}
	return "on-hold"
}

// orderGateway is the gateway id of a payment method's name.
func orderGateway(title string) string {
	t := strings.ToLower(title)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case t == "":
		return ""
	case has("cash on delivery", "(cod)", "à la livraison", "a la livraison", "contre remboursement"):
		return "cod"
	case has("bank deposit", "bank transfer", "virement"):
		return "bacs"
	case has("money order", "cheque", "chèque"):
		return "cheque"
	}
	return strings.ReplaceAll(woo.Slugify(title), "-", "_")
}

// orderAddress reads the "billing" or "shipping" columns.
func orderAddress(h header, row []string, prefix string) woo.Address {
	get := func(name string) string { return h.get(row, prefix+" "+name) }
	first, last, _ := strings.Cut(strings.Join(strings.Fields(get("name")), " "), " ")
	a := woo.Address{FirstName: first, LastName: last, Company: get("company"), Address1: get("address1"), Address2: get("address2"),
		City: get("city"), State: textCell(get("province")), Postcode: textCell(get("zip")), Country: strings.ToUpper(get("country")), Phone: textCell(get("phone"))}
	if a.Address1 == "" {
		a.Address1 = get("street")
	}
	return a
}

// csvLine is an ordered product as exported: prices with or without tax, as
// the shop entered them.
type csvLine struct {
	OrderLine
	gross, discount float64
	taxable         bool
}

func parseOrders(h header, rows [][]string) ([]Order, []string) {
	names := []string{}
	byName := map[string][][]string{}
	noName, noDate, uneven := 0, 0, 0
	for _, row := range rows {
		name := h.get(row, "name")
		if name == "" {
			noName++
			continue
		}
		if _, seen := byName[name]; !seen {
			names = append(names, name)
		}
		byName[name] = append(byName[name], row)
	}
	out := make([]Order, 0, len(names))
	for _, name := range names {
		o, ok, even := parseOrder(h, name, byName[name])
		if !ok {
			noDate++
			continue
		}
		if !even {
			uneven++
		}
		out = append(out, o)
	}
	warnings := []string{}
	if noName > 0 {
		warnings = append(warnings, fmt.Sprintf("%d line(s) without an order number skipped", noName))
	}
	if noDate > 0 {
		warnings = append(warnings, fmt.Sprintf("%d order(s) without a readable date skipped: use the file as Shopify made it, not saved again by a spreadsheet", noDate))
	}
	if uneven > 0 {
		warnings = append(warnings, fmt.Sprintf("%d order(s) whose products, shipping and taxes don't add up to their total: imported with Shopify's amounts", uneven))
	}
	return out, warnings
}

var taxRate = regexp.MustCompile(`([0-9]+(?:[.,][0-9]+)?)\s*%`)

// parseOrder reads one order from its rows; ok is false when it has no
// readable date, even when its amounts add up to its total.
func parseOrder(h header, name string, rows [][]string) (o Order, ok, even bool) {
	get := func(names ...string) string {
		for _, row := range rows {
			if v := h.get(row, names...); v != "" {
				return v
			}
		}
		return ""
	}
	created := orderDate(get("created at"))
	if created == nil {
		return o, false, false
	}
	financial, fulfillment := strings.ToLower(get("financial status")), strings.ToLower(get("fulfillment status"))
	cancelled := get("cancelled at")
	o = Order{SourceID: orderSourceID(name), Reference: name, Currency: strings.ToUpper(get("currency")), CreatedAt: *created,
		PaidAt: orderDate(get("paid at")), Email: strings.ToLower(get("email")), CustomerNote: get("notes"),
		PaymentTitle: get("payment method"), TransactionID: get("payment id", "payment references", "payment reference"),
		ShippingLabel: get("shipping method"), ShippingTotal: amount(get("shipping")), Total: amount(get("total"))}
	o.PaymentMethod = orderGateway(o.PaymentTitle)
	o.Status = orderStatus(financial, fulfillment, o.PaymentMethod, cancelled != "")
	labels := []string{}
	for _, l := range []string{financial, fulfillment} {
		if l != "" {
			labels = append(labels, l)
		}
	}
	o.StatusLabel = strings.Join(labels, ", ")
	if o.Status == "completed" {
		if o.CompletedAt = orderDate(get("fulfilled at")); o.CompletedAt == nil {
			o.CompletedAt = created
		}
	}

	// the addresses: a missing one is the other's
	first := rows[0]
	for _, row := range rows {
		if h.get(row, "created at") != "" {
			first = row
			break
		}
	}
	o.Billing, o.Shipping = orderAddress(h, first, "billing"), orderAddress(h, first, "shipping")
	if o.Billing == (woo.Address{}) {
		o.Billing = o.Shipping
	} else if o.Shipping == (woo.Address{}) {
		o.Shipping = o.Billing
	}
	if o.Billing.Phone == "" {
		if o.Billing.Phone = o.Shipping.Phone; o.Billing.Phone == "" {
			o.Billing.Phone = textCell(get("phone"))
		}
	}
	o.Billing.Email = o.Email

	even = orderAmounts(h, rows, get, &o)
	orderHistory(get, &o)
	return o, true, even
}

// orderAmounts fills the lines, discounts and taxes. Shopify's Subtotal is
// what the products cost after every discount, its prices with or without tax
// (told by what adds up to the total); WooCommerce's lines are without tax.
func orderAmounts(h header, rows [][]string, get func(...string) string, o *Order) bool {
	lines := []csvLine{}
	gross, lineDiscounts := 0.0, 0.0
	for _, row := range rows {
		title := h.get(row, "lineitem name")
		if title == "" {
			continue
		}
		l := csvLine{OrderLine: OrderLine{Name: title, SKU: textCell(h.get(row, "lineitem sku")), Quantity: 1},
			discount: amount(h.get(row, "lineitem discount")), taxable: h.get(row, "lineitem taxable") == "" || truthy(h.get(row, "lineitem taxable"))}
		if q := int64(amount(h.get(row, "lineitem quantity"))); q > 0 {
			l.Quantity = q
		}
		l.gross = amount(h.get(row, "lineitem price")) * float64(l.Quantity)
		gross += l.gross
		lineDiscounts += l.discount
		lines = append(lines, l)
	}
	subtotal, taxes := gross-lineDiscounts, amount(get("taxes"))
	if v := get("subtotal"); v != "" {
		subtotal = amount(v)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.011 }
	included := near(subtotal+o.ShippingTotal, o.Total)
	even := included || near(subtotal+o.ShippingTotal+taxes, o.Total)

	// the discount: the lines' own, the rest shared by price
	discount := math.Max(0, cents(gross-subtotal))
	if lineDiscounts > discount+0.011 {
		for i := range lines {
			lines[i].discount = 0
		}
		lineDiscounts = 0
	}
	left := gross - lineDiscounts
	rest := math.Max(0, discount-lineDiscounts)
	base := 0.0 // what the taxes are on
	anyTaxable := false
	for i := range lines {
		l := &lines[i]
		if left > 0 {
			l.discount += rest * (l.gross - l.discount) / left
		}
		l.Total = l.gross - l.discount
		anyTaxable = anyTaxable || l.taxable && l.Total > 0
	}
	for _, l := range lines {
		if l.taxable || !anyTaxable {
			base += l.Total
		}
	}
	for i := range lines {
		l := &lines[i]
		l.Subtotal = l.gross
		if base > 0 && (l.taxable || !anyTaxable) {
			l.Tax = taxes * l.Total / base
			if l.Total > 0 {
				l.SubtotalTax = l.Tax * l.gross / l.Total
			}
		}
		if included {
			l.Total -= l.Tax
			l.Subtotal -= l.SubtotalTax
		}
		o.DiscountTotal += l.Subtotal - l.Total
		o.DiscountTax += l.SubtotalTax - l.Tax
		l.Subtotal, l.SubtotalTax, l.Total, l.Tax = cents(l.Subtotal), cents(l.SubtotalTax), cents(l.Total), cents(l.Tax)
		o.Lines = append(o.Lines, l.OrderLine)
	}
	o.TotalTax = taxes
	o.DiscountTotal, o.DiscountTax = cents(o.DiscountTotal), cents(o.DiscountTax)
	if o.DiscountTotal > 0 {
		o.Discounts = []woo.ImportedDiscount{{Code: get("discount code"), Amount: o.DiscountTotal, Tax: o.DiscountTax}}
	}
	for i := 1; i <= 5; i++ {
		label, value := get(fmt.Sprintf("tax %d name", i)), amount(get(fmt.Sprintf("tax %d value", i)))
		if label == "" || value == 0 {
			continue
		}
		t := woo.ImportedTax{Label: label, Amount: value}
		if m := taxRate.FindStringSubmatch(label); m != nil {
			t.RatePercent = amount(m[1])
		}
		o.Taxes = append(o.Taxes, t)
	}
	if len(o.Taxes) == 0 && taxes > 0 {
		o.Taxes = []woo.ImportedTax{{Label: "Tax", Amount: taxes}}
	}
	return even
}

// orderHistory notes what an order has no place for: refunds, tags, extra
// information, each as the export gives it.
func orderHistory(get func(...string) string, o *Order) {
	note := func(at time.Time, format string, args ...any) {
		o.History = append(o.History, woo.ImportedNote{At: at, Text: fmt.Sprintf(format, args...)})
	}
	if at := get("cancelled at"); at != "" {
		t := o.CreatedAt
		if d := orderDate(at); d != nil {
			t = *d
		}
		note(t, "Cancelled in Shopify (%s).", at)
	}
	if v := amount(get("refunded amount")); v > 0 {
		note(o.CreatedAt, "Refunded in Shopify: %s %s.", get("refunded amount"), o.Currency)
	}
	for _, c := range [][2]string{{"discount code", "Discount code"}, {"tags", "Tags"}, {"note attributes", "Additional details"}} {
		if v := get(c[0]); v != "" {
			note(o.CreatedAt, "%s: %s", c[1], v)
		}
	}
}

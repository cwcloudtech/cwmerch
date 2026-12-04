package handlers

import (
	"fmt"
	"strings"

	"cwmerch-api/internal/notify"
	"cwmerch-api/internal/woo"
)

// notifyOrder posts a placed order to Discord with its detail: customer,
// addresses, lines, shipping, coupons, totals, payment and note. by names who
// placed it (the customer's checkout, or the back-office user).
func notifyOrder(disc *notify.Discord, by string, o woo.Order) {
	notifyDiscord(disc, orderNotice(by, o))
}

func orderNotice(by string, o woo.Order) string {
	var b strings.Builder
	money := func(v float64) string { return fmt.Sprintf("%.2f %s", v, o.Currency) }
	fmt.Fprintf(&b, "[ORDER] :shopping_cart: #%s, status = %s, total = %s, by = %s\n", o.Number, o.Status, money(o.Total), by)
	fmt.Fprintf(&b, "customer: %s\n", contactLine(o.Billing))
	fmt.Fprintf(&b, "billing: %s\n", addressLine(o.Billing))
	if ship := addressLine(o.Shipping); ship != "" && ship != addressLine(o.Billing) {
		fmt.Fprintf(&b, "shipping: %s\n", ship)
	}
	b.WriteString("items:\n")
	for _, li := range o.LineItems {
		sku := ""
		if li.SKU != "" {
			sku = " (" + li.SKU + ")"
		}
		fmt.Fprintf(&b, "- %d × %s%s = %s\n", li.Quantity, li.Name, sku, money(li.Total+li.TotalTax))
	}
	for _, s := range o.ShippingLines {
		fmt.Fprintf(&b, "delivery: %s = %s\n", s.MethodTitle, money(s.Total+s.TotalTax))
	}
	for _, c := range o.CouponLines {
		fmt.Fprintf(&b, "coupon: %s = -%s\n", c.Code, money(c.Discount+c.DiscountTax))
	}
	if o.DiscountTotal > 0 {
		fmt.Fprintf(&b, "discount: -%s\n", money(o.DiscountTotal))
	}
	fmt.Fprintf(&b, "tax: %s, total: %s\n", money(o.TotalTax), money(o.Total))
	payment := o.PaymentMethodTitle
	if o.PaymentMethod != "" && o.PaymentMethod != payment {
		payment = strings.TrimSpace(payment + " (" + o.PaymentMethod + ")")
	}
	if payment != "" {
		fmt.Fprintf(&b, "payment: %s\n", payment)
	}
	if note := strings.TrimSpace(o.CustomerNote); note != "" {
		fmt.Fprintf(&b, "note: %s\n", note)
	}
	return strings.TrimRight(b.String(), "\n")
}

// contactLine is "First Last <email>, phone" without the empty parts.
func contactLine(a woo.Address) string {
	parts := []string{}
	if name := strings.TrimSpace(a.FirstName + " " + a.LastName); name != "" {
		parts = append(parts, name)
	}
	if a.Email != "" {
		parts = append(parts, "<"+a.Email+">")
	}
	line := strings.Join(parts, " ")
	if a.Phone != "" {
		line = strings.TrimPrefix(line+", "+a.Phone, ", ")
	}
	return orDash(line)
}

// addressLine is the postal address on one line, without the empty parts.
func addressLine(a woo.Address) string {
	parts := []string{}
	for _, p := range []string{a.Company, a.Address1, a.Address2, strings.TrimSpace(a.Postcode + " " + a.City), a.State, a.Country} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

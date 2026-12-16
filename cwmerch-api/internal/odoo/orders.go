package odoo

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

const orderBatch = 200

var codePrefixRe = regexp.MustCompile(`^\[[^\]]*\]\s*(.+)$`)

// OrderCount is the number of sales orders to import (confirmed or
// cancelled; quotations are not orders).
func (r *Reader) OrderCount(ctx context.Context) int64 {
	n, err := r.b.counts(ctx, r.m.website)
	if err != nil {
		return 0
	}
	return n.orders
}

// wooStatus is a sales order's WooCommerce status: cancelled, completed
// once invoiced, else processing.
func wooStatus(o orderRow) string {
	switch {
	case o.State == "cancel":
		return "cancelled"
	case o.InvoiceStatus == "invoiced" || o.State == "done":
		return "completed"
	}
	return "processing"
}

var stateLabels = map[string]string{"sale": "Sales Order", "done": "Locked", "cancel": "Cancelled"}

// Orders streams the confirmed and cancelled sales orders, oldest first.
func (r *Reader) Orders(ctx context.Context, fn func(shopify.Order) error) error {
	refs, err := r.variantRefs(ctx)
	if err != nil {
		return err
	}
	taxes, err := r.b.taxes(ctx)
	if err != nil {
		return err
	}
	after := int64(0)
	for {
		batch, err := r.b.orders(ctx, after, orderBatch)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		after = batch[len(batch)-1].ID
		out, err := r.orderBatch(ctx, batch, refs, taxes)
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

func (r *Reader) orderBatch(ctx context.Context, batch []orderRow, refs map[int64]variantRef, taxes map[int64]taxRow) ([]shopify.Order, error) {
	ids, pids := []int64{}, map[int64]bool{}
	for _, o := range batch {
		ids = append(ids, o.ID)
		pids[o.Partner], pids[o.Invoice], pids[o.Shipping] = true, true, true
	}
	lines, err := r.b.orderLines(ctx, ids)
	if err != nil {
		return nil, err
	}
	byOrder := map[int64][]orderLineRow{}
	for _, l := range lines {
		byOrder[l.Order] = append(byOrder[l.Order], l)
	}
	plist := []int64{}
	for id := range pids {
		if id != 0 {
			plist = append(plist, id)
		}
	}
	sort.Slice(plist, func(i, j int) bool { return plist[i] < plist[j] })
	partners := map[int64]partnerRow{}
	if len(plist) > 0 {
		rows, err := r.b.partners(ctx, plist)
		if err != nil {
			return nil, err
		}
		for _, p := range rows {
			partners[p.ID] = p
		}
	}
	addr := func(id int64) woo.Address {
		p := partners[id]
		first, last := splitName(p.Name)
		a := woo.Address{FirstName: first, LastName: last, Company: p.Company, Address1: p.Street, Address2: p.Street2, City: p.City,
			State: p.State, Postcode: p.Zip, Country: p.Country, Email: strings.ToLower(strings.TrimSpace(p.Email)), Phone: p.Phone}
		if a.Phone == "" {
			a.Phone = p.Mobile
		}
		return a
	}
	out := make([]shopify.Order, 0, len(batch))
	for _, o := range batch {
		so := shopify.Order{SourceID: r.OrderSourceID(o.ID), Reference: o.Name, Status: wooStatus(o), StatusLabel: stateLabels[o.State],
			Currency: o.Currency, CreatedAt: o.Date, Billing: addr(o.Invoice), Shipping: addr(o.Shipping),
			Total: round2(o.Total), TotalTax: round2(o.Tax)}
		so.Email = strings.ToLower(strings.TrimSpace(partners[o.Partner].Email))
		if so.Email == "" {
			so.Email = so.Billing.Email
		}
		so.Billing.Email = so.Email
		so.Shipping.Email = ""
		if o.Ref != "" {
			so.CustomerNote = "Customer reference: " + o.Ref
		}
		type taxSum struct {
			label          string
			rate, amt, shp float64
		}
		sums := map[string]*taxSum{}
		keys := []string{}
		addTax := func(l orderLineRow, shipping bool) {
			label, rate := "", 0.0
			for _, id := range l.Taxes {
				if t, ok := taxes[id]; ok {
					label, rate = t.Name, t.Amount
					break
				}
			}
			if l.Tax == 0 {
				return
			}
			if label == "" {
				label = fmt.Sprintf("%g%%", rate)
			}
			k := fmt.Sprintf("%s|%g", label, rate)
			s, ok := sums[k]
			if !ok {
				s = &taxSum{label: label, rate: rate}
				sums[k] = s
				keys = append(keys, k)
			}
			if shipping {
				s.shp += l.Tax
			} else {
				s.amt += l.Tax
			}
		}
		for _, l := range byOrder[o.ID] {
			if l.Display != "" { // a section or note
				continue
			}
			switch {
			case l.Delivery:
				so.ShippingTotal += l.Subtotal
				so.ShippingTax += l.Tax
				if so.ShippingLabel == "" {
					so.ShippingLabel = strings.TrimSpace(strings.SplitN(l.Name, "\n", 2)[0])
				}
				addTax(l, true)
			case l.Reward || (l.Subtotal < 0 && l.Product == 0):
				so.Discounts = append(so.Discounts, woo.ImportedDiscount{Code: strings.TrimSpace(strings.SplitN(l.Name, "\n", 2)[0]),
					Amount: round2(-l.Subtotal), Tax: round2(-l.Tax)})
				so.DiscountTotal += -l.Subtotal
				so.DiscountTax += -l.Tax
				addTax(l, false)
			default:
				ref := refs[l.Product]
				name := strings.TrimSpace(strings.SplitN(l.Name, "\n", 2)[0])
				if m := codePrefixRe.FindStringSubmatch(name); m != nil {
					name = m[1] // "[FURN_8888] Office Lamp"
				}
				ol := shopify.OrderLine{Name: name, SKU: ref.sku, Options: ref.options,
					Quantity: int64(math.Round(l.Qty)), Total: round2(l.Subtotal), Tax: round2(l.Tax)}
				if ref.tmpl != 0 {
					ol.ProductSource = r.SourceID(ref.tmpl)
				}
				// before the line's discount
				ol.Subtotal, ol.SubtotalTax = ol.Total, ol.Tax
				if l.Discount > 0 && l.Discount < 100 {
					f := 1 / (1 - l.Discount/100)
					ol.Subtotal, ol.SubtotalTax = round2(l.Subtotal*f), round2(l.Tax*f)
				}
				if ol.Quantity <= 0 {
					ol.Quantity = 1
				}
				so.Lines = append(so.Lines, ol)
				addTax(l, false)
			}
		}
		so.ShippingTotal, so.ShippingTax = round2(so.ShippingTotal), round2(so.ShippingTax)
		so.DiscountTotal, so.DiscountTax = round2(so.DiscountTotal), round2(so.DiscountTax)
		if so.ShippingLabel == "" && so.ShippingTotal > 0 {
			so.ShippingLabel = "Shipping"
		}
		for _, k := range keys {
			s := sums[k]
			so.Taxes = append(so.Taxes, woo.ImportedTax{Label: s.label, RatePercent: s.rate, Amount: round2(s.amt), ShippingTax: round2(s.shp)})
		}
		so.History = append(so.History, woo.ImportedNote{At: o.Date, Text: "Odoo: " + o.Name + " (" + orDash(stateLabels[o.State]) + ")"})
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

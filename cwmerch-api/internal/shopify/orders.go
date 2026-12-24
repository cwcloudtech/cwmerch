package shopify

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"cwmerch-api/internal/woo"
)

// importOrder writes a past order as it was (woo.ImportOrder: no side
// effect), its customer found by email among the accounts, its lines'
// products by their source mark (else their SKU, else as linkByName found).
func (s *Service) importOrder(ctx context.Context, st *Step, o Order, opts Options) {
	what := "order " + o.Reference
	if o.Reference == "" {
		what = "order " + o.SourceID
	}
	in := woo.ImportedOrder{Source: o.SourceID, Status: o.Status, Currency: o.Currency, CreatedAt: o.CreatedAt, PaidAt: o.PaidAt,
		CompletedAt: o.CompletedAt, CustomerNote: o.CustomerNote, Billing: o.Billing, Shipping: o.Shipping,
		PaymentMethod: o.PaymentMethod, PaymentTitle: o.PaymentTitle, TransactionID: o.TransactionID,
		ShippingLabel: o.ShippingLabel, ShippingTotal: o.ShippingTotal, ShippingTax: o.ShippingTax,
		Discounts: o.Discounts, DiscountTotal: o.DiscountTotal, DiscountTax: o.DiscountTax, Taxes: o.Taxes,
		TotalTax: o.TotalTax, Total: o.Total, Meta: map[string]string{}}
	if o.Reference != "" {
		in.Meta["_cwmerch_import_ref"] = o.Reference
	}
	if in.Billing.Email == "" {
		in.Billing.Email = o.Email
	}
	if email := strings.ToLower(strings.TrimSpace(o.Email)); email != "" {
		if u, err := s.Users.FindByEmail(ctx, email); err == nil {
			in.CustomerID, _ = strconv.ParseUint(u.ID, 10, 64)
		}
	}
	missing := 0
	products := map[string]uint64{}
	for _, l := range o.Lines {
		line := woo.ImportedLine{Name: l.Name, SKU: l.SKU, Quantity: l.Quantity, Subtotal: l.Subtotal, SubtotalTax: l.SubtotalTax,
			Total: l.Total, Tax: l.Tax}
		pid, ok := products[l.ProductSource]
		if !ok && l.ProductSource != "" {
			pid, _ = s.Woo.ProductIDByImportSource(ctx, l.ProductSource)
			products[l.ProductSource] = pid
		}
		if pid != 0 {
			line.ProductID = pid
			if len(l.Options) > 0 {
				if t, found, err := s.variationOf(ctx, pid, l.Options); err == nil && found {
					line.VariationID = t.ID
				}
			}
		} else if strings.TrimSpace(l.SKU) != "" {
			if t, found, err := s.Woo.PostBySKU(ctx, l.SKU); err == nil && found {
				line.ProductID, line.VariationID = t.ID, 0
				if t.ParentID != 0 {
					line.ProductID, line.VariationID = t.ParentID, t.ID
				}
			}
		}
		if line.ProductID == 0 {
			line.ProductID, line.VariationID = l.ProductID, l.VariationID
		}
		if line.ProductID == 0 {
			missing++
		}
		in.Lines = append(in.Lines, line)
	}
	label := o.StatusLabel
	if label == "" {
		label = o.Status
	}
	in.Notes = append(in.Notes, woo.ImportedNote{At: o.CreatedAt,
		Text: fmt.Sprintf("Imported from %s: order %s (%s).", platformOf(o.SourceID), o.Reference, label)})
	in.Notes = append(in.Notes, o.History...)
	_, outcome, err := s.Woo.ImportOrder(ctx, in, opts.UpdateExisting)
	if err != nil {
		s.count(st, "failed", err, what)
		return
	}
	if missing > 0 && outcome != "skipped" {
		s.warn(fmt.Sprintf("%s: %d line(s) whose product is not in the shop (kept with their name)", what, missing))
	}
	s.count(st, outcome, nil, what)
}

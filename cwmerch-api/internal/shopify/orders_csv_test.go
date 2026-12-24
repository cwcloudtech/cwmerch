package shopify

import (
	"encoding/csv"
	"math"
	"strings"
	"testing"
)

// ordersFile writes an export: each row only gives the columns it fills.
func ordersFile(t *testing.T, rows ...map[string]string) string {
	t.Helper()
	cols := []string{"Name", "Email", "Financial Status", "Paid at", "Fulfillment Status", "Fulfilled at", "Currency", "Subtotal", "Shipping", "Taxes", "Total",
		"Discount Code", "Discount Amount", "Shipping Method", "Created at", "Lineitem quantity", "Lineitem name", "Lineitem price", "Lineitem sku", "Lineitem taxable",
		"Billing Name", "Billing Street", "Billing Address1", "Billing City", "Billing Zip", "Billing Country", "Billing Phone",
		"Shipping Name", "Shipping Address1", "Shipping City", "Shipping Zip", "Shipping Country", "Shipping Phone",
		"Notes", "Note Attributes", "Cancelled at", "Payment Method", "Refunded Amount", "Id", "Tags", "Lineitem discount", "Tax 1 Name", "Tax 1 Value", "Payment ID"}
	known := map[string]bool{}
	for _, c := range cols {
		known[c] = true
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(cols)
	for _, r := range rows {
		line := make([]string, len(cols))
		for i, c := range cols {
			line[i] = r[c]
		}
		for c := range r {
			if !known[c] {
				t.Fatalf("no column %q", c)
			}
		}
		_ = w.Write(line)
	}
	w.Flush()
	return b.String()
}

func with(base map[string]string, over ...string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for i := 0; i < len(over); i += 2 {
		out[over[i]] = over[i+1]
	}
	return out
}

var codOrder = map[string]string{"Name": "#1001", "Email": "Ada@Example.test", "Financial Status": "pending", "Fulfillment Status": "unfulfilled", "Currency": "TND",
	"Subtotal": "380.000", "Shipping": "10.000", "Taxes": "0.000", "Total": "390.000", "Shipping Method": "Standard", "Created at": "2026-12-21 20:15:05 +0100",
	"Lineitem quantity": "1", "Lineitem name": "Stroller - green", "Lineitem price": "380.000", "Lineitem taxable": "true",
	"Billing Name": "Ada  Ben Example", "Billing Address1": "1 Main St", "Billing City": "Tunis", "Billing Zip": "'0830", "Billing Country": "TN", "Billing Phone": "'+21600000000",
	"Payment Method": "Cash on Delivery (COD)", "Id": "1.88E+13", "Payment ID": "pay1"}

func parseOne(t *testing.T, rows ...map[string]string) (Order, []string) {
	t.Helper()
	rep, d, err := ParseFile("orders.csv", strings.NewReader(ordersFile(t, rows...)))
	if err != nil || rep.Kind != KindOrders || len(d.Orders) != 1 || rep.Orders != 1 {
		t.Fatalf("%+v %v %v", rep, d.Orders, err)
	}
	return d.Orders[0], rep.Warnings
}

func TestOrdersCSV(t *testing.T) {
	o, warnings := parseOne(t, codOrder)
	if len(warnings) != 0 || o.SourceID != "shopify:#order1001" || o.Reference != "#1001" || o.Status != "processing" || o.StatusLabel != "pending, unfulfilled" ||
		o.PaymentMethod != "cod" || o.PaidAt != nil || o.CreatedAt.Format("2006-01-02 15:04") != "2026-12-21 19:15" || o.Email != "ada@example.test" {
		t.Fatalf("%v %+v", warnings, o)
	}
	b := o.Billing
	if b.FirstName != "Ada" || b.LastName != "Ben Example" || b.Postcode != "0830" || b.Phone != "+21600000000" || b.Email != "ada@example.test" || o.Shipping.Address1 != "1 Main St" {
		t.Fatalf("addresses %+v %+v", b, o.Shipping)
	}
	if len(o.Lines) != 1 || o.Lines[0].Total != 380 || o.ShippingTotal != 10 || o.Total != 390 || len(o.Taxes) != 0 || len(o.Discounts) != 0 {
		t.Fatalf("amounts %+v", o)
	}
}

func sums(o Order) (total, all float64) {
	for _, l := range o.Lines {
		total += l.Total
		all += l.Total + l.Tax
	}
	return total, all + o.ShippingTotal
}

// Several products, a line's own discount and the order's, taxes included in
// the prices or added to them: what is written adds up to Shopify's total.
func TestOrdersCSVAmounts(t *testing.T) {
	second := map[string]string{"Name": "#1001", "Email": "ada@example.test", "Lineitem quantity": "2", "Lineitem name": "Cup", "Lineitem price": "10.00", "Lineitem taxable": "true", "Lineitem discount": "4.00"}
	first := with(codOrder, "Lineitem price", "100.00", "Subtotal", "104.40", "Shipping", "5.00", "Discount Code", "WELCOME", "Discount Amount", "15.60", "Tax 1 Name", "TVA 20%")
	for name, c := range map[string]struct {
		taxes, total string
		net          float64
	}{"included": {"17.40", "109.40", 87}, "added": {"20.88", "130.28", 104.4}} {
		o, warnings := parseOne(t, with(first, "Taxes", c.taxes, "Tax 1 Value", c.taxes, "Total", c.total), second)
		net, all := sums(o)
		if len(warnings) != 0 || len(o.Lines) != 2 || o.Lines[1].Quantity != 2 || math.Abs(net-c.net) > 0.001 || math.Abs(all-o.Total) > 0.001 {
			t.Fatalf("%s: %v net %v all %v %+v", name, warnings, net, all, o)
		}
		if len(o.Discounts) != 1 || o.Discounts[0].Code != "WELCOME" || math.Abs(o.DiscountTotal+o.DiscountTax-15.6*map[string]float64{"included": 1, "added": 1.2}[name]) > 0.001 ||
			len(o.Taxes) != 1 || o.Taxes[0].RatePercent != 20 {
			t.Fatalf("%s: %+v %+v", name, o.Discounts, o.Taxes)
		}
	}
	if _, warnings := parseOne(t, with(codOrder, "Total", "350.000")); len(warnings) != 1 {
		t.Fatalf("a total that doesn't add up: %v", warnings)
	}
}

func TestOrdersCSVStatus(t *testing.T) {
	for _, c := range []struct{ financial, fulfillment, cancelled, method, want string }{
		{"paid", "fulfilled", "", "Shopify Payments", "completed"}, {"paid", "unfulfilled", "", "Shopify Payments", "processing"},
		{"paid", "partial", "", "", "processing"}, {"partially_refunded", "fulfilled", "", "", "completed"}, {"refunded", "fulfilled", "2026-12-22 10:00:00 +0100", "", "refunded"},
		{"voided", "unfulfilled", "", "", "cancelled"}, {"pending", "unfulfilled", "2026-12-22 10:00:00 +0100", "Cash on Delivery (COD)", "cancelled"},
		{"pending", "unfulfilled", "", "Bank Deposit", "on-hold"}, {"pending", "fulfilled", "", "Cash on Delivery (COD)", "completed"}} {
		o, _ := parseOne(t, with(codOrder, "Financial Status", c.financial, "Fulfillment Status", c.fulfillment, "Cancelled at", c.cancelled, "Payment Method", c.method,
			"Refunded Amount", "12.500", "Tags", "gift"))
		if o.Status != c.want || (c.want == "completed") != (o.CompletedAt != nil) {
			t.Errorf("%+v: %s %v", c, o.Status, o.CompletedAt)
		}
		notes := ""
		for _, n := range o.History {
			notes += n.Text + "\n"
		}
		if !strings.Contains(notes, "Refunded in Shopify: 12.500 TND.") || !strings.Contains(notes, "Tags: gift") || strings.Contains(notes, "Cancelled") != (c.cancelled != "") {
			t.Errorf("notes %q", notes)
		}
	}
}

// Ids rounded by a spreadsheet never merge two orders, a date it rewrote is
// refused rather than guessed, an order in two files is kept once.
func TestOrdersCSVSafety(t *testing.T) {
	_, d, _ := ParseFile("a.csv", strings.NewReader(ordersFile(t, codOrder, with(codOrder, "Name", "#1002"))))
	if len(d.Orders) != 2 {
		t.Fatalf("%d orders", len(d.Orders))
	}
	rep, bad, _ := ParseFile("b.csv", strings.NewReader(ordersFile(t, with(codOrder, "Created at", "05/12/2026 20:15"))))
	if len(bad.Orders) != 0 || len(rep.Warnings) != 1 {
		t.Fatalf("%+v %+v", bad.Orders, rep)
	}
	_, again, _ := ParseFile("c.csv", strings.NewReader(ordersFile(t, with(codOrder, "Financial Status", "paid", "Fulfillment Status", "fulfilled"))))
	d.Merge(again)
	if _, _, _, n := d.Dedupe(); n != 1 || len(d.Orders) != 2 || d.Orders[0].Status != "completed" {
		t.Fatalf("%d duplicates, %+v", n, d.Orders)
	}
}

func TestNameSplits(t *testing.T) {
	got := nameSplits("Pull – Bleu &amp; Or - Rouge / M")
	if len(got) != 2 || got[0] != [2]string{"pull - bleu & or", "rouge / m"} || got[1] != [2]string{"pull", "bleu & or - rouge / m"} {
		t.Fatalf("%q", got)
	}
	if platformOf("magento:x#order1") != "Magento" || platformOf("shopify:#order1") != "Shopify" {
		t.Fatal("platform")
	}
}

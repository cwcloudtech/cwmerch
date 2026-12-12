package invoicing

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/assets"
	"cwmerch-api/internal/mdpdf"
	"cwmerch-api/internal/woo"
)

// Line is an invoice line (excl. tax).
type Line struct {
	Name     string  `json:"name"`
	Image    string  `json:"image,omitempty"` // the product's photo (address)
	SKU      string  `json:"sku"`
	Quantity string  `json:"quantity"`
	UnitHT   string  `json:"unitHT"`
	VatRate  string  `json:"vatRate"`
	TotalHT  string  `json:"totalHT"`
	TotalTTC string  `json:"totalTTC"`
	RawHT    float64 `json:"rawHT"`
	RawTax   float64 `json:"rawTax"`
}

// Tax is a tax total per rate.
type Tax struct {
	Label     string  `json:"label"`
	Rate      string  `json:"rate"`
	Base      string  `json:"base"`
	Amount    string  `json:"amount"`
	RawRate   float64 `json:"rawRate"`
	RawBase   float64 `json:"rawBase"`
	RawAmount float64 `json:"rawAmount"`
}

// Totals are the invoice totals (formatted) with their raw values.
type Totals struct {
	HT        string  `json:"ht"`
	Tax       string  `json:"tax"`
	Stamp     string  `json:"stamp"`
	TTC       string  `json:"ttc"`
	Discount  string  `json:"discount"`
	Shipping  string  `json:"shipping"`
	Refunded  string  `json:"refunded"`
	HasRefund bool    `json:"hasRefund"`
	RawHT     float64 `json:"rawHT"`
	RawTax    float64 `json:"rawTax"`
	RawStamp  float64 `json:"rawStamp"`
	RawTTC    float64 `json:"rawTTC"`
}

// addressLines is an address as lines (street, postcode and city, state, country).
func addressLines(a woo.Address) []string {
	lines := []string{}
	for _, l := range []string{a.Address1, a.Address2, strings.TrimSpace(a.Postcode + " " + a.City), woo.CountryStateName(a.Country, a.State)} {
		if strings.TrimSpace(l) != "" && l != a.State {
			lines = append(lines, l)
		}
	}
	if c, ok := woo.CountryByCode(a.Country); ok {
		lines = append(lines, c.Name)
	}
	return lines
}

// Buyer is the billed customer (or the recipient).
type Buyer struct {
	Name         string   `json:"name"`
	Company      string   `json:"company"`
	AddressLines []string `json:"addressLines"`
	Email        string   `json:"email"`
	Phone        string   `json:"phone"`
}

// SellerView is the seller with its country name.
type SellerView struct {
	Seller
	CountryName string `json:"countryName"`
}

// Header is the invoice identity.
type Header struct {
	Number        string `json:"number"`
	IssuedAt      string `json:"issuedAt"`
	OrderNumber   string `json:"orderNumber"`
	OrderDate     string `json:"orderDate"`
	PaymentMethod string `json:"paymentMethod"`
	DeliveryDate  string `json:"deliveryDate,omitempty"`
	Currency      string `json:"currency"`
	// CustomerNote is the order notes the customer wrote at checkout.
	CustomerNote string `json:"customerNote,omitempty"`
}

// Field is one of the shop's extra checkout fields the customer filled in
// ("Message to go with the bouquet"...).
type Field struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// Model is everything a template sees (and the frozen snapshot).
type Model struct {
	Invoice Header     `json:"invoice"`
	Logo    string     `json:"logo,omitempty"` // the shop's logo (address)
	Seller  SellerView `json:"seller"`
	Buyer   Buyer      `json:"buyer"`
	// Recipient is who the order is delivered to (the delivery address; the
	// billing one when the order has none). No email.
	Recipient Buyer             `json:"recipient"`
	Lines     []Line            `json:"lines"`
	Fields    []Field           `json:"fields,omitempty"`
	Taxes     []Tax             `json:"taxes"`
	Totals    Totals            `json:"totals"`
	HasVAT    bool              `json:"hasVat"`
	HasStamp  bool              `json:"hasStamp"`
	Settings  Settings          `json:"settings"`
	T         map[string]string `json:"t"`
	// Document is invoice or purchase_order (frozen with the document)
	Document string `json:"document"`
}

// Invoice is an issued invoice.
type Invoice struct {
	ID       uint64    `json:"id"`
	Number   string    `json:"number"`
	OrderID  uint64    `json:"orderId"`
	IssuedAt time.Time `json:"issuedAt"`
	Customer struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"customer"`
	Currency string  `json:"currency"`
	TotalHT  float64 `json:"totalHT"`
	TotalTax float64 `json:"totalTax"`
	Stamp    float64 `json:"stamp"`
	TotalTTC float64 `json:"totalTTC"`
	Taxes    []Tax   `json:"taxes"`
	Lines    []Line  `json:"lines"`
	Status   string  `json:"status"`
	Markdown string  `json:"-"`
	Model    Model   `json:"-"`
}

type snapshot struct {
	Model    Model  `json:"model"`
	Markdown string `json:"markdown"`
	Footer   string `json:"footer"`
}

// money formats an amount like the shop does.
func (s *Service) money(ctx context.Context, amount float64, currency string) string {
	set := s.woo.ShopSettings(ctx)
	neg := amount < 0
	if neg {
		amount = -amount
	}
	str := strconv.FormatFloat(amount, 'f', set.Decimals, 64)
	intPart, frac := str, ""
	if i := strings.IndexByte(str, '.'); i >= 0 {
		intPart, frac = str[:i], str[i+1:]
	}
	var b strings.Builder
	for i, r := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteString(set.ThousandSeparator)
		}
		b.WriteRune(r)
	}
	num := b.String()
	if frac != "" {
		num += set.DecimalSeparator + frac
	}
	sym := s.woo.ShopCurrencySymbol(ctx, orDefault(currency, set.Currency))
	out := num + " " + sym
	switch set.CurrencyPosition {
	case "left":
		out = sym + num
	case "left_space":
		out = sym + " " + num
	case "right":
		out = num + sym
	}
	if neg {
		out = "-" + out
	}
	return out
}

func pct(r float64) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(r, 'f', 2, 64), "0"), ".") + " %"
}

func round(v float64, d int) float64 {
	p := math.Pow(10, float64(d))
	return math.Round(v*p) / p
}

// BuildModel computes an invoice's content from an order and the settings.
func (s *Service) BuildModel(ctx context.Context, o woo.Order, set Settings, number string, issued time.Time) Model {
	dec := s.woo.Decimals(ctx)
	s.woo.EnsureStates(ctx)
	cur := o.Currency
	m := func(v float64) string { return s.money(ctx, v, cur) }
	lang := set.Locale
	if labels[lang] == nil {
		lang = "en"
	}
	dateFmt := "2006-01-02"
	if lang == "fr" {
		dateFmt = "02/01/2006"
	}
	doc := set.DocumentType
	if doc != DocPurchaseOrder {
		doc = DocInvoice
	}
	model := Model{Settings: set, HasVAT: HasVAT(set.TaxMode), HasStamp: HasStamp(set.TaxMode), T: labelsFor(lang, doc), Document: doc,
		Lines: []Line{}, Taxes: []Tax{}}
	model.Settings.Template = ""
	model.Invoice = Header{Number: number, IssuedAt: issued.Format(dateFmt), OrderNumber: o.Number, OrderDate: o.CreatedAt.Format(dateFmt),
		PaymentMethod: o.PaymentMethodTitle, Currency: cur}
	if app, err := s.woo.Appearance(ctx, false); err == nil && app.Logo != nil {
		model.Logo = imageAddress(app.Logo.Src)
	}
	if day, err := time.Parse("2006-01-02", o.DeliveryDate); err == nil {
		model.Invoice.DeliveryDate = day.Format(dateFmt)
	}
	model.Invoice.CustomerNote = strings.TrimSpace(o.CustomerNote)
	model.Fields = []Field{}
	for _, f := range o.Fields {
		model.Fields = append(model.Fields, Field{Key: f.Key, Label: f.Label, Value: f.Value})
	}
	sellerCountry := set.Seller.Country
	if c, ok := woo.CountryByCode(sellerCountry); ok {
		sellerCountry = c.Name
	}
	model.Seller = SellerView{Seller: set.Seller, CountryName: sellerCountry}
	b := o.Billing
	model.Buyer = Buyer{Name: strings.TrimSpace(b.FirstName + " " + b.LastName), Company: b.Company, AddressLines: addressLines(b), Email: b.Email, Phone: b.Phone}
	// the recipient: the delivery address (the billing one when the order has none)
	if r := o.Shipping; strings.TrimSpace(r.FirstName+r.LastName+r.Address1+r.City) != "" {
		model.Recipient = Buyer{Name: strings.TrimSpace(r.FirstName + " " + r.LastName), Company: r.Company, AddressLines: addressLines(r), Phone: r.Phone}
	} else {
		model.Recipient = model.Buyer
	}

	rateOf := func(taxes map[uint64]float64) float64 {
		r := 0.0
		for id := range taxes {
			for _, tl := range o.TaxLines {
				if tl.RateID == id {
					r += tl.RatePercent
				}
			}
		}
		return r
	}
	ht, tax := 0.0, 0.0
	for _, li := range o.LineItems {
		unit := 0.0
		if li.Quantity != 0 {
			unit = li.Total / float64(li.Quantity)
		}
		rate := rateOf(li.Taxes)
		model.Lines = append(model.Lines, Line{Name: li.Name, Image: imageAddress(li.Image), SKU: li.SKU, Quantity: strconv.FormatInt(li.Quantity, 10), UnitHT: m(unit),
			VatRate: pct(rate), TotalHT: m(li.Total), TotalTTC: m(li.Total + li.TotalTax), RawHT: li.Total, RawTax: li.TotalTax})
		ht += li.Total
		tax += li.TotalTax
	}
	for _, sl := range o.ShippingLines {
		rate := rateOf(sl.Taxes)
		model.Lines = append(model.Lines, Line{Name: model.T["Shipping"] + " – " + sl.MethodTitle, Quantity: "1", UnitHT: m(sl.Total),
			VatRate: pct(rate), TotalHT: m(sl.Total), TotalTTC: m(sl.Total + sl.TotalTax), RawHT: sl.Total, RawTax: sl.TotalTax})
		ht += sl.Total
		tax += sl.TotalTax
	}
	stamp := 0.0
	for _, f := range o.FeeLines {
		if model.HasStamp && strings.EqualFold(f.Name, orDefault(set.StampLabel, "Timbre fiscal")) {
			stamp += f.Total
			continue
		}
		model.Lines = append(model.Lines, Line{Name: f.Name, Quantity: "1", UnitHT: m(f.Total), VatRate: pct(0), TotalHT: m(f.Total),
			TotalTTC: m(f.Total + f.TotalTax), RawHT: f.Total, RawTax: f.TotalTax})
		ht += f.Total
		tax += f.TotalTax
	}
	// stamp not charged at checkout: still due on the invoice
	if model.HasStamp && stamp == 0 && set.StampAmount > 0 {
		stamp = set.StampAmount
	}
	for _, tl := range o.TaxLines {
		amount := tl.TaxTotal + tl.ShippingTaxTotal
		base := 0.0
		if tl.RatePercent > 0 {
			base = amount * 100 / tl.RatePercent
		}
		model.Taxes = append(model.Taxes, Tax{Label: orDefault(tl.Label, set.VatLabel), Rate: pct(tl.RatePercent), Base: m(base), Amount: m(amount),
			RawRate: tl.RatePercent, RawBase: round(base, dec), RawAmount: amount})
	}
	sort.SliceStable(model.Taxes, func(i, j int) bool { return model.Taxes[i].RawRate > model.Taxes[j].RawRate })
	if !model.HasVAT {
		// no VAT on the invoice: tax amounts (if any were charged) stay in the lines' totals
		ht += tax
		tax = 0
		model.Taxes = []Tax{}
	}
	ht, tax = round(ht, dec), round(tax, dec)
	ttc := round(ht+tax+stamp, dec)
	model.Totals = Totals{HT: m(ht), Tax: m(tax), Stamp: m(stamp), TTC: m(ttc), Discount: m(o.DiscountTotal), Shipping: m(o.ShippingTotal),
		Refunded: m(o.TotalRefunded), HasRefund: o.TotalRefunded > 0, RawHT: ht, RawTax: tax, RawStamp: stamp, RawTTC: ttc}
	return model
}

// RenderMarkdown runs the template (the shop's, else the default).
func RenderMarkdown(tpl string, model Model) (string, error) {
	if strings.TrimSpace(tpl) == "" {
		tpl = DefaultTemplate
	}
	t, err := parseTemplate(tpl)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, model); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// RenderPDF renders Markdown to the invoice PDF.
func (s *Service) RenderPDF(ctx context.Context, markdown, footer, title string) ([]byte, error) {
	logo := assets.LogoPNG
	if app, err := s.woo.Appearance(ctx, false); err == nil && app.Logo != nil {
		if raw, ok := s.woo.DBMediaPNG(ctx, app.Logo.Src); ok {
			logo = raw
		} else if app.Logo.ID != 0 {
			if raw, ok := s.woo.MediaBytes(app.Logo.ID); ok {
				logo = raw
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second) // all the images
	defer cancel()
	return mdpdf.Render(markdown, mdpdf.Options{LogoPNG: logo, Footer: footer, Title: title,
		Image: func(src string) []byte { return s.woo.PrintImage(ctx, src) }})
}

// imageAddress is an image's address as a template writes it between
// parentheses: ![]({{.Logo}}).
func imageAddress(src string) string {
	return strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29").Replace(strings.TrimSpace(src))
}

func footerOf(set Settings) string {
	parts := []string{}
	for _, p := range []string{set.Footer, set.Seller.Name} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " – ")
}

// nextNumber takes the next number in a transaction (no gaps, no duplicates).
func (s *Service) nextNumber(ctx context.Context, tx *sql.Tx, set Settings, at time.Time) (string, error) {
	key := "invoice_counter"
	if set.ResetYearly {
		key += "_" + strconv.Itoa(at.Year())
	}
	if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO `+s.woo.T("cwmerch_settings")+` (name, data) VALUES (?, ?)`,
		key, fmt.Sprintf(`{"next": %d}`, max(set.NextNumber, 1))); err != nil {
		return "", err
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT data FROM `+s.woo.T("cwmerch_settings")+` WHERE name = ? FOR UPDATE`, key).Scan(&raw); err != nil {
		return "", err
	}
	var c struct {
		Next int `json:"next"`
	}
	_ = json.Unmarshal(raw, &c)
	if c.Next < 1 {
		c.Next = 1
	}
	format := func(n int) string {
		seq := fmt.Sprintf("%0*d", set.NumberPadding, n)
		if set.ResetYearly {
			return set.NumberPrefix + strconv.Itoa(at.Year()) + "-" + seq
		}
		return set.NumberPrefix + seq
	}
	// a number given by hand may already hold the next one: skip it
	number := format(c.Next)
	for i := 0; i < 1000; i++ {
		taken, err := s.numberTaken(ctx, tx, number, 0)
		if err != nil {
			return "", err
		}
		if !taken {
			break
		}
		c.Next++
		number = format(c.Next)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE `+s.woo.T("cwmerch_settings")+` SET data = ? WHERE name = ?`, fmt.Sprintf(`{"next": %d}`, c.Next+1), key); err != nil {
		return "", err
	}
	return number, nil
}

// numberTaken tells whether another document (not exclude) already has this
// number, case and surrounding spaces aside.
func (s *Service) numberTaken(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, number string, exclude uint64) (bool, error) {
	var id uint64
	err := q.QueryRowContext(ctx, `SELECT id FROM `+s.woo.T("cwmerch_invoices")+` WHERE LOWER(TRIM(number)) = LOWER(?) AND id <> ? LIMIT 1`,
		strings.TrimSpace(number), exclude).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// manualNumber checks a number typed by hand: 1 to 64 printable characters,
// not used by another document.
func (s *Service) manualNumber(ctx context.Context, number string, exclude uint64) (string, error) {
	number = strings.TrimSpace(number)
	if number == "" || len(number) > 64 || strings.IndexFunc(number, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return "", &woo.Error{Status: 400, Code: "errors.invalidInvoiceNumber", Message: "The number must hold 1 to 64 printable characters"}
	}
	taken, err := s.numberTaken(ctx, s.woo.DB, number, exclude)
	if err != nil {
		return "", err
	}
	if taken {
		return "", &woo.Error{Status: 409, Code: "errors.duplicateInvoiceNumber", Message: "Another document already has the number " + number}
	}
	return number, nil
}

// docName is a document type's name in an order note.
func docName(doc string) string {
	if doc == DocPurchaseOrder {
		return "Purchase order"
	}
	return "Invoice"
}

// Issue creates the order's invoice (or answers the existing one, created=false).
func (s *Service) Issue(ctx context.Context, orderID uint64) (Invoice, bool, error) {
	return s.IssueNumbered(ctx, orderID, "")
}

// IssueNumbered is Issue with a number typed by hand ("" = the next one);
// a number given by hand doesn't use the counter.
func (s *Service) IssueNumbered(ctx context.Context, orderID uint64, manual string) (Invoice, bool, error) {
	if inv, err := s.ByOrder(ctx, orderID); err == nil {
		return inv, false, nil
	}
	set := s.Settings(ctx)
	if !set.Enabled {
		return Invoice{}, false, &woo.Error{Status: 400, Code: "errors.invoicingDisabled", Message: "Invoicing is disabled in the settings"}
	}
	o, err := s.woo.Order(ctx, orderID)
	if err != nil {
		return Invoice{}, false, err
	}
	if o.Status == "pending" || o.Status == "failed" || o.Status == "cancelled" || o.Status == "checkout-draft" {
		return Invoice{}, false, &woo.Error{Status: 409, Code: "errors.orderNotInvoiceable", Message: "An unpaid or cancelled order cannot be invoiced"}
	}
	if strings.TrimSpace(manual) != "" {
		if manual, err = s.manualNumber(ctx, manual, 0); err != nil {
			return Invoice{}, false, err
		}
	}
	issued := time.Now().UTC()
	var id uint64
	err = s.woo.DB.InTx(ctx, func(tx *sql.Tx) error {
		number := manual
		if number == "" {
			var err error
			if number, err = s.nextNumber(ctx, tx, set, issued); err != nil {
				return err
			}
		}
		model := s.BuildModel(ctx, o, set, number, issued)
		md, err := RenderMarkdown(set.Template, model)
		if err != nil {
			return &woo.Error{Status: 400, Code: "errors.invalidInvoiceTemplate", Message: "Invalid template: " + err.Error()}
		}
		raw, _ := json.Marshal(snapshot{Model: model, Markdown: md, Footer: footerOf(set)})
		res, err := tx.ExecContext(ctx, `INSERT INTO `+s.woo.T("cwmerch_invoices")+` (order_id, number, data, issued_at) VALUES (?, ?, ?, ?)`,
			orderID, number, string(raw), issued)
		if err != nil {
			return err
		}
		n, _ := res.LastInsertId()
		id = uint64(n)
		return nil
	})
	if err != nil {
		return Invoice{}, false, err
	}
	inv, err := s.Get(ctx, id)
	if err == nil {
		_, _ = s.woo.AddNote(ctx, orderID, docName(inv.Model.Document)+" "+inv.Number+" issued.", false, "", "", 0)
	}
	return inv, true, err
}

func (s *Service) scan(ctx context.Context, where string, args ...any) ([]Invoice, error) {
	rows, err := s.woo.DB.QueryContext(ctx, `SELECT id, order_id, number, data, issued_at FROM `+s.woo.T("cwmerch_invoices")+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invoice{}
	for rows.Next() {
		var inv Invoice
		var raw []byte
		if err := rows.Scan(&inv.ID, &inv.OrderID, &inv.Number, &raw, &inv.IssuedAt); err != nil {
			return nil, err
		}
		var snap snapshot
		_ = json.Unmarshal(raw, &snap)
		inv.Model, inv.Markdown = snap.Model, snap.Markdown
		inv.Customer.Name, inv.Customer.Email = snap.Model.Buyer.Name, snap.Model.Buyer.Email
		inv.Currency = snap.Model.Invoice.Currency
		t := snap.Model.Totals
		inv.TotalHT, inv.TotalTax, inv.Stamp, inv.TotalTTC = t.RawHT, t.RawTax, t.RawStamp, t.RawTTC
		inv.Taxes, inv.Lines, inv.Status = snap.Model.Taxes, snap.Model.Lines, "issued"
		if inv.Taxes == nil {
			inv.Taxes = []Tax{}
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// Get is one invoice.
func (s *Service) Get(ctx context.Context, id uint64) (Invoice, error) {
	list, err := s.scan(ctx, "id = ?", id)
	if err != nil {
		return Invoice{}, err
	}
	if len(list) == 0 {
		return Invoice{}, woo.ErrNotFound
	}
	return list[0], nil
}

// ByOrder is an order's invoice.
func (s *Service) ByOrder(ctx context.Context, orderID uint64) (Invoice, error) {
	list, err := s.scan(ctx, "order_id = ?", orderID)
	if err != nil {
		return Invoice{}, err
	}
	if len(list) == 0 {
		return Invoice{}, woo.ErrNotFound
	}
	return list[0], nil
}

// List pages through invoices, newest first.
func (s *Service) List(ctx context.Context, search string, page, perPage int) (woo.Paged[Invoice], error) {
	page, perPage, offset := woo.Page(page, perPage)
	where, args := "1=1", []any{}
	if search = strings.TrimSpace(search); search != "" {
		where = "(number LIKE ? OR CAST(order_id AS CHAR) = ? OR JSON_UNQUOTE(JSON_EXTRACT(data, '$.model.buyer.name')) LIKE ? OR JSON_UNQUOTE(JSON_EXTRACT(data, '$.model.buyer.email')) LIKE ?)"
		like := "%" + search + "%"
		args = []any{like, search, like, like}
	}
	var total int64
	if err := s.woo.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.woo.T("cwmerch_invoices")+` WHERE `+where, args...).Scan(&total); err != nil {
		return woo.Paged[Invoice]{}, err
	}
	items, err := s.scan(ctx, where+` ORDER BY issued_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, perPage, offset)...)
	if err != nil {
		return woo.Paged[Invoice]{}, err
	}
	return woo.NewPaged(items, total, page, perPage), nil
}

// PDF renders an issued invoice from its frozen Markdown.
func (s *Service) PDF(ctx context.Context, inv Invoice) ([]byte, error) {
	var snap snapshot
	list, err := s.woo.DB.QueryContext(ctx, `SELECT data FROM `+s.woo.T("cwmerch_invoices")+` WHERE id = ?`, inv.ID)
	if err != nil {
		return nil, err
	}
	defer list.Close()
	if list.Next() {
		var raw []byte
		if err := list.Scan(&raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &snap)
	}
	return s.RenderPDF(ctx, snap.Markdown, snap.Footer, inv.Model.T["Invoice"]+" "+inv.Number)
}

// Preview renders a template against an order (or the latest one) without issuing.
func (s *Service) Preview(ctx context.Context, tpl string, orderID uint64) ([]byte, error) {
	set := s.Settings(ctx)
	if strings.TrimSpace(tpl) == "" {
		tpl = set.Template
	}
	var o woo.Order
	var err error
	if orderID != 0 {
		o, err = s.woo.Order(ctx, orderID)
	} else {
		var page woo.Paged[woo.Order]
		page, err = s.woo.Orders(ctx, woo.OrderQuery{Page: 1, PerPage: 1})
		if err == nil && len(page.Items) > 0 {
			o = page.Items[0]
		} else if err == nil {
			o = sampleOrder(s.woo.Currency(ctx))
		}
	}
	if err != nil {
		return nil, err
	}
	model := s.BuildModel(ctx, o, set, set.NumberPrefix+"PREVIEW", time.Now().UTC())
	md, err := RenderMarkdown(tpl, model)
	if err != nil {
		return nil, &woo.Error{Status: 400, Code: "errors.invalidInvoiceTemplate", Message: "Invalid template: " + err.Error()}
	}
	return s.RenderPDF(ctx, md, footerOf(set), "Preview")
}

func sampleOrder(currency string) woo.Order {
	return woo.Order{Number: "1001", Currency: currency, CreatedAt: time.Now().UTC(), PaymentMethodTitle: "Card",
		Billing:   woo.Address{FirstName: "Jane", LastName: "Doe", Address1: "1 Sample Street", City: "Paris", Postcode: "75001", Country: "FR", Email: "jane@example.com"},
		LineItems: []woo.LineItem{{Name: "Sample product", SKU: "SKU-1", Quantity: 2, Total: 50, TotalTax: 10, Taxes: map[uint64]float64{1: 10}}},
		TaxLines:  []woo.TaxLine{{RateID: 1, Label: "VAT", RatePercent: 20, TaxTotal: 10}}, Total: 60}
}

// SetNumber changes an issued document's number (regulations may ask for a
// number of their own): the number must not be another document's. The
// frozen data keep everything else; the document is rendered again from them.
func (s *Service) SetNumber(ctx context.Context, id uint64, number string) (Invoice, string, error) {
	inv, err := s.Get(ctx, id)
	if err != nil {
		return Invoice{}, "", err
	}
	if number, err = s.manualNumber(ctx, number, id); err != nil {
		return Invoice{}, "", err
	}
	old := inv.Number
	if number == old {
		return inv, old, nil
	}
	var snap snapshot
	if err := s.loadSnapshot(ctx, id, &snap); err != nil {
		return Invoice{}, "", err
	}
	snap.Model.Invoice.Number = number
	md, err := s.rerender(ctx, snap, old, number)
	if err != nil {
		return Invoice{}, "", err
	}
	snap.Markdown = md
	raw, _ := json.Marshal(snap)
	if _, err := s.woo.DB.ExecContext(ctx, `UPDATE `+s.woo.T("cwmerch_invoices")+` SET number = ?, data = ? WHERE id = ?`, number, string(raw), id); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Invoice{}, "", &woo.Error{Status: 409, Code: "errors.duplicateInvoiceNumber", Message: "Another document already has the number " + number}
		}
		return Invoice{}, "", err
	}
	_, _ = s.woo.AddNote(ctx, inv.OrderID, docName(inv.Model.Document)+" number changed from "+old+" to "+number+".", false, "", "", 0)
	inv, err = s.Get(ctx, id)
	return inv, old, err
}

func (s *Service) loadSnapshot(ctx context.Context, id uint64, snap *snapshot) error {
	var raw []byte
	if err := s.woo.DB.QueryRowContext(ctx, `SELECT data FROM `+s.woo.T("cwmerch_invoices")+` WHERE id = ?`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return woo.ErrNotFound
		}
		return err
	}
	return json.Unmarshal(raw, snap)
}

// rerender is the document's Markdown with its new number: the frozen
// Markdown with the old number replaced where it stands as a whole, else
// (a number too short to replace safely) rendered again from the frozen data
// with the shop's template.
func (s *Service) rerender(ctx context.Context, snap snapshot, old, number string) (string, error) {
	if len(old) >= 4 && strings.Contains(snap.Markdown, old) {
		re := regexp.MustCompile(`(^|[^\pL\pN_-])` + regexp.QuoteMeta(old) + `($|[^\pL\pN_-])`)
		if re.MatchString(snap.Markdown) {
			return re.ReplaceAllStringFunc(snap.Markdown, func(m string) string { return strings.Replace(m, old, number, 1) }), nil
		}
	}
	md, err := RenderMarkdown(s.Settings(ctx).Template, snap.Model)
	if err != nil {
		return "", &woo.Error{Status: 400, Code: "errors.invalidInvoiceTemplate", Message: "Invalid template: " + err.Error()}
	}
	return md, nil
}

// Markdown is an issued invoice's Markdown.
func (s *Service) Markdown(inv Invoice) string { return inv.Markdown }

// Filename is the PDF file name.
func Filename(inv Invoice) string {
	label := "invoice"
	switch {
	case inv.Model.Document == DocPurchaseOrder && inv.Model.T["Invoice"] == "Bon de commande":
		label = "bon-de-commande"
	case inv.Model.Document == DocPurchaseOrder:
		label = "purchase-order"
	case inv.Model.T["Invoice"] == "Facture":
		label = "facture"
	}
	return label + "-" + strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' {
			return '-'
		}
		return r
	}, inv.Number) + ".pdf"
}

// AutoIssue is called on status changes: issues the invoice when configured.
// CustomerDocumentAvailable: can the customer open the order's document
// (the link of the emails and of the "Order received" page)? A purchase order
// is issued on the first opening; an invoice must be issued already.
func (s *Service) CustomerDocumentAvailable(ctx context.Context, o woo.Order) bool {
	set := s.Settings(ctx)
	if !set.Enabled || !set.CustomerLink || o.OrderKey == "" || noDocumentStatus(o.Status) {
		return false
	}
	if _, err := s.ByOrder(ctx, o.ID); err == nil {
		return true
	}
	// a purchase order issued on first open — not for an order whose price
	// is still to agree (it would show 0)
	return set.DocumentType == DocPurchaseOrder && !o.PriceOnRequest
}

// noDocumentStatus: no document for the customer of a cancelled or failed order.
func noDocumentStatus(status string) bool {
	return status == "cancelled" || status == "failed" || status == "checkout-draft" || status == "trash"
}

// CustomerDocumentURL is the address of the order's document for the
// customer (the order key protects it, like the "Order received" page), ""
// when there is none.
func (s *Service) CustomerDocumentURL(ctx context.Context, o woo.Order) string {
	if s.woo.APIBase == "" || !s.CustomerDocumentAvailable(ctx, o) {
		return ""
	}
	return strings.TrimRight(s.woo.APIBase, "/") + fmt.Sprintf("/v1/shop/orders/%d/document?key=%s", o.ID, url.QueryEscape(o.OrderKey))
}

// CustomerDocument is the order's document for the customer: the issued one,
// else (purchase orders) issued now (created is then true).
func (s *Service) CustomerDocument(ctx context.Context, o woo.Order) (Invoice, bool, error) {
	if !s.CustomerDocumentAvailable(ctx, o) {
		return Invoice{}, false, woo.ErrNotFound
	}
	if inv, err := s.ByOrder(ctx, o.ID); err == nil {
		return inv, false, nil
	}
	return s.Issue(ctx, o.ID)
}

func (s *Service) AutoIssue(ctx context.Context, o woo.Order, to string) (Invoice, bool) {
	set := s.Settings(ctx)
	if !set.Enabled || set.AutoGenerate == "none" {
		return Invoice{}, false
	}
	if set.AutoGenerate == to || (set.AutoGenerate == "processing" && to == "completed") {
		inv, created, err := s.Issue(ctx, o.ID)
		if err == nil && created {
			return inv, true
		}
	}
	return Invoice{}, false
}

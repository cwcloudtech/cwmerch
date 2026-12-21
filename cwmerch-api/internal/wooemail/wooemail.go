// Package wooemail sends WooCommerce's transactional emails for orders
// cwmerch changes (WordPress never runs its hooks for those, so it would
// never email the customer). Each email honours the shop's own settings
// (option woocommerce_<id>_settings: enabled, subject, heading, recipient,
// additional content) and the email styling options, and is sent through
// CWCloud's email API. Sending is best-effort: it never undoes the change.
package wooemail

import (
	"context"
	"encoding/base64"
	"fmt"
	"html/template"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/email"
	"cwmerch-api/internal/woo"
)

// Mailer implements woo.OrderEvents.
type Mailer struct {
	woo    *woo.Store
	sender *email.Sender
	// Notify is called after each email (Discord), optional.
	Notify func(ctx context.Context, emailID, to string, orderID uint64, sent bool)
	// OnInvoice is called after each invoice / purchase order email (Discord),
	// optional (else Notify).
	OnInvoice func(ctx context.Context, n InvoiceNotice)
	// DocumentURL gives the customer's link to the order's invoice / purchase
	// order ("" = none), optional.
	DocumentURL func(ctx context.Context, o woo.Order) string
}

// documentButton: the "View / download" button of the order's document in the
// customer's emails ("" when there is no document).
func (m *Mailer) documentURL(ctx context.Context, def woo.EmailDef, o woo.Order) string {
	if m.DocumentURL == nil || !def.Customer || strings.Contains(def.ID, "refunded") || def.ID == "customer_note" {
		return ""
	}
	return m.DocumentURL(ctx, o)
}

// documentLabel is the button's label: invoice or purchase order.
func documentLabel(lang string, purchaseOrder bool) string {
	labels := map[bool]map[string]string{
		false: {"en": "View / download my invoice (PDF)", "fr": "Voir / télécharger ma facture (PDF)", "ar": "عرض / تنزيل فاتورتي (PDF)"},
		true:  {"en": "View / download my purchase order (PDF)", "fr": "Voir / télécharger mon bon de commande (PDF)", "ar": "عرض / تنزيل أمر الشراء (PDF)"},
	}
	if l, ok := labels[purchaseOrder][lang]; ok {
		return l
	}
	return labels[purchaseOrder]["en"]
}

func New(w *woo.Store, sender *email.Sender) *Mailer { return &Mailer{woo: w, sender: sender} }

var _ woo.OrderEvents = (*Mailer)(nil)

// OrderStatusChanged sends what WooCommerce's status-transition hooks send.
func (m *Mailer) OrderStatusChanged(ctx context.Context, o woo.Order, from, to string) {
	ctx = context.WithoutCancel(ctx)
	switch {
	case (from == "pending" || from == "failed" || from == "cancelled" || from == "checkout-draft") && (to == "processing" || to == "on-hold" || to == "completed"):
		m.Send(ctx, "new_order", o, "")
	case (from == "processing" || from == "on-hold") && to == "cancelled":
		m.Send(ctx, "cancelled_order", o, "")
	case (from == "pending" || from == "on-hold") && to == "failed":
		m.Send(ctx, "failed_order", o, "")
	}
	switch to {
	case "on-hold":
		if from == "pending" || from == "failed" || from == "cancelled" || from == "checkout-draft" {
			m.Send(ctx, "customer_on_hold_order", o, "")
		}
	case "processing":
		if from == "pending" || from == "failed" || from == "on-hold" || from == "cancelled" || from == "checkout-draft" {
			m.Send(ctx, "customer_processing_order", o, "")
		}
	case "completed":
		m.Send(ctx, "customer_completed_order", o, "")
	}
}

// OrderCustomerNote sends the customer_note email.
func (m *Mailer) OrderCustomerNote(ctx context.Context, o woo.Order, note string) {
	m.Send(context.WithoutCancel(ctx), "customer_note", o, note)
}

// OrderRefunded sends the (partially) refunded email.
func (m *Mailer) OrderRefunded(ctx context.Context, o woo.Order, r woo.Refund, full bool) {
	id := "customer_partially_refunded_order"
	if full {
		id = "customer_refunded_order"
	}
	m.Send(context.WithoutCancel(ctx), id, o, r.Reason)
}

// Send renders and sends one email for an order; whether it went out.
func (m *Mailer) Send(ctx context.Context, emailID string, o woo.Order, note string) bool {
	def, ok := woo.EmailDefByID(emailID)
	if !ok {
		return false
	}
	settingsID := emailID
	if emailID == "customer_partially_refunded_order" {
		settingsID = "customer_refunded_order"
	}
	m.woo.EnsureStates(ctx)
	es := m.woo.EmailSetting(ctx, settingsID)
	if !es.Enabled && emailID != "customer_invoice" {
		slog.InfoContext(ctx, "woocommerce email disabled in the shop", "email", emailID, "order", o.ID)
		return false
	}
	to := es.Recipient
	if def.Customer {
		if woo.CustomerEmailsMuted(ctx) {
			slog.InfoContext(ctx, "customer email not sent (status changed without notifying the customer)", "email", emailID, "order", o.ID)
			return false
		}
		to = o.Billing.Email
	}
	if strings.TrimSpace(to) == "" {
		return false
	}
	subject, body, err := m.Render(ctx, def, es, o, note)
	if err != nil {
		slog.ErrorContext(ctx, "woocommerce email could not be rendered", "email", emailID, "order", o.ID, "error", err)
		return false
	}
	replyTo := ""
	if !def.Customer {
		replyTo = o.Billing.Email
	}
	sent := m.sender.Send(ctx, m.from(ctx), to, "", replyTo, subject, body, nil)
	if sent && emailID == "new_order" {
		_ = m.woo.MarkNewOrderEmailSent(ctx, o.ID)
	}
	if m.Notify != nil {
		m.Notify(ctx, emailID, to, o.ID, sent)
	}
	return sent
}

// SendNewAccount welcomes a customer who created an account.
func (m *Mailer) SendNewAccount(ctx context.Context, to, firstName, login, accountURL string) bool {
	def, _ := woo.EmailDefByID("customer_new_account")
	es := m.woo.EmailSetting(ctx, def.ID)
	if !es.Enabled || to == "" {
		return false
	}
	lang := m.woo.Lang(ctx)
	values := m.values(ctx, woo.Order{Billing: woo.Address{FirstName: firstName}})
	subject := fill(orDefault(es.Subject, def.Subject[lang]), values)
	heading := fill(orDefault(es.Heading, def.Heading[lang]), values)
	greeting := map[string]string{"en": "Hi %s,", "fr": "Bonjour %s,", "ar": "مرحبًا %s،"}[lang]
	userLine := map[string]string{"en": "Your username is <strong>%s</strong>.", "fr": "Votre identifiant est <strong>%s</strong>.", "ar": "اسم المستخدم الخاص بك هو <strong>%s</strong>."}[lang]
	button := map[string]string{"en": "My account", "fr": "Mon compte", "ar": "حسابي"}[lang]
	content := fmt.Sprintf(`<p>%s</p><p>%s</p><p>%s</p><p><a href="%s" style="color:%s;font-weight:600">%s</a></p>`,
		fmt.Sprintf(greeting, template.HTMLEscapeString(orDefault(firstName, login))), template.HTMLEscapeString(fill(def.Intro[lang], values)),
		fmt.Sprintf(userLine, template.HTMLEscapeString(login)), template.HTMLEscapeString(accountURL), m.color(ctx, "base"), button)
	if es.AdditionalContent != "" {
		content += "<p>" + m.withImages(ctx, nl2br(fill(es.AdditionalContent, values)), woo.Order{}) + "</p>"
	}
	return m.sender.Send(ctx, m.from(ctx), to, "", "", subject, m.wrap(ctx, heading, template.HTML(content)), nil)
}

func (m *Mailer) from(ctx context.Context) string {
	addr := m.woo.Option(ctx, "woocommerce_email_from_address")
	if addr == "" {
		return m.sender.From()
	}
	return addr
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func fill(text string, values map[string]string) string {
	for k, v := range values {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// withImages fills {site_logo} (the shop's logo) and {product_images} (the
// photos of the order's products) in an already escaped text.
func (m *Mailer) withImages(ctx context.Context, html string, o woo.Order) string {
	img := func(src, alt string, height int) string {
		if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
			return ""
		}
		return fmt.Sprintf(`<img src="%s" alt="%s" height="%d" style="height:%dpx;width:auto;margin:0 8px 8px 0;vertical-align:middle">`,
			template.HTMLEscapeString(src), template.HTMLEscapeString(alt), height, height)
	}
	if strings.Contains(html, "{site_logo}") {
		logo := ""
		if app, err := m.woo.Appearance(ctx, false); err == nil && app.Logo != nil {
			logo = img(app.Logo.Src, m.woo.Option(ctx, "blogname"), 60)
		}
		html = strings.ReplaceAll(html, "{site_logo}", logo)
	}
	if strings.Contains(html, "{product_images}") {
		photos := ""
		for _, li := range o.LineItems {
			photos += img(li.Image, li.Name, 90)
		}
		html = strings.ReplaceAll(html, "{product_images}", photos)
	}
	return html
}

func nl2br(s string) string {
	return strings.ReplaceAll(template.HTMLEscapeString(s), "\n", "<br>")
}

func (m *Mailer) values(ctx context.Context, o woo.Order) map[string]string {
	date := ""
	if !o.CreatedAt.IsZero() {
		layout := "January 2, 2006"
		if l := m.woo.Lang(ctx); l == "fr" || l == "ar" {
			layout = "02/01/2006"
		}
		date = o.CreatedAt.In(time.Local).Format(layout)
	}
	site := m.woo.Option(ctx, "blogname")
	return map[string]string{
		"site_title": site, "site_address": m.woo.SiteURL, "site_url": m.woo.SiteURL, "store_email": m.from(ctx),
		"order_number": o.Number, "order_date": date, "customer_first_name": o.Billing.FirstName,
		"customer_last_name": o.Billing.LastName, "customer_full_name": strings.TrimSpace(o.Billing.FirstName + " " + o.Billing.LastName),
	}
}

func (m *Mailer) color(ctx context.Context, which string) string {
	defaults := map[string]string{"base": "#7f54b3", "bg": "#f7f7f7", "body_bg": "#ffffff", "text": "#3c3c3c"}
	keys := map[string]string{"base": "woocommerce_email_base_color", "bg": "woocommerce_email_background_color",
		"body_bg": "woocommerce_email_body_background_color", "text": "woocommerce_email_text_color"}
	return orDefault(m.woo.Option(ctx, keys[which]), defaults[which])
}

// money formats an amount with the shop's currency settings.
func (m *Mailer) money(ctx context.Context, amount float64, currency string) string {
	set := m.woo.ShopSettings(ctx)
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := strconv.FormatFloat(amount, 'f', set.Decimals, 64)
	intPart, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, frac = s[:i], s[i+1:]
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
	sym := m.woo.ShopCurrencySymbol(ctx, orDefault(currency, set.Currency))
	var out string
	switch set.CurrencyPosition {
	case "right":
		out = num + sym
	case "right_space":
		out = num + " " + sym
	case "left_space":
		out = sym + " " + num
	default:
		out = sym + num
	}
	if neg {
		out = "-" + out
	}
	return out
}

// Render builds the subject and the HTML of an order email.
func (m *Mailer) Render(ctx context.Context, def woo.EmailDef, es woo.EmailSettings, o woo.Order, note string) (string, string, error) {
	lang := m.woo.Lang(ctx)
	values := m.values(ctx, o)
	subject := fill(orDefault(es.Subject, def.Subject[lang]), values)
	heading := fill(orDefault(es.Heading, def.Heading[lang]), values)
	t := func(en, fr, ar string) string {
		switch lang {
		case "fr":
			return fr
		case "ar":
			return ar
		}
		return en
	}
	esc := template.HTMLEscapeString
	base := m.color(ctx, "base")
	var b strings.Builder
	if def.Customer {
		b.WriteString("<p>" + esc(fmt.Sprintf(t("Hi %s,", "Bonjour %s,", "مرحبًا %s،"), orDefault(o.Billing.FirstName, t("there", "", "")))) + "</p>")
	}
	b.WriteString("<p>" + esc(fill(def.Intro[lang], values)) + "</p>")
	if note != "" && (def.ID == "customer_note" || strings.Contains(def.ID, "refunded")) {
		b.WriteString(`<blockquote style="margin:0 0 16px;padding:12px 16px;border-left:4px solid ` + base + `;background:#f7f7f7">` + nl2br(note) + `</blockquote>`)
	}
	if (def.ID == "customer_on_hold_order" || def.ID == "customer_invoice") && (o.Status == "on-hold" || o.Status == "pending") {
		if instr := m.woo.PaymentInstructions(ctx, o.PaymentMethod); instr != "" {
			b.WriteString(`<div style="margin:0 0 16px;padding:12px 16px;border:1px solid #e5e5e5;border-radius:4px">` + nl2br(instr) + `</div>`)
		}
	}
	if o.PriceOnRequest {
		b.WriteString(priceOnRequestNotice(o, def.Customer, m.woo.SiteURL, t))
	}
	// order table
	b.WriteString(fmt.Sprintf(`<h2 style="color:%s;font-size:18px;margin:16px 0 8px">%s</h2>`, base,
		esc(fmt.Sprintf(t("[Order #%s] (%s)", "[Commande n°%s] (%s)", "[الطلب رقم %s] (%s)"), o.Number, values["order_date"]))))
	align := "left"
	if lang == "ar" {
		align = "right"
	}
	cell := `style="text-align:` + align + `;border:1px solid #e5e5e5;padding:10px;vertical-align:middle"`
	b.WriteString(`<table cellspacing="0" cellpadding="6" border="1" style="width:100%;border-collapse:collapse;border:1px solid #e5e5e5;margin-bottom:16px">`)
	b.WriteString(fmt.Sprintf(`<thead><tr><th %s>%s</th><th %s>%s</th><th %s>%s</th></tr></thead><tbody>`,
		cell, t("Product", "Produit", "المنتج"), cell, t("Quantity", "Quantité", "الكمية"), cell, t("Price", "Prix", "السعر")))
	for _, li := range o.LineItems {
		amount := li.Total
		if o.PricesIncludeTax || m.woo.Option(ctx, "woocommerce_tax_display_cart") == "incl" {
			amount += li.TotalTax
		}
		meta := ""
		for _, e := range li.Meta {
			if strings.HasPrefix(e.Key, "_") {
				continue
			}
			key := e.Key
			if strings.HasPrefix(key, "pa_") {
				key = strings.TrimPrefix(key, "pa_")
			}
			meta += `<br><small>` + esc(key) + `: ` + esc(e.Value) + `</small>`
		}
		price := m.money(ctx, amount, o.Currency)
		if li.NoPrice && li.Total == 0 {
			price = t("Price to confirm", "Prix à confirmer", "السعر يُؤكَّد")
		}
		b.WriteString(fmt.Sprintf(`<tr><td %s>%s%s</td><td %s>%d</td><td %s>%s</td></tr>`, cell, esc(li.Name), meta, cell, li.Quantity, cell, esc(price)))
	}
	b.WriteString(`</tbody><tfoot>`)
	row := func(label, value string) {
		b.WriteString(fmt.Sprintf(`<tr><th scope="row" colspan="2" %s>%s</th><td %s>%s</td></tr>`, cell, esc(label), cell, esc(value)))
	}
	subtotal := 0.0
	for _, li := range o.LineItems {
		subtotal += li.Subtotal
		if o.PricesIncludeTax {
			subtotal += li.SubtotalTax
		}
	}
	row(t("Subtotal:", "Sous-total :", "المجموع الفرعي:"), m.money(ctx, subtotal, o.Currency))
	if o.DiscountTotal > 0 {
		row(t("Discount:", "Remise :", "الخصم:"), "-"+m.money(ctx, o.DiscountTotal, o.Currency))
	}
	for _, sl := range o.ShippingLines {
		row(t("Shipping:", "Expédition :", "الشحن:"), m.money(ctx, sl.Total, o.Currency)+" — "+sl.MethodTitle)
	}
	for _, tl := range o.TaxLines {
		row(tl.Label+":", m.money(ctx, tl.TaxTotal+tl.ShippingTaxTotal, o.Currency))
	}
	if o.PaymentMethodTitle != "" {
		row(t("Payment method:", "Moyen de paiement :", "طريقة الدفع:"), o.PaymentMethodTitle)
	}
	for _, r := range o.Refunds {
		row(t("Refund:", "Remboursement :", "الاسترداد:"), "-"+m.money(ctx, r.Amount, o.Currency))
	}
	total := m.money(ctx, o.Total-o.TotalRefunded, o.Currency)
	if o.PriceOnRequest {
		total += " " + t("(without the items whose price is to confirm)", "(hors articles au prix à confirmer)", "(دون المنتجات التي يُؤكَّد سعرها)")
	}
	row(t("Total:", "Total :", "الإجمالي:"), total)
	b.WriteString(`</tfoot></table>`)
	if o.CustomerNote != "" {
		b.WriteString("<p><strong>" + t("Note:", "Note :", "ملاحظة:") + "</strong> " + nl2br(o.CustomerNote) + "</p>")
	}
	if d, err := time.Parse("2006-01-02", o.DeliveryDate); err == nil {
		b.WriteString("<p><strong>" + t("Delivery date:", "Date de livraison :", "تاريخ التوصيل:") + "</strong> " + d.Format("02/01/2006") + "</p>")
	}
	for _, f := range o.Fields {
		b.WriteString("<p><strong>" + template.HTMLEscapeString(f.Label) + t(":", " :", ":") + "</strong><br>" + nl2br(f.Value) + "</p>")
	}
	docURL := m.documentURL(ctx, def, o)
	docLink := ""
	if docURL != "" {
		docLink = fmt.Sprintf(`<a href="%s" style="color:%s;font-weight:bold">%s</a>`, esc(docURL), base,
			esc(documentLabel(lang, m.woo.ShopSettings(ctx).InvoiceDocument == "purchase_order")))
		if !strings.Contains(es.AdditionalContent, "{document_link}") {
			b.WriteString(`<p style="margin:16px 0">` + strings.Replace(docLink, `style="`, `style="display:inline-block;padding:10px 16px;border:2px solid `+base+`;border-radius:4px;text-decoration:none;`, 1) + `</p>`)
		}
	}
	// addresses
	addr := func(a woo.Address) string {
		parts := []string{strings.TrimSpace(a.FirstName + " " + a.LastName), a.Company, a.Address1, a.Address2,
			strings.TrimSpace(a.Postcode + " " + a.City), woo.CountryStateName(a.Country, a.State), countryName(a.Country), a.Phone, a.Email}
		out := []string{}
		for _, p := range parts {
			if strings.TrimSpace(p) != "" {
				out = append(out, esc(p))
			}
		}
		return strings.Join(out, "<br>")
	}
	b.WriteString(`<table cellspacing="0" cellpadding="0" border="0" style="width:100%;margin-bottom:16px"><tr>`)
	b.WriteString(fmt.Sprintf(`<td valign="top" width="50%%" style="padding:0 8px 0 0"><h2 style="color:%s;font-size:16px">%s</h2><address style="padding:12px;border:1px solid #e5e5e5;font-style:normal">%s</address></td>`,
		base, t("Billing address", "Adresse de facturation", "عنوان الفوترة"), addr(o.Billing)))
	if o.Shipping.Address1 != "" {
		b.WriteString(fmt.Sprintf(`<td valign="top" width="50%%" style="padding:0 0 0 8px"><h2 style="color:%s;font-size:16px">%s</h2><address style="padding:12px;border:1px solid #e5e5e5;font-style:normal">%s</address></td>`,
			base, t("Shipping address", "Adresse de livraison", "عنوان الشحن"), addr(o.Shipping)))
	}
	b.WriteString(`</tr></table>`)
	if es.AdditionalContent != "" {
		b.WriteString("<p>" + strings.ReplaceAll(m.withImages(ctx, nl2br(fill(es.AdditionalContent, values)), o), "{document_link}", docLink) + "</p>")
	} else if def.Customer {
		b.WriteString("<p>" + esc(t("Thanks for using "+values["site_title"]+"!", "Merci d'avoir choisi "+values["site_title"]+" !", "شكرًا لاختيارك "+values["site_title"]+"!")) + "</p>")
	}
	return subject, m.wrap(ctx, heading, template.HTML(b.String())), nil
}

func countryName(code string) string {
	if c, ok := woo.CountryByCode(code); ok {
		return c.Name
	}
	return code
}

// wrap is WooCommerce's email layout (header colour, header image, footer text).
func (m *Mailer) wrap(ctx context.Context, heading string, content template.HTML) string {
	header := m.woo.Option(ctx, "woocommerce_email_header_image")
	if header == "" {
		header = m.sender.LogoURL()
	}
	return m.layout(ctx, heading, content, look{base: m.color(ctx, "base"), baseText: "#ffffff", logo: header})
}

// look is what changes between the order emails (WooCommerce's email
// settings) and the newsletter (the shop's appearance).
type look struct {
	base, baseText string // the banner's colour and its text
	logo           string // "" = the shop's name, as text
	style          string // more CSS (<style>)
}

func (m *Mailer) layout(ctx context.Context, heading string, content template.HTML, l look) string {
	bg, bodyBg, text := m.color(ctx, "bg"), m.color(ctx, "body_bg"), m.color(ctx, "text")
	name := template.HTMLEscapeString(m.woo.Option(ctx, "blogname"))
	top := `<span style="font-size:22px;font-weight:600;color:` + text + `">` + name + `</span>`
	if l.logo != "" {
		top = `<img src="` + template.HTMLEscapeString(l.logo) + `" alt="` + name + `" style="max-height:80px;max-width:240px">`
	}
	footer := orDefault(m.woo.Option(ctx, "woocommerce_email_footer_text"), "{site_title}")
	footer = fill(footer, m.values(ctx, woo.Order{}))
	lang, dir := m.woo.Lang(ctx), "ltr"
	if lang == "ar" {
		dir = "rtl"
	}
	return fmt.Sprintf(`<!DOCTYPE html><html lang="`+lang+`" dir="`+dir+`"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title>%s</head>
<body style="margin:0;padding:0;background-color:%s;font-family:'Helvetica Neue',Helvetica,Roboto,Arial,sans-serif">
<table width="100%%" cellpadding="0" cellspacing="0" style="background-color:%s;padding:32px 0"><tr><td align="center">
<p style="margin:0 0 16px">%s</p>
<table width="600" cellpadding="0" cellspacing="0" style="max-width:600px;width:100%%;background-color:%s;border:1px solid #dedede;border-radius:4px">
<tr><td style="background-color:%s;color:%s;padding:32px 48px;border-radius:3px 3px 0 0"><h1 style="margin:0;font-size:26px;font-weight:300;line-height:1.2;color:%s">%s</h1></td></tr>
<tr><td style="padding:40px 48px;color:%s;font-size:14px;line-height:1.5">%s</td></tr>
</table>
<p style="margin:24px 0 0;color:#8a8a8a;font-size:12px">%s</p>
</td></tr></table></body></html>`,
		template.HTMLEscapeString(heading), l.style, bg, bg, top,
		bodyBg, l.base, l.baseText, l.baseText, template.HTMLEscapeString(heading), text, content, nl2br(footer))
}

// InvoiceMail says what an invoice / purchase order email is (see also
// Mailer.OnInvoice).
type InvoiceMail struct {
	// PurchaseOrder: the document is a purchase order, not an invoice
	PurchaseOrder bool
	// IssuedAt is when the document was first generated (recalled on a resend)
	IssuedAt time.Time
	// Resend: sent again by hand (the first issue date is recalled)
	Resend bool
	// Replaces is the former number of a document whose number changed: the
	// email says the new one cancels and replaces it
	Replaces string
}

// SendInvoice emails an invoice (or purchase order) PDF to the order's
// customer, in the site's default language.
func (m *Mailer) SendInvoice(ctx context.Context, o woo.Order, number, filename string, pdf []byte, opt InvoiceMail) bool {
	to := o.Billing.Email
	if to == "" {
		return false
	}
	lang := m.woo.Lang(ctx)
	if lang != "fr" && lang != "ar" {
		lang = "en"
	}
	values := m.values(ctx, o)
	po := opt.PurchaseOrder
	pick := func(invoice, purchase map[string]string) string {
		if po {
			return purchase[lang]
		}
		return invoice[lang]
	}
	subject := pick(map[string]string{"en": "Your invoice {number} from {site_title}", "fr": "Votre facture {number} – {site_title}", "ar": "فاتورتك {number} من {site_title}"},
		map[string]string{"en": "Your purchase order {number} from {site_title}", "fr": "Votre bon de commande {number} – {site_title}", "ar": "أمر الشراء {number} من {site_title}"})
	if opt.Replaces != "" {
		subject = pick(map[string]string{"en": "Corrected invoice {number} from {site_title}", "fr": "Facture rectifiée {number} – {site_title}", "ar": "فاتورة مصحّحة {number} من {site_title}"},
			map[string]string{"en": "Corrected purchase order {number} from {site_title}", "fr": "Bon de commande rectifié {number} – {site_title}", "ar": "أمر شراء مصحّح {number} من {site_title}"})
	}
	subject = strings.ReplaceAll(fill(subject, values), "{number}", number)
	greeting := map[string]string{"en": "Hi %s,", "fr": "Bonjour %s,", "ar": "مرحبًا %s،"}[lang]
	body := fmt.Sprintf(pick(map[string]string{"en": "Please find attached the invoice %s for your order #%s.", "fr": "Veuillez trouver ci-joint la facture %s de votre commande n°%s.", "ar": "تجد في المرفق الفاتورة %s الخاصة بطلبك رقم %s."},
		map[string]string{"en": "Please find attached the purchase order %s for your order #%s.", "fr": "Veuillez trouver ci-joint le bon de commande %s de votre commande n°%s.", "ar": "تجد في المرفق أمر الشراء %s الخاص بطلبك رقم %s."}), number, o.Number)
	paras := []string{fmt.Sprintf(greeting, orDefault(o.Billing.FirstName, "")), body}
	if opt.Replaces != "" {
		paras = append(paras, fmt.Sprintf(pick(map[string]string{"en": "It cancels and replaces the previous invoice (%s).", "fr": "Elle annule et remplace la précédente (%s).", "ar": "وهي تلغي الفاتورة السابقة (%s) وتحلّ محلّها."},
			map[string]string{"en": "It cancels and replaces the previous purchase order (%s).", "fr": "Il annule et remplace le précédent (%s).", "ar": "وهو يلغي أمر الشراء السابق (%s) ويحلّ محلّه."}), opt.Replaces))
	}
	if (opt.Resend || opt.Replaces != "") && !opt.IssuedAt.IsZero() {
		date := m.woo.LocalTime(ctx, opt.IssuedAt).Format(map[string]string{"en": "January 2, 2006", "fr": "02/01/2006", "ar": "2006-01-02"}[lang])
		paras = append(paras, fmt.Sprintf(pick(map[string]string{"en": "It was first generated on %s.", "fr": "Elle a été générée initialement le %s.", "ar": "صدرت لأول مرة في %s."},
			map[string]string{"en": "It was first generated on %s.", "fr": "Il a été généré initialement le %s.", "ar": "صدر لأول مرة في %s."}), date))
	}
	content := ""
	for _, p := range paras {
		content += "<p>" + template.HTMLEscapeString(p) + "</p>"
	}
	att := []email.Attachment{{MimeType: "application/pdf", FileName: filename, B64: base64.StdEncoding.EncodeToString(pdf)}}
	// the shop's administration address always gets a blind copy
	bcc := strings.TrimSpace(m.woo.Option(ctx, "admin_email"))
	if strings.EqualFold(bcc, to) {
		bcc = ""
	}
	sent := m.sender.SendBcc(ctx, m.from(ctx), to, bcc, subject, m.wrap(ctx, subject, template.HTML(content)), att)
	switch {
	case m.OnInvoice != nil:
		m.OnInvoice(ctx, InvoiceNotice{Number: number, OrderID: o.ID, To: to, Bcc: bcc, Sent: sent, Mail: opt})
	case m.Notify != nil:
		m.Notify(ctx, "customer_invoice_pdf", to, o.ID, sent)
	}
	return sent
}

// InvoiceNotice is an invoice / purchase order email, for the notifications.
type InvoiceNotice struct {
	Number  string
	OrderID uint64
	To, Bcc string
	Sent    bool
	Mail    InvoiceMail
}

// priceOnRequestNotice explains an order with products without a price: to
// the shop, which products need a price (links to their editor) and whom to
// call; to the customer, that the price will be given on the phone.
func priceOnRequestNotice(o woo.Order, customer bool, siteURL string, t func(en, fr, ar string) string) string {
	esc := template.HTMLEscapeString
	phone := strings.TrimSpace(o.Billing.Phone)
	box := `<div style="margin:0 0 16px;padding:12px 16px;border:1px solid #f0b849;border-left:4px solid #f0b849;background:#fff8e5;border-radius:4px">`
	if customer {
		msg := t("The price of some items will be confirmed by phone", "Le prix de certains articles vous sera confirmé par téléphone", "سيتم تأكيد سعر بعض المنتجات عبر الهاتف")
		if phone != "" {
			msg += t(": we will call you at ", " : nous vous appellerons au ", ": سنتصل بك على الرقم ") + phone
		}
		return box + esc(msg+".") + `</div>`
	}
	var b strings.Builder
	b.WriteString(box + "<p style=\"margin:0 0 8px\"><strong>" + esc(t("Products without a price", "Produits sans prix", "منتجات بدون سعر")) + "</strong> — " +
		esc(t("no payment was taken: call the customer to agree on the price", "aucun paiement n'a été demandé : appelez le client pour convenir du prix",
			"لم يُطلب أي دفع: اتصل بالعميل للاتفاق على السعر")))
	if phone != "" {
		b.WriteString(" (" + esc(phone) + ")")
	}
	b.WriteString(esc(t(", then set a price on these products:", ", puis fixez un prix à ces produits :", "، ثم حدّد سعرًا لهذه المنتجات:")) + "</p><ul style=\"margin:0;padding-inline-start:20px\">")
	seen := map[uint64]bool{}
	for _, li := range o.LineItems {
		if !li.NoPrice || seen[li.ProductID] {
			continue
		}
		seen[li.ProductID] = true
		b.WriteString("<li>" + esc(li.Name))
		if siteURL != "" && li.ProductID != 0 {
			b.WriteString(fmt.Sprintf(` — <a href="%s/admin/products/%d">%s</a>`, esc(siteURL), li.ProductID, esc(t("set the price", "fixer le prix", "تحديد السعر"))))
		}
		b.WriteString("</li>")
	}
	b.WriteString("</ul></div>")
	return b.String()
}

var hexColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// IsHexColor tells a colour an email can carry (#rgb or #rrggbb).
func IsHexColor(v string) bool { return hexColor.MatchString(v) }

// textOn is the readable text colour on a #rgb / #rrggbb background.
func textOn(hex string) string {
	h := strings.TrimPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return "#ffffff"
	}
	if (299*(n>>16&255)+587*(n>>8&255)+114*(n&255))/1000 > 160 {
		return "#1f2937"
	}
	return "#ffffff"
}

// BrandColor is the shop's main colour (Appearance), else the emails' one.
func (m *Mailer) BrandColor(ctx context.Context) string {
	if app, err := m.woo.Appearance(ctx, false); err == nil && IsHexColor(app.Colors.Primary) {
		return app.Colors.Primary
	}
	return m.color(ctx, "base")
}

// brandLogo is the shop's logo (Appearance), else WooCommerce's email header
// image; "" (the shop's name is written) when there is none, or only an SVG,
// which the mail clients don't show.
func (m *Mailer) brandLogo(ctx context.Context) string {
	logos := []string{}
	if app, err := m.woo.Appearance(ctx, false); err == nil && app.Logo != nil {
		logos = append(logos, app.Logo.Src)
	}
	for _, src := range append(logos, m.woo.Option(ctx, "woocommerce_email_header_image")) {
		file, _, _ := strings.Cut(strings.ToLower(src), "?")
		if src != "" && !strings.HasSuffix(file, ".svg") && !strings.HasPrefix(file, "data:") {
			return src
		}
	}
	return ""
}

// WrapBrand puts a newsletter's content in the emails' layout with the
// shop's own look: its logo, and a banner of its main colour (or of banner,
// when set), under heading.
func (m *Mailer) WrapBrand(ctx context.Context, heading string, content template.HTML, banner string) string {
	if !IsHexColor(banner) {
		banner = m.BrandColor(ctx)
	}
	l := look{base: banner, baseText: textOn(banner), logo: m.brandLogo(ctx)}
	if l.baseText == "#ffffff" { // a light colour would not read on white
		l.style = `<style>a{color:` + banner + `}</style>`
	}
	return m.layout(ctx, heading, content, l)
}

// FromAddress is the shop's sender address (WooCommerce's "From" address,
// else the default one).
func (m *Mailer) FromAddress(ctx context.Context) string { return m.from(ctx) }

// Sender is the transport the shop's emails go through.
func (m *Mailer) Sender() *email.Sender { return m.sender }

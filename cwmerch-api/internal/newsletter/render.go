package newsletter

import (
	"context"
	"html/template"
	"regexp"
	"strings"
)

var (
	tagRe      = regexp.MustCompile(`<[^>]*>`)
	relSrcRe   = regexp.MustCompile(`(?i)(\s(?:src|href))=(["'])/([^/"'][^"']*)?(["'])`)
	breakLines = strings.NewReplacer("\r\n", "<br>", "\n", "<br>")
)

func stripTags(html string) string { return tagRe.ReplaceAllString(html, "") }

// absolute makes the shop's relative links and images absolute (a mail
// client has no base address): /v1/... is the API's, the rest the shop's.
func (s *Service) absolute(html string) string {
	return relSrcRe.ReplaceAllStringFunc(html, func(m string) string {
		p := relSrcRe.FindStringSubmatch(m)
		base := s.UIBaseURL
		if strings.HasPrefix(p[3], "v1/") {
			base = s.APIBaseURL
		}
		return p[1] + "=" + p[2] + base + "/" + p[3] + p[4]
	})
}

// UnsubscribeURL is an address' unsubscribe link.
func (s *Service) UnsubscribeURL(token string) string {
	return s.APIBaseURL + "/v1/newsletter/unsubscribe?t=" + token
}

var footerText = map[string]string{
	"en": "You receive this email as a customer or subscriber of %s.",
	"fr": "Vous recevez cet email en tant que client ou abonné de %s.",
	"ar": "تصلك هذه الرسالة بصفتك عميلًا أو مشتركًا في %s.",
}

var unsubscribeText = map[string]string{"en": "Unsubscribe", "fr": "Se désinscrire", "ar": "إلغاء الاشتراك"}

// Render builds a campaign's email for one recipient: its subject and HTML
// (the shop's logo and main colour, the preheader, the footer and the
// unsubscribe link).
func (s *Service) Render(ctx context.Context, c Campaign, x Subscriber, st Settings) (string, string) {
	site := s.woo.Option(ctx, "blogname")
	unsub := s.UnsubscribeURL(x.token)
	values := map[string]string{
		"first_name": x.FirstName, "last_name": x.LastName, "email": x.Email, "site_title": site,
		"site_url": s.UIBaseURL, "unsubscribe_url": unsub,
	}
	fill := func(text string, escape bool) string {
		for k, v := range values {
			if escape {
				v = template.HTMLEscapeString(v)
			}
			text = strings.ReplaceAll(text, "{"+k+"}", v)
		}
		return text
	}
	subject := strings.TrimSpace(fill(c.Subject, false))
	heading := strings.TrimSpace(fill(c.Heading, false))
	if heading == "" {
		heading = subject
	}
	lang := s.woo.Lang(ctx)
	var b strings.Builder
	if p := strings.TrimSpace(fill(c.Preheader, false)); p != "" {
		// shown by the mail clients next to the subject, not in the email
		b.WriteString(`<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent">` + template.HTMLEscapeString(p) + `</div>`)
	}
	b.WriteString(fill(c.Body, true))
	b.WriteString(`<hr style="border:0;border-top:1px solid #e5e5e5;margin:32px 0 16px"><p style="color:#8a8a8a;font-size:12px;line-height:1.5;text-align:center">`)
	if st.Footer != "" {
		b.WriteString(breakLines.Replace(template.HTMLEscapeString(fill(st.Footer, false))) + "<br>")
	}
	line := footerText[lang]
	if line == "" {
		line = footerText["en"]
	}
	label := unsubscribeText[lang]
	if label == "" {
		label = unsubscribeText["en"]
	}
	b.WriteString(template.HTMLEscapeString(strings.Replace(line, "%s", site, 1)) + ` <a href="` + template.HTMLEscapeString(unsub) +
		`" style="color:#8a8a8a;text-decoration:underline">` + label + `</a></p>`)
	return subject, s.absolute(s.mailer.WrapBrand(ctx, heading, template.HTML(b.String()), st.BannerColor))
}

// defaultFrom is the sender when the newsletter has none of its own: the
// shop's "From" address, else its administration email, else
// CWMERCH_MAIL_FROM.
func (s *Service) defaultFrom(ctx context.Context) string {
	return firstEmail(s.mailer.Sender().From(),
		s.woo.Option(ctx, "woocommerce_email_from_address"), s.woo.Option(ctx, "admin_email"))
}

// firstEmail is the first valid address, else def.
func firstEmail(def string, addrs ...string) string {
	for _, a := range addrs {
		if a = strings.TrimSpace(a); a != "" && validEmail(a) {
			return a
		}
	}
	return def
}

// from is the campaign's sender and reply-to addresses.
func (s *Service) from(ctx context.Context, st Settings) (string, string) {
	from := st.FromEmail
	if from == "" {
		from = s.defaultFrom(ctx)
	}
	return from, st.ReplyTo
}

// SendTest sends a campaign (saved or not) to one address now, with
// "[TEST]" before its subject: its unsubscribe link does nothing.
func (s *Service) SendTest(ctx context.Context, c Campaign, to string) (string, error) {
	addr := normEmail(to)
	if addr == "" {
		return "", refuse(400, "errors.invalidEmail", "Invalid email address")
	}
	transport := s.mailer.Sender().Transport(ctx)
	if transport == "" {
		return "", refuse(400, "errors.noEmailTransport", "No email transport is configured (Settings > Emails)")
	}
	x, found, err := s.subscriberByEmail(ctx, addr)
	if err != nil {
		return transport, err
	}
	if !found {
		x = Subscriber{Email: addr}
	}
	x.token = "test"
	st := s.Settings(ctx)
	subject, html := s.Render(ctx, c, x, st)
	from, replyTo := s.from(ctx, st)
	files, err := s.emailAttachments(ctx, c)
	if err != nil {
		return transport, err
	}
	if err := s.mailer.Sender().SendBulk(ctx, from, addr, replyTo, "[TEST] "+subject, html, files); err != nil {
		return transport, refuse(502, "errors.emailNotSent", err.Error())
	}
	return transport, nil
}

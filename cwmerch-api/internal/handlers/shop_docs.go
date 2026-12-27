package handlers

import (
	"reflect"

	"cwmerch-api/internal/invoicing"
	"cwmerch-api/internal/newsletter"
	"cwmerch-api/internal/openapi"
	"cwmerch-api/internal/payments"
	"cwmerch-api/internal/woo"
)

// shopDocs documents the storefront and back-office routes: the JSON body
// (reflected from the struct the handler decodes) and the query parameters.
func shopDocs() map[string]openapi.EndpointDoc {
	t := reflect.TypeOf
	body := func(v any) openapi.EndpointDoc { return openapi.EndpointDoc{Body: t(v)} }
	p := func(name string) openapi.Param { return openapi.Param{Name: name} }
	n := func(name string) openapi.Param { return openapi.Param{Name: name, Type: "integer"} }
	num := func(name string) openapi.Param { return openapi.Param{Name: name, Type: "number"} }
	b := func(name string) openapi.Param { return openapi.Param{Name: name, Type: "boolean"} }
	q := func(params ...openapi.Param) openapi.EndpointDoc { return openapi.EndpointDoc{Query: params} }
	paging := []openapi.Param{n("page"), n("perPage")}
	with := func(extra ...openapi.Param) openapi.EndpointDoc { return q(append(extra, paging...)...) }

	return map[string]openapi.EndpointDoc{
		// --- public shop ---
		"GET /v1/shop/countries": q(p("lang")),
		"GET /v1/countries":      q(p("lang")),
		"GET /v1/shop/products": with(p("search"), p("category"), p("tag"), num("minPrice"), num("maxPrice"), b("onSale"), b("featured"),
			p("orderby"), p("order"), p("include"), p("exclude")),
		"GET /v1/shop/categories":    q(b("hideEmpty")),
		"POST /v1/shop/cart":         body(woo.CartRequest{}),
		"POST /v1/shop/checkout":     body(checkoutPayload{}),
		"GET /v1/shop/orders/{id}":   q(openapi.Param{Name: "key", Required: true}),
		"GET /v1/seo/html":           q(openapi.Param{Name: "path", Required: true}),
		"PUT /v1/users/me/addresses": body(addressesPayload{}),
		"GET /v1/users/me/orders/":   with(p("status")),

		// --- catalogue ---
		"GET /v1/admin/products/": with(p("search"), p("status"), p("type"), p("category"), p("tag"), p("stockStatus"), b("onSale"),
			b("featured"), p("orderby"), p("order"), p("include"), p("exclude")),
		"POST /v1/admin/products/":                             body(woo.ProductInput{}),
		"PUT /v1/admin/products/{id}":                          body(woo.ProductInput{}),
		"DELETE /v1/admin/products/{id}":                       q(b("force")),
		"POST /v1/admin/products/{id}/variations/":             body(woo.VariationInput{}),
		"PUT /v1/admin/products/{id}/variations/{variationId}": body(woo.VariationInput{}),
		// a .glb file is multipart ("file", optional "poster" and "alt"); this
		// JSON body downloads one from an address
		"POST /v1/admin/products/{id}/models":          body(modelImport{}),
		"PUT /v1/admin/products/{id}/models":           body([]woo.ModelOrder{}),
		"POST /v1/admin/prestashop/test":               body(prestashopPayload{}),
		"POST /v1/admin/prestashop/import":             body(prestashopPayload{}),
		"POST /v1/admin/categories/":                   body(woo.TermInput{}),
		"PUT /v1/admin/categories/{id}":                body(woo.TermInput{}),
		"PUT /v1/admin/categories/{id}/product-order":  body(woo.CategoryProductOrderInput{}),
		"PUT /v1/admin/swatches":                       body(woo.SwatchesInput{}),
		"POST /v1/admin/tags/":                         body(woo.TermInput{}),
		"PUT /v1/admin/tags/{id}":                      body(woo.TermInput{}),
		"POST /v1/admin/shipping/classes/":             body(woo.TermInput{}),
		"PUT /v1/admin/shipping/classes/{id}":          body(woo.TermInput{}),
		"POST /v1/admin/attributes/":                   body(woo.AttributeInput{}),
		"PUT /v1/admin/attributes/{id}":                body(woo.AttributeInput{}),
		"POST /v1/admin/attributes/{id}/terms/":        body(woo.TermInput{}),
		"PUT /v1/admin/attributes/{id}/terms/{termId}": body(woo.TermInput{}),
		"GET /v1/admin/media/":                         with(p("search"), p("from"), p("to"), p("type"), p("folder"), p("sort"), b("models")),
		"POST /v1/admin/media/folders":                 body(woo.TermInput{}),
		"PUT /v1/admin/media/folders/{id}":             body(woo.TermInput{}),
		"PUT /v1/admin/media/{id}": body(struct {
			Alt string `json:"alt"`
		}{}),
		"PUT /v1/admin/media/alts": body(struct {
			Images []woo.ImageAltUpdate `json:"images"`
		}{}),

		// --- orders ---
		"GET /v1/admin/orders/":              with(p("status"), p("search"), n("customer"), p("from"), p("to"), p("deliveryFrom"), p("deliveryTo")),
		"POST /v1/admin/orders/":             body(adminOrderPayload{}),
		"PUT /v1/admin/orders/{id}":          body(woo.OrderUpdate{}),
		"PATCH /v1/admin/orders/{id}":        body(woo.OrderUpdate{}),
		"DELETE /v1/admin/orders/{id}":       q(b("force")),
		"POST /v1/admin/orders/{id}/notes/":  body(notePayload{}),
		"POST /v1/admin/orders/{id}/refunds": body(woo.RefundInput{}),
		"POST /v1/admin/orders/{id}/emails":  body(orderEmailPayload{}),

		// --- appearance images ---
		"POST /v1/admin/appearance/import-images": body(importImagesPayload{}),
		// --- search and replace ---
		"POST /v1/admin/search-replace": body(searchReplacePayload{}),
		// --- SEO ---
		"PUT /v1/admin/seo/settings":              body(woo.SEOSettings{}),
		"POST /v1/admin/seo/analyze":              body(seoTarget{}),
		"GET /v1/ai/prompt-template":              with(p("lng")),
		"POST /v1/ai/mcp/":                        body(mcpRequest{}),
		"POST /v1/admin/seo/suggest":              body(seoSuggestPayload{}),
		"GET /v1/admin/seo/overview":              with(p("type"), p("search")),
		"PUT /v1/admin/seo/products/{id}":         body(woo.SEOMeta{}),
		"PUT /v1/admin/seo/terms/{taxonomy}/{id}": body(woo.SEOMeta{}),
		"GET /v1/seo/head":                        with(p("path")),
		// --- WordPress pages and blog posts ---
		"GET /v1/shop/content":               with(p("path")),
		"GET /v1/shop/blog":                  with(p("search"), p("category"), p("tag")),
		"GET /v1/admin/content/":             with(p("type"), p("search"), p("status"), p("category"), p("tag")),
		"POST /v1/admin/content/":            body(woo.ContentInput{}),
		"PUT /v1/admin/content/{id}":         body(woo.ContentInput{}),
		"PUT /v1/admin/content-settings":     body(woo.ContentSettings{}),
		"POST /v1/admin/blog-categories/":    body(woo.TermInput{}),
		"PUT /v1/admin/blog-categories/{id}": body(woo.TermInput{}),
		"POST /v1/admin/blog-tags/":          body(woo.TermInput{}),
		"PUT /v1/admin/blog-tags/{id}":       body(woo.TermInput{}),
		"PUT /v1/admin/seo/content/{id}":     body(woo.SEOMeta{}),
		// --- announcements ---
		"GET /v1/admin/announcements/":     with(p("search"), p("status")),
		"POST /v1/admin/announcements/":    body(woo.AnnouncementInput{}),
		"PUT /v1/admin/announcements/{id}": body(woo.AnnouncementInput{}),
		// --- testimonials ---
		"GET /v1/admin/testimonials/":     with(p("search"), p("displayed"), p("page"), p("perPage")),
		"POST /v1/admin/testimonials/":    body(woo.TestimonialInput{}),
		"PUT /v1/admin/testimonials/{id}": body(woo.TestimonialInput{}),
		"PUT /v1/admin/testimonials/{id}/displayed": body(struct {
			Displayed bool `json:"displayed"`
		}{}),
		"POST /v1/admin/testimonials/{id}/move": body(struct {
			Direction string `json:"direction"`
		}{}),
		"GET /v1/shop/testimonials": with(p("page"), p("perPage")),
		// --- newsletter ---
		"PUT /v1/admin/newsletter/settings":         body(newsletter.Settings{}),
		"GET /v1/admin/newsletter/audience":         with(p("lists")),
		"POST /v1/admin/newsletter/lists":           body(newsletter.ListInput{}),
		"PUT /v1/admin/newsletter/lists/{id}":       body(newsletter.ListInput{}),
		"GET /v1/admin/newsletter/subscribers":      with(p("list"), p("status"), p("search"), p("page"), p("perPage")),
		"POST /v1/admin/newsletter/subscribers":     body(newsletter.SubscriberInput{}),
		"PUT /v1/admin/newsletter/subscribers/{id}": body(newsletter.SubscriberInput{}),
		// the sibling ".../subscribers/import-file" is multipart (a CSV or XLSX
		// file in field "file", the list id in field "list"), so it carries no
		// JSON body to document here.
		"POST /v1/admin/newsletter/subscribers/import": body(struct {
			List uint64 `json:"list"`
			Text string `json:"text"`
		}{}),
		"GET /v1/admin/newsletter/campaigns":                   with(p("status"), p("search"), p("page"), p("perPage")),
		"POST /v1/admin/newsletter/campaigns":                  body(newsletter.CampaignInput{}),
		"PUT /v1/admin/newsletter/campaigns/{id}":              body(newsletter.CampaignInput{}),
		"GET /v1/admin/newsletter/campaigns/{id}/recipients":   with(p("status"), p("page"), p("perPage")),
		"POST /v1/admin/newsletter/campaigns/{id}/attachments": body(newsletter.AttachmentInput{}),
		"POST /v1/admin/newsletter/campaigns/{id}/test": body(struct {
			Email string `json:"email"`
		}{}),
		"POST /v1/admin/newsletter/campaigns/{id}/send": body(struct {
			At string `json:"at"`
		}{}),
		"POST /v1/shop/newsletter/subscribe": body(struct {
			Email     string `json:"email"`
			FirstName string `json:"firstName"`
		}{}),
		// --- coupons / settings ---
		"GET /v1/admin/coupons/":                                 with(p("search")),
		"POST /v1/admin/coupons/":                                body(woo.Coupon{}),
		"PUT /v1/admin/coupons/{id}":                             body(woo.Coupon{}),
		"DELETE /v1/admin/coupons/{id}":                          q(b("force")),
		"PUT /v1/admin/settings/":                                body(settingsPayload{}),
		"GET /v1/admin/taxes/":                                   q(p("class")),
		"POST /v1/admin/taxes/":                                  body(woo.TaxRate{}),
		"PUT /v1/admin/taxes/{id}":                               body(woo.TaxRate{}),
		"POST /v1/admin/tax-classes/":                            body(namePayload{}),
		"POST /v1/admin/shipping/zones/":                         body(woo.ZoneInput{}),
		"PUT /v1/admin/shipping/zones/{id}":                      body(woo.ZoneInput{}),
		"POST /v1/admin/shipping/zones/{id}/methods/":            body(methodPayload{}),
		"PUT /v1/admin/shipping/zones/{id}/methods/{instanceId}": body(woo.MethodInput{}),
		"PUT /v1/admin/payment-gateways/{id}":                    body(woo.GatewayUpdate{}),
		"PUT /v1/admin/emails/{id}":                              body(woo.EmailSettings{}),
		"PUT /v1/admin/appearance/":                              body(woo.Appearance{}),

		// --- shop switch, online payments, invoices ---
		"POST /v1/admin/clone":                           body(clonePayload{}),
		"POST /v1/admin/clone/test":                      body(clonePayload{}),
		"PUT /v1/admin/cwcloud-settings":                 body(woo.CWCloudSettingsInput{}),
		"POST /v1/admin/cwcloud-settings/test-email":     body(testEmailPayload{}),
		"PUT /v1/admin/analytics":                        body(woo.AnalyticsInput{}),
		"PUT /v1/admin/permalinks":                       body(woo.PermalinksInput{}),
		"PUT /v1/admin/shop-config":                      body(woo.ShopConfig{}),
		"PUT /v1/admin/payment-providers/{id}":           body(payments.ProviderUpdate{}),
		"GET /v1/shop/orders/{id}/payment":               q(openapi.Param{Name: "key", Required: true}),
		"GET /v1/shop/orders/{id}/document":              q(openapi.Param{Name: "key", Required: true}, openapi.Param{Name: "download"}),
		"POST /v1/shop/orders/{id}/pay":                  q(openapi.Param{Name: "key", Required: true}),
		"GET /v1/payments/{provider}/webhook":            q(p("payment_ref"), p("payment_id"), p("success")),
		"PUT /v1/admin/invoicing/settings":               body(invoicing.Settings{}),
		"PUT /v1/admin/invoicing/country-defaults/{iso}": body(invoicing.CountryDefaults{}),
		"POST /v1/admin/invoicing/apply-defaults":        body(applyDefaultsPayload{}),
		"POST /v1/admin/invoicing/preview":               body(previewPayload{}),
		"GET /v1/admin/invoices/":                        with(p("search")),
	}
}

// Package router wires every cwmerch endpoint. The OpenAPI document is
// generated from this router after every route is registered, so it can
// never drift from the code; Swagger UI serves it at "/".
package router

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"cwmerch-api/internal/handlers"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/openapi"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/telemetry"
	"cwmerch-api/internal/woo"
)

// Handlers is every handler the router mounts.
type Handlers struct {
	User       *handlers.UserHandler
	Admin      *handlers.AdminHandler
	MFA        *handlers.MFAHandler
	ApiKey     *handlers.ApiKeyHandler
	OIDC       *handlers.OIDCHandler
	Contact    *handlers.ContactHandler
	AI         *handlers.AIHandler
	AIDownload *handlers.AIDownloadHandler
	IPBan      *handlers.IPBanHandler
	Shop       *handlers.ShopHandler
	ShopAdmin  *handlers.ShopAdminHandler
	Reports    *handlers.ReportsHandler
	Reviews    *handlers.ReviewsHandler
	Customers  *handlers.CustomersHandler
	Commerce   *handlers.CommerceHandler
	Clone      *handlers.CloneHandler
	SEO        *handlers.SEOHandler
	Content    *handlers.ContentHandler
	// SearchReplace: the database search and replace (superusers).
	SearchReplace *handlers.SearchReplaceHandler
	// Newsletter: mailing lists, subscribers and campaigns.
	Newsletter *handlers.NewsletterHandler
	// MediaImport copies the images served from elsewhere into the database.
	MediaImport *handlers.MediaImportHandler
	// MediaStorage moves the media files between the database and S3.
	MediaStorage *handlers.MediaStorageHandler
	// Infra: the infrastructure settings (S3, AI downloads).
	Infra *handlers.InfraHandler
	// Shopify imports a Shopify shop (CSV exports or Admin API).
	Shopify *handlers.ShopifyHandler
	// Prestashop imports a PrestaShop shop (from its database).
	Prestashop *handlers.PrestashopHandler
	// Odoo imports an Odoo shop (its database or its API).
	Odoo *handlers.OdooHandler
	// Magento imports a Magento 2 shop (its database).
	Magento *handlers.MagentoHandler
	// WooCommerce imports another WooCommerce or cwmerch shop (its database).
	WooCommerce *handlers.WooImportHandler
}

// Config is what the router needs besides the handlers.
type Config struct {
	Users              *store.UserStore
	ApiKeys            middleware.ApiKeyVerifier
	JWTSecret          string
	ActivationMode     string
	CorsEnabled        bool
	CorsAllowedOrigins []string
	Version            string
	ManifestPath       string
	Telemetry          *telemetry.Providers
	Observe            middleware.EndpointObserver
	MetricsHandler     http.Handler
	Sessions           middleware.VisitorStore
	Enricher           middleware.Enricher
	BanAlerter         *middleware.BanAlerter
	OnServerError      middleware.ErrorFunc
	// APIOnly disables the storefront/back-office routes: cwmerch then
	// only serves as an AI agent (+ API keys, MFA, accounting exports) next to
	// an unchanged WooCommerce.
	APIOnly bool
}

func New(h Handlers, c Config) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Correlation)
	r.Use(middleware.Instrument(c.Telemetry.Tracer, c.Telemetry.Logger, c.Observe, c.OnServerError))
	if c.CorsEnabled {
		r.Use(cors.Handler(cors.Options{
			AllowedOrigins: c.CorsAllowedOrigins,
			AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowedHeaders: []string{"Authorization", "Content-Type", "X-Api-Key", "X-Cid", "Mcp-Protocol-Version", "Mcp-Session-Id"},
			ExposedHeaders: []string{"Content-Disposition", "X-Cid"},
		}))
	}
	if c.Sessions != nil {
		r.Use(middleware.BanIP(c.Sessions, c.Enricher, c.BanAlerter, c.JWTSecret, c.ApiKeys))
	}

	auth := middleware.Auth(c.JWTSecret, c.ApiKeys)
	optional := middleware.OptionalAuth(c.JWTSecret, c.ApiKeys)
	active := middleware.RequireActiveUser(c.Users, c.ActivationMode, c.BanAlerter)
	manager := middleware.RequireManager(c.Users)
	superuser := middleware.RequireSuperuser(c.Users)
	// preprod mode: the storefront's data for the shop's administrators only
	preprod := h.Commerce.PreprodGate(auth)

	// uptime probes: "pong" in plain text
	r.Get("/ping", handlers.Ping)
	r.Head("/ping", handlers.Ping)

	r.Route("/v1", func(r chi.Router) {
		r.Get("/health", handlers.Health)
		r.Get("/ping", handlers.Ping)
		r.Head("/ping", handlers.Ping)
		r.Get("/manifest", handlers.NewManifestHandler(c.ManifestPath))
		r.Get("/assets/logo.png", handlers.AssetsLogo)
		r.With(preprod).Post("/contact", h.Contact.Create)
		r.Get("/countries", h.Shop.AllCountries)
		r.Get("/currencies", h.Shop.Currencies)
		if h.AIDownload != nil {
			r.Get("/ai-downloads/{id}", h.AIDownload.Download)
		}

		r.Route("/oidc", func(r chi.Router) {
			r.Get("/", h.OIDC.ListProviders)
			r.Get("/callback", h.OIDC.FrontendCallback)
			r.Get("/{provider}/login", h.OIDC.Login)
			r.Get("/{provider}/callback", h.OIDC.Callback)
		})

		r.Get("/user/confirmation", h.User.Confirm)
		// Shopify import: the OAuth callback (the merchant's browser, sent
		// back by Shopify; identified by its state, HMAC checked)
		r.Get("/shopify/oauth/callback", h.Shopify.OAuthCallback)

		r.Route("/users", func(r chi.Router) {
			r.Post("/", h.User.Register)
			r.Post("/login", h.User.Login)
			r.Post("/forgot-password", h.User.ForgotPassword)
			r.Post("/reset-password", h.User.ResetPassword)
			// public: the link may be opened on another device than the one signed in
			r.Post("/email/confirm", h.User.ConfirmEmailChange)
			r.Route("/login/mfa", func(r chi.Router) {
				r.Post("/totp", h.MFA.LoginTOTP)
				r.Post("/webauthn/begin", h.MFA.LoginWebAuthnBegin)
				r.Post("/webauthn/finish", h.MFA.LoginWebAuthnFinish)
			})
			r.Group(func(r chi.Router) {
				r.Use(auth)
				r.Get("/me", h.User.Me)
				r.Post("/logout", h.User.Logout)
				r.Group(func(r chi.Router) {
					r.Use(active)
					r.Put("/me", h.User.UpdateProfile)
					r.Post("/me/email", h.User.RequestEmailChange)
					r.Put("/me/picture", h.User.UpdatePicture)
					r.Route("/me/api-keys", func(r chi.Router) {
						r.Get("/", h.ApiKey.List)
						r.Post("/", h.ApiKey.Create)
						r.Delete("/{id}", h.ApiKey.Delete)
					})
					r.Route("/me/mfa", func(r chi.Router) {
						r.Get("/", h.MFA.Status)
						r.Post("/totp/setup", h.MFA.TOTPSetup)
						r.Post("/totp/confirm", h.MFA.TOTPConfirm)
						r.Delete("/totp", h.MFA.TOTPDisable)
						r.Post("/webauthn/register/begin", h.MFA.WebAuthnRegisterBegin)
						r.Post("/webauthn/register/finish", h.MFA.WebAuthnRegisterFinish)
						r.Delete("/webauthn/{credentialId}", h.MFA.WebAuthnDelete)
					})
					if !c.APIOnly {
						r.Get("/me/addresses", h.Shop.MyAddresses)
						r.Put("/me/addresses", h.Shop.UpdateMyAddresses)
						r.Get("/me/orders/", h.Shop.MyOrders)
						r.Get("/me/orders", h.Shop.MyOrders)
						r.Get("/me/orders/{id}", h.Shop.MyOrder)
						r.Get("/me/orders/{id}/invoice", h.Commerce.MyInvoice)
						r.Get("/me/downloads", h.Shop.MyDownloads)
						r.Get("/me/downloads/{productId}/{downloadId}", h.Shop.Download)
					}
				})
			})
		})

		// --- public storefront ---
		r.Route("/shop", func(r chi.Router) {
			r.Get("/settings", h.Shop.Settings)
			r.Get("/countries", h.Shop.Countries)
			r.Get("/appearance", h.Shop.Appearance)
			r.Get("/icon/{size}", h.Shop.Icon)
			r.Get("/themes", h.Shop.Themes)
			r.Get("/custom.css", h.Shop.CustomCSS)
			// the rest: the shop's administrators only in preprod mode (the
			// settings, appearance and icons above draw the sign-in screen)
			r.With(preprod).Get("/announcements", h.Shop.Announcements)
			r.With(preprod).Get("/testimonials", h.Shop.Testimonials)
			r.With(preprod).Get("/pages/{slug}", h.Shop.Page)
			// the WordPress pages and the blog
			r.With(preprod).Get("/content", h.Content.Resolve)
			r.With(preprod).Get("/blog", h.Content.Blog)
			r.With(preprod).Get("/newsletter", h.Newsletter.ShopForm)
			r.With(preprod).Post("/newsletter/subscribe", h.Newsletter.Subscribe)
			// paying an order already placed keeps working when the shop closes
			r.With(preprod).Get("/orders/{id}/payment", h.Commerce.PaymentStatus)
			r.With(preprod).Get("/orders/{id}/document", h.Commerce.OrderDocument)
			r.With(preprod).Post("/orders/{id}/pay", h.Commerce.Pay)
			r.Group(func(r chi.Router) {
				r.Use(preprod, h.Commerce.RequireShopOpen)
				r.Get("/products", h.Shop.Products)
				r.Get("/products/{idOrSlug}", h.Shop.Product)
				r.Get("/products/{id}/reviews", h.Reviews.ShopList)
				r.With(optional).Post("/products/{id}/reviews", h.Reviews.ShopCreate)
				r.Get("/categories", h.Shop.Categories)
				r.Get("/tags", h.Shop.Tags)
				r.Get("/tags/{slug}/contents", h.Shop.TagContents)
				// the visitor chatbot (an option, off by default; rate limited per IP)
				r.Get("/chat", h.AI.VisitorChatConfig)
				r.With(optional).Post("/chat", h.AI.VisitorChat)
				if !c.APIOnly {
					r.With(optional).Post("/cart", h.Shop.Cart)
					r.With(optional).Post("/checkout", h.Shop.Checkout)
				}
			})
			if !c.APIOnly {
				r.With(preprod).Get("/orders/{id}", h.Shop.OrderReceived)
			}
		})
		// newsletter: the unsubscribe page of every email (no preprod gate:
		// it must always work), the storefront form
		r.Get("/newsletter/unsubscribe", h.Newsletter.Unsubscribe)
		r.Post("/newsletter/unsubscribe", h.Newsletter.Unsubscribe)
		r.Get("/seo/html", h.Shop.SEOHTML)
		r.With(preprod).Get("/seo/head", h.SEO.Head)
		r.Get("/payments/{provider}/webhook", h.Commerce.Webhook)
		r.Post("/payments/{provider}/webhook", h.Commerce.Webhook)
		r.Get("/media/*", h.Shop.Media)
		r.Get("/files/{id}/{name}", h.Shop.File)

		// --- back office (shop managers and administrators) ---
		r.Route("/admin", func(r chi.Router) {
			r.Use(auth, active)
			r.Group(func(r chi.Router) {
				r.Use(manager)
				r.Get("/dashboard", h.ShopAdmin.Dashboard)
				r.Get("/category-visibility", h.ShopAdmin.CategoryVisibility)
				r.Put("/category-visibility", h.ShopAdmin.SaveCategoryVisibility)
				r.Get("/ai/visitor-chat", h.AI.VisitorChatAdmin)
				r.Put("/ai/visitor-chat", h.AI.SaveVisitorChat)
				// IP management: the addresses seen (members, location), bans
				r.Route("/ip-bans", func(r chi.Router) {
					r.Get("/", h.IPBan.ListIPs)
					r.Get("/stats", h.IPBan.Stats)
					r.Put("/", h.IPBan.BanIP)
				})
				r.Route("/reports", func(r chi.Router) {
					r.Get("/summary", h.Reports.Summary)
					r.Get("/sales", h.Reports.Sales)
					r.Get("/top-products", h.Reports.TopProducts)
					r.Get("/top-categories", h.Reports.TopCategories)
					r.Get("/stock", h.Reports.Stock)
					r.Get("/customers", h.Reports.Customers)
				})
				r.Route("/accounting", func(r chi.Router) {
					r.Get("/turnover", h.Reports.Turnover)
					r.Get("/balance", h.Reports.Balance)
					r.Get("/ledger", h.Reports.Ledger)
				})
				r.Route("/products", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Products)
					r.Post("/", h.ShopAdmin.CreateProduct)
					r.Get("/{id}", h.ShopAdmin.Product)
					r.Put("/{id}", h.ShopAdmin.UpdateProduct)
					r.Delete("/{id}", h.ShopAdmin.DeleteProduct)
					r.Post("/{id}/restore", h.ShopAdmin.RestoreProduct)
					r.Get("/{id}/fields", h.ShopAdmin.ProductFieldValues)
					r.Put("/{id}/fields", h.ShopAdmin.SaveProductFieldValues)
					r.Get("/{id}/models", h.ShopAdmin.ProductModels)
					r.Post("/{id}/models", h.ShopAdmin.AddProductModel)
					r.Put("/{id}/models", h.ShopAdmin.SaveProductModels)
					r.Delete("/{id}/models/{modelId}", h.ShopAdmin.DeleteProductModel)
					r.Post("/{id}/duplicate", h.ShopAdmin.DuplicateProduct)
					r.Get("/{id}/variations/", h.ShopAdmin.Variations)
					r.Get("/{id}/variations", h.ShopAdmin.Variations)
					r.Post("/{id}/variations/", h.ShopAdmin.CreateVariation)
					r.Post("/{id}/variations", h.ShopAdmin.CreateVariation)
					r.Post("/{id}/variations/generate", h.ShopAdmin.GenerateVariations)
					r.Put("/{id}/variations/{variationId}", h.ShopAdmin.UpdateVariation)
					r.Delete("/{id}/variations/{variationId}", h.ShopAdmin.DeleteVariation)
				})
				mountTerms := func(path, taxonomy string) {
					list, create, update, del := h.ShopAdmin.Terms(taxonomy)
					r.Route(path, func(r chi.Router) {
						r.Get("/", list)
						r.Post("/", create)
						r.Put("/{id}", update)
						r.Delete("/{id}", del)
					})
				}
				r.Get("/categories/{id}/product-order", h.ShopAdmin.CategoryProductOrder)
				r.Put("/categories/{id}/product-order", h.ShopAdmin.SaveCategoryProductOrder)
				mountTerms("/categories", woo.TaxCategory)
				mountTerms("/tags", woo.TaxTag)
				mountTerms("/shipping/classes", woo.TaxShippingClass)
				r.Route("/attributes", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Attributes)
					r.Post("/", h.ShopAdmin.CreateAttribute)
					r.Put("/{id}", h.ShopAdmin.UpdateAttribute)
					r.Delete("/{id}", h.ShopAdmin.DeleteAttribute)
					r.Get("/{id}/terms/", h.ShopAdmin.AttributeTerms)
					r.Get("/{id}/terms", h.ShopAdmin.AttributeTerms)
					r.Post("/{id}/terms/", h.ShopAdmin.AttributeTerms)
					r.Post("/{id}/terms", h.ShopAdmin.AttributeTerms)
					r.Put("/{id}/terms/{termId}", h.ShopAdmin.AttributeTerms)
					r.Delete("/{id}/terms/{termId}", h.ShopAdmin.AttributeTerms)
				})
				r.Get("/media/", h.ShopAdmin.Media)
				r.Get("/media", h.ShopAdmin.Media)
				r.Post("/media/", h.ShopAdmin.UploadMedia)
				r.Post("/media", h.ShopAdmin.UploadMedia)
				r.Get("/media/facets", h.ShopAdmin.MediaFacets)
				r.Get("/media/folders", h.ShopAdmin.MediaFolders)
				r.Get("/media/folders/", h.ShopAdmin.MediaFolders)
				{
					_, create, update, del := h.ShopAdmin.Terms(woo.TaxMediaFolder)
					r.Post("/media/folders", create)
					r.Post("/media/folders/", create)
					r.Put("/media/folders/{id}", update)
					r.Delete("/media/folders/{id}", del)
				}
				r.Put("/media/alts", h.ShopAdmin.UpdateMediaAlts)
				r.Put("/media/folder", h.ShopAdmin.FileMedia)
				r.Get("/media/{id:[0-9]+}", h.ShopAdmin.MediaItem)
				r.Put("/media/{id:[0-9]+}", h.ShopAdmin.UpdateMediaAlt)
				r.Delete("/media/{id:[0-9]+}", h.ShopAdmin.DeleteMedia)
				r.Route("/orders", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Orders)
					r.Post("/", h.ShopAdmin.CreateOrder)
					r.Get("/{id}", h.ShopAdmin.Order)
					r.Put("/{id}", h.ShopAdmin.UpdateOrder)
					r.Patch("/{id}", h.ShopAdmin.UpdateOrder)
					r.Delete("/{id}", h.ShopAdmin.DeleteOrder)
					r.Get("/{id}/notes/", h.ShopAdmin.Notes)
					r.Get("/{id}/notes", h.ShopAdmin.Notes)
					r.Post("/{id}/notes/", h.ShopAdmin.AddNote)
					r.Post("/{id}/notes", h.ShopAdmin.AddNote)
					r.Delete("/{id}/notes/{noteId}", h.ShopAdmin.DeleteNote)
					r.Post("/{id}/refunds", h.ShopAdmin.Refund)
					r.Post("/{id}/emails", h.ShopAdmin.SendOrderEmail)
					r.Get("/{id}/invoice", h.Commerce.OrderInvoice)
					r.Post("/{id}/invoice", h.Commerce.IssueOrderInvoice)
				})
				r.Get("/cwcloud-settings", h.Commerce.CWCloudSettings)
				r.Put("/cwcloud-settings", h.Commerce.UpdateCWCloudSettings)
				r.Post("/cwcloud-settings/test-email", h.Commerce.TestEmail)
				r.Post("/cwcloud-settings/test-connection", h.Commerce.TestCWCloud)
				r.Get("/analytics", h.Commerce.Analytics)
				r.Put("/analytics", h.Commerce.UpdateAnalytics)
				r.Get("/permalinks", h.Commerce.Permalinks)
				r.Put("/permalinks", h.Commerce.UpdatePermalinks)
				r.Get("/shop-config", h.Commerce.ShopConfig)
				r.Put("/shop-config", h.Commerce.UpdateShopConfig)
				r.Route("/payment-providers", func(r chi.Router) {
					r.Get("/", h.Commerce.Providers)
					r.Put("/{id}", h.Commerce.UpdateProvider)
					r.Post("/{id}/test", h.Commerce.TestProvider)
				})
				r.Route("/invoicing", func(r chi.Router) {
					r.Get("/settings", h.Commerce.InvoicingSettings)
					r.Put("/settings", h.Commerce.UpdateInvoicingSettings)
					r.Get("/country-defaults", h.Commerce.CountryDefaults)
					r.Get("/country-defaults/{iso}", h.Commerce.CountryDefault)
					r.Put("/country-defaults/{iso}", h.Commerce.SaveCountryDefault)
					r.Delete("/country-defaults/{iso}", h.Commerce.DeleteCountryDefault)
					r.Post("/apply-defaults", h.Commerce.ApplyDefaults)
					r.Get("/template", h.Commerce.Template)
					r.Post("/preview", h.Commerce.Preview)
				})
				r.Route("/invoices", func(r chi.Router) {
					r.Get("/", h.Commerce.Invoices)
					r.Get("/{id}", h.Commerce.Invoice)
					r.Get("/{id}/pdf", h.Commerce.InvoicePDF)
					r.Get("/{id}/markdown", h.Commerce.InvoiceMarkdown)
					r.Post("/{id}/send", h.Commerce.SendInvoice)
					r.Put("/{id}/number", h.Commerce.InvoiceNumber)
				})
				r.Route("/customers", func(r chi.Router) {
					r.Get("/", h.Customers.List)
					r.Get("/{id}", h.Customers.Get)
					r.Put("/{id}", h.Customers.Update)
					r.Get("/{id}/orders", h.Customers.Orders)
				})
				r.Route("/seo", func(r chi.Router) {
					r.Get("/settings", h.SEO.Settings)
					r.Put("/settings", h.SEO.UpdateSettings)
					r.Post("/analyze", h.SEO.Analyze)
					r.Post("/suggest", h.AI.SEOSuggest)
					r.Get("/overview", h.SEO.Overview)
					r.Get("/products/{id}", h.SEO.Product)
					r.Put("/products/{id}", h.SEO.SaveProduct)
					r.Get("/content/{id}", h.SEO.Content)
					r.Put("/content/{id}", h.SEO.SaveContent)
					r.Get("/terms/{taxonomy}/{id}", h.SEO.Term)
					r.Put("/terms/{taxonomy}/{id}", h.SEO.SaveTerm)
				})
				r.Get("/pages", h.ShopAdmin.Pages)
				r.Put("/pages", h.ShopAdmin.SavePages)
				// WordPress pages and blog posts
				r.Route("/content", func(r chi.Router) {
					r.Get("/", h.Content.List)
					r.Post("/", h.Content.Create)
					r.Get("/{id}", h.Content.Get)
					r.Put("/{id}", h.Content.Update)
					r.Post("/{id}/reset", h.Content.Reset)
					r.Delete("/{id}", h.Content.Delete)
				})
				r.Get("/content-settings", h.Content.Settings)
				r.Put("/content-settings", h.Content.SaveSettings)
				mountTerms("/blog-categories", woo.TaxPostCategory)
				mountTerms("/blog-tags", woo.TaxPostTag)
				r.Route("/announcements", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Announcements)
					r.Post("/", h.ShopAdmin.CreateAnnouncement)
					r.Get("/{id}", h.ShopAdmin.Announcement)
					r.Put("/{id}", h.ShopAdmin.UpdateAnnouncement)
					r.Delete("/{id}", h.ShopAdmin.DeleteAnnouncement)
				})
				r.Route("/states", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.StateCountries)
					r.Get("/{country}", h.ShopAdmin.CountryStates)
					r.Put("/{country}", h.ShopAdmin.SaveCountryStates)
				})
				r.Get("/currencies", h.ShopAdmin.CurrencyLabels)
				r.Get("/currencies/{code}", h.ShopAdmin.CurrencyLabelsOf)
				r.Put("/currencies/{code}", h.ShopAdmin.SaveCurrencyLabels)
				r.Get("/delivery-calendar", h.ShopAdmin.DeliveryCalendar)
				r.Put("/delivery-calendar", h.ShopAdmin.SaveDeliveryCalendar)
				r.Get("/delivery", h.ShopAdmin.Delivery)
				r.Put("/delivery", h.ShopAdmin.SaveDelivery)
				r.Route("/checkout-fields", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.CheckoutFields)
					r.Put("/", h.ShopAdmin.SaveCheckoutFields)
				})
				r.Get("/swatches", h.ShopAdmin.Swatches)
				r.Get("/swatches/", h.ShopAdmin.Swatches)
				r.Put("/swatches", h.ShopAdmin.SaveSwatches)
				r.Put("/swatches/", h.ShopAdmin.SaveSwatches)
				r.Route("/product-fields", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.ProductFields)
					r.Put("/", h.ShopAdmin.SaveProductFields)
					r.Post("/sync-divi", h.ShopAdmin.SyncProductFieldsFromDivi)
				})
				r.Route("/newsletter", func(r chi.Router) {
					r.Get("/settings", h.Newsletter.Settings)
					r.Put("/settings", h.Newsletter.SaveSettings)
					r.Get("/audience", h.Newsletter.Audience)
					r.Get("/lists", h.Newsletter.Lists)
					r.Post("/lists", h.Newsletter.CreateList)
					r.Post("/lists/sync-customers", h.Newsletter.SyncCustomers)
					r.Put("/lists/{id}", h.Newsletter.UpdateList)
					r.Delete("/lists/{id}", h.Newsletter.DeleteList)
					r.Get("/subscribers", h.Newsletter.Subscribers)
					r.Post("/subscribers", h.Newsletter.CreateSubscriber)
					r.Post("/subscribers/import", h.Newsletter.Import)
					r.Post("/subscribers/import-file", h.Newsletter.ImportFile)
					r.Get("/subscribers/{id}", h.Newsletter.Subscriber)
					r.Put("/subscribers/{id}", h.Newsletter.UpdateSubscriber)
					r.Delete("/subscribers/{id}", h.Newsletter.DeleteSubscriber)
					r.Get("/campaigns", h.Newsletter.Campaigns)
					r.Post("/campaigns", h.Newsletter.CreateCampaign)
					r.Get("/campaigns/{id}", h.Newsletter.Campaign)
					r.Put("/campaigns/{id}", h.Newsletter.UpdateCampaign)
					r.Delete("/campaigns/{id}", h.Newsletter.DeleteCampaign)
					r.Get("/campaigns/{id}/preview", h.Newsletter.PreviewCampaign)
					r.Get("/campaigns/{id}/recipients", h.Newsletter.Recipients)
					r.Post("/campaigns/{id}/attachments", h.Newsletter.AttachFile)
					r.Get("/campaigns/{id}/attachments/{fileId}", h.Newsletter.Attachment)
					r.Delete("/campaigns/{id}/attachments/{fileId}", h.Newsletter.DetachFile)
					r.Post("/campaigns/{id}/test", h.Newsletter.TestCampaign)
					r.Post("/campaigns/{id}/send", h.Newsletter.SendCampaign)
					r.Post("/campaigns/{id}/unschedule", h.Newsletter.UnscheduleCampaign)
					r.Post("/campaigns/{id}/pause", h.Newsletter.PauseCampaign)
					r.Post("/campaigns/{id}/resume", h.Newsletter.ResumeCampaign)
					r.Post("/campaigns/{id}/cancel", h.Newsletter.CancelCampaign)
					r.Post("/campaigns/{id}/retry", h.Newsletter.RetryCampaign)
					r.Post("/campaigns/{id}/duplicate", h.Newsletter.DuplicateCampaign)
				})
				r.Route("/testimonials", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Testimonials)
					r.Post("/", h.ShopAdmin.CreateTestimonial)
					r.Get("/{id}", h.ShopAdmin.Testimonial)
					r.Put("/{id}", h.ShopAdmin.UpdateTestimonial)
					r.Put("/{id}/displayed", h.ShopAdmin.TestimonialDisplayed)
					r.Post("/{id}/move", h.ShopAdmin.MoveTestimonial)
					r.Delete("/{id}", h.ShopAdmin.DeleteTestimonial)
				})
				r.Route("/coupons", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Coupons)
					r.Post("/", h.ShopAdmin.CreateCoupon)
					r.Get("/{id}", h.ShopAdmin.Coupon)
					r.Put("/{id}", h.ShopAdmin.UpdateCoupon)
					r.Delete("/{id}", h.ShopAdmin.DeleteCoupon)
				})
				r.Route("/reviews", func(r chi.Router) {
					r.Get("/", h.Reviews.AdminList)
					r.Get("/{id}", h.Reviews.AdminGet)
					r.Put("/{id}", h.Reviews.AdminUpdate)
					r.Delete("/{id}", h.Reviews.AdminDelete)
					r.Post("/{id}/reply", h.Reviews.AdminReply)
				})
				r.Get("/settings/", h.ShopAdmin.Settings)
				r.Get("/settings", h.ShopAdmin.Settings)
				r.Put("/settings/", h.ShopAdmin.UpdateSettings)
				r.Put("/settings", h.ShopAdmin.UpdateSettings)
				r.Route("/taxes", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Taxes)
					r.Post("/", h.ShopAdmin.CreateTax)
					r.Put("/{id}", h.ShopAdmin.UpdateTax)
					r.Delete("/{id}", h.ShopAdmin.DeleteTax)
				})
				r.Route("/tax-classes", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.TaxClasses)
					r.Post("/", h.ShopAdmin.CreateTaxClass)
					r.Delete("/{slug}", h.ShopAdmin.DeleteTaxClass)
				})
				r.Route("/shipping/zones", func(r chi.Router) {
					r.Get("/", h.ShopAdmin.Zones)
					r.Post("/", h.ShopAdmin.CreateZone)
					r.Put("/{id}", h.ShopAdmin.UpdateZone)
					r.Delete("/{id}", h.ShopAdmin.DeleteZone)
					r.Post("/{id}/methods/", h.ShopAdmin.AddMethod)
					r.Post("/{id}/methods", h.ShopAdmin.AddMethod)
					r.Put("/{id}/methods/{instanceId}", h.ShopAdmin.UpdateMethod)
					r.Delete("/{id}/methods/{instanceId}", h.ShopAdmin.DeleteMethod)
				})
				r.Get("/payment-gateways/", h.ShopAdmin.Gateways)
				r.Get("/payment-gateways", h.ShopAdmin.Gateways)
				r.Put("/payment-gateways/{id}", h.ShopAdmin.UpdateGateway)
				r.Get("/emails/", h.ShopAdmin.Emails)
				r.Get("/emails", h.ShopAdmin.Emails)
				r.Put("/emails/{id}", h.ShopAdmin.UpdateEmail)
				r.Get("/appearance/", h.ShopAdmin.Appearance)
				r.Get("/appearance", h.ShopAdmin.Appearance)
				r.Put("/appearance/", h.ShopAdmin.UpdateAppearance)
				r.Put("/appearance", h.ShopAdmin.UpdateAppearance)
				r.Get("/appearance/external-images", h.ShopAdmin.ExternalImages)
				r.Get("/media/db-import", h.MediaImport.Status)
				r.Post("/media/db-import", h.MediaImport.Start)
				r.Get("/media/db-import/items", h.MediaImport.Items)
				r.Post("/media/db-import/one", h.MediaImport.ImportOne)
				r.Get("/media/storage", h.MediaStorage.Status)
				r.Post("/media/storage", h.MediaStorage.Move)
				r.Post("/media/storage/convert-webp", h.MediaStorage.ConvertWebP)
				r.Post("/appearance/import-images", h.ShopAdmin.ImportImages)
				// import a Shopify shop: its CSV exports or its Admin API
				r.Post("/shopify/analyze", h.Shopify.Analyze)
				r.Post("/shopify/import", h.Shopify.ImportFiles)
				r.Post("/shopify/test", h.Shopify.Test)
				r.Post("/shopify/import-api", h.Shopify.ImportAPI)
				r.Get("/shopify/job", h.Shopify.Job)
				// import a PrestaShop shop: from its MySQL database
				r.Get("/prestashop/config", h.Prestashop.Config)
				r.Post("/prestashop/test", h.Prestashop.Test)
				r.Post("/prestashop/import", h.Prestashop.Import)
				r.Get("/prestashop/job", h.Prestashop.Job)
				r.Delete("/prestashop/credentials", h.Prestashop.ForgetCredentials)
				// import an Odoo shop: from its PostgreSQL database or its API
				r.Get("/odoo/config", h.Odoo.Config)
				r.Post("/odoo/test", h.Odoo.Test)
				r.Post("/odoo/import", h.Odoo.Import)
				r.Get("/odoo/job", h.Odoo.Job)
				r.Delete("/odoo/credentials", h.Odoo.ForgetCredentials)
				// import a Magento 2 shop: from its MySQL / MariaDB database
				r.Get("/magento/config", h.Magento.Config)
				r.Post("/magento/test", h.Magento.Test)
				r.Post("/magento/import", h.Magento.Import)
				r.Get("/magento/job", h.Magento.Job)
				r.Delete("/magento/credentials", h.Magento.ForgetCredentials)
				// import another WooCommerce or cwmerch shop: from its MySQL /
				// MariaDB or PostgreSQL database
				r.Get("/woocommerce/config", h.WooCommerce.Config)
				r.Post("/woocommerce/test", h.WooCommerce.Test)
				r.Post("/woocommerce/import", h.WooCommerce.Import)
				r.Get("/woocommerce/job", h.WooCommerce.Job)
				r.Delete("/woocommerce/credentials", h.WooCommerce.ForgetCredentials)
				r.Get("/shopify/config", h.Shopify.Config)
				r.Get("/shopify/resolve", h.Shopify.Resolve)
				r.Delete("/shopify/credentials", h.Shopify.ForgetCredentials)
				r.Post("/shopify/oauth/start", h.Shopify.OAuthStart)
			})

			// user administration and audit: WordPress administrators only
			r.Group(func(r chi.Router) {
				r.Use(superuser)
				r.Route("/users", func(r chi.Router) {
					r.Get("/", h.Admin.ListUsers)
					// copy an account to another instance (password hash as is)
					r.Get("/export", h.Admin.ExportUser)
					r.Post("/import", h.Admin.ImportUser)
					r.Post("/copy", h.Admin.CopyUser)
					r.Put("/{id}", h.Admin.UpdateUser)
					r.Delete("/{id}", h.Admin.DeleteUser)
					r.Post("/{id}/disable-mfa", h.Admin.DisableMFA)
					r.Get("/{id}/ips", h.IPBan.UserIPs)
				})
				r.Get("/audit", h.Admin.Audit)
				// clone data: export the main database to another one, or
				// import a remote one (MySQL/MariaDB <-> PostgreSQL)
				r.Get("/clone", h.Clone.Status)
				r.Post("/clone", h.Clone.Start)
				r.Get("/clone/job", h.Clone.Job)
				r.Post("/clone/test", h.Clone.Test)
				// search and replace in the tables cwmerch works on
				r.Get("/search-replace", h.SearchReplace.Status)
				r.Post("/search-replace", h.SearchReplace.Start)
				r.Get("/search-replace/job", h.SearchReplace.Job)
				// infrastructure: S3, AI downloads storage (secrets)
				r.Get("/infrastructure", h.Infra.Get)
				r.Put("/infrastructure", h.Infra.Update)
				r.Post("/infrastructure/test-s3", h.Infra.TestS3)
			})
		})

		// --- MCP server: the assistant's tools and skills for an external LLM ---
		r.Route("/ai/mcp", func(r chi.Router) {
			r.Use(handlers.MCPBearerKey, auth, active)
			r.Post("/", h.AI.MCP)
			r.Get("/", h.AI.MCPNoStream)
			r.Delete("/", h.AI.MCPNoStream)
		})

		// --- AI assistant + CWCloud adapter ---
		r.Route("/ai", func(r chi.Router) {
			r.Use(auth, active)
			r.Get("/providers", h.AI.Providers)
			r.Get("/shareable-emails", h.AI.ShareableEmails)
			r.Route("/connections", func(r chi.Router) {
				r.Get("/", h.AI.List)
				r.Post("/", h.AI.Create)
				r.Post("/order", h.AI.Reorder)
				r.Post("/test", h.AI.TestConnection)
				r.Put("/{id}", h.AI.Update)
				r.Delete("/{id}", h.AI.Delete)
				r.Get("/{id}/shares", h.AI.ListShares)
				r.Post("/{id}/shares", h.AI.Share)
				r.Delete("/{id}/shares/{userId}", h.AI.Unshare)
			})
			r.Post("/chat", h.AI.Chat)
			r.Get("/prompt-template", h.AI.PromptTemplate)
			r.Post("/cwcloud/adapter", h.AI.CWCloudAdapter)
			r.Route("/conversations", func(r chi.Router) {
				r.Get("/", h.AI.ListConversations)
				r.Delete("/", h.AI.DeleteConversations)
				r.Get("/{id}", h.AI.GetConversation)
			})
		})
	})

	if c.MetricsHandler != nil {
		r.Get("/metrics", c.MetricsHandler.ServeHTTP)
		r.Get("/v1/metrics", c.MetricsHandler.ServeHTTP)
	}
	r.With(preprod, h.Commerce.RequireShopOpen).Get("/sitemap.xml", h.Shop.Sitemap)
	r.With(preprod, h.Commerce.RequireShopOpen).Get("/v1/sitemap", h.Shop.Sitemap)
	r.Get("/robots.txt", h.Shop.Robots)

	spec := openapi.Generate(r, "cwmerch API", c.Version, handlers.EndpointDocs())
	r.Get("/openapi.json", handlers.NewOpenAPIHandler(spec))
	r.Get("/", handlers.ServeSwaggerUI)
	return r
}

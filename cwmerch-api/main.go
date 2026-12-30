// cwmerch's API: a lighter Go remake of WooCommerce working on the same
// MySQL/MariaDB database as an existing WordPress/WooCommerce (or alone).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"cwmerch-api/internal/aidownload"
	"cwmerch-api/internal/clientip"
	"cwmerch-api/internal/config"
	"cwmerch-api/internal/contact"
	"cwmerch-api/internal/db"
	"cwmerch-api/internal/dbclone"
	"cwmerch-api/internal/email"
	"cwmerch-api/internal/enrich"
	"cwmerch-api/internal/geoip"
	"cwmerch-api/internal/handlers"
	"cwmerch-api/internal/infra"
	"cwmerch-api/internal/invoicing"
	"cwmerch-api/internal/metrics"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/netdial"
	"cwmerch-api/internal/newsletter"
	"cwmerch-api/internal/notify"
	"cwmerch-api/internal/oidc"
	"cwmerch-api/internal/payments"
	"cwmerch-api/internal/rootuser"
	"cwmerch-api/internal/router"
	"cwmerch-api/internal/searchreplace"
	"cwmerch-api/internal/secrets"
	"cwmerch-api/internal/seo"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/telemetry"
	"cwmerch-api/internal/utils"
	"cwmerch-api/internal/woo"
	"cwmerch-api/internal/wooemail"
)

const mfaIssuer = "cwmerch"

func main() {
	cfg := config.Load()
	runtime.GOMAXPROCS(cfg.MaxWorkers)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tel, err := telemetry.Setup(ctx, telemetry.Config{Endpoint: cfg.OtelEndpoint, Proto: cfg.OtelProto, Version: cfg.Version})
	if err != nil {
		panic(err)
	}
	defer func() { _ = tel.Shutdown(context.Background()) }()

	if utils.IsBlank(cfg.JWTSecret) {
		tel.Logger.Error("JWT_SECRET is required")
		os.Exit(1)
	}

	netdial.Install() // outgoing calls fall back to IPv4

	database, err := db.Connect(ctx, db.Config{Type: cfg.DBType, SSLMode: cfg.DBSSLMode, Host: cfg.DBHost, Port: cfg.DBPort, User: cfg.DBUser, Password: cfg.DBPassword,
		Name: cfg.DBName, Prefix: cfg.DBPrefix, PoolSize: cfg.DBPoolSize})
	if err != nil {
		tel.Logger.Error("failed to connect to the database", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	handlers.SetPasswordAlgo(cfg.PasswordHash)

	users := store.NewUserStore(database)
	sessions := store.NewSessionStore(database)
	apiKeys := store.NewApiKeyStore(database)
	webauthnCreds := store.NewWebAuthnCredentialStore(database)
	audit := store.NewAuditStore(database)
	aiStore := store.NewAIStore(database)
	shop := woo.New(database, cfg.UploadsDir, cfg.UploadsURL, cfg.ShopURL)
	shop.APIBase = cfg.APIBaseURL
	shop.WordPressURL = cfg.WordPressURL
	shop.MediaStorageMode = cfg.MediaStorage
	shop.Objects = &woo.S3{Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey, Prefix: cfg.S3Prefix, PathStyle: cfg.S3PathStyle}
	if cfg.MediaStorage == woo.StorageS3 && !shop.Objects.Configured() {
		slog.Warn("CWMERCH_MEDIA_STORAGE=s3 but S3 is not configured (CWMERCH_S3_BUCKET, CWMERCH_S3_ACCESS_KEY, CWMERCH_S3_SECRET_KEY): media stay in the database")
	}

	notifier := notify.New(cfg.DiscordToken, cfg.SlackToken)
	notifyText := func(text string) {
		if notifier.Enabled() {
			go func() { _ = notifier.SendText(context.Background(), text) }()
		}
	}
	// One geolocation cache (cwmerch_ip_geo) and rate limiter for every recorded
	// address: visitors, orders, reviews, audit trail; backfilled in background.
	geo := geoip.New(database, enrich.NewGeo(cfg.IPInfoToken).Enrich)
	geo.Start(ctx)
	enricher := geo.Resolve
	// Address <-> account links of the orders, reviews and audit trail
	// (cwmerch_ip_users): written as they happen (audit sink below, review
	// creation), backfilled from what is already recorded at start and every
	// few hours (then the new addresses get located).
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			if n, err := sessions.SyncIPUsers(ctx); err != nil {
				slog.Warn("ip links: backfill failed", "error", err)
			} else if n > 0 {
				slog.Info("ip links: addresses linked to their users", "count", n)
				_, _ = geo.Backfill(ctx)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	audit.AddSink(func(sctx context.Context, e store.AuditEvent, _ string) {
		ip := e.IP
		if ip == "" {
			ip = clientip.From(sctx)
		}
		uid, _ := strconv.ParseUint(e.UserID, 10, 64)
		if ip == "" || uid == 0 {
			return
		}
		source := store.IPSourceAudit
		if e.Action == models.AuditOrderPlaced {
			source = store.IPSourceOrder
		}
		sessions.LinkIPUser(sctx, ip, uid, source, time.Now())
		geo.Enqueue(ip)
	})

	shop.SetCWCloudDefaults(woo.CWCloudDefaults{APIURL: cfg.CWCloudAPIURL, APIKey: cfg.CWCloudAPIKey, ContactFormID: cfg.CWCloudContactFormID})
	mailer := email.NewSender(cfg.CWCloudAPIURL, cfg.CWCloudAPIKey, cfg.EmailFrom, cfg.APIBaseURL)
	// The key/URL saved in the shop settings (WordPress' cwcloud-api-secret
	// option, shared with the CWCloud plugin) win over the environment.
	mailer.Resolve = shop.CWCloudAPI
	mailer.Fallback = func(ctx context.Context) email.Provider {
		c := shop.EmailProviders(ctx)
		return email.Provider{SMTP: email.SMTPConfig{Host: c.Host, Port: c.Port, Username: c.Username, Password: c.Password, Security: c.Security},
			BrevoKey: c.BrevoAPIKey, BrevoURL: c.BrevoAPIURL, SendgridKey: c.SendgridAPIKey, SendgridURL: c.SendgridAPIURL, From: c.From}
	}
	mailer.ShopFrom = func(ctx context.Context) string { return shop.Option(ctx, "woocommerce_email_from_address") }
	mailer.OnFailure = func(_ context.Context, to, subject, detail string) {
		notifyText(fmt.Sprintf("[ERROR] :envelope: email %q to %s could not be sent: %s", subject, to, detail))
	}
	wooMailer := wooemail.New(shop, mailer)
	wooMailer.Notify = func(_ context.Context, emailID, to string, orderID uint64, sent bool) {
		state := "sent"
		if !sent {
			state = "NOT sent"
		}
		notifyText(fmt.Sprintf("[EMAIL] :envelope: %s for order #%d %s to %s", emailID, orderID, state, to))
	}
	wooMailer.OnInvoice = func(_ context.Context, n wooemail.InvoiceNotice) {
		notifyText(invoiceNotice(n))
	}
	sealer, err := secrets.New(cfg.SecretKey)
	if err != nil {
		tel.Logger.Error("CWMERCH_SECRET_KEY cannot be used", "error", err)
		os.Exit(1)
	}
	shop.SetSMTPDefaults(woo.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
		Security: cfg.SMTPSecurity, From: cfg.SMTPFrom, BrevoAPIKey: cfg.BrevoAPIKey, BrevoAPIURL: cfg.BrevoAPIURL,
		SendgridAPIKey: cfg.SendgridAPIKey, SendgridAPIURL: cfg.SendgridAPIURL}, sealer)
	if !sealer.Configured() {
		tel.Logger.Warn("no CWMERCH_SECRET_KEY: payment credentials can only come from the environment (STRIPE_SECRET_KEY, KONNECT_API_KEY, FLOUCI_PRIVATE_KEY...)")
	}
	// S3 and AI downloads storage: the shop's settings over the environment;
	// locks and rate limits shared by the instances, in the database.
	infraSvc := infra.New(shop, sealer, infra.Env{MediaStorage: cfg.MediaStorage, AIDownloadStorage: cfg.AIDownloadStorage,
		S3: woo.S3{Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket, AccessKey: cfg.S3AccessKey,
			SecretKey: cfg.S3SecretKey, Prefix: cfg.S3Prefix, PathStyle: cfg.S3PathStyle},
		AIDownloadPrefix: cfg.AIDownloadPrefix})
	shop.Resolve = infraSvc.Media
	pay := payments.New(shop, sealer, cfg.APIBaseURL, cfg.UIBaseURL)
	pay.Locker = infraSvc
	pay.OnPaid = func(_ context.Context, o woo.Order, provider, reference string) {
		notifyText(fmt.Sprintf("[PAYMENT] :moneybag: order #%d paid %.2f %s via %s (%s)", o.ID, o.Total, o.Currency, provider, reference))
	}
	invoices := invoicing.New(shop)
	wooMailer.DocumentURL = invoices.CustomerDocumentURL
	shop.SetFeeProvider(invoices.StampFee)
	shop.SetEvents(orderEvents{mailer: wooMailer, invoices: invoices, notify: notifyText})

	// A Discord notice on every user action: every audited act goes out.
	audit.AddSink(func(_ context.Context, e store.AuditEvent, actorEmail string) {
		who := actorEmail
		if who == "" {
			who = "a visitor"
		}
		subject := e.SubjectType
		if e.SubjectID != "" {
			subject += " " + e.SubjectID
		}
		notifyText(fmt.Sprintf("[ACTION] :bust_in_silhouette: %s → %s (%s)", who, e.Action, subject))
	})

	var banAlerter *middleware.BanAlerter
	var onServerError middleware.ErrorFunc
	if notifier.Enabled() {
		banAlerter = middleware.NewBanAlerter(func(ctx context.Context, text string) { _ = notifier.SendText(ctx, text) })
		onServerError = func(method, route string, status int, cid, detail string) {
			if detail == "" {
				detail = "(no detail)"
			}
			notifyText(fmt.Sprintf("[ERROR] :fire: %d on %s %s, cid = %s : %s", status, method, route, cid, detail))
		}
	}

	rpID := cfg.UIBaseURL
	if u, err := url.Parse(cfg.UIBaseURL); err == nil && utils.IsNotBlank(u.Hostname()) {
		rpID = u.Hostname()
	}
	wa, err := webauthn.New(&webauthn.Config{RPID: rpID, RPDisplayName: mfaIssuer, RPOrigins: []string{cfg.UIBaseURL}})
	if err != nil {
		tel.Logger.Error("failed to configure WebAuthn", "error", err)
		os.Exit(1)
	}

	oidcProviders := oidc.BuildProviders(cfg)
	providerNames := func() []string {
		names := []string{}
		for _, p := range oidcProviders {
			names = append(names, string(p.Name))
		}
		return names
	}

	userHandler := handlers.NewUserHandler(users, webauthnCreds, audit, cfg.JWTSecret, cfg.MaxImageSize, cfg.ActivationMode, mailer,
		cfg.APIBaseURL, cfg.UIBaseURL, cfg.ConfirmationEmailTTL).WithConn(sessions, enricher, notifier)
	userHandler.OnRegistered = func(ctx context.Context, u models.User) {
		if u.Role == models.GlobalRoleConfirmed {
			go wooMailer.SendNewAccount(context.WithoutCancel(ctx), u.Email, u.Name, u.Login, cfg.UIBaseURL+"/my-account")
		}
	}

	rootuser.New(rootuser.Config{Username: cfg.RootUsername, Email: cfg.RootEmail, Password: cfg.RootPassword,
		Schedule: cfg.RootUserCheck, PasswordAlgo: cfg.PasswordHash}, users, audit, tel.Logger, notifyText).Start(ctx)

	aiDownloads := aidownload.New(cfg.AIDownloadDir, cfg.AIDownloadTTL, cfg.AIDownloadSweep, cfg.AIDownloadMaxBytes, cfg.APIBaseURL, tel.Logger)
	aiDownloads.Remote = infraSvc.AIDownloads
	go aiDownloads.StartSweeper(ctx)
	go pay.StartPolling(ctx)

	reports := handlers.NewReportsHandler(shop)
	renderer := seo.New(shop, cfg.UIBaseURL, cfg.ShopURL)
	renderer.WarmSitemap()
	cloner := dbclone.New(database)
	cloner.OnImported = shop.ForgetOptions
	contactClient := contact.New(cfg.CWCloudAPIURL, cfg.CWCloudContactFormID)
	contactClient.Resolve = func(ctx context.Context) (string, string) {
		apiURL, _ := shop.CWCloudAPI(ctx)
		return apiURL, shop.ContactFormID(ctx)
	}

	h := router.Handlers{
		User:       userHandler,
		Admin:      handlers.NewAdminHandler(users, webauthnCreds, audit, cfg.MaxImageSize).WithGeo(geo),
		MFA:        handlers.NewMFAHandler(users, webauthnCreds, audit, cfg.JWTSecret, cfg.ActivationMode, wa, mfaIssuer).WithConn(sessions, enricher, notifier),
		ApiKey:     handlers.NewApiKeyHandler(apiKeys, audit),
		OIDC:       handlers.NewOIDCHandler(oidcProviders, users, webauthnCreds, audit, cfg.JWTSecret, cfg.APIBaseURL, cfg.UIBaseURL, cfg.OIDCKeycloakGroups, cfg.ActivationMode).WithConn(sessions, enricher, notifier),
		Contact:    handlers.NewContactHandler(contactClient).WithEmailFallback(shop, mailer, audit).WithNotifier(notifier),
		AI:         handlers.NewAIHandler(aiStore, users, shop, fmt.Sprintf("http://127.0.0.1:%s", cfg.Port), aiDownloads, audit).WithNotifier(notifier).WithToolKeys(apiKeys, cfg.AIToolKeyTTL).WithExternalPrompt(apiKeys, cfg.APIBaseURL).WithVisitorChat(cfg.VisitorChatMaxPrompts, cfg.VisitorChatWindow),
		AIDownload: handlers.NewAIDownloadHandler(aiDownloads),
		IPBan:      handlers.NewIPBanHandler(sessions).WithNotifier(notifier).WithGeo(geo).WithUsers(users),
		Shop: handlers.NewShopHandler(shop, users, wooMailer, renderer, audit, cfg.JWTSecret, cfg.ActivationMode, cfg.UIBaseURL,
			providerNames, contactClient.Configured()).WithNotifier(notifier).WithDocumentURL(invoices.CustomerDocumentURL),
		ShopAdmin: handlers.NewShopAdminHandler(shop, users, wooMailer, reports, audit, cfg.MaxUploadSize).WithModelLimit(cfg.MaxModelSize).WithGeo(geo).WithNotifier(notifier),
		Reports:   reports,
		Reviews:   handlers.NewReviewsHandler(shop, audit).WithGeo(geo).WithIPLinks(sessions),
		Customers: handlers.NewCustomersHandler(shop, audit),
		Clone:     handlers.NewCloneHandler(cloner, audit),
		Commerce:  handlers.NewCommerceHandler(shop, pay, invoices, wooMailer, users, audit).WithSender(mailer).WithNotifier(notifyText),
	}
	searcher := searchreplace.New(database)
	searcher.OnDone = func(j searchreplace.Job) {
		shop.ForgetOptions()
		notifyText(fmt.Sprintf("[ACTION] :mag: search and replace %q → %q: %d value(s) rewritten in %d row(s)", j.Search, j.Replace, j.ChangedCells, j.ChangedRows))
	}
	h.SearchReplace = handlers.NewSearchReplaceHandler(searcher, audit)
	h.MediaImport = handlers.NewMediaImportHandler(shop, audit, cfg.MaxUploadSize*2)
	h.MediaStorage = handlers.NewMediaStorageHandler(shop, audit)
	h.Shopify = handlers.NewShopifyHandler(shop, users, audit, cfg.MaxUploadSize*2, cfg.ShopifyAPIVersion, cfg.UIBaseURL, sealer)
	h.Infra = handlers.NewInfraHandler(infraSvc, audit)
	news := newsletter.New(shop, wooMailer, infraSvc, cfg.APIBaseURL, cfg.UIBaseURL)
	news.Notify = notifyText
	news.Start(ctx)
	h.Newsletter = handlers.NewNewsletterHandler(news, shop, audit)
	h.Newsletter.Allow = infraSvc.Allow
	h.Prestashop = handlers.NewPrestashopHandler(shop, users, audit, cfg.MaxUploadSize*2, sealer)
	h.Odoo = handlers.NewOdooHandler(shop, users, audit, cfg.MaxUploadSize*2, sealer)
	h.Magento = handlers.NewMagentoHandler(shop, users, audit, cfg.MaxUploadSize*2, sealer)
	h.WooCommerce = handlers.NewWooImportHandler(shop, database.Config, users, audit, cfg.MaxUploadSize*2, sealer)
	h.MediaImport.Infra, h.MediaStorage.Infra, h.Shopify.Infra, h.Prestashop.Infra, h.Odoo.Infra, h.Magento.Infra, h.WooCommerce.Infra = infraSvc, infraSvc, infraSvc, infraSvc, infraSvc, infraSvc, infraSvc
	h.Clone.Infra, h.SearchReplace.Infra, h.AI.Infra = infraSvc, infraSvc, infraSvc
	seoSvc := handlers.NewSEOService(shop)
	h.SEO = handlers.NewSEOHandler(seoSvc, audit)
	h.Content = handlers.NewContentHandler(shop, audit)
	h.AI.WithSEO(seoSvc)
	h.AI.Version = cfg.Version
	h.Shop.WithPayments(pay)
	userHandler.RegistrationAllowed = h.Commerce.RegistrationAllowed
	h.OIDC.RegistrationAllowed = h.Commerce.RegistrationAllowed

	met, err := metrics.Setup(ctx, metrics.Config{Endpoint: cfg.OtelEndpoint, Proto: cfg.OtelProto, Version: cfg.Version}, shopStats{shop})
	if err != nil {
		tel.Logger.Error("failed to set up metrics", "error", err)
		os.Exit(1)
	}
	defer func() { _ = met.Shutdown(context.Background()) }()
	audit.SetObserver(met.RecordAudit)

	r := router.New(h, router.Config{
		Users: users, ApiKeys: apiKeys, JWTSecret: cfg.JWTSecret, ActivationMode: cfg.ActivationMode,
		CorsEnabled: cfg.CorsEnabled, CorsAllowedOrigins: cfg.CorsAllowedOrigins, Version: cfg.Version, ManifestPath: cfg.ManifestPath,
		Telemetry: tel, Observe: met.Observe, MetricsHandler: met.Handler, Sessions: sessions, Enricher: enricher,
		BanAlerter: banAlerter, OnServerError: onServerError, APIOnly: cfg.APIOnly,
	})

	mode := "shop + back office + AI agent"
	if cfg.APIOnly {
		mode = "API only (AI agent for WooCommerce)"
	}
	notifyText(fmt.Sprintf("[START] :rocket: the cwmerch API is up, version %s (%s)", cfg.Version, mode))

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: r, ReadHeaderTimeout: 15 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	tel.Logger.Info("server started", "port", cfg.Port, "mode", mode, "prefix", cfg.DBPrefix)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		tel.Logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// shopStats adapts the WooCommerce store to the metrics gauges.
type shopStats struct{ s *woo.Store }

func (a shopStats) CountProductsByStatus(ctx context.Context) (map[string]int64, error) {
	return a.s.CountProductsByStatus(ctx)
}
func (a shopStats) CountOrdersByStatus(ctx context.Context) (map[string]int64, error) {
	return a.s.CountOrdersByStatus(ctx)
}
func (a shopStats) CountUsersByRole(ctx context.Context) (map[string]int64, error) {
	return a.s.CountUsersByRole(ctx)
}

// orderEvents fans an order's events out: WooCommerce's emails, then the
// invoice when invoicing is set to issue it automatically (emailed to the
// customer with the PDF).
type orderEvents struct {
	mailer   *wooemail.Mailer
	invoices *invoicing.Service
	notify   func(string)
}

func (e orderEvents) OrderStatusChanged(ctx context.Context, o woo.Order, from, to string) {
	e.mailer.OrderStatusChanged(ctx, o, from, to)
	if inv, created := e.invoices.AutoIssue(context.WithoutCancel(ctx), o, to); created {
		e.notify(fmt.Sprintf("[INVOICE] :receipt: %s %s issued for order #%d", map[bool]string{true: "purchase order", false: "invoice"}[inv.Model.Document == invoicing.DocPurchaseOrder], inv.Number, o.ID))
		if woo.CustomerEmailsMuted(ctx) {
			return // issued, not emailed (status changed without notifying the customer)
		}
		if pdf, err := e.invoices.PDF(context.WithoutCancel(ctx), inv); err == nil {
			e.mailer.SendInvoice(context.WithoutCancel(ctx), o, inv.Number, invoicing.Filename(inv), pdf,
				wooemail.InvoiceMail{PurchaseOrder: inv.Model.Document == invoicing.DocPurchaseOrder, IssuedAt: inv.IssuedAt})
		}
	}
}

func (e orderEvents) OrderCustomerNote(ctx context.Context, o woo.Order, note string) {
	e.mailer.OrderCustomerNote(ctx, o, note)
}

func (e orderEvents) OrderRefunded(ctx context.Context, o woo.Order, r woo.Refund, full bool) {
	e.mailer.OrderRefunded(ctx, o, r, full)
}

// invoiceNotice is the Discord line of an invoice / purchase order email.
func invoiceNotice(n wooemail.InvoiceNotice) string {
	doc := "invoice"
	if n.Mail.PurchaseOrder {
		doc = "purchase order"
	}
	what := "emailed"
	switch {
	case n.Mail.Replaces != "":
		what = "emailed (cancels and replaces " + n.Mail.Replaces + ")"
	case n.Mail.Resend:
		what = "emailed again"
	}
	if !n.Sent {
		what = "NOT " + what
	}
	line := fmt.Sprintf("[INVOICE] :envelope: %s %s for order #%d %s to %s", doc, n.Number, n.OrderID, what, n.To)
	if n.Bcc != "" {
		line += " (bcc " + n.Bcc + ")"
	}
	return line
}

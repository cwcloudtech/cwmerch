package shopify

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/woo"
	"cwmerch-api/internal/wppass"
)

// Users creates the customers' accounts (the WordPress users).
type Users interface {
	FindByEmail(ctx context.Context, email string) (models.User, error)
	CreateWP(ctx context.Context, email, passwordHash, name, surname, wpRole, status string) (models.User, error)
}

// Options choose what an import brings in.
type Options struct {
	Categories bool `json:"categories"`
	Products   bool `json:"products"`
	Customers  bool `json:"customers"`
	// Images: the photos, and the products' 3D models (.glb, from the API)
	Images bool `json:"images"`
	// UpdateExisting: a product already there (same handle = slug) is
	// updated; otherwise it is left as is. Existing customer accounts are
	// never modified.
	UpdateExisting bool `json:"updateExisting"`
	// Theme: the shop's look (PrestaShop: logo, favicon, home slider,
	// colours, name, home SEO); set where cwmerch has none, everywhere with
	// UpdateExisting
	Theme bool `json:"theme"`
	// Orders: the past orders (PrestaShop, Shopify's CSV export), as they were (dates, totals,
	// status), without any side effect (no email, no stock change); their
	// customers and products are found among those imported. An order
	// already imported is updated with UpdateExisting, else left as is.
	Orders bool `json:"orders"`
	// Pages: the pages and blog posts (PrestaShop's CMS pages, a blog
	// module's posts), with their SEO and images (with Images)
	Pages bool `json:"pages"`
	// Only: when set, just these products (their handle, or their Shopify
	// or cwmerch address), e.g. to try an import on one product first
	Only []string `json:"only,omitempty"`
	// Preprod: the shop is put in preprod mode (storefront reserved to its
	// administrators) before anything is imported, so that visitors never
	// see a half-imported catalogue; it stays on (turned off in the settings,
	// or by the assistant, once checked). Never turns it off.
	Preprod bool `json:"preprod,omitempty"`
	// A cwmerch shop's own data (WooCommerce / cwmerch import, offered when
	// its tables are found): Settings (cwmerch_settings — appearance, shop,
	// invoicing, payments... — and the product fields, delivery states,
	// currency labels, country defaults), AI (providers and subscriptions),
	// Announcements, Testimonials. Run last (see ExtrasSource).
	Settings      bool `json:"settings,omitempty"`
	AI            bool `json:"ai,omitempty"`
	Announcements bool `json:"announcements,omitempty"`
	Testimonials  bool `json:"testimonials,omitempty"`
	// WooCommerce's own data (any WooCommerce shop; Settings also brings its
	// options): coupons, taxes, shipping zones and classes, product reviews;
	// and a cwmerch shop's accounts (staff, API keys, passkeys, MFA),
	// invoices, media library, audit trail and IP data
	Coupons  bool `json:"coupons,omitempty"`
	Taxes    bool `json:"taxes,omitempty"`
	Shipping bool `json:"shipping,omitempty"`
	Reviews  bool `json:"reviews,omitempty"`
	Accounts bool `json:"accounts,omitempty"`
	Invoices bool `json:"invoices,omitempty"`
	Media    bool `json:"media,omitempty"`
	Audit    bool `json:"audit,omitempty"`
}

// OnlyHandles normalises Only to handles: an address keeps its last path
// segment (".../products/kidilo-6600f?variant=1" → "kidilo-6600f").
func (o Options) OnlyHandles() map[string]bool {
	if len(o.Only) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, v := range o.Only {
		for _, h := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == '\t' || r == ';' }) {
			if i := strings.IndexAny(h, "?#"); i >= 0 {
				h = h[:i]
			}
			h = strings.Trim(h, "/")
			if i := strings.LastIndex(h, "/"); i >= 0 {
				h = h[i+1:]
			}
			if d, err := url.PathUnescape(h); err == nil {
				h = d
			}
			if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
				out[h] = true
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Step is one part of an import's progress.
type Step struct {
	Kind    string `json:"kind"` // categories, products, customers, stock
	Total   int64  `json:"total"`
	Done    int64  `json:"done"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	Skipped int64  `json:"skipped"`
	// Unchanged: already in the shop and identical (nothing written)
	Unchanged int64 `json:"unchanged"`
	Failed    int64 `json:"failed"`
}

// Job is an import (one at a time).
type Job struct {
	ID         string     `json:"id"`
	Source     string     `json:"source"` // files | api
	Shop       string     `json:"shop,omitempty"`
	Status     string     `json:"status"` // running | done | failed
	Options    Options    `json:"options"`
	Steps      []*Step    `json:"steps"`
	Errors     []string   `json:"errors"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	StartedBy  uint64     `json:"startedBy"`
}

const maxJobErrors = 100

// Service runs the imports.
type Service struct {
	Woo      *woo.Store
	Users    Users
	Hash     func(password string) (string, error)
	Importer woo.Importer
	Log      *slog.Logger

	mu  sync.Mutex
	job *Job
	// local reads the running job's files from its source's database
	local func(context.Context, string) (woo.DBMedia, bool)
}

// Images is the importer for the running job: the source's own database
// first (another cwmerch shop), else downloaded.
func (s *Service) Images() woo.Importer {
	s.mu.Lock()
	defer s.mu.Unlock()
	im := s.Importer
	im.Local = s.local
	return im
}

// ErrRunning refuses a second import while one runs.
var ErrRunning = errors.New("an import is already running")

// Current is a copy of the running or last job.
func (s *Service) Current() *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job == nil {
		return nil
	}
	j := *s.job
	j.Steps = make([]*Step, len(s.job.Steps))
	for i, st := range s.job.Steps {
		c := *st
		j.Steps[i] = &c
	}
	j.Errors = append([]string{}, s.job.Errors...)
	return &j
}

func (s *Service) begin(source, shop string, opts Options, by uint64) (*Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.Status == "running" {
		return nil, ErrRunning
	}
	s.local = nil // a source with its own files sets it (StartSource)
	s.job = &Job{ID: uuid.NewString(), Source: source, Shop: shop, Status: "running", Options: opts, Steps: []*Step{},
		Errors: []string{}, StartedAt: time.Now().UTC(), StartedBy: by}
	return s.job, nil
}

// preprodFirst puts the shop in preprod mode before an import that asks for
// it (Options.Preprod); the job fails if it can't.
func (s *Service) preprodFirst(opts Options, by uint64) error {
	if !opts.Preprod || s.Woo == nil {
		return nil
	}
	c := s.Woo.ShopConfig(context.Background())
	on := true
	c.Preprod = &on
	if _, err := s.Woo.SaveShopConfig(context.Background(), c, by); err != nil {
		now := time.Now().UTC()
		s.update(func(j *Job) {
			j.Status, j.Errors, j.FinishedAt = "failed", append(j.Errors, "preprod mode: "+err.Error()), &now
		})
		return err
	}
	return nil
}

// update changes the job under the lock.
func (s *Service) update(fn func(j *Job)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s.job)
}

func (s *Service) step(kind string, total int64) *Step {
	st := &Step{Kind: kind, Total: total}
	s.update(func(j *Job) { j.Steps = append(j.Steps, st) })
	return st
}

// count records one item's outcome: created, updated, skipped or failed.
func (s *Service) count(st *Step, outcome string, err error, what string) {
	s.update(func(j *Job) {
		st.Done++
		switch outcome {
		case "created":
			st.Created++
		case "updated":
			st.Updated++
		case "skipped":
			st.Skipped++
		case "unchanged":
			st.Unchanged++
		default:
			st.Failed++
		}
		if err != nil && len(j.Errors) < maxJobErrors {
			j.Errors = append(j.Errors, what+": "+err.Error())
		}
	})
}

func (s *Service) warn(msg string) {
	s.update(func(j *Job) {
		if len(j.Errors) < maxJobErrors {
			j.Errors = append(j.Errors, msg)
		}
	})
}

func (s *Service) finish(err error) {
	s.update(func(j *Job) {
		now := time.Now().UTC()
		j.FinishedAt = &now
		j.Status = "done"
		if err != nil {
			j.Status, j.Error = "failed", err.Error()
		}
	})
}

// run executes fn in the background with a panic guard.
func (s *Service) run(fn func(ctx context.Context) error) {
	go func() {
		ctx := context.Background()
		defer func() {
			if p := recover(); p != nil {
				if s.Log != nil {
					s.Log.Error("shopify import panic", "panic", p)
				}
				s.finish(fmt.Errorf("the import stopped unexpectedly"))
			}
		}()
		s.finish(fn(ctx))
	}()
}

// StartFiles imports parsed CSV exports.
func (s *Service) StartFiles(d Data, opts Options, by uint64) (*Job, error) {
	j, err := s.begin("files", "", opts, by)
	if err != nil {
		return nil, err
	}
	if err := s.preprodFirst(opts, by); err != nil {
		return nil, err
	}
	snapshot := *j
	s.run(func(ctx context.Context) error {
		if dp, dc, ds, do := d.Dedupe(); dp+dc+ds+do > 0 {
			s.warn(fmt.Sprintf("duplicates across the files merged: %d product(s), %d customer(s), %d stock level(s), %d order(s)", dp, dc, ds, do))
		}
		if only := opts.OnlyHandles(); only != nil {
			// just the products asked for (and their categories)
			kept := d.Products[:0:0]
			for _, p := range d.Products {
				if only[strings.ToLower(p.Handle)] {
					kept = append(kept, p)
				}
			}
			if len(kept) < len(only) {
				s.warn(fmt.Sprintf("products: %d of the %d product(s) asked for were not found in the files (handle or address)", len(only)-len(kept), len(only)))
			}
			d.Products = kept
			stock := d.Stock[:0:0]
			for _, l := range d.Stock {
				if only[strings.ToLower(l.Handle)] {
					stock = append(stock, l)
				}
			}
			d.Stock = stock
		}
		cats := map[string]uint64{}
		if opts.Categories && opts.Products {
			s.importCategoryPaths(ctx, d.Products, cats)
		}
		if opts.Products {
			st := s.step("products", int64(len(d.Products)))
			for _, p := range d.Products {
				s.importProduct(ctx, st, p, cats, opts, by)
			}
			if len(d.Stock) > 0 {
				s.applyStock(ctx, d.Stock, by)
			}
		}
		if opts.Customers {
			st := s.step("customers", int64(len(d.Customers)))
			for _, c := range d.Customers {
				s.importCustomer(ctx, st, c)
			}
		}
		if opts.Orders && len(d.Orders) > 0 {
			st := s.step("orders", int64(len(d.Orders)))
			names, err := s.productNames(ctx)
			if err != nil {
				s.warn("orders: products by name: " + err.Error())
			}
			for _, o := range d.Orders {
				s.linkByName(ctx, names, &o)
				s.importOrder(ctx, st, o, opts)
			}
		}
		return nil
	})
	return &snapshot, nil
}

// StartAPI imports from the shop's Admin API.
func (s *Service) StartAPI(c *Client, info ShopInfo, opts Options, by uint64) (*Job, error) {
	total := func(n *int64) int64 {
		if n == nil {
			return 0
		}
		return *n
	}
	return s.StartSource("api", c.Shop, c, total(info.Products), total(info.Customers), opts, by)
}

// ThemeSource is a source whose look can be brought too (logo, favicon,
// banner, colours...): run first, when Options.Theme.
type ThemeSource interface {
	ImportTheme(ctx context.Context, s *Service, opts Options, by uint64)
}

// LocalMediaSource is a source whose files are in its own database (another
// cwmerch shop): read there, never downloaded.
type LocalMediaSource interface {
	LocalMedia(ctx context.Context, src string) (woo.DBMedia, bool)
}

// ExtrasSource is a source with data of its own besides the catalogue (a
// cwmerch shop's settings, AI subscriptions...): run last, once the
// categories and pages it refers to are there.
type ExtrasSource interface {
	ImportExtras(ctx context.Context, s *Service, opts Options, by uint64)
}

// Step, Count and Warn report a source's own part of the job (see
// ThemeSource).
func (s *Service) Step(kind string, total int64) *Step { return s.step(kind, total) }
func (s *Service) Count(st *Step, outcome string, err error, what string) {
	s.count(st, outcome, err, what)
}
func (s *Service) Warn(msg string) { s.warn(msg) }

// Source is a shop read live (Shopify's Admin API, PrestaShop's database):
// its categories (parents first), then its products and customers, streamed.
type Source interface {
	Collections(ctx context.Context) ([]Collection, error)
	Products(ctx context.Context, fn func(Product) error) error
	Customers(ctx context.Context, fn func(Customer) error) error
}

// OrderSource is a source whose past orders can be brought too (after the
// customers and products), with their total for the progress.
type OrderSource interface {
	Orders(ctx context.Context, fn func(Order) error) error
	OrderCount(ctx context.Context) int64
}

// PageSource is a source whose pages and blog posts can be brought too,
// with their total for the progress.
type PageSource interface {
	Pages(ctx context.Context, fn func(Page) error) error
	PageCount(ctx context.Context) int64
}

// StartSource imports from a source (source names it in the job: api,
// prestashop...; shop is its address), with its products' and customers'
// totals for the progress.
func (s *Service) StartSource(source, shop string, src Source, products, customers int64, opts Options, by uint64) (*Job, error) {
	j, err := s.begin(source, shop, opts, by)
	if err != nil {
		return nil, err
	}
	if err := s.preprodFirst(opts, by); err != nil {
		return nil, err
	}
	snapshot := *j
	var local func(context.Context, string) (woo.DBMedia, bool)
	if lm, ok := src.(LocalMediaSource); ok {
		local = lm.LocalMedia
	}
	s.mu.Lock()
	s.local = local // one import at a time: this job's files
	s.mu.Unlock()
	s.run(func(ctx context.Context) error {
		if ts, ok := src.(ThemeSource); ok && opts.Theme {
			ts.ImportTheme(ctx, s, opts, by)
		}
		cats := map[string]uint64{}
		if opts.Categories {
			cols, err := src.Collections(ctx)
			if err != nil {
				s.warn("categories: " + err.Error())
			} else {
				st := s.step("categories", int64(len(cols)))
				for _, col := range cols {
					s.importCollection(ctx, st, col, cats, opts, by)
				}
			}
		}
		if opts.Products {
			only := opts.OnlyHandles()
			if only != nil {
				products = int64(len(only))
			}
			st := s.step("products", products)
			found := 0
			if err := src.Products(ctx, func(p Product) error {
				if only != nil && !only[strings.ToLower(p.Handle)] {
					return ctx.Err()
				}
				found++
				s.importProduct(ctx, st, p, cats, opts, by)
				return ctx.Err()
			}); err != nil {
				s.warn("products: " + err.Error())
			}
			if only != nil && found < len(only) {
				s.warn(fmt.Sprintf("products: %d of the %d product(s) asked for were not found in the shop (handle or address)", len(only)-found, len(only)))
			}
			if c, ok := src.(*Client); ok && c.MetafieldsDenied {
				s.warn("products: the Shopify app may not read the metafields (give it the read_metafields / read_products access): imported without their extra sections")
			}
		}
		if opts.Customers {
			st := s.step("customers", customers)
			if err := src.Customers(ctx, func(cu Customer) error {
				s.importCustomer(ctx, st, cu)
				return ctx.Err()
			}); err != nil {
				s.warn("customers: " + err.Error())
			}
		}
		if ps, ok := src.(PageSource); ok && opts.Pages {
			st := s.step("pages", ps.PageCount(ctx))
			blogCats := map[string]uint64{}
			if err := ps.Pages(ctx, func(p Page) error {
				s.importPage(ctx, st, p, blogCats, opts, by)
				return ctx.Err()
			}); err != nil {
				s.warn("pages: " + err.Error())
			}
		}
		if os, ok := src.(OrderSource); ok && opts.Orders {
			st := s.step("orders", os.OrderCount(ctx))
			if err := os.Orders(ctx, func(o Order) error {
				s.importOrder(ctx, st, o, opts)
				return ctx.Err()
			}); err != nil {
				s.warn("orders: " + err.Error())
			}
		}
		if es, ok := src.(ExtrasSource); ok {
			es.ImportExtras(ctx, s, opts, by)
		}
		return nil
	})
	return &snapshot, nil
}

// ------------------------------------------------------------- categories

// importCategoryPaths creates the categories of the CSV products (their type,
// else Shopify's category path), keyed by their joined path.
func (s *Service) importCategoryPaths(ctx context.Context, products []Product, cats map[string]uint64) {
	paths := [][]string{}
	seen := map[string]bool{}
	for _, p := range products {
		if c := CategoryOf(p); len(c) > 0 && !seen[strings.Join(c, " > ")] {
			seen[strings.Join(c, " > ")] = true
			paths = append(paths, c)
		}
	}
	st := s.step("categories", int64(len(paths)))
	for _, path := range paths {
		key := strings.Join(path, " > ")
		id, created, err := s.Woo.EnsureCategoryPath(ctx, path)
		if err != nil {
			s.count(st, "failed", err, key)
			continue
		}
		cats["path:"+key] = id
		s.count(st, map[bool]string{true: "created", false: "skipped"}[created], nil, key)
	}
}

func (s *Service) importCollection(ctx context.Context, st *Step, col Collection, cats map[string]uint64, opts Options, by uint64) {
	var img *woo.Image
	if opts.Images && col.Image != nil {
		if im, err := s.Woo.ImportImage(ctx, s.Images(), col.Image.Src, col.Image.Alt, by); err == nil {
			img = &im
		} else if !col.Image.Optional {
			s.warn(fmt.Sprintf("%s: image %s: %v", col.Handle, col.Image.Src, err))
		}
	}
	var parent *uint64
	if col.Parent != "" {
		if id, ok := cats["col:"+col.Parent]; ok {
			parent = &id
		}
	}
	t, created, err := s.Woo.UpsertCategoryUnder(ctx, col.Handle, col.Title, col.BodyHTML, img, parent)
	if err != nil {
		s.count(st, "failed", err, col.Title)
		return
	}
	cats["col:"+col.Handle] = t.ID
	s.count(st, map[bool]string{true: "created", false: "updated"}[created], nil, col.Title)
}

// categoryIDs are a product's categories: its collections (API), else its
// type / Shopify category.
func (s *Service) categoryIDs(ctx context.Context, p Product, cats map[string]uint64) []woo.TermRef {
	refs := []woo.TermRef{}
	for _, c := range p.Collections {
		if id := cats["col:"+c.Handle]; id != 0 {
			refs = append(refs, woo.TermRef{ID: id})
		}
	}
	if len(refs) > 0 {
		return refs
	}
	path := CategoryOf(p)
	if len(path) == 0 {
		return refs
	}
	key := "path:" + strings.Join(path, " > ")
	id, ok := cats[key]
	if !ok {
		var err error
		if id, _, err = s.Woo.EnsureCategoryPath(ctx, path); err != nil {
			return refs
		}
		cats[key] = id
	}
	return append(refs, woo.TermRef{ID: id})
}

// --------------------------------------------------------------- products

// weightIn converts grams to the shop's weight unit.
func weightIn(unit string, g float64) string {
	if g <= 0 {
		return ""
	}
	v := g
	switch strings.ToLower(unit) {
	case "kg":
		v = g / 1000
	case "lbs":
		v = g / 453.59237
	case "oz":
		v = g / 28.349523125
	}
	return strconv.FormatFloat(float64(int64(v*1000+0.5))/1000, 'f', -1, 64)
}

// prices are WooCommerce's regular and sale prices of a Shopify price and
// compare-at price (the compare-at is the price before the reduction).
func prices(v Variant) (regular, sale string) {
	p, _ := strconv.ParseFloat(v.Price, 64)
	c, _ := strconv.ParseFloat(v.CompareAt, 64)
	if v.CompareAt != "" && c > p {
		return v.CompareAt, v.Price
	}
	return v.Price, ""
}

func str(v string) *string { return &v }
func boolp(v bool) *bool   { return &v }

// skuFor keeps a SKU unless another product or variation already uses it.
// skuKept is the SKU an import writes on post own (product parent, or the
// variation itself): "" when another product already uses it.
func (s *Service) skuKept(ctx context.Context, sku string, own, parent uint64) string {
	sku = strings.TrimSpace(sku)
	if sku == "" {
		return ""
	}
	if t, found, err := s.Woo.PostBySKU(ctx, sku); err == nil && found && t.ID != own && (parent == 0 || t.ParentID != parent) && t.ID != parent {
		return ""
	}
	return sku
}

func (s *Service) skuFor(ctx context.Context, sku string, own uint64, what string) *string {
	sku = strings.TrimSpace(sku)
	if sku == "" {
		return str("")
	}
	if t, found, err := s.Woo.PostBySKU(ctx, sku); err == nil && found && t.ID != own {
		s.warn(fmt.Sprintf("%s: SKU %s is already used by #%d, left empty", what, sku, t.ID))
		return str("")
	}
	return &sku
}

func (s *Service) importProduct(ctx context.Context, st *Step, p Product, cats map[string]uint64, opts Options, by uint64) {
	what := p.Title
	id, err := s.findExisting(ctx, p)
	if err != nil {
		s.count(st, "failed", err, what)
		return
	}
	variable := len(p.Options) > 0 && len(p.Variants) > 0
	if id != 0 && !opts.UpdateExisting {
		// left as is, but its extra sections (metafields) that are still
		// empty are filled
		if s.importFields(ctx, id, p, false, by) > 0 {
			s.count(st, "updated", nil, what)
		} else {
			s.count(st, "skipped", nil, what)
		}
		return
	}
	if id != 0 && s.identical(ctx, id, p, cats, opts) {
		// already there, identical: nothing written, but the 3D models and
		// extra sections it lacks (an import before cwmerch read them)
		if n := s.importModels(ctx, id, p, opts, by) + s.importFields(ctx, id, p, true, by); n > 0 {
			s.count(st, "updated", nil, what)
		} else {
			s.count(st, "unchanged", nil, what)
		}
		return
	}
	status := "publish"
	if p.Status != "" && p.Status != "active" {
		status = "draft"
	}
	in := woo.ProductInput{Name: str(p.Title), Slug: str(p.Handle), Status: &status, Description: str(p.BodyHTML),
		Type: str(map[bool]string{true: "variable", false: "simple"}[variable])}
	if p.ShortHTML != "" {
		in.ShortDescription = str(p.ShortHTML)
	}
	tags := []woo.TermRef{}
	for _, t := range p.Tags {
		tags = append(tags, woo.TermRef{Name: t})
	}
	in.Tags = &tags
	if opts.Categories {
		if refs := s.categoryIDs(ctx, p, cats); len(refs) > 0 {
			in.Categories = &refs
		}
	}
	// images: the product's, in order; the variants point at theirs
	bySrc := map[string]woo.Image{}
	if opts.Images && len(p.Images) > 0 {
		imgs := []woo.Image{}
		for _, ref := range p.Images {
			img, err := s.Woo.ImportImage(ctx, s.Images(), ref.Src, ref.Alt, by)
			if err != nil {
				s.warn(fmt.Sprintf("%s: image %s: %v", what, ref.Src, err))
				continue
			}
			bySrc[ref.Src] = img
			imgs = append(imgs, img)
		}
		in.Images = &imgs
	}
	attrs := []woo.ProductAttribute{}
	if p.Vendor != "" {
		attrs = append(attrs, woo.ProductAttribute{Name: "Brand", Visible: true, Options: []string{p.Vendor}})
	}
	for _, f := range p.Features {
		attrs = append(attrs, woo.ProductAttribute{Name: f.Name, Visible: true, Options: f.Values})
	}
	if variable {
		for i, name := range p.Options {
			values, seen := []string{}, map[string]bool{}
			for _, v := range p.Variants {
				if i < len(v.Options) && v.Options[i] != "" && !seen[v.Options[i]] {
					seen[v.Options[i]] = true
					values = append(values, v.Options[i])
				}
			}
			attrs = append(attrs, woo.ProductAttribute{Name: name, Visible: true, Variation: true, Options: values})
		}
	}
	in.Attributes = &attrs
	unit := s.Woo.OptionOr(ctx, "woocommerce_weight_unit", "kg")
	if !variable && len(p.Variants) > 0 {
		v := p.Variants[0]
		reg, sale := prices(v)
		in.RegularPrice, in.SalePrice = &reg, &sale
		in.SKU = s.skuFor(ctx, v.SKU, id, what)
		in.Weight = str(weightIn(unit, v.Grams))
		in.Virtual = boolp(!v.Shipping)
		in.TaxStatus = str(map[bool]string{true: "taxable", false: "none"}[v.Taxable])
		s.stockInput(v, &in.ManageStock, &in.StockQuantity, &in.StockStatus, &in.Backorders)
	}
	saved, err := s.Woo.SaveProduct(ctx, id, in, by)
	if err != nil {
		s.count(st, "failed", err, what)
		return
	}
	if p.SourceID != "" {
		if err := s.Woo.SetProductImportSource(ctx, saved.ID, p.SourceID); err != nil {
			s.warn(fmt.Sprintf("%s: source mark: %v", what, err))
		}
	}
	if variable {
		s.importVariations(ctx, saved.ID, p, bySrc, unit, by)
	}
	s.importModels(ctx, saved.ID, p, opts, by)
	s.importFields(ctx, saved.ID, p, true, by)
	if p.SEOTitle != "" || p.SEODescription != "" {
		if meta, err := s.Woo.ProductSEO(ctx, saved.ID); err == nil {
			if p.SEOTitle != "" {
				meta.Title = p.SEOTitle
			}
			if p.SEODescription != "" {
				meta.Description = p.SEODescription
			}
			if _, err := s.Woo.SaveProductSEO(ctx, saved.ID, meta, nil, nil); err != nil {
				s.warn(fmt.Sprintf("%s: SEO: %v", what, err))
			}
		}
	}
	s.count(st, map[bool]string{true: "updated", false: "created"}[id != 0], nil, what)
}

func (s *Service) stockInput(v Variant, manage **bool, qty **int64, status **string, backorders **string) {
	if v.Tracked {
		*manage = boolp(true)
		if v.Qty != nil {
			q := *v.Qty
			*qty = &q
		}
		*backorders = str(map[bool]string{true: "notify", false: "no"}[v.Continue])
		return
	}
	*manage, *status = boolp(false), str("instock")
}

func optionKey(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strings.ToLower(strings.TrimSpace(v))
	}
	return strings.Join(parts, "\x00")
}

// variationKey is a WooCommerce variation's option values in the product's
// option order.
func variationKey(v woo.Variation, options []string) string {
	vals := make([]string, len(options))
	for i, name := range options {
		for _, a := range v.Attributes {
			if a.Slug == woo.Slugify(name) || strings.EqualFold(a.Name, name) {
				vals[i] = a.Option
			}
		}
	}
	return optionKey(vals)
}

func (s *Service) importVariations(ctx context.Context, parentID uint64, p Product, bySrc map[string]woo.Image, unit string, by uint64) {
	existing := map[string]uint64{}
	if vs, err := s.Woo.Variations(ctx, parentID); err == nil {
		for _, v := range vs {
			existing[variationKey(v, p.Options)] = v.ID
		}
	}
	// a variation found by its SKU is claimed once: combinations sharing a
	// SKU are distinct variations, not one overwritten by each
	claimed := map[uint64]bool{}
	for i, v := range p.Variants {
		what := fmt.Sprintf("%s (%s)", p.Title, strings.Join(v.Options, " / "))
		attrs := []woo.AttributeValue{}
		for j, name := range p.Options {
			opt := ""
			if j < len(v.Options) {
				opt = v.Options[j]
			}
			attrs = append(attrs, woo.AttributeValue{Slug: woo.Slugify(name), Name: name, Option: opt})
		}
		id := existing[optionKey(v.Options)]
		if id == 0 && strings.TrimSpace(v.SKU) != "" {
			if t, found, err := s.Woo.PostBySKU(ctx, v.SKU); err == nil && found && t.ParentID == parentID && !claimed[t.ID] {
				id = t.ID
			}
		}
		reg, sale := prices(v)
		menu := i
		in := woo.VariationInput{RegularPrice: &reg, SalePrice: &sale, Attributes: &attrs, Status: str("publish"),
			SKU: s.skuFor(ctx, v.SKU, id, what), Weight: str(weightIn(unit, v.Grams)), Virtual: boolp(!v.Shipping),
			TaxStatus: str(map[bool]string{true: "taxable", false: "none"}[v.Taxable]), MenuOrder: &menu}
		s.stockInput(v, &in.ManageStock, &in.StockQuantity, &in.StockStatus, &in.Backorders)
		if img, ok := bySrc[v.Image]; ok && v.Image != "" {
			in.Image = &img
		}
		saved, err := s.Woo.SaveVariation(ctx, parentID, id, in, by)
		if err != nil {
			s.warn(what + ": " + err.Error())
			continue
		}
		claimed[saved.ID] = true
	}
}

// ------------------------------------------------------------------ stock

func (s *Service) applyStock(ctx context.Context, levels []StockLevel, by uint64) {
	st := s.step("stock", int64(len(levels)))
	for _, l := range levels {
		what := l.SKU
		if what == "" {
			what = strings.TrimSpace(l.Handle + " " + strings.Join(l.Options, " / "))
		}
		target, found, err := s.Woo.PostBySKU(ctx, l.SKU)
		if err == nil && !found && l.Handle != "" {
			target, found, err = s.byOptions(ctx, l.Handle, l.Options)
		}
		if err != nil {
			s.count(st, "failed", err, what)
			continue
		}
		if !found {
			s.count(st, "skipped", nil, what)
			continue
		}
		q := l.Qty
		if target.ParentID != 0 {
			_, err = s.Woo.SaveVariation(ctx, target.ParentID, target.ID, woo.VariationInput{ManageStock: boolp(true), StockQuantity: &q}, by)
		} else {
			_, err = s.Woo.SaveProduct(ctx, target.ID, woo.ProductInput{ManageStock: boolp(true), StockQuantity: &q}, by)
		}
		if err != nil {
			s.count(st, "failed", err, what)
			continue
		}
		s.count(st, "updated", nil, what)
	}
}

// byOptions finds a product by handle, then its variation by option values.
func (s *Service) byOptions(ctx context.Context, handle string, options []string) (woo.SKUTarget, bool, error) {
	id, err := s.Woo.ProductIDBySlug(ctx, handle)
	if err != nil || id == 0 {
		return woo.SKUTarget{}, false, err
	}
	return s.variationOf(ctx, id, options)
}

// variationOf is product id's variation with these option values (the
// product itself without options).
func (s *Service) variationOf(ctx context.Context, id uint64, options []string) (woo.SKUTarget, bool, error) {
	if len(options) == 0 {
		return woo.SKUTarget{ID: id}, true, nil
	}
	vs, err := s.Woo.Variations(ctx, id)
	if err != nil {
		return woo.SKUTarget{}, false, err
	}
	want := map[string]bool{}
	for _, o := range options {
		want[strings.ToLower(o)] = true
	}
	for _, v := range vs {
		match := len(v.Attributes) == len(want)
		for _, a := range v.Attributes {
			if !want[strings.ToLower(a.Option)] {
				match = false
			}
		}
		if match {
			return woo.SKUTarget{ID: v.ID, ParentID: id}, true, nil
		}
	}
	return woo.SKUTarget{}, false, nil
}

// -------------------------------------------------------------- customers

// isBcrypt tells a hash cwmerch checks as is (see wppass): bcrypt, or a
// Magento 2 one ("$magento$...", replaced on the first sign-in).
func isBcrypt(h string) bool {
	// Magento's and WordPress' own hashes (another WooCommerce shop's
	// accounts): cwmerch checks them as WordPress does
	if strings.HasPrefix(h, wppass.MagentoPrefix) || strings.HasPrefix(h, "$wp$") || strings.HasPrefix(h, "$P$") || strings.HasPrefix(h, "$H$") {
		return wppass.IsHash(h)
	}
	return len(h) == 60 && (strings.HasPrefix(h, "$2y$") || strings.HasPrefix(h, "$2a$") || strings.HasPrefix(h, "$2b$"))
}

func randomPassword() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) importCustomer(ctx context.Context, st *Step, c Customer) {
	what := c.Email
	if c.Email == "" {
		s.count(st, "skipped", nil, what)
		return
	}
	if u, err := s.Users.FindByEmail(ctx, c.Email); err == nil {
		// an existing account is never modified: identical (same name and
		// billing address) or skipped (it differs here)
		outcome := "skipped"
		if id, _ := strconv.ParseUint(u.ID, 10, 64); id != 0 && s.sameCustomer(ctx, id, c) {
			outcome = "unchanged"
		}
		s.count(st, outcome, nil, what)
		return
	}
	// Shopify never exports passwords: a random one, the customer chooses
	// theirs with "forgot password"; a bcrypt hash (PrestaShop 1.7+) or a
	// Magento 2 one is kept
	hash := c.PasswordHash
	if !isBcrypt(hash) {
		password := c.Password
		if password == "" {
			password = randomPassword()
		}
		var err error
		if hash, err = s.Hash(password); err != nil {
			s.count(st, "failed", err, what)
			return
		}
	}
	u, err := s.Users.CreateWP(ctx, c.Email, hash, c.FirstName, c.LastName, "customer", "")
	if err != nil {
		s.count(st, "failed", err, what)
		return
	}
	id, _ := strconv.ParseUint(u.ID, 10, 64)
	addr := woo.Address{FirstName: c.FirstName, LastName: c.LastName, Company: c.Company, Address1: c.Address1, Address2: c.Address2,
		City: c.City, State: c.Province, Postcode: c.Zip, Country: c.Country, Phone: c.Phone}
	billing := addr
	billing.Email = c.Email
	if _, err := s.Woo.UpdateCustomer(ctx, id, woo.CustomerUpdate{Billing: &billing, Shipping: &addr}); err != nil {
		s.warn(what + ": address: " + err.Error())
	}
	s.count(st, "created", nil, what)
}

// sameCustomer: the account here has the customer's name and billing
// address (fields the source leaves empty are not compared).
func (s *Service) sameCustomer(ctx context.Context, id uint64, c Customer) bool {
	cur, err := s.Woo.GetCustomer(ctx, id)
	if err != nil {
		return false
	}
	b := cur.Billing
	eq := func(theirs, ours string) bool {
		theirs = strings.TrimSpace(theirs)
		return theirs == "" || strings.EqualFold(theirs, strings.TrimSpace(ours))
	}
	return eq(c.FirstName, firstNonEmptyStr(cur.FirstName, b.FirstName)) && eq(c.LastName, firstNonEmptyStr(cur.LastName, b.LastName)) &&
		eq(c.Company, b.Company) && eq(c.Address1, b.Address1) && eq(c.Address2, b.Address2) && eq(c.City, b.City) &&
		eq(c.Province, b.State) && eq(c.Zip, b.Postcode) && eq(c.Country, b.Country) && eq(c.Phone, b.Phone)
}

func firstNonEmptyStr(v ...string) string {
	for _, x := range v {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// importModels adds the product's 3D models it lacks (stored in cwmerch: no
// file is downloaded twice, a model already on the product is not added
// again, so an import run twice changes nothing) and answers how many it
// added.
func (s *Service) importModels(ctx context.Context, productID uint64, p Product, opts Options, by uint64) int {
	if !opts.Images || len(p.Models) == 0 {
		return 0
	}
	before, _ := s.Woo.ProductModels(ctx, productID)
	im := s.Images()
	if im.MaxModelBytes == 0 {
		im.MaxModelBytes = 50 << 20
	}
	for _, m := range p.Models {
		if _, err := s.Woo.ImportProductModel(ctx, im, productID, m.Src, m.Poster, m.Alt, by); err != nil {
			s.warn(fmt.Sprintf("%s: 3D model %s: %v", p.Title, m.Src, err))
		}
	}
	after, _ := s.Woo.ProductModels(ctx, productID)
	return max(0, len(after)-len(before))
}

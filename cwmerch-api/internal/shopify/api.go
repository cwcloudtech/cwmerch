package shopify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// DefaultAPIVersion is the Admin API version asked for (Shopify answers an
// unsupported, too old one with its oldest supported version).
const DefaultAPIVersion = "2026-10"

// Client reads a shop through the Admin GraphQL API with the token of an app
// allowed read_products, read_inventory and read_customers (see auth.go).
type Client struct {
	Shop    string // xxx.myshopify.com
	Auth    TokenSource
	Version string
	HTTP    *http.Client
	// Sleep waits between throttled retries (tests replace it).
	Sleep func(time.Duration)
	// MetafieldsDenied: the app may not read the products' metafields (the
	// products are read without them)
	MetafieldsDenied bool
}

var shopHost = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.myshopify\.com$`)

// ErrInvalidShop is an address that is not a shop's myshopify.com domain.
var ErrInvalidShop = errors.New("the shop must be its myshopify.com address (e.g. my-shop.myshopify.com)")

// NormalizeShop accepts "my-shop", "my-shop.myshopify.com", an admin URL or
// "admin.shopify.com/store/my-shop"
// and answers "my-shop.myshopify.com"; only myshopify.com hosts are allowed
// (the Admin API is only served there, and no other host is ever called).
func NormalizeShop(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	// the new admin's address: admin.shopify.com/store/<name>
	if rest, ok := strings.CutPrefix(v, "admin.shopify.com/store/"); ok {
		v = rest
	}
	if i := strings.IndexAny(v, "/?#"); i >= 0 {
		v = v[:i]
	}
	if v != "" && !strings.Contains(v, ".") {
		v += ".myshopify.com"
	}
	if !shopHost.MatchString(v) {
		return "", ErrInvalidShop
	}
	return v, nil
}

// APIError is an answer of the API that is not data.
// The troubleshooting detail (what Shopify actually answered) is kept for the
// back office's error console: upstream status, endpoint, request id, body.
type APIError struct {
	Status int // the status cwmerch answers with
	Msg    string
	// Upstream is Shopify's HTTP status (0: Shopify could not be reached).
	Upstream  int
	Endpoint  string
	RequestID string
	Body      string
	// Err is a known cause (ErrNotSameOrganization...), for errors.Is.
	Err error
}

func (e *APIError) Error() string { return e.Msg }
func (e *APIError) Unwrap() error { return e.Err }

// maxDetailBody caps the body kept for the console.
const maxDetailBody = 8 << 10

// answered is an APIError carrying Shopify's answer.
func answered(status int, msg string, method, endpoint string, resp *http.Response, raw []byte) *APIError {
	e := &APIError{Status: status, Msg: msg, Endpoint: method + " " + endpoint}
	if resp != nil {
		e.Upstream = resp.StatusCode
		e.RequestID = resp.Header.Get("X-Request-Id")
	}
	if len(raw) > maxDetailBody {
		raw = append(raw[:maxDetailBody:maxDetailBody], []byte("\n… (truncated)")...)
	}
	e.Body = string(raw)
	return e
}

// Unreachable is an APIError for a request that got no answer.
func unreachable(method, endpoint string, err error) *APIError {
	return &APIError{Status: http.StatusBadGateway, Msg: "Shopify could not be reached: " + err.Error(), Endpoint: method + " " + endpoint}
}

type gqlError struct {
	Message    string `json:"message"`
	Extensions struct {
		Code string `json:"code"`
	} `json:"extensions"`
}

type gqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []gqlError      `json:"errors"`
}

// undefinedField tells a query asked for a field this API version lacks.
func undefinedField(errs []gqlError) bool {
	for _, e := range errs {
		if e.Extensions.Code == "undefinedField" || strings.Contains(e.Message, "doesn't exist on type") {
			return true
		}
	}
	return false
}

func (c *Client) query(ctx context.Context, q string, vars map[string]any, out any) error {
	body, _ := json.Marshal(map[string]any{"query": q, "variables": vars})
	version := c.Version
	if version == "" {
		version = DefaultAPIVersion
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	url := "https://" + c.Shop + "/admin/api/" + version + "/graphql.json"
	for attempt := 0; ; attempt++ {
		token, err := c.Auth.Token(ctx)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Shopify-Access-Token", token)
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			return unreachable("POST", url, err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return err
		}
		switch {
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			if attempt < 8 {
				sleep(time.Duration(attempt+1) * time.Second)
				continue
			}
			return answered(resp.StatusCode, fmt.Sprintf("Shopify answered %d", resp.StatusCode), "POST", url, resp, raw)
		case resp.StatusCode == http.StatusUnauthorized:
			return answered(401, "Shopify refused the access token (401): check the app is installed on the store", "POST", url, resp, raw)
		case resp.StatusCode == http.StatusForbidden:
			return answered(403, "Shopify refused the request (403): the app's version needs the read_products, read_inventory and read_customers scopes, approved on the store", "POST", url, resp, raw)
		case resp.StatusCode == http.StatusNotFound:
			return answered(404, "No Shopify shop at this address (404)", "POST", url, resp, raw)
		case resp.StatusCode != http.StatusOK:
			return answered(resp.StatusCode, fmt.Sprintf("Shopify answered %d: %s", resp.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 300)]))), "POST", url, resp, raw)
		}
		var r gqlResponse
		if err := json.Unmarshal(raw, &r); err != nil {
			return answered(502, "Shopify's answer is not JSON", "POST", url, resp, raw)
		}
		if len(r.Errors) > 0 {
			throttled := false
			for _, e := range r.Errors {
				if e.Extensions.Code == "THROTTLED" {
					throttled = true
				}
			}
			if throttled && attempt < 12 {
				sleep(2 * time.Second)
				continue
			}
			if undefinedField(r.Errors) {
				return errUndefinedField{r.Errors[0].Message}
			}
			msgs := []string{}
			for _, e := range r.Errors {
				msgs = append(msgs, e.Message)
			}
			code := 502
			for _, e := range r.Errors {
				if e.Extensions.Code == "ACCESS_DENIED" {
					code = 403
				}
			}
			return answered(code, "Shopify: "+strings.Join(msgs, "; "), "POST", url, resp, raw)
		}
		return json.Unmarshal(r.Data, out)
	}
}

type errUndefinedField struct{ msg string }

func (e errUndefinedField) Error() string { return "Shopify: " + e.msg }

// queryFirst runs the first of the queries this API version understands
// (the newest fields first, older ones as a fallback).
func (c *Client) queryFirst(ctx context.Context, queries []string, vars map[string]any, out any) error {
	var err error
	for _, q := range queries {
		if err = c.query(ctx, q, vars, out); err == nil {
			return nil
		}
		var u errUndefinedField
		if !errors.As(err, &u) {
			return err
		}
	}
	return err
}

// ShopInfo is what the connection test shows.
type ShopInfo struct {
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	Currency    string `json:"currency"`
	Products    *int64 `json:"products,omitempty"`
	Customers   *int64 `json:"customers,omitempty"`
	Collections *int64 `json:"collections,omitempty"`
}

// Info checks the token and counts what there is to import.
func (c *Client) Info(ctx context.Context) (ShopInfo, error) {
	var r struct {
		Shop struct {
			Name         string `json:"name"`
			CurrencyCode string `json:"currencyCode"`
		} `json:"shop"`
	}
	if err := c.query(ctx, `{ shop { name currencyCode } }`, nil, &r); err != nil {
		return ShopInfo{}, err
	}
	info := ShopInfo{Name: r.Shop.Name, Domain: c.Shop, Currency: r.Shop.CurrencyCode}
	// the counts are a nicety: a missing scope or field leaves them out
	for field, dst := range map[string]**int64{"productsCount": &info.Products, "customersCount": &info.Customers, "collectionsCount": &info.Collections} {
		var cr map[string]struct {
			Count int64 `json:"count"`
		}
		if err := c.query(ctx, `{ `+field+`(limit: null) { count } }`, nil, &cr); err != nil {
			if err = c.query(ctx, `{ `+field+` { count } }`, nil, &cr); err != nil {
				continue
			}
		}
		n := cr[field].Count
		*dst = &n
	}
	return info, nil
}

type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type gqlImage struct {
	URL     string `json:"url"`
	AltText string `json:"altText"`
}

type gqlProduct struct {
	Handle          string   `json:"handle"`
	Title           string   `json:"title"`
	DescriptionHTML string   `json:"descriptionHtml"`
	Vendor          string   `json:"vendor"`
	ProductType     string   `json:"productType"`
	Tags            []string `json:"tags"`
	Status          string   `json:"status"`
	Category        *struct {
		FullName string `json:"fullName"`
	} `json:"category"`
	SEO struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"seo"`
	Options []struct {
		Name string `json:"name"`
	} `json:"options"`
	Metafields struct {
		Nodes []gqlMetafield `json:"nodes"`
	} `json:"metafields"`
	Media struct {
		Nodes []struct {
			Image *gqlImage `json:"image"`
			// a Model3d: its files (glb, usdz) and preview
			Alt     string `json:"alt"`
			Sources []struct {
				URL      string `json:"url"`
				Format   string `json:"format"`
				MimeType string `json:"mimeType"`
			} `json:"sources"`
			Preview *struct {
				Image *gqlImage `json:"image"`
			} `json:"preview"`
		} `json:"nodes"`
	} `json:"media"`
	Collections struct {
		Nodes []struct {
			Handle string `json:"handle"`
			Title  string `json:"title"`
		} `json:"nodes"`
	} `json:"collections"`
	Variants struct {
		Nodes []struct {
			SKU               string  `json:"sku"`
			Price             string  `json:"price"`
			CompareAtPrice    *string `json:"compareAtPrice"`
			Barcode           string  `json:"barcode"`
			InventoryQuantity *int64  `json:"inventoryQuantity"`
			InventoryPolicy   string  `json:"inventoryPolicy"`
			Taxable           bool    `json:"taxable"`
			SelectedOptions   []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"selectedOptions"`
			Image         *gqlImage `json:"image"`
			InventoryItem *struct {
				Tracked          bool `json:"tracked"`
				RequiresShipping bool `json:"requiresShipping"`
				Measurement      *struct {
					Weight *struct {
						Unit  string  `json:"unit"`
						Value float64 `json:"value"`
					} `json:"weight"`
				} `json:"measurement"`
			} `json:"inventoryItem"`
		} `json:"nodes"`
		PageInfo pageInfo `json:"pageInfo"`
	} `json:"variants"`
}

// productQueries: the newest fields first (category, inventory item
// measurement), then without them for older API versions.
var productQueries, productQueriesNoMetafields = func() ([]string, []string) {
	tpl := `query($after: String) { products(first: 5, after: $after) { pageInfo { hasNextPage endCursor } nodes {
  handle title descriptionHtml vendor productType tags status %s %s
  seo { title description } options { name }
  media(first: 20) { nodes { ... on MediaImage { image { url altText } } ... on Model3d { alt sources { url format mimeType } preview { image { url altText } } } } }
  collections(first: 10) { nodes { handle title } }
  variants(first: 100) { pageInfo { hasNextPage endCursor } nodes {
    sku price compareAtPrice barcode inventoryQuantity inventoryPolicy taxable
    selectedOptions { name value } image { url altText }
    inventoryItem { tracked requiresShipping %s }
  } }
} } }`
	// the metafields: with their definition (its name, pinned position)
	// when the API version has it
	mfDef := "metafields(first: 50) { nodes { namespace key type value definition { name pinnedPosition } } }"
	mf := "metafields(first: 50) { nodes { namespace key type value } }"
	with := []string{
		fmt.Sprintf(tpl, "category { fullName }", mfDef, "measurement { weight { unit value } }"),
		fmt.Sprintf(tpl, "category { fullName }", mf, "measurement { weight { unit value } }"),
		fmt.Sprintf(tpl, "", mf, ""),
	}
	without := []string{
		fmt.Sprintf(tpl, "category { fullName }", "", "measurement { weight { unit value } }"),
		fmt.Sprintf(tpl, "", "", ""),
	}
	return append(with, without...), without
}()

// grams converts a Shopify weight to grams.
func grams(unit string, v float64) float64 {
	switch strings.ToUpper(unit) {
	case "KILOGRAMS":
		return v * 1000
	case "POUNDS":
		return v * 453.59237
	case "OUNCES":
		return v * 28.349523125
	}
	return v
}

// Products reads every product, calling fn for each.
func (c *Client) Products(ctx context.Context, fn func(Product) error) error {
	after := any(nil)
	for {
		var r struct {
			Products struct {
				PageInfo pageInfo     `json:"pageInfo"`
				Nodes    []gqlProduct `json:"nodes"`
			} `json:"products"`
		}
		queries := productQueries
		if c.MetafieldsDenied {
			queries = productQueriesNoMetafields
		}
		err := c.queryFirst(ctx, queries, map[string]any{"after": after}, &r)
		var denied *APIError
		if err != nil && !c.MetafieldsDenied && errors.As(err, &denied) && denied.Status == http.StatusForbidden {
			// no access to the metafields (read_metafields / app scopes):
			// the products without them
			c.MetafieldsDenied = true
			err = c.queryFirst(ctx, productQueriesNoMetafields, map[string]any{"after": after}, &r)
		}
		if err != nil {
			return err
		}
		for _, n := range r.Products.Nodes {
			if err := fn(fromGQLProduct(n)); err != nil {
				return err
			}
		}
		if !r.Products.PageInfo.HasNextPage || r.Products.PageInfo.EndCursor == "" {
			return nil
		}
		after = r.Products.PageInfo.EndCursor
	}
}

func fromGQLProduct(n gqlProduct) Product {
	p := Product{Handle: n.Handle, Title: n.Title, BodyHTML: n.DescriptionHTML, Vendor: n.Vendor, Type: n.ProductType,
		Tags: n.Tags, Status: strings.ToLower(n.Status), SEOTitle: n.SEO.Title, SEODescription: n.SEO.Description}
	if n.Category != nil {
		p.Category = parseCategory(n.Category.FullName)
	}
	for _, o := range n.Options {
		p.Options = append(p.Options, o.Name)
	}
	seen := map[string]bool{}
	for _, m := range n.Media.Nodes {
		if m.Image != nil && m.Image.URL != "" && !seen[m.Image.URL] {
			seen[m.Image.URL] = true
			p.Images = append(p.Images, ImageRef{Src: m.Image.URL, Alt: m.Image.AltText})
		}
		for _, src := range m.Sources {
			if src.URL != "" && (strings.EqualFold(src.Format, "glb") || strings.EqualFold(src.MimeType, "model/gltf-binary")) {
				ref := ModelRef{Src: src.URL, Alt: m.Alt}
				if m.Preview != nil && m.Preview.Image != nil {
					ref.Poster = m.Preview.Image.URL
				}
				p.Models = append(p.Models, ref)
				break
			}
		}
	}
	for _, col := range n.Collections.Nodes {
		p.Collections = append(p.Collections, Collection{Handle: col.Handle, Title: col.Title})
	}
	p.Fields = metafieldValues(n.Metafields.Nodes)
	for _, v := range n.Variants.Nodes {
		nv := Variant{SKU: v.SKU, Price: number(v.Price), Barcode: v.Barcode, Qty: v.InventoryQuantity,
			Continue: strings.EqualFold(v.InventoryPolicy, "CONTINUE"), Taxable: v.Taxable, Shipping: true}
		if v.CompareAtPrice != nil {
			nv.CompareAt = number(*v.CompareAtPrice)
		}
		if it := v.InventoryItem; it != nil {
			nv.Tracked, nv.Shipping = it.Tracked, it.RequiresShipping
			if it.Measurement != nil && it.Measurement.Weight != nil {
				nv.Grams = grams(it.Measurement.Weight.Unit, it.Measurement.Weight.Value)
			}
		}
		for _, o := range v.SelectedOptions {
			nv.Options = append(nv.Options, o.Value)
		}
		if v.Image != nil {
			nv.Image = v.Image.URL
			if !seen[v.Image.URL] {
				seen[v.Image.URL] = true
				p.Images = append(p.Images, ImageRef{Src: v.Image.URL, Alt: v.Image.AltText})
			}
		}
		p.Variants = append(p.Variants, nv)
	}
	if isDefaultOnly(p.Options, p.Variants) {
		p.Options = nil
		for i := range p.Variants {
			p.Variants[i].Options = nil
		}
	}
	return p
}

// Collections reads every collection.
func (c *Client) Collections(ctx context.Context) ([]Collection, error) {
	out := []Collection{}
	after := any(nil)
	for {
		var r struct {
			Collections struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []struct {
					Handle          string    `json:"handle"`
					Title           string    `json:"title"`
					DescriptionHTML string    `json:"descriptionHtml"`
					Image           *gqlImage `json:"image"`
				} `json:"nodes"`
			} `json:"collections"`
		}
		q := `query($after: String) { collections(first: 100, after: $after) { pageInfo { hasNextPage endCursor }
  nodes { handle title descriptionHtml image { url altText } } } }`
		if err := c.query(ctx, q, map[string]any{"after": after}, &r); err != nil {
			return nil, err
		}
		for _, n := range r.Collections.Nodes {
			col := Collection{Handle: n.Handle, Title: n.Title, BodyHTML: n.DescriptionHTML}
			if n.Image != nil && n.Image.URL != "" {
				col.Image = &ImageRef{Src: n.Image.URL, Alt: n.Image.AltText}
			}
			out = append(out, col)
		}
		if !r.Collections.PageInfo.HasNextPage || r.Collections.PageInfo.EndCursor == "" {
			return out, nil
		}
		after = r.Collections.PageInfo.EndCursor
	}
}

type gqlCustomer struct {
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	EmailAddress *struct {
		EmailAddress string `json:"emailAddress"`
	} `json:"defaultEmailAddress"`
	PhoneNumber *struct {
		PhoneNumber string `json:"phoneNumber"`
	} `json:"defaultPhoneNumber"`
	FirstName      string   `json:"firstName"`
	LastName       string   `json:"lastName"`
	Note           string   `json:"note"`
	Tags           []string `json:"tags"`
	DefaultAddress *struct {
		Company      string `json:"company"`
		Address1     string `json:"address1"`
		Address2     string `json:"address2"`
		City         string `json:"city"`
		ProvinceCode string `json:"provinceCode"`
		CountryCode  string `json:"countryCodeV2"`
		Zip          string `json:"zip"`
		Phone        string `json:"phone"`
	} `json:"defaultAddress"`
}

// customerQueries: the current email/phone fields first, the legacy ones
// (removed from recent versions) as a fallback.
var customerQueries = func() []string {
	tpl := `query($after: String) { customers(first: 100, after: $after) { pageInfo { hasNextPage endCursor } nodes {
  %s firstName lastName note tags
  defaultAddress { company address1 address2 city provinceCode countryCodeV2 zip phone }
} } }`
	return []string{
		fmt.Sprintf(tpl, "defaultEmailAddress { emailAddress } defaultPhoneNumber { phoneNumber }"),
		fmt.Sprintf(tpl, "email phone"),
	}
}()

// Customers reads every customer, calling fn for each.
func (c *Client) Customers(ctx context.Context, fn func(Customer) error) error {
	after := any(nil)
	for {
		var r struct {
			Customers struct {
				PageInfo pageInfo      `json:"pageInfo"`
				Nodes    []gqlCustomer `json:"nodes"`
			} `json:"customers"`
		}
		if err := c.queryFirst(ctx, customerQueries, map[string]any{"after": after}, &r); err != nil {
			return err
		}
		for _, n := range r.Customers.Nodes {
			cu := Customer{Email: strings.ToLower(strings.TrimSpace(n.Email)), Phone: n.Phone, FirstName: n.FirstName, LastName: n.LastName,
				Note: n.Note, Tags: n.Tags}
			if n.EmailAddress != nil {
				cu.Email = strings.ToLower(strings.TrimSpace(n.EmailAddress.EmailAddress))
			}
			if n.PhoneNumber != nil {
				cu.Phone = n.PhoneNumber.PhoneNumber
			}
			if a := n.DefaultAddress; a != nil {
				cu.Company, cu.Address1, cu.Address2, cu.City = a.Company, a.Address1, a.Address2, a.City
				cu.Province, cu.Country, cu.Zip = a.ProvinceCode, a.CountryCode, a.Zip
				if cu.Phone == "" {
					cu.Phone = a.Phone
				}
			}
			if err := fn(cu); err != nil {
				return err
			}
		}
		if !r.Customers.PageInfo.HasNextPage || r.Customers.PageInfo.EndCursor == "" {
			return nil
		}
		after = r.Customers.PageInfo.EndCursor
	}
}

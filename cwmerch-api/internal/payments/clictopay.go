package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ClicToPay (Tunisia, Société Monétique Tunisie) redirects the customer to a
// hosted card page. The API is form-encoded POSTs authenticated by the
// merchant's API login and password; no server notification is documented for
// merchants, so a payment is only ever trusted from getOrderStatusExtended.do
// (customer's return, administration, and the service's SyncPending).
// What is documented, observed or assumed: https://www.cwcloud.tech/docs/tutorials/cwmerch/click-to-pay
type ClicToPay struct {
	BaseURL string // overrides the test/production URL (tests)
}

// clicToPayCurrencies: ISO 4217 numeric codes the API takes.
var clicToPayCurrencies = map[string]string{"TND": "788", "EUR": "978", "USD": "840"}

// clicToPayExpired is the action code of a payment page left to expire.
const clicToPayExpired = "-2007"

func (ClicToPay) ID() string           { return "clictopay" }
func (ClicToPay) Name() string         { return "ClicToPay" }
func (ClicToPay) DefaultTitle() string { return "Credit card (ClicToPay)" }
func (ClicToPay) PublicSettings() []string {
	return []string{"userName", "language", "sessionTimeoutSecs"}
}
func (ClicToPay) SecretNames() []string { return []string{"password"} }
func (ClicToPay) Currencies() []string  { return []string{"TND", "EUR", "USD"} }
func (ClicToPay) Configured(c Config) bool {
	return c.Str("userName") != "" && c.Secrets["password"] != ""
}

// NoCallback: the service polls this provider instead (SyncPending).
func (ClicToPay) NoCallback() {}

func (p ClicToPay) base(c Config) string {
	if p.BaseURL != "" {
		return strings.TrimRight(p.BaseURL, "/")
	}
	if c.Live() {
		return "https://ipay.clictopay.com/payment/rest"
	}
	return "https://test.clictopay.com/payment/rest"
}

// looseString reads a JSON string or number: the API answers errorCode as
// either one depending on the operation.
type looseString string

func (l *looseString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*l = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		s = strings.TrimSpace(v)
	}
	*l = looseString(s)
	return nil
}

func (l looseString) int64() int64 {
	n, _ := strconv.ParseInt(string(l), 10, 64)
	return n
}

// clicToPayError is a refusal (errorCode other than 0).
type clicToPayError struct{ Code, Message string }

func (e *clicToPayError) Error() string {
	return fmt.Sprintf("clictopay error %s: %s", e.Code, e.Message)
}

// call POSTs one operation; a refusal may come with HTTP 200 or 400.
func (p ClicToPay) call(ctx context.Context, c Config, operation string, form url.Values, out any) error {
	form.Set("userName", c.Str("userName"))
	form.Set("password", c.Secrets["password"])
	language := c.Str("language")
	if language == "" {
		language = "fr"
	}
	form.Set("language", language)
	var raw json.RawMessage
	_, err := do(ctx, "clictopay", http.MethodPost, p.base(c)+"/"+operation, nil, strings.NewReader(form.Encode()),
		"application/x-www-form-urlencoded", &raw)
	var api *APIError
	if errors.As(err, &api) {
		raw = json.RawMessage(api.Body)
	} else if err != nil {
		return err
	}
	if !c.Live() {
		// SMT's acceptance asks for the raw answers the shop itself received
		slog.InfoContext(ctx, "clictopay test answer", "operation", operation, "orderNumber", form.Get("orderNumber"), "answer", string(raw))
	}
	var head struct {
		ErrorCode    looseString `json:"errorCode"`
		ErrorMessage string      `json:"errorMessage"`
	}
	if jerr := json.Unmarshal(raw, &head); jerr != nil {
		if err != nil {
			return err
		}
		return fmt.Errorf("clictopay answered an unexpected response: %w", jerr)
	}
	if head.ErrorCode != "" && head.ErrorCode != "0" {
		return &clicToPayError{Code: string(head.ErrorCode), Message: head.ErrorMessage}
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// clicToPayOrderNumber is unique per attempt (the API refuses a number twice)
// and at most 32 characters.
func clicToPayOrderNumber(orderID uint64, at time.Time) string {
	return "order-" + strconv.FormatUint(orderID, 10) + "-" + strconv.FormatInt(at.UnixMilli(), 36)
}

func clicToPayOrderID(number string) uint64 {
	id, _, _ := strings.Cut(strings.TrimPrefix(number, "order-"), "-")
	return orderIDFrom(id)
}

func (p ClicToPay) CreatePayment(ctx context.Context, c Config, req Request) (Session, error) {
	if !p.Configured(c) {
		return Session{}, ErrNotConfigured
	}
	currency, ok := clicToPayCurrencies[strings.ToUpper(req.Currency)]
	if !ok {
		return Session{}, errors.New("clictopay only accepts TND, EUR and USD")
	}
	amount := MinorUnits(req.Amount, req.Currency)
	if amount <= 0 {
		return Session{}, errors.New("clictopay needs a positive amount")
	}
	form := url.Values{}
	form.Set("orderNumber", clicToPayOrderNumber(req.OrderID, time.Now()))
	form.Set("amount", strconv.FormatInt(amount, 10))
	form.Set("currency", currency)
	// the same address either way: the status, not the address, tells the result
	form.Set("returnUrl", req.ReturnURL)
	form.Set("failUrl", req.ReturnURL)
	form.Set("description", truncate(req.Description, 500))
	form.Set("pageView", "DESKTOP") // responsive; the MOBILE page is reported missing
	if n := settingInt(c, "sessionTimeoutSecs"); n > 0 {
		form.Set("sessionTimeoutSecs", strconv.Itoa(n))
	}
	var out struct {
		OrderID string `json:"orderId"`
		FormURL string `json:"formUrl"`
	}
	if err := p.call(ctx, c, "register.do", form, &out); err != nil {
		return Session{}, err
	}
	if out.OrderID == "" || out.FormURL == "" {
		return Session{}, errors.New("clictopay answered without orderId/formUrl")
	}
	return Session{Provider: "clictopay", Status: "requires_payment", Reference: out.OrderID, RedirectURL: out.FormURL}, nil
}

func (p ClicToPay) Status(ctx context.Context, c Config, reference string) (Result, error) {
	if !p.Configured(c) {
		return Result{}, ErrNotConfigured
	}
	var out struct {
		OrderNumber           string      `json:"orderNumber"`
		OrderStatus           looseString `json:"orderStatus"`
		ActionCode            looseString `json:"actionCode"`
		ActionCodeDescription string      `json:"actionCodeDescription"`
		Amount                looseString `json:"amount"`
		Currency              looseString `json:"currency"`
		AuthRefNum            string      `json:"authRefNum"`
		PaymentAmountInfo     struct {
			DepositedAmount looseString `json:"depositedAmount"`
		} `json:"paymentAmountInfo"`
	}
	if err := p.call(ctx, c, "getOrderStatusExtended.do", url.Values{"orderId": {reference}}, &out); err != nil {
		return Result{}, err
	}
	r := Result{Reference: reference, OrderID: clicToPayOrderID(out.OrderNumber), TransactionID: reference, Status: StatusPending,
		AmountMinor: out.Amount.int64(), Detail: out.ActionCodeDescription}
	if n := out.PaymentAmountInfo.DepositedAmount.int64(); n > 0 {
		r.AmountMinor = n
	}
	for alpha, numeric := range clicToPayCurrencies {
		if numeric == string(out.Currency) {
			r.Currency = alpha
		}
	}
	if out.AuthRefNum != "" {
		r.TransactionID = out.AuthRefNum
	}
	switch out.OrderStatus {
	case "2": // the only status where the money was taken
		r.Status = StatusPaid
	case "3", "4", "6": // reversed, refunded, declined
		r.Status = StatusFailed
		if r.Detail == "" {
			r.Detail = map[looseString]string{"3": "cancelled", "4": "refunded", "6": "declined"}[out.OrderStatus]
		}
	case "0", "1", "5", "7", "8": // registered, held, 3-D Secure under way...
	default:
		return Result{}, fmt.Errorf("clictopay answered an unknown orderStatus %q", string(out.OrderStatus))
	}
	if r.Status == StatusPending && out.ActionCode == clicToPayExpired {
		r.Status = StatusFailed
	}
	if out.ActionCode == clicToPayExpired && r.Status == StatusFailed {
		r.Detail = "expired"
	}
	return r, nil
}

// ParseWebhook refuses everything: SMT documents no server notification to
// merchants, hence no way to authenticate one.
func (ClicToPay) ParseWebhook(context.Context, Config, *http.Request, []byte) (Event, error) {
	return Event{}, errors.New("clictopay has no documented server notification")
}

func (p ClicToPay) Test(ctx context.Context, c Config) error {
	if !p.Configured(c) {
		return ErrNotConfigured
	}
	err := p.call(ctx, c, "getOrderStatusExtended.do", url.Values{"orderId": {"00000000-0000-0000-0000-000000000000"}}, &struct{}{})
	var refused *clicToPayError
	if errors.As(err, &refused) && refused.Code == "6" {
		return nil // authenticated: the dummy order just does not exist
	}
	return err
}

// settingInt also reads a number given as text (environment fallback).
func settingInt(c Config, name string) int {
	if n := c.Int(name, 0); n != 0 {
		return n
	}
	n, _ := strconv.Atoi(c.Str(name))
	return n
}

func truncate(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

package payments

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func clicToPayConfig() Config {
	return Config{Mode: "test", Settings: map[string]any{"userName": "shop"}, Secrets: map[string]string{"password": "pw"}}
}

// clicToPayServer answers statuses by orderId and records the last form.
func clicToPayServer(t *testing.T, statuses map[string]string) (ClicToPay, *url.Values) {
	t.Helper()
	last := &url.Values{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RawQuery != "" {
			t.Errorf("credentials must travel in a POST body, got %s %s", r.Method, r.URL)
		}
		_ = r.ParseForm()
		*last = r.PostForm
		if r.PostForm.Get("userName") != "shop" || r.PostForm.Get("password") != "pw" {
			_, _ = w.Write([]byte(`{"errorCode":"5","errorMessage":"Access denied"}`))
			return
		}
		switch r.URL.Path {
		case "/register.do":
			_, _ = w.Write([]byte(`{"errorCode":0,"orderId":"uuid-1","formUrl":"https://pay/uuid-1"}`))
		case "/getOrderStatusExtended.do":
			body, ok := statuses[r.PostForm.Get("orderId")]
			if !ok {
				body = `{"errorCode":"6","errorMessage":"Unregistered orderId"}`
			}
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(srv.Close)
	return ClicToPay{BaseURL: srv.URL}, last
}

func TestClicToPayCreate(t *testing.T) {
	p, form := clicToPayServer(t, nil)
	req := Request{OrderID: 42, Amount: 10.256, Currency: "TND", ReturnURL: "https://shop/back?key=k", Description: "Shop – order #42"}
	sess, err := p.CreatePayment(context.Background(), clicToPayConfig(), req)
	if err != nil || sess.Reference != "uuid-1" || sess.RedirectURL != "https://pay/uuid-1" || sess.Provider != "clictopay" {
		t.Fatalf("create: %v %+v", err, sess)
	}
	if form.Get("amount") != "10256" || form.Get("currency") != "788" || form.Get("returnUrl") != req.ReturnURL || form.Get("failUrl") != req.ReturnURL {
		t.Fatalf("form sent: %v", form)
	}
	if n := form.Get("orderNumber"); !strings.HasPrefix(n, "order-42-") || len(n) > 32 || clicToPayOrderID(n) != 42 {
		t.Fatalf("orderNumber %q", n)
	}
	for _, bad := range []Request{{OrderID: 1, Amount: 5, Currency: "GBP"}, {OrderID: 1, Amount: 0, Currency: "TND"}} {
		if _, err := p.CreatePayment(context.Background(), clicToPayConfig(), bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if _, err := p.CreatePayment(context.Background(), Config{}, req); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("without credentials: %v", err)
	}
	a, b := clicToPayOrderNumber(42, time.UnixMilli(1)), clicToPayOrderNumber(42, time.UnixMilli(2))
	if a == b {
		t.Error("two attempts share an order number")
	}
}

func TestClicToPayRefusals(t *testing.T) {
	p, _ := clicToPayServer(t, nil)
	wrong := clicToPayConfig()
	wrong.Secrets = map[string]string{"password": "other"}
	_, err := p.CreatePayment(context.Background(), wrong, Request{OrderID: 1, Amount: 5, Currency: "TND"})
	if err == nil || !strings.Contains(err.Error(), "Access denied") || strings.Contains(err.Error(), "other") {
		t.Fatalf("authentication failure: %v", err)
	}
	if err := p.Test(context.Background(), wrong); err == nil {
		t.Fatal("connection test passed with a wrong password")
	}
	if err := p.Test(context.Background(), clicToPayConfig()); err != nil {
		t.Fatalf("connection test: %v", err)
	}
	// answers seen on the real API or malformed: never a session, never a status
	for name, answer := range map[string]struct {
		code int
		body string
	}{
		"numeric code":    {200, `{"errorCode":1,"errorMessage":"Duplicate order number"}`},
		"HTTP 400":        {400, `{"errorCode":5,"errorMessage":"Required request parameter [userName] is missing","success":false}`},
		"HTTP 502 page":   {502, `<html>Bad gateway</html>`},
		"not JSON":        {200, `<html></html>`},
		"empty":           {200, ``},
		"missing fields":  {200, `{}`},
		"unknown status":  {200, `{"errorCode":"0","orderStatus":42}`},
		"error with paid": {200, `{"errorCode":"7","errorMessage":"System error","orderStatus":2}`},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(answer.code)
			_, _ = w.Write([]byte(answer.body))
		}))
		q := ClicToPay{BaseURL: srv.URL}
		if _, err := q.CreatePayment(context.Background(), clicToPayConfig(), Request{OrderID: 1, Amount: 5, Currency: "TND"}); err == nil {
			t.Errorf("%s: payment created", name)
		}
		if r, err := q.Status(context.Background(), clicToPayConfig(), "x"); err == nil {
			t.Errorf("%s: status %+v", name, r)
		}
		srv.Close()
	}
}

func TestClicToPayTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if r, err := (ClicToPay{BaseURL: srv.URL}).Status(ctx, clicToPayConfig(), "x"); err == nil {
		t.Fatalf("a timeout gave a status: %+v", r)
	}
}

func TestClicToPayStatus(t *testing.T) {
	body := func(status, action string) string {
		return `{"errorCode":"0","orderNumber":"order-7-abc","orderStatus":` + status + `,"actionCode":` + action +
			`,"actionCodeDescription":"why","amount":25500,"currency":"788","authRefNum":"rrn1","paymentAmountInfo":{"depositedAmount":25500}}`
	}
	p, _ := clicToPayServer(t, map[string]string{
		"new": body("0", "-100"), "held": body("1", "0"), "paid": body("2", "0"), "reversed": body("3", "0"), "refunded": body("4", "0"),
		"acs": body("5", "-100"), "declined": body("6", "116"), "expired": body("6", `"-2007"`), "expired0": body("0", "-2007"),
	})
	for ref, want := range map[string]string{"new": StatusPending, "held": StatusPending, "paid": StatusPaid, "reversed": StatusFailed,
		"refunded": StatusFailed, "acs": StatusPending, "declined": StatusFailed, "expired": StatusFailed, "expired0": StatusFailed} {
		r, err := p.Status(context.Background(), clicToPayConfig(), ref)
		if err != nil || r.Status != want || r.OrderID != 7 || r.AmountMinor != 25500 || r.Currency != "TND" || r.TransactionID != "rrn1" {
			t.Errorf("%s: %v %+v", ref, err, r)
		}
		if strings.HasPrefix(ref, "expired") && r.Detail != "expired" {
			t.Errorf("%s: detail %q", ref, r.Detail)
		}
	}
	if _, err := p.Status(context.Background(), clicToPayConfig(), "unknown"); err == nil {
		t.Error("unknown order accepted")
	}
}

func TestClicToPayRefusesCallbacks(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/?mdOrder=uuid-1&operation=deposited&status=1", nil)
	if ev, err := (ClicToPay{}).ParseWebhook(context.Background(), clicToPayConfig(), req, nil); err == nil {
		t.Fatalf("forged callback accepted: %+v", ev)
	}
	if !pollOnly(ClicToPay{}) || pollOnly(Stripe{}) || pollOnly(Konnect{}) {
		t.Fatal("only ClicToPay is polled")
	}
	if envName("clictopay", "userName") != "CLICTOPAY_USER_NAME" || envName("clictopay", "password") != "CLICTOPAY_PASSWORD" {
		t.Fatal(envName("clictopay", "userName"))
	}
}

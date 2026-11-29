package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/woo"
)

func TestVisitorLimiter(t *testing.T) {
	l := newVisitorLimiter(1, 10*time.Minute)
	now := time.Now()
	if ok, _ := l.allow("1.2.3.4", now); !ok {
		t.Fatal("first prompt allowed")
	}
	ok, wait := l.allow("1.2.3.4", now.Add(time.Minute))
	if ok || wait < 8*time.Minute || wait > 9*time.Minute {
		t.Fatalf("second prompt within the window refused with ~9 min to wait, got ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.allow("5.6.7.8", now.Add(time.Minute)); !ok {
		t.Fatal("another IP has its own budget")
	}
	if ok, _ := l.allow("1.2.3.4", now.Add(10*time.Minute)); !ok {
		t.Fatal("allowed again once the window passed")
	}
	l3 := newVisitorLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if ok, _ := l3.allow("x", now); !ok {
			t.Fatalf("prompt %d of 3 allowed", i+1)
		}
	}
	if ok, _ := l3.allow("x", now); ok {
		t.Fatal("4th refused")
	}
}

func TestShopToolRefusesNonPublicPaths(t *testing.T) {
	h := &AIHandler{} // no API base: allowed paths answer "unavailable", refused ones are refused before
	for path, refused := range map[string]bool{
		"/v1/admin/orders":                     true,
		"/v1/shop/cart":                        true,
		"/v1/shop/checkout":                    true,
		"/v1/users/me/orders":                  true,
		"https://evil.test/v1/shop/products":   true,
		"/v1/shop/products/../../admin/orders": true,
		"/v1/shop/products?search=rose":        false,
		"/v1/shop/products/12/reviews":         false,
		"/v1/shop/categories":                  false,
		"/v1/shop/settings":                    false,
	} {
		args, _ := json.Marshal(map[string]string{"path": path})
		out := h.runShopTool(context.Background(), ai.ToolCall{Name: toolShopAPIName, Args: args})
		got := strings.Contains(out, "only the public catalogue") || strings.Contains(out, "relative API path")
		if got != refused {
			t.Errorf("%s: refused=%v, got %s", path, refused, out)
		}
	}
}

func TestFormatShopPrice(t *testing.T) {
	for _, c := range []struct {
		set  woo.ShopSettings
		want string
	}{
		{woo.ShopSettings{CurrencySymbol: "د.ت", CurrencyPosition: "right_space", Decimals: 3, DecimalSeparator: ",", ThousandSeparator: " "}, "1 234,500 د.ت"},
		{woo.ShopSettings{CurrencySymbol: "€", CurrencyPosition: "right_space", Decimals: 2, DecimalSeparator: ",", ThousandSeparator: "."}, "1.234,50 €"},
		{woo.ShopSettings{CurrencySymbol: "$", CurrencyPosition: "left", Decimals: 2, DecimalSeparator: ".", ThousandSeparator: ","}, "$1,234.50"},
		{woo.ShopSettings{CurrencySymbol: "DT", CurrencyPosition: "right", Decimals: 0, DecimalSeparator: ".", ThousandSeparator: ""}, "1234DT"},
	} {
		if got := formatShopPrice(c.set, 1234.5); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	ctx := currencyContext(woo.ShopSettings{Currency: "TND", CurrencySymbol: "د.ت", CurrencyPosition: "right_space", Decimals: 3, DecimalSeparator: ",", ThousandSeparator: " "})
	if !strings.Contains(ctx, "**TND**") || !strings.Contains(ctx, "1 234,500 د.ت") {
		t.Errorf("currency context: %s", ctx)
	}
}

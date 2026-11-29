package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"cwmerch-api/internal/ai"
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

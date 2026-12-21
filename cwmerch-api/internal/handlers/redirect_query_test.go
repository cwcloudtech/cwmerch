package handlers

import (
	"net/url"
	"testing"
)

func TestWithQueryOf(t *testing.T) {
	for _, c := range [][3]string{
		{"https://shop.tn/produit/confiture", "path=/product/confiture", "https://shop.tn/produit/confiture"},
		{"https://shop.tn/produit/confiture", "path=/product/confiture&utm_source=fb&gclid=a", "https://shop.tn/produit/confiture?gclid=a&utm_source=fb"},
		{"https://shop.tn/boutique?page=2", "path=/shop&page=2", "https://shop.tn/boutique?page=2"},
	} {
		q, _ := url.ParseQuery(c[1])
		if got := withQueryOf(c[0], q); got != c[2] {
			t.Errorf("withQueryOf(%s, %s) = %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

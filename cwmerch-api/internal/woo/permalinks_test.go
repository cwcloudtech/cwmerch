package woo

import "testing"

func TestProductPathAndRoutes(t *testing.T) {
	def := Permalinks{ProductBase: "product", CategoryBase: "product-category", TagBase: "product-tag", ShopBase: "shop"}
	if p := def.productPath("hoodie", nil, nil); p != "/product/hoodie" {
		t.Errorf("default path %s", p)
	}
	fr := Permalinks{ProductBase: "produit", CategoryBase: "categorie-produit", TagBase: "etiquette-produit", ShopBase: "boutique"}
	cases := map[string][2]string{
		"/":                                {"home", ""},
		"/boutique":                        {"shop", ""},
		"/produit/bouquet-de-roses":        {"product", "bouquet-de-roses"},
		"/categorie-produit/fleurs/roses/": {"category", "fleurs/roses"},
		"/etiquette-produit/ete":           {"tag", "ete"},
		"/my-account":                      {"", ""},
	}
	for path, want := range cases {
		if k, r := fr.RouteKind(path); k != want[0] || r != want[1] {
			t.Errorf("RouteKind(%s) = %s %s, want %v", path, k, r, want)
		}
	}
	withCat := Permalinks{ProductBase: "shop/%product_cat%", CategoryBase: "product-category", TagBase: "product-tag", ShopBase: "shop", ProductCategoryInPath: true}
	cats := []TermRef{{ID: 9, Slug: "hoodies"}, {ID: 4, Slug: "clothing"}}
	paths := map[uint64]string{4: "clothing", 9: "clothing/hoodies"}
	if p := withCat.productPath("hoodie", cats, paths); p != "/shop/clothing/hoodie" {
		t.Errorf("%%product_cat%% path %s (lowest category id wins)", p)
	}
	if p := withCat.productPath("mug", nil, paths); p != "/shop/uncategorized/mug" {
		t.Errorf("uncategorized path %s", p)
	}
	if k, r := withCat.RouteKind("/shop/clothing/hoodies/hoodie"); k != "product" || r != "hoodie" {
		t.Errorf("product with category path: %s %s", k, r)
	}
	if k, _ := withCat.RouteKind("/shop"); k != "shop" {
		t.Errorf("shop page: %s", k)
	}
}

func TestOtherLanguageRoute(t *testing.T) {
	en := Permalinks{ProductBase: "product", CategoryBase: "product-category", TagBase: "product-tag", ShopBase: "shop"}
	fr := Permalinks{ProductBase: "produit", CategoryBase: "categorie-produit", TagBase: "etiquette-produit", ShopBase: "boutique"}
	withCat := Permalinks{ProductBase: "product/%product_cat%", CategoryBase: "product-category", TagBase: "product-tag", ShopBase: "shop", ProductCategoryInPath: true}
	for _, c := range []struct {
		pl              Permalinks
		path, kind, ref string
	}{
		{fr, "/product/confiture-de-citron", "product", "confiture-de-citron"},
		{fr, "/product/confiture-de-citron/", "product", "confiture-de-citron"},
		{fr, "/product-category/epicerie/confitures", "category", "epicerie/confitures"},
		{fr, "/product-tag/bio", "tag", "bio"},
		{fr, "/shop", "shop", ""},
		{en, "/produit/lemon-jam", "product", "lemon-jam"},
		{en, "/categorie-produit/jams", "category", "jams"},
		{en, "/etiquette-produit/organic", "tag", "organic"},
		{en, "/boutique", "shop", ""},
		{withCat, "/produit/lemon-jam", "product", "lemon-jam"},
		// the shop's own addresses, and what is no shop page
		{fr, "/produit/confiture-de-citron", "", ""},
		{fr, "/boutique", "", ""},
		{en, "/product/lemon-jam", "", ""},
		{withCat, "/product/jams/lemon-jam", "", ""},
		{fr, "/product", "", ""},
		{fr, "/shop/about", "", ""},
		{fr, "/", "", ""},
	} {
		if k, r := c.pl.OtherLanguageRoute(c.path); k != c.kind || r != c.ref {
			t.Errorf("OtherLanguageRoute(%s) = %q %q, want %q %q", c.path, k, r, c.kind, c.ref)
		}
	}
}

func TestShopifyRoute(t *testing.T) {
	en := Permalinks{ProductBase: "product", CategoryBase: "product-category", TagBase: "product-tag", ShopBase: "shop"}
	own := Permalinks{ProductBase: "products", CategoryBase: "collections", TagBase: "product-tag", ShopBase: "shop"}
	for _, c := range []struct {
		pl              Permalinks
		path, kind, ref string
	}{
		{en, "/products/stroller", "product", "stroller"},
		{en, "/products/stroller/", "product", "stroller"},
		{en, "/collections/strollers", "category", "strollers"},
		{en, "/collections/strollers/blue", "category", "strollers"},
		{en, "/collections/strollers/products/stroller", "product", "stroller"},
		{en, "/collections/all/products/stroller", "product", "stroller"},
		{en, "/collections", "shop", ""},
		{en, "/collections/all", "shop", ""},
		{en, "/products", "shop", ""},
		{en, "/pages/delivery", "page", "delivery"},
		{en, "/pages/delivery/", "page", "delivery"},
		// the shop's own addresses, and what is no shop page
		{own, "/products/stroller", "", ""},
		{own, "/collections/strollers", "", ""},
		{en, "/product/stroller", "", ""},
		{en, "/collections-2026", "", ""},
		{en, "/pages", "", ""},
		{en, "/pages/a/b", "", ""},
		{en, "/blog/products/stroller", "", ""},
		{en, "/", "", ""},
	} {
		if k, r := c.pl.ShopifyRoute(c.path); k != c.kind || r != c.ref {
			t.Errorf("ShopifyRoute(%s) = %q %q, want %q %q", c.path, k, r, c.kind, c.ref)
		}
	}
}

func TestArabicKeepsEnglishBases(t *testing.T) {
	for wplang, want := range map[string]string{"ar": "product", "ary": "product", "": "product", "en_GB": "product", "fr_FR": "produit"} {
		if got := defaultBases[basesLang(wplang)][0]; got != want {
			t.Errorf("product base for WPLANG %q = %q, want %q", wplang, got, want)
		}
	}
}

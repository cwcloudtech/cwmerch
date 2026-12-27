# cwmerch API contract

The authoritative, always-in-sync description is the OpenAPI document generated
from the router: `GET /openapi.json`, rendered by Swagger UI at `GET /` on the
API. This file is the human overview of the same surface.

## Conventions

* Base path `/v1`. JSON in and out (`Content-Type: application/json`), except
  uploads (`multipart/form-data`) and PDF exports (`application/pdf`).
* Authentication: `Authorization: Bearer <jwt>` (from login) **or**
  `X-Api-Key: <long-term API key>` (created under `/v1/users/me/api-keys`).
* Errors: `{"message": "...", "i18n_code": "errors.xxx"}`. A 5xx never carries
  its cause; the `X-Cid` response header is the correlation id to give support.
* Lists: `?page=1&perPage=20` (perPage max 100) answer
  `{"items": [...], "total": 123, "page": 1, "perPage": 20, "totalPages": 7}`.
* Money is a JSON number in the shop currency, rounded to the shop's decimals.
* Dates are RFC 3339 strings (UTC); date filters accept `YYYY-MM-DD`.
* Order statuses are WooCommerce's without the `wc-` prefix:
  `pending, processing, on-hold, completed, cancelled, refunded, failed, checkout-draft`.
* Roles (`role` on a user): `superuser` (WordPress *administrator*), `manager`
  (WooCommerce *shop_manager*), `customer` (any other WordPress role),
  `disabled`, `ban`. The admin area is for `superuser` and `manager`; user
  administration and audit are `superuser` only; IP management is for shop managers and administrators.

## Public / infrastructure

| Method & path | Notes |
|---|---|
| `GET /` | Swagger UI |
| `GET /openapi.json` | OpenAPI 3 document |
| `GET /metrics` | Prometheus |
| `GET /v1/health`, `GET /v1/manifest` | liveness, build manifest `{version, sha, details}` |
| `POST /v1/contact` | `{email, subject, message, name, firstname}` → forwarded to CWCloud `/v1/contactreq` |
| `GET /v1/media/{path}` | uploaded images (when cwmerch owns the uploads folder) |

## Authentication & account

| Method & path | Body / answer |
|---|---|
| `POST /v1/users/` | register a customer `{email, password, name, surname}` → `UserResponse` |
| `POST /v1/users/login` | `{email, password}` (email **or** WordPress username) → `UserResponse` or `{mfaRequired:true, challengeToken, hasTotp, hasWebAuthn}` |
| `POST /v1/users/login/mfa/totp` | `{challengeToken, code}` → `UserResponse` |
| `POST /v1/users/login/mfa/webauthn/begin` / `finish` | WebAuthn (YubiKey) login ceremony |
| `POST /v1/users/forgot-password` | `{email}` → always 200 |
| `POST /v1/users/reset-password` | `{token, password, confirmPassword}` |
| `GET /v1/oidc/` | `{"providers":["google"]}` enabled providers (also in `/v1/shop/settings` `oidcProviders`, which the UI uses) |
| `GET /v1/oidc/google/login?redirect=/my-account` | 302 to Google; back to UI `/oidc/callback?token=...`. Signs in an existing account, or creates it (sign-up) unless registration is closed (`?error=oidc_registration_disabled`) |
| `GET /v1/users/me` / `PUT /v1/users/me` | `{name, surname, displayName, password?, confirmPassword?}` (no email: see below) |
| `POST /v1/users/me/email` | `{email}` → 202: emails a confirmation link (`<UI>/confirm-email?token=`) to the NEW address and a notice to the current one; the email does not change yet. 400 `errors.invalidEmail`, `errors.emailUnchanged`, `errors.duplicateEmail` |
| `POST /v1/users/email/confirm` | `{token}` (public) → `{email}`: applies the change, only if the account still has the email it was requested from and the new one is free; 400 `errors.invalidToken` |
| `POST /v1/users/logout` | audit only |
| `GET/PUT /v1/users/me/addresses` | `{billing: Address, shipping: Address}` |
| `GET /v1/users/me/orders` | paged `Order` list of the caller |
| `GET /v1/users/me/orders/{id}` | one of the caller's orders |
| `GET /v1/users/me/downloads` | `[{productId, productName, downloadId, name, url, remaining, expiresAt}]` |
| `GET/POST /v1/users/me/api-keys`, `DELETE /{id}` | long-term API keys (`{description, expiresAt?}` → plaintext `token` once; the assistant's temporary `ai-agent-*` keys are listed with `aiAgent: true` and can be deleted; the prefix is reserved, and so is the name `cwmerch-mcp-prompt`: 409) |
| `GET /v1/users/me/mfa` | `{totpEnabled, webauthn:[{id,name,createdAt}]}` |
| `POST /v1/users/me/mfa/totp/setup` | `{secret, otpauthUrl, qrCode(data URI)}` |
| `POST /v1/users/me/mfa/totp/confirm` `{code}`, `DELETE /v1/users/me/mfa/totp` | |
| `POST /v1/users/me/mfa/webauthn/register/begin` / `finish`, `DELETE /webauthn/{credentialId}` | YubiKey / security keys |

`UserResponse` = `{id, email, name, surname, displayName, username, role, token, mfaEnabled, i18nCode?}`.

`Address` = `{firstName, lastName, company, address1, address2, city, state, postcode, country, email, phone}`
(`email` only on billing).

## Public shop

| Method & path | Notes |
|---|---|
| `GET /v1/shop/settings` | `ShopSettings` (below) |
| `GET /v1/shop/countries` | `[{code, name, states:[{code,name}]}]` restricted to the selling countries |
| `GET /v1/shop/products` | `?search&category(slug or id)&tag&minPrice&maxPrice&onSale&featured&orderby=relevance|menu_order|date|price|price-desc|popularity|rating|title&page&perPage` → paged `Product` (no `variations`). `search`: every word must appear in the title, excerpt, content or SKU; sorted by relevance by default (whole search as the title, at its start, in it, every word in the title, then excerpt, then content) |
| `GET /v1/shop/products/{idOrSlug}` | `Product` with `variations` and `related` (ids) |
| `GET /v1/shop/products/{id}/reviews` | `[Review]` approved only |
| `POST /v1/shop/products/{id}/reviews` | `{rating, review, author?, email?}` (auth optional; obeys "verified owners only") |
| `GET /v1/shop/categories` | `[Category]` (flat, `parent` gives the tree) |
| `GET /v1/shop/tags` | `[Tag]` |
| `POST /v1/shop/cart` | price a cart: `CartRequest` → `Cart` |
| `POST /v1/shop/checkout` | `CheckoutRequest` → 201 `{order: Order, paymentInstructions, token?}` |
| `GET /v1/shop/orders/{id}?key=wc_order_xxx` | "order received" page |

`ShopSettings`:
```json
{"name":"My shop","description":"","currency":"EUR","currencySymbol":"€","currencyPosition":"right_space",
 "thousandSeparator":" ","decimalSeparator":",","decimals":2,"weightUnit":"kg","dimensionUnit":"cm",
 "calcTaxes":true,"pricesIncludeTax":true,"taxDisplayShop":"incl","taxDisplayCart":"incl",
 "enableCoupons":true,"enableReviews":true,"enableReviewRating":true,"reviewRatingRequired":true,
 "verifiedOwnersOnly":false,"guestCheckout":true,"signupAtCheckout":true,
 "defaultCountry":"FR","allowedCountries":["FR","BE"],"shipToCountries":["FR","BE"],
 "storeAddress":{"address1":"","address2":"","city":"","postcode":"","country":"FR","state":""},
 "paymentGateways":[{"id":"bacs","title":"Direct bank transfer","description":"..."}],
 "contactEnabled":true,"oidcProviders":["google"],"version":"1.0.0"}
```

`Product`:
```json
{"id":12,"name":"Hoodie","slug":"hoodie","type":"simple|variable|grouped|external","status":"publish|draft|pending|private",
 "featured":false,"catalogVisibility":"visible|catalog|search|hidden","description":"<p>html</p>","shortDescription":"",
 "sku":"H-1","price":42,"regularPrice":45,"salePrice":42,"dateOnSaleFrom":null,"dateOnSaleTo":null,"onSale":true,
 "priceMin":42,"priceMax":42,
 "taxStatus":"taxable|shipping|none","taxClass":"","manageStock":true,"stockQuantity":10,
 "stockStatus":"instock|outofstock|onbackorder","backorders":"no|notify|yes","lowStockAmount":null,
 "soldIndividually":false,"weight":"0.5","length":"","width":"","height":"","shippingClass":"",
 "virtual":false,"downloadable":false,"downloads":[{"id":"uuid","name":"file","file":"https://..."}],
 "downloadLimit":-1,"downloadExpiry":-1,"externalUrl":"","buttonText":"","purchaseNote":"","menuOrder":0,
 "reviewsAllowed":true,"averageRating":4.5,"ratingCount":2,"totalSales":7,
 "categories":[{"id":3,"name":"Clothing","slug":"clothing"}],"tags":[{"id":5,"name":"winter","slug":"winter"}],
 "images":[{"id":40,"src":"https://.../hoodie.jpg","name":"hoodie","alt":""}],
 "attributes":[{"id":1,"name":"Color","slug":"pa_color","position":0,"visible":true,"variation":true,"options":["Blue","Red"]}],
 "defaultAttributes":[{"slug":"pa_color","option":"Blue"}],
 "variations":[Variation],"upsellIds":[],"crossSellIds":[],"groupedProducts":[],"related":[13,14],
 "createdAt":"...","updatedAt":"..."}
```
`Variation` = `{id, parentId, sku, description, price, regularPrice, salePrice, onSale, dateOnSaleFrom, dateOnSaleTo,
status, virtual, downloadable, manageStock, stockQuantity, lowStockAmount (null = the product's), stockStatus, backorders, weight, length, width, height,
shippingClass, taxClass, image:{id,src}|null, attributes:[{slug, name, option}], menuOrder}`
(an empty `option` = "any").

`Category` = `{id, name, slug, parent, description, count, image:{id,src}|null, menuOrder}`; `Tag` = `{id, name, slug, description, count}`.
`Review` = `{id, productId, productName, reviewer, reviewerEmail, review, rating, verified, status:"approved|hold|spam|trash", createdAt}`.

`CartRequest`:
```json
{"items":[{"productId":12,"variationId":0,"quantity":2}],"coupons":["WELCOME10"],
 "customer":{"country":"FR","state":"","postcode":"75001","city":"Paris"},"shippingMethod":"flat_rate:3"}
```
`Cart`:
```json
{"items":[{"key":"12-0","productId":12,"variationId":0,"name":"Hoodie","sku":"H-1","image":"https://...",
   "attributes":[{"name":"Color","option":"Blue"}],"quantity":2,"price":42,"subtotal":84,"subtotalTax":14,
   "total":75.6,"totalTax":12.6,"maxQuantity":10}],
 "coupons":[{"code":"welcome10","discount":8.4,"discountTax":1.4}],
 "subtotal":84,"subtotalTax":14,"discountTotal":8.4,"discountTax":1.4,"shippingTotal":5,"shippingTax":1,
 "taxTotal":13.6,"total":81.6,"taxes":[{"rateId":1,"label":"TVA","amount":13.6}],
 "shippingRates":[{"id":"flat_rate:3","methodId":"flat_rate","instanceId":3,"label":"Flat rate","cost":5,"tax":1}],
 "chosenShippingMethod":"flat_rate:3","needsShipping":true,"currency":"EUR",
 "notices":[{"type":"error|notice","code":"cart.outOfStock","message":"..."}]}
```
Displayed prices follow `taxDisplayCart`; `subtotal`/`total` are always **excluding** tax and the `*Tax` fields carry the tax (WooCommerce's own split), `total` of the cart is the grand total to pay.

`CheckoutRequest` = `CartRequest` minus `customer`, plus
`{billing: Address, shipping: Address, shipToDifferentAddress, paymentMethod:"bacs|cheque|cod", customerNote, createAccount, accountPassword}`.

`Order`:
```json
{"id":101,"number":"101","orderKey":"wc_order_abc","status":"processing","currency":"EUR",
 "createdAt":"...","updatedAt":"...","paidAt":null,"completedAt":null,"customerId":3,"customerNote":"",
 "billing":Address,"shipping":Address,"paymentMethod":"bacs","paymentMethodTitle":"Direct bank transfer","transactionId":"",
 "pricesIncludeTax":true,
 "lineItems":[{"id":1,"productId":12,"variationId":0,"name":"Hoodie","sku":"H-1","quantity":2,"subtotal":70,"subtotalTax":14,"total":63,"totalTax":12.6,"meta":[{"key":"Color","value":"Blue"}]}],
 "shippingLines":[{"id":2,"methodId":"flat_rate","instanceId":3,"methodTitle":"Flat rate","total":5,"totalTax":1}],
 "feeLines":[],"couponLines":[{"id":3,"code":"welcome10","discount":7,"discountTax":1.4}],
 "taxLines":[{"id":4,"rateId":1,"label":"TVA","compound":false,"taxTotal":12.6,"shippingTaxTotal":1,"ratePercent":20}],
 "refunds":[{"id":110,"reason":"","amount":10,"createdAt":"...","refundedBy":1}],
 "discountTotal":7,"discountTax":1.4,"shippingTotal":5,"shippingTax":1,"cartTax":12.6,"totalTax":13.6,"total":81.6,
 "totalRefunded":0,"createdVia":"checkout|admin|cwmerch","customerIpAddress":"","customerUserAgent":""}
```

## Admin (role `manager` or `superuser`)

| Area | Endpoints |
|---|---|
| Dashboard | `GET /v1/admin/dashboard?from&to` → `{summary: ReportSummary, sales: [Interval], topProducts, lowStock, recentOrders}` |
| Products | `GET /v1/admin/products?search&status&type&category&stockStatus&orderby&order&page&perPage`, `POST /v1/admin/products`, `GET/PUT/DELETE /v1/admin/products/{id}` (`?force=true` deletes, else trash), `POST /{id}/duplicate` |
| Variations | `GET/POST /v1/admin/products/{id}/variations`, `PUT/DELETE /v1/admin/products/{id}/variations/{variationId}`, `POST /v1/admin/products/{id}/variations/generate` (all combinations) |
| Categories | `GET/POST /v1/admin/categories`, `PUT/DELETE /v1/admin/categories/{id}` |
| Product order of a category (since 1.6.8) | `GET /v1/admin/categories/{id}/product-order` → `{custom, products:[{id, name, sku, status, stockStatus, image, ranked}]}` (subcategories' products included; `custom: false` = no saved order), `PUT` `{"productIds":[12,7,9]}` saves the whole order (the products left out come after, the ids outside the category are dropped), `[]` goes back to the default order. Used by `GET /v1/shop/products?category=` without `orderby` or with `menu_order` |
| Tags | `GET/POST /v1/admin/tags`, `PUT/DELETE /v1/admin/tags/{id}` |
| Attributes | `GET/POST /v1/admin/attributes`, `PUT/DELETE /{id}`, `GET/POST /v1/admin/attributes/{id}/terms`, `PUT/DELETE /v1/admin/attributes/{id}/terms/{termId}` — `Attribute` = `{id, name, slug, type, orderBy, hasArchives}` |
| Color swatches (since 1.6.11) | `GET /v1/admin/swatches` → `{swatches:[{name, colors, attributes, products}]}` (the palette and every value the products offer as an option), `PUT /v1/admin/swatches` `{swatches:[{name, colors:["#rrggbb"]}]}` (one or two shades; adds or changes the names given, `[]` removes one, the others are kept). A product's variation attributes then carry `swatches: {"Gris":["#8a8d8f"]}` (absent: a dropdown) |
| Shipping classes | `GET/POST /v1/admin/shipping/classes`, `PUT/DELETE /{id}` |
| Media | `POST /v1/admin/media` (multipart `file`) → `{id, src, name, alt}`, `GET /v1/admin/media?page` ; folders `GET/POST /v1/admin/media/folders`, `PUT/DELETE /v1/admin/media/folders/{id}` `{name?, hidden?}` (`hidden`, since 1.7.1: its images are left out of the list without `folder`; `folder=<id>` or `folder=all` lists them) |
| Orders | `GET /v1/admin/orders?status&search&customer&from&to&deliveryFrom&deliveryTo&page&perPage` (an order imported from another shop has `importRef`, its number there, also found by `search`), `POST /v1/admin/orders` (manual order, `CheckoutRequest`-like plus `status`, `customerId`), `GET/PUT/PATCH/DELETE /v1/admin/orders/{id}` (PUT or PATCH `{status?, deliveryDate?, billing?, shipping?, customerNote?, transactionId?}`; status changes send the WooCommerce emails), `GET/POST /v1/admin/orders/{id}/notes` (`{note, customerNote}`), `DELETE /notes/{noteId}`, `POST /v1/admin/orders/{id}/refunds` (`{amount, reason, lineItems:[{id, quantity, refundTotal}], restock}`), `POST /v1/admin/orders/{id}/emails` (`{type:"customer_invoice|new_order|customer_processing_order|customer_completed_order"}`) |
| Customers | `GET /v1/admin/customers?search&page&perPage` (every word of `search` in the email, login, name, billing email/phone/company, or the ID), `GET/PUT /v1/admin/customers/{id}` (`{firstName,lastName,email,billing,shipping}`), `GET /v1/admin/customers/{id}/orders` — `Customer` = `{id, email, username, firstName, lastName, role, ordersCount, totalSpent, billing, shipping, createdAt, lastOrderAt}` |
| Coupons | `GET/POST /v1/admin/coupons`, `GET/PUT/DELETE /v1/admin/coupons/{id}` — `Coupon` = `{id, code, amount, discountType:"percent|fixed_cart|fixed_product", description, dateExpires, usageCount, individualUse, productIds, excludedProductIds, usageLimit, usageLimitPerUser, limitUsageToXItems, freeShipping, productCategories, excludedProductCategories, excludeSaleItems, minimumAmount, maximumAmount, emailRestrictions, status}` |
| Announcements | `GET/POST /v1/admin/announcements` (`?search`, `?status=active|expired|disabled`), `GET/PUT/DELETE /v1/admin/announcements/{id}` — `{title, content (HTML), enabled, placement:"home|all", background:"" (theme) or "#rrggbb", dismissible, position, expiresAt (RFC 3339 or null)}`; public `GET /v1/shop/announcements` (enabled and not expired) |
| SEO | `GET/PUT /v1/admin/seo/settings` (templates, `homeHeading` = the home page's H1, empty = the shop's name, since 1.6.10, also in `GET /v1/shop/settings`; separator, robots per content type, site representation, social), `GET/PUT /v1/admin/seo/products/{id}`, `GET/PUT /v1/admin/seo/terms/{product_cat|product_tag}/{id}` (`meta` + resolved `head` + `analysis`), `POST /v1/admin/seo/analyze` (`{kind, id | path, meta?, draft?}`: live SEO + readability analysis), `POST /v1/admin/seo/suggest` (same + `connectionId`: AI suggestions), `GET /v1/admin/seo/overview?type=product|product_cat|product_tag|pages`; public `GET /v1/seo/head?path=` (resolved title, description, robots, canonical, social cards) |
| Search and replace (superusers) | `GET /v1/admin/search-replace` (the tables cwmerch works on + last run), `POST /v1/admin/search-replace` `{search, replace, tables[], caseInsensitive, replaceGuids, dryRun, batchSize, confirm}` (202; serialized PHP and JSON values rewritten safely), `GET /v1/admin/search-replace/job` |
| Images in the database | `POST /v1/admin/media` stores the upload in the database (no file written) and answers its `/v1/files/{id}/{name}` address; public `GET /v1/files/{id}/{name}`; `GET /v1/admin/appearance/external-images` (logo, favicon, banner images served from elsewhere), `POST /v1/admin/appearance/import-images` `{fields?}`; `GET/POST /v1/admin/media/db-import` (copy every image of the appearance, of the media library and of the content — images written in product/variation/category descriptions, announcements, social images — into the database, then poll); `GET /v1/admin/media/db-import/items?source=appearance|attachment|content&search=&page=&perPage=` (every image still to copy, paged, with per-source counts), `POST /v1/admin/media/db-import/one` `{source, where, url}` (copy one). `POST /v1/admin/media/db-import` also takes `{items:[{source, where, url}]}` (copy those) or `{filter:{source, search}}` (copy every image the list shows with that filter), as the same polled job. Images written in HTML are rewritten to their copy when served (a WordPress generated size `-300x200` falls back to its original's copy). A database copy wins over the address it came from (a `wp-content/uploads/…` path matches whatever the host) |
| Reviews | `GET /v1/admin/reviews?status&product&page`, `PUT /v1/admin/reviews/{id}` (`{status, review?, rating?}`), `DELETE /v1/admin/reviews/{id}`, `POST /v1/admin/reviews/{id}/reply` (`{review}`) |
| Settings | `GET /v1/admin/settings` → `{options: {name: value}, fields: [{name, group, type, label, choices?}]}`, `PUT /v1/admin/settings` `{options: {...}}` (only whitelisted WooCommerce option names) |
| Taxes | `GET /v1/admin/taxes?class`, `POST /v1/admin/taxes`, `PUT/DELETE /v1/admin/taxes/{id}` — `TaxRate` = `{id, country, state, postcodes[], cities[], rate, name, priority, compound, shipping, order, class}`; `GET/POST /v1/admin/tax-classes` (`{name}`), `DELETE /v1/admin/tax-classes/{slug}` |
| Shipping zones | `GET/POST /v1/admin/shipping/zones`, `PUT/DELETE /v1/admin/shipping/zones/{id}` (`{name, order, locations:[{code, type:"country|state|postcode|continent"}]}`), `POST /v1/admin/shipping/zones/{id}/methods` (`{methodId:"flat_rate|free_shipping|local_pickup"}`), `PUT/DELETE /v1/admin/shipping/zones/{id}/methods/{instanceId}` (`{enabled, order, settings:{title, cost, tax_status, min_amount, requires, ignore_discounts, class_cost_<id>, no_class_cost, type}}`). Zone `0` is "Locations not covered by your other zones". |
| Payments | `GET /v1/admin/payment-gateways` → `[{id, title, description, enabled, order, settings}]`, `PUT /v1/admin/payment-gateways/{id}` `{enabled, settings}` (bacs `accounts` too) |
| Emails | `GET /v1/admin/emails` → `[{id, title, description, customerEmail, enabled, recipient, subject, heading, additionalContent, emailType}]`, `PUT /v1/admin/emails/{id}` |
| Reports | `GET /v1/admin/reports/summary?from&to` → `ReportSummary {grossSales, netSales, orders, itemsSold, refunds, discount, shipping, taxes, averageOrderValue, newCustomers}`; `GET /v1/admin/reports/sales?from&to&interval=day|week|month|year` → `{intervals:[{date, orders, grossSales, netSales, itemsSold, refunds, taxes, shipping}]}`; `GET /v1/admin/reports/top-products?from&to&limit`; `GET /v1/admin/reports/top-categories?from&to&limit`; `GET /v1/admin/reports/stock?type=low|out|all&page`; `GET /v1/admin/reports/customers?from&to&page` |
| Accounting | `GET /v1/admin/accounting/turnover?year&format=json|pdf` (chiffre d'affaires per month), `GET /v1/admin/accounting/balance?year&format=json|pdf` (balance des comptes), `GET /v1/admin/accounting/ledger?year&format=json|pdf` (grand livre) |

Superuser only: `GET /v1/admin/users?search&role&page&perPage` (`term` and `startIndex`/`maxResults` also accepted; every word of `search` in the email, login, display name, first/last name, or the ID), `PUT /v1/admin/users/{id}` (`{role:"superuser|manager|customer|disabled|ban"}`), `DELETE /v1/admin/users/{id}`, `POST /v1/admin/users/{id}/disable-mfa`, `GET /v1/admin/users/{id}/ips`, `GET /v1/admin/audit?page&action&userId` (each entry carries the caller's `ip` and its `geo`).

Category visibility (shop managers): `GET/PUT /v1/admin/category-visibility` (`{hidden:[ids]}`, unknown ids dropped; stored in `cwmerch_settings`, WordPress untouched). The storefront's `GET /v1/shop/categories` and the sitemap list neither the hidden categories (nor their subcategories) nor the empty ones (no product in them nor in a listed subcategory), like WooCommerce. On the storefront (`GET /v1/shop/products`), out-of-stock products always come last, whatever the order.

IP management (shop managers and administrators): `GET /v1/admin/ip-bans/?term&page` (0-based page, `hasNext`; every address seen by a visit, an order, a review or the audit trail, with its `members` (`firstName`, `lastName`, `email`, `sources`: visit/order/review/audit), `geo`, `banned`, `bannedAt`, `reason`), `GET /v1/admin/ip-bans/stats`, `PUT /v1/admin/ip-bans/` (`{ip, action:"ban|unban", motif}`; a banned address gets a 403 `errors.ipBanned` on every endpoint; an address an administrator or shop manager was seen behind, or the caller's own, can't be banned: 409 `errors.ipProtected`, and the roster flags it `protected`). Locations come from ip-api.com (ipinfo.io as fallback, `CWMERCH_IPINFO_TOKEN` optional), rate-limited and cached once per address in `cwmerch_ip_geo`; the address <-> account links of orders, reviews and the audit trail are kept in `cwmerch_ip_users` (backfilled at start and every 6 hours). Admin orders carry `customerIpGeo`, admin reviews `authorIp` / `authorIpGeo`.

## AI assistant (any signed-in user)

Same contract as cwclock:

* `GET /v1/ai/providers`, `GET /v1/ai/shareable-emails?q=`
* `GET/POST /v1/ai/connections/`, `POST /v1/ai/connections/order` (`{ids}`), `PUT/DELETE /v1/ai/connections/{id}`,
  `GET/POST /v1/ai/connections/{id}/shares` (`{email, role:"user"}`), `DELETE /v1/ai/connections/{id}/shares/{userId}`
  — `AIConnection` = `{id, ownerId, name, provider, baseUrl, model, maxTokens, hasToken, role:"owner|user", createdAt, updatedAt}`, the write payload adds `token`.
* Visitor chatbot: `GET/PUT /v1/admin/ai/visitor-chat` (shop managers; `{enabled, title, welcome}`, the answer adds
  `subscription` and the rate limit `maxPrompts` / `windowSeconds`; enabling without an administrator's AI subscription is a
  428 `errors.visitorChatNoSubscription`), public `GET /v1/shop/chat` (`{enabled, title?, welcome?}`) and
  `POST /v1/shop/chat?lng=` `{messages:[{role:"user|assistant", message}]}` (last 10 kept, 1,000 characters each) →
  `{status, message}`; 403 `errors.visitorChatDisabled` when off (everyone, administrators included), 429 `errors.visitorChatRateLimited` + `Retry-After` /
  `retryAfter` past `CWMERCH_VISITOR_CHAT_MAX_PROMPTS` per `CWMERCH_VISITOR_CHAT_WINDOW` per IP (not for shop managers).
  Its only tool, `cwmerch_shop_api`, reads `/v1/shop/products|categories|tags|settings` anonymously.
* When the AI provider fails, the chat / SEO suggestion endpoints answer 502 (`errors.aiProviderRefused` or `errors.aiUpstream`) with a
  `detail` for the troubleshooting console: `{provider, model, endpoint, status, body, error, cid}` (the provider's own HTTP status and
  answer, up to 16 KB; the subscription's key masked and URL query strings dropped). The public visitor chatbot only gives it to signed-in
  shop managers.
* `POST /v1/ai/chat` `{message, connectionId?, conversationId?, messages?:[{role, message}], settings?}` →
  `{status, message (Markdown answer), usage, model, conversationId, title, downloadTtlSeconds?}`.
  The agent loop calls cwmerch's own API **as the caller** (tool `cwmerch_api`) with a short-lived API key minted for each prompt
  (`X-Api-Key`, description `ai-agent-` + 6 random characters, expiring after `CWMERCH_AI_TOOL_KEY_TTL_HOURS`, default 2) and deleted
  as soon as the answer is done, error or not — the caller's own JWT or API key is never forwarded to the tools; if the key can't be
  minted the tools get no credential (401). The user's expired `ai-agent-*` leftovers are purged at each prompt; these keys are
  listed by `GET /v1/users/me/api-keys` with `aiAgent: true` (shown with an "AI agent temporary key" badge and their expiration date
  and time) and the user may delete one with `DELETE /v1/users/me/api-keys/{id}` at any time, even mid-prompt: that revokes the
  assistant's access, its next tool call gets a 401 and the model is told to stop and say so. A user can't create a key with that prefix
  (400 `errors.apiKeyReservedDescription`). Guided by the embedded Markdown skills,
  with every provider (CWCloud included: its `/v1/ai/prompt` gets cwmerch's `system` prompt and `tools`);
  generated PDFs (accounting exports) come back as links to `GET /v1/ai-downloads/{id}`.
* `GET /v1/ai/conversations/`, `GET /v1/ai/conversations/{id}`, `DELETE /v1/ai/conversations/` (`{ids?, all?}`)
* `POST /v1/ai/cwcloud/adapter` — CWCloud external adapter: `{message}` or `{messages:[{role, message}]}`, optional `adapter` (subscription name) → `{status:"ok", message, usage:{prompt_tokens, completion_tokens, total_tokens}}`.

* `POST /v1/ai/mcp`: MCP server (streamable HTTP, JSON-RPC 2.0, no session; GET/DELETE answer 405) with the assistant's
  tools (`cwmerch_api`, `cwmerch_seo_analyze`, `cwmerch_newsletter`, `cwmerch_preprod`, `cwmerch_user_copy`, `cwmerch_skill`), skills as resources and the `cwmerch_assistant` prompt.
  Same auth as everywhere (`X-Api-Key`, or `Authorization: Bearer` with a JWT or an API key); each tool call uses a temporary
  `ai-agent-*` key of the caller. The other `/v1/ai/*` endpoints and the changes to API keys, MFA and passwords are refused.
* `GET /v1/ai/prompt-template?lng=fr`: the external prompt, i.e. the beginning of a prompt to paste in any chat, which explains how to
  call the MCP server above with plain HTTP requests (no MCP configuration) → `{lng, prompt, keyId, keyName, expiresAt}`. One embedded Go
  template per language (`internal/assistant/prompt/{en,fr}.md.tmpl`), English when `lng` is missing or has no template (Arabic). Each call
  mints an API key of the caller named `cwmerch-mcp-prompt`, valid 24 hours, and expires the previous one at once (a single valid key
  per user, even with concurrent calls). The name is reserved: `POST /v1/users/me/api-keys` answers 409 `errors.apiKeyReservedPromptName`.
  Not reachable by the assistant's tools nor through MCP.

* `GET/PUT /v1/admin/analytics` `{google?:{enabled,id,ecommerce,events,advertising}, matomo?:{enabled,url,siteId}, cwcloud?:{enabled}}` (the parts
  sent only); the enabled ones are in `GET /v1/shop/settings` → `analytics`. `GET /v1/oidc` lists the configured OIDC providers.

## Added since the first draft

| Method & path | Notes |
|---|---|
| `GET /v1/shop/appearance` | storefront look: `{name, tagline, logo, favicon, theme, colors{primary, primaryText, secondary, accent, background, surface, text, muted, border, header, headerText, footer, footerText, sale}, fonts{heading, body}, radius, banner{enabled, autoplay, intervalSeconds, height, slides[{image, mobileImage, title, subtitle, buttonText, buttonLink, align, overlay, textColor}]}, announcement, homeSections[{type, title, limit, content}], social, contact, footerText, updatedAt}` |
| `GET /v1/shop/themes` | colour/font presets: classic (default, blue), garden, rose, ocean, sunset, midnight, minimal, luxury; preceded by `wordpress` (the active WordPress theme's colours and fonts: Divi/Extra options `et_divi` + global colours `et_global_data`, a block theme's global styles, or a classic theme's `theme_mods_*`) when one is found. `/v1/shop/appearance` resolves each colour/font: admin override → Divi → WooCommerce (email colours) → WordPress → classic. `GET /v1/admin/appearance` returns the stored document (colours/fonts/name/tagline hold only the overrides, `""` = inherited) plus `detected: {name, tagline, logo (https only: Divi `divi_logo` → WooCommerce email header image → WordPress `custom_logo`/`site_logo`), colors, fonts, sources: {"colors.primary": "divi|woocommerce|wordpress|derived|default", ...}}`; `PUT` stores only what it is sent (`theme: "wordpress"` = no preset, everything inherited) and answers the same shape |
| `GET /v1/shop/custom.css` | theme CSS variables (`--cwmerch-*`) + the admin's custom CSS |
| `GET/PUT /v1/admin/appearance/` | edit the appearance (adds `customCss`) |
| `GET /v1/seo/html?path=/product/slug` | the UI's `index.html` with the page's `<head>` (title, description, canonical, Open Graph, Twitter, JSON-LD) — public; the UI's nginx loads it for public page navigations through the API's public URL (`CWMERCH_API_URL`) and serves it under the UI's address |
| `GET /v1/sitemap` (also `/sitemap.xml`), `GET /robots.txt` | SEO: the sitemap is built at each request (products, categories, tags, WordPress pages, blog posts and their categories) |
| `GET /v1/countries`, `GET /v1/currencies` | every country (`{iso, code, name, continent, states}`) / currency (`{code, symbol}`) |
| `POST /v1/admin/products/{id}/restore` | take a product out of the trash |
| `GET /v1/users/me/downloads/{productId}/{downloadId}` | consume a download, answers `{url}` |
| `GET /v1/admin/reviews/{id}` | one review |

Cart/checkout lines accept `attributes` as a map (`{"pa_color":"Blue"}`) or a list
(`[{"slug":"pa_color","option":"Blue"}]`) to pick "any" variation attributes. Checkout answers `409`
with the priced `cart` when the cart has error notices (out of stock, invalid coupon…).

**API-only mode** (`CWMERCH_API_ONLY=true`): the cart, checkout, order-received and customer
account shop routes are not mounted; everything else (admin, reports, accounting, AI, auth, MFA, API keys)
is. cwmerch then serves as an AI agent and back-office API next to an unchanged WooCommerce.

## ai-instruct-2: shop switch, online payments, invoices

### Preprod mode (since 1.5.0)

* `PUT /v1/admin/shop-config` `{"preprod": true|false}` (manager; omitted: unchanged); `GET /v1/shop/settings`
  adds `preprod` (and `registrationEnabled` is false while it is on).
* On, the storefront endpoints (products, categories, tags, reviews, chat, cart, checkout, order received and
  payment, pages, content, blog, announcements, testimonials, contact, `/v1/seo/head`, sitemap) answer
  **401** `{"i18n_code":"errors.preprodSignIn"}` without a credential and **403**
  `{"i18n_code":"errors.preprod"}` for an account that is not an administrator or shop manager;
  `/v1/shop/settings`, `/appearance`, `/custom.css`, `/icon/*`, sign-in and the back office keep working.
  `/robots.txt` is `Disallow: /`; `/v1/seo/html` returns the storefront shell with no content, `noindex`.
* `POST /v1/admin/clone` takes `"preprod": true|false` (the destination's switch after the copy; omitted: the
  destination keeps its own — the source's is never copied). Every import's `options` take `"preprod": true`
  (turned on before importing).
* AI tool / MCP: `cwmerch_preprod` (`{}` reads, `{"enabled": true|false, "confirmed": true}` switches).

### Shop switch (cwmerch as an internal information system)

* `GET /v1/admin/shop-config` / `PUT /v1/admin/shop-config` (manager) →
  `{"shopEnabled": true, "closedMessage": "", "registrationEnabled": true, "hidePoweredBy": false}`
  (`hidePoweredBy` omitted in a PUT: unchanged).
* `GET /v1/shop/settings` adds `shopEnabled`, `closedMessage`, `registrationEnabled`, `poweredBy` (show the
  footer's "Powered by cwmerch v<version>", linking to the CWCloud tutorial; the version is the UI's
  `/manifest.json`).
* When `shopEnabled` is false the public storefront endpoints (products, categories, tags, reviews, cart,
  checkout, sitemap) answer **403** `{"i18n_code":"errors.shopDisabled"}`; `/v1/shop/settings`,
  `/v1/shop/appearance`, sign-in and the whole back office keep working. With `registrationEnabled`
  false, `POST /v1/users/` answers 403 `errors.registrationDisabled`.

### Online payments (adapter pattern: Stripe, Konnect, Flouci, ClicToPay)

* `GET /v1/admin/payment-providers` (manager) →
  `[{"id":"stripe","name":"Stripe","enabled":false,"configured":false,"mode":"test|live","title":"Credit card (Stripe)","description":"","settings":{...public settings},"secrets":{"secretKey":true,"webhookSecret":false},"webhookUrl":"https://api.../v1/payments/stripe/webhook","currencies":["*"]}]`
  — `secrets` only says whether each secret is stored (never its value).
  * stripe settings: `publishableKey`; secrets: `secretKey`, `webhookSecret`.
  * konnect settings: `walletId`, `acceptedPaymentMethods` (`["wallet","bank_card","e-DINAR"]`), `lifespan` (minutes), `addPaymentFeesToAmount`, `theme`; secrets: `apiKey`. `mode` test = sandbox.
  * flouci settings: `publicKey`, `acceptCard`, `sessionTimeoutSecs`; secrets: `privateKey`. TND only.
  * clictopay settings: `userName`, `language` (`fr|en|ar`), `sessionTimeoutSecs`; secrets: `password`. TND, EUR, USD. `webhookUrl` is empty: no callback, pending orders are re-read every 5 minutes.
* `PUT /v1/admin/payment-providers/{id}` `{enabled, mode, title, description, settings:{...}, secrets:{...}}`
  (a blank or absent secret keeps the stored one; secrets are sealed with `CWMERCH_SECRET_KEY`).
* `POST /v1/admin/payment-providers/{id}/test` → `{"ok": true, "message": "..."}`.
* `GET /v1/shop/settings` `paymentGateways` entries gain `"type":"offline|online"`, and online ones
  `"publishableKey"` (Stripe).
* Checkout with an online `paymentMethod` (`stripe`, `konnect`, `flouci`, `clictopay`): the order is created
  `pending`, and the 201 answer adds
  `"payment": {"provider":"stripe","status":"requires_payment","reference":"pi_...","clientSecret":"pi_..._secret_...","publishableKey":"pk_...","redirectUrl":""}`
  — Stripe: confirm in the browser with Stripe.js (Payment Element) using `clientSecret`, `return_url`
  = `<UI>/checkout/payment/{orderId}?key={orderKey}`; Konnect/Flouci/ClicToPay: redirect the browser to
  `redirectUrl` (they come back to the same UI URL).
* `GET /v1/shop/orders/{id}/payment?key=` → `{"status":"paid|pending|failed","order":Order}`
  (asks the provider, idempotent: marks the order paid → processing if it is).
* `POST /v1/shop/orders/{id}/pay?key=` → a new `payment` object for a still-pending order (retry).
* Provider callbacks: `POST /v1/payments/stripe/webhook` (Stripe-Signature), `GET /v1/payments/konnect/webhook?payment_ref=`,
  `POST|GET /v1/payments/flouci/webhook` (X-Flouci-Signature).

### Invoices (Markdown / Go template → PDF, VAT or timbre fiscal)

* `GET /v1/admin/invoicing/settings` / `PUT` (manager) — `InvoiceSettings`:
  ```json
  {"enabled":true,"autoGenerate":"none|processing|completed","numberPrefix":"FAC-","nextNumber":1,"numberPadding":5,
   "resetYearly":true,"country":"FR","locale":"fr","taxMode":"vat|stamp|vat_stamp|none","vatLabel":"TVA",
   "defaultVatRate":20,"vatExemptionMention":"TVA non applicable, art. 293 B du CGI","stampAmount":0,
   "stampLabel":"Timbre fiscal","stampChargeCustomer":false,
   "seller":{"name":"","address":"","postcode":"","city":"","country":"FR","email":"","phone":"","website":"",
             "registrationLabel":"SIRET","registrationNumber":"","vatNumberLabel":"N° TVA intracommunautaire",
             "vatNumber":"","iban":"","bic":""},
   "legalMentions":"","paymentTerms":"","footer":"","template":""}
  ```
  `template` empty = the default template. `stampChargeCustomer` adds the stamp to the customer's total
  at checkout (a fee line).
* `GET /v1/admin/invoicing/country-defaults` → `[{"country":"TN","name":"Tunisia","taxMode":"vat_stamp","vatLabel":"TVA","defaultVatRate":19,"stampAmount":1,"stampLabel":"Timbre fiscal","currency":"TND","registrationLabel":"Matricule fiscal","vatNumberLabel":"Code TVA","numberPrefix":"FAC-","locale":"fr","vatExemptionMention":"","legalMentions":"..."}]`
  (the decision table, keyed by ISO 3166 code; `*` is the fallback).
* `POST /v1/admin/invoicing/apply-defaults` `{"country":"TN","createTaxRate":true}` → the updated settings
  (and, with `createTaxRate`, a standard WooCommerce tax rate for that country when none exists).
* `GET /v1/admin/invoicing/template` → `{"default":"<markdown template>","variables":[{"name":".Invoice.Number","description":"..."}]}`.
* `POST /v1/admin/invoicing/preview` `{"template":"...optional...","orderId":123}` → `application/pdf`
  (the last order when `orderId` is absent).
* `GET /v1/admin/invoices?search&page&perPage` → paged `Invoice`;
  `Invoice` = `{"id","number","orderId","issuedAt","customer":{"name","email"},"currency","totalHT","totalTax","stamp","totalTTC","taxes":[{"label","rate","base","amount"}],"lines":[...],"status":"issued"}`.
* `POST /v1/admin/orders/{id}/invoice` → 201 `Invoice` (200 with the existing one: one invoice per order).
* `GET /v1/admin/orders/{id}/invoice` → `Invoice` or 404.
* `GET /v1/admin/invoices/{id}/pdf` (attachment `facture-FAC-2026-00001.pdf`), `GET /v1/admin/invoices/{id}/markdown`.
* `POST /v1/admin/invoices/{id}/send` → emails the PDF to the customer `{"sent":true}`.
* `GET /v1/users/me/orders/{id}/invoice` → the customer's invoice PDF (404 when none).
* Cart and order JSON: `fees: [{"name":"Timbre fiscal","total":1,"totalTax":0}]` and `feeTotal`
  (cart) / `feeLines` (order).

**Country decision table administration** (manager): the rows behind "apply country defaults",
pre-filled with cwclock's countries (AE, AU, BE, DE, DZ, EG, FR, GB, SA, TN, US) plus CA, CH, CI, CM, ES,
IT, LU, MA, NL, PT, SN and the `*` fallback.

* `GET /v1/admin/invoicing/country-defaults` → the list (each row has `country` + the fields above).
* `GET /v1/admin/invoicing/country-defaults/{iso}` → one row (falls back to `*` with `"fallback": true`).
* `PUT /v1/admin/invoicing/country-defaults/{iso}` → create or replace a row (body = the row without
  `country`); `iso` is an ISO 3166-1 alpha-2 code or `*`.
* `DELETE /v1/admin/invoicing/country-defaults/{iso}` → remove a row (`*` cannot be deleted).

### Phone confirmation when no payment partner is configured

When no online payment partner (Stripe, Konnect, Flouci, ClicToPay) is enabled and configured for the shop currency:

* `GET /v1/shop/settings` answers `"phoneConfirmation": true`.
* `POST /v1/shop/checkout` **requires** `billing.phone` (8 to 15 digits; `+ . - ( )` and spaces allowed) —
  else 400 `errors.phoneRequired`. `paymentMethod` may be empty (no offline gateway needed); the order
  is placed **on hold** with the note "To confirm by phone with the customer at …", and its payment
  method title is "Confirmation by phone" (French shops: "Confirmation par téléphone").
* The 201 answer adds `"confirmation": {"orderNumber":"123","phone":"+216 20 000 000","message":"Your order number is 123. We will call you at … to confirm it."}`.

### Languages

* `GET/PUT /v1/admin/shop-config` also carries `"languages": ["en","fr","ar"]` (the languages the shop
  offers, at least one; supported: `en`, `fr`, `ar`) and `"defaultLanguage": "fr"` (one of them) —
  400 `errors.unsupportedLanguage`, `errors.languageRequired`, `errors.invalidDefaultLanguage`.
* `GET /v1/shop/settings` `stockFormat` (WooCommerce's *Stock display format*, applied by the product pages since 1.6.10): `""` shows the
  quantity left, `"low_amount"` only at or under the low stock threshold (the variation's, else the product's, else the shop's
  `lowStockAmount`), `"no_amount"` never.
* `GET /v1/shop/settings` exposes `languages` and `defaultLanguage`; the UI only offers those.
* Customer emails follow WordPress' `WPLANG` when set, else the shop's default language (Arabic emails are
  right-to-left). PDF exports are never Arabic: invoices are English or French (`locale` en/fr), the
  accounting exports French.

### Permalinks (same URLs as WordPress / WooCommerce)

Product, category, tag and shop pages use WooCommerce's permalinks (option `woocommerce_permalinks`, set in
WordPress → Settings → Permalinks, and the slug of the `woocommerce_shop_page_id` page). Unset bases fall
back to WooCommerce's localized defaults (`product`/`product-category`/`product-tag`/`shop`, French:
`produit`/`categorie-produit`/`etiquette-produit`/`boutique`).

* `GET /v1/shop/settings` carries `"permalinks": {"productBase":"produit","categoryBase":"categorie-produit","tagBase":"etiquette-produit","attributeBase":"","shopBase":"boutique","productCategoryInPath":false}`.
* Products carry `path` (`/produit/bouquet-de-roses`; with `%product_cat%` in the base, the full path of the
  product's category with the lowest id like WooCommerce, `uncategorized` when none) and `permalink`
  (site URL + path). Categories and tags carry `path` (`/categorie-produit/parent/child`).
* `GET /v1/shop/categories/{slug}` also accepts a hierarchical `parent/child` path.
* `GET /v1/seo/html?path=…` resolves any of those paths (and the sitemap lists them).
* `GET /v1/admin/permalinks` / `PUT /v1/admin/permalinks` `{"productBase":"boutique/%product_cat%","categoryBase":"rayon","tagBase":"mot-cle","attributeBase":""}`
  (manager): writes `woocommerce_permalinks` like WooCommerce and deletes WordPress' `rewrite_rules` option so
  WordPress rebuilds its rules. Bases are required and must differ (400 `errors.invalidPermalinks`).

### CWCloud emails and contact form (stored in WordPress)

* `GET /v1/admin/cwcloud-settings` (manager) →
  `{"apiUrl","apiKeySet","apiKeySource":"wordpress|env|","contactFormId","contactRecipient","recipientSource":"contact-form-7|option|admin_email","contactSubject","contactForm7Id","contactForm7","emailFrom","contactMode":"contactreq|email|disabled"}`.
  The key is never returned.
* `PUT /v1/admin/cwcloud-settings` `{"apiUrl","apiKey","clearApiKey","contactFormId","contactRecipient","contactSubject","emailFrom"}`
  (all optional; a blank `apiKey` keeps the stored one). The key goes to WordPress' `cwcloud-api-secret` option,
  the one of the CWCloud WordPress plugin (`cwcloud-api-url`, `cwcloud-contact-form-id` next to it); the
  WordPress options win over `CWCLOUD_API_*` / `CWCLOUD_CONTACT_FORM_ID`. The recipient and subject are saved in
  the Contact Form 7 form (`wpcf7_contact_form` post, `_mail` meta) when there is one, else in the options
  `cwmerch_contact_recipient` / `cwmerch_contact_subject`; default recipient: WordPress' `admin_email`.
  `emailFrom` is `woocommerce_email_from_address`.
* `POST /v1/admin/cwcloud-settings/test-email` `{"to":"me@example.com"}` → `{"sent":true|false}`.
* `POST /v1/contact`: with a CWCloud contact form id, forwarded to it (`contactreq`); without one but with
  an API key, emailed to the recipient with the visitor as reply-to (`email`); else 405
  `errors.contactFormNotConfigured`. `GET /v1/shop/settings` `contactEnabled` follows.

## ai-instruct-3: PostgreSQL and clone data

### Databases

`DB_TYPE` = `mysql` (`mariadb`, `my`) or `postgres` (`postgresql`, `pgsql`, `pg`, `psql`); `DB_HOST`, `DB_PORT`
(default 3306 / 5432), `DB_NAME`, `DB_USER`, `DB_PASSWORD`, `DB_TABLE_PREFIX`, `DB_SSLMODE`, `DB_POOL_SIZE`
(the `MYSQL_*` / `WP_TABLE_PREFIX` names remain fallbacks). The API contract is identical on both engines.

### Clone data (role `superuser`)

* `GET /v1/admin/clone` → `{"main": Info, "job": Job|null}` — `Info` =
  `{"type":"mysql|postgres","version","host","name","prefix","migration":"3","tables","rows","products","orders","customers"}`.
* `POST /v1/admin/clone/test` `{"direction":"export|import","remote":{"type","host","port","name","user","password","prefix","sslMode"}}`
  → `{"main": Info, "remote": Info, "ready": true, "issues": [...], "missing": ["table", ...]}` (read-only).
  `ready` needs a migrated destination (`cwmerch_settings` present, Flyway history at least the source's version).
* `POST /v1/admin/clone` same body + `"conflict":"overwrite|skip"` (default overwrite) + `"confirm":true` → 202 `Job`:
  `{"id","direction","conflict","status":"running|done|failed","source":Info,"target":Info,"copied","total","error",
  "startedAt","finishedAt","startedBy","tables":[{"table","sourceRows","copied","replaced","beforeRows","afterRows","status":"pending|running|done|failed","error","durationMs"}]}`.
  Audited as `database.cloned`.
* `GET /v1/admin/clone/job` → the running/last `Job` (404 `errors.cloneNotFound` if none).
* Errors: 400 `errors.cloneConfirmRequired`, `errors.cloneInvalidDirection`, `errors.cloneSameDatabase`,
  `errors.cloneConnection` (the remote cannot be reached; the message says why), 409 `errors.cloneRunning`,
  `errors.cloneNotReady` (migrations).
* `export`: main → remote; `import`: remote → main (the API drops its caches afterwards). `overwrite`: upsert by
  primary key, destination rows clashing on another unique key are deleted, child rows (postmeta, usermeta,
  commentmeta, termmeta, term_relationships, wc_orders_meta, wc_order_addresses, order items and their meta,
  tax rate locations) of the parents the source has are replaced; `skip`: only missing rows are inserted.

### AI assistant

The `cwmerch_api` tool runs read-only POSTs without a confirmation: `/v1/shop/cart`, `/v1/admin/clone/test`,
`/v1/admin/payment-providers/{id}/test`. The skill describes the clone flow (test → summary → explicit yes →
start → poll).

## Newsletter (since 1.6.0)

Shop managers, `/v1/admin/newsletter`; the guide is in the README (Newsletter).

* `GET|PUT /settings`: `perMinute`, `perHour`, `perDay`, `fromEmail`, `replyTo`, `footer`, `bannerColor`, `syncCustomers`, `formEnabled` (partial
  PUT); read-only `transport` (`""`: no email can be sent), `shopFrom`, `shopColor`.
* `GET|POST /lists`, `PUT|DELETE /lists/{id}` (not the built-in ones: `systemKey` `customers` / `newsletter`),
  `POST /lists/sync-customers`; `GET /audience?lists=1,2` → `{"recipients","minutes"}`.
* `GET /subscribers?list=&status=&search=&page=&perPage=`, `POST /subscribers`, `GET|PUT|DELETE /subscribers/{id}`,
  `POST /subscribers/import` `{"list","text"}` → `{"added","existing","invalid"}`.
* `GET /campaigns?status=&search=&page=&perPage=` (without `body`), `POST /campaigns`, `GET|PUT|DELETE /campaigns/{id}`,
  `GET /campaigns/{id}/preview`, `GET /campaigns/{id}/recipients?status=`, `POST /campaigns/{id}/test` `{"email"}`,
  `POST /campaigns/{id}/send` `{"at"}` (omitted: now), and `POST /campaigns/{id}/unschedule|pause|resume|cancel|retry|duplicate`.
* Attachments (since 1.6.3), until the campaign starts: `POST /campaigns/{id}/attachments` (multipart `file`, or JSON `{"url","filename"}`: a
  shop's file `/v1/files/...` or a public https address, or `{"filename","content"}` in base64) → the campaign, whose `attachments`
  are `[{"id","filename","contentType","size"}]`; `GET|DELETE /campaigns/{id}/attachments/{fileId}`. 5 files, 7 MB together.
* AI tool / MCP: `cwmerch_newsletter` (`{"action": "overview"}` first; `"confirmed": true` for every write).

Public: `GET /v1/shop/newsletter` (`{"enabled"}`: the form shows), `POST /v1/shop/newsletter/subscribe` `{"email","firstName"}`
(10 per hour per address), `GET|POST /v1/newsletter/unsubscribe?t=<token>` (an HTML page).

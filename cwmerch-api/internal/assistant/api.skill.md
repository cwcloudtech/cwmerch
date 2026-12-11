# cwmerch API (tool `cwmerch_api`)

All paths start with `/v1/`. Lists answer `{items, total, page, perPage, totalPages}` and take
`?page=1&perPage=20` (max 100). Dates are `YYYY-MM-DD`. Order statuses: `pending`, `processing`,
`on-hold`, `completed`, `cancelled`, `refunded`, `failed`.

Resolve today's date from the account context for relative periods ("this month" = from the
1st of the month to today; "last month"; "this year" = January 1st to today).

## Anyone (customers too)

| Need | Call |
|---|---|
| Shop settings (currency, tax display, payment methods) | `GET /v1/shop/settings` |
| Find products | `GET /v1/shop/products?search=rose&category=bouquets&orderby=popularity|price|price-desc|date|rating` |
| One product (variations, stock, price) | `GET /v1/shop/products/{id or slug}` |
| Categories / tags | `GET /v1/shop/categories`, `GET /v1/shop/tags` (each tag with its badge `color`) ; the pages and blog posts carrying a tag `GET /v1/shop/tags/{slug}/contents` (its products: `GET /v1/shop/products?tag={slug}`) |
| Reviews of a product | `GET /v1/shop/products/{id}/reviews` |
| Price a cart / shipping options | `POST /v1/shop/cart` `{"items":[{"productId":12,"variationId":0,"quantity":2}],"coupons":[],"customer":{"country":"FR","postcode":"75001"}}` |
| My orders | `GET /v1/users/me/orders/`, `GET /v1/users/me/orders/{id}` |
| My addresses / downloads | `GET /v1/users/me/addresses`, `GET /v1/users/me/downloads` |

## Shop managers and administrators

**Dashboard & reports**

| Need | Call |
|---|---|
| Overview (sales, top products, low stock, recent orders) | `GET /v1/admin/dashboard?from=&to=` |
| Sales summary (gross, net, orders, items, refunds, taxes, shipping) | `GET /v1/admin/reports/summary?from=&to=` |
| Sales over time | `GET /v1/admin/reports/sales?from=&to=&interval=day|week|month|year` |
| Best sellers / categories | `GET /v1/admin/reports/top-products?from=&to=&limit=10`, `GET /v1/admin/reports/top-categories?...` |
| Stock (low / out of stock) | `GET /v1/admin/reports/stock?type=low|out|all` |
| Best customers | `GET /v1/admin/reports/customers?from=&to=` |

**Accounting (France)** — `?year=2026`, add `&format=pdf` for the PDF (returned as a download link):

| Need | Call |
|---|---|
| Chiffre d'affaires (turnover per month: HT, TVA, shipping, TTC, refunds) | `GET /v1/admin/accounting/turnover?year=` |
| Balance des comptes | `GET /v1/admin/accounting/balance?year=` |
| Grand livre (general ledger, entries per account) | `GET /v1/admin/accounting/ledger?year=` |

**Orders**

| Need | Call |
|---|---|
| List / search | `GET /v1/admin/orders/?status=processing&search=dupont&from=&to=&deliveryFrom=&deliveryTo=&customer={userId}` (dates `2026-12-24`, both included; `deliveryDate` is the delivery day) |
| Detail | `GET /v1/admin/orders/{id}` · notes `GET /v1/admin/orders/{id}/notes/` |
| Change status (sends the WooCommerce emails, moves stock) | `PATCH /v1/admin/orders/{id}` `{"status":"completed"}` — confirm first |
| Set the delivery date | `PATCH /v1/admin/orders/{id}` `{"deliveryDate":"2026-12-24"}` (empty: none) — confirm first |
| Edit addresses / transaction id | `PUT /v1/admin/orders/{id}` `{"billing":{...},"shipping":{...},"transactionId":"..."}` — confirm first |
| Add a note (private, or to the customer with an email) | `POST /v1/admin/orders/{id}/notes/` `{"note":"...","customerNote":true}` — confirm first |
| Refund | `POST /v1/admin/orders/{id}/refunds` `{"amount":10,"reason":"...","restock":true,"lineItems":[{"id":lineItemId,"quantity":1,"refundTotal":8.33,"refundTax":1.67}]}` — confirm first |
| Resend an email | `POST /v1/admin/orders/{id}/emails` `{"type":"customer_invoice|customer_processing_order|customer_completed_order|new_order"}` — confirm first |

**Catalogue**

| Need | Call |
|---|---|
| Products (any status) | `GET /v1/admin/products/?search=&status=publish|draft&stockStatus=outofstock&category=` |
| One product | `GET /v1/admin/products/{id}` (variations included) |
| Update price / stock / status | `PUT /v1/admin/products/{id}` `{"regularPrice":"29.90","salePrice":"24.90","manageStock":true,"stockQuantity":12,"status":"publish"}` — confirm first. Prices are strings; an empty `salePrice` ends a sale |
| Create a product | `POST /v1/admin/products/` `{"name":"...","type":"simple","regularPrice":"19","categories":[{"id":3}]}` — confirm first |
| Variation | `PUT /v1/admin/products/{id}/variations/{variationId}` `{"regularPrice":"...","stockQuantity":5}` — confirm first |
| Categories, tags, attributes | `GET /v1/admin/categories/`, `/v1/admin/tags/`, `/v1/admin/attributes/` ; a tag has a badge `color` (`#rrggbb`, picked at random when created without one) and an optional `icon` (a Font Awesome 6 icon name as react-icons spells it, e.g. `FaTruckFast`, `FaMoneyBillWave`, `FaHeadset`, `FaBabyCarriage`; `""` = none): `PUT /v1/admin/tags/{id}` `{"color":"#0d9488","icon":"FaTruckFast"}` — the shop's tags go on products, pages and blog posts |

**Customers, coupons, reviews, settings**

| Need | Call |
|---|---|
| Customers | `GET /v1/admin/customers/?search=`, `GET /v1/admin/customers/{id}`, `GET /v1/admin/customers/{id}/orders` |
| Coupons | `GET /v1/admin/coupons/?search=`; create `POST /v1/admin/coupons/` `{"code":"SUMMER10","discountType":"percent","amount":10,"dateExpires":"2026-08-31T23:59:59Z"}` — confirm first |
| Announcements (shop banners) | `GET /v1/admin/announcements/?search=&status=active` ; create `POST /v1/admin/announcements/` `{"title":"Green Friday","content":"<h2>GREEN FRIDAY</h2><p>-15 % with <code>GREEN15</code></p>","placement":"home","expiresAt":"2026-11-29T22:59:00Z"}` ; edit `PUT /v1/admin/announcements/{id}` (full object) ; `DELETE` — confirm first |
| Product fields — extra sections of the product pages ("Utilisation", "Principaux ingrédients", "Contenance"…) | Definitions: `GET /v1/admin/product-fields/` → `{"fields":[{"key":"p_ingredients","label":"Principaux ingrédients","type":"text|textarea|html|number|choice","choices":["ml","g"],"placement":"details|summary","visible":true,"acfKey":"field_…","source":"manual|acf|divi"}]}` ; save the WHOLE ordered list `PUT /v1/admin/product-fields/` `{"fields":[...]}` (a field left out is removed, its values stay; `key` = the postmeta key, letters/digits/-/_, not starting with `_`; `details` = a titled block under the description, `summary` = the bare value next to the price, e.g. "50" + "ml"). A product's values: `GET /v1/admin/products/{id}/fields` → `{"fields":[...],"values":{"p_ingredients":"…"}}` ; `PUT /v1/admin/products/{id}/fields` `{"values":{"p_ingredients":"Eau, pétales de rose"}}` (only the keys sent; `""` empties one; number/choice checked). Values live in WordPress' postmeta where ACF keeps them (`<key>` + `_<key>` = ACF field key), so a WordPress site on the same database (double run) shows the same values: nothing to copy. **Re-sync from Divi** (shop migrated from WordPress with ACF + the Divi theme): `POST /v1/admin/product-fields/sync-divi` REPLACES every definition by the ACF product fields as the Divi product page layout shows them (its titles, order; fields with no title → `summary`; ACF fields Divi does not show → hidden); it answers `{"fields","acfFields","diviLayout","values":{"key":count of filled products},"otherKeys":{"p_bienfaits":16}}` (`otherKeys` = data on products no field shows: offer to add a field with that key to show it); 404 `errors.productFieldsNoDivi` when the shop has neither (nothing changed). **In bulk for all the products**: (1) say what will happen and confirm, then `POST …/sync-divi`, report the fields and their counts; (2) to fill or fix a field on many products, list them (`GET /v1/admin/products/?perPage=100&page=…`), read each `GET …/{id}/fields`, show the planned changes (product, field, old → new value) and confirm before the `PUT`s; never empty a value unless asked. The storefront gets the visible, filled ones in the product's `fields` (`GET /v1/shop/products/{idOrSlug}`) |
| Testimonials (customers' testimonials about the shop, NOT the product reviews) | `GET /v1/admin/testimonials/?search=&displayed=true|false&page=&perPage=` (paginated; no `displayed`: all) ; create `POST /v1/admin/testimonials/` `{"text":"the full testimonial (plain text, line breaks kept, 5000 chars max)","author":"Amira B.","rating":5,"displayed":true}` (`rating` 1 to 5, 0 = none; added at the end of the order) ; edit `PUT /v1/admin/testimonials/{id}` (same fields) ; show/hide `PUT /v1/admin/testimonials/{id}/displayed` `{"displayed":false}` ; order `POST /v1/admin/testimonials/{id}/move` `{"direction":"up"|"down"}` ; `DELETE /v1/admin/testimonials/{id}`. The storefront reads `GET /v1/shop/testimonials?page=&perPage=` (displayed only, in order). To import testimonials the user pastes (from Facebook…): keep the text as written (fix nothing but obvious typos if asked), the first name and the initial of the surname as author unless told otherwise, no rating unless the source gives one, all `displayed:false` but the ones the user picks — show the list and confirm before creating |
| WordPress pages and blog posts | `GET /v1/admin/content/?type=page|post&search=&status=` ; one (with its HTML) `GET /v1/admin/content/{id}` ; create `POST /v1/admin/content/` `{"type":"post","title":"...","content":"<p>...</p>","status":"draft","excerpt":"...","categories":[12],"tags":["rose"],"products":[34],"productCategories":[5],"shopTags":[7]}` (`shopTags`: ids of the shop's tags, `/v1/admin/tags/`, shown as colored badges; on pages too) ; edit `PUT /v1/admin/content/{id}` (only the fields to change; `{"public":false}` hides it in cwmerch only, `true` publishes it) ; `DELETE` (WordPress' trash) — confirm first; write new articles as `draft` unless asked to publish. `reserved` ones (cart, account...) can't be edited |
| Blog categories and tags | `GET /v1/admin/blog-categories/`, `/v1/admin/blog-tags/` ; `POST` `{"name":"..."}`, `PUT`/`DELETE` `/{id}` — confirm first |
| SEO overview (scores per page) | `GET /v1/admin/seo/overview?type=product|product_cat|product_tag|content|posts|pages&search=` → rows with `seoRating`/`readabilityRating` (good, ok, bad, na), focus keyphrase, SEO title, meta description |
| SEO of one page | `GET /v1/admin/seo/products/{id}`, `GET /v1/admin/seo/content/{id}` (a WordPress page or blog post) or `GET /v1/admin/seo/terms/{product_cat|product_tag}/{id}` → `meta` (the SEO data), `head` (as shown in Google), `analysis`; or the `cwmerch_seo_analyze` tool |
| Change the SEO of a page | `PUT /v1/admin/seo/products/{id}` (or `/v1/admin/seo/content/{id}`, `/v1/admin/seo/terms/{taxonomy}/{id}`) with the FULL `meta` object read before and your changes: `{"focusKeyphrase":"oak chair","title":"%%title%% %%sep%% %%sitename%%","description":"...","noIndex":"","noFollow":false,"advanced":[],"canonical":"","breadcrumbTitle":"","ogTitle":"","ogDescription":"","ogImage":"","twitterTitle":"","twitterDescription":"","twitterImage":"","cornerstone":false,"primaryCategory":0}` — empty title/description = the content type's template; confirm first |
| SEO settings (templates, separator, social) | `GET /v1/admin/seo/settings`; `PUT /v1/admin/seo/settings` (full object) — confirm first. Template variables: `%%title%%`, `%%sitename%%`, `%%sep%%`, `%%sitedesc%%`, `%%excerpt%%`, `%%primary_category%%`, `%%term_title%%`, `%%pt_plural%%`, `%%currentyear%%`, `%%wc_price%%`, `%%wc_sku%%` |
| Reviews to moderate | `GET /v1/admin/reviews/?status=hold`; `PUT /v1/admin/reviews/{id}` `{"status":"approved"}` — confirm first |
| Shop settings | `GET /v1/admin/settings/` (options + field list); taxes `GET /v1/admin/taxes/`; shipping `GET /v1/admin/shipping/zones/`; payments `GET /v1/admin/payment-gateways/` |
| Main menu (Appearance) | `GET /v1/admin/appearance`, then `PUT /v1/admin/appearance` with the SAME full object and your changed `menu`. `menu: []` (the default) = the automatic menu (Home, Shop, the visible top-level categories, Contact); otherwise its entries, in order, replace it: `{"label":"…","type":"category","id":12}` (a product category by id; empty label = the category's name; a hidden or empty category drops its entry), `{"label":"…","type":"tag","slug":"rose"}` (a product tag, a "collection"), `{"label":"…","type":"page","id":5,"url":"/charte-qualite"}` (a page, `url` its path), `{"label":"…","type":"link","url":"/shop?orderby=date"}` (a path of the shop — `/shop?orderby=date` for the new products — or an https:// address), `{"label":"…","children":[…]}` (no `type`: only opens its sub-menu). Any entry may have `children`, and a sub-entry may have its own `children`: THREE levels at most (e.g. `{"label":"Cosmétiques naturels","children":[{"type":"category","id":20,"label":"Visage","children":[{"type":"category","id":21,"label":"Nettoyants"},{"type":"category","id":22,"label":"Sérums"}]},{"type":"category","id":30,"label":"Soins capillaires"}]}`; 20 entries, 30 sub-entries per entry, 300 entries in all; a level-2 entry without `type` is a column title that needs children; level-3 entries need a type). An entry with children opens a sub-menu (hover on a computer, touch on a phone) that starts with "See all" when it has its own target; when its sub-entries have their own, it is a mega-menu on a computer (one column per sub-entry: its title, then its sub-entries) and an accordion on a phone (each sub-entry unfolds with its + button). Two-level menus stay valid as they are: to add a third level, keep every existing entry (ids, labels, urls) and only add `children` where asked. To build a tree "like the old site" from the catalogue: read `GET /v1/admin/categories?perPage=100` (ids and `parent`), nest the categories under their parents (top → its children → theirs), use empty labels for categories unless the user gives other names. The footer is separate (the pages' "footer" switch), never put institutional pages in the menu unless asked. Build it from `GET /v1/admin/categories` (ids, parents), show the planned menu and confirm before saving |
| Home page sections (Appearance) | `GET /v1/admin/appearance`, then `PUT /v1/admin/appearance` with the SAME full object and your changed `homeSections` (an ordered list; keep the other sections as they are) — show the plan and confirm first. Every section: `{"type":..., "title":"..."}` plus, optional, `"background":"#f4efe8"`, `"textColor":"#2b1a12"`, `"spacing":"compact|large"` (the space UNDER the section, and inside it when it has a background: to bring a text section closer to the products below it, set the TEXT section's spacing), `"titleSize":"small|large|xlarge"` (not banner; omitted = normal) and, for `text`, `imageText` and `features`, `"textSize":"small|large"`. The `categories`, `category` and product sections always show a title (their own, else a default one): `"hideTitle":true` hides it, e.g. when a `text` section just above introduces them — don't leave a sentence as a product section's title, put it in the text section's `content`. Types: **`features`** (reassurance) `{"items":[{"icon":"FaTruckFast","title":"Livraison rapide","text":"Partout en 48 h","link":"/shop"}],"columns":4,"align":"center"}` (1 to 12 blocks; `icon` = a Font Awesome 6 name as react-icons spells it, as for tags) ; **`imageText`** `{"title":"...","content":"markdown","image":"https://...","layout":"left|right|top","align":"left|center|right","buttonText":"...","buttonLink":"/shop"}` ; **`banner`** (editorial banner) `{"slide":{"image":"https://...","mobileImage":"","title":"...","subtitle":"...","buttonText":"...","buttonLink":"/...","align":"center","overlay":30,"textColor":"#ffffff"},"height":"small|medium|large|full"}` ; **`text`** `{"content":"markdown","align":"left|center|right","width":"narrow|full"}` ; **`categories`** `{"categories":["16","22"],"columns":2}` (ids of `/v1/admin/categories/`, in order; ALL in one section to show them side by side) ; **`category`** (one category's products) `{"category":"16","limit":4,"orderby":"date|popularity|price","inStock":true,"columns":4}` ; **`featured`**, **`latest`**, **`onSale`**, **`bestSellers`** `{"limit":8,"columns":4}` ; **`testimonials`** (a slider of the displayed testimonials, see Testimonials) `{"title":"Ils nous font confiance","limit":5,"starColor":"#e0a100"}` (`limit` = how many of them, in their order; text size, background and text color as for every section). `columns` = 2 to 6 per row on a computer. Links: a shop path (`/shop`, `/product-category/...`) or https. Images: the shop's media `GET /v1/admin/media/?search=` (their `src`) or an https address |
| Custom CSS (Appearance) — the storefront's CSS hooks | For a look the settings don't offer (block sizes, image ratios, gaps, columns per screen…): `GET /v1/admin/appearance`, APPEND your rules to `customCss` (never erase the existing ones; no `</style`, 100 000 characters max), comment each rule (one line per intention), then `PUT /v1/admin/appearance` with the SAME full object — show the CSS and confirm first. You don't see the page: target these classes only, and tell the user to check the result (browser device mode, F12). **Colors and fonts:** variables on `:root` — `--cwmerch-primary`, `--cwmerch-secondary`, `--cwmerch-accent`, `--cwmerch-bg`, `--cwmerch-surface`, `--cwmerch-text`, `--cwmerch-muted`, `--cwmerch-border`, `--cwmerch-header`, `--cwmerch-footer`, `--cwmerch-sale`, `--cwmerch-font-heading`, `--cwmerch-font-body`, `--cwmerch-radius` (prefer the appearance settings for these). **Page:** `.announcement`, `.site-header`, `.header-search`, `.site-footer`, `.container` (the page width); home banner `.hero` (`.hero-title`, `.hero-subtitle`, `.hero-overlay`). **Home sections:** each is `.home-section` plus `.section-<type>` (`.section-features`, `.section-imageText`, `.section-banner`, `.section-text`, `.section-categories`, `.section-category`, `.section-featured`, `.section-latest`, `.section-onSale`, `.section-bestSellers`) — to target ONE section of a type used twice, use its neighbour: `.section-text + .section-onSale` (the onSale section right after a text section) — avoid `:nth-of-type`, it breaks when sections move; its title `.section-title`, head `.section-head` (title + `.link-more` "View all"), its text `.markdown`; sizes `.title-small|large|xlarge`, `.text-small|large`, spacing `.spacing-compact|large`, `.has-bg`. **Categories:** `.category-grid` (2 per row, 4 from 760px; `.has-cols` + `--category-cols` from 760px; `.cols-2` = 1 per row under 560px), blocks `.category-card` (`aspect-ratio: 4 / 3`, image `.category-card img` in `object-fit: cover`), name `.category-card-name`. **Products:** `.product-grid` (2 per row, 3 from 760px, 4 from 1100px; `.has-cols` + `--product-cols` from 1100px), cards `.product-card`, `.product-card-media` (image), `.product-card-body`, `.product-card-title`, `.product-card-tags`, `.product-card-actions`. **Main menu:** `.site-nav` (the scrolling row `.nav-row`, arrows `.nav-arrow`), entries `.main-menu-item` (an entry with a sub-menu: `button.main-menu-parent`, `.is-open`, `.active` when a page of it is shown), the open sub-menu `.main-menu-panel` (outside of the row, `position: fixed`; `.is-full` on phones), its links `.main-menu-all` ("See all") and `.main-menu-sub`; with a third level the panel is also `.is-mega`: `.main-menu-groups` (the columns grid, `minmax(190px, 1fr)`), each `.main-menu-group` (`.has-children`, `.is-unfolded` on a phone) with `.main-menu-group-head` (`.main-menu-group-title`, the phone's `.main-menu-toggle` + button) and `.main-menu-level3` (its links `.main-menu-subsub`). **Catalogue (category / tag / shop pages):** `.catalogue`, `.catalogue-layout` (the filters column + the products), the filters column `.catalogue-filters` (sections `.filter-categories`, `.filter-price`, `.filter-on-sale`, `.filter-tags`), its phone button `.filters-toggle`, `.catalogue-main`, `.catalogue-toolbar`; e.g. no filters column: `.catalogue-filters, .filters-toggle { display: none !important } .catalogue-layout { grid-template-columns: minmax(0, 1fr) !important }`. **Product page:** `.product-meta` with `.product-sku`, `.product-categories` (the "Categories: …" line), `.product-tags`. Product fields: `.product-fields-summary` (next to the price, its values `.product-field-value.product-field-<key>`), `.product-fields` (the titled blocks under the description, 2 columns from 760px), each `.product-field.product-field-<key>` with `.product-field-title` (an `h4`) and `.product-field-value`. **Testimonials:** `.testimonials-section`, slider `.testimonials-slider` (variable `--testimonial-star-color`; `max-width: 760px`, centred), slides `.testimonial` (`.is-active` = shown; all in one grid cell), `.testimonial-stars` (`.is-on`/`.is-off` stars), `.testimonial-text` (a `blockquote`, `white-space: pre-line`), `.testimonial-author` (a `figcaption`), arrows `.testimonials-arrow` (`.testimonials-prev`, `.testimonials-next`), dots `.testimonials-dots` / `.testimonials-dot` (`.is-active`). **Others:** reassurance `.features-grid` (`--features-cols` from 860px, `--features-cols-sm` below), `.feature`, `.feature-icon`, `.feature-title`, `.feature-text`; text and image `.image-text` (side by side from 860px), `.image-text-media img`, `.image-text-body`. **Screens:** the shop's breakpoints are 560px (phone), 760px (tablet), 860px and 1100px (computer): use them in `@media (min-width: …)` / `(max-width: 559px)`. Override a grid with `grid-template-columns: repeat(N, minmax(0, 1fr))` and `gap` |

## Tips

* To find an order by a customer's name, search `GET /v1/admin/orders/?search=<name>`.
* "Orders to ship" are usually `status=processing`; "awaiting payment" are `on-hold` (bank
  transfer, cheque) or `pending`.
* A product's `stockQuantity` is null when stock is not managed; read `stockStatus` then.
* For a variable product, the price shown is the cheapest variation (`priceMin`..`priceMax`).

## Payments, invoices, shop switch (managers)

| Need | Call |
|---|---|
| Is the public shop open? | `GET /v1/admin/shop-config` (`{shopEnabled, closedMessage, registrationEnabled}`); change with `PUT` — confirm first |
| Online payment providers (Stripe, Konnect, Flouci, ClicToPay) | `GET /v1/admin/payment-providers` (never shows secrets); `POST /v1/admin/payment-providers/{id}/test` to check credentials |
| Re-check an online payment of an order | `GET /v1/shop/orders/{id}/payment?key={orderKey}` (marks the order paid when the provider confirms) |
| Invoices | `GET /v1/admin/invoices/?search=`; one order's: `GET /v1/admin/orders/{id}/invoice`; issue it: `POST /v1/admin/orders/{id}/invoice` — confirm first; PDF: `GET /v1/admin/invoices/{id}/pdf` (download link) |
| Invoicing settings (VAT / timbre fiscal, numbering, seller) | `GET /v1/admin/invoicing/settings`; per-country defaults: `GET /v1/admin/invoicing/country-defaults` |

## Database: PostgreSQL / MySQL, clone data (administrators)

cwmerch runs on MySQL/MariaDB (next to WordPress) or PostgreSQL. "Clone data" copies the whole shop
from one database to another, between the same or different engines.

| Need | Call |
|---|---|
| Which database the shop runs on (engine, version, migration, products/orders/users counts) + the running/last clone | `GET /v1/admin/clone` |
| Check a remote database (connects, compares migrations, lists issues) — read-only | `POST /v1/admin/clone/test` `{"direction":"export|import","remote":{"type":"postgres|mysql|mariadb","host":"...","port":"5432","name":"...","user":"...","password":"...","prefix":"wp_","sslMode":"disable"}}` |
| Start a clone — confirm first | `POST /v1/admin/clone` same body + `"conflict":"overwrite|skip","confirm":true` (202) |
| Follow it | `GET /v1/admin/clone/job` (`status` running → done/failed, per-table `copied`/`replaced`) |
| Search and replace a text in the database (new domain, http→https...) — tables and last run | `GET /v1/admin/search-replace` |
| Run it — ALWAYS a dry run first, then the real run only after the user's explicit yes | `POST /v1/admin/search-replace` `{"search":"http://old.example","replace":"https://new.example","tables":["posts","postmeta","options","termmeta","usermeta","cwmerch_settings"],"caseInsensitive":false,"replaceGuids":false,"dryRun":true}` (real run: `"dryRun":false,"confirm":true`), then poll `GET /v1/admin/search-replace/job` (per table: changed rows/values, occurrences, samples) |

* `export` copies the main database INTO the remote one; `import` copies the remote one INTO the main
  database (the shop runs on the result right away).
* `conflict`: `overwrite` (default: rows with the same id, or clashing on a unique key, are replaced by
  the source's; the metadata of the posts/orders/users the source has are replaced) or `skip` (keep the
  destination's rows, only add the missing ones).
* Always: 1) `POST /v1/admin/clone/test`; 2) summarize it for the user — direction, source → destination
  (engine, host/database, counts), `ready` and the `issues` (the destination must be migrated with
  cwmerch's Flyway migrations first), the conflict mode — and remind them to back up the destination
  and that images (wp-content/uploads) are not in the database; 3) only after their explicit yes, start
  it; 4) poll the job every few seconds and report the result (tables, rows copied, failures).
* Database passwords: suggest entering them in *Administration → Clone data* rather than in the chat.
  If the user gives one here, use it only in the tool call and never repeat it in your answers.

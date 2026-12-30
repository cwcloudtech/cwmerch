# cwmerch

![cwmerch](img/cwmerch-logo.png)

**cwmerch** is an open-source, lighter remake of [WooCommerce](https://woocommerce.com) written in
Go (API) and React (UI). It works **directly on a WordPress/WooCommerce MySQL or MariaDB database** —
the same tables, the same users, the same orders — **or on PostgreSQL**, so it can:

* run **alone** (a fresh install creates the WooCommerce schema with Flyway), or
* run **alongside an existing WooCommerce shop**, sharing its database: what cwmerch changes,
  WooCommerce sees, and the other way round. There is no other link to WordPress (no plugin, no REST
  call), only the database;
* run your WooCommerce shop **on PostgreSQL** — something WooCommerce users have dreamed of for years:
  the same schema exists for PostgreSQL, and *Clone data* moves a shop from MySQL/MariaDB to PostgreSQL
  (or back) from the administration — see [PostgreSQL and clone data](#postgresql-and-clone-data);
* or be used **only as an AI agent for WooCommerce** (plus API keys, MFA and accounting exports),
  without replacing anything: then only the API is needed — see
  [API-only mode](#api-only-mode-an-ai-agent-for-woocommerce).

Public repository: https://gitness.cwcloud.tech/oss/cwcloud/cwmerch.git — documentation:
https://www.cwcloud.tech/docs/tutorials/cwmerch

## Features

The WooCommerce features, on WooCommerce's own storage:

* **Storefront**: home page (hero banner slider, categories, featured / new / on-sale products), catalogue
  with filters (category, tag, price, on sale) and sorting, product pages (gallery, variations, attributes,
  stock, reviews, related products), cart (coupons, shipping estimate), checkout (billing/shipping, guest or
  account, shipping and payment methods), "order received" page, customer account (orders, downloads,
  addresses, account details).
* **Products**: simple, variable (attributes, variation generation), grouped, external; sale prices and
  schedules, stock management and backorders, downloadable/virtual products, categories, tags, global
  attributes, shipping classes, images (shared `wp-content/uploads`), catalogue visibility, featured,
  upsells and cross-sells, duplicate, trash/restore, 3D models (`.glb`, an interactive viewer on the product page:
  turn, zoom, augmented reality on a phone; `cwmerch_product_models`). `wc_product_meta_lookup` is kept in sync.
  **Similar products** (since 1.4.156, product page's bottom): the products picked on the product (Linked
  products tab, searched like the page editor's shop links; coming first or replacing the rest), then the best
  sellers of its collection: a category chosen on the product, else its most precise one (since 1.4.157: the one whose
  name shares the most words with the product's name and tags, "Compact strollers" for a compact stroller rather than
  "New in" or "Under 350 TND", then the smallest), and only it, so a product added to the
  collection shows up by itself; the products sharing the most categories and tags only when neither gives any.
  Never the product itself, a draft or a product hidden from the catalog; 2 to 8 shown (Settings > Products,
  `cwmerch_related_count`, 4 by default). Stored in the product's meta (`_cwmerch_related_category`,
  `_cwmerch_related_ids`, `_cwmerch_related_mode`). Upsells and cross-sells are picked the same way.
* **Orders**: HPOS tables (`wc_orders`…) or legacy `shop_order` posts (and both when WooCommerce's
  compatibility sync is on), statuses with WooCommerce's side effects (stock reduction/restoration, total
  sales, coupon usage, download permissions, paid/completed dates), notes (private or to the customer),
  refunds (with restock), manual orders. The analytics tables (`wc_order_stats`, `wc_order_product_lookup`,
  `wc_customer_lookup`, coupon and tax lookups) are updated so WooCommerce's own reports include them.
* **Pricing**: taxes (classes, rates by country/state/postcode/city, compound, prices entered with or
  without tax, display incl./excl.), shipping zones and methods (flat rate with cost formulas and shipping
  classes, free shipping, local pickup), coupons (percent, fixed cart, fixed product, every restriction),
  offline payment gateways (bank transfer, cheque, cash on delivery).
* **Customer emails**: WooCommerce's transactional emails (new order, processing, on-hold, completed,
  refunded, cancelled, failed, customer note, invoice, new account) honouring the shop's email settings,
  sent through the **CWCloud email API**. WordPress never runs its hooks for orders cwmerch changes,
  so cwmerch replicates them.
* **Tags with colors and icons**: the shop's tags (WooCommerce product tags) each have a badge color, picked at
  random on creation and changeable (Products > Tags, the same color field as Appearance), and optionally an
  icon (a curated set of Font Awesome 6 icons, searchable in French or English) shown on the badge. They go on
  products, pages and blog posts, are shown as colored badges, and a click lists everything carrying
  the tag (its products, then its pages and articles). Stored in `termmeta` (`cwmerch_color`, `cwmerch_icon`) and
  `term_relationships`: no change to the WordPress tables.
* **Color swatches** (since 1.6.11): *Settings > Color swatches* gives each color name one or two shades; the product pages
  then show it as a swatch instead of the dropdown, for every product offering it. An attribute without any shade keeps
  its dropdown. Kept in the `cwmerch_swatches` option: the products and their attributes are not modified.
* **Back office**: dashboard, orders, products, categories, tags, attributes, coupons, customers, reviews
  moderation, reports (sales, top products/categories, stock, customers), settings (general, products,
  tax, shipping, payments, accounts, emails, advanced), users, audit trail (with the caller's IP and location), IP management (addresses seen by visits, orders, reviews and the audit trail, with their users and location; ban/unban), Shopify import (products, categories, customers, stock levels and, since 1.6.9, the order history from the CSV exports — plus the products' 3D models from the API —
  recognised automatically, or from the Admin API with a Dev Dashboard app's client ID and secret (client credentials, else OAuth); customers get a random password and use "forgot password"; since 1.4.152 the API also brings the products' metafields — those with a definition, else the `custom` namespace, text / rich text / numbers / measures / lists — as product fields shown in foldable sections (accordion) under the description — styled from *Appearance → Custom CSS* with the `--accordion-*` variables on `.product-accordion` (borders, gap, radius, paddings, header and body colours, sign and its rotation; see the `.product-accordion` comment in `cwmerch-ui/src/styles/global.css`) — a re-import updating the values with "update existing" and otherwise only filling the empty ones; references, JSON and colours are left out; since 1.4.160 the sections can also go in the "Additional information" tab after the attributes (*Settings → Product fields*, placement "additional"), and "Only these products" — handles or addresses, one per line — limits an import (API, CSV or PrestaShop) to those products and their categories, e.g. to try it on one product first), PrestaShop import (1.6 to 9, straight from its MySQL database: categories, products with combinations, images, customers keeping their 1.7+ password, theme; see below).
  Product descriptions (long and short) use a WYSIWYG editor (Quill, like comwork-cloud-ui's emails)
  with an HTML tab; HTML the visual editor can't keep (Divi blocks, classes, styles, shortcodes) opens in
  the HTML tab and is never rewritten unless edited (also `<details>` / `<summary>` accordions since 1.4.152). Superusers edit a user (email, names, role, password,
  MFA removal) from a modal in *Users*; a user changes their own email only through a confirmation link
  sent to the new address (the current one is notified).

Plus:

* **Long-term API keys** (`X-Api-Key`).
* **Sign in with Google** (OIDC; GitHub and Keycloak are available too).
* **MFA** with a TOTP app or a **YubiKey** / security key (WebAuthn).
* **AI assistant** with an agentic loop: the model calls cwmerch's own API as the signed-in user (so it
  can only do what the user may do) with a short-lived `ai-agent-*` API key minted for each prompt and
  deleted once it is answered (listed in *API keys* with an "AI agent temporary key" badge: delete it to
  revoke the assistant's access, even mid-answer) — the user's own JWT or API key is never handed to the tools — guided by
  embedded Markdown skills, and only writes after an explicit confirmation. AI subscriptions (OpenAI, Anthropic, Mistral, Gemini, OpenRouter, DeepSeek,
  CWCloud, **LiteLLM**: an AI gateway such as a LiteLLM proxy speaking the OpenAI or the Anthropic API, base URL
  and model required, with an optional API key sent as `Authorization: Bearer` (none when left empty; any other
  authentication through the extra headers), and **LiteLLM + OIDC + PKJWT**: the same gateway behind an OIDC authorization server, reached with an
  access token from the client credentials grant and a `private_key_jwt` assertion, from a PKCS#12 certificate
  in base64 or a credentials JSON (auto-detected), speaking the OpenAI or the Anthropic API; the token URL is
  optional: left empty, the signed JWT is sent directly as Bearer) are per user and
  **shareable with other users**. Every subscription can carry optional extra HTTP headers (a gateway key, a
  tenant or tracing header...) sent with each request to the model, never to the OIDC token endpoint; the
  authentication headers set by cwmerch can't be overridden and the values are write-only (a collapsible table in the form,
  each header added or edited in a small window, values shown masked). A **Test the connection** button sends one
  minimal request to the model with the form's values (unsaved, `POST /v1/ai/connections/test`): success toast with
  the HTTP code and the duration, a troubleshooting console (HTTP code, endpoint, step `token`/`model`, cid, body)
  on a failed test or save, and the request to reproduce (curl + raw for Postman; the API key and the headers'
  values as placeholders, the OIDC Bearer in clear). Failed tests and saves are logged and notified on Discord and Slack,
  secrets masked. When a chat prompt fails upstream (the model or the OIDC token endpoint answered an error, or a
  network error / timeout), the 502 (`detail` = troubleshooting console) also carries `request` (or `token_request`)
  — the call that failed as actually sent, every secret replaced by `*******`: key headers, extra headers' values,
  a `?key=` in the URL, and in the body the per-prompt ai-agent tool key, Bearer values, secret-named JSON fields of
  the tools payload and any occurrence of the subscription's secrets. The chat (and the storefront chatbot, for a
  signed-in shop manager only) shows it under the troubleshooting console in a collapsible **Request to
  reproduce** console (curl + raw for Postman, copy button). Returned to the prompt's caller only: never logged nor
  sent to Discord and Slack.
* **Visitor chatbot** (option, off by default, AI subscriptions page): a chat box on the storefront where
  visitors ask about the catalogue (search, prices, stock, promotions). It answers with the first AI
  subscription an administrator owns, under its own skill, with a read-only tool limited to the public
  `/v1/shop/*` catalogue endpoints. Every question costs tokens: each IP is limited to
  `CWMERCH_VISITOR_CHAT_MAX_PROMPTS` (default 1) per `CWMERCH_VISITOR_CHAT_WINDOW` (default `10m`); signed-in
  shop managers and administrators aren't limited.
* **CWCloud AI adapter**: `POST /v1/ai/cwcloud/adapter` lets CWCloud use cwmerch's assistant as a CWAI
  external adapter.
* **Accounting exports** for the accounting department: *chiffre d'affaires* (turnover), *balance* and
  *grand livre* (general ledger) as JSON or PDF — also available to the AI assistant as tools.
* **Discord and/or Slack notification on every user action**, plus errors and emails.
* **OpenTelemetry** logs, metrics and traces (OTLP gRPC/HTTP) and **Prometheus** metrics (`/metrics`).
* **Swagger UI** at the API root `/`, generated from the router (`/openapi.json`) with request payloads
  and query parameters.
* **SEO**: server-rendered `<head>` (title, description, canonical, Open Graph, Twitter cards, JSON-LD
  Product/Breadcrumb/Organization) for the home, shop, category and product pages, `sitemap.xml`,
  `robots.txt`. Since 1.4.144 every page carries the tags all the social networks read (Facebook, LinkedIn, WhatsApp, Pinterest, Messenger, Telegram, Discord, X): `og:site_name`, `og:image` with its `secure_url`, type and alternative text, `og:locale` and one `og:locale:alternate` per other language of the shop, `twitter:site` (Settings > SEO) and `twitter:image:alt`, with the product's price and availability on a product page and the dates on an article. The descriptions are the SEO ones unless a social description is set. With no image of its own, a page is shared with the default sharing image, else the logo, else the first banner slide, else the favicon (an SVG or ICO file is skipped: the networks don't show them; the favicon gets X's small card); the HTML also carries the shop's favicon and its primary colour as `theme-color` (Discord's embed colour).
* **MCP server** (`POST /v1/ai/mcp`): the assistant's tools and skills for an external LLM, with the same API keys and JWT.
* **External prompt** (AI assistant > External prompt, `GET /v1/ai/prompt-template`): the beginning of a prompt to paste in any chat, which
  can then use the shop through the MCP server with plain HTTP requests, without any MCP configuration (24-hour API key, renewed each time).
* **[Newsletter](#newsletter)**: mailing lists (the customers' one is automatic), campaigns sent spaced out, drivable by AI agents.
* **Pages and blog**: WordPress' pages and posts read and edited in place (same addresses, SEO data, images,
  categories), Divi / Elementor / WPBakery contents converted to HTML, an editor that keeps the layout, links to
  products and categories, "Pages" and "Blog" icons in the header. Since 1.4.155 its images are laid out
  without HTML: a click on an image sets its size (small, medium, large, full width, or a free width), alignment
  (left or right with the text around it, centered), margins, corners, caption, link, file (replaced from the
  media library) and alternative text; a **Photo gallery** block (2 to 5 columns, spacing, square crop, photos
  added or removed) and an **Image + text** block (image left or right, its width, vertical alignment). Written in
  WordPress' block markup (`wp-block-image`, `wp-block-gallery`, `wp-block-media-text`), so a WordPress still
  running shows them too, styled by `--cwmerch-img-*`, `--cwmerch-caption-*`, `--cwmerch-gallery-*` and
  `--cwmerch-media-text-*` CSS variables.
* **Category visibility** (Products menu): every category as a tree with an on/off switch for the storefront
  (a hidden category hides its subcategories); empty categories are hidden automatically, like WooCommerce.
  Out-of-stock products always come last in the storefront's listings and search results.
* **Product order of a category** (since 1.6.8, Products > Categories > the list button or "Order the products" in the
  category's form): the category's products, its subcategories' included, ordered by drag and drop or with arrows. Each
  category has its own order, kept in its term meta (`_cwmerch_product_order`, WooCommerce untouched). It applies to the
  default sorting of the category's page and to the sections set to "Shop order"; the other sorts don't change. Without
  one, the order stays WooCommerce's (`menu_order`, then name). New products come last, an unpublished or out-of-stock one
  gets its place back afterwards, and one removed from the category leaves the order without moving the others.
* **Appearance**: shop name, logo, favicon, home banner slides, 8 colour themes (classic, garden, rose,
  ocean, sunset, midnight, minimal, luxury), fonts, corner radius, announcement bar, announcements (since 1.5.12 each one a card in the page, a full-width banner under the header or a popup window — modal switch in the list — with an optional image, call-to-action button, start and end dates, popup delay, and sizes / spacing for computers and phones), home sections (incl. a **FAQ** since 1.4.153: the questions of a page's FAQ block — a plain `<details>` list WordPress shows too, edited in the page editor's "Add a FAQ" list (add, edit, remove, reorder, open by default) — all or the first N with a link to the page, the page getting the FAQPage structured data, styled with the `--faq-*` variables on `.cwmerch-faq`; "Products of a category" showcases: own
  title, category with its subcategories, count, order, in stock only), social
  links and **custom CSS**. Each colour and font is resolved field by field: the admin's **override**
  (cwmerch settings), else **Divi** (theme options `et_divi`, global colours `et_global_data`), else the
  **child theme** when one is active (its customizer `theme_mods_<child>`, its Additional CSS and its
  `style.css`, fetched from WordPress in the background and kept in cwmerch's settings so it survives the
  WordPress shutdown: brand CSS variables, body / header / footer / buttons / links rules), else
  **WooCommerce** (email colours changed from its defaults), else **WordPress** (block theme global styles
  or classic theme customizer), else the blue classic theme. The editor shows every inherited value as the
  placeholder of its field, with its source; only the overrides are saved (nothing detected is ever written,
  so several API instances never race), so the shop stays editable once Divi or WordPress are decommissioned.
  The **logo** follows the same order (Divi's `divi_logo`, the child theme's `custom_logo`, WooCommerce's
  email header image, WordPress' `custom_logo` / `site_logo`), and only an `https://` URL is taken. The
  **favicon** defaults to WordPress' site icon (since 1.6.6 `/favicon.ico` and `/apple-touch-icon.png` serve the shop's
  icon too, made from the favicon, else the logo; cwmerch's only when the shop has neither), and the page **background image** (with its size, repeat,
  position and scrolling) to the child theme's (customizer or `body` CSS), else the theme's customizer.
  Read best-effort: missing options, tables or columns are ignored.
* **Forgotten password** and **contact form** (CWCloud `contactreq`).
* **Languages**: English, French and **Arabic** (right-to-left layout) for the storefront, the customer
  account, the back office, the emails and the AI assistant; the shop chooses which languages it offers
  and its default one (*Settings → Shop*), and since 1.4.146 the flag each language shows in the language menu
  (any country; 🇬🇧 🇫🇷 🇹🇳 by default). PDF exports (invoices, accounting) stay in English or French.
* **Public shop switch**: turn the storefront off and use cwmerch as an internal information system
  (back office, accounting, AI), with sign-up closed if wanted.
* **Online payments** with pluggable adapters: **Stripe** (PaymentIntent + Stripe.js, signed webhook),
  **Konnect**, **Flouci** and **ClicToPay** (hosted payment pages, verified with the provider), configured from
  the administration with credentials sealed in the database. Without any payment partner, checkout gives
  the customer an **order number** and requires a **phone number** so the shop calls back to confirm.
* **Invoices** from an editable **Markdown / Go template** rendered to PDF, numbered without gaps, with
  **VAT** and/or **timbre fiscal** (fiscal stamp), and defaults per country from an editable **decision
  table** keyed by ISO country code (AE, AU, BE, CA, CH, CI, CM, DE, DZ, EG, ES, FR, GB, IT, LU, MA, NL,
  PT, SA, SN, TN, US and a fallback).

## Architecture

| Path | What it is |
|---|---|
| `cwmerch-api/` | Go API (chi, database/sql + MySQL driver). `internal/woo` is WooCommerce's storage, `internal/store` cwmerch's own tables, `internal/handlers` the HTTP layer. |
| `cwmerch-ui/` | React (Vite, TypeScript): storefront, customer account, back office and AI assistant. |
| `cwmerch-db/` | Flyway migrations: `V1` the WooCommerce schema, `V2` cwmerch's `cwmerch_*` tables, `V3` WooCommerce's default options and terms. |
| `.docker/nginx/` | The UI's nginx config (SPA, SEO pages loaded from the API's public URL) and entrypoint (`envsubst`). |
| `docs/API.md` | Overview of the API (the exhaustive reference is the generated OpenAPI). |
| `ci/` | Delivery: builds and pushes the `cwmerch-api` and `cwmerch-ui` images to the registry. |

## Quick start (Docker Compose, fresh install)

```bash
git clone https://gitlab.cwcloud.tech/oss/cwcloud/cwmerch.git && cd cwmerch
cp .env.example .env        # set JWT_SECRET (openssl rand -base64 48) and the passwords
docker compose up -d --build
```

* Shop: http://localhost:3000 — the **first account registered becomes the administrator**.
* API and Swagger UI: http://localhost:8080 (`/openapi.json`, `/metrics`).

The compose file starts MySQL 8.4 (or PostgreSQL 17 with `DB_TYPE=postgres` and
`COMPOSE_PROFILES=postgres` in `.env`), runs the Flyway migrations, then the API and the UI.

The images are published on `rg.fr-par.scw.cloud/cwmerch-eesgg6` (`cwmerch-api`, `cwmerch-ui`,
tagged with the version, `version-sha` and `latest`): to pull them instead of building,

```bash
docker pull rg.fr-par.scw.cloud/cwmerch-eesgg6/cwmerch-api:latest
docker pull rg.fr-par.scw.cloud/cwmerch-eesgg6/cwmerch-ui:latest
```

or `docker compose pull api ui && docker compose up -d` (`VERSION=1.4.0` in `.env` pins a version,
`REGISTRY` overrides the registry).

## Database

cwmerch uses WordPress' table prefix (`DB_TABLE_PREFIX`, default `wp_`). The migrations use the Flyway
placeholder `${table_prefix}` (`-placeholders.table_prefix=wp_`).

### Fresh install

Nothing to do: the `flyway` service applies (from `cwmerch-db/mysql` or `cwmerch-db/postgresql`, following
`DB_TYPE`) `V1__woocommerce_schema.sql` (the WordPress 7.1 + WooCommerce
11.3 schema), `V2__cwmerch_tables.sql` and `V3__woocommerce_defaults.sql`.

### Alongside an existing WooCommerce instance

The WooCommerce tables already exist, so V1 must be **marked as applied** instead of being run:

1. **Back up the database.**
2. Create Flyway's history table with V1 recorded (checksum `1318371643`, the same whatever the prefix):

   ```bash
   mysql -h <host> -u <user> -p <database> < cwmerch-db/init-existing-instance.sql
   ```

   The script creates `flyway_schema_history` exactly as Flyway 10 does, then:

   ```sql
   INSERT INTO `flyway_schema_history`
     (`installed_rank`, `version`, `description`, `type`, `script`, `checksum`,
      `installed_by`, `execution_time`, `success`)
   SELECT 1, '1', 'woocommerce schema', 'SQL', 'V1__woocommerce_schema.sql', 1318371643,
          SUBSTRING_INDEX(USER(), '@', 1), 0, 1
   FROM DUAL
   WHERE NOT EXISTS (SELECT 1 FROM `flyway_schema_history` WHERE `version` = '1');
   ```

3. Point `.env` at the WordPress database (`DB_HOST`, `DB_NAME`, `DB_USER`,
   `DB_PASSWORD`, `DB_TABLE_PREFIX`) and run the migrations: V2 only **adds** cwmerch's `cwmerch_*`
   tables, V3 only adds the default options and terms that are **missing** (it never overwrites a value).

   ```bash
   docker compose up flyway
   ```

4. Start cwmerch without the bundled database: `docker compose up -d api ui`.

The MySQL user needs `SELECT, INSERT, UPDATE, DELETE` on the WordPress tables, plus `CREATE, ALTER,
INDEX, REFERENCES` for the migrations. MariaDB works with the same JDBC URL
(`jdbc:mysql://host:3306/db?allowPublicKeyRetrieval=true&useSSL=false`).

**Images**: cwmerch is stateless and writes nothing to a filesystem. The images uploaded from the back office
are stored in the database (`cwmerch_media`), or in an S3-compatible bucket with `CWMERCH_MEDIA_STORAGE=s3`
(`cwmerch_media_objects` then maps each file to its object), and served by the API at `/v1/files/{id}/{name}`
either way; they still get their attachment post, so WordPress' media library lists them. The images not
copied yet are served by the former WordPress (`CWMERCH_WORDPRESS_URL`, else WordPress' `siteurl` option
when it isn't cwmerch's address) and copied into the database from Appearance ("Copy everything into the
database", or "Re-import" per image): a copy always wins over the address it came from, so the WordPress
site can then be switched off, only its database is needed. The images written in the content
(descriptions, announcements, social images) are copied too and served from their copy (the stored HTML is
left as is). The admin menu's **Media library** (since 1.4.154) shows every image of the shop (WordPress' own media library, shared with a WordPress still running): searched (title, file, alternative text), filtered by dates (from / to, since 1.4.158), type and folder, sorted; several uploaded at once (drag and drop, into the current folder); each one opens on its preview, file, type, dimensions, weight, date and address, with its title, alternative text and folders editable and the list of where it is shown (product image or gallery, page or post text, category thumbnail, appearance, WordPress' icon or logo); one nothing shows can be deleted (a WordPress upload's file stays on WordPress' disk). Folders (a taxonomy of their own, `cwmerch_media_folder`: no table added) are created, renamed and deleted there, and selected images filed in one at once. Every image field (pages, posts, products and their gallery, variations, categories, appearance, social images) and the editors' image button open the same picker: the library to reuse an image already uploaded, or an upload. Its sub-menu "Re-import WordPress images" lists every image left, with a "Re-import" button Since 1.4.158 it shows the products' 3D models too (`.glb`, attachments of type `model/gltf-binary` created when a model is added, and once for the models added before): their preview image or a box with the product pages' "3D" badge, the 3D viewer in their window, the products showing them; the type filter offers PNG, JPEG/JPG, GIF, SVG and GLB 3D with their MIME types (and the other types found). The image pickers still list images only.
per image and "Re-import everything", lets you download from another WordPress address, and "Download the
imported images again" re-downloads every image already copied from its source (WordPress, Shopify, any
address) as many times as needed while that source is online: each file keeps its id, so the shop shows the
new image. Its "Storage" panel moves every file to S3 or back into the database. Since 1.4.143 a file nothing shows any more is deleted (from the database or the bucket): a 3D model removed from its product, an appearance image replaced or removed (logo, favicon, background, slides, section images, with its media library entry). While the former WordPress still runs on the same database, a file stays as long as anything may show it, whoever wrote the reference: its address anywhere (contents, metadata, options, cwmerch's settings) or its attachment's id (featured image, product gallery, category thumbnail, ACF fields, site icon, theme logo, image blocks and galleries); a copy of a WordPress upload is never deleted.

**Several instances**: the shop's data is in the database (or S3), so the API and the UI scale out behind a
load balancer, with no other dependency. Settings > Infrastructure (administrators) sets the S3 bucket and
where the AI assistant's files go (`disk` or `s3`); every field there wins over its environment variable.
What the instances must agree on is in the database too: the locks of the long back-office tasks (image
re-import, move to S3, WebP conversion, clone, Shopify, PrestaShop, Odoo, Magento and WooCommerce imports, search and replace) in `cwmerch_locks`, the
visitor chatbot's per-IP limit in `cwmerch_rate_limits`, and a payment is applied once: the order's row is
locked (`SELECT ... FOR UPDATE`) while its status changes, so a webhook and the customer's return handled by
two instances at the same time don't reduce the stock or send the emails twice. The progress of a long task
is shown by the instance running it, and a Shopify OAuth connection lives on the instance that made it:
route `/v1/admin/` to one instance (or use sticky sessions) if you want those exact.

**Passwords**: customers keep one password for both. cwmerch reads every WordPress hash format and
writes WordPress 6.8+'s (`CWMERCH_PASSWORD_HASH=bcrypt`); set `phpass` if an older WordPress shares
the database.

See [cwmerch-db/README.md](cwmerch-db/README.md) for the details.

## API-only mode: an AI agent for WooCommerce

You don't have to replace WooCommerce to use cwmerch. With `CWMERCH_API_ONLY=true`, cwmerch
only serves its API: the **AI assistant** (and the CWCloud adapter), API keys, MFA, Google sign-in,
reports and the **accounting exports**, on your WooCommerce data. WordPress stays the shop and no UI
container is needed.

```bash
# after initialising Flyway's history as above
echo "CWMERCH_API_ONLY=true" >> .env
docker compose up -d flyway api
```

Sign in with your WordPress administrator or shop manager account (same email or username, same
password), add an AI subscription (`POST /v1/ai/connections/`) and chat (`POST /v1/ai/chat`) — or plug it
into CWCloud as a CWAI external adapter (`POST /v1/ai/cwcloud/adapter` with an `X-Api-Key`).

## Permalinks

Product, category, tag and shop pages have **the same addresses as on WordPress**: cwmerch reads
WooCommerce's permalinks (`woocommerce_permalinks`, including `%product_cat%` bases and hierarchical
categories) and the shop page slug, with WooCommerce's localized defaults (`/produit/…` on a French
WordPress). *Settings → Permalinks* edits them in the same option (WordPress rebuilds its rewrite rules).
Since 1.6.2 WooCommerce's default bases of the other languages work too (`/product/…`,
`/product-category/…`, `/product-tag/…`, `/shop` and `/produit/…`, `/categorie-produit/…`,
`/etiquette-produit/…`, `/boutique`): they redirect (301) to the shop's own address, the one of the
permalinks above, unless a WordPress page or post is at that path. A shop in Arabic keeps the English
addresses (`/product/…`).
Since 1.6.13 Shopify's addresses are redirected (301) the same way, for a shop that moved from it:
`/products/x` and `/collections/y/products/x` to the product, `/collections/y` (with or without a tag
filter) to the category, `/collections` and `/collections/all` to the shop page. The product's or the
category's slug must be Shopify's handle, as the Shopify import writes it; a product renamed in WordPress
or cwmerch is still found by its former slug, a category is not. Since 1.6.14 `/pages/x` too, to the
published page with that slug (or former slug), and `/pages/contact` to `/contact`; the Shopify import
doesn't bring the pages, so give those written here the slug they had on Shopify.
The UI resolves the paths dynamically. The API's SEO renderer (`/v1/seo/html?path=…`), `/sitemap.xml`
and `/robots.txt` are served publicly by the API; the UI's nginx loads them under its own address from
the API's **public** URL (`CWMERCH_API_URL`, the browser's one), so every non-file, non-app path is
rendered by the API, with a fallback to the plain SPA shell when the API is unreachable. The API fetches
the UI's `index.html` from the UI's public URL (`CWMERCH_UI_URL`). Both URLs must therefore be reachable
from the containers (with `localhost` URLs, as in the default compose, the SEO pages fall back to the SPA).
Since 1.4.160 a product page's HTML also carries its content in the app's mount point (`<div id="root">`):
name, short description, description, product fields (folded sections and both tabs included) and
attributes, so search engines and "view source" see the text without running the app; the storefront
replaces it when it starts. The tabs of the product page keep the description and additional
information panels in the page (`hidden` when not selected).
Since 1.4.161 the shop, category and tag pages do the same: their title (H1), the whole description
and the products of the page asked for (`?page=N`, 12 per page) as links, with the pagination as
links; the storefront's pagination is made of real links too (`<a href="…?page=2">`, page 1 without
`?page`, a click still changes the page in place), and a listing's page 2+ is canonical to itself.
Since 1.4.166 the home page and the content pages do it as well: the home carries the banner's texts
and every home section in order (text and image-text sections rendered from their Markdown, features,
categories and products as links, displayed testimonials, the FAQ questions and answers), and the
WordPress pages, blog posts and the About/Terms pages carry their title (H1) and whole text.

## Emails and contact form

*Settings → Emails & contact (CWCloud)*: the CWCloud API key is stored in WordPress' `cwcloud-api-secret`
option, shared with the CWCloud WordPress plugin (it wins over `CWCLOUD_API_KEY`), with a test email
button. The contact form goes to a CWCloud contact form when an id is set, else it is emailed to the
recipient read from Contact Form 7 (or WordPress' admin email), editable from the same screen.

**Other providers** (SMTP since 1.4.149, Brevo and SendGrid since 1.4.150): without a CWCloud API key, every email
(contact form, order, invoice and account emails) goes out through the first one set, by priority
**cwcloud > brevo > sendgrid > smtp**. They are set on the same screen (*Settings → Emails & contact*): the Brevo and
SendGrid API keys and the SMTP server (server, port, security `starttls` / `tls` / `none`, username, password), the
keys and password sealed with `CWMERCH_SECRET_KEY`, plus an optional sender address (one verified at Brevo / SendGrid,
or the SMTP account's); else from `CWMERCH_BREVO_*`, `CWMERCH_SENDGRID_*`, `CWMERCH_SMTP_*`. Brevo and SendGrid are
called on their HTTP APIs (`POST /v3/smtp/email`, `POST /v3/mail/send`) as comwork-cloud-api's adapters do, the
recipients deduped across to / cc / bcc. Without CWCloud there is no CWCloud contact form: messages are emailed to the
form's recipient (the visitor in *Reply-To*), and the emails sent without a sender go from the shop's sender address.
The test email says which way it went and, on failure, the provider's answer.

## Newsletter

cwmerch's own newsletter, after WordPress' MailPoet (Administration > Newsletter, `/v1/admin/newsletter`; since 1.6.0),
sent through the email transport the shop already uses (CWCloud, else Brevo, SendGrid or SMTP, see
[Emails and contact form](#emails-and-contact-form)); without one, no campaign can start.

* **Lists**: two are built in. *Customers* fills itself with the customer accounts and the guest orders' addresses (every hour and
  before each campaign sent to it; the "keep the customers list up to date" setting). *Newsletter* gets the sign-ups of the
  storefront footer's form (off by default). Any other list is filled by hand or by pasting addresses.
* **Subscribers**: one row per address. Each email carries its recipient's unsubscribe link (`/v1/newsletter/unsubscribe`, a page
  with a button: mail scanners open every link). An unsubscribed address gets no campaign any more, and neither the customers sync
  nor an import subscribes it again.
* **Campaigns**: a subject, a preview text, an HTML content (`{first_name}`, `{last_name}`, `{email}`, `{site_title}`, `{site_url}`
  filled per recipient) under the shop's logo and a banner of its main colour (Appearance; another
  banner colour can be set; an SVG logo, which mail clients don't show, is replaced by the shop's name); preview, test email, send now or at a date, pause, resume, cancel, duplicate.
* **Attachments** (since 1.6.3): up to 5 files and 7 MB together per campaign, sent with every email (CWCloud, Brevo, SendGrid and
  SMTP). The limits are what every transport takes: CWCloud's API refuses a request over 10 MB (base64 adds a third) and Brevo any
  other extension than its own list (so no program, script, HTML or WebP). The files are private (table `cwmerch_mail_attachments`:
  only the back office reads them), are copied with a duplicated campaign and go with a deleted one.
* **Spreading**: starting a campaign queues one row per recipient (`cwmerch_mail_queue`); a background job sends them one by one, with a
  random gap, within the *emails per minute / hour / day* settings (10 / 300 / 2000 by default, every attempt counts), so that the
  provider and the mailboxes don't take it for spam. A failed email is tried again 5 then 20 minutes later (3 attempts). With
  several API instances, one sends at a time (the database lock `newsletter.sender`). Without a sender address in its settings, it goes from the shop's "From"
  address, else the administration email (`admin_email`), else `CWMERCH_MAIL_FROM`.
* **AI agents**: the assistant and the [MCP server](#features) have the `cwmerch_newsletter` tool (lists, subscribers, campaigns,
  test, send, pause...; every write needs the user's agreement) and its guide, the resource `cwmerch://skills/newsletter`.

Tables: migrations `V18__cwmerch_newsletter.sql` and `V19__cwmerch_newsletter_attachments.sql`.

## PostgreSQL and clone data

**cwmerch runs on PostgreSQL too** (**PostgreSQL 11 or later**: the migrations' triggers use `EXECUTE FUNCTION`, unknown to PostgreSQL 10) — something WooCommerce users have dreamed of for years. Set
`DB_TYPE=postgres` (the port defaults to 5432) and run the `cwmerch-db/postgresql` migrations: the same
WordPress/WooCommerce + cwmerch schema, lowercase, text columns as `citext` so searches stay
case-insensitive. The API keeps a single set of queries, written in MySQL's dialect, and translates them
at the driver level on PostgreSQL (placeholders, quoting, `INSERT IGNORE` / `ON DUPLICATE KEY UPDATE` →
`ON CONFLICT`, `CAST`, `IF()`, JSON functions, `LastInsertId` → `RETURNING`). WordPress itself only runs
on MySQL/MariaDB: PostgreSQL is for shops run by cwmerch alone (or after leaving WordPress).

*Administration → Clone data* (WordPress administrators) copies all the shop's data between two
databases, in any direction — MySQL/MariaDB → PostgreSQL, PostgreSQL → MySQL, or the same engine:

* **Export**: the main database into a target one; **Import**: a remote database into the main one.
* Both must be migrated (same Flyway version); *Test the connection* compares them first.
* The destination may already hold data: **Overwrite** (default) upserts by primary key, replaces rows
  clashing on another unique key (option name, invoice number…) and replaces the metadata of the posts,
  orders, users… the source has; **Skip** only adds the missing rows.
* Tables are copied parents first (foreign keys) in keyset-paginated batches; zero dates, a different table
  prefix (`<prefix>user_roles`, `<prefix>capabilities`…) and PostgreSQL identity sequences are handled.
* Images (`wp-content/uploads`) are not in the database: copy that folder too. Back up the destination first.
* The destination's [preprod mode](#preprod-mode) is its own: the source's is never copied. *Destination's
  preprod mode* keeps it (default), turns it on (the usual choice when copying the live shop to a preprod)
  or off (`"preprod": true|false` in the API).

API: `GET /v1/admin/clone`, `POST /v1/admin/clone/test`, `POST /v1/admin/clone`, `GET /v1/admin/clone/job`
(see [docs/API.md](docs/API.md)). The AI assistant can run it too (test, then your explicit yes).

## Shop switch: cwmerch as an internal information system

*Administration → Settings → Shop*: with the public shop off, the storefront endpoints answer 403
(`errors.shopDisabled`) and the UI shows a "closed" page with your message; sign-in, the back office, the
accounting exports and the AI assistant keep working. Customer registration can be closed too, and the
footer's "Powered by cwmerch v<version>" (linking to the CWCloud tutorial) can be hidden.

## Preprod mode

*Administration → Settings → Shop → Preprod mode* (since 1.5.0) reserves the whole storefront to the shop's
administrators (WordPress administrators and shop managers), to prepare or check a shop before opening it:

* signed out, every page shows the sign-in screen only (no sign-up); any other account gets a 403 page;
  administrators browse the shop as usual, with a "Preprod mode" banner, and the back office is unchanged;
* the storefront API (catalogue, pages, blog, cart, checkout, orders, contact, sitemap) answers 401
  `errors.preprodSignIn` signed out and 403 `errors.preprod` for any other account; the settings, the
  appearance and the custom CSS stay readable (they draw the sign-in screen);
* nothing is indexed: `robots.txt` is `Disallow: /`, the server-rendered pages carry no content and are
  `noindex` (`X-Robots-Tag` too).

The switch is the `preprod` field of `PUT /v1/admin/shop-config` (the same endpoint as the shop switch),
read publicly in `GET /v1/shop/settings`. The AI assistant and the [MCP server](#features) have a
`cwmerch_preprod` tool to read and switch it (after your explicit yes). Every import can turn it on before
importing (*Put the shop in preprod mode before importing*, `"options": {"preprod": true}`), so visitors
never see a half-imported catalogue; a database clone keeps the destination's own switch unless told
otherwise.

## Online payments

*Administration → Settings → Payments → Online payments*. Each provider is an adapter
(`cwmerch-api/internal/payments`: `Adapter` interface, one file per provider), so adding another payment
system is one more adapter.

| Provider | Credentials | Webhook to register at the provider | Currencies |
|---|---|---|---|
| Stripe | publishable key, secret key, webhook signing secret | `<API URL>/v1/payments/stripe/webhook` (`payment_intent.succeeded`, `payment_intent.payment_failed`) | any |
| Konnect | API key, wallet id (sandbox or production) | sent automatically with each payment (`<API URL>/v1/payments/konnect/webhook`) | TND, EUR, USD |
| Flouci | public key, private key | sent automatically with each payment (`<API URL>/v1/payments/flouci/webhook`, signed) | TND |
| ClicToPay (SMT, Tunisia) | API login and password (test or production) | none: pending payments are re-read every 5 minutes, see [the ClicToPay page](https://www.cwcloud.tech/docs/tutorials/cwmerch/click-to-pay) | TND, EUR, USD |

Credentials are sealed with `CWMERCH_SECRET_KEY` (AES-256-GCM) before being stored; they can also come
from the environment (`STRIPE_SECRET_KEY`, `KONNECT_API_KEY`, `FLOUCI_PRIVATE_KEY`…). An order paid online
stays *pending* until the provider confirms the payment (webhook, or the customer coming back to
`/checkout/payment/{id}`), then moves to *processing* with the provider's transaction id — and the usual
WooCommerce emails.

**No payment partner configured**: the checkout requires the customer's phone number, the order is placed
*on hold* and the customer gets the order number with a "we will call you to confirm" message.

**Checkout address fields and phone check** (since 1.4.162, *Settings → Checkout fields*): the standard
fields of the billing and delivery addresses (first name, last name, company, country, address lines,
postcode, city, state, email, phone) can be reordered, hidden when optional, made required or optional and
renamed (`address` in `GET`/`PUT /v1/admin/checkout-fields/`; the email and the country stay asked and
required, the state is required when the delivery is limited to some states, the phone when the order is
confirmed by phone). The server checks the same requirements. The phone check is *basic* (8 to 15 digits)
or *international* (`phoneValidation`), for both the billing phone and the delivery address's phone: each
must exist in the billing country or, when the delivery goes to another country, in the delivery one, or in
any country when written with its `+code` / `00code` (Google's libphonenumber rules, `github.com/nyaruka/phonenumbers`),
else `400 errors.invalidPhone` / `errors.invalidShippingPhone`. Every field has the CSS classes `address-field` and `address-field-<key>`,
the forms `address-form-billing` / `address-form-shipping`. The catalogue's sort options and default sort
are the `cwmerch_catalog_sorts` (none: all) and `woocommerce_default_catalog_orderby` options
(*Settings → Products*).

## Invoices

*Administration → Settings → Invoicing* (and *Administration → Invoices*):

* numbering `prefix + year + sequence` (or a continuous sequence), without gaps;
* tax mode: **VAT**, **timbre fiscal**, **VAT + timbre fiscal** or **none** (with the exemption mention,
  e.g. "TVA non applicable, art. 293 B du CGI"); the stamp can be charged to the customer at checkout
  (a fee line on the order);
* seller block (registration number such as SIRET / matricule fiscal, VAT number, IBAN), legal mentions,
  payment terms, footer;
* **"Apply country defaults"** fills all of this from the **decision table** (*Country defaults* tab:
  edit any country or add a missing one), optionally creating the standard VAT rate;
* the invoice is a **Go template producing Markdown** (the default one is shown in the editor with every
  variable, and can be previewed as PDF); an issued invoice is frozen (JSON snapshot + Markdown) and can
  be downloaded as PDF or Markdown, emailed with the PDF attached, and downloaded by the customer from
  their account; it can be issued automatically when an order is processing or completed.

## PrestaShop import

**Import other shops > PrestaShop** (admin menu, since 1.4.145) brings a PrestaShop shop (1.6, 1.7, 8 or 9) into cwmerch straight from its **MySQL / MariaDB database**: no module to install, no webservice key. Give the database's host, port, name, user (a read-only user, `SELECT` only, is enough), password and table prefix (`ps_` by default; they're in `app/config/parameters.php`, or `config/settings.inc.php` on 1.6), the TLS mode, and the shop's address, from which the files are downloaded. The database must be reachable from cwmerch's server. Everything is read from the database; only the files (product and category images, logo, favicon, slides) are downloaded.

**Test the connection** shows the version, the shop's name and currency (with a warning when it isn't yours: prices are taken as they are), its languages (pick the one to import), the shop to import when it is a multistore, how many categories, products, combinations, images, customers, orders, pages and blog posts it has (and which blog module), and the theme found. A connection that works is saved in the database (`cwmerch_settings`, the password sealed with `CWMERCH_SECRET_KEY`, never in clear; without that key nothing is saved), so a password left empty means the saved one; **Forget the connection** deletes it.

What is imported, each part can be turned off:

* **Theme**: the shop's name, logo, favicon, the image slider's slides (`ps_imageslider`, with their title, text and link), colours from the configuration and the home page's SEO title and description, each only where cwmerch has none set (everywhere with **Update the products already imported**)
* **Categories**: the category tree (Root and Home left out), with descriptions, images and SEO
* **Products**: name, descriptions (long and short), status, categories, manufacturer (as a *Brand* attribute), features (as attributes), tags, SEO, weight (converted to the shop's unit), stock and the current promotion for everybody (sale price); combinations become variations with their own price, reference, stock, weight and image. PrestaShop's prices are tax excluded: they are converted to WooCommerce's *prices entered with tax* setting with the default country's tax rate
* **Images**: downloaded from the shop's address (`img/p/…`, `img/c/…`) into the database or S3
* **Customers**: an account per email address with the latest address; customers of PrestaShop 1.7 and later keep their password (bcrypt hashes are read by cwmerch as they are), the others get a random one and choose theirs with **Forgot password**. Existing accounts (same email) are never modified
* **Pages and blog posts** (since 1.4.148): the CMS pages (*Delivery*, *Legal notice*…, with their position and status) and the posts of the blog module installed, found by its tables (smartblog, ph_simpleblog, prestablog, ybc_blog, everpsblog; the columns each version has are looked up), with their date, excerpt, category, cover, SEO title and description; the content's images (relative addresses made absolute on the shop's address) are copied into cwmerch with **Images**. A page or post is marked with its origin (`prestashop:<host>/<database>#cms<id>`, `#<module><id>`) and found again by it only: an existing page at the same address is never replaced (the new one's address gets a suffix); run again, it is updated with **Update the products already imported** (an identical one is left as is), skipped otherwise
* **Orders** (since 1.4.147, off by default): the past orders as they were recorded, never recomputed: date (from the shop's time zone), currency, lines (linked to the imported product and its variation; a product deleted since keeps its name and reference), vouchers, shipping with its carrier, taxes by rate, totals, payment method (wire, cheque and cash on delivery become `bacs`, `cheque`, `cod`), transaction id, the customer's message, billing and delivery addresses, and the customer's account found by email (a guest otherwise). The status is translated (cancelled, refunded, payment error → failed, shipped or delivered → completed, paid → processing, awaiting payment → on hold) and its history added as dated notes, with the PrestaShop reference. Nothing else happens: no email, no stock change, no payment; WooCommerce's reports include them. Each order is marked with its origin (`prestashop:<host>/<database>#order<id>`): run again, it is updated with **Update the products already imported**, left as is otherwise. Credit slips (partial refunds) and PrestaShop's invoices are not imported

**On a shop that already has products** (by hand, a WordPress, a Shopify import, another PrestaShop), ids never collide: every imported product is marked with its origin (`_cwmerch_import_source` = `prestashop:<host>/<database>#<id>`) and an import run again finds its products by that mark only. A product with the same slug or SKU that this import didn't make is never taken over: a new one is created (its slug gets a suffix, a SKU already used is left empty and listed in the problems), and a Shopify import never takes over a PrestaShop one either. Running it again writes nothing for a product that is already identical (**identical**). One import from another shop (Shopify or PrestaShop) runs at a time; the import runs in the background with its progress and problems, and is audited (`prestashop.imported`).

## Shopify orders

**Import other shops > Shopify > CSV exports** (since 1.6.9) also takes Shopify's orders export (*Orders > Export*), alone or with the other files. The orders are written as they were: date, currency, products, discounts, shipping, taxes, totals, payment method, notes, billing and delivery addresses (names, email, phone). No email, no stock change, no payment; the reports include them.

* **Number**: the Shopify number (`#1001`) is kept as `importRef`, shown under cwmerch's own number and found by the order search. It also marks the order (`shopify:#order1001`): imported again, an order is updated with **Update the orders already imported** (status, amounts, addresses, lines: changes made in cwmerch are replaced), left as is otherwise
* **Status**: cancelled or voided → cancelled, refunded → refunded, fulfilled → completed, paid or cash on delivery → processing, anything else unpaid → on hold. Shopify's own statuses, tags, additional details and the amount refunded are kept as notes: a partial refund is a note, not a refund (the export doesn't say which products)
* **Customer**: the account with the same email, a guest otherwise. Import the customers before the orders, or with them
* **Products**: the export has no product id. A line is linked by SKU, else by name (`Title`, or `Title - Red / M` with its variation). When nothing matches for sure (product gone, name shared by two products), the line keeps its name, quantity and price without a link
* **File**: as Shopify made it. One saved again by a spreadsheet may have its dates rewritten: those orders are skipped, with a warning

## Odoo import

**Import other shops > Odoo** (admin menu, since 1.4.163) brings an Odoo shop (eCommerce / `website_sale`, Odoo 16 and later)
into cwmerch, two ways, in two tabs:

* **Database**: an Odoo installed on the client's own server, read straight from its **PostgreSQL database** (`SELECT` only, in
  read-only transactions; a read-only user is enough: the credentials are those of `odoo.conf`), plus the website's address the
  images are downloaded from. Odoo 16 or later (translated fields are `jsonb`).
* **API**: Odoo's external API (JSON-RPC `/jsonrpc`: `common.authenticate`, then `object.execute_kw` `search_read`) with the
  login and an **API key** of an administrator (*Settings → Users → Account Security → New API Key*); it also works with
  **Odoo Online** (odoo.com), where the database can't be reached. The database name may be left empty when the server lists a
  single one.

Both read the same rows (package `internal/odoo`: one reader, two backends) and mark what they import the same way
(`odoo:<database>#<id>`, `#order<id>`, `#page<id>`, `#post<id>`), so one can switch from one tab to the other without
duplicates. A connection that works is saved per mode (the password or API key sealed with `CWMERCH_SECRET_KEY`).

* **Categories**: the website's categories (`product.public.category`) with their tree, description and image (without
  `website_sale`, the internal product categories)
* **Products** (sellable, active): name, eCommerce description, sale description (short), SEO, tags, published or draft, the
  *compare to* price as the regular price, sale tax (a tax-included Odoo price is converted), weight (kg or lb), variants from
  the attributes with several values (price extras, internal reference as SKU, barcode, stock of storable products in internal
  locations, *continue selling* when out of stock, variant image); attributes with a single value or *never create variants*
  become attributes (features). The product's slug is its SEO name, else its name; **Only these products** also takes Odoo
  addresses (`/shop/desk-9`)
* **Images**: the main one, the extra ones (`product.image`) and each variant's, from `/web/image/<model>/<id>/<field>`:
  only those the website's visitors can see (published products)
* **Customers**: partners with an email that bought, signed up on the website (portal users) or are marked as customers, not
  the shop's own users or company; once per email, with their address and tags. Odoo passwords can't be kept: customers get a
  random one and choose theirs with **Forgot password**
* **Pages and blog posts**: the website's own pages (home, contact, shop, blog left out), the inside of their `#wrap` block
  without QWeb's tags and attributes, and the blog posts with their cover, blog (as category), excerpt (subtitle) and SEO
* **Orders** (off by default): the confirmed or cancelled sales orders as they were (lines with their discount, reward lines as
  discounts, the delivery line as shipping, taxes by rate, totals, addresses, customer reference); completed once invoiced,
  processing otherwise, cancelled; quotations left out. No email, no stock change

The import runs in the background like the others (one import from another shop at a time) and is audited (`odoo.imported`).

## Magento import

**Import other shops > Magento** (admin menu, since 1.4.164) brings a Magento 2 shop (Magento Open Source, Mage-OS, Adobe
Commerce) into cwmerch straight from its **MySQL / MariaDB database** (package `internal/magento`): no extension to install.
Give the database's host, port, name, user (a read-only user, `SELECT` only, is enough) and password, all in `app/etc/env.php`
(`db` → `connection` → `default`), the table prefix (`db` → `table_prefix`, usually empty), the TLS mode, and optionally the
shop's address the images are downloaded from (Magento's configured base address when empty). Magento's REST API is not
used: it has no plain API key (an integration's token is a bearer only once an admin option allows it, else every call is
OAuth 1 signed; an admin token expires after 4 hours).

**Test the connection** shows the shop's name and currency, its **store views** (pick the one to import: its language, and its
website's products, customers and orders), and how many categories, products, variations, images, customers (and how many keep
their password), orders, pages and blog posts it has; bundle and grouped products are counted apart: they are not imported.
A connection that works is saved like the PrestaShop one (the password sealed with `CWMERCH_SECRET_KEY`).

* **Categories**: the categories under the store's root category, with their tree, description and image (a file name in
  `media/catalog/category/` or a `/media/…` path)
* **Products**: simple, virtual and downloadable products, and configurable ones with their children as variations (the
  configurable attributes as options, in their order and with their store labels; each child's price, special price, SKU, stock,
  weight and image; a disabled child is out of stock). The name, URL key (the slug), descriptions, SEO, categories, the
  manufacturer (as the brand), the attributes *visible on catalog pages on storefront* (as attributes), weight (kg or lb), the
  current special price (as the sale price, with its dates), the stock of the default source (quantity, managed or not,
  backorders) and the base image then the gallery (disabled images left out). EAV values are read for the store view, falling
  back to the default ones; Adobe Commerce's staging (`row_id`) is supported. Magento's prices are tax excluded unless *catalog
  prices include tax*: they are converted to WooCommerce's *prices entered with tax* with the default country's rate of the
  product's tax class. A product disabled or *not visible individually* comes as a draft
* **Images**: downloaded from `media/catalog/product/…` into the database or S3
* **Customers**: the accounts of the website (of every website when accounts are shared), once per email, with their default
  billing address and their group as a tag. They **keep their password**: the Magento hash is stored as `$magento$<hash>`
  (package `wppass`: MD5 and SHA-256 with their salt, Argon2id 1.3 as libsodium computes it, and the chains of an upgraded hash)
  and replaced with cwmerch's own on the customer's first sign-in
* **Pages and blog posts**: the store view's CMS pages (home, 404 and cookie pages left out; `{{media url}}` and `{{store url}}`
  resolved, widgets and Page Builder attributes removed) and the posts of a blog extension (Magefan, Mageplaza, Aheadworks:
  their columns are looked up) with their date, excerpt, categories, cover and SEO
* **Orders** (off by default): the website's orders as they were: lines (a configurable's parent row, with the chosen options,
  linked to the imported product and its variation), discount (coupon code), shipping, taxes by rate, totals, addresses,
  payment method (check / money order, bank transfer and cash on delivery become `cheque`, `bacs`, `cod`), the status (canceled,
  complete, closed → refunded, on hold, processing, pending) and the comments as dated notes. No email, no stock change

Everything is marked with its origin (`magento:<host>/<database>#<id>`, `#order<id>`, `#page<id>`, `#<blog><id>`; the store
view is not part of it): importing another store view later updates the same products, pages and orders in its language, but
categories are found again by their address, so those whose URL key is translated are created again. One import from another
shop runs at a time; it runs in the background and is audited (`magento.imported`).

## WooCommerce import

**Import other shops > WooCommerce** (admin menu, since 1.4.168) brings the content of **another WooCommerce shop** — a
WordPress + WooCommerce site or **another cwmerch shop** — into this one, straight from its database, **MySQL / MariaDB or
PostgreSQL** (package `internal/wooimport`). Give the database type, host, port, name, user (a read-only user, `SELECT` only,
is enough) and password (in `wp-config.php`, or a cwmerch shop's `DB_*` variables), the table prefix (`wp_` by default), the
`sslmode` (PostgreSQL) and, for a cwmerch shop whose images are kept in its database, its API address (found in the database
when empty: the images' `/v1/files/…` addresses). A WordPress site's images are downloaded from its `wp-content/uploads`.

Unlike the [database clone](#postgresql-and-clone-data), which copies the tables of a database of **this very shop** row by row
(same ids, same Flyway version), this reads the other shop with cwmerch's own WooCommerce store opened on its database and writes
through the importer of the other imports: **nothing already here is overwritten**, ids never clash, and importing twice changes
nothing. Importing this shop's own database is refused.

**Test the connection** shows the shop's name, address, WooCommerce version, whether it is a cwmerch shop, its currency, and how
many categories, products, variations, customers, pages and posts and orders it has; grouped and external products are counted
apart: they are not imported. A connection that works is saved like the others (the password sealed with `CWMERCH_SECRET_KEY`).

* **Categories**: product categories with their tree, description and image (*Uncategorized* left out)
* **Products**: simple and variable products (variations with their attribute values, price, sale price, SKU, stock, weight and
  image), descriptions, tags, categories, attributes (the non-variation ones as features), the gallery, the Yoast SEO title and
  description; a cwmerch shop's **product fields** (their values) and **3D models** too. Drafts stay drafts
* **Customers**: with their billing address; they **keep their password** (WordPress' `$wp$2y$`, bcrypt and phpass `$P$` hashes
  are checked by cwmerch as WordPress does)
* **Pages and blog posts**: as the other shop shows them (Divi pages converted, cwmerch's own version when it has one), with
  their excerpt, date, image, categories and SEO; not the pages a shop has its own screen for (cart, account…), nor
  password-protected ones
* **Orders**: as they were (HPOS or not): lines with the chosen options linked to the imported products and
  variations, coupons, shipping, taxes, totals, addresses, payment method, status and notes. No email, no stock change

**The rest of the shop** (since 1.5.1, completed in 1.5.2): the test also lists what else it found (`cwmerchData`: part →
rows), offered only for what exists; everything found is preselected (like everything above). Imported last, once the
categories, products, customers, pages and orders they refer to are there; running the import again adds nothing twice.

From any WooCommerce shop:

* **Settings**: the WordPress / WooCommerce options cwmerch uses (store name and tagline, currency and its format, store address,
  selling / shipping countries, taxes, stock, reviews, accounts, emails, every `woocommerce_*_settings` — payment methods,
  emails…); the terms page, posts page and default category relinked. Not the pages cwmerch has its own screen for, the
  versions, the order storage (HPOS), the theme. An option already set here is replaced only with *Update*
* **Coupons**: with their restrictions linked to the imported products and categories (a code already here: updated only with
  *Update*)
* **Taxes**: the tax classes and rates not already here
* **Shipping**: the shipping classes (and each imported product's), the zones with their regions and methods (class costs
  relinked); a zone already here (same name) is kept, the "rest of the world" methods are added when it has none
* **Reviews**: product reviews and their replies, with rating, verified flag, date, author and IP; the products' ratings
  recomputed

From another cwmerch shop, also:

* **Shop settings**: its `cwmerch_settings` documents — appearance (logo, favicon, banner, colours, home sections, main menu,
  custom CSS; its images copied here), shop, content, invoicing, payments, emails, checkout fields, delivery… — and its product
  fields, delivery states, currency labels and country defaults. Category and page ids (home sections, menu, footer/hidden
  pages, hidden categories) are linked to the imported ones (unknown ones dropped). This shop keeps its **preprod** switch,
  CWCloud tracker name, **next invoice number**, import credentials and infrastructure setting. Secrets sealed with the other
  shop's `CWMERCH_SECRET_KEY` (payment, email, API keys) can't be read: never copied (this shop's own value kept), the job warns
  how many to enter again
* **Accounts**: the accounts that aren't customers (administrators, shop managers…) with their role and password, then the
  extras (status, MFA, picture) of the accounts the import created, the API keys and the passkeys (usable when the shop keeps
  the same address). An account already here is never modified
* **AI subscriptions**: its AI providers (by name) and subscriptions, given to the same account (by e-mail), else to the
  administrator running the import, with their shares and the conversations
* **Invoices**: as they were (number, date), linked to the imported orders; an order that already has its invoice here keeps it
* **Media library**: every image and 3D model, unused ones too, in their folders

From another cwmerch shop, its files are **read from its database** (its `cwmerch_media`, like the database clone), never
downloaded: its `/v1/files/{id}/{name}` addresses (whatever host they name — the same shop may be moving to a new database;
the name must match) and the addresses it had copied (`cwmerch_media_sources`). They get this shop's ids and every link to them
is rewritten — pages, posts, products, settings (logo, banner…), announcements, testimonials, account pictures — including the
links of pages imported before (a *links* step), so the pages work again on their own. The **Media library** is its own part:
running it again brings only the images: the addresses the other shop had copied (its former WordPress' `wp-content`
images, still written in its pages) keep showing their copy here, and an imported product that has no image here, or shows another file than
its own (an address of the other database kept as it was: its number is another file here), gets its
images back (found by the product's import mark, the same one the import uses to find the product; a product that already has
images is never touched). A library image that can be read nowhere (the former WordPress switched off, no copy kept)
takes this shop's library file of the same name (WordPress' size and dedupe suffixes left out, the latest if several),
noted as a warning. For a cwmerch shop, the test shows its Flyway schema version instead of a WooCommerce version.
* **Announcements** and **testimonials**: the ones not already here (same content)
* **Audit trail and IPs**: the audit log (its entries marked `importedFrom`), the IP addresses seen per account, the IP ↔
  account links, the banned IPs and the IP locations

The [database clone](#postgresql-and-clone-data) copies every table as it is (only `cwmerch_locks` and `cwmerch_rate_limits`,
which belong to a running deployment, are left out).

Everything is marked with its origin (`woocommerce:<host>/<database>[/<prefix>]#<id>`, `#order<id>`, `#page<id>`). One import
from another shop runs at a time; it runs in the background and is audited (`woocommerce.imported`).

API: `GET /v1/admin/woocommerce/config`, `POST /v1/admin/woocommerce/test`, `POST /v1/admin/woocommerce/import`,
`GET /v1/admin/woocommerce/job`, `DELETE /v1/admin/woocommerce/credentials`. Import options: `categories`, `products`,
`images`, `updateExisting`, `customers`, `pages`, `orders`, `only`, `preprod`, `settings`, `coupons`, `taxes`, `shipping`,
`reviews`, and for a cwmerch shop `accounts`, `ai`, `invoices`, `media`, `announcements`, `testimonials`, `audit`.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `DB_TYPE` | `mysql` | `mysql` (also `mariadb`, `my`) or `postgres` (also `postgresql`, `pgsql`, `pg`, `psql`) |
| `DB_HOST`, `DB_NAME`, `DB_USER`, `DB_PASSWORD` | `localhost`, `wordpress`, `wordpress`, — | The (WordPress) database |
| `DB_PORT` | `3306` (MySQL/MariaDB), `5432` (PostgreSQL) | Database port |
| `DB_TABLE_PREFIX` | `wp_` | WordPress table prefix |
| `DB_SSLMODE` | `disable` | PostgreSQL SSL mode |
| `DB_POOL_SIZE` | `10` | Connection pool size |

The former `MYSQL_HOST`, `MYSQL_PORT`, `MYSQL_DATABASE`, `MYSQL_USER`, `MYSQL_PASSWORD`, `MYSQL_POOL_SIZE` and
`WP_TABLE_PREFIX` still work as fallbacks.
| `JWT_SECRET` | — (required) | Session token signing key |
| `CWMERCH_SECRET_KEY` | — | Seals payment credentials stored from the administration (`openssl rand -base64 32`) |
| `CWMERCH_ROOT_USERNAME` / `CWMERCH_ROOT_EMAIL` / `CWMERCH_ROOT_PASSWORD` | — | Root administrator: when all three are set, a background job creates this administrator when neither the username nor the email exists (never modifies an existing account) |
| `CWMERCH_ROOT_USER_CHECK` | `@hourly` | Cron expression of that check (5 fields or `@hourly`, `@every 30m`...) |
| `STRIPE_*`, `KONNECT_*`, `FLOUCI_*`, `CLICTOPAY_*` | — | Payment credentials from the environment (see `.env.example`) |
| `CWMERCH_API_URL` / `CWMERCH_UI_URL` | `http://localhost:8080` / `http://localhost:3000` | Public URLs |
| `CWMERCH_SHOP_URL` | UI URL | Storefront URL for permalinks, canonical links and the sitemap |
| `CWMERCH_CORS_ENABLED`, `CWMERCH_CORS_ALLOWED_ORIGINS` | off, `*` | CORS |
| `CWMERCH_ACTIVATION_MODE` | `auto` | New customer accounts: `auto`, `email` (confirmation link), `admin` (approval) |
| `CWMERCH_PASSWORD_HASH` | `bcrypt` | `bcrypt` (WordPress ≥ 6.8) or `phpass` |
| `CWMERCH_MEDIA_STORAGE` | `db` | Where new images' bytes go: `db` or `s3` (never a filesystem) |
| `CWMERCH_S3_ENDPOINT`, `CWMERCH_S3_REGION`, `CWMERCH_S3_BUCKET`, `CWMERCH_S3_ACCESS_KEY`, `CWMERCH_S3_SECRET_KEY`, `CWMERCH_S3_PREFIX`, `CWMERCH_S3_PATH_STYLE` | AWS, `us-east-1`, —, —, —, `cwmerch/media/`, `false` | S3-compatible bucket of `CWMERCH_MEDIA_STORAGE=s3` |
| `CWMERCH_WORDPRESS_URL` | WordPress' `siteurl` | Former WordPress, while online: serves the images not copied yet, and the re-import downloads from it |
| `CWMERCH_UPLOADS_DIR`, `CWMERCH_UPLOADS_URL` | — | Legacy: a `wp-content/uploads` folder shared with a WordPress on the same host (served at `/v1/media`, only the files it has), or its public URL |
| `CWMERCH_MAX_UPLOAD_SIZE` | `10485760` | Max image upload (bytes) |
| `CWMERCH_MAX_MODEL_SIZE` | `52428800` | Max 3D model (`.glb`) upload or download (bytes) |
| `CWMERCH_SHOPIFY_API_VERSION` | `2026-10` | Shopify Admin GraphQL API version of the Shopify import |
| `CWMERCH_API_ONLY` | `false` | API-only mode (no storefront/back-office routes) |
| `CWMERCH_OIDC_GOOGLE_CLIENT_ID`, `CWMERCH_OIDC_GOOGLE_CLIENT_SECRET` | — | Google sign-in (redirect URI `<API URL>/v1/oidc/google/callback`) |
| `CWCLOUD_API_URL`, `CWCLOUD_API_KEY` | `https://api.cwcloud.tech`, — | CWCloud email API |
| `CWCLOUD_CONTACT_FORM_ID` | — | CWCloud contact form (contact page) |
| `CWMERCH_MAIL_FROM` | `noreply@cwcloud.tech` | Default sender, only when the shop's "From" address (WooCommerce's email settings) is empty, whatever the transport |
| `CWMERCH_BREVO_API_KEY`, `CWMERCH_BREVO_API_URL` | —, `https://api.brevo.com/v3` | Brevo, when no CWCloud key is set (before SendGrid and SMTP; the shop settings' key wins) |
| `CWMERCH_SENDGRID_API_KEY`, `CWMERCH_SENDGRID_API_URL` | —, `https://api.sendgrid.com/v3` | SendGrid, when no CWCloud or Brevo key is set (before SMTP; the shop settings' key wins) |
| `CWMERCH_SMTP_HOST`, `CWMERCH_SMTP_PORT`, `CWMERCH_SMTP_SECURITY`, `CWMERCH_SMTP_USERNAME`, `CWMERCH_SMTP_PASSWORD`, `CWMERCH_SMTP_FROM` | —, `587` (`465` with `tls`), `starttls`, —, —, — | SMTP server, used when no CWCloud, Brevo or SendGrid key is set (the shop settings' server wins) |
| `DISCORD_TOKEN` | — | Discord webhook `{id}/{token}` (notification on every user action) |
| `SLACK_TOKEN` | — | Slack incoming webhook `T.../B.../...`, for the same notifications: with both, each one goes to both |
| `CWMERCH_OTEL_ENDPOINT`, `CWMERCH_OTEL_PROTO` | —, `otlp/grpc` | OpenTelemetry collector (`otlp/grpc` or `otlp/http`) |
| `CWMERCH_AI_DOWNLOAD_DIR`, `CWMERCH_AI_DOWNLOAD_TTL` | `storage`, `30m` | Files generated by the assistant (PDF exports) |
| `CWMERCH_AI_DOWNLOAD_STORAGE`, `CWMERCH_S3_AI_DOWNLOAD_PREFIX` | `disk`, `cwmerch/ai-downloads/` | Where those files go: `disk` or `s3` (the S3 bucket above, any instance serves them) |
| `CWMERCH_AI_TOOL_KEY_TTL_HOURS` | `2` | Maximum lifetime (hours) of the API key minted for the assistant's tools at each prompt (deleted as soon as the answer is done) |

UI container: `CWMERCH_API_URL` (public API URL for the browser) and `CWCLOUD_CONSOLE_URL`
(CWCloud console, default `https://console.cwcloud.tech`: the AI subscriptions' "Create a CWCloud
account" link opens `<url>/signup`). The build keeps the `${CWMERCH_API_URL}` and
`${CWCLOUD_CONSOLE_URL}` placeholders (`cwmerch-ui/.env.dist`) and the entrypoint replaces them with `envsubst`
in the built `.js`, `.css` and `.html` files at start, like comwork-cloud-ui. nginx also loads the SEO
pages, `/sitemap.xml` and `/robots.txt` from that same public URL.

## Development

```bash
docker compose up -d db flyway
```

```bash
cd cwmerch-api && DB_HOST=127.0.0.1 JWT_SECRET=dev CWMERCH_CORS_ENABLED=true go run .
```

```bash
cd cwmerch-ui && npx pnpm@latest install && npx pnpm@latest run dev
```

Checks: `go vet ./... && go test ./...` in `cwmerch-api`, `pnpm run lint && pnpm run build` in
`cwmerch-ui`.

## Delivery

CI on `main`: `build`
(`ci/prune.sh` then `ci/deliver.sh`: builds the `cwmerch-api` and `cwmerch-ui` images with
`docker buildx bake` and pushes them to the registry with the version from `VERSION`, plus `version-sha`
and `latest` tags).
Registry: `rg.fr-par.scw.cloud/cwmerch-eesgg6` (`cwmerch-api`, `cwmerch-ui`).

Once the pipeline is all green, the mirror rules of the project on Gitness (*Settings > Repository > Mirror rules*)
push `main` to GitHub and gitlab.com.

Once the pipeline is all green, the GitOps bump rules of the project on Gitness (*Settings > Repository >
GitOps bump rules*) upgrade each infrastructure repository: they set `cwmerch_api_image_tag`,
`cwmerch_ui_image_tag` and `cwmerch_version` to the version of `VERSION`, and add the Flyway migrations it
doesn't have yet to the role's `templates` folder: `cwmerch-db/mysql` into `migrations` and
`cwmerch-db/postgresql` into `migrations-postgresql`, the role picking one by `cwmerch_db_type` (a released
migration is never overwritten). Both folders are copied whole: keep only migrations in them.

## License

[MIT](LICENSE) © 2026 CWCLOUD SASU.

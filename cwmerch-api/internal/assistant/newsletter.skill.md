# cwmerch newsletter — guide for an agent

cwmerch sends the shop's newsletter itself (mailing lists, subscribers, campaigns), through the
email transport the shop already uses (CWCloud, Brevo, SendGrid or SMTP). Drive it with the
`cwmerch_newsletter` tool (or `cwmerch_api` on `/v1/admin/newsletter/...`), as a shop manager.

## How it works

- **Lists.** Two are built in: `customers` (`systemKey: "customers"`), filled automatically with the
  shop's customers — accounts and guest orders — every hour and before each campaign sent to it, never
  edited by hand; and `newsletter` (`systemKey: "newsletter"`), the storefront footer form's
  subscribers (the form shows when the `formEnabled` setting is on). The manager may create others.
- **Subscribers.** One row per address, `subscribed`, `unsubscribed` or `bounced`. Every email carries
  an unsubscribe link; an unsubscribed address never gets a campaign, whatever its lists. Never
  subscribe such an address again: only its owner can (the storefront form).
- **Campaigns.** `draft` → `scheduled` → `sending` → `sent` (or `paused`, `cancelled`). Once started a
  campaign can't be edited: duplicate it.
- **Spreading.** Starting a campaign queues one email per subscribed recipient; a background job sends
  them one by one, spaced out with a random gap, within `perMinute`, `perHour` and `perDay` (every
  attempt counts), so that the provider and the mailboxes don't take it for spam. A failed email is
  tried again 5 then 20 minutes later, 3 attempts in all; `retry_failed` queues the failed ones again.
  `etaMinutes` estimates the time left.

## Preparing a campaign

1. `overview`: the settings, the `transport` (empty = nothing can be sent: the manager must configure
   Settings > Emails first), the lists and their `subscribed` counts, the latest campaigns.
2. Agree with the user on the goal, the audience and the offer. Read real data first when the email
   shows products (their names, prices, images and links from `/v1/admin/products/`): never invent a
   price, a promotion or a stock level. A promotion needs an existing coupon (`/v1/admin/coupons/`).
3. Write it in the shop's language:
   - `subject`: short (30 to 50 characters), concrete, no capitals everywhere, no "!!!", no
     spam words ("FREE", "100%", "act now") — they send the campaign to spam;
   - `preheader`: completes the subject (40 to 100 characters);
   - `heading`: the title in the header (empty = the subject);
   - `body`: simple HTML (p, h2, h3, a, img, ul, li, strong, table), inline styles only, one main
     call to action, a clear link to the shop. Images: absolute https addresses, or `/v1/files/...`
     from the media library (`GET /v1/admin/media/`), with an `alt`. `{first_name}`, `{last_name}`,
     `{email}`, `{site_title}`, `{site_url}` are filled per recipient (a customer may have no first
     name: "Bonjour {first_name}," reads badly then, prefer "Bonjour,"). The layout is added:
     the shop's logo, a banner of its main colour with the heading (`bannerColor` setting to change
     it), the footer and the unsubscribe link. Don't write them.
   - attachments (`add_attachment`, once the draft exists): only when the user asks for one. From the
     `url` of a shop's file (`/v1/files/...`) or of a public https page, or a small `content` in base64
     with its `filename`; 5 files and 7 MB together at most, no program, script, HTML or WebP. Every
     email carries them: for a large file, a link in the body is better (faster, less spam). You can't
     read a file on the user's computer: they add it on the campaign's page.
4. `create_campaign` with its `lists` (ids) as a draft, then `preview` and show the user the subject
   and a summary; `test` to the user's own address when they want to see it in their inbox.

## Sending

Before `send`, tell the user exactly: the subject, the lists, the attachments if any, the number of recipients (`audience`),
when it starts and about how long it lasts (`audience`'s `minutes`), and
get an explicit yes. Then `send` (with `at` to schedule it, in ISO 8601 with the offset). Never send
twice the same campaign to the same people; for a follow-up, duplicate it and change the content.

Follow it with `campaign` (its `stats`: recipients, sent, pending, failed, skipped, etaMinutes) and
`recipients` with `status: "failed"` to see why some failed. `pause`, `resume`, `cancel` act at once;
`cancel` drops what isn't sent yet.

## Limits and good practice

- The limits protect the shop's sending reputation: raise `perMinute` / `perHour` / `perDay` only
  within what the provider allows (e.g. a free Brevo plan caps the day), and step by step for a new
  domain. Many failures or complaints: pause and find out why.
- Send to people who expect it: customers and subscribers, not bought lists. An import
  (`import_subscribers`) needs the user's assurance that these people agreed to be written to.
- A marketing email needs the sender's identity: put the company's name and postal address in the
  `footer` setting.

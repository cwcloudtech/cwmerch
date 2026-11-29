-- ============================================================================
-- cwmerch - V8: geolocation of the recorded addresses + address <-> user links
-- ============================================================================
--
-- What an IP geolocation lookup (ip-api.com, ipinfo.io as fallback) made of an
-- address, kept once per address: the visitors' addresses (IP administration),
-- the orders' and reviews' customer addresses and the audit trail's caller
-- addresses all read it. WordPress / WooCommerce tables are left untouched:
-- the address stays where they store it, its location lives here.
-- data is a JSON object of the provider's fields (country, countryCode,
-- region, city, timezone, isp, org, as...), "{}" when the lookup found
-- nothing (retried after a day).
--
-- cwmerch_ip_users links an address to the accounts seen behind it outside the
-- visits (cwmerch_sessions already links those): source is "order" (the
-- order's customer address), "review" (the reviewer's) or "audit" (an act of
-- the audit trail: sign-in, registration...). Filled as it happens and
-- backfilled from the orders, reviews and audit entries already recorded,
-- without touching the WordPress / WooCommerce tables.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_ip_geo (
    ip         VARCHAR(64) NOT NULL,
    data       LONGTEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (ip)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_ip_users (
    ip         VARCHAR(64) NOT NULL,
    user_id    BIGINT UNSIGNED NOT NULL,
    source     VARCHAR(16) NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (ip, user_id, source),
    KEY cwmerch_ip_users_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

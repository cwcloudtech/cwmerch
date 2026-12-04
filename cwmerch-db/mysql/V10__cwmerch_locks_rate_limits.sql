-- ============================================================================
-- cwmerch V10: locks and rate limits shared by several instances.
--
-- cwmerch scales out (several API instances on the same database); what the
-- instances must agree on lives here, not in their memory:
--   - cwmerch_locks: a named lock held by one instance (the long back-office
--     tasks: image re-import, media move, clone, Shopify import, search and
--     replace; the payment check of an order). The holder renews expires_at
--     while it works; an instance that died frees it once expires_at passed.
--   - cwmerch_rate_limits: hit counters per key and time slot (the visitor
--     chatbot's limit per IP address), removed once expired.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_locks (
    name       VARCHAR(191) NOT NULL,
    token      VARCHAR(64) NOT NULL,
    expires_at DATETIME NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_rate_limits (
    rate_key   VARCHAR(191) NOT NULL,
    slot       BIGINT NOT NULL,
    hits       INT NOT NULL DEFAULT 0,
    expires_at DATETIME NOT NULL,
    PRIMARY KEY (rate_key, slot),
    KEY cwmerch_rate_limits_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

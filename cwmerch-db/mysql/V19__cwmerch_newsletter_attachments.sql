-- ============================================================================
-- cwmerch - V19: the newsletter campaigns' attachments
-- ============================================================================
--
-- cwmerch_mail_attachments    the files sent with a campaign's emails (a
--   catalogue, a price list...), kept in the database and never public:
--   only the back office reads them. They go with their campaign.
--
-- Idempotent (IF NOT EXISTS).
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_mail_attachments (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    campaign_id  BIGINT UNSIGNED NOT NULL,
    filename     VARCHAR(190) NOT NULL,
    content_type VARCHAR(120) NOT NULL,
    size         BIGINT NOT NULL,
    data         LONGBLOB NOT NULL,
    created_by   BIGINT UNSIGNED NULL,
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    KEY cwmerch_mail_attachments_campaign (campaign_id),
    CONSTRAINT cwmerch_mail_attachments_campaign_fk FOREIGN KEY (campaign_id)
        REFERENCES ${table_prefix}cwmerch_mail_campaigns (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

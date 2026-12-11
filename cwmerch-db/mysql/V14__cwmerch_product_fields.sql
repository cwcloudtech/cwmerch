-- ============================================================================
-- cwmerch - V14: product fields ("Utilisation", "Ingrédients", "Contenance"…)
-- ============================================================================
--
-- The DEFINITIONS of the extra fields of a product page, managed in the back
-- office (Settings > Product fields). The VALUES are not here: they stay in
-- WordPress' postmeta, one row per product under meta_key, exactly where the
-- ACF plugin keeps them (plus ACF's "_<meta_key>" = field key reference), so a
-- WordPress site running on the same database keeps showing and editing them.
--
-- A shop that used ACF + Divi recreates these rows from them (button
-- "Re-sync from Divi", which replaces every row); any other shop just adds
-- its own fields. `data` holds the editable definition:
--   {"label": "Principaux ingrédients", "type": "text|textarea|html|number|choice",
--    "choices": ["ml", "g"], "placement": "details|summary", "visible": true,
--    "acfKey": "field_6392f181be97b"}
-- source: where the row came from (manual, acf, divi).
--
-- Idempotent (IF NOT EXISTS): shops without ACF nor Divi just get an empty table.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_product_fields (
    id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    meta_key   VARCHAR(191) NOT NULL,
    position   INT NOT NULL DEFAULT 0,
    source     VARCHAR(20) NOT NULL DEFAULT 'manual',
    data       JSON NOT NULL,
    created_by BIGINT UNSIGNED NULL,
    updated_by BIGINT UNSIGNED NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY cwmerch_product_fields_key (meta_key),
    KEY cwmerch_product_fields_position (position)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

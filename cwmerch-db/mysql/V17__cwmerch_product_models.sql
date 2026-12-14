-- ============================================================================
-- cwmerch - V17: 3D models of the products
-- ============================================================================
--
-- A product page may show interactive 3D models (glTF binary, .glb: turn,
-- zoom, augmented reality on a phone) next to its photos. A model's bytes are
-- a file like the images (cwmerch_media: in the database, or on S3 per the
-- media storage), served by the API at /v1/files/{id}/{name}; this table says
-- which product shows it, in which order, with its preview image (poster,
-- also in cwmerch_media) and its alternative text. Filled from the back
-- office (product > 3D models), the API, or the Shopify import (the products'
-- Model3d media).
--   product_id  the product (WordPress post ID)
--   media_id    the .glb file
--   poster_id   the preview image shown while the model loads (NULL: none)
--   alt         the alternative text
--   position    its rank on the product page
--
-- Idempotent (IF NOT EXISTS).
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_product_models (
    id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    product_id BIGINT UNSIGNED NOT NULL,
    media_id   BIGINT UNSIGNED NOT NULL,
    poster_id  BIGINT UNSIGNED NULL,
    alt        VARCHAR(255) NOT NULL DEFAULT '',
    position   INT NOT NULL DEFAULT 0,
    created_by BIGINT UNSIGNED NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY cwmerch_product_models_product_media (product_id, media_id),
    KEY cwmerch_product_models_media (media_id),
    KEY cwmerch_product_models_poster (poster_id),
    CONSTRAINT cwmerch_product_models_media_fk FOREIGN KEY (media_id)
        REFERENCES ${table_prefix}cwmerch_media (id) ON DELETE CASCADE,
    CONSTRAINT cwmerch_product_models_poster_fk FOREIGN KEY (poster_id)
        REFERENCES ${table_prefix}cwmerch_media (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

-- ============================================================================
-- cwmerch - V13: customer testimonials
-- ============================================================================
--
-- Testimonials about the shop (not a product: the product reviews stay in
-- WooCommerce's comments), entered in the back office (Testimonials) and shown
-- by the home page's "testimonials" section, a slider. `data` holds the
-- editable content:
--   {"text": "the full testimonial", "author": "Amira B."}
-- rating: 1 to 5 stars, NULL = none. A testimonial is shown while displayed,
-- ordered by position then oldest first.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_testimonials (
    id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    displayed  TINYINT(1) NOT NULL DEFAULT 1,
    position   INT NOT NULL DEFAULT 0,
    rating     TINYINT UNSIGNED NULL,
    data       JSON NOT NULL,
    created_by BIGINT UNSIGNED NULL,
    updated_by BIGINT UNSIGNED NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY cwmerch_testimonials_displayed (displayed, position)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

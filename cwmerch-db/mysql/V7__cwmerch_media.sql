-- ============================================================================
-- cwmerch - V7: images stored in the database
-- ============================================================================
--
-- Every image cwmerch stores is kept here, bytes included, and served by the
-- API (GET /v1/files/{id}/{name}): the media uploaded from the back office and
-- the images re-imported from an external address (typically the former
-- WordPress' wp-content/uploads). Nothing is written to a filesystem.
-- The same file is stored once (sha256). cwmerch_media_sources maps the
-- addresses a file was imported from (keyed by the sha256 of the address, or
-- of its path under wp-content/uploads whatever the host) to it: a copy wins
-- over the address it came from, even once the former WordPress is gone.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_media (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    filename     VARCHAR(191) NOT NULL,
    content_type VARCHAR(100) NOT NULL,
    size         BIGINT UNSIGNED NOT NULL DEFAULT 0,
    sha256       CHAR(64) NOT NULL,
    data         LONGBLOB NOT NULL,
    created_by   BIGINT UNSIGNED NULL,
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY cwmerch_media_sha256 (sha256)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_media_sources (
    source_key CHAR(64) NOT NULL,
    source_url TEXT NOT NULL,
    media_id   BIGINT UNSIGNED NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (source_key),
    KEY cwmerch_media_sources_media (media_id),
    CONSTRAINT cwmerch_media_sources_media_fk FOREIGN KEY (media_id)
        REFERENCES ${table_prefix}cwmerch_media (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

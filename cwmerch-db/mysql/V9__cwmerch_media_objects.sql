-- ============================================================================
-- cwmerch V9: media files kept in an S3 bucket.
--
-- cwmerch is stateless: a media file's bytes are in the database
-- (cwmerch_media.data) or, with CWMERCH_MEDIA_STORAGE=s3, in an S3-compatible
-- bucket. A row here means the file lives in the bucket under object_key
-- (relative to CWMERCH_S3_PREFIX) and its cwmerch_media.data is empty.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_media_objects (
    media_id   BIGINT UNSIGNED NOT NULL,
    storage    VARCHAR(16) NOT NULL,
    object_key VARCHAR(191) NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (media_id),
    CONSTRAINT cwmerch_media_objects_media_fk FOREIGN KEY (media_id)
        REFERENCES ${table_prefix}cwmerch_media (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

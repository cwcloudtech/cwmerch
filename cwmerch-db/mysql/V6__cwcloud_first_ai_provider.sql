-- ============================================================================
-- cwmerch - V6: CWCloud first in the AI provider catalogue
-- ============================================================================
--
-- The provider list of the AI subscriptions (GET /v1/ai/providers) is ordered
-- by position then name; V2 seeded CWCloud last (7). Move it before the
-- others (0). Only the order changes: same name, format, URL and models.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

UPDATE ${table_prefix}cwmerch_ai_providers SET position = 0 WHERE name = 'cwcloud';

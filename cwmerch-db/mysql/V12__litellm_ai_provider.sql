-- ============================================================================
-- cwmerch - V12: "LiteLLM" in the AI provider catalogue (global/ai-instruct-4)
-- ============================================================================
--
-- The same AI gateway as "LiteLLM + OIDC + PKJWT" (V11), without the OIDC
-- authentication: an optional API key sent as a Bearer, any other
-- authentication through the extra headers. Same standard choice (openai |
-- anthropic, in the connection's data JSON) and URL building. No default URL
-- nor model: both are the gateway's own. Listed right before "LiteLLM + OIDC
-- + PKJWT" (same position, ordered by name). No schema change.
-- Insert-only-missing.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

INSERT IGNORE INTO ${table_prefix}cwmerch_ai_providers (id, name, format, base_url, default_model, position, data) VALUES
    ('7c1d0e4e-2f7b-4b44-9f0a-000000000009', 'litellm', 'litellm', '', '', 8,
        '{"label":"LiteLLM","keyHint":"optional: leave empty when the gateway needs none","models":[]}');

-- ============================================================================
-- cwmerch - V11: "LiteLLM + OIDC + PKJWT" in the AI provider catalogue
-- ============================================================================
--
-- An AI gateway (typically LiteLLM) behind an OIDC authorization server: the
-- API takes a Bearer access token obtained with the client credentials grant
-- and a private_key_jwt client assertion. No default URL nor model: both are
-- the gateway's own. The subscription's settings (standard, token URL,
-- credentials, client ID, key ID, P12 password, scopes) live in the existing
-- cwmerch_ai_connections.data JSON: no schema change. Insert-only-missing.
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

INSERT IGNORE INTO ${table_prefix}cwmerch_ai_providers (id, name, format, base_url, default_model, position, data) VALUES
    ('7c1d0e4e-2f7b-4b44-9f0a-000000000008', 'litellm-oidc-pkjwt', 'litellm-oidc-pkjwt', '', '', 8,
        '{"label":"LiteLLM + OIDC + PKJWT","keyHint":"PKCS#12 (.p12) in base64, or the credentials JSON","models":[]}');

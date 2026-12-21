-- ============================================================================
-- cwmerch - V18: newsletter (mailing lists, subscribers, campaigns, send queue)
-- ============================================================================
--
-- cwmerch's own newsletter, like WordPress' MailPoet: mailing lists, their
-- subscribers and the campaigns (one email to one or more lists), sent
-- through the shop's email transport (CWCloud, Brevo, SendGrid or SMTP: the
-- one the shop uses for its other emails) by a background job that spreads
-- the sends over time (the "newsletter" settings: so many per minute / hour /
-- day), so that the provider and the mailboxes don't take a campaign for spam.
--
-- cwmerch_mail_lists          the lists. system_key marks the built-in ones:
--   'customers'  the shop's customers (accounts and guest orders), kept up
--                to date by the API (never edited by hand)
--   'newsletter' the subscription form's list (storefront)
-- cwmerch_mail_subscribers    one row per address (whatever the lists):
--   status   subscribed | unsubscribed (the link of every email) | bounced
--   source   customer | form | admin | import
--   token    the address' unsubscribe link (random, unique)
-- cwmerch_mail_list_members   who is in which list
-- cwmerch_mail_campaigns      the campaigns: subject, heading, HTML body,
--   lists (JSON array of list ids), status draft | scheduled | sending |
--   paused | sent | cancelled, scheduled_at (when to start)
-- cwmerch_mail_queue          one row per recipient of a started campaign:
--   status pending | sent | failed | skipped, attempts, next_at (no attempt
--   before), attempted_at (the last attempt: what the rate limits count)
--
-- Idempotent (IF NOT EXISTS / INSERT IGNORE).
--
-- !!! NEVER EDIT THIS FILE ONCE RELEASED !!! (Flyway checksums it)
-- ============================================================================

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_mail_lists (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    system_key  VARCHAR(32) NULL,
    name        VARCHAR(190) NOT NULL,
    description VARCHAR(500) NOT NULL DEFAULT '',
    created_by  BIGINT UNSIGNED NULL,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY cwmerch_mail_lists_system (system_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

INSERT IGNORE INTO ${table_prefix}cwmerch_mail_lists (system_key, name, description) VALUES
    ('customers', 'Customers', 'The shop''s customers (accounts and guest orders), kept up to date automatically'),
    ('newsletter', 'Newsletter', 'The visitors who subscribed with the storefront''s form');

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_mail_subscribers (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    email           VARCHAR(190) NOT NULL,
    first_name      VARCHAR(120) NOT NULL DEFAULT '',
    last_name       VARCHAR(120) NOT NULL DEFAULT '',
    user_id         BIGINT UNSIGNED NULL,
    status          VARCHAR(16) NOT NULL DEFAULT 'subscribed',
    source          VARCHAR(16) NOT NULL DEFAULT 'admin',
    token           VARCHAR(64) NOT NULL,
    ip              VARCHAR(45) NOT NULL DEFAULT '',
    unsubscribed_at DATETIME NULL,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY cwmerch_mail_subscribers_email (email),
    UNIQUE KEY cwmerch_mail_subscribers_token (token),
    KEY cwmerch_mail_subscribers_status (status),
    KEY cwmerch_mail_subscribers_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_mail_list_members (
    list_id       BIGINT UNSIGNED NOT NULL,
    subscriber_id BIGINT UNSIGNED NOT NULL,
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (list_id, subscriber_id),
    KEY cwmerch_mail_list_members_subscriber (subscriber_id),
    CONSTRAINT cwmerch_mail_list_members_list_fk FOREIGN KEY (list_id)
        REFERENCES ${table_prefix}cwmerch_mail_lists (id) ON DELETE CASCADE,
    CONSTRAINT cwmerch_mail_list_members_subscriber_fk FOREIGN KEY (subscriber_id)
        REFERENCES ${table_prefix}cwmerch_mail_subscribers (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_mail_campaigns (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    name         VARCHAR(190) NOT NULL DEFAULT '',
    subject      VARCHAR(255) NOT NULL DEFAULT '',
    preheader    VARCHAR(255) NOT NULL DEFAULT '',
    heading      VARCHAR(255) NOT NULL DEFAULT '',
    body         MEDIUMTEXT NOT NULL,
    lists        JSON NOT NULL,
    status       VARCHAR(16) NOT NULL DEFAULT 'draft',
    scheduled_at DATETIME NULL,
    started_at   DATETIME NULL,
    finished_at  DATETIME NULL,
    created_by   BIGINT UNSIGNED NULL,
    updated_by   BIGINT UNSIGNED NULL,
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY cwmerch_mail_campaigns_status (status, scheduled_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

CREATE TABLE IF NOT EXISTS ${table_prefix}cwmerch_mail_queue (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    campaign_id   BIGINT UNSIGNED NOT NULL,
    subscriber_id BIGINT UNSIGNED NOT NULL,
    email         VARCHAR(190) NOT NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'pending',
    attempts      INT NOT NULL DEFAULT 0,
    next_at       DATETIME NULL,
    attempted_at  DATETIME NULL,
    error         VARCHAR(500) NOT NULL DEFAULT '',
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY cwmerch_mail_queue_recipient (campaign_id, subscriber_id),
    KEY cwmerch_mail_queue_due (status, next_at),
    KEY cwmerch_mail_queue_attempted (attempted_at),
    KEY cwmerch_mail_queue_subscriber (subscriber_id),
    CONSTRAINT cwmerch_mail_queue_campaign_fk FOREIGN KEY (campaign_id)
        REFERENCES ${table_prefix}cwmerch_mail_campaigns (id) ON DELETE CASCADE,
    CONSTRAINT cwmerch_mail_queue_subscriber_fk FOREIGN KEY (subscriber_id)
        REFERENCES ${table_prefix}cwmerch_mail_subscribers (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_520_ci;

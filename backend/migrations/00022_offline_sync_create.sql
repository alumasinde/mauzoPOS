-- +goose Up
-- Phase 14: offline synchronization.
--
-- sync_conflicts: an offline sale the server recorded as it happened at the
-- till, but which disagrees with the server's view (price changed while the
-- till was offline, stock went negative, a supervisor PIN checked only on
-- the till, a credit limit, an unverified M-Pesa code, an archived product).
-- The sale stands; a manager reviews and resolves the flag.
--
-- sync_dead_letters: offline uploads the server refused (malformed, a
-- cashier no longer allowed, a discount nobody authorized...). The till
-- parks them too; the copy here lets the back office see them, fix the
-- cause and replay them without touching the till.
--
-- pos_terminals.sync_*: what each till last reported about its outbox, so
-- the back office can spot a till that is offline with sales piling up.

CREATE TABLE sync_conflicts (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id       BIGINT UNSIGNED NOT NULL,
    branch_id       BIGINT UNSIGNED NOT NULL,
    terminal_id     BIGINT UNSIGNED NULL,
    sale_id         BIGINT UNSIGNED NULL,
    public_id       CHAR(26)        NOT NULL,
    kind            VARCHAR(40)     NOT NULL,
                    -- price_mismatch | oversold | offline_authorization |
                    -- credit_limit | mpesa_unverified | product_archived
    summary         VARCHAR(255)    NOT NULL,
    details         TEXT            NOT NULL, -- JSON document, display only
    status          VARCHAR(20)     NOT NULL DEFAULT 'open', -- open | resolved
    resolved_by     BIGINT UNSIGNED NULL,
    resolved_at     DATETIME(3)     NULL,
    resolution_note VARCHAR(255)    NOT NULL DEFAULT '',
    created_at      DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_sync_conflicts_public_id (public_id),
    KEY ix_sync_conflicts_status (tenant_id, status, created_at),
    KEY ix_sync_conflicts_sale (tenant_id, sale_id),
    CONSTRAINT fk_sync_conflicts_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_sync_conflicts_branch   FOREIGN KEY (branch_id)   REFERENCES branches (id),
    CONSTRAINT fk_sync_conflicts_terminal FOREIGN KEY (terminal_id) REFERENCES pos_terminals (id),
    CONSTRAINT fk_sync_conflicts_sale     FOREIGN KEY (sale_id)     REFERENCES sales (id),
    CONSTRAINT fk_sync_conflicts_resolver FOREIGN KEY (resolved_by) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE sync_dead_letters (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id       BIGINT UNSIGNED NOT NULL,
    branch_id       BIGINT UNSIGNED NOT NULL,
    terminal_id     BIGINT UNSIGNED NOT NULL,
    public_id       CHAR(26)        NOT NULL,
    idempotency_key VARCHAR(64)     NOT NULL,
    payload         MEDIUMTEXT      NOT NULL, -- the exact upload body, replayable
    error_code      VARCHAR(60)     NOT NULL DEFAULT '',
    error_message   VARCHAR(500)    NOT NULL DEFAULT '',
    attempts        INT UNSIGNED    NOT NULL DEFAULT 1,
    status          VARCHAR(20)     NOT NULL DEFAULT 'open', -- open | resolved | dismissed
    sale_id         BIGINT UNSIGNED NULL, -- set when a later attempt was accepted
    resolved_by     BIGINT UNSIGNED NULL,
    resolved_at     DATETIME(3)     NULL,
    resolution_note VARCHAR(255)    NOT NULL DEFAULT '',
    first_seen_at   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    last_seen_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_sync_dead_letters_public_id (public_id),
    UNIQUE KEY uq_sync_dead_letters_key (tenant_id, idempotency_key),
    KEY ix_sync_dead_letters_status (tenant_id, status, last_seen_at),
    CONSTRAINT fk_sync_dead_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_sync_dead_branch   FOREIGN KEY (branch_id)   REFERENCES branches (id),
    CONSTRAINT fk_sync_dead_terminal FOREIGN KEY (terminal_id) REFERENCES pos_terminals (id),
    CONSTRAINT fk_sync_dead_sale     FOREIGN KEY (sale_id)     REFERENCES sales (id),
    CONSTRAINT fk_sync_dead_resolver FOREIGN KEY (resolved_by) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE pos_terminals
  ADD COLUMN app_version            VARCHAR(40)  NULL,
  ADD COLUMN sync_pending           INT UNSIGNED NOT NULL DEFAULT 0,
  ADD COLUMN sync_failed            INT UNSIGNED NOT NULL DEFAULT 0,
  ADD COLUMN sync_oldest_pending_at DATETIME(3)  NULL,
  ADD COLUMN sync_catalog_at        DATETIME(3)  NULL,
  ADD COLUMN sync_last_upload_at    DATETIME(3)  NULL,
  ADD COLUMN sync_last_error        VARCHAR(255) NOT NULL DEFAULT '',
  ADD COLUMN sync_reported_at       DATETIME(3)  NULL;

-- +goose Down
ALTER TABLE pos_terminals
  DROP COLUMN sync_reported_at,
  DROP COLUMN sync_last_error,
  DROP COLUMN sync_last_upload_at,
  DROP COLUMN sync_catalog_at,
  DROP COLUMN sync_oldest_pending_at,
  DROP COLUMN sync_failed,
  DROP COLUMN sync_pending,
  DROP COLUMN app_version;
DROP TABLE sync_dead_letters;
DROP TABLE sync_conflicts;

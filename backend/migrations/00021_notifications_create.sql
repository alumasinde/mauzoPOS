-- +goose Up
-- Phase 13: notification dismissals. Notifications are derived live (low
-- stock, expiring batches, unallocated M-Pesa, pending variance reviews,
-- overdue supplier invoices); this table stores which keys a user has
-- dismissed so the bell only counts what is still unread.

CREATE TABLE notification_dismissals (
    tenant_id    BIGINT UNSIGNED NOT NULL,
    user_id      BIGINT UNSIGNED NOT NULL,
    nkey         VARCHAR(120)    NOT NULL,
    dismissed_at DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, user_id, nkey),
    CONSTRAINT fk_ndismiss_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT fk_ndismiss_user   FOREIGN KEY (user_id)   REFERENCES users (id)
);

-- +goose Down
DROP TABLE IF EXISTS notification_dismissals;

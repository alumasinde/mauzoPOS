-- +goose Up
-- Phase 16: industry and optional modules - customer credit repayments,
-- loyalty points, butchery carcass breakdown, delivery orders, liquor
-- age restrictions and weighing-scale settings.

-- Liquor: per-product / per-category minimum age. A product with NULL
-- min_age falls back to its category's; both NULL = unrestricted.
ALTER TABLE products   ADD COLUMN min_age SMALLINT UNSIGNED NULL;
ALTER TABLE categories ADD COLUMN min_age SMALLINT UNSIGNED NULL;

-- Customer credit: repayments reduce the balance computed from
-- credit-method sale payments. Ledger keeps method + reference + cashier.
CREATE TABLE credit_payments (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id   BIGINT UNSIGNED NOT NULL,
    public_id   VARCHAR(30)     NOT NULL,
    customer_id BIGINT UNSIGNED NOT NULL,
    amount      DECIMAL(15,4)   NOT NULL,
    method      VARCHAR(20)     NOT NULL,                  -- cash | mpesa | bank | card
    reference   VARCHAR(80)     NOT NULL DEFAULT '',
    note        VARCHAR(255)    NOT NULL DEFAULT '',
    received_by BIGINT UNSIGNED NOT NULL,                  -- user id
    created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_credit_payments_public (tenant_id, public_id),
    KEY ix_credit_payments_customer (tenant_id, customer_id, created_at),
    CONSTRAINT fk_credit_payments_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_credit_payments_customer FOREIGN KEY (customer_id) REFERENCES customers (id)
);

-- Loyalty: signed point movements; the balance is the running sum.
-- kind: earn | redeem | adjust | expire.
CREATE TABLE loyalty_txns (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id   BIGINT UNSIGNED NOT NULL,
    customer_id BIGINT UNSIGNED NOT NULL,
    sale_id     BIGINT UNSIGNED NULL,
    points      DECIMAL(15,4)   NOT NULL,
    kind        VARCHAR(12)     NOT NULL,
    note        VARCHAR(255)    NOT NULL DEFAULT '',
    created_by  BIGINT UNSIGNED NULL,
    created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_loyalty_txns_sale_earn (tenant_id, sale_id, kind),
    KEY ix_loyalty_txns_customer (tenant_id, customer_id, created_at),
    CONSTRAINT fk_loyalty_txns_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_loyalty_txns_customer FOREIGN KEY (customer_id) REFERENCES customers (id),
    CONSTRAINT fk_loyalty_txns_sale     FOREIGN KEY (sale_id)     REFERENCES sales (id)
);

-- Butchery: a carcass (or other bulk cut source) registered in kg with its
-- cost, then broken down into sellable cuts. Yield = cuts out / weight in.
CREATE TABLE butchery_carcasses (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id   BIGINT UNSIGNED NOT NULL,
    public_id   VARCHAR(30)     NOT NULL,
    branch_id   BIGINT UNSIGNED NOT NULL,
    product_id  BIGINT UNSIGNED NOT NULL,                  -- the raw carcass/side product
    supplier_id BIGINT UNSIGNED NULL,
    ref_no      VARCHAR(60)     NOT NULL DEFAULT '',       -- e.g. ear tag / supplier batch
    weight_kg   DECIMAL(15,4)   NOT NULL,
    cost        DECIMAL(15,4)   NOT NULL,
    status      VARCHAR(12)     NOT NULL DEFAULT 'open',   -- open | closed
    note        VARCHAR(255)    NOT NULL DEFAULT '',
    received_by BIGINT UNSIGNED NOT NULL,
    created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_carcasses_public (tenant_id, public_id),
    KEY ix_carcasses_product (tenant_id, product_id),
    CONSTRAINT fk_carcasses_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_carcasses_branch   FOREIGN KEY (branch_id)   REFERENCES branches (id),
    CONSTRAINT fk_carcasses_product  FOREIGN KEY (product_id)  REFERENCES products (id),
    CONSTRAINT fk_carcasses_supplier FOREIGN KEY (supplier_id) REFERENCES suppliers (id)
);

CREATE TABLE butchery_breakdowns (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id    BIGINT UNSIGNED NOT NULL,
    carcass_id   BIGINT UNSIGNED NOT NULL,
    product_id   BIGINT UNSIGNED NOT NULL,                 -- the cut produced
    qty_kg       DECIMAL(15,4)   NOT NULL,
    expected_pct DECIMAL(7,4)    NULL,                     -- expected yield share of the carcass
    note         VARCHAR(255)    NOT NULL DEFAULT '',
    created_by   BIGINT UNSIGNED NOT NULL,
    created_at   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY ix_breakdowns_carcass (tenant_id, carcass_id),
    KEY ix_breakdowns_product (tenant_id, product_id),
    CONSTRAINT fk_breakdowns_tenant  FOREIGN KEY (tenant_id)  REFERENCES tenants (id),
    CONSTRAINT fk_breakdowns_carcass FOREIGN KEY (carcass_id) REFERENCES butchery_carcasses (id),
    CONSTRAINT fk_breakdowns_product FOREIGN KEY (product_id) REFERENCES products (id)
);

-- Delivery: an order attached to a sale (or standalone address run).
CREATE TABLE delivery_orders (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id    BIGINT UNSIGNED NOT NULL,
    public_id    VARCHAR(30)     NOT NULL,
    branch_id    BIGINT UNSIGNED NOT NULL,
    sale_id      BIGINT UNSIGNED NULL,
    customer_id  BIGINT UNSIGNED NULL,
    address      VARCHAR(255)    NOT NULL,
    phone        VARCHAR(40)     NOT NULL DEFAULT '',
    rider_name   VARCHAR(120)    NOT NULL DEFAULT '',
    rider_phone  VARCHAR(40)     NOT NULL DEFAULT '',
    fee          DECIMAL(15,4)   NOT NULL DEFAULT 0,
    status       VARCHAR(12)     NOT NULL DEFAULT 'pending', -- pending | dispatched | delivered | failed | cancelled
    note         VARCHAR(255)    NOT NULL DEFAULT '',
    created_by   BIGINT UNSIGNED NOT NULL,
    created_at   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    dispatched_at DATETIME(3)    NULL,
    delivered_at  DATETIME(3)    NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_delivery_public (tenant_id, public_id),
    KEY ix_delivery_status (tenant_id, status),
    KEY ix_delivery_sale (tenant_id, sale_id),
    CONSTRAINT fk_delivery_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_delivery_branch   FOREIGN KEY (branch_id)   REFERENCES branches (id),
    CONSTRAINT fk_delivery_sale     FOREIGN KEY (sale_id)     REFERENCES sales (id),
    CONSTRAINT fk_delivery_customer FOREIGN KEY (customer_id) REFERENCES customers (id)
);

-- +goose Down
DROP TABLE delivery_orders;
DROP TABLE butchery_breakdowns;
DROP TABLE butchery_carcasses;
DROP TABLE loyalty_txns;
DROP TABLE credit_payments;
ALTER TABLE categories DROP COLUMN min_age;
ALTER TABLE products   DROP COLUMN min_age;

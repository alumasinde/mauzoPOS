-- +goose Up
-- Phase 10: tax types, effective-dated rates, tax snapshot per sale line,
-- buyer PIN, and KRA eTIMS (OSCU) devices, item registrations, fiscal
-- invoices and the KRA code lists.

-- Statutory VAT rates per KRA tax type (A exempt, B standard, C zero-rated,
-- D non-VAT, E reduced), effective from a date. Platform-wide: the law sets
-- them, not each shop.
CREATE TABLE tax_rates (
    id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    code           CHAR(1)         NOT NULL,
    rate           DECIMAL(5,2)    NOT NULL,
    effective_from DATE            NOT NULL,
    note           VARCHAR(160)    NOT NULL DEFAULT '',
    created_by     BIGINT UNSIGNED NULL,
    created_at     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_tax_rates (code, effective_from)
);
INSERT INTO tax_rates (code, rate, effective_from, note) VALUES
    ('A', 0,  '2000-01-01', 'Exempt'),
    ('B', 16, '2021-01-01', 'Standard VAT'),
    ('C', 0,  '2000-01-01', 'Zero-rated'),
    ('D', 0,  '2000-01-01', 'Non-VAT'),
    ('E', 8,  '2000-01-01', 'Reduced rate');

-- Product tax type and the eTIMS item attributes KRA requires.
ALTER TABLE products
    ADD COLUMN tax_code         CHAR(1)     NULL AFTER vat_rate,
    ADD COLUMN etims_item_class VARCHAR(10) NULL AFTER tax_code,
    ADD COLUMN etims_pkg_unit   VARCHAR(5)  NULL AFTER etims_item_class,
    ADD COLUMN etims_qty_unit   VARCHAR(5)  NULL AFTER etims_pkg_unit,
    ADD COLUMN origin_country   CHAR(2)     NULL AFTER etims_qty_unit;
-- 16% and 8% map unambiguously; 0% stays unclassified (exempt and
-- zero-rated look alike) until the owner picks — the eTIMS readiness check
-- lists those products.
UPDATE products SET tax_code = CASE
    WHEN vat_rate = 16 THEN 'B'
    WHEN vat_rate = 8  THEN 'E'
    ELSE NULL END;

-- The tax type each sold line was charged under (snapshot).
ALTER TABLE sale_items ADD COLUMN tax_code CHAR(1) NULL AFTER tax_rate;
UPDATE sale_items SET tax_code = CASE
    WHEN tax_rate IS NULL THEN 'D'
    WHEN tax_rate = 0     THEN 'C'
    WHEN tax_rate = 8     THEN 'E'
    ELSE 'B' END;

-- Buyer's KRA PIN for a tax invoice (optional at the till).
ALTER TABLE sales
    ADD COLUMN buyer_pin  VARCHAR(11) NOT NULL DEFAULT '' AFTER customer_id,
    ADD COLUMN buyer_name VARCHAR(60) NOT NULL DEFAULT '' AFTER buyer_pin;

-- One OSCU device per branch.
CREATE TABLE etims_devices (
    id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id        BIGINT UNSIGNED NOT NULL,
    branch_id        BIGINT UNSIGNED NOT NULL,
    environment      VARCHAR(12)     NOT NULL DEFAULT 'sandbox', -- sandbox | production
    tin              VARCHAR(11)     NOT NULL,
    bhf_id           CHAR(2)         NOT NULL DEFAULT '00',
    device_serial    VARCHAR(100)    NOT NULL,
    cmc_key          VARBINARY(512)  NULL,      -- encrypted communication key
    cu_id            VARCHAR(40)     NOT NULL DEFAULT '', -- SCU/CU id (sdcId)
    mrc_no           VARCHAR(40)     NOT NULL DEFAULT '',
    taxpayer_name    VARCHAR(160)    NOT NULL DEFAULT '',
    kra_branch_name  VARCHAR(160)    NOT NULL DEFAULT '',
    status           VARCHAR(20)     NOT NULL DEFAULT 'new', -- new | active | error
    enabled          TINYINT(1)      NOT NULL DEFAULT 0,
    enabled_at       DATETIME(3)     NULL,      -- sales recorded from here on are submitted
    last_invoice_no  BIGINT UNSIGNED NOT NULL DEFAULT 0, -- last invcNo KRA accepted
    last_item_seq    BIGINT UNSIGNED NOT NULL DEFAULT 0,
    codes_synced_at  DATETIME(3)     NULL,
    initialized_at   DATETIME(3)     NULL,
    last_ok_at       DATETIME(3)     NULL,
    last_error       VARCHAR(500)    NOT NULL DEFAULT '',
    created_at       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_etims_devices_branch (tenant_id, branch_id),
    CONSTRAINT fk_etims_devices_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT fk_etims_devices_branch FOREIGN KEY (branch_id) REFERENCES branches (id)
);

-- Products registered with a device (saveItem). variant_key 0 = no variant.
CREATE TABLE etims_items (
    id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id      BIGINT UNSIGNED NOT NULL,
    device_id      BIGINT UNSIGNED NOT NULL,
    product_id     BIGINT UNSIGNED NOT NULL,
    variant_key    BIGINT UNSIGNED NOT NULL DEFAULT 0,
    item_cd        VARCHAR(20)     NOT NULL,
    item_cls_cd    VARCHAR(10)     NOT NULL,
    tax_code       CHAR(1)         NOT NULL,
    name           VARCHAR(200)    NOT NULL,
    fingerprint    CHAR(64)        NOT NULL DEFAULT '', -- registered attributes; a change re-registers
    registered_at  DATETIME(3)     NULL,
    last_error     VARCHAR(500)    NOT NULL DEFAULT '',
    updated_at     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_etims_items_product (device_id, product_id, variant_key),
    UNIQUE KEY uq_etims_items_code (device_id, item_cd),
    CONSTRAINT fk_etims_items_device  FOREIGN KEY (device_id)  REFERENCES etims_devices (id),
    CONSTRAINT fk_etims_items_product FOREIGN KEY (product_id) REFERENCES products (id)
);

-- Fiscal documents: one per sale, return (credit note) and void (credit note).
CREATE TABLE etims_invoices (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id       BIGINT UNSIGNED NOT NULL,
    branch_id       BIGINT UNSIGNED NOT NULL,
    device_id       BIGINT UNSIGNED NOT NULL,
    source_type     VARCHAR(10)     NOT NULL, -- sale | return | void
    source_id       BIGINT UNSIGNED NOT NULL,
    sale_id         BIGINT UNSIGNED NOT NULL,
    receipt_type    CHAR(1)         NOT NULL, -- S sale | R credit note
    trd_invc_no     VARCHAR(50)     NOT NULL,
    invc_no         BIGINT UNSIGNED NULL,     -- allocated at first transmission
    org_invc_no     BIGINT UNSIGNED NULL,
    status          VARCHAR(20)     NOT NULL DEFAULT 'pending',
        -- pending | signed | rejected | review | cancelled
    attempts        INT             NOT NULL DEFAULT 0,
    next_attempt_at DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    last_error      VARCHAR(500)    NOT NULL DEFAULT '',
    result_cd       VARCHAR(5)      NOT NULL DEFAULT '',
    request         MEDIUMTEXT      NULL,
    response        MEDIUMTEXT      NULL,
    total           DECIMAL(15,2)   NOT NULL DEFAULT 0,
    rcpt_no         BIGINT UNSIGNED NULL,     -- curRcptNo
    tot_rcpt_no     BIGINT UNSIGNED NULL,
    intrl_data      VARCHAR(64)     NOT NULL DEFAULT '',
    rcpt_sign       VARCHAR(64)     NOT NULL DEFAULT '',
    sdc_datetime    VARCHAR(14)     NOT NULL DEFAULT '',
    cu_id           VARCHAR(40)     NOT NULL DEFAULT '',
    signed_at       DATETIME(3)     NULL,
    created_at      DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at      DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_etims_invoices_source (tenant_id, source_type, source_id),
    UNIQUE KEY uq_etims_invoices_number (device_id, invc_no),
    KEY ix_etims_invoices_queue (device_id, status, id),
    KEY ix_etims_invoices_sale (tenant_id, sale_id),
    KEY ix_etims_invoices_status (tenant_id, status, created_at),
    CONSTRAINT fk_etims_invoices_device FOREIGN KEY (device_id) REFERENCES etims_devices (id),
    CONSTRAINT fk_etims_invoices_sale   FOREIGN KEY (sale_id)   REFERENCES sales (id)
);

-- KRA code lists (selectCodeList) and item classifications
-- (selectItemClsList). The same for every taxpayer.
CREATE TABLE etims_codes (
    code_class VARCHAR(5)   NOT NULL,
    code       VARCHAR(10)  NOT NULL,
    name       VARCHAR(160) NOT NULL,
    sort       INT          NOT NULL DEFAULT 0,
    in_use     TINYINT(1)   NOT NULL DEFAULT 1,
    PRIMARY KEY (code_class, code)
);
CREATE TABLE etims_item_classes (
    code     VARCHAR(10)  NOT NULL,
    name     VARCHAR(200) NOT NULL,
    level    INT          NOT NULL DEFAULT 0,
    tax_code CHAR(1)      NULL,
    in_use   TINYINT(1)   NOT NULL DEFAULT 1,
    PRIMARY KEY (code),
    KEY ix_etims_item_classes_name (name)
);
-- Minimal defaults until a device downloads KRA's full lists.
INSERT INTO etims_codes (code_class, code, name, sort) VALUES
    ('17', 'NT', 'Net', 1),
    ('10', 'U', 'Pieces/item', 1), ('10', 'KG', 'Kilo-Gramme', 2);

-- +goose Down
DROP TABLE etims_item_classes;
DROP TABLE etims_codes;
DROP TABLE etims_invoices;
DROP TABLE etims_items;
DROP TABLE etims_devices;
ALTER TABLE sales DROP COLUMN buyer_name, DROP COLUMN buyer_pin;
ALTER TABLE sale_items DROP COLUMN tax_code;
ALTER TABLE products
    DROP COLUMN origin_country, DROP COLUMN etims_qty_unit, DROP COLUMN etims_pkg_unit,
    DROP COLUMN etims_item_class, DROP COLUMN tax_code;
DROP TABLE tax_rates;

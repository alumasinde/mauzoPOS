-- +goose Up
-- Phase 11: suppliers, purchase orders, goods received notes, supplier
-- returns, supplier invoices and payments.
--
-- Document numbers come from tenant_counters (purchase_order | grn |
-- supplier_return | supplier_payment) so they never gap on rollback.

CREATE TABLE suppliers (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id     BIGINT UNSIGNED NOT NULL,
    public_id     VARCHAR(30)     NOT NULL,
    code          VARCHAR(40)     NOT NULL DEFAULT '',
    name          VARCHAR(160)    NOT NULL,
    contact_name  VARCHAR(160)    NOT NULL DEFAULT '',
    phone         VARCHAR(40)     NOT NULL DEFAULT '',
    email         VARCHAR(160)    NOT NULL DEFAULT '',
    kra_pin       VARCHAR(20)     NOT NULL DEFAULT '',
    address       VARCHAR(255)    NOT NULL DEFAULT '',
    payment_terms VARCHAR(80)     NOT NULL DEFAULT '', -- e.g. "Net 30"
    notes         TEXT            NULL,
    status        VARCHAR(20)     NOT NULL DEFAULT 'active', -- active | archived
    created_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_suppliers_public (tenant_id, public_id),
    UNIQUE KEY uq_suppliers_code (tenant_id, code),
    KEY ix_suppliers_name (tenant_id, name),
    CONSTRAINT fk_suppliers_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id)
);

CREATE TABLE purchase_orders (
    id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id      BIGINT UNSIGNED NOT NULL,
    branch_id      BIGINT UNSIGNED NOT NULL,
    supplier_id    BIGINT UNSIGNED NOT NULL,
    public_id      VARCHAR(30)     NOT NULL,
    order_no       BIGINT UNSIGNED NOT NULL,
    status         VARCHAR(20)     NOT NULL DEFAULT 'draft',
                   -- draft | approved | partially_received | received | cancelled
    expected_date  DATE            NULL,
    subtotal       DECIMAL(15,4)   NOT NULL DEFAULT 0,
    total          DECIMAL(15,4)   NOT NULL DEFAULT 0,
    notes          VARCHAR(255)    NOT NULL DEFAULT '',
    created_by     BIGINT UNSIGNED NOT NULL,
    approved_by    BIGINT UNSIGNED NULL,
    approved_at    DATETIME(3)     NULL,
    cancelled_at   DATETIME(3)     NULL,
    cancel_reason  VARCHAR(255)    NOT NULL DEFAULT '',
    created_at     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_po_public (tenant_id, public_id),
    UNIQUE KEY uq_po_no (tenant_id, order_no),
    KEY ix_po_supplier (tenant_id, supplier_id, status),
    KEY ix_po_branch (tenant_id, branch_id, created_at),
    KEY ix_po_status (tenant_id, status),
    CONSTRAINT fk_po_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_po_branch   FOREIGN KEY (branch_id)   REFERENCES branches (id),
    CONSTRAINT fk_po_supplier FOREIGN KEY (supplier_id) REFERENCES suppliers (id),
    CONSTRAINT fk_po_creator  FOREIGN KEY (created_by)  REFERENCES users (id),
    CONSTRAINT fk_po_approver FOREIGN KEY (approved_by) REFERENCES users (id)
);

CREATE TABLE purchase_order_items (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id    BIGINT UNSIGNED NOT NULL,
    order_id     BIGINT UNSIGNED NOT NULL,
    line_no      INT             NOT NULL,
    product_id   BIGINT UNSIGNED NOT NULL,
    variant_id   BIGINT UNSIGNED NULL,
    name         VARCHAR(200)    NOT NULL, -- snapshot incl. variant name
    sku          VARCHAR(64)     NOT NULL DEFAULT '',
    qty          DECIMAL(15,4)   NOT NULL, -- ordered
    received_qty DECIMAL(15,4)   NOT NULL DEFAULT 0,
    unit_cost    DECIMAL(15,4)   NOT NULL,
    total        DECIMAL(15,4)   NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_poi_line (order_id, line_no),
    UNIQUE KEY uq_poi_product (order_id, product_id, variant_id), -- one line per product/variant
    KEY ix_poi_product (tenant_id, product_id),
    CONSTRAINT fk_poi_tenant  FOREIGN KEY (tenant_id)  REFERENCES tenants (id),
    CONSTRAINT fk_poi_order   FOREIGN KEY (order_id)   REFERENCES purchase_orders (id) ON DELETE CASCADE,
    CONSTRAINT fk_poi_product FOREIGN KEY (product_id) REFERENCES products (id)
);

-- A GRN always receives against one purchase order; its rows drive the stock
-- ledger ('receive' movements, ref 'grn') and the PO's received_qty columns.
CREATE TABLE goods_received_notes (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id   BIGINT UNSIGNED NOT NULL,
    branch_id   BIGINT UNSIGNED NOT NULL,
    order_id    BIGINT UNSIGNED NOT NULL,
    supplier_id BIGINT UNSIGNED NOT NULL, -- snapshot of the PO's supplier
    public_id   VARCHAR(30)     NOT NULL,
    grn_no      BIGINT UNSIGNED NOT NULL,
    status      VARCHAR(20)     NOT NULL DEFAULT 'posted', -- posted
    note        VARCHAR(255)    NOT NULL DEFAULT '',
    received_at DATETIME(3)     NOT NULL,
    created_by  BIGINT UNSIGNED NOT NULL,
    created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_grn_public (tenant_id, public_id),
    UNIQUE KEY uq_grn_no (tenant_id, grn_no),
    KEY ix_grn_order (order_id),
    KEY ix_grn_branch (tenant_id, branch_id, received_at),
    CONSTRAINT fk_grn_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_grn_branch   FOREIGN KEY (branch_id)   REFERENCES branches (id),
    CONSTRAINT fk_grn_order    FOREIGN KEY (order_id)    REFERENCES purchase_orders (id),
    CONSTRAINT fk_grn_supplier FOREIGN KEY (supplier_id) REFERENCES suppliers (id),
    CONSTRAINT fk_grn_creator  FOREIGN KEY (created_by)  REFERENCES users (id)
);

CREATE TABLE grn_items (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id     BIGINT UNSIGNED NOT NULL,
    grn_id        BIGINT UNSIGNED NOT NULL,
    order_item_id BIGINT UNSIGNED NOT NULL,
    product_id    BIGINT UNSIGNED NOT NULL,
    variant_id    BIGINT UNSIGNED NULL,
    batch_no      VARCHAR(60)     NOT NULL DEFAULT '',
    expiry_date   DATE            NULL,
    qty           DECIMAL(15,4)   NOT NULL,
    unit_cost     DECIMAL(15,4)   NOT NULL,
    PRIMARY KEY (id),
    KEY ix_grni_grn (grn_id),
    KEY ix_grni_item (order_item_id),
    CONSTRAINT fk_grni_tenant  FOREIGN KEY (tenant_id)     REFERENCES tenants (id),
    CONSTRAINT fk_grni_grn     FOREIGN KEY (grn_id)        REFERENCES goods_received_notes (id) ON DELETE CASCADE,
    CONSTRAINT fk_grni_item    FOREIGN KEY (order_item_id) REFERENCES purchase_order_items (id),
    CONSTRAINT fk_grni_product FOREIGN KEY (product_id)    REFERENCES products (id)
);

-- Supplier returns post 'supplier_return' movements (sign -1) and count as a
-- credit against the supplier balance.
CREATE TABLE supplier_returns (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id   BIGINT UNSIGNED NOT NULL,
    branch_id   BIGINT UNSIGNED NOT NULL,
    supplier_id BIGINT UNSIGNED NOT NULL,
    public_id   VARCHAR(30)     NOT NULL,
    return_no   BIGINT UNSIGNED NOT NULL,
    status      VARCHAR(20)     NOT NULL DEFAULT 'posted', -- posted
    reason      VARCHAR(255)    NOT NULL DEFAULT '',
    total       DECIMAL(15,4)   NOT NULL DEFAULT 0,
    created_by  BIGINT UNSIGNED NOT NULL,
    created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_sret_public (tenant_id, public_id),
    UNIQUE KEY uq_sret_no (tenant_id, return_no),
    KEY ix_sret_supplier (tenant_id, supplier_id),
    CONSTRAINT fk_sret_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_sret_branch   FOREIGN KEY (branch_id)   REFERENCES branches (id),
    CONSTRAINT fk_sret_supplier FOREIGN KEY (supplier_id) REFERENCES suppliers (id),
    CONSTRAINT fk_sret_creator  FOREIGN KEY (created_by)  REFERENCES users (id)
);

CREATE TABLE supplier_return_items (
    id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id  BIGINT UNSIGNED NOT NULL,
    return_id  BIGINT UNSIGNED NOT NULL,
    product_id BIGINT UNSIGNED NOT NULL,
    variant_id BIGINT UNSIGNED NULL,
    batch_no   VARCHAR(60)     NOT NULL DEFAULT '',
    qty        DECIMAL(15,4)   NOT NULL,
    unit_cost  DECIMAL(15,4)   NOT NULL,
    PRIMARY KEY (id),
    KEY ix_sri_return (return_id),
    CONSTRAINT fk_sri_tenant  FOREIGN KEY (tenant_id)  REFERENCES tenants (id),
    CONSTRAINT fk_sri_return  FOREIGN KEY (return_id)  REFERENCES supplier_returns (id) ON DELETE CASCADE,
    CONSTRAINT fk_sri_product FOREIGN KEY (product_id) REFERENCES products (id)
);

-- Supplier invoices: invoice_no is the supplier's own number (unique per
-- supplier so the same bill can't be captured twice). paid is maintained by
-- the payment transaction; status derives from paid vs amount.
CREATE TABLE supplier_invoices (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id    BIGINT UNSIGNED NOT NULL,
    supplier_id  BIGINT UNSIGNED NOT NULL,
    order_id     BIGINT UNSIGNED NULL, -- optional link to the PO being billed
    public_id    VARCHAR(30)     NOT NULL,
    invoice_no   VARCHAR(60)     NOT NULL,
    invoice_date DATE            NOT NULL,
    due_date     DATE            NULL,
    amount       DECIMAL(15,4)   NOT NULL,
    paid         DECIMAL(15,4)   NOT NULL DEFAULT 0,
    status       VARCHAR(16)     NOT NULL DEFAULT 'unpaid', -- unpaid | partial | paid | voided
    note         VARCHAR(255)    NOT NULL DEFAULT '',
    created_by   BIGINT UNSIGNED NOT NULL,
    created_at   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_sinv_public (tenant_id, public_id),
    UNIQUE KEY uq_sinv_no (tenant_id, supplier_id, invoice_no),
    KEY ix_sinv_due (tenant_id, status, due_date),
    CONSTRAINT fk_sinv_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_sinv_supplier FOREIGN KEY (supplier_id) REFERENCES suppliers (id),
    CONSTRAINT fk_sinv_order    FOREIGN KEY (order_id)    REFERENCES purchase_orders (id),
    CONSTRAINT fk_sinv_creator  FOREIGN KEY (created_by)  REFERENCES users (id)
);

-- Payments reduce the supplier balance; invoice_id NULL = on account.
CREATE TABLE supplier_payments (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    tenant_id   BIGINT UNSIGNED NOT NULL,
    supplier_id BIGINT UNSIGNED NOT NULL,
    invoice_id  BIGINT UNSIGNED NULL,
    public_id   VARCHAR(30)     NOT NULL,
    payment_no  BIGINT UNSIGNED NOT NULL,
    method      VARCHAR(20)     NOT NULL, -- cash | bank | mpesa | cheque | other
    amount      DECIMAL(15,4)   NOT NULL,
    reference   VARCHAR(80)     NOT NULL DEFAULT '',
    paid_at     DATETIME(3)     NOT NULL,
    created_by  BIGINT UNSIGNED NOT NULL,
    created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_spay_public (tenant_id, public_id),
    UNIQUE KEY uq_spay_no (tenant_id, payment_no),
    KEY ix_spay_supplier (tenant_id, supplier_id, paid_at),
    KEY ix_spay_invoice (invoice_id),
    CONSTRAINT fk_spay_tenant   FOREIGN KEY (tenant_id)   REFERENCES tenants (id),
    CONSTRAINT fk_spay_supplier FOREIGN KEY (supplier_id) REFERENCES suppliers (id),
    CONSTRAINT fk_spay_invoice  FOREIGN KEY (invoice_id)  REFERENCES supplier_invoices (id),
    CONSTRAINT fk_spay_creator  FOREIGN KEY (created_by)  REFERENCES users (id)
);

-- +goose Down
DROP TABLE IF EXISTS supplier_payments;
DROP TABLE IF EXISTS supplier_invoices;
DROP TABLE IF EXISTS supplier_return_items;
DROP TABLE IF EXISTS supplier_returns;
DROP TABLE IF EXISTS grn_items;
DROP TABLE IF EXISTS goods_received_notes;
DROP TABLE IF EXISTS purchase_order_items;
DROP TABLE IF EXISTS purchase_orders;
DROP TABLE IF EXISTS suppliers;

package etims

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
)

// Repo is the eTIMS data store.
type Repo struct{ db *sqlx.DB }

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{db: conn} }

const deviceCols = `d.id, d.tenant_id, d.branch_id, d.environment, d.tin, d.bhf_id, d.device_serial,
	d.cmc_key, d.cu_id, d.mrc_no, d.taxpayer_name, d.kra_branch_name, d.status, d.enabled,
	d.enabled_at, d.last_invoice_no, d.last_item_seq, d.codes_synced_at, d.initialized_at,
	d.last_ok_at, d.last_error, d.created_at, d.updated_at,
	b.name AS branch_name, b.public_id AS branch_public_id`

// DeviceByBranch loads a branch's device (sql.ErrNoRows when none).
func (r *Repo) DeviceByBranch(ctx context.Context, tenantID, branchID uint64) (Device, error) {
	var d Device
	err := r.db.GetContext(ctx, &d, `SELECT `+deviceCols+` FROM etims_devices d
		JOIN branches b ON b.id = d.branch_id WHERE d.tenant_id = ? AND d.branch_id = ?`, tenantID, branchID)
	return d, err
}

// DeviceByID loads a device.
func (r *Repo) DeviceByID(ctx context.Context, id uint64) (Device, error) {
	var d Device
	err := r.db.GetContext(ctx, &d, `SELECT `+deviceCols+` FROM etims_devices d
		JOIN branches b ON b.id = d.branch_id WHERE d.id = ?`, id)
	return d, err
}

// Devices lists a tenant's devices.
func (r *Repo) Devices(ctx context.Context, tenantID uint64) ([]Device, error) {
	var out []Device
	err := r.db.SelectContext(ctx, &out, `SELECT `+deviceCols+` FROM etims_devices d
		JOIN branches b ON b.id = d.branch_id WHERE d.tenant_id = ? ORDER BY b.name`, tenantID)
	return out, err
}

// EnabledDevices lists every device submitting invoices (all tenants).
func (r *Repo) EnabledDevices(ctx context.Context) ([]Device, error) {
	var out []Device
	err := r.db.SelectContext(ctx, &out, `SELECT `+deviceCols+` FROM etims_devices d
		JOIN branches b ON b.id = d.branch_id
		WHERE d.enabled = 1 AND d.status IN ('active', 'error') AND d.cmc_key IS NOT NULL`)
	return out, err
}

// BranchRef is a branch for the device list.
type BranchRef struct {
	ID       uint64 `db:"id"`
	PublicID string `db:"public_id"`
	Name     string `db:"name"`
}

// Branches lists a tenant's active branches.
func (r *Repo) Branches(ctx context.Context, tenantID uint64) ([]BranchRef, error) {
	var out []BranchRef
	err := r.db.SelectContext(ctx, &out,
		`SELECT id, public_id, name FROM branches WHERE tenant_id = ? AND status <> 'closed' ORDER BY name`, tenantID)
	return out, err
}

// BranchByPublicID resolves a branch.
func (r *Repo) BranchByPublicID(ctx context.Context, tenantID uint64, pub string) (BranchRef, error) {
	var b BranchRef
	err := r.db.GetContext(ctx, &b,
		`SELECT id, public_id, name FROM branches WHERE tenant_id = ? AND public_id = ?`, tenantID, pub)
	return b, err
}

// UpsertDevice inserts or updates the identity of a branch's device.
// Changing the identity forgets the communication key and KRA details.
func (r *Repo) UpsertDevice(ctx context.Context, d Device) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO etims_devices (tenant_id, branch_id, environment, tin, bhf_id, device_serial, status)
		 VALUES (?, ?, ?, ?, ?, ?, 'new')
		 ON DUPLICATE KEY UPDATE
		   cmc_key = IF(environment <> VALUES(environment) OR tin <> VALUES(tin) OR bhf_id <> VALUES(bhf_id)
		                OR device_serial <> VALUES(device_serial), NULL, cmc_key),
		   status = IF(environment <> VALUES(environment) OR tin <> VALUES(tin) OR bhf_id <> VALUES(bhf_id)
		                OR device_serial <> VALUES(device_serial), 'new', status),
		   initialized_at = IF(environment <> VALUES(environment) OR tin <> VALUES(tin) OR bhf_id <> VALUES(bhf_id)
		                OR device_serial <> VALUES(device_serial), NULL, initialized_at),
		   environment = VALUES(environment), tin = VALUES(tin), bhf_id = VALUES(bhf_id),
		   device_serial = VALUES(device_serial)`,
		d.TenantID, d.BranchID, d.Environment, d.TIN, d.BhfID, d.DeviceSerial)
	return err
}

// SetInitialized stores what KRA returned from device initialisation.
func (r *Repo) SetInitialized(ctx context.Context, id uint64, key []byte, cuID, mrc, taxpayer, branch string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE etims_devices SET cmc_key = ?, cu_id = ?, mrc_no = ?, taxpayer_name = ?, kra_branch_name = ?,
		   status = 'active', initialized_at = CURRENT_TIMESTAMP(3), last_ok_at = CURRENT_TIMESTAMP(3), last_error = ''
		 WHERE id = ?`, key, cuID, mrc, taxpayer, branch, id)
	return err
}

// SetDeviceHealth records the outcome of the last KRA exchange.
func (r *Repo) SetDeviceHealth(ctx context.Context, id uint64, status, lastErr string) error {
	if lastErr == "" {
		_, err := r.db.ExecContext(ctx,
			`UPDATE etims_devices SET last_ok_at = CURRENT_TIMESTAMP(3), last_error = '',
			        status = IF(status = 'error', 'active', status) WHERE id = ?`, id)
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`UPDATE etims_devices SET status = IF(? = '', status, ?), last_error = ? WHERE id = ?`,
		status, status, truncate(lastErr, 500), id)
	return err
}

// SetEnabled switches submission on/off. enabled_at is set the first time
// only: sales made while switched off are still submitted when it comes back.
func (r *Repo) SetEnabled(ctx context.Context, id uint64, on bool) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE etims_devices SET enabled = ?, enabled_at = IF(? AND enabled_at IS NULL, CURRENT_TIMESTAMP(3), enabled_at)
		 WHERE id = ?`, on, on, id)
	return err
}

// SetCodesSynced stamps a code-list download.
func (r *Repo) SetCodesSynced(ctx context.Context, id uint64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE etims_devices SET codes_synced_at = CURRENT_TIMESTAMP(3) WHERE id = ?`, id)
	return err
}

// AdvanceInvoiceNo records the last number KRA accepted (never moves back).
func (r *Repo) AdvanceInvoiceNo(ctx context.Context, id, no uint64) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE etims_devices SET last_invoice_no = GREATEST(last_invoice_no, ?) WHERE id = ?`, no, id)
	return err
}

// NextItemSeq takes the device's next item sequence number.
func (r *Repo) NextItemSeq(ctx context.Context, id uint64) (uint64, error) {
	var n uint64
	err := db.WithTx(ctx, r.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE etims_devices SET last_item_seq = last_item_seq + 1 WHERE id = ?`, id); err != nil {
			return err
		}
		return tx.GetContext(ctx, &n, `SELECT last_item_seq FROM etims_devices WHERE id = ?`, id)
	})
	return n, err
}

// HasNumberedInvoices reports whether KRA has seen any invoice of a device.
func (r *Repo) HasNumberedInvoices(ctx context.Context, deviceID uint64) (bool, error) {
	var n int
	err := r.db.GetContext(ctx, &n,
		`SELECT COUNT(*) FROM etims_invoices WHERE device_id = ? AND invc_no IS NOT NULL`, deviceID)
	return n > 0, err
}

// ---- queue -------------------------------------------------------------------

// Sweep creates the invoice rows a device still owes KRA: sales recorded since
// it was enabled, refunds of those sales (credit notes) and voids of sales
// KRA already signed (credit notes). Unsent invoices of voided sales are
// cancelled. Idempotent (unique source key).
func (r *Repo) Sweep(ctx context.Context, d Device) error {
	if d.EnabledAt == nil {
		return nil
	}
	stmts := []string{
		// Sales (a voided sale nobody sent yet is never sent).
		`INSERT IGNORE INTO etims_invoices (tenant_id, branch_id, device_id, source_type, source_id, sale_id,
		   receipt_type, trd_invc_no, total)
		 SELECT s.tenant_id, s.branch_id, ?, 'sale', s.id, s.id, 'S', CAST(s.receipt_no AS CHAR), s.total
		 FROM sales s
		 WHERE s.tenant_id = ? AND s.branch_id = ? AND s.created_at >= ? AND s.status <> 'voided'`,
		// Refunds of sales that have an invoice.
		`INSERT IGNORE INTO etims_invoices (tenant_id, branch_id, device_id, source_type, source_id, sale_id,
		   receipt_type, trd_invc_no, total)
		 SELECT r.tenant_id, e.branch_id, ?, 'return', r.id, r.sale_id, 'R', CONCAT('R', r.return_no), r.refund_amount
		 FROM sale_returns r
		 JOIN etims_invoices e ON e.tenant_id = r.tenant_id AND e.source_type = 'sale' AND e.source_id = r.sale_id
		 WHERE r.tenant_id = ? AND e.branch_id = ? AND r.created_at >= ? AND r.status = 'completed'
		   AND e.status <> 'cancelled'`,
		// Voids of sales whose invoice KRA holds.
		`INSERT IGNORE INTO etims_invoices (tenant_id, branch_id, device_id, source_type, source_id, sale_id,
		   receipt_type, trd_invc_no, total)
		 SELECT s.tenant_id, s.branch_id, ?, 'void', s.id, s.id, 'R', CONCAT('V', s.receipt_no), s.total
		 FROM sales s
		 JOIN etims_invoices e ON e.tenant_id = s.tenant_id AND e.source_type = 'sale' AND e.source_id = s.id
		 WHERE s.tenant_id = ? AND s.branch_id = ? AND s.created_at >= ? AND s.status = 'voided'
		   AND (e.status IN ('signed','review') OR e.invc_no IS NOT NULL)`,
	}
	for _, q := range stmts {
		if _, err := r.db.ExecContext(ctx, q, d.ID, d.TenantID, d.BranchID, *d.EnabledAt); err != nil {
			return err
		}
	}
	// A voided sale whose invoice never got a number: nothing to tell KRA.
	_, err := r.db.ExecContext(ctx,
		`UPDATE etims_invoices e JOIN sales s ON s.id = e.source_id
		 SET e.status = 'cancelled', e.last_error = 'Sale voided before it was sent to KRA'
		 WHERE e.device_id = ? AND e.source_type = 'sale' AND s.status = 'voided'
		   AND e.invc_no IS NULL AND e.status IN ('pending','rejected')`, d.ID)
	return err
}

// EnqueueSale creates a sale's invoice row right away (the sale-time path).
func (r *Repo) EnqueueSale(ctx context.Context, d Device, saleID uint64) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT IGNORE INTO etims_invoices (tenant_id, branch_id, device_id, source_type, source_id, sale_id,
		   receipt_type, trd_invc_no, total)
		 SELECT s.tenant_id, s.branch_id, ?, 'sale', s.id, s.id, 'S', CAST(s.receipt_no AS CHAR), s.total
		 FROM sales s WHERE s.id = ? AND s.tenant_id = ? AND s.branch_id = ? AND s.status <> 'voided'`,
		d.ID, saleID, d.TenantID, d.BranchID)
	return err
}

const invoiceCols = `e.id, e.tenant_id, e.branch_id, e.device_id, e.source_type, e.source_id, e.sale_id,
	e.receipt_type, e.trd_invc_no, e.invc_no, e.org_invc_no, e.status, e.attempts, e.next_attempt_at,
	e.last_error, e.result_cd, e.total, e.rcpt_no, e.tot_rcpt_no, e.intrl_data, e.rcpt_sign,
	e.sdc_datetime, e.cu_id, e.signed_at, e.created_at, e.updated_at,
	b.name AS branch_name, s.receipt_no, s.public_id AS sale_public_id`

const invoiceJoins = ` FROM etims_invoices e JOIN branches b ON b.id = e.branch_id JOIN sales s ON s.id = e.sale_id`

// Queue returns a device's pending invoices in order.
func (r *Repo) Queue(ctx context.Context, deviceID uint64, limit int) ([]Invoice, error) {
	var out []Invoice
	err := r.db.SelectContext(ctx, &out, `SELECT `+invoiceCols+invoiceJoins+`
		 WHERE e.device_id = ? AND e.status = 'pending' ORDER BY e.id LIMIT ?`, deviceID, limit)
	return out, err
}

// InvoiceBySource finds the invoice of a sale/return/void.
func (r *Repo) InvoiceBySource(ctx context.Context, tenantID uint64, sourceType string, sourceID uint64) (Invoice, error) {
	var inv Invoice
	err := r.db.GetContext(ctx, &inv, `SELECT `+invoiceCols+invoiceJoins+`
		 WHERE e.tenant_id = ? AND e.source_type = ? AND e.source_id = ?`, tenantID, sourceType, sourceID)
	return inv, err
}

// Invoice loads one invoice with its request/response bodies.
func (r *Repo) Invoice(ctx context.Context, tenantID, id uint64) (Invoice, error) {
	var inv Invoice
	err := r.db.GetContext(ctx, &inv, `SELECT `+invoiceCols+`, e.request, e.response`+invoiceJoins+`
		 WHERE e.tenant_id = ? AND e.id = ?`, tenantID, id)
	return inv, err
}

// AssignNumber gives an invoice its KRA number before the first send.
func (r *Repo) AssignNumber(ctx context.Context, id, no uint64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE etims_invoices SET invc_no = ? WHERE id = ? AND invc_no IS NULL`, no, id)
	return err
}

// SetOrigin records the original invoice number a credit note refers to.
func (r *Repo) SetOrigin(ctx context.Context, id, org uint64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE etims_invoices SET org_invc_no = ? WHERE id = ?`, org, id)
	return err
}

// Signed stores KRA's signature.
type Signed struct {
	RcptNo, TotRcptNo             uint64
	IntrlData, RcptSign, SdcDT    string
	CUID, ResultCd, Request, Resp string
}

// MarkSigned completes an invoice.
func (r *Repo) MarkSigned(ctx context.Context, id uint64, s Signed) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE etims_invoices SET status = 'signed', attempts = attempts + 1, result_cd = ?, last_error = '',
		   rcpt_no = ?, tot_rcpt_no = ?, intrl_data = ?, rcpt_sign = ?, sdc_datetime = ?, cu_id = ?,
		   request = ?, response = ?, signed_at = CURRENT_TIMESTAMP(3)
		 WHERE id = ?`,
		s.ResultCd, s.RcptNo, s.TotRcptNo, s.IntrlData, s.RcptSign, s.SdcDT, s.CUID, s.Request, s.Resp, id)
	return err
}

// MarkRetry keeps an invoice pending (its number, if any, is kept).
func (r *Repo) MarkRetry(ctx context.Context, id uint64, next time.Time, code, msg, request, resp string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE etims_invoices SET attempts = attempts + 1, next_attempt_at = ?, result_cd = ?, last_error = ?,
		   request = COALESCE(NULLIF(?, ''), request), response = COALESCE(NULLIF(?, ''), response)
		 WHERE id = ?`, next, code, truncate(msg, 500), request, resp, id)
	return err
}

// MarkFailed ends an invoice in rejected/review. A rejected invoice gives
// its number back (KRA never accepted it), so the sequence stays gap-free.
func (r *Repo) MarkFailed(ctx context.Context, id uint64, status, code, msg, request, resp string, releaseNumber bool) error {
	q := `UPDATE etims_invoices SET status = ?, attempts = attempts + 1, result_cd = ?, last_error = ?,
		   request = COALESCE(NULLIF(?, ''), request), response = COALESCE(NULLIF(?, ''), response)`
	if releaseNumber {
		q += `, invc_no = NULL`
	}
	_, err := r.db.ExecContext(ctx, q+` WHERE id = ?`, status, code, truncate(msg, 500), request, resp, id)
	return err
}

// ReleaseNumber gives an unsent invoice's number back (device problem).
func (r *Repo) ReleaseNumber(ctx context.Context, id uint64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE etims_invoices SET invc_no = NULL WHERE id = ?`, id)
	return err
}

// Requeue puts a rejected/review invoice back in the queue.
func (r *Repo) Requeue(ctx context.Context, tenantID, id uint64) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE etims_invoices SET status = 'pending', next_attempt_at = CURRENT_TIMESTAMP(3), last_error = ''
		 WHERE tenant_id = ? AND id = ? AND status IN ('rejected','review')`, tenantID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ListFilter narrows the invoice list.
type ListFilter struct {
	Status    string
	BranchIDs []uint64 // nil = all
	Search    string
	Page      int
	PerPage   int
}

// List pages invoices.
func (r *Repo) List(ctx context.Context, tenantID uint64, f ListFilter) ([]Invoice, int, error) {
	w := ` WHERE e.tenant_id = ?`
	args := []any{tenantID}
	if f.Status != "" {
		w += ` AND e.status = ?`
		args = append(args, f.Status)
	}
	if f.BranchIDs != nil {
		if len(f.BranchIDs) == 0 {
			return []Invoice{}, 0, nil
		}
		q, a, err := sqlx.In(` AND e.branch_id IN (?)`, f.BranchIDs)
		if err != nil {
			return nil, 0, err
		}
		w += q
		args = append(args, a...)
	}
	if f.Search != "" {
		w += ` AND (e.trd_invc_no LIKE ? OR CAST(e.invc_no AS CHAR) = ?)`
		args = append(args, "%"+f.Search+"%", f.Search)
	}
	var total int
	if err := r.db.GetContext(ctx, &total, r.db.Rebind(`SELECT COUNT(*)`+invoiceJoins+w), args...); err != nil {
		return nil, 0, err
	}
	var out []Invoice
	err := r.db.SelectContext(ctx, &out, r.db.Rebind(`SELECT `+invoiceCols+invoiceJoins+w+
		` ORDER BY e.id DESC LIMIT ? OFFSET ?`), append(args, f.PerPage, (f.Page-1)*f.PerPage)...)
	return out, total, err
}

// Counts are invoices per status.
type Counts struct {
	Pending   int        `db:"pending" json:"pending"`
	Signed    int        `db:"signed" json:"signed"`
	Rejected  int        `db:"rejected" json:"rejected"`
	Review    int        `db:"review" json:"review"`
	Cancelled int        `db:"cancelled" json:"cancelled"`
	Oldest    *time.Time `db:"oldest" json:"oldest_pending_at"`
}

// Summary counts a tenant's invoices.
func (r *Repo) Summary(ctx context.Context, tenantID uint64) (Counts, error) {
	var c Counts
	err := r.db.GetContext(ctx, &c,
		`SELECT COALESCE(SUM(status='pending'),0) AS pending, COALESCE(SUM(status='signed'),0) AS signed,
		        COALESCE(SUM(status='rejected'),0) AS rejected, COALESCE(SUM(status='review'),0) AS review,
		        COALESCE(SUM(status='cancelled'),0) AS cancelled,
		        MIN(CASE WHEN status='pending' THEN created_at END) AS oldest
		 FROM etims_invoices WHERE tenant_id = ?`, tenantID)
	return c, err
}

// ---- source documents ----------------------------------------------------------

// SaleHead is what a sale invoice needs from the sale.
type SaleHead struct {
	ID           uint64          `db:"id"`
	TenantID     uint64          `db:"tenant_id"`
	BranchID     uint64          `db:"branch_id"`
	ReceiptNo    uint64          `db:"receipt_no"`
	Total        decimal.Decimal `db:"total"`
	SoldAt       time.Time       `db:"sold_at"`
	BuyerPIN     string          `db:"buyer_pin"`
	BuyerName    string          `db:"buyer_name"`
	CustomerPIN  string          `db:"customer_pin"`
	CustomerName string          `db:"customer_name"`
	CashierID    string          `db:"cashier_public_id"`
	CashierName  string          `db:"cashier_name"`
	BusinessName string          `db:"business_name"`
	Address      string          `db:"address"`
	VoidedAt     *time.Time      `db:"voided_at"`
}

// Sale loads a sale header.
func (r *Repo) Sale(ctx context.Context, tenantID, saleID uint64) (SaleHead, error) {
	var h SaleHead
	err := r.db.GetContext(ctx, &h,
		`SELECT s.id, s.tenant_id, s.branch_id, s.receipt_no, s.total, s.sold_at, s.buyer_pin, s.buyer_name,
		        COALESCE(c.kra_pin,'') AS customer_pin, COALESCE(c.name,'') AS customer_name,
		        COALESCE(u.public_id,'') AS cashier_public_id, COALESCE(u.name,'') AS cashier_name,
		        t.name AS business_name, COALESCE(t.address,'') AS address, s.voided_at
		 FROM sales s JOIN tenants t ON t.id = s.tenant_id
		 LEFT JOIN customers c ON c.id = s.customer_id
		 LEFT JOIN users u ON u.id = s.cashier_id
		 WHERE s.tenant_id = ? AND s.id = ?`, tenantID, saleID)
	return h, err
}

// SaleLine is a sold line with the product's eTIMS attributes.
type SaleLine struct {
	ItemID      uint64           `db:"id"`
	LineNo      int              `db:"line_no"`
	ProductID   uint64           `db:"product_id"`
	VariantID   *uint64          `db:"variant_id"`
	Name        string           `db:"name"`
	Qty         decimal.Decimal  `db:"qty"`
	UnitPrice   decimal.Decimal  `db:"unit_price"`
	Discount    decimal.Decimal  `db:"discount"`
	TaxRate     *decimal.Decimal `db:"tax_rate"`
	TaxCode     *string          `db:"tax_code"`
	Tax         decimal.Decimal  `db:"tax"`
	Total       decimal.Decimal  `db:"total"`
	Kind        string           `db:"kind"`
	SellBy      string           `db:"sell_by"`
	ProductName string           `db:"product_name"`
	ProductTax  *string          `db:"product_tax_code"`
	ProductVat  *decimal.Decimal `db:"product_vat_rate"`
	ItemClass   *string          `db:"etims_item_class"`
	PkgUnit     *string          `db:"etims_pkg_unit"`
	QtyUnit     *string          `db:"etims_qty_unit"`
	Origin      *string          `db:"origin_country"`
	Price       decimal.Decimal  `db:"price"`
	Barcode     *string          `db:"barcode"`
}

const lineSelect = `SELECT i.id, i.line_no, i.product_id, i.variant_id, i.name, i.qty, i.unit_price, i.discount,
	i.tax_rate, i.tax_code, i.tax, i.total, p.kind, p.sell_by, p.name AS product_name,
	p.tax_code AS product_tax_code, p.vat_rate AS product_vat_rate, p.etims_item_class,
	p.etims_pkg_unit, p.etims_qty_unit, p.origin_country, p.price,
	(SELECT bc.barcode FROM product_barcodes bc WHERE bc.product_id = p.id
	   AND (bc.variant_id <=> i.variant_id) ORDER BY bc.id LIMIT 1) AS barcode
	FROM sale_items i JOIN products p ON p.id = i.product_id`

// SaleLines loads a sale's lines.
func (r *Repo) SaleLines(ctx context.Context, saleID uint64) ([]SaleLine, error) {
	var out []SaleLine
	err := r.db.SelectContext(ctx, &out, lineSelect+` WHERE i.sale_id = ? ORDER BY i.line_no`, saleID)
	return out, err
}

// ReturnHead is a refund header.
type ReturnHead struct {
	ID          uint64          `db:"id"`
	SaleID      uint64          `db:"sale_id"`
	ReturnNo    uint64          `db:"return_no"`
	Amount      decimal.Decimal `db:"refund_amount"`
	CreatedAt   time.Time       `db:"created_at"`
	CreatorID   string          `db:"creator_public_id"`
	CreatorName string          `db:"creator_name"`
}

// Return loads a refund.
func (r *Repo) Return(ctx context.Context, tenantID, id uint64) (ReturnHead, error) {
	var h ReturnHead
	err := r.db.GetContext(ctx, &h,
		`SELECT r.id, r.sale_id, r.return_no, r.refund_amount, r.created_at,
		        COALESCE(u.public_id,'') AS creator_public_id, COALESCE(u.name,'') AS creator_name
		 FROM sale_returns r LEFT JOIN users u ON u.id = r.created_by
		 WHERE r.tenant_id = ? AND r.id = ?`, tenantID, id)
	return h, err
}

// ReturnLine is a refunded quantity of a sold line.
type ReturnLine struct {
	SaleLine
	ReturnQty    decimal.Decimal `db:"return_qty"`
	ReturnAmount decimal.Decimal `db:"return_amount"`
}

// ReturnLines loads the lines of a refund.
func (r *Repo) ReturnLines(ctx context.Context, returnID uint64) ([]ReturnLine, error) {
	var out []ReturnLine
	q := `SELECT x.*, ri.qty AS return_qty, ri.amount AS return_amount FROM sale_return_items ri
	      JOIN (` + lineSelect + `) x ON x.id = ri.sale_item_id WHERE ri.return_id = ? ORDER BY x.line_no`
	err := r.db.SelectContext(ctx, &out, q, returnID)
	return out, err
}

// PaymentTotals sums a sale's confirmed tenders per method.
func (r *Repo) PaymentTotals(ctx context.Context, saleID uint64) (map[string]decimal.Decimal, error) {
	var rows []struct {
		Method string          `db:"method"`
		Amount decimal.Decimal `db:"amount"`
	}
	if err := r.db.SelectContext(ctx, &rows,
		`SELECT method, SUM(amount) AS amount FROM sale_payments
		 WHERE sale_id = ? AND amount > 0 GROUP BY method`, saleID); err != nil {
		return nil, err
	}
	out := map[string]decimal.Decimal{}
	for _, r := range rows {
		out[r.Method] = r.Amount
	}
	return out, nil
}

// ---- items -------------------------------------------------------------------

// Item is a product registered with a device.
type Item struct {
	ID           uint64     `db:"id"`
	DeviceID     uint64     `db:"device_id"`
	ProductID    uint64     `db:"product_id"`
	VariantKey   uint64     `db:"variant_key"`
	ItemCd       string     `db:"item_cd"`
	ItemClsCd    string     `db:"item_cls_cd"`
	TaxCode      string     `db:"tax_code"`
	Name         string     `db:"name"`
	Fingerprint  string     `db:"fingerprint"`
	RegisteredAt *time.Time `db:"registered_at"`
	LastError    string     `db:"last_error"`
}

// ItemFor loads a registration (sql.ErrNoRows when none).
func (r *Repo) ItemFor(ctx context.Context, deviceID, productID, variantKey uint64) (Item, error) {
	var it Item
	err := r.db.GetContext(ctx, &it,
		`SELECT id, device_id, product_id, variant_key, item_cd, item_cls_cd, tax_code, name, fingerprint,
		        registered_at, last_error
		 FROM etims_items WHERE device_id = ? AND product_id = ? AND variant_key = ?`, deviceID, productID, variantKey)
	return it, err
}

// SaveItem upserts a registration attempt.
func (r *Repo) SaveItem(ctx context.Context, tenantID uint64, it Item, ok bool, lastErr string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO etims_items (tenant_id, device_id, product_id, variant_key, item_cd, item_cls_cd, tax_code,
		   name, fingerprint, registered_at, last_error)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, IF(?, CURRENT_TIMESTAMP(3), NULL), ?)
		 ON DUPLICATE KEY UPDATE item_cls_cd = VALUES(item_cls_cd), tax_code = VALUES(tax_code),
		   name = VALUES(name), fingerprint = IF(?, VALUES(fingerprint), fingerprint),
		   registered_at = IF(?, CURRENT_TIMESTAMP(3), registered_at), last_error = VALUES(last_error)`,
		tenantID, it.DeviceID, it.ProductID, it.VariantKey, it.ItemCd, it.ItemClsCd, it.TaxCode,
		truncate(it.Name, 200), it.Fingerprint, ok, truncate(lastErr, 500), ok, ok)
	return err
}

// ---- code lists ----------------------------------------------------------------

// Code is one entry of a KRA code list.
type Code struct {
	Class string `db:"code_class" json:"class"`
	Code  string `db:"code" json:"code"`
	Name  string `db:"name" json:"name"`
}

// Codes lists a code class.
func (r *Repo) Codes(ctx context.Context, class string) ([]Code, error) {
	var out []Code
	err := r.db.SelectContext(ctx, &out,
		`SELECT code_class, code, name FROM etims_codes WHERE code_class = ? AND in_use = 1 ORDER BY sort, code`, class)
	return out, err
}

// UpsertCode stores a code list entry.
func (r *Repo) UpsertCode(ctx context.Context, class, code, name string, sort int, inUse bool) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO etims_codes (code_class, code, name, sort, in_use) VALUES (?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE name = VALUES(name), sort = VALUES(sort), in_use = VALUES(in_use)`,
		class, code, truncate(name, 160), sort, inUse)
	return err
}

// ItemClass is a KRA item classification.
type ItemClass struct {
	Code    string  `db:"code" json:"code"`
	Name    string  `db:"name" json:"name"`
	Level   int     `db:"level" json:"level"`
	TaxCode *string `db:"tax_code" json:"tax_code"`
}

// UpsertItemClass stores a classification.
func (r *Repo) UpsertItemClass(ctx context.Context, c ItemClass, inUse bool) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO etims_item_classes (code, name, level, tax_code, in_use) VALUES (?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE name = VALUES(name), level = VALUES(level), tax_code = VALUES(tax_code),
		   in_use = VALUES(in_use)`, c.Code, truncate(c.Name, 200), c.Level, c.TaxCode, inUse)
	return err
}

// SearchItemClasses finds classifications by code prefix or name.
func (r *Repo) SearchItemClasses(ctx context.Context, q string, limit int) ([]ItemClass, error) {
	var out []ItemClass
	err := r.db.SelectContext(ctx, &out,
		`SELECT code, name, level, tax_code FROM etims_item_classes
		 WHERE in_use = 1 AND (code LIKE ? OR name LIKE ?) ORDER BY level DESC, name LIMIT ?`,
		q+"%", "%"+q+"%", limit)
	return out, err
}

// ItemClassCount is how many KRA item classifications are cached.
func (r *Repo) ItemClassCount(ctx context.Context) (int, error) {
	var n int
	err := r.db.GetContext(ctx, &n, `SELECT COUNT(*) FROM etims_item_classes`)
	return n, err
}

// ---- readiness -----------------------------------------------------------------

// ProductGap is a product that cannot be submitted yet.
type ProductGap struct {
	PublicID string `db:"public_id" json:"id"`
	SKU      string `db:"sku" json:"sku"`
	Name     string `db:"name" json:"name"`
}

// UnclassifiedProducts lists active products missing a tax type or a KRA
// item classification.
func (r *Repo) UnclassifiedProducts(ctx context.Context, tenantID uint64, missing string, limit int) ([]ProductGap, int, error) {
	cond := `tax_code IS NULL`
	if missing == "item_class" {
		cond = `(etims_item_class IS NULL OR etims_item_class = '')`
	}
	var n int
	if err := r.db.GetContext(ctx, &n,
		`SELECT COUNT(*) FROM products WHERE tenant_id = ? AND status = 'active' AND `+cond, tenantID); err != nil {
		return nil, 0, err
	}
	var out []ProductGap
	err := r.db.SelectContext(ctx, &out,
		`SELECT public_id, sku, name FROM products WHERE tenant_id = ? AND status = 'active' AND `+cond+`
		 ORDER BY name LIMIT ?`, tenantID, limit)
	return out, n, err
}

// TenantPIN is the business KRA PIN on the profile.
func (r *Repo) TenantPIN(ctx context.Context, tenantID uint64) (string, error) {
	var pin sql.NullString
	err := r.db.GetContext(ctx, &pin, `SELECT kra_pin FROM tenants WHERE id = ?`, tenantID)
	return pin.String, err
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// isNotFound is db.IsNotFound for sql.ErrNoRows.
func isNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }

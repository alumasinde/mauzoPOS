package purchasing

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
)

func isDup(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "Duplicate entry") || strings.Contains(err.Error(), "1062"))
}

// Repo is the suppliers / invoices / payments store.
type Repo struct {
	db *sqlx.DB
}

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{db: conn} }

const supplierCols = `s.id, s.tenant_id, s.public_id, s.code, s.name, s.contact_name,
	s.phone, s.email, s.kra_pin, s.address, s.payment_terms, s.notes, s.status,
	s.created_at, s.updated_at,
	COALESCE((SELECT SUM(i.amount) FROM supplier_invoices i
		WHERE i.supplier_id = s.id AND i.status <> 'voided'), 0) AS invoiced,
	COALESCE((SELECT SUM(p.amount) FROM supplier_payments p
		WHERE p.supplier_id = s.id), 0) AS paid,
	COALESCE((SELECT SUM(r.total) FROM supplier_returns r
		WHERE r.supplier_id = s.id AND r.status = 'posted'), 0) AS return_credit,
	COALESCE((SELECT SUM(i.amount) FROM supplier_invoices i
		WHERE i.supplier_id = s.id AND i.status <> 'voided'), 0)
	- COALESCE((SELECT SUM(p.amount) FROM supplier_payments p
		WHERE p.supplier_id = s.id), 0)
	- COALESCE((SELECT SUM(r.total) FROM supplier_returns r
		WHERE r.supplier_id = s.id AND r.status = 'posted'), 0) AS balance`

// InsertSupplier creates a supplier row.
func (r *Repo) InsertSupplier(ctx context.Context, s *Supplier) error {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO suppliers (tenant_id, public_id, code, name, contact_name,
			phone, email, kra_pin, address, payment_terms, notes)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		s.TenantID, s.PublicID, s.Code, s.Name, s.ContactName,
		s.Phone, s.Email, s.KraPin, s.Address, s.PaymentTerms, s.Notes)
	if err != nil {
		return err
	}
	id, ierr := res.LastInsertId()
	if ierr != nil {
		return ierr
	}
	s.ID = uint64(id) //nolint:gosec // LastInsertId is non-negative on success
	return nil
}

// UpdateSupplier edits the mutable fields of a supplier.
func (r *Repo) UpdateSupplier(ctx context.Context, s *Supplier) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE suppliers SET code=?, name=?, contact_name=?, phone=?, email=?,
			kra_pin=?, address=?, payment_terms=?, notes=?
		 WHERE tenant_id=? AND id=?`,
		s.Code, s.Name, s.ContactName, s.Phone, s.Email,
		s.KraPin, s.Address, s.PaymentTerms, s.Notes,
		s.TenantID, s.ID)
	return err
}

// SupplierByPublic fetches one supplier (with balance summary).
func (r *Repo) SupplierByPublic(ctx context.Context, tenantID uint64, publicID string) (Supplier, error) {
	var s Supplier
	err := r.db.GetContext(ctx, &s,
		`SELECT `+supplierCols+` FROM suppliers s WHERE s.tenant_id=? AND s.public_id=?`,
		tenantID, publicID)
	return s, err
}

// SupplierIDByPublic resolves a public id to the internal id.
func (r *Repo) SupplierIDByPublic(ctx context.Context, q db.Querier, tenantID uint64, publicID string) (uint64, error) {
	var id uint64
	err := q.GetContext(ctx, &id,
		`SELECT id FROM suppliers WHERE tenant_id=? AND public_id=?`, tenantID, publicID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// ListSuppliers returns the paged supplier list.
func (r *Repo) ListSuppliers(ctx context.Context, tenantID uint64, status, search string, pg httpx.Page) ([]Supplier, int, error) {
	where := `s.tenant_id = ?`
	args := []any{tenantID}
	switch status {
	case "all":
		// no status filter
	case "":
		where += ` AND s.status = 'active'`
	default:
		where += ` AND s.status = ?`
		args = append(args, status)
	}
	if search != "" {
		where += ` AND (s.name LIKE ? OR s.code LIKE ? OR s.phone LIKE ?)`
		like := "%" + search + "%"
		args = append(args, like, like, like)
	}
	var total int
	if err := r.db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM suppliers s WHERE `+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []Supplier
	err := r.db.SelectContext(ctx, &rows,
		`SELECT `+supplierCols+` FROM suppliers s WHERE `+where+
			` ORDER BY s.name LIMIT ? OFFSET ?`,
		append(args, pg.Limit(), pg.Offset())...)
	return rows, total, err
}

// SupplierOpen returns counts that block archiving: open orders + unpaid invoices.
func (r *Repo) SupplierOpen(ctx context.Context, tenantID, supplierID uint64) (orders int, invoices int, err error) {
	if err = r.db.GetContext(ctx, &orders,
		`SELECT COUNT(*) FROM purchase_orders WHERE tenant_id=? AND supplier_id=?
		 AND status IN ('draft','approved','partially_received')`, tenantID, supplierID); err != nil {
		return 0, 0, err
	}
	err = r.db.GetContext(ctx, &invoices,
		`SELECT COUNT(*) FROM supplier_invoices WHERE tenant_id=? AND supplier_id=?
		 AND status IN ('unpaid','partial')`, tenantID, supplierID)
	return orders, invoices, err
}

// ArchiveSupplier marks a supplier archived.
func (r *Repo) ArchiveSupplier(ctx context.Context, tenantID, supplierID uint64) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE suppliers SET status='archived' WHERE tenant_id=? AND id=?`, tenantID, supplierID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// ---- invoices ---------------------------------------------------------------

const invoiceCols = `i.id, i.tenant_id, i.supplier_id, i.order_id, i.public_id,
	i.invoice_no, i.invoice_date, i.due_date, i.amount, i.paid, i.status, i.note,
	i.created_by, i.created_at,
	s.name AS supplier_name, s.public_id AS supplier_public_id,
	o.order_no, u.name AS created_by_name`

const invoiceJoins = `FROM supplier_invoices i
	JOIN suppliers s ON s.id = i.supplier_id
	LEFT JOIN purchase_orders o ON o.id = i.order_id
	LEFT JOIN users u ON u.id = i.created_by`

// InsertInvoice creates an invoice inside tx.
func (r *Repo) InsertInvoice(ctx context.Context, tx *sqlx.Tx, i *Invoice) error {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO supplier_invoices (tenant_id, supplier_id, order_id, public_id,
			invoice_no, invoice_date, due_date, amount, note, created_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		i.TenantID, i.SupplierID, i.OrderID, i.PublicID,
		i.InvoiceNo, i.InvoiceDate, i.DueDate, i.Amount, i.Note, i.CreatedBy)
	if err != nil {
		return err
	}
	id, ierr := res.LastInsertId()
	if ierr != nil {
		return ierr
	}
	i.ID = uint64(id) //nolint:gosec // LastInsertId is non-negative on success
	return nil
}

// InvoiceByPublic fetches one invoice (joined view).
func (r *Repo) InvoiceByPublic(ctx context.Context, q db.Querier, tenantID uint64, publicID string) (Invoice, error) {
	var i Invoice
	err := q.GetContext(ctx, &i,
		`SELECT `+invoiceCols+` `+invoiceJoins+` WHERE i.tenant_id=? AND i.public_id=?`,
		tenantID, publicID)
	return i, err
}

// ListInvoices returns the paged invoice list.
func (r *Repo) ListInvoices(ctx context.Context, tenantID uint64, supplierID uint64, status string, pg httpx.Page) ([]Invoice, int, error) {
	where := `i.tenant_id = ?`
	args := []any{tenantID}
	if supplierID != 0 {
		where += ` AND i.supplier_id = ?`
		args = append(args, supplierID)
	}
	if status != "" {
		where += ` AND i.status = ?`
		args = append(args, status)
	}
	var total int
	if err := r.db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM supplier_invoices i WHERE `+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []Invoice
	err := r.db.SelectContext(ctx, &rows,
		`SELECT `+invoiceCols+` `+invoiceJoins+` WHERE `+where+
			` ORDER BY i.invoice_date DESC, i.id DESC LIMIT ? OFFSET ?`,
		append(args, pg.Limit(), pg.Offset())...)
	return rows, total, err
}

// AddInvoicePayment applies a payment to an invoice inside tx and keeps
// paid/status in sync. The conditional UPDATE is atomic, so two concurrent
// payments cannot overshoot the outstanding amount; a fully-paid, voided or
// missing invoice matches no row.
func (r *Repo) AddInvoicePayment(ctx context.Context, tx *sqlx.Tx, invoiceID uint64, amount decimal.Decimal) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE supplier_invoices SET paid = paid + ?,
			status = CASE WHEN paid + ? >= amount THEN 'paid' ELSE 'partial' END
		 WHERE id=? AND status IN ('unpaid','partial') AND paid + ? <= amount`,
		amount, amount, invoiceID, amount)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var cnt int
		if err := tx.GetContext(ctx, &cnt,
			`SELECT COUNT(*) FROM supplier_invoices WHERE id=? AND status <> 'voided'`, invoiceID); err != nil {
			return err
		}
		if cnt == 0 {
			return ErrNotFound
		}
		return ErrOverpay
	}
	return nil
}

// VoidInvoice marks an invoice voided when it carries no payments.
func (r *Repo) VoidInvoice(ctx context.Context, tenantID, invoiceID uint64) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE supplier_invoices SET status='voided'
		 WHERE tenant_id=? AND id=? AND status='unpaid' AND paid = 0`, tenantID, invoiceID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotVoidable
	}
	return nil
}

// ---- payments ---------------------------------------------------------------

const paymentCols = `p.id, p.tenant_id, p.supplier_id, p.invoice_id, p.public_id,
	p.payment_no, p.method, p.amount, p.reference, p.paid_at, p.created_by, p.created_at,
	s.name AS supplier_name, s.public_id AS supplier_public_id,
	i.invoice_no, u.name AS created_by_name`

const paymentJoins = `FROM supplier_payments p
	JOIN suppliers s ON s.id = p.supplier_id
	LEFT JOIN supplier_invoices i ON i.id = p.invoice_id
	LEFT JOIN users u ON u.id = p.created_by`

// InsertPayment creates a payment inside tx.
func (r *Repo) InsertPayment(ctx context.Context, tx *sqlx.Tx, p *SupplierPayment) error {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO supplier_payments (tenant_id, supplier_id, invoice_id, public_id,
			payment_no, method, amount, reference, paid_at, created_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		p.TenantID, p.SupplierID, p.InvoiceID, p.PublicID,
		p.PaymentNo, p.Method, p.Amount, p.Reference, p.PaidAt, p.CreatedBy)
	if err != nil {
		return err
	}
	id, ierr := res.LastInsertId()
	if ierr != nil {
		return ierr
	}
	p.ID = uint64(id) //nolint:gosec // LastInsertId is non-negative on success
	return nil
}

// ListPayments returns the paged payment list.
func (r *Repo) ListPayments(ctx context.Context, tenantID, supplierID uint64, pg httpx.Page) ([]SupplierPayment, int, error) {
	where := `p.tenant_id = ?`
	args := []any{tenantID}
	if supplierID != 0 {
		where += ` AND p.supplier_id = ?`
		args = append(args, supplierID)
	}
	var total int
	if err := r.db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM supplier_payments p WHERE `+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []SupplierPayment
	err := r.db.SelectContext(ctx, &rows,
		`SELECT `+paymentCols+` `+paymentJoins+` WHERE `+where+
			` ORDER BY p.paid_at DESC, p.id DESC LIMIT ? OFFSET ?`,
		append(args, pg.Limit(), pg.Offset())...)
	return rows, total, err
}

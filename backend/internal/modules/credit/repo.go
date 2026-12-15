package credit

import (
	"context"

	"github.com/jmoiron/sqlx"
)

// Repo stores credit repayments.
type Repo struct{ conn *sqlx.DB }

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{conn: conn} }

const payCols = `id, tenant_id, public_id, customer_id, amount, method,
	reference, note, received_by, created_at`

// Create inserts a repayment inside the caller's transaction.
func (r *Repo) Create(ctx context.Context, q sqlx.ExecerContext, p *Payment) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO credit_payments (tenant_id, public_id, customer_id, amount,
		 method, reference, note, received_by) VALUES (?,?,?,?,?,?,?,?)`,
		p.TenantID, p.PublicID, p.CustomerID, p.Amount, p.Method,
		p.Reference, p.Note, p.ReceivedBy)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil && id > 0 {
		p.ID = uint64(id)
	}
	return nil
}

// ByCustomer lists a customer's repayments, newest first.
func (r *Repo) ByCustomer(ctx context.Context, tenantID, customerID uint64) ([]Payment, error) {
	out := []Payment{}
	return out, sqlx.SelectContext(ctx, r.conn, &out,
		`SELECT `+payCols+` FROM credit_payments
		 WHERE tenant_id = ? AND customer_id = ? ORDER BY id DESC LIMIT 200`, tenantID, customerID)
}

// RecentRow is a repayment with its customer hydrated for the activity feed.
type RecentRow struct {
	Payment
	CustomerPublic string `db:"customer_public"`
	CustomerName   string `db:"customer_name"`
}

// Recent lists repayments across the tenant (the credit page's activity feed).
func (r *Repo) Recent(ctx context.Context, tenantID uint64, limit int) ([]RecentRow, error) {
	out := []RecentRow{}
	return out, sqlx.SelectContext(ctx, r.conn, &out,
		`SELECT p.id, p.tenant_id, p.public_id, p.customer_id, p.amount, p.method,
		  p.reference, p.note, p.received_by, p.created_at,
		  c.public_id AS customer_public, c.name AS customer_name
		 FROM credit_payments p JOIN customers c ON c.id = p.customer_id
		 WHERE p.tenant_id = ? ORDER BY p.id DESC LIMIT ?`, tenantID, limit)
}

// Statement merges credit-sale charges and repayments, oldest first, so the
// caller can run a balance.
func (r *Repo) Statement(ctx context.Context, tenantID, customerID uint64) ([]StatementEntry, error) {
	out := []StatementEntry{}
	err := sqlx.SelectContext(ctx, r.conn, &out,
		`SELECT at, kind, ref, amount FROM (
		   SELECT s.sold_at AS at, 'charge' AS kind, s.receipt_no AS ref, p.amount AS amount
		     FROM sale_payments p JOIN sales s ON s.id = p.sale_id
		    WHERE p.tenant_id = ? AND p.method = 'credit' AND p.status = 'confirmed'
		      AND s.customer_id = ? AND s.status <> 'voided'
		   UNION ALL
		   SELECT r.created_at, 'repayment', r.public_id, -r.amount
		     FROM credit_payments r
		    WHERE r.tenant_id = ? AND r.customer_id = ?
		 ) t ORDER BY at, kind`, tenantID, customerID, tenantID, customerID)
	return out, err
}

// LockCustomer serializes concurrent repayments on the customer row inside tx.
func (r *Repo) LockCustomer(ctx context.Context, q sqlx.QueryerContext, tenantID, customerID uint64) error {
	var id uint64
	return sqlx.GetContext(ctx, q, &id,
		`SELECT id FROM customers WHERE tenant_id = ? AND id = ? FOR UPDATE`, tenantID, customerID)
}

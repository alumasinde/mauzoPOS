package loyalty

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// Repo stores loyalty transactions.
type Repo struct{ conn *sqlx.DB }

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{conn: conn} }

const txnCols = `id, tenant_id, customer_id, sale_id, points, kind, note,
	created_by, created_at`

// Insert appends a movement inside the caller's transaction.
func (r *Repo) Insert(ctx context.Context, q sqlx.ExecerContext, t *Txn) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO loyalty_txns (tenant_id, customer_id, sale_id, points, kind,
		 note, created_by) VALUES (?,?,?,?,?,?,?)`,
		t.TenantID, t.CustomerID, t.SaleID, t.Points, t.Kind, t.Note, t.CreatedBy)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil && id > 0 {
		t.ID = uint64(id)
	}
	return nil
}

// Balance is the customer's current points total (querier = conn or tx).
func (r *Repo) Balance(ctx context.Context, q sqlx.QueryerContext, tenantID, customerID uint64) (decimal.Decimal, error) {
	var v decimal.Decimal
	err := sqlx.GetContext(ctx, q, &v,
		`SELECT COALESCE(SUM(points),0) FROM loyalty_txns
		 WHERE tenant_id = ? AND customer_id = ?`, tenantID, customerID)
	return v, err
}

// LockCustomer serializes balance-changing writes on the customer row.
func (r *Repo) LockCustomer(ctx context.Context, q sqlx.QueryerContext, tenantID, customerID uint64) error {
	var id uint64
	return sqlx.GetContext(ctx, q, &id,
		`SELECT id FROM customers WHERE tenant_id = ? AND id = ? FOR UPDATE`, tenantID, customerID)
}

// ByCustomer lists a customer's movements, newest first.
func (r *Repo) ByCustomer(ctx context.Context, tenantID, customerID uint64, limit int) ([]Txn, error) {
	out := []Txn{}
	return out, sqlx.SelectContext(ctx, r.conn, &out,
		`SELECT `+txnCols+` FROM loyalty_txns
		 WHERE tenant_id = ? AND customer_id = ? ORDER BY id DESC LIMIT ?`, tenantID, customerID, limit)
}

// RecentRow is a movement with its customer and sale hydrated for the feed.
type RecentRow struct {
	Txn
	CustomerPublic string  `db:"customer_public"`
	CustomerName   string  `db:"customer_name"`
	SalePublic     *string `db:"sale_public"`
}

// Recent lists movements across the tenant.
func (r *Repo) Recent(ctx context.Context, tenantID uint64, limit int) ([]RecentRow, error) {
	out := []RecentRow{}
	return out, sqlx.SelectContext(ctx, r.conn, &out,
		`SELECT t.id, t.tenant_id, t.customer_id, t.sale_id, t.points, t.kind,
		  t.note, t.created_by, t.created_at,
		  c.public_id AS customer_public, c.name AS customer_name,
		  s.public_id AS sale_public
		 FROM loyalty_txns t
		 JOIN customers c ON c.id = t.customer_id
		 LEFT JOIN sales s ON s.id = t.sale_id
		 WHERE t.tenant_id = ? ORDER BY t.id DESC LIMIT ?`, tenantID, limit)
}

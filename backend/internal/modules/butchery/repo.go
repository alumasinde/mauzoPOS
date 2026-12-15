package butchery

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// Repo stores carcasses and their breakdowns.
type Repo struct{ conn *sqlx.DB }

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{conn: conn} }

const carcassCols = `k.id, k.tenant_id, k.public_id, k.branch_id, k.product_id,
	k.supplier_id, k.ref_no, k.weight_kg, k.cost, k.status, k.note,
	k.received_by, k.created_at,
	p.name AS product_name, p.sku AS product_sku, s.name AS supplier_name,
	(SELECT COALESCE(SUM(b.qty_kg),0) FROM butchery_breakdowns b
	 WHERE b.carcass_id = k.id) AS used_kg`

const carcassJoins = ` FROM butchery_carcasses k
	LEFT JOIN products p ON p.id = k.product_id
	LEFT JOIN suppliers s ON s.id = k.supplier_id`

// List returns carcasses, newest first, optionally filtered by status and
// branch scope.
func (r *Repo) List(ctx context.Context, tenantID uint64, status string, branchIDs []uint64, limit int) ([]Carcass, error) {
	q := `SELECT ` + carcassCols + carcassJoins + ` WHERE k.tenant_id = ?`
	args := []any{tenantID}
	if status != "" {
		q += ` AND k.status = ?`
		args = append(args, status)
	}
	if len(branchIDs) > 0 {
		q += ` AND k.branch_id IN (?)`
		args = append(args, branchIDs)
	}
	q += ` ORDER BY k.id DESC LIMIT ?`
	args = append(args, limit)
	q, args, err := sqlx.In(q, args...)
	if err != nil {
		return nil, err
	}
	out := []Carcass{}
	return out, sqlx.SelectContext(ctx, r.conn, &out, q, args...)
}

// ByPublicID loads one carcass.
func (r *Repo) ByPublicID(ctx context.Context, q sqlx.QueryerContext, tenantID uint64, publicID string) (Carcass, error) {
	var c Carcass
	err := sqlx.GetContext(ctx, q, &c,
		`SELECT `+carcassCols+carcassJoins+` WHERE k.tenant_id = ? AND k.public_id = ?`, tenantID, publicID)
	return c, err
}

// LockByPublicID loads a carcass FOR UPDATE inside a breakdown transaction.
func (r *Repo) LockByPublicID(ctx context.Context, q sqlx.QueryerContext, tenantID uint64, publicID string) (Carcass, error) {
	var c Carcass
	err := sqlx.GetContext(ctx, q, &c,
		`SELECT k.id, k.tenant_id, k.public_id, k.branch_id, k.product_id,
		  k.supplier_id, k.ref_no, k.weight_kg, k.cost, k.status, k.note,
		  k.received_by, k.created_at
		 FROM butchery_carcasses k
		 WHERE k.tenant_id = ? AND k.public_id = ? FOR UPDATE`, tenantID, publicID)
	return c, err
}

// Create inserts a carcass.
func (r *Repo) Create(ctx context.Context, c *Carcass) error {
	res, err := r.conn.ExecContext(ctx,
		`INSERT INTO butchery_carcasses (tenant_id, public_id, branch_id, product_id,
		 supplier_id, ref_no, weight_kg, cost, status, note, received_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		c.TenantID, c.PublicID, c.BranchID, c.ProductID, c.SupplierID, c.RefNo,
		c.WeightKg, c.Cost, c.Status, c.Note, c.ReceivedBy)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil && id > 0 {
		c.ID = uint64(id)
	}
	return nil
}

// SetStatus updates a carcass's status (open | closed).
func (r *Repo) SetStatus(ctx context.Context, q sqlx.ExecerContext, tenantID, id uint64, status string) error {
	_, err := q.ExecContext(ctx,
		`UPDATE butchery_carcasses SET status = ? WHERE tenant_id = ? AND id = ?`, status, tenantID, id)
	return err
}

// CreateBreakdown inserts a breakdown line inside the caller's transaction.
func (r *Repo) CreateBreakdown(ctx context.Context, q sqlx.ExecerContext, b *Breakdown) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO butchery_breakdowns (tenant_id, carcass_id, product_id, qty_kg,
		 expected_pct, note, created_by) VALUES (?,?,?,?,?,?,?)`,
		b.TenantID, b.CarcassID, b.ProductID, b.QtyKg, b.ExpectedPct, b.Note, b.CreatedBy)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil && id > 0 {
		b.ID = uint64(id)
	}
	return nil
}

// Breakdowns lists a carcass's cut lines, hydrated for display.
func (r *Repo) Breakdowns(ctx context.Context, tenantID, carcassID uint64) ([]Breakdown, error) {
	out := []Breakdown{}
	return out, sqlx.SelectContext(ctx, r.conn, &out,
		`SELECT b.id, b.tenant_id, b.carcass_id, b.product_id, b.qty_kg,
		  b.expected_pct, b.note, b.created_by, b.created_at,
		  p.name AS product_name, p.sku AS product_sku
		 FROM butchery_breakdowns b JOIN products p ON p.id = b.product_id
		 WHERE b.tenant_id = ? AND b.carcass_id = ? ORDER BY b.id`, tenantID, carcassID)
}

// UsedKg is the total already broken down (querier = conn or tx).
func (r *Repo) UsedKg(ctx context.Context, q sqlx.QueryerContext, tenantID, carcassID uint64) (decimal.Decimal, error) {
	var v decimal.Decimal
	err := sqlx.GetContext(ctx, q, &v,
		`SELECT COALESCE(SUM(qty_kg),0) FROM butchery_breakdowns
		 WHERE tenant_id = ? AND carcass_id = ?`, tenantID, carcassID)
	return v, err
}

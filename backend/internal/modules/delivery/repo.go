package delivery

import (
	"context"

	"github.com/jmoiron/sqlx"
)

// Repo stores delivery orders.
type Repo struct{ conn *sqlx.DB }

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{conn: conn} }

const cols = `o.id, o.tenant_id, o.public_id, o.branch_id, o.sale_id, o.customer_id,
	o.address, o.phone, o.rider_name, o.rider_phone, o.fee, o.status, o.note,
	o.created_by, o.created_at, o.dispatched_at, o.delivered_at,
	c.name AS customer_name, s.public_id AS sale_public, s.total AS sale_total`

const joins = ` FROM delivery_orders o
	LEFT JOIN customers c ON c.id = o.customer_id
	LEFT JOIN sales s ON s.id = o.sale_id`

// List returns orders, newest first, filtered by status and branch scope.
func (r *Repo) List(ctx context.Context, tenantID uint64, status string, branchIDs []uint64, limit int) ([]Order, error) {
	q := `SELECT ` + cols + joins + ` WHERE o.tenant_id = ?`
	args := []any{tenantID}
	if status != "" {
		q += ` AND o.status = ?`
		args = append(args, status)
	}
	if len(branchIDs) > 0 {
		q += ` AND o.branch_id IN (?)`
		args = append(args, branchIDs)
	}
	q += ` ORDER BY o.id DESC LIMIT ?`
	args = append(args, limit)
	q, args, err := sqlx.In(q, args...)
	if err != nil {
		return nil, err
	}
	out := []Order{}
	return out, sqlx.SelectContext(ctx, r.conn, &out, q, args...)
}

// ByPublicID loads one order.
func (r *Repo) ByPublicID(ctx context.Context, tenantID uint64, publicID string) (Order, error) {
	var o Order
	err := r.conn.GetContext(ctx, &o,
		`SELECT `+cols+joins+` WHERE o.tenant_id = ? AND o.public_id = ?`, tenantID, publicID)
	return o, err
}

// Create inserts an order.
func (r *Repo) Create(ctx context.Context, o *Order) error {
	res, err := r.conn.ExecContext(ctx,
		`INSERT INTO delivery_orders (tenant_id, public_id, branch_id, sale_id,
		 customer_id, address, phone, rider_name, rider_phone, fee, status,
		 note, created_by) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		o.TenantID, o.PublicID, o.BranchID, o.SaleID, o.CustomerID, o.Address,
		o.Phone, o.RiderName, o.RiderPhone, o.Fee, o.Status, o.Note, o.CreatedBy)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil && id > 0 {
		o.ID = uint64(id)
	}
	return nil
}

// Update edits the mutable fields and applies status timestamps.
func (r *Repo) Update(ctx context.Context, o *Order) error {
	_, err := r.conn.ExecContext(ctx,
		`UPDATE delivery_orders SET address=?, phone=?, rider_name=?, rider_phone=?,
		 fee=?, status=?, note=?, dispatched_at=?, delivered_at=?
		 WHERE tenant_id=? AND id=?`,
		o.Address, o.Phone, o.RiderName, o.RiderPhone, o.Fee, o.Status, o.Note,
		o.DispatchedAt, o.DeliveredAt, o.TenantID, o.ID)
	return err
}

// SaleIDByPublic resolves a sale public id to its row id (for attaching).
func (r *Repo) SaleIDByPublic(ctx context.Context, tenantID uint64, publicID string) (uint64, error) {
	var id uint64
	err := r.conn.GetContext(ctx, &id,
		`SELECT id FROM sales WHERE tenant_id = ? AND public_id = ?`, tenantID, publicID)
	return id, err
}

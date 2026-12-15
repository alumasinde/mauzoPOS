package purchasing

import (
	"context"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
)

// OrdersRepo is the purchase order / GRN / supplier return store.
type OrdersRepo struct {
	db *sqlx.DB
}

// NewOrdersRepo builds an OrdersRepo.
func NewOrdersRepo(conn *sqlx.DB) *OrdersRepo { return &OrdersRepo{db: conn} }

// NextCounter atomically increments a tenant counter inside tx and returns
// the new value (same sequence mechanism as sales receipts).
func (r *OrdersRepo) NextCounter(ctx context.Context, tx *sqlx.Tx, tenantID uint64, name string) (uint64, error) {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tenant_counters (tenant_id, name, value) VALUES (?,?,1)
		 ON DUPLICATE KEY UPDATE value = value + 1`, tenantID, name); err != nil {
		return 0, err
	}
	var v uint64
	if err := tx.GetContext(ctx, &v,
		`SELECT value FROM tenant_counters WHERE tenant_id = ? AND name = ?`, tenantID, name); err != nil {
		return 0, err
	}
	return v, nil
}

// ---- purchase orders ----------------------------------------------------------

const poCols = `o.id, o.tenant_id, o.branch_id, o.supplier_id, o.public_id, o.order_no,
	o.status, o.expected_date, o.subtotal, o.total, o.notes,
	o.created_by, o.approved_by, o.approved_at, o.cancelled_at, o.cancel_reason, o.created_at,
	b.name AS branch_name, s.name AS supplier_name, s.public_id AS supplier_public_id,
	uc.name AS created_by_name, COALESCE(ua.name, '') AS approved_by_name`

const poJoins = `FROM purchase_orders o
	JOIN branches b ON b.id = o.branch_id
	JOIN suppliers s ON s.id = o.supplier_id
	JOIN users uc ON uc.id = o.created_by
	LEFT JOIN users ua ON ua.id = o.approved_by`

// InsertOrder creates the header + items inside tx.
func (r *OrdersRepo) InsertOrder(ctx context.Context, tx *sqlx.Tx, o *PurchaseOrder) error {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO purchase_orders (tenant_id, branch_id, supplier_id, public_id, order_no,
			status, expected_date, subtotal, total, notes, created_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		o.TenantID, o.BranchID, o.SupplierID, o.PublicID, o.OrderNo,
		o.Status, o.ExpectedDate, o.Subtotal, o.Total, o.Notes, o.CreatedBy)
	if err != nil {
		return err
	}
	id, ierr := res.LastInsertId()
	if ierr != nil {
		return ierr
	}
	o.ID = uint64(id) //nolint:gosec // LastInsertId is non-negative on success
	return r.ReplaceItems(ctx, tx, o)
}

// ReplaceItems rewrites an order's item rows inside tx (used on create and on
// draft edits).
func (r *OrdersRepo) ReplaceItems(ctx context.Context, tx *sqlx.Tx, o *PurchaseOrder) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM purchase_order_items WHERE order_id = ?`, o.ID); err != nil {
		return err
	}
	for i := range o.Items {
		it := &o.Items[i]
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO purchase_order_items (tenant_id, order_id, line_no, product_id,
				variant_id, name, sku, qty, received_qty, unit_cost, total)
			 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			o.TenantID, o.ID, i+1, it.ProductID,
			it.VariantID, it.Name, it.SKU, it.Qty, it.ReceivedQty, it.UnitCost, it.Total); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx,
		`UPDATE purchase_orders SET subtotal=?, total=?, expected_date=?, notes=? WHERE id=?`,
		o.Subtotal, o.Total, o.ExpectedDate, o.Notes, o.ID)
	return err
}

// OrderByPublic fetches one order with items.
func (r *OrdersRepo) OrderByPublic(ctx context.Context, q db.Querier, tenantID uint64, publicID string) (PurchaseOrder, error) {
	var o PurchaseOrder
	err := q.GetContext(ctx, &o,
		`SELECT `+poCols+` `+poJoins+` WHERE o.tenant_id=? AND o.public_id=?`, tenantID, publicID)
	if err != nil {
		return o, err
	}
	o.Items, err = r.OrderItems(ctx, q, o.ID)
	return o, err
}

// OrderItems lists an order's lines with resolved product/variant public ids.
func (r *OrdersRepo) OrderItems(ctx context.Context, q db.Querier, orderID uint64) ([]POItem, error) {
	var rows []POItem
	err := q.SelectContext(ctx, &rows,
		`SELECT i.id, i.tenant_id, i.order_id, i.line_no, i.product_id, i.variant_id,
			i.name, i.sku, i.qty, i.received_qty, i.unit_cost, i.total,
			p.public_id AS product_public_id, v.public_id AS variant_public_id
		 FROM purchase_order_items i
		 JOIN products p ON p.id = i.product_id
		 LEFT JOIN product_variants v ON v.id = i.variant_id
		 WHERE i.order_id = ? ORDER BY i.line_no`, orderID)
	return rows, err
}

// ListOrdersFilter narrows the order list.
type ListOrdersFilter struct {
	BranchIDs  []uint64 // nil = all the actor can see
	BranchID   uint64
	SupplierID uint64
	Status     string // "" | draft | approved | partially_received | received | cancelled
	Receivable bool   // status approved|partially_received with open lines
}

// ListOrders returns the paged order list.
func (r *OrdersRepo) ListOrders(ctx context.Context, tenantID uint64, f ListOrdersFilter, pg httpx.Page) ([]PurchaseOrder, int, error) {
	where := `o.tenant_id = ?`
	args := []any{tenantID}
	if f.BranchIDs != nil {
		where += ` AND o.branch_id IN (` + placeholders(len(f.BranchIDs)) + `)`
		for _, id := range f.BranchIDs {
			args = append(args, id)
		}
	}
	if f.BranchID != 0 {
		where += ` AND o.branch_id = ?`
		args = append(args, f.BranchID)
	}
	if f.SupplierID != 0 {
		where += ` AND o.supplier_id = ?`
		args = append(args, f.SupplierID)
	}
	if f.Receivable {
		where += ` AND o.status IN ('approved','partially_received')
			AND EXISTS (SELECT 1 FROM purchase_order_items i
				WHERE i.order_id = o.id AND i.received_qty < i.qty)`
	} else if f.Status != "" {
		where += ` AND o.status = ?`
		args = append(args, f.Status)
	}
	var total int
	if err := r.db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM purchase_orders o WHERE `+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []PurchaseOrder
	err := r.db.SelectContext(ctx, &rows,
		`SELECT `+poCols+`,
			(SELECT COUNT(*) FROM purchase_order_items i WHERE i.order_id = o.id) AS line_count,
			(SELECT COALESCE(SUM(i.qty),0) FROM purchase_order_items i WHERE i.order_id = o.id) AS ordered_qty,
			(SELECT COALESCE(SUM(i.received_qty),0) FROM purchase_order_items i WHERE i.order_id = o.id) AS received_qty
		 `+poJoins+` WHERE `+where+
			` ORDER BY o.created_at DESC, o.id DESC LIMIT ? OFFSET ?`,
		append(args, pg.Limit(), pg.Offset())...)
	return rows, total, err
}

// UpdateOrderStatus sets the status column inside tx.
func (r *OrdersRepo) UpdateOrderStatus(ctx context.Context, tx *sqlx.Tx, orderID uint64, status string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE purchase_orders SET status=? WHERE id=?`, status, orderID)
	return err
}

// ApproveOrder stamps the approval inside tx (draft rows only - a lost race
// affects no row and the caller reports ErrNotApprovable).
func (r *OrdersRepo) ApproveOrder(ctx context.Context, tx *sqlx.Tx, orderID, actorID uint64, at time.Time) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE purchase_orders SET status='approved', approved_by=?, approved_at=?
		 WHERE id=? AND status='draft'`, actorID, at, orderID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotApprovable
	}
	return nil
}

// CancelOrder stamps the cancellation inside tx (blocked once goods arrived).
func (r *OrdersRepo) CancelOrder(ctx context.Context, tx *sqlx.Tx, orderID uint64, reason string, at time.Time) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE purchase_orders SET status='cancelled', cancelled_at=?, cancel_reason=?
		 WHERE id=? AND status IN ('draft','approved')
		 AND NOT EXISTS (SELECT 1 FROM purchase_order_items i
			WHERE i.order_id = purchase_orders.id AND i.received_qty > 0)`,
		at, reason, orderID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotCancellable
	}
	return nil
}

// AddReceived increments a line's received_qty inside tx, refusing to exceed
// the ordered qty (returns ErrOverReceive).
func (r *OrdersRepo) AddReceived(ctx context.Context, tx *sqlx.Tx, itemID uint64, qty decimal.Decimal) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE purchase_order_items SET received_qty = received_qty + ?
		 WHERE id=? AND received_qty + ? <= qty`, qty, itemID, qty)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrOverReceive
	}
	return nil
}

// RefreshOrderStatus recomputes an order's status from its lines inside tx:
// fully received → 'received', some qty in → 'partially_received', else
// unchanged ('approved').
func (r *OrdersRepo) RefreshOrderStatus(ctx context.Context, tx *sqlx.Tx, orderID uint64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE purchase_orders o SET o.status = CASE
			WHEN NOT EXISTS (SELECT 1 FROM purchase_order_items i
				WHERE i.order_id = o.id AND i.received_qty < i.qty) THEN 'received'
			WHEN EXISTS (SELECT 1 FROM purchase_order_items i
				WHERE i.order_id = o.id AND i.received_qty > 0) THEN 'partially_received'
			ELSE o.status END
		 WHERE o.id = ?`, orderID)
	return err
}

// ---- goods received notes ------------------------------------------------------

const grnCols = `g.id, g.tenant_id, g.branch_id, g.order_id, g.supplier_id, g.public_id,
	g.grn_no, g.status, g.note, g.received_at, g.created_by, g.created_at,
	o.order_no, o.public_id AS order_public_id,
	s.name AS supplier_name, b.name AS branch_name, u.name AS created_by_name`

const grnJoins = `FROM goods_received_notes g
	JOIN purchase_orders o ON o.id = g.order_id
	JOIN suppliers s ON s.id = g.supplier_id
	JOIN branches b ON b.id = g.branch_id
	JOIN users u ON u.id = g.created_by`

// InsertGRN creates the header + items inside tx.
func (r *OrdersRepo) InsertGRN(ctx context.Context, tx *sqlx.Tx, g *GRN) error {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO goods_received_notes (tenant_id, branch_id, order_id, supplier_id,
			public_id, grn_no, status, note, received_at, created_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		g.TenantID, g.BranchID, g.OrderID, g.SupplierID,
		g.PublicID, g.GRNNo, g.Status, g.Note, g.ReceivedAt, g.CreatedBy)
	if err != nil {
		return err
	}
	id, ierr := res.LastInsertId()
	if ierr != nil {
		return ierr
	}
	g.ID = uint64(id) //nolint:gosec // LastInsertId is non-negative on success
	for i := range g.Items {
		it := &g.Items[i]
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO grn_items (tenant_id, grn_id, order_item_id, product_id, variant_id,
				batch_no, expiry_date, qty, unit_cost)
			 VALUES (?,?,?,?,?,?,?,?,?)`,
			g.TenantID, g.ID, it.OrderItemID, it.ProductID, it.VariantID,
			it.BatchNo, it.ExpiryDate, it.Qty, it.UnitCost); err != nil {
			return err
		}
	}
	return nil
}

// GRNByPublic fetches one GRN with items.
func (r *OrdersRepo) GRNByPublic(ctx context.Context, tenantID uint64, publicID string) (GRN, error) {
	var g GRN
	err := r.db.GetContext(ctx, &g,
		`SELECT `+grnCols+` `+grnJoins+` WHERE g.tenant_id=? AND g.public_id=?`, tenantID, publicID)
	if err != nil {
		return g, err
	}
	g.Items, err = r.GRNItems(ctx, g.ID)
	return g, err
}

// GRNItems lists a GRN's lines.
func (r *OrdersRepo) GRNItems(ctx context.Context, grnID uint64) ([]GRNItem, error) {
	var rows []GRNItem
	err := r.db.SelectContext(ctx, &rows,
		`SELECT i.id, i.tenant_id, i.grn_id, i.order_item_id, i.product_id, i.variant_id,
			i.batch_no, i.expiry_date, i.qty, i.unit_cost,
			oi.name AS item_name, oi.sku AS item_sku,
			p.public_id AS product_public_id, v.public_id AS variant_public_id
		 FROM grn_items i
		 JOIN purchase_order_items oi ON oi.id = i.order_item_id
		 JOIN products p ON p.id = i.product_id
		 LEFT JOIN product_variants v ON v.id = i.variant_id
		 WHERE i.grn_id = ? ORDER BY i.id`, grnID)
	return rows, err
}

// ListGRNs returns the paged GRN list.
func (r *OrdersRepo) ListGRNs(ctx context.Context, tenantID uint64, f ListOrdersFilter, pg httpx.Page) ([]GRN, int, error) {
	where := `g.tenant_id = ?`
	args := []any{tenantID}
	if f.BranchIDs != nil {
		where += ` AND g.branch_id IN (` + placeholders(len(f.BranchIDs)) + `)`
		for _, id := range f.BranchIDs {
			args = append(args, id)
		}
	}
	if f.BranchID != 0 {
		where += ` AND g.branch_id = ?`
		args = append(args, f.BranchID)
	}
	if f.SupplierID != 0 {
		where += ` AND g.supplier_id = ?`
		args = append(args, f.SupplierID)
	}
	var total int
	if err := r.db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM goods_received_notes g WHERE `+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []GRN
	err := r.db.SelectContext(ctx, &rows,
		`SELECT `+grnCols+` `+grnJoins+` WHERE `+where+
			` ORDER BY g.received_at DESC, g.id DESC LIMIT ? OFFSET ?`,
		append(args, pg.Limit(), pg.Offset())...)
	return rows, total, err
}

// ---- supplier returns ------------------------------------------------------------

const sretCols = `r.id, r.tenant_id, r.branch_id, r.supplier_id, r.public_id, r.return_no,
	r.status, r.reason, r.total, r.created_by, r.created_at,
	s.name AS supplier_name, s.public_id AS supplier_public_id,
	b.name AS branch_name, u.name AS created_by_name`

const sretJoins = `FROM supplier_returns r
	JOIN suppliers s ON s.id = r.supplier_id
	JOIN branches b ON b.id = r.branch_id
	JOIN users u ON u.id = r.created_by`

// InsertReturn creates the header + items inside tx.
func (r *OrdersRepo) InsertReturn(ctx context.Context, tx *sqlx.Tx, ret *SupplierReturn) error {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO supplier_returns (tenant_id, branch_id, supplier_id, public_id,
			return_no, status, reason, total, created_by)
		 VALUES (?,?,?,?,?,?,?,?,?)`,
		ret.TenantID, ret.BranchID, ret.SupplierID, ret.PublicID,
		ret.ReturnNo, ret.Status, ret.Reason, ret.Total, ret.CreatedBy)
	if err != nil {
		return err
	}
	id, ierr := res.LastInsertId()
	if ierr != nil {
		return ierr
	}
	ret.ID = uint64(id) //nolint:gosec // LastInsertId is non-negative on success
	for i := range ret.Items {
		it := &ret.Items[i]
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO supplier_return_items (tenant_id, return_id, product_id, variant_id,
				batch_no, qty, unit_cost)
			 VALUES (?,?,?,?,?,?,?)`,
			ret.TenantID, ret.ID, it.ProductID, it.VariantID,
			it.BatchNo, it.Qty, it.UnitCost); err != nil {
			return err
		}
	}
	return nil
}

// ReturnByPublic fetches one supplier return with items.
func (r *OrdersRepo) ReturnByPublic(ctx context.Context, tenantID uint64, publicID string) (SupplierReturn, error) {
	var ret SupplierReturn
	err := r.db.GetContext(ctx, &ret,
		`SELECT `+sretCols+` `+sretJoins+` WHERE r.tenant_id=? AND r.public_id=?`, tenantID, publicID)
	if err != nil {
		return ret, err
	}
	ret.Items, err = r.ReturnItems(ctx, ret.ID)
	return ret, err
}

// ReturnItems lists a return's lines.
func (r *OrdersRepo) ReturnItems(ctx context.Context, returnID uint64) ([]SupplierReturnItem, error) {
	var rows []SupplierReturnItem
	err := r.db.SelectContext(ctx, &rows,
		`SELECT i.id, i.return_id, i.product_id, i.variant_id, i.batch_no, i.qty, i.unit_cost,
			p.name AS item_name, p.sku AS item_sku,
			p.public_id AS product_public_id, v.public_id AS variant_public_id
		 FROM supplier_return_items i
		 JOIN products p ON p.id = i.product_id
		 LEFT JOIN product_variants v ON v.id = i.variant_id
		 WHERE i.return_id = ? ORDER BY i.id`, returnID)
	return rows, err
}

// ListReturns returns the paged supplier-return list.
func (r *OrdersRepo) ListReturns(ctx context.Context, tenantID uint64, f ListOrdersFilter, pg httpx.Page) ([]SupplierReturn, int, error) {
	where := `r.tenant_id = ?`
	args := []any{tenantID}
	if f.BranchIDs != nil {
		where += ` AND r.branch_id IN (` + placeholders(len(f.BranchIDs)) + `)`
		for _, id := range f.BranchIDs {
			args = append(args, id)
		}
	}
	if f.BranchID != 0 {
		where += ` AND r.branch_id = ?`
		args = append(args, f.BranchID)
	}
	if f.SupplierID != 0 {
		where += ` AND r.supplier_id = ?`
		args = append(args, f.SupplierID)
	}
	var total int
	if err := r.db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM supplier_returns r WHERE `+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []SupplierReturn
	err := r.db.SelectContext(ctx, &rows,
		`SELECT `+sretCols+` `+sretJoins+` WHERE `+where+
			` ORDER BY r.created_at DESC, r.id DESC LIMIT ? OFFSET ?`,
		append(args, pg.Limit(), pg.Offset())...)
	return rows, total, err
}

// ProductCost is the products.cost fallback for return valuations.
func (r *OrdersRepo) ProductCost(ctx context.Context, tenantID, productID uint64) (decimal.Decimal, error) {
	var c decimal.Decimal
	err := r.db.GetContext(ctx, &c,
		`SELECT COALESCE(cost, 0) FROM products WHERE tenant_id=? AND id=?`, tenantID, productID)
	return c, err
}

// placeholders builds "?,?,?" for IN clauses.
func placeholders(n int) string {
	if n <= 0 {
		return "NULL"
	}
	out := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ","
		}
		out += "?"
	}
	return out
}

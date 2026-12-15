package reports

import (
	"context"
	"fmt"
	"strings"

	"github.com/jmoiron/sqlx"
)

// Repo runs the report queries. Reports are read-only views over the sales,
// inventory, M-Pesa and purchasing tables - no schema of their own.
type Repo struct {
	db *sqlx.DB
}

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{db: conn} }

// window builds the shared WHERE clause: tenant, optional date window on the
// given column, and the actor's visible branches.
func window(tenantID uint64, f Filter, alias, dateCol string) (string, []any) {
	where := alias + ".tenant_id = ?"
	args := []any{tenantID}
	if f.From != nil {
		where += " AND " + alias + "." + dateCol + " >= ?"
		args = append(args, *f.From)
	}
	if f.To != nil {
		where += " AND " + alias + "." + dateCol + " < ?"
		args = append(args, *f.To)
	}
	if f.BranchID != 0 {
		where += " AND " + alias + ".branch_id = ?"
		args = append(args, f.BranchID)
	} else if f.BranchIDs != nil {
		where += " AND " + alias + ".branch_id IN (" + placeholders(len(f.BranchIDs)) + ")"
		for _, id := range f.BranchIDs {
			args = append(args, id)
		}
	}
	return where, args
}

// ---- sales report ---------------------------------------------------------------

// SalesSummary aggregates the window's headline numbers. Refunds are the
// (positive) total of refund payments in the same window.
func (r *Repo) SalesSummary(ctx context.Context, tenantID uint64, f Filter) (SalesSummary, error) {
	var s SalesSummary
	where, args := window(tenantID, f, "s", "sold_at")
	if err := r.db.GetContext(ctx, &s,
		`SELECT COUNT(*) AS count,
			COALESCE(SUM(s.subtotal),0) AS subtotal,
			COALESCE(SUM(s.discount),0) AS discount,
			COALESCE(SUM(s.tax),0) AS tax,
			COALESCE(SUM(s.total),0) AS total
		 FROM sales s WHERE `+where+` AND s.status <> 'voided'`, args...); err != nil {
		return s, err
	}
	payWhere, payArgs := window(tenantID, f, "s", "created_at")
	err := r.db.GetContext(ctx, &s.Refunds,
		`SELECT COALESCE(SUM(p.amount),0) FROM sale_payments p
		 JOIN sales s ON s.id = p.sale_id
		 WHERE `+payWhere+` AND p.status = 'refunded'`, payArgs...)
	return s, err
}

// SalesRows returns the sales report grouped by one of
// day|product|category|cashier|branch|payment.
func (r *Repo) SalesRows(ctx context.Context, tenantID uint64, f Filter, groupBy string) ([]SalesRow, error) {
	base, args := window(tenantID, f, "s", "sold_at")
	base += ` AND s.status <> 'voided'`
	var q string
	switch groupBy {
	case "day":
		q = `SELECT DATE_FORMAT(s.sold_at, '%Y-%m-%d') AS label, '' AS detail, COUNT(*) AS count,
			COALESCE(SUM((SELECT COALESCE(SUM(i.qty),0) FROM sale_items i WHERE i.sale_id = s.id)),0) AS qty,
			SUM(s.subtotal) AS subtotal, SUM(s.discount) AS discount,
			SUM(s.tax) AS tax, SUM(s.total) AS total
		 FROM sales s WHERE ` + base + ` GROUP BY DATE_FORMAT(s.sold_at, '%Y-%m-%d') ORDER BY label DESC`
	case "product":
		q = `SELECT i.name AS label, i.sku AS detail, COUNT(DISTINCT s.id) AS count,
			SUM(i.qty) AS qty, SUM(i.qty * i.unit_price) AS subtotal,
			SUM(i.discount) AS discount, SUM(i.tax) AS tax, SUM(i.total) AS total
		 FROM sale_items i JOIN sales s ON s.id = i.sale_id WHERE ` + base +
			` GROUP BY i.product_id, i.variant_id, i.name, i.sku ORDER BY total DESC`
	case "category":
		q = `SELECT COALESCE(c.name, 'Uncategorised') AS label, '' AS detail,
			COUNT(DISTINCT s.id) AS count, SUM(i.qty) AS qty,
			SUM(i.qty * i.unit_price) AS subtotal, SUM(i.discount) AS discount,
			SUM(i.tax) AS tax, SUM(i.total) AS total
		 FROM sale_items i JOIN sales s ON s.id = i.sale_id
		 JOIN products p ON p.id = i.product_id
		 LEFT JOIN categories c ON c.id = p.category_id
		 WHERE ` + base + ` GROUP BY c.name ORDER BY total DESC`
	case "cashier":
		q = `SELECT COALESCE(u.name, 'Unknown') AS label, '' AS detail,
			COUNT(*) AS count,
			COALESCE(SUM((SELECT COALESCE(SUM(i.qty),0) FROM sale_items i WHERE i.sale_id = s.id)),0) AS qty,
			SUM(s.subtotal) AS subtotal,
			SUM(s.discount) AS discount, SUM(s.tax) AS tax, SUM(s.total) AS total
		 FROM sales s LEFT JOIN users u ON u.id = s.cashier_id
		 WHERE ` + base + ` GROUP BY u.name ORDER BY total DESC`
	case "branch":
		q = `SELECT b.name AS label, '' AS detail, COUNT(*) AS count,
			COALESCE(SUM((SELECT COALESCE(SUM(i.qty),0) FROM sale_items i WHERE i.sale_id = s.id)),0) AS qty,
			SUM(s.subtotal) AS subtotal, SUM(s.discount) AS discount,
			SUM(s.tax) AS tax, SUM(s.total) AS total
		 FROM sales s JOIN branches b ON b.id = s.branch_id
		 WHERE ` + base + ` GROUP BY b.name ORDER BY total DESC`
	case "payment":
		payWhere, payArgs := window(tenantID, f, "s", "sold_at")
		q = `SELECT p.method AS label, '' AS detail, COUNT(DISTINCT s.id) AS count, 0 AS qty,
			0 AS subtotal, 0 AS discount, 0 AS tax,
			SUM(CASE WHEN p.status='refunded' THEN -p.amount ELSE p.amount END) AS total
		 FROM sale_payments p JOIN sales s ON s.id = p.sale_id
		 WHERE ` + payWhere + ` AND s.status <> 'voided' AND p.status IN ('confirmed','refunded')
		 GROUP BY p.method ORDER BY total DESC`
		args = payArgs
	default:
		return nil, fmt.Errorf("unknown group_by %q", groupBy)
	}
	var rows []SalesRow
	return rows, r.db.SelectContext(ctx, &rows, q, args...)
}

// ---- tax report ---------------------------------------------------------------

// TaxRows groups sold line items by their VAT rate band.
func (r *Repo) TaxRows(ctx context.Context, tenantID uint64, f Filter) ([]TaxRow, error) {
	base, args := window(tenantID, f, "s", "sold_at")
	var rows []TaxRow
	return rows, r.db.SelectContext(ctx, &rows,
		`SELECT CASE WHEN i.tax_rate IS NULL THEN 'Exempt / non-VAT'
			ELSE CONCAT(TRIM(TRAILING '.' FROM TRIM(TRAILING '0' FROM CAST(i.tax_rate AS CHAR))), '%') END AS rate,
			COUNT(DISTINCT s.id) AS sales, SUM(i.qty) AS qty,
			SUM(i.total - i.tax) AS taxable, SUM(i.tax) AS tax, SUM(i.total) AS gross
		 FROM sale_items i JOIN sales s ON s.id = i.sale_id
		 WHERE `+base+` AND s.status <> 'voided'
		 GROUP BY i.tax_rate ORDER BY i.tax_rate IS NULL, i.tax_rate`, args...)
}

// ---- inventory reports -------------------------------------------------------------

// ValuationRows values current stock per product per branch at weighted
// average cost (stock_balances.avg_cost).
func (r *Repo) ValuationRows(ctx context.Context, tenantID uint64, f Filter) ([]ValuationRow, error) {
	where := `b.tenant_id = ? AND b.qty > 0`
	args := []any{tenantID}
	if f.BranchID != 0 {
		where += ` AND b.branch_id = ?`
		args = append(args, f.BranchID)
	} else if f.BranchIDs != nil {
		where += ` AND b.branch_id IN (` + placeholders(len(f.BranchIDs)) + `)`
		for _, id := range f.BranchIDs {
			args = append(args, id)
		}
	}
	var rows []ValuationRow
	return rows, r.db.SelectContext(ctx, &rows,
		`SELECT p.name AS product, p.sku AS sku, COALESCE(v.name,'') AS variant,
			br.name AS branch,
			SUM(b.qty) AS qty,
			SUM(b.qty * b.avg_cost) / SUM(b.qty) AS avg_cost,
			SUM(b.qty * b.avg_cost) AS value
		 FROM stock_balances b
		 JOIN products p ON p.id = b.product_id
		 LEFT JOIN product_variants v ON v.id = b.variant_id AND v.id <> 0
		 JOIN branches br ON br.id = b.branch_id
		 WHERE `+where+`
		 GROUP BY b.branch_id, br.name, b.product_id, b.variant_id, p.name, p.sku, v.name
		 ORDER BY value DESC`, args...)
}

// MovementRows totals stock movements per product over the window.
func (r *Repo) MovementRows(ctx context.Context, tenantID uint64, f Filter) ([]MovementRow, error) {
	where, args := window(tenantID, f, "m", "created_at")
	var rows []MovementRow
	return rows, r.db.SelectContext(ctx, &rows,
		`SELECT p.name AS product, p.sku AS sku,
			COALESCE(SUM(CASE WHEN m.kind='receive' AND m.qty>0 THEN m.qty END),0) AS received,
			COALESCE(SUM(CASE WHEN m.kind='sale' THEN -m.qty END),0) AS sold,
			COALESCE(SUM(CASE WHEN m.kind='return' AND m.qty>0 THEN m.qty END),0) AS returned,
			COALESCE(SUM(CASE WHEN m.kind IN ('adjust','count') THEN m.qty END),0) AS adjusted,
			COALESCE(SUM(CASE WHEN m.kind IN ('waste','supplier_return') THEN -m.qty END),0) AS wasted,
			COALESCE(SUM(m.qty),0) AS net
		 FROM stock_movements m JOIN products p ON p.id = m.product_id
		 WHERE `+where+`
		 GROUP BY m.product_id, p.name, p.sku ORDER BY p.name`, args...)
}

// ExpiryRows lists batches whose expiry falls inside the next f.Days days.
func (r *Repo) ExpiryRows(ctx context.Context, tenantID uint64, f Filter) ([]ExpiryRow, error) {
	where := `b.tenant_id = ? AND b.qty > 0 AND pb.expiry_date IS NOT NULL
		AND pb.expiry_date > '1000-01-01'
		AND pb.expiry_date <= DATE_ADD(DATE(UTC_TIMESTAMP() + INTERVAL 3 HOUR), INTERVAL ? DAY)`
	args := []any{tenantID, f.Days}
	if f.BranchID != 0 {
		where += ` AND b.branch_id = ?`
		args = append(args, f.BranchID)
	} else if f.BranchIDs != nil {
		where += ` AND b.branch_id IN (` + placeholders(len(f.BranchIDs)) + `)`
		for _, id := range f.BranchIDs {
			args = append(args, id)
		}
	}
	var rows []ExpiryRow
	return rows, r.db.SelectContext(ctx, &rows,
		`SELECT p.name AS product, p.sku AS sku, COALESCE(v.name,'') AS variant,
			br.name AS branch, pb.batch_no, pb.expiry_date AS expiry,
			COALESCE(DATEDIFF(pb.expiry_date, DATE(UTC_TIMESTAMP() + INTERVAL 3 HOUR)),0) AS days,
			SUM(b.qty) AS qty, SUM(b.qty * b.avg_cost) AS value
		 FROM stock_balances b
		 JOIN product_batches pb ON pb.id = b.batch_id
		 JOIN products p ON p.id = b.product_id
		 LEFT JOIN product_variants v ON v.id = b.variant_id AND v.id <> 0
		 JOIN branches br ON br.id = b.branch_id
		 WHERE `+where+`
		 GROUP BY b.branch_id, br.name, b.product_id, b.variant_id, b.batch_id,
			p.name, p.sku, v.name, pb.batch_no, pb.expiry_date
		 ORDER BY pb.expiry_date`, args...)
}

// DeadStockRows lists products holding stock whose last 'sale' movement is
// older than f.Days (or never).
func (r *Repo) DeadStockRows(ctx context.Context, tenantID uint64, f Filter) ([]DeadStockRow, error) {
	where := `b.tenant_id = ? AND b.qty > 0`
	args := []any{tenantID}
	if f.BranchID != 0 {
		where += ` AND b.branch_id = ?`
		args = append(args, f.BranchID)
	} else if f.BranchIDs != nil {
		where += ` AND b.branch_id IN (` + placeholders(len(f.BranchIDs)) + `)`
		for _, id := range f.BranchIDs {
			args = append(args, id)
		}
	}
	var rows []DeadStockRow
	return rows, r.db.SelectContext(ctx, &rows,
		`SELECT p.name AS product, p.sku AS sku, COALESCE(v.name,'') AS variant,
			br.name AS branch, SUM(b.qty) AS qty, SUM(b.qty * b.avg_cost) AS value,
			(SELECT MAX(m.created_at) FROM stock_movements m
				WHERE m.tenant_id = b.tenant_id AND m.branch_id = b.branch_id
				  AND m.product_id = b.product_id AND m.variant_id = b.variant_id
				  AND m.kind = 'sale') AS last_sale
		 FROM stock_balances b
		 JOIN products p ON p.id = b.product_id
		 LEFT JOIN product_variants v ON v.id = b.variant_id AND v.id <> 0
		 JOIN branches br ON br.id = b.branch_id
		 WHERE `+where+`
		 GROUP BY b.branch_id, br.name, b.product_id, b.variant_id, p.name, p.sku, v.name,
			b.tenant_id, b.product_id, b.variant_id
		 HAVING last_sale IS NULL OR last_sale < DATE_SUB(NOW(), INTERVAL ? DAY)
		 ORDER BY value DESC`,
		append(args, f.Days)...)
}

// ---- M-Pesa reconciliation ---------------------------------------------------------

// MpesaRows breaks confirmed collections down by day and allocation state.
func (r *Repo) MpesaRows(ctx context.Context, tenantID uint64, f Filter) ([]MpesaRow, error) {
	where, args := window(tenantID, f, "t", "created_at")
	var rows []MpesaRow
	return rows, r.db.SelectContext(ctx, &rows,
		`SELECT DATE_FORMAT(t.created_at, '%Y-%m-%d') AS day, COUNT(*) AS collections,
			SUM(t.amount) AS collected,
			COALESCE(SUM(CASE WHEN t.allocated_sale_id IS NOT NULL THEN t.amount END),0) AS allocated,
			COALESCE(SUM(CASE WHEN t.allocated_sale_id IS NULL THEN t.amount END),0) AS unallocated
		 FROM mpesa_transactions t
		 WHERE `+where+` AND t.kind <> 'reversal' AND t.status = 'success'
		 GROUP BY DATE_FORMAT(t.created_at, '%Y-%m-%d') ORDER BY day DESC`, args...)
}

// MpesaSummary totals the reconciliation state for the window.
func (r *Repo) MpesaSummary(ctx context.Context, tenantID uint64, f Filter) (MpesaReport, error) {
	var rep MpesaReport
	where, args := window(tenantID, f, "t", "created_at")
	if err := r.db.GetContext(ctx, &rep,
		`SELECT COUNT(*) AS collections, COALESCE(SUM(t.amount),0) AS collected,
			COALESCE(SUM(CASE WHEN t.allocated_sale_id IS NOT NULL THEN t.amount END),0) AS allocated,
			COALESCE(SUM(CASE WHEN t.allocated_sale_id IS NULL THEN t.amount END),0) AS unallocated,
			SUM(CASE WHEN t.allocated_sale_id IS NOT NULL THEN 1 ELSE 0 END) AS allocated_count,
			SUM(CASE WHEN t.allocated_sale_id IS NULL THEN 1 ELSE 0 END) AS unallocated_count
		 FROM mpesa_transactions t
		 WHERE `+where+` AND t.kind <> 'reversal' AND t.status = 'success'`, args...); err != nil {
		return rep, err
	}
	if err := r.db.GetContext(ctx, &rep.Pending,
		`SELECT COUNT(*) FROM mpesa_transactions t
		 WHERE `+where+` AND t.kind <> 'reversal' AND t.status IN ('initiated','pending')`, args...); err != nil {
		return rep, err
	}
	err := r.db.GetContext(ctx, &rep.Reversed,
		`SELECT COALESCE(SUM(r.amount),0) FROM mpesa_reversals r
		 WHERE r.tenant_id = ? AND r.status = 'reversed'`, tenantID)
	return rep, err
}

// ---- consolidated branches ---------------------------------------------------------

// dateWindow is window() without the branch predicates: per-branch subqueries
// correlate on the outer branch row instead.
func dateWindow(tenantID uint64, f Filter, alias, dateCol string) (string, []any) {
	where := alias + ".tenant_id = ?"
	args := []any{tenantID}
	if f.From != nil {
		where += " AND " + alias + "." + dateCol + " >= ?"
		args = append(args, *f.From)
	}
	if f.To != nil {
		where += " AND " + alias + "." + dateCol + " < ?"
		args = append(args, *f.To)
	}
	return where, args
}

// BranchRows is the multi-branch comparison: trading + stock position per
// branch the actor can see.
func (r *Repo) BranchRows(ctx context.Context, tenantID uint64, f Filter) ([]BranchRow, error) {
	salesWhere, salesArgs := dateWindow(tenantID, f, "s", "sold_at")
	salesWhere += ` AND s.branch_id = b.id AND s.status <> 'voided'`
	mpesaWhere, mpesaArgs := dateWindow(tenantID, f, "t", "created_at")
	mpesaWhere += ` AND t.branch_id = b.id AND t.kind <> 'reversal' AND t.status = 'success'`
	branchWhere := `b.tenant_id = ?`
	branchArgs := []any{tenantID}
	if f.BranchID != 0 {
		branchWhere += ` AND b.id = ?`
		branchArgs = append(branchArgs, f.BranchID)
	} else if f.BranchIDs != nil {
		branchWhere += ` AND b.id IN (` + placeholders(len(f.BranchIDs)) + `)`
		for _, id := range f.BranchIDs {
			branchArgs = append(branchArgs, id)
		}
	}
	salesSub := `(SELECT %s FROM sales s WHERE ` + salesWhere + `)`
	var rows []BranchRow
	err := r.db.SelectContext(ctx, &rows,
		`SELECT b.id AS branch_id, b.name AS branch,`+
			fmt.Sprintf(salesSub, `COUNT(*)`)+` AS sales_count,`+
			fmt.Sprintf(salesSub, `COALESCE(SUM(s.total),0)`)+` AS sales_total,`+
			fmt.Sprintf(salesSub, `COALESCE(SUM(s.tax),0)`)+` AS tax,
			(SELECT COALESCE(SUM(t.amount),0) FROM mpesa_transactions t
				WHERE `+mpesaWhere+`) AS mpesa_collected,
			(SELECT COALESCE(SUM(sb.qty * sb.avg_cost),0) FROM stock_balances sb
				WHERE sb.tenant_id = b.tenant_id AND sb.branch_id = b.id AND sb.qty > 0) AS stock_value,
			(SELECT COUNT(*) FROM reorder_levels rl
				WHERE rl.tenant_id = b.tenant_id AND rl.branch_id = b.id
				  AND (SELECT COALESCE(SUM(sb.qty),0) FROM stock_balances sb
						WHERE sb.tenant_id = rl.tenant_id AND sb.branch_id = rl.branch_id
						  AND sb.product_id = rl.product_id AND sb.variant_id = rl.variant_id) <= rl.min_qty) AS low_stock
		 FROM branches b WHERE `+branchWhere+` ORDER BY b.name`,
		append(append(append(salesArgs, salesArgs...), append(salesArgs, mpesaArgs...)...), branchArgs...)...)
	// Arg order: sales_count, sales_total, tax (each re-uses salesArgs),
	// mpesa_collected, then the outer branch filter.
	return rows, err
}

// ---- platform analytics ---------------------------------------------------------------

// PlatformOverview aggregates cross-tenant usage stats for the platform
// console. Tenant scoping intentionally does not apply.
func (r *Repo) PlatformOverview(ctx context.Context) (PlatformOverview, error) {
	var o PlatformOverview
	o.TenantsByStatus = map[string]int{}
	type statusRow struct {
		Status string `db:"status"`
		Count  int    `db:"count"`
	}
	var statuses []statusRow
	if err := r.db.SelectContext(ctx, &statuses,
		`SELECT status, COUNT(*) AS count FROM tenants GROUP BY status`); err != nil {
		return o, err
	}
	for _, s := range statuses {
		o.TenantsByStatus[s.Status] = s.Count
		o.TenantsTotal += s.Count
	}
	if err := r.db.GetContext(ctx, &o.UsersTotal, `SELECT COUNT(*) FROM users`); err != nil {
		return o, err
	}
	if err := r.db.GetContext(ctx, &o.TerminalsTotal, `SELECT COUNT(*) FROM pos_terminals`); err != nil {
		return o, err
	}
	if err := r.db.GetContext(ctx, &o.TerminalsOnline,
		`SELECT COUNT(*) FROM pos_terminals
		 WHERE last_seen_at IS NOT NULL AND last_seen_at >= DATE_SUB(NOW(), INTERVAL 3 MINUTE)`); err != nil {
		return o, err
	}
	if err := r.db.GetContext(ctx, &o.ActiveTenants30d,
		`SELECT COUNT(DISTINCT tenant_id) FROM sales
		 WHERE sold_at >= DATE_SUB(NOW(), INTERVAL 30 DAY) AND status <> 'voided'`); err != nil {
		return o, err
	}
	if err := r.db.GetContext(ctx, &o.SalesTotal30d,
		`SELECT COALESCE(SUM(total),0) FROM sales
		 WHERE sold_at >= DATE_SUB(NOW(), INTERVAL 30 DAY) AND status <> 'voided'`); err != nil {
		return o, err
	}
	if err := r.platformHealth(ctx, &o); err != nil {
		return o, err
	}
	return o, r.db.SelectContext(ctx, &o.TopTenants,
		`SELECT t.name AS tenant, t.slug AS slug, t.status AS status,
			COUNT(s.id) AS sales, COALESCE(SUM(s.total),0) AS total
		 FROM tenants t LEFT JOIN sales s ON s.tenant_id = t.id
			AND s.sold_at >= DATE_SUB(NOW(), INTERVAL 30 DAY) AND s.status <> 'voided'
		 GROUP BY t.id, t.name, t.slug, t.status ORDER BY total DESC LIMIT 10`)
}

// platformHealth adds offline-sync and eTIMS totals across tenants.
func (r *Repo) platformHealth(ctx context.Context, o *PlatformOverview) error {
	if err := r.db.GetContext(ctx, &o.Sync,
		`SELECT COALESCE(SUM(sync_pending),0) AS pending_sales, COALESCE(SUM(sync_failed),0) AS failed_sales,
			COALESCE(SUM(sync_pending + sync_failed > 0),0) AS tills_backlog
		 FROM pos_terminals WHERE status = 'active'`); err != nil {
		return err
	}
	if err := r.db.GetContext(ctx, &o.Sync.OpenConflicts,
		`SELECT COUNT(*) FROM sync_conflicts WHERE status = 'open'`); err != nil {
		return err
	}
	if err := r.db.GetContext(ctx, &o.Sync.OpenDeadLetters,
		`SELECT COUNT(*) FROM sync_dead_letters WHERE status = 'open'`); err != nil {
		return err
	}
	if err := r.db.GetContext(ctx, &o.Etims,
		`SELECT
			(SELECT COUNT(*) FROM etims_devices WHERE enabled = 1 AND status = 'active') AS devices_live,
			(SELECT COUNT(*) FROM etims_devices WHERE enabled = 1 AND status = 'error') AS devices_error,
			COALESCE(SUM(status = 'pending'),0) AS pending,
			COALESCE(SUM(status = 'rejected'),0) AS rejected,
			COALESCE(SUM(status = 'review'),0) AS review
		 FROM etims_invoices WHERE status IN ('pending','rejected','review')`); err != nil {
		return err
	}
	return nil
}

// TillsNeedingAttention lists tills across tenants with an upload backlog,
// refused sales, open conflicts or no contact for a day (platform).
func (r *Repo) TillsNeedingAttention(ctx context.Context, limit int) ([]TillHealth, error) {
	out := []TillHealth{}
	err := r.db.SelectContext(ctx, &out,
		`SELECT t.name AS tenant, t.slug, b.name AS branch, p.name AS terminal, p.app_version, p.last_seen_at,
			p.sync_pending, p.sync_failed, p.sync_oldest_pending_at, p.sync_last_error,
			(SELECT COUNT(*) FROM sync_conflicts c WHERE c.terminal_id = p.id AND c.status = 'open') AS open_conflicts,
			(SELECT COUNT(*) FROM sync_dead_letters d WHERE d.terminal_id = p.id AND d.status = 'open') AS open_dead_letters
		 FROM pos_terminals p
		 JOIN tenants t ON t.id = p.tenant_id
		 JOIN branches b ON b.id = p.branch_id
		 WHERE p.status = 'active'
		 HAVING sync_pending > 0 OR sync_failed > 0 OR open_conflicts > 0 OR open_dead_letters > 0
			OR last_seen_at IS NULL OR last_seen_at < NOW() - INTERVAL 1 DAY
		 ORDER BY sync_failed DESC, open_dead_letters DESC, sync_pending DESC, last_seen_at
		 LIMIT ?`, limit)
	return out, err
}

// placeholders builds "?,?,?" for IN clauses.
func placeholders(n int) string {
	if n <= 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

package notifications

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// Repo derives notification rows from operational tables and stores
// dismissals.
type Repo struct {
	db *sqlx.DB
}

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{db: conn} }

// branchIn renders " AND <alias>.branch_id IN (…)" for scoped actors; nil
// branchIDs means all branches are visible.
func branchIn(branchIDs []uint64, alias string) (string, []any) {
	if branchIDs == nil {
		return "", nil
	}
	if len(branchIDs) == 0 {
		return " AND 1=0", nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(branchIDs)), ",")
	args := make([]any, len(branchIDs))
	for i, id := range branchIDs {
		args[i] = id
	}
	return " AND " + alias + ".branch_id IN (" + marks + ")", args
}

// LowStock returns one notification per product under its reorder level.
func (r *Repo) LowStock(ctx context.Context, tenantID uint64, branchIDs []uint64) ([]Notification, error) {
	bw, bargs := branchIn(branchIDs, "rl")
	var rows []struct {
		BranchID  uint64 `db:"branch_id"`
		ProductID uint64 `db:"product_id"`
		VariantID uint64 `db:"variant_id"`
		Product   string `db:"product"`
		Variant   string `db:"variant"`
		Branch    string `db:"branch"`
		Qty       string `db:"qty"`
		MinQty    string `db:"min_qty"`
	}
	err := r.db.SelectContext(ctx, &rows,
		`SELECT rl.branch_id, rl.product_id, rl.variant_id,
			p.name AS product, COALESCE(v.name,'') AS variant, br.name AS branch,
			COALESCE((SELECT SUM(b.qty) FROM stock_balances b
				WHERE b.tenant_id = rl.tenant_id AND b.branch_id = rl.branch_id
				  AND b.product_id = rl.product_id AND b.variant_id = rl.variant_id), 0) AS qty,
			rl.min_qty
		 FROM reorder_levels rl
		 JOIN products p ON p.id = rl.product_id
		 LEFT JOIN product_variants v ON v.id = rl.variant_id AND v.id <> 0
		 JOIN branches br ON br.id = rl.branch_id
		 WHERE rl.tenant_id = ?`+bw+`
		 HAVING qty <= rl.min_qty
		 ORDER BY p.name LIMIT 50`,
		append([]any{tenantID}, bargs...)...)
	if err != nil {
		return nil, err
	}
	out := make([]Notification, 0, len(rows))
	for _, row := range rows {
		name := row.Product
		if row.Variant != "" {
			name += " - " + row.Variant
		}
		out = append(out, Notification{
			Key:      fmt.Sprintf("low-stock:%d:%d:%d", row.BranchID, row.ProductID, row.VariantID),
			Kind:     "low_stock",
			Severity: SevWarn,
			Title:    "Low stock: " + name,
			Body:     fmt.Sprintf("%s on hand at %s (min %s)", row.Qty, row.Branch, row.MinQty),
			Link:     "/inventory",
		})
	}
	return out, nil
}

// Expiring returns one notification per batch expiring within days.
func (r *Repo) Expiring(ctx context.Context, tenantID uint64, branchIDs []uint64, days int) ([]Notification, error) {
	bw, bargs := branchIn(branchIDs, "b")
	var rows []struct {
		BatchID uint64    `db:"batch_id"`
		Product string    `db:"product"`
		BatchNo string    `db:"batch_no"`
		Branch  string    `db:"branch"`
		Expiry  time.Time `db:"expiry"`
		Days    int       `db:"days"`
	}
	err := r.db.SelectContext(ctx, &rows,
		`SELECT pb.id AS batch_id, p.name AS product, pb.batch_no, br.name AS branch,
			pb.expiry_date AS expiry, COALESCE(DATEDIFF(pb.expiry_date, DATE(UTC_TIMESTAMP() + INTERVAL 3 HOUR)), 0) AS days
		 FROM stock_balances b
		 JOIN product_batches pb ON pb.id = b.batch_id
		 JOIN products p ON p.id = b.product_id
		 JOIN branches br ON br.id = b.branch_id
		 WHERE b.tenant_id = ? AND b.qty > 0 AND pb.expiry_date IS NOT NULL
		   AND pb.expiry_date > '1000-01-01'
		   AND pb.expiry_date <= DATE_ADD(DATE(UTC_TIMESTAMP() + INTERVAL 3 HOUR), INTERVAL ? DAY)`+bw+`
		 GROUP BY pb.id, p.name, pb.batch_no, br.name, pb.expiry_date
		 ORDER BY pb.expiry_date LIMIT 50`,
		append([]any{tenantID, days}, bargs...)...)
	if err != nil {
		return nil, err
	}
	out := make([]Notification, 0, len(rows))
	for _, row := range rows {
		sev := SevWarn
		title := fmt.Sprintf("Expires in %d days: %s", row.Days, row.Product)
		if row.Days <= 0 {
			sev = SevDanger
			title = "Expired: " + row.Product
		} else if row.Days <= 7 {
			sev = SevDanger
		}
		out = append(out, Notification{
			Key:      fmt.Sprintf("expiry:%d", row.BatchID),
			Kind:     "expiry",
			Severity: sev,
			Title:    title,
			Body:     fmt.Sprintf("Batch %s at %s, expires %s", row.BatchNo, row.Branch, row.Expiry.Format("2006-01-02")),
			Link:     "/inventory",
			At:       row.Expiry,
		})
	}
	return out, nil
}

// MpesaUnallocated returns one summary notification when confirmed M-Pesa
// payments sit unallocated.
func (r *Repo) MpesaUnallocated(ctx context.Context, tenantID uint64, branchIDs []uint64) ([]Notification, error) {
	bw, bargs := branchIn(branchIDs, "t")
	var row struct {
		Count int    `db:"count"`
		Total string `db:"total"`
	}
	err := r.db.GetContext(ctx, &row,
		`SELECT COUNT(*) AS count, COALESCE(SUM(t.amount),0) AS total
		 FROM mpesa_transactions t
		 WHERE t.tenant_id = ? AND t.kind <> 'reversal' AND t.status = 'success'
		   AND t.allocated_sale_id IS NULL`+bw,
		append([]any{tenantID}, bargs...)...)
	if err != nil || row.Count == 0 {
		return nil, err
	}
	return []Notification{{
		Key:      "mpesa-unallocated",
		Kind:     "mpesa",
		Severity: SevWarn,
		Title:    fmt.Sprintf("%d unallocated M-Pesa payments", row.Count),
		Body:     "KSh " + row.Total + " waiting for allocation on the reconciliation page",
		Link:     "/mpesa",
	}}, nil
}

// PendingVariances returns one summary notification for closed shifts still
// awaiting variance review.
func (r *Repo) PendingVariances(ctx context.Context, tenantID uint64, branchIDs []uint64) ([]Notification, error) {
	bw, bargs := branchIn(branchIDs, "s")
	var count int
	err := r.db.GetContext(ctx, &count,
		`SELECT COUNT(*) FROM cash_shifts s
		 WHERE s.tenant_id = ? AND s.status = 'closed' AND s.variance_status = 'pending'`+bw,
		append([]any{tenantID}, bargs...)...)
	if err != nil || count == 0 {
		return nil, err
	}
	return []Notification{{
		Key:      "shift-variance-pending",
		Kind:     "shifts",
		Severity: SevInfo,
		Title:    fmt.Sprintf("%d shift variances to review", count),
		Body:     "Closed shifts with an unchecked cash variance",
		Link:     "/shifts",
	}}, nil
}

// OverdueInvoices returns one notification per overdue supplier invoice.
func (r *Repo) OverdueInvoices(ctx context.Context, tenantID uint64) ([]Notification, error) {
	var rows []struct {
		PublicID  string    `db:"public_id"`
		InvoiceNo string    `db:"invoice_no"`
		Supplier  string    `db:"supplier"`
		DueDate   time.Time `db:"due_date"`
	}
	err := r.db.SelectContext(ctx, &rows,
		`SELECT i.public_id, i.invoice_no, s.name AS supplier, i.due_date
		 FROM supplier_invoices i JOIN suppliers s ON s.id = i.supplier_id
		 WHERE i.tenant_id = ? AND i.status IN ('unpaid','partial')
		   AND i.due_date IS NOT NULL AND i.due_date < DATE(UTC_TIMESTAMP() + INTERVAL 3 HOUR)
		 ORDER BY i.due_date LIMIT 50`, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]Notification, 0, len(rows))
	for _, row := range rows {
		out = append(out, Notification{
			Key:      "invoice-overdue:" + row.PublicID,
			Kind:     "purchasing",
			Severity: SevDanger,
			Title:    "Overdue invoice " + row.InvoiceNo,
			Body:     fmt.Sprintf("%s, due %s", row.Supplier, row.DueDate.Format("2006-01-02")),
			Link:     "/purchasing/suppliers",
			At:       row.DueDate,
		})
	}
	return out, nil
}

// Dismissed lists the keys a user has already read.
func (r *Repo) Dismissed(ctx context.Context, tenantID, userID uint64) (map[string]bool, error) {
	var keys []string
	err := r.db.SelectContext(ctx, &keys,
		`SELECT nkey FROM notification_dismissals WHERE tenant_id = ? AND user_id = ?`,
		tenantID, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out, nil
}

// Dismiss marks keys read (INSERT IGNORE - re-reading is a no-op).
func (r *Repo) Dismiss(ctx context.Context, tenantID, userID uint64, keys []string) error {
	for _, k := range keys {
		if _, err := r.db.ExecContext(ctx,
			`INSERT IGNORE INTO notification_dismissals (tenant_id, user_id, nkey) VALUES (?,?,?)`,
			tenantID, userID, k); err != nil {
			return err
		}
	}
	return nil
}

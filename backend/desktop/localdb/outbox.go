package localdb

import (
	"context"
	"database/sql"
	"errors"
	"math/rand/v2"
	"strings"
	"time"
)

// The sales outbox (pending_sales): every sale the till could not post at
// once, waiting to upload. A row is queued (0), uploaded (1) or refused (2 —
// the server will refuse it every time, so it waits for a person). Queued
// rows that hit a temporary error back off exponentially; refused rows are
// re-checked now and then (the back office may have replayed or fixed them).
const (
	PendingQueued   = 0
	PendingUploaded = 1
	PendingFailed   = 2
)

// Backoff bounds.
const (
	backoffBase = 15 * time.Second
	backoffMax  = 15 * time.Minute
	// ProbeEvery is how often a refused sale is re-checked with the server.
	ProbeEvery = 30 * time.Minute
	// keepUploaded is how long uploaded rows stay (reprint of the provisional
	// receipt, support questions) before they are pruned.
	keepUploaded = 14 * 24 * time.Hour
)

// Backoff is the wait before attempt n+1 after n failed attempts: 15 s, 30 s,
// 1 min … capped at 15 min, with ±20 % jitter so tills that lost the server
// together do not all retry in the same second.
func Backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	d := backoffBase
	for i := 1; i < attempts && d < backoffMax; i++ {
		d *= 2
	}
	d = min(d, backoffMax)
	jitter := time.Duration((rand.Float64()*0.4 - 0.2) * float64(d)) //nolint:gosec // jitter, not security
	return d + jitter
}

// stamp formats a time the way the outbox stores and compares it.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// PendingSale is one outbox row.
type PendingSale struct {
	ID        string `db:"id" json:"id"`
	Payload   string `db:"cart" json:"cart"`
	Totals    string `db:"totals" json:"totals"`
	Payment   string `db:"payment" json:"payment"`
	CashierID string `db:"cashier_id" json:"cashier_id"`
	CreatedAt string `db:"created_at" json:"created_at"`
	Status    int    `db:"uploaded" json:"status"`
	Attempts  int    `db:"attempts" json:"attempts"`
	LastError string `db:"last_error" json:"last_error"`
}

const pendingCols = `id, cart, totals, payment, cashier_id, created_at, uploaded, attempts, last_error`

// RecordPendingSale queues a completed sale for upload, tagged with the
// business (tenant slug) it belongs to.
func (d *DB) RecordPendingSale(ctx context.Context, id, cart, totals, payment, cashierID, tenant string) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO pending_sales (id, cart, totals, payment, cashier_id, created_at, tenant)
		 VALUES (?,?,?,?,?,?,?)`,
		id, cart, totals, payment, cashierID, stamp(time.Now()), tenant)
	return err
}

// tenantClause matches this business's rows. Rows queued before tagging
// existed (tenant = ”) belong to whoever the till is paired with.
const tenantClause = `(tenant = ? OR tenant = '')`

// DueSales lists queued sales whose backoff has elapsed, oldest first.
func (d *DB) DueSales(ctx context.Context, tenant string, now time.Time, limit int) ([]PendingSale, error) {
	out := []PendingSale{}
	return out, d.SelectContext(ctx, &out,
		`SELECT `+pendingCols+` FROM pending_sales
		 WHERE uploaded = ? AND `+tenantClause+` AND (next_attempt_at = '' OR next_attempt_at <= ?)
		 ORDER BY created_at LIMIT ?`, PendingQueued, tenant, stamp(now), limit)
}

// ProbeSales lists refused sales due for a re-check, oldest first.
func (d *DB) ProbeSales(ctx context.Context, tenant string, now time.Time, limit int) ([]PendingSale, error) {
	out := []PendingSale{}
	return out, d.SelectContext(ctx, &out,
		`SELECT `+pendingCols+` FROM pending_sales
		 WHERE uploaded = ? AND `+tenantClause+` AND (probed_at = '' OR probed_at <= ?)
		 ORDER BY created_at LIMIT ?`, PendingFailed, tenant, stamp(now.Add(-ProbeEvery)), limit)
}

// MarkSaleUploaded records the server's acknowledgement.
func (d *DB) MarkSaleUploaded(ctx context.Context, id, saleRef string, receiptNo uint64, conflicts []string) error {
	_, err := d.ExecContext(ctx,
		`UPDATE pending_sales SET uploaded = ?, uploaded_at = ?, sale_ref = ?, receipt_no = ?,
		   conflicts = ?, last_error = ''
		 WHERE id = ?`, PendingUploaded, stamp(time.Now()), saleRef, receiptNo, strings.Join(conflicts, ","), id)
	return err
}

// MarkSaleRetry counts a temporary failure and schedules the next attempt.
func (d *DB) MarkSaleRetry(ctx context.Context, id, reason string, now time.Time) error {
	var attempts int
	if err := d.GetContext(ctx, &attempts, `SELECT attempts FROM pending_sales WHERE id = ?`, id); err != nil {
		return err
	}
	attempts++
	_, err := d.ExecContext(ctx,
		`UPDATE pending_sales SET attempts = ?, last_attempt_at = ?, next_attempt_at = ?, last_error = ?
		 WHERE id = ? AND uploaded = ?`,
		attempts, stamp(now), stamp(now.Add(Backoff(attempts))), reason, id, PendingQueued)
	return err
}

// MarkSaleFailed parks a sale the server refused, with its reason.
func (d *DB) MarkSaleFailed(ctx context.Context, id, reason string) error {
	now := stamp(time.Now())
	_, err := d.ExecContext(ctx,
		`UPDATE pending_sales SET uploaded = ?, last_error = ?, attempts = attempts + 1,
		   last_attempt_at = ?, probed_at = ?
		 WHERE id = ?`, PendingFailed, reason, now, now, id)
	return err
}

// MarkSaleProbed records a re-check of a refused sale that was refused again.
func (d *DB) MarkSaleProbed(ctx context.Context, id, reason string, now time.Time) error {
	_, err := d.ExecContext(ctx,
		`UPDATE pending_sales SET probed_at = ?, last_error = ? WHERE id = ? AND uploaded = ?`,
		stamp(now), reason, id, PendingFailed)
	return err
}

// FailedSale is an offline sale the server refused on upload.
type FailedSale struct {
	ID        string `db:"id" json:"id"`
	Payload   string `db:"cart" json:"payload"`
	CashierID string `db:"cashier_id" json:"cashier_id"`
	CreatedAt string `db:"created_at" json:"created_at"`
	Error     string `db:"last_error" json:"error"`
}

// FailedSales lists this business's parked sales, oldest first.
func (d *DB) FailedSales(ctx context.Context, tenant string) ([]FailedSale, error) {
	out := []FailedSale{}
	return out, d.SelectContext(ctx, &out,
		`SELECT id, cart, cashier_id, created_at, last_error FROM pending_sales
		 WHERE uploaded = ? AND `+tenantClause+` ORDER BY created_at`, PendingFailed, tenant)
}

// RequeueSale puts a parked sale back in the upload queue (after a manager
// fixed the cause, e.g. a product re-activated), due immediately.
func (d *DB) RequeueSale(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx,
		`UPDATE pending_sales SET uploaded = ?, last_error = '', next_attempt_at = '', attempts = 0
		 WHERE id = ? AND uploaded = ?`, PendingQueued, id, PendingFailed)
	return err
}

// OutboxStats is the outbox summary for the status bar and the heartbeat.
type OutboxStats struct {
	Pending       int    `json:"pending"`
	Failed        int    `json:"failed"`
	OldestPending string `json:"oldest_pending_at"`
	NextAttempt   string `json:"next_attempt_at"`
	LastError     string `json:"last_error"`
	// OtherBusiness counts sales that belong to a business this till is no
	// longer paired with — kept, never uploaded elsewhere.
	OtherBusiness int `json:"other_business"`
}

// Stats summarizes the outbox for tenant.
func (d *DB) Stats(ctx context.Context, tenant string) (OutboxStats, error) {
	var st OutboxStats
	var row struct {
		Pending int            `db:"pending"`
		Failed  int            `db:"failed"`
		Oldest  sql.NullString `db:"oldest"`
		Next    sql.NullString `db:"next"`
		Other   int            `db:"other"`
	}
	err := d.GetContext(ctx, &row,
		`SELECT
		   COALESCE(SUM(CASE WHEN uploaded = 0 AND `+tenantClause+` THEN 1 END), 0) AS pending,
		   COALESCE(SUM(CASE WHEN uploaded = 2 AND `+tenantClause+` THEN 1 END), 0) AS failed,
		   MIN(CASE WHEN uploaded = 0 AND `+tenantClause+` THEN created_at END) AS oldest,
		   MIN(CASE WHEN uploaded = 0 AND `+tenantClause+` AND next_attempt_at <> '' THEN next_attempt_at END) AS next,
		   COALESCE(SUM(CASE WHEN uploaded <> 1 AND tenant <> '' AND tenant <> ? THEN 1 END), 0) AS other
		 FROM pending_sales`, tenant, tenant, tenant, tenant, tenant)
	if err != nil {
		return st, err
	}
	st.Pending, st.Failed, st.OtherBusiness = row.Pending, row.Failed, row.Other
	st.OldestPending, st.NextAttempt = row.Oldest.String, row.Next.String
	if st.Pending > 0 {
		err := d.GetContext(ctx, &st.LastError,
			`SELECT last_error FROM pending_sales WHERE uploaded = 0 AND `+tenantClause+` AND last_error <> ''
			 ORDER BY last_attempt_at DESC LIMIT 1`, tenant)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return st, err
		}
	}
	return st, nil
}

// PendingCount is the number of this business's sales waiting to upload.
func (d *DB) PendingCount(ctx context.Context, tenant string) (int, error) {
	var n int
	err := d.GetContext(ctx, &n,
		`SELECT COUNT(*) FROM pending_sales WHERE uploaded = ? AND `+tenantClause, PendingQueued, tenant)
	return n, err
}

// PruneUploaded deletes uploaded rows older than keepUploaded.
func (d *DB) PruneUploaded(ctx context.Context, now time.Time) error {
	_, err := d.ExecContext(ctx,
		`DELETE FROM pending_sales WHERE uploaded = ? AND uploaded_at <> '' AND uploaded_at < ?`,
		PendingUploaded, stamp(now.Add(-keepUploaded)))
	return err
}

package pos

import (
	"context"
	"time"
)

// DeadLetterRow is a refused offline upload kept for the back office.
type DeadLetterRow struct {
	ID         uint64 `db:"id"`
	TenantID   uint64 `db:"tenant_id"`
	BranchID   uint64 `db:"branch_id"`
	TerminalID uint64 `db:"terminal_id"`
	PublicID   string `db:"public_id"`
	Key        string `db:"idempotency_key"`
	Payload    string `db:"payload"`
	Status     string `db:"status"`
}

// UpsertDeadLetter stores (or refreshes) a refused upload. A till probes its
// parked sales now and then, so the same key arrives again: the row counts
// attempts and keeps the latest error, but a row someone already dismissed
// stays dismissed.
func (r *Repo) UpsertDeadLetter(ctx context.Context, d Device, publicID, key, payload, code, msg string) error {
	_, err := r.conn.ExecContext(ctx,
		`INSERT INTO sync_dead_letters
		   (tenant_id, branch_id, terminal_id, public_id, idempotency_key, payload, error_code, error_message)
		 VALUES (?,?,?,?,?,?,?,?)
		 ON DUPLICATE KEY UPDATE attempts = attempts + 1, last_seen_at = CURRENT_TIMESTAMP(3),
		   payload = VALUES(payload), error_code = VALUES(error_code),
		   error_message = VALUES(error_message), terminal_id = VALUES(terminal_id)`,
		d.TenantID, d.BranchID, d.TerminalID, publicID, key, payload, code, msg)
	return err
}

// ResolveDeadLetter closes the dead letter for key once its sale was
// recorded (a later retry, a back-office replay, or the till's probe).
func (r *Repo) ResolveDeadLetter(ctx context.Context, tenantID uint64, key string, saleID uint64) error {
	_, err := r.conn.ExecContext(ctx,
		`UPDATE sync_dead_letters
		 SET status = 'resolved', sale_id = ?, resolved_at = CURRENT_TIMESTAMP(3),
		     resolution_note = IF(resolution_note = '', 'Accepted on a later upload', resolution_note)
		 WHERE tenant_id = ? AND idempotency_key = ? AND status <> 'resolved'`,
		saleID, tenantID, key)
	return err
}

// DeadLetter loads one dead letter by public id.
func (r *Repo) DeadLetter(ctx context.Context, tenantID uint64, publicID string) (DeadLetterRow, error) {
	var row DeadLetterRow
	err := r.conn.GetContext(ctx, &row,
		`SELECT id, tenant_id, branch_id, terminal_id, public_id, idempotency_key, payload, status
		 FROM sync_dead_letters WHERE tenant_id = ? AND public_id = ?`, tenantID, publicID)
	return row, err
}

// TouchUpload stamps the terminal's last successful upload contact.
func (r *Repo) TouchUpload(ctx context.Context, terminalID uint64) error {
	_, err := r.conn.ExecContext(ctx,
		`UPDATE pos_terminals SET sync_last_upload_at = CURRENT_TIMESTAMP(3) WHERE id = ?`, terminalID)
	return err
}

// ReportSync stores the outbox state a till sent with its heartbeat.
func (r *Repo) ReportSync(ctx context.Context, terminalID uint64, rep SyncReport) error {
	lastErr := rep.LastError
	if len(lastErr) > 255 {
		lastErr = lastErr[:255]
	}
	version := rep.Version
	if len(version) > 40 {
		version = version[:40]
	}
	_, err := r.conn.ExecContext(ctx,
		`UPDATE pos_terminals SET sync_pending = ?, sync_failed = ?, sync_oldest_pending_at = ?,
		   sync_catalog_at = ?, sync_last_error = ?, app_version = NULLIF(?, ''),
		   sync_reported_at = CURRENT_TIMESTAMP(3)
		 WHERE id = ?`,
		clampCount(rep.Pending), clampCount(rep.Failed), parseReportTime(rep.OldestPendingAt),
		parseReportTime(rep.CatalogSyncedAt), lastErr, version, terminalID)
	return err
}

func clampCount(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

// parseReportTime reads a till-reported RFC3339 time; anything else is NULL.
func parseReportTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	u := t.UTC()
	return &u
}

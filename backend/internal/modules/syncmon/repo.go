package syncmon

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

// Repo reads and resolves sync monitoring rows.
type Repo struct{ db *sqlx.DB }

// NewRepo builds a Repo.
func NewRepo(conn *sqlx.DB) *Repo { return &Repo{db: conn} }

// ErrNotFound is returned when a row is missing or outside the tenant.
var ErrNotFound = errors.New("not found")

// scope appends a branch filter to where/args.
func scope(where string, args []any, col string, branchIDs []uint64) (string, []any) {
	if branchIDs != nil {
		if len(branchIDs) == 0 {
			branchIDs = []uint64{0} // no visible branch: match nothing
		}
		where += ` AND ` + col + ` IN (?)`
		args = append(args, branchIDs)
	}
	return where, args
}

// Terminals returns every terminal in scope with its sync state and open
// conflict / dead-letter counts.
func (r *Repo) Terminals(ctx context.Context, tenantID uint64, branchIDs []uint64) ([]TerminalHealth, error) {
	where, args := scope(` WHERE t.tenant_id = ?`, []any{tenantID}, `t.branch_id`, branchIDs)
	q, qargs, err := sqlx.In(
		`SELECT t.public_id, t.name, t.branch_id, b.name AS branch_name, t.status, t.activated_at,
		   t.last_seen_at, t.app_version, t.sync_pending, t.sync_failed, t.sync_oldest_pending_at,
		   t.sync_catalog_at, t.sync_last_upload_at, t.sync_last_error, t.sync_reported_at,
		   (SELECT COUNT(*) FROM sync_conflicts c
		     WHERE c.tenant_id = t.tenant_id AND c.terminal_id = t.id AND c.status = 'open') AS open_conflicts,
		   (SELECT COUNT(*) FROM sync_dead_letters dl
		     WHERE dl.tenant_id = t.tenant_id AND dl.terminal_id = t.id AND dl.status = 'open') AS open_dead_letters
		 FROM pos_terminals t JOIN branches b ON b.id = t.branch_id`+where+`
		 ORDER BY b.name, t.name`, args...)
	if err != nil {
		return nil, err
	}
	out := []TerminalHealth{}
	return out, r.db.SelectContext(ctx, &out, r.db.Rebind(q), qargs...)
}

// countOpen counts open rows of a table in scope.
func (r *Repo) countOpen(ctx context.Context, table string, tenantID uint64, branchIDs []uint64) (int, error) {
	where, args := scope(` WHERE tenant_id = ? AND status = 'open'`, []any{tenantID}, `branch_id`, branchIDs)
	q, qargs, err := sqlx.In(`SELECT COUNT(*) FROM `+table+where, args...)
	if err != nil {
		return 0, err
	}
	var n int
	return n, r.db.GetContext(ctx, &n, r.db.Rebind(q), qargs...)
}

func page(f ListFilter) (int, int) {
	p := max(f.Page, 1)
	per := f.PerPage
	if per < 1 || per > 200 {
		per = 50
	}
	return p, per
}

const conflictCols = `c.public_id, c.kind, c.summary, c.details, c.status, b.name AS branch_name,
	COALESCE(t.name, '') AS terminal_name, COALESCE(s.public_id, '') AS sale_public_id,
	COALESCE(s.receipt_no, 0) AS receipt_no, COALESCE(CAST(s.total AS CHAR), '') AS sale_total,
	s.sold_at, c.created_at, c.resolved_at, COALESCE(u.name, '') AS resolved_by_name, c.resolution_note`

const conflictJoins = ` FROM sync_conflicts c
	JOIN branches b ON b.id = c.branch_id
	LEFT JOIN pos_terminals t ON t.id = c.terminal_id
	LEFT JOIN sales s ON s.id = c.sale_id
	LEFT JOIN users u ON u.id = c.resolved_by`

// Conflicts pages conflicts, newest first.
func (r *Repo) Conflicts(ctx context.Context, tenantID uint64, f ListFilter) ([]Conflict, int, error) {
	where, args := ` WHERE c.tenant_id = ?`, []any{tenantID}
	if f.Status != "" {
		where += ` AND c.status = ?`
		args = append(args, f.Status)
	}
	if f.Kind != "" {
		where += ` AND c.kind = ?`
		args = append(args, f.Kind)
	}
	where, args = scope(where, args, `c.branch_id`, f.BranchIDs)
	var total int
	q, qargs, err := sqlx.In(`SELECT COUNT(*)`+conflictJoins+where, args...)
	if err != nil {
		return nil, 0, err
	}
	if err := r.db.GetContext(ctx, &total, r.db.Rebind(q), qargs...); err != nil {
		return nil, 0, err
	}
	p, per := page(f)
	q, qargs, err = sqlx.In(`SELECT `+conflictCols+conflictJoins+where+
		` ORDER BY c.created_at DESC, c.id DESC LIMIT ? OFFSET ?`, append(args, per, (p-1)*per)...)
	if err != nil {
		return nil, 0, err
	}
	out := []Conflict{}
	return out, total, r.db.SelectContext(ctx, &out, r.db.Rebind(q), qargs...)
}

// ResolveConflict marks an open conflict resolved. Returns ErrNotFound when
// it does not exist in scope or is already resolved.
func (r *Repo) ResolveConflict(ctx context.Context, tenantID uint64, branchIDs []uint64,
	publicID string, userID uint64, note string) error {
	where, args := scope(` WHERE tenant_id = ? AND public_id = ? AND status = 'open'`,
		[]any{tenantID, publicID}, `branch_id`, branchIDs)
	q, qargs, err := sqlx.In(`UPDATE sync_conflicts SET status = 'resolved', resolved_by = ?,
		resolved_at = CURRENT_TIMESTAMP(3), resolution_note = ?`+where, append([]any{userID, note}, args...)...)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, r.db.Rebind(q), qargs...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const deadCols = `d.public_id, d.idempotency_key, d.status, d.error_code, d.error_message, d.attempts,
	b.name AS branch_name, t.name AS terminal_name, d.payload, d.first_seen_at, d.last_seen_at,
	d.resolved_at, COALESCE(u.name, '') AS resolved_by_name, d.resolution_note,
	COALESCE(s.public_id, '') AS sale_public_id`

const deadJoins = ` FROM sync_dead_letters d
	JOIN branches b ON b.id = d.branch_id
	JOIN pos_terminals t ON t.id = d.terminal_id
	LEFT JOIN users u ON u.id = d.resolved_by
	LEFT JOIN sales s ON s.id = d.sale_id`

// DeadLetters pages refused uploads, most recent first.
func (r *Repo) DeadLetters(ctx context.Context, tenantID uint64, f ListFilter) ([]DeadLetter, int, error) {
	where, args := ` WHERE d.tenant_id = ?`, []any{tenantID}
	if f.Status != "" {
		where += ` AND d.status = ?`
		args = append(args, f.Status)
	}
	where, args = scope(where, args, `d.branch_id`, f.BranchIDs)
	var total int
	q, qargs, err := sqlx.In(`SELECT COUNT(*)`+deadJoins+where, args...)
	if err != nil {
		return nil, 0, err
	}
	if err := r.db.GetContext(ctx, &total, r.db.Rebind(q), qargs...); err != nil {
		return nil, 0, err
	}
	p, per := page(f)
	q, qargs, err = sqlx.In(`SELECT `+deadCols+deadJoins+where+
		` ORDER BY d.last_seen_at DESC, d.id DESC LIMIT ? OFFSET ?`, append(args, per, (p-1)*per)...)
	if err != nil {
		return nil, 0, err
	}
	out := []DeadLetter{}
	return out, total, r.db.SelectContext(ctx, &out, r.db.Rebind(q), qargs...)
}

// DeadLetterBranch returns a dead letter's branch, for scope checks.
func (r *Repo) DeadLetterBranch(ctx context.Context, tenantID uint64, publicID string) (uint64, string, error) {
	var row struct {
		BranchID uint64 `db:"branch_id"`
		Status   string `db:"status"`
	}
	err := r.db.GetContext(ctx, &row,
		`SELECT branch_id, status FROM sync_dead_letters WHERE tenant_id = ? AND public_id = ?`,
		tenantID, publicID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return row.BranchID, row.Status, err
}

// DismissDeadLetter closes an open dead letter without recording the sale
// (e.g. it was re-entered by hand). The till keeps its parked copy until a
// person clears it there; its probe will not reopen a dismissed row.
func (r *Repo) DismissDeadLetter(ctx context.Context, tenantID uint64, publicID string, userID uint64, note string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sync_dead_letters SET status = 'dismissed', resolved_by = ?, resolved_at = CURRENT_TIMESTAMP(3),
		   resolution_note = ?
		 WHERE tenant_id = ? AND public_id = ? AND status = 'open'`, userID, note, tenantID, publicID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CashierNames maps user public ids to names (dead-letter summaries).
func (r *Repo) CashierNames(ctx context.Context, tenantID uint64, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args, err := sqlx.In(`SELECT public_id, name FROM users WHERE tenant_id = ? AND public_id IN (?)`, tenantID, ids)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		PublicID string `db:"public_id"`
		Name     string `db:"name"`
	}
	if err := r.db.SelectContext(ctx, &rows, r.db.Rebind(q), args...); err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.PublicID] = row.Name
	}
	return out, nil
}

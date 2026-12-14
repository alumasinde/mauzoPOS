// Package syncmon is the back-office view of offline synchronization: how
// each till's outbox is doing, the conflicts raised while recording offline
// sales, and the uploads the server refused (dead letters). The till side
// and the upload endpoint live in modules/pos; this package only reads and
// resolves what they record.
package syncmon

import "time"

// Terminal health states, worst first.
const (
	HealthAttention    = "attention"     // the till holds sales the server refused
	HealthBacklog      = "backlog"       // sales waiting to upload for a while
	HealthOffline      = "offline"       // not heard from recently, nothing waiting
	HealthHealthy      = "healthy"       // online, outbox empty or draining
	HealthNotActivated = "not_activated" // never paired with a device
)

// onlineWindow matches the terminals module: seen within 3 minutes = online.
const onlineWindow = 3 * time.Minute

// backlogAfter is how old the oldest waiting sale may get before the till is
// reported as backlogged even while online.
const backlogAfter = 15 * time.Minute

// TerminalHealth is one till's sync state.
type TerminalHealth struct {
	ID              string     `db:"public_id" json:"id"`
	Name            string     `db:"name" json:"name"`
	BranchID        uint64     `db:"branch_id" json:"-"`
	BranchName      string     `db:"branch_name" json:"branch_name"`
	Status          string     `db:"status" json:"status"`
	ActivatedAt     *time.Time `db:"activated_at" json:"activated_at"`
	LastSeenAt      *time.Time `db:"last_seen_at" json:"last_seen_at"`
	AppVersion      *string    `db:"app_version" json:"app_version"`
	Pending         int        `db:"sync_pending" json:"pending"`
	Failed          int        `db:"sync_failed" json:"failed"`
	OldestPendingAt *time.Time `db:"sync_oldest_pending_at" json:"oldest_pending_at"`
	CatalogAt       *time.Time `db:"sync_catalog_at" json:"catalog_synced_at"`
	LastUploadAt    *time.Time `db:"sync_last_upload_at" json:"last_upload_at"`
	LastError       string     `db:"sync_last_error" json:"last_error"`
	ReportedAt      *time.Time `db:"sync_reported_at" json:"reported_at"`
	OpenConflicts   int        `db:"open_conflicts" json:"open_conflicts"`
	OpenDeadLetters int        `db:"open_dead_letters" json:"open_dead_letters"`

	Online bool   `db:"-" json:"online"`
	Health string `db:"-" json:"health"`
}

// assess fills Online and Health from the raw columns.
func (t *TerminalHealth) assess(now time.Time) {
	t.Online = t.LastSeenAt != nil && now.Sub(*t.LastSeenAt) <= onlineWindow
	switch {
	case t.ActivatedAt == nil:
		t.Health = HealthNotActivated
	case t.Failed > 0 || t.OpenDeadLetters > 0:
		t.Health = HealthAttention
	case t.Pending > 0 && (!t.Online || (t.OldestPendingAt != nil && now.Sub(*t.OldestPendingAt) > backlogAfter)):
		t.Health = HealthBacklog
	case !t.Online:
		t.Health = HealthOffline
	default:
		t.Health = HealthHealthy
	}
}

// Overview is the sync page header.
type Overview struct {
	Terminals       int              `json:"terminals"`
	Online          int              `json:"online"`
	NeedsAttention  int              `json:"needs_attention"`
	PendingSales    int              `json:"pending_sales"`
	FailedSales     int              `json:"failed_sales"`
	OpenConflicts   int              `json:"open_conflicts"`
	OpenDeadLetters int              `json:"open_dead_letters"`
	Items           []TerminalHealth `json:"items"`
}

// Conflict is a sync conflict for review.
type Conflict struct {
	ID             string     `db:"public_id" json:"id"`
	Kind           string     `db:"kind" json:"kind"`
	Summary        string     `db:"summary" json:"summary"`
	Details        string     `db:"details" json:"-"`
	Status         string     `db:"status" json:"status"`
	BranchName     string     `db:"branch_name" json:"branch_name"`
	TerminalName   string     `db:"terminal_name" json:"terminal_name"`
	SaleID         string     `db:"sale_public_id" json:"sale_id"`
	ReceiptNo      uint64     `db:"receipt_no" json:"receipt_no"`
	SaleTotal      string     `db:"sale_total" json:"sale_total"`
	SoldAt         *time.Time `db:"sold_at" json:"sold_at"`
	CreatedAt      time.Time  `db:"created_at" json:"created_at"`
	ResolvedAt     *time.Time `db:"resolved_at" json:"resolved_at"`
	ResolvedBy     string     `db:"resolved_by_name" json:"resolved_by"`
	ResolutionNote string     `db:"resolution_note" json:"resolution_note"`

	DetailsJSON any `db:"-" json:"details"`
}

// DeadLetter is a refused offline upload.
type DeadLetter struct {
	ID             string     `db:"public_id" json:"id"`
	Key            string     `db:"idempotency_key" json:"key"`
	Status         string     `db:"status" json:"status"`
	ErrorCode      string     `db:"error_code" json:"error_code"`
	ErrorMessage   string     `db:"error_message" json:"error_message"`
	Attempts       int        `db:"attempts" json:"attempts"`
	BranchName     string     `db:"branch_name" json:"branch_name"`
	TerminalName   string     `db:"terminal_name" json:"terminal_name"`
	Payload        string     `db:"payload" json:"-"`
	FirstSeenAt    time.Time  `db:"first_seen_at" json:"first_seen_at"`
	LastSeenAt     time.Time  `db:"last_seen_at" json:"last_seen_at"`
	ResolvedAt     *time.Time `db:"resolved_at" json:"resolved_at"`
	ResolvedBy     string     `db:"resolved_by_name" json:"resolved_by"`
	ResolutionNote string     `db:"resolution_note" json:"resolution_note"`
	SaleID         string     `db:"sale_public_id" json:"sale_id"`

	// Summary of the payload for the list (cashier, total, lines, sold at).
	Sale *PayloadSummary `db:"-" json:"sale"`
}

// PayloadSummary is what a dead letter's payload says, for display.
type PayloadSummary struct {
	SoldAt   string `json:"sold_at"`
	Cashier  string `json:"cashier"`
	Lines    int    `json:"lines"`
	Paid     string `json:"paid"`
	Methods  string `json:"methods"`
	Offline  bool   `json:"offline"`
	Discount string `json:"order_discount,omitempty"`
}

// ListFilter narrows conflict and dead-letter lists.
type ListFilter struct {
	Status    string
	Kind      string
	BranchIDs []uint64 // nil = all branches
	Page      int
	PerPage   int
}

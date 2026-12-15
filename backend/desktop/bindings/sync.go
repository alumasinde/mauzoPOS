package bindings

import (
	"time"

	"mauzo/desktop/localdb"
)

// SyncResult reports what a sync pass pulled.
type SyncResult struct {
	OK         bool   `json:"ok"`
	At         string `json:"at"`
	Full       bool   `json:"full"`
	Products   int    `json:"products"`
	Removed    int    `json:"removed"`
	Categories int    `json:"categories"`
	Cashiers   int    `json:"cashiers"`
	Error      string `json:"error,omitempty"`
}

// Sync pulls the catalog/pricing/cashier bundle and applies it to the local
// working set. Incremental after the first pass (server filters by cursor
// and lists archived products); when the local mirror turns out to have
// drifted from the server it immediately pulls the whole catalog instead.
func (a *App) Sync() SyncResult {
	res := SyncResult{At: time.Now().Format("15:04:05")}
	if a.db == nil || a.token == "" {
		res.Error = "Terminal not activated"
		return res
	}
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	since, _ := a.db.Meta(a.ctx, "sync_cursor")
	b, applied, err := a.pullBundle(since)
	if err == nil && applied.Orphans > 0 && since != "" {
		// Variants/barcodes pointed at products this till never received:
		// the mirror is stale. Start over from a full bundle.
		b, applied, err = a.pullBundle("")
	}
	if err != nil {
		res.Error = err.Error()
		return res
	}
	_ = a.db.SetMeta(a.ctx, "sync_cursor", b.Cursor.Format(time.RFC3339Nano))
	_ = a.db.SetMeta(a.ctx, "last_sync", res.At)
	_ = a.db.SetMeta(a.ctx, "last_sync_at", time.Now().UTC().Format(time.RFC3339))
	res.OK = true
	res.Full = b.Full
	res.Products = len(b.Products)
	res.Removed = applied.Removed
	res.Categories = len(b.Categories)
	res.Cashiers = len(b.Cashiers)
	return res
}

// pullBundle downloads one bundle (full when since is empty) and applies it.
func (a *App) pullBundle(since string) (localdb.Bundle, localdb.ApplyResult, error) {
	var b localdb.Bundle
	path := "/api/v1/pos/sync"
	if since != "" {
		path += "?since=" + urlQuery(since)
	}
	if err := a.requestLong("GET", path, nil, &b); err != nil {
		return b, localdb.ApplyResult{}, err
	}
	// An older server that does not send "full" still means a full bundle
	// whenever no cursor was passed.
	if since == "" {
		b.Full = true
	}
	applied, err := a.db.ApplySync(a.ctx, b)
	return b, applied, err
}

// Status is the top-bar indicator state.
type Status struct {
	Online       bool   `json:"online"`
	LastSync     string `json:"last_sync"`
	Printer      string `json:"printer"` // none | ready | not_configured
	PendingSales int    `json:"pending_sales"`
	FailedSales  int    `json:"failed_sales"` // refused on upload — needs attention
	// Outbox detail for the sync indicator.
	OldestPendingAt string `json:"oldest_pending_at"` // RFC3339 UTC, "" when empty
	NextAttemptAt   string `json:"next_attempt_at"`   // RFC3339 UTC, "" = on the next pass
	LastUploadAt    string `json:"last_upload_at"`
	LastError       string `json:"last_error"`
	// OtherBusiness counts sales kept for a business this till is no longer
	// paired with (never uploaded elsewhere).
	OtherBusiness int `json:"other_business"`
	// Update is a newer till build (nil = up to date).
	Update *Update `json:"update"`
}

// Status returns connectivity + sync state for the header.
func (a *App) Status() Status {
	st := Status{Printer: "not_configured", Update: a.AvailableUpdate()}
	if a.db == nil {
		return st
	}
	st.Online = a.online()
	st.LastSync, _ = a.db.Meta(a.ctx, "last_sync")
	st.Printer = a.printerStatus()
	if ob, err := a.db.Stats(a.ctx, a.tenant()); err == nil {
		st.PendingSales, st.FailedSales = ob.Pending, ob.Failed
		st.OldestPendingAt, st.NextAttemptAt = ob.OldestPending, ob.NextAttempt
		st.LastError, st.OtherBusiness = ob.LastError, ob.OtherBusiness
	}
	st.LastUploadAt, _ = a.db.Meta(a.ctx, "last_upload_at")
	if st.LastError == "" {
		st.LastError, _ = a.db.Meta(a.ctx, "last_upload_error")
	}
	return st
}

// LastSync returns the cursor for UI display.
func (a *App) LastSync() string {
	if a.db == nil {
		return ""
	}
	v, _ := a.db.Meta(a.ctx, "last_sync")
	return v
}

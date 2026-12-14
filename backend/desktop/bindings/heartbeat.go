package bindings

// syncReport is the outbox state sent with each heartbeat, so the back office
// sees sales waiting on a till (mirrors pos.SyncReport).
type syncReport struct {
	Pending         int    `json:"pending"`
	Failed          int    `json:"failed"`
	OldestPendingAt string `json:"oldest_pending_at"`
	CatalogSyncedAt string `json:"catalog_synced_at"`
	LastUploadAt    string `json:"last_upload_at"`
	LastError       string `json:"last_error"`
	Version         string `json:"version"`
}

// Heartbeat pings the API, refreshing the terminal's last_seen and reporting
// the outbox. The UI calls it on an interval; the result doubles as the
// online indicator.
func (a *App) Heartbeat() bool {
	var out map[string]any
	err := a.request("POST", "/api/v1/pos/heartbeat", a.report(), &out)
	return err == nil
}

// report builds the heartbeat body.
func (a *App) report() syncReport {
	rep := syncReport{Version: a.version}
	if a.db == nil {
		return rep
	}
	st, _ := a.db.Stats(a.ctx, a.tenant())
	rep.Pending, rep.Failed, rep.OldestPendingAt, rep.LastError = st.Pending, st.Failed, st.OldestPending, st.LastError
	rep.CatalogSyncedAt, _ = a.db.Meta(a.ctx, "last_sync_at")
	rep.LastUploadAt, _ = a.db.Meta(a.ctx, "last_upload_at")
	if rep.LastError == "" {
		rep.LastError, _ = a.db.Meta(a.ctx, "last_upload_error")
	}
	return rep
}

// PendingSales is the offline-upload queue depth for the status bar.
func (a *App) PendingSales() int {
	if a.db == nil {
		return 0
	}
	n, err := a.db.PendingCount(a.ctx, a.tenant())
	if err != nil {
		return 0
	}
	return n
}

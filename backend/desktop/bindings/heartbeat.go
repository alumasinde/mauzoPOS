package bindings

import (
	"errors"
	"net/url"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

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
	Channel         string `json:"channel,omitempty"`
}

// Update is a newer till build the platform published (heartbeat answer).
type Update struct {
	Version     string `json:"version"`
	DownloadURL string `json:"download_url"`
	SHA256      string `json:"sha256"`
	Notes       string `json:"notes"`
	Required    bool   `json:"required"`
}

// Heartbeat pings the API, refreshing the terminal's last_seen and reporting
// the outbox. The UI calls it on an interval; the result doubles as the
// online indicator.
func (a *App) Heartbeat() bool {
	var out struct {
		Update *Update `json:"update"`
	}
	err := a.requestProbe("POST", "/api/v1/pos/heartbeat", a.report(), &out)
	if err == nil {
		a.mu.Lock()
		a.update = out.Update // nil once the till runs the latest build
		a.mu.Unlock()
	}
	return err == nil
}

// AvailableUpdate is the newer build the platform offers (nil = up to date).
func (a *App) AvailableUpdate() *Update {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.update == nil {
		return nil
	}
	u := *a.update
	return &u
}

// OpenUpdate opens the installer download in the system browser. Only an
// https link from the platform is ever opened.
func (a *App) OpenUpdate() error {
	u := a.AvailableUpdate()
	if u == nil {
		return errors.New("no update available")
	}
	p, err := url.Parse(u.DownloadURL)
	if err != nil || p.Scheme != "https" || p.Host == "" {
		return errors.New("the update link is not a secure https address")
	}
	runtime.BrowserOpenURL(a.ctx, p.String())
	return nil
}

// report builds the heartbeat body.
func (a *App) report() syncReport {
	rep := syncReport{Version: a.version, Channel: a.settings.UpdateChannel}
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

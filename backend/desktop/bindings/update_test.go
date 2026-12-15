package bindings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// The heartbeat reports the till's version and channel; a newer build the
// platform offers shows in Status until the till runs it.
func TestHeartbeatCarriesUpdateNotice(t *testing.T) {
	var offer atomic.Bool
	var got syncReport
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/pos/heartbeat" {
			w.WriteHeader(404)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		data := map[string]any{"server_time": "2026-12-15T10:00:00Z"}
		if offer.Load() {
			data["update"] = map[string]any{"version": "1.4.0", "download_url": "https://dl.example.co.ke/p.exe",
				"sha256": "", "notes": "eTIMS", "required": true}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	app, _ := newPrintApp(t, srv.URL, false)
	app.version = "1.3.0"
	app.settings.UpdateChannel = "beta"
	if !app.Heartbeat() || app.AvailableUpdate() != nil {
		t.Fatal("no update expected")
	}
	if got.Version != "1.3.0" || got.Channel != "beta" {
		t.Fatalf("report %+v", got)
	}
	offer.Store(true)
	app.Heartbeat()
	u := app.Status().Update
	if u == nil || u.Version != "1.4.0" || !u.Required {
		t.Fatalf("update %+v", u)
	}
	offer.Store(false)
	app.Heartbeat()
	if app.AvailableUpdate() != nil {
		t.Fatal("notice kept after the offer went away")
	}
}

package bindings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mauzo/desktop/localdb"
)

// fakeServer is a stand-in API: /pos/sync/upload answers with one ack per
// sale using ackFor; every request body is recorded.
type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	bodies   []map[string]any
	batches  atomic.Int32
	singles  atomic.Int32
	status   atomic.Int32 // HTTP status for the whole batch request (0 = 200)
	noBatch  atomic.Bool  // behave like a server without the batch endpoint
	ackFor   func(sale map[string]any) map[string]any
	heartbts []map[string]any
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{ackFor: func(sale map[string]any) map[string]any {
		return map[string]any{"key": sale["idempotency_key"], "status": "accepted", "sale_id": "S1", "receipt_no": 7}
	}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v1/pos/heartbeat":
			f.mu.Lock()
			f.heartbts = append(f.heartbts, body)
			f.mu.Unlock()
			_, _ = w.Write([]byte(`{"data":{"server_time":"2026-12-14T10:00:00Z"}}`))
		case "/api/v1/pos/sync/upload":
			if f.noBatch.Load() {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"Not found."}}`))
				return
			}
			f.batches.Add(1)
			if s := f.status.Load(); s != 0 {
				w.WriteHeader(int(s))
				_, _ = w.Write([]byte(`{"error":{"code":"x","message":"Server busy."}}`))
				return
			}
			sales, _ := body["sales"].([]any)
			results := []any{}
			for _, s := range sales {
				m, _ := s.(map[string]any)
				f.mu.Lock()
				f.bodies = append(f.bodies, m)
				f.mu.Unlock()
				results = append(results, f.ackFor(m))
			}
			raw, _ := json.Marshal(map[string]any{"data": map[string]any{"results": results}})
			_, _ = w.Write(raw)
		case "/api/v1/pos/sales":
			f.singles.Add(1)
			_, _ = w.Write([]byte(`{"data":{"sale":{"id":"S9","total":"360.00"},"receipt_no":9}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// queueOffline rings up sales while the API is unreachable.
func queueOffline(t *testing.T, app *App, n int) {
	t.Helper()
	url := app.settings.APIBaseURL
	app.settings.APIBaseURL = "http://127.0.0.1:1"
	for i := 0; i < n; i++ {
		if res, err := app.Pay(cashPay, cart, "", "", "", "", "", "", false); err != nil || !res.Offline {
			t.Fatalf("queue: %+v %v", res, err)
		}
	}
	app.settings.APIBaseURL = url
}

func rowsByStatus(t *testing.T, app *App) map[int]int {
	t.Helper()
	var rows []struct {
		S int `db:"uploaded"`
		N int `db:"n"`
	}
	if err := app.db.SelectContext(app.ctx, &rows,
		`SELECT uploaded, COUNT(*) AS n FROM pending_sales GROUP BY uploaded`); err != nil {
		t.Fatal(err)
	}
	out := map[int]int{}
	for _, r := range rows {
		out[r.S] = r.N
	}
	return out
}

// Queued sales carry the offline flag and the till's own pricing, and go up
// in one batch; each ack is applied to its own sale.
func TestOutboxBatchUploadAndAcks(t *testing.T) {
	srv := newFakeServer(t)
	app, _ := newPrintApp(t, srv.URL, false)
	_ = app.db.SetMeta(app.ctx, "tenant_slug", "kona")
	queueOffline(t, app, 3)
	srv.ackFor = func(s map[string]any) map[string]any {
		srv.mu.Lock()
		n := len(srv.bodies)
		srv.mu.Unlock()
		switch n {
		case 2:
			return map[string]any{"key": s["idempotency_key"], "status": "refused", "code": "x", "message": "Product is archived."}
		case 3:
			return map[string]any{"key": s["idempotency_key"], "status": "retry", "message": "busy"}
		}
		return map[string]any{"key": s["idempotency_key"], "status": "accepted", "sale_id": "S1", "receipt_no": 7,
			"conflicts": []string{"price_mismatch"}}
	}
	n, err := app.SyncPending()
	if err != nil || n != 1 || srv.batches.Load() != 1 {
		t.Fatalf("uploaded %d err=%v batches=%d", n, err, srv.batches.Load())
	}
	first := srv.bodies[0]
	if first["offline"] != true {
		t.Fatal("upload did not carry the offline flag")
	}
	till, _ := first["till_lines"].([]any)
	if len(till) != 1 || till[0].(map[string]any)["unit_price"] != "180.00" {
		t.Fatalf("till pricing %v", first["till_lines"])
	}
	if got := rowsByStatus(t, app); got[localdb.PendingUploaded] != 1 || got[localdb.PendingFailed] != 1 || got[localdb.PendingQueued] != 1 {
		t.Fatalf("rows %v", got)
	}
	var conflicts, ref string
	_ = app.db.QueryRowxContext(app.ctx, `SELECT conflicts, sale_ref FROM pending_sales WHERE uploaded = 1`).Scan(&conflicts, &ref)
	if conflicts != "price_mismatch" || ref != "S1" {
		t.Fatalf("uploaded row conflicts=%q ref=%q", conflicts, ref)
	}
	st := app.Status()
	if st.PendingSales != 1 || st.FailedSales != 1 || st.NextAttemptAt == "" || st.LastError != "busy" {
		t.Fatalf("status %+v", st)
	}

	// The retried sale is backing off: an immediate pass sends nothing.
	if _, err := app.SyncPending(); err != nil || srv.batches.Load() != 1 {
		t.Fatalf("backoff ignored: batches=%d err=%v", srv.batches.Load(), err)
	}
}

// A whole-batch server error counts an attempt and backs off; the network
// being down does not.
func TestOutboxBackoff(t *testing.T) {
	srv := newFakeServer(t)
	app, _ := newPrintApp(t, srv.URL, false)
	queueOffline(t, app, 1)

	app.settings.APIBaseURL = "http://127.0.0.1:1"
	if _, err := app.SyncPending(); err == nil {
		t.Fatal("offline pass reported no error")
	}
	var attempts int
	var next string
	_ = app.db.QueryRowxContext(app.ctx, `SELECT attempts, next_attempt_at FROM pending_sales`).Scan(&attempts, &next)
	if attempts != 0 || next != "" {
		t.Fatalf("offline counted an attempt: %d %q", attempts, next)
	}

	app.settings.APIBaseURL = srv.URL
	srv.status.Store(503)
	if _, err := app.SyncPending(); err == nil {
		t.Fatal("503 not reported")
	}
	_ = app.db.QueryRowxContext(app.ctx, `SELECT attempts, next_attempt_at FROM pending_sales`).Scan(&attempts, &next)
	at, perr := time.Parse(time.RFC3339, next)
	if attempts != 1 || perr != nil || time.Until(at) < 5*time.Second {
		t.Fatalf("after 503: attempts=%d next=%q", attempts, next)
	}
	// Due again (backoff elapsed) and the server is back: it uploads.
	_, _ = app.db.ExecContext(app.ctx, `UPDATE pending_sales SET next_attempt_at = '2000-01-01T00:00:00Z'`)
	srv.status.Store(0)
	if n, err := app.SyncPending(); err != nil || n != 1 {
		t.Fatalf("recovery: %d %v", n, err)
	}
}

// A refused sale is re-checked every ProbeEvery: if the back office replayed
// it meanwhile, the server answers duplicate and the till clears it.
func TestOutboxProbesRefusedSales(t *testing.T) {
	srv := newFakeServer(t)
	app, _ := newPrintApp(t, srv.URL, false)
	queueOffline(t, app, 1)
	srv.ackFor = func(s map[string]any) map[string]any {
		return map[string]any{"key": s["idempotency_key"], "status": "refused", "message": "Cashier inactive."}
	}
	_, _ = app.SyncPending()
	if got := rowsByStatus(t, app); got[localdb.PendingFailed] != 1 {
		t.Fatalf("not parked: %v", got)
	}
	// Not re-checked before ProbeEvery.
	_, _ = app.SyncPending()
	if srv.batches.Load() != 1 {
		t.Fatalf("probed too early: %d", srv.batches.Load())
	}
	_, _ = app.db.ExecContext(app.ctx, `UPDATE pending_sales SET probed_at = '2000-01-01T00:00:00Z'`)
	srv.ackFor = func(s map[string]any) map[string]any {
		return map[string]any{"key": s["idempotency_key"], "status": "duplicate", "sale_id": "S5", "receipt_no": 5}
	}
	if n, _ := app.SyncPending(); n != 1 {
		t.Fatal("probe did not clear the replayed sale")
	}
	if failed, _ := app.FailedSales(); len(failed) != 0 {
		t.Fatalf("still failed: %+v", failed)
	}
}

// Against an API without the batch endpoint the till falls back to posting
// sales one by one.
func TestOutboxLegacyFallback(t *testing.T) {
	srv := newFakeServer(t)
	srv.noBatch.Store(true)
	app, _ := newPrintApp(t, srv.URL, false)
	queueOffline(t, app, 2)
	if n, err := app.SyncPending(); err != nil || n != 2 || srv.singles.Load() != 2 {
		t.Fatalf("fallback: n=%d err=%v singles=%d", n, err, srv.singles.Load())
	}
}

// Re-pairing the till keeps unsent sales; they only ever upload to the
// business they were rung up for.
func TestOutboxSurvivesReactivationPerBusiness(t *testing.T) {
	srv := newFakeServer(t)
	app, _ := newPrintApp(t, srv.URL, false)
	_ = app.db.SetMeta(app.ctx, "tenant_slug", "kona")
	queueOffline(t, app, 2)

	if err := app.db.ResetForActivation(app.ctx, "kona"); err != nil {
		t.Fatal(err)
	}
	_ = app.db.SetMeta(app.ctx, "tenant_slug", "other-shop")
	if n, _ := app.SyncPending(); n != 0 || srv.batches.Load() != 0 {
		t.Fatalf("another business's sales were uploaded: n=%d", n)
	}
	if st := app.Status(); st.OtherBusiness != 2 || st.PendingSales != 0 {
		t.Fatalf("status %+v", st)
	}
	_ = app.db.SetMeta(app.ctx, "tenant_slug", "kona")
	if n, err := app.SyncPending(); err != nil || n != 2 {
		t.Fatalf("back on its own business: %d %v", n, err)
	}
}

// An offline supervisor approval travels as supervisor_id, never as a fake
// grant; the heartbeat reports the outbox.
func TestOfflineSupervisorAndHeartbeatReport(t *testing.T) {
	srv := newFakeServer(t)
	app, _ := newPrintApp(t, "http://127.0.0.1:1", false)
	app.rememberGrant(offlineGrantPrefix+"abc", "sup-1")
	if _, err := app.Pay(cashPay, cart, "", "", offlineGrantPrefix+"abc", "manager ok", "", "", false); err != nil {
		t.Fatal(err)
	}
	app.settings.APIBaseURL = srv.URL
	if !app.Heartbeat() {
		t.Fatal("heartbeat failed")
	}
	hb := srv.heartbts[0]
	if hb["pending"] != float64(1) || hb["version"] != "test" || hb["oldest_pending_at"] == "" {
		t.Fatalf("heartbeat report %v", hb)
	}
	if _, err := app.SyncPending(); err != nil {
		t.Fatal(err)
	}
	body := srv.bodies[0]
	if body["supervisor_id"] != "sup-1" || body["supervisor_grant"] != nil {
		t.Fatalf("supervisor fields: id=%v grant=%v", body["supervisor_id"], body["supervisor_grant"])
	}
	if !strings.Contains(body["discount_note"].(string), "manager") {
		t.Fatalf("note %v", body["discount_note"])
	}
}

func TestPaymentMethodsFromSettings(t *testing.T) {
	app, _ := newPrintApp(t, "http://127.0.0.1:1", false)
	if got := strings.Join(app.PaymentMethods(), ","); got != "cash,mpesa,card" {
		t.Fatalf("defaults %s", got)
	}
	if _, err := app.db.ExecContext(app.ctx,
		`INSERT INTO settings (key, value) VALUES ('payments.methods', '["mpesa","cash"]')`); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(app.PaymentMethods(), ","); got != "cash,mpesa" {
		t.Fatalf("from settings %s", got)
	}
}

func TestChunkSales(t *testing.T) {
	big := strings.Repeat("x", uploadMaxBytes/2+1)
	rows := []localdb.PendingSale{{Payload: big}, {Payload: big}, {Payload: "{}"}}
	if got := chunkSales(rows); len(got) != 2 || len(got[0]) != 1 || len(got[1]) != 2 {
		t.Fatalf("by size: %d chunks", len(got))
	}
	many := make([]localdb.PendingSale, uploadBatch*2+1)
	if got := chunkSales(many); len(got) != 3 {
		t.Fatalf("by count: %d chunks", len(got))
	}
}

func TestBackoffBounds(t *testing.T) {
	if d := localdb.Backoff(1); d < 12*time.Second || d > 18*time.Second {
		t.Fatalf("first retry %s", d)
	}
	if d := localdb.Backoff(3); d < 48*time.Second || d > 72*time.Second {
		t.Fatalf("third retry %s", d)
	}
	if d := localdb.Backoff(50); d > 18*time.Minute || d < 12*time.Minute {
		t.Fatalf("cap %s", d)
	}
}

// A buyer KRA PIN is checked at the till and travels with the sale (also
// through the offline outbox) so the eTIMS invoice names the buyer.
func TestBuyerPINCheckedAndCarried(t *testing.T) {
	srv := newFakeServer(t)
	app, _ := newPrintApp(t, srv.URL, false)
	if _, err := app.Pay(cashPay, cart, "", "", "", "", "P05123", "Acme", false); err == nil {
		t.Fatal("a malformed PIN was accepted")
	}
	url := app.settings.APIBaseURL
	app.settings.APIBaseURL = "http://127.0.0.1:1"
	if res, err := app.Pay(cashPay, cart, "", "", "", "", " p051234567x ", "Acme Ltd", false); err != nil || !res.Offline {
		t.Fatalf("pay: %+v %v", res, err)
	}
	app.settings.APIBaseURL = url
	srv.ackFor = func(s map[string]any) map[string]any {
		return map[string]any{"key": s["idempotency_key"], "status": "accepted", "sale_id": "S1", "receipt_no": 1}
	}
	if n, err := app.SyncPending(); err != nil || n != 1 {
		t.Fatalf("upload %d %v", n, err)
	}
	if b := srv.bodies[0]; b["buyer_pin"] != "P051234567X" || b["buyer_name"] != "Acme Ltd" {
		t.Fatalf("buyer not carried: %v %v", b["buyer_pin"], b["buyer_name"])
	}
}

package bindings

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func strp(s string) *string { return &s }

// The till applies the server's discount and price rules the moment a
// discount is entered: within the role limit passes, above it (or without
// the right at all) names the reason; override rights and scale labels pass.
func TestSupervisorReason(t *testing.T) {
	app, _ := newPrintApp(t, "http://127.0.0.1:1", false)
	app.session = &Session{CashierID: "u1", Permissions: []string{"pos.discount.apply"}, MaxDiscount: strp("10")}
	line := func(extra string) string {
		return `[{"product_id":10,"qty":"2"` + extra + `}]` // 2 × 180 = 360
	}
	if r := app.SupervisorReason(line(`,"line_discount":"30"`)); r != "" {
		t.Fatalf("8%% discount within a 10%% limit flagged: %q", r)
	}
	if r := app.SupervisorReason(line(`,"line_discount":"50"`)); !strings.Contains(r, "limit") {
		t.Fatalf("14%% discount over a 10%% limit not flagged: %q", r)
	}
	app.session.Permissions = []string{"pos.discount.override"}
	if r := app.SupervisorReason(line(`,"line_discount":"200"`)); r != "" {
		t.Fatalf("override right flagged: %q", r)
	}
	app.session.Permissions = nil
	if r := app.SupervisorReason(line(`,"line_discount":"5"`)); !strings.Contains(r, "may not give discounts") {
		t.Fatalf("discount without any right: %q", r)
	}
	if r := app.SupervisorReason(line(`,"price_override":"150"`)); !strings.Contains(r, "price") {
		t.Fatalf("price change without the right: %q", r)
	}
	if r := app.SupervisorReason(line(`,"price_override":"150","scale_code":"2012345150002"`)); r != "" {
		t.Fatalf("scale-label price flagged: %q", r)
	}
	if r := app.SupervisorReason(line(``)); r != "" {
		t.Fatalf("plain cart flagged: %q", r)
	}
}

// Offline, a sale above the cashier's limit is stopped before it is queued
// (the server would refuse it later); with a supervisor grant it queues.
func TestOfflinePayChecksLimits(t *testing.T) {
	app, _ := newPrintApp(t, "http://127.0.0.1:1", false)
	app.session = &Session{CashierID: "u1", Permissions: []string{"pos.discount.apply"}, MaxDiscount: strp("10")}
	over := `[{"product_id":10,"qty":"2","line_discount":"100"}]`
	pay := `[{"method":"cash","amount":"260.00"}]`
	_, err := app.Pay(pay, over, "", "", "", "", "", "", false)
	if err == nil || !strings.HasPrefix(err.Error(), NeedsSupervisorPrefix) {
		t.Fatalf("over-limit offline sale: %v", err)
	}
	if n, _ := app.db.PendingCount(app.ctx, ""); n != 0 {
		t.Fatalf("refused sale was queued: %d", n)
	}
	res, err := app.Pay(pay, over, "", "", "offline-grant", "", "", "", false)
	if err != nil || !res.Offline {
		t.Fatalf("supervised offline sale: %+v %v", res, err)
	}
}

// A server refusal a supervisor can clear reaches the checkout marked, so it
// asks for the PIN and pays again instead of failing.
func TestPaySupervisorRefusalIsMarked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(422)
		_, _ = w.Write([]byte(`{"error":{"code":"discount_over_limit","message":"Discount is above this role's limit."}}`))
	}))
	defer srv.Close()
	app, _ := newPrintApp(t, srv.URL, false)
	_, err := app.Pay(cashPay, cart, "", "", "", "", "", "", false)
	if err == nil || err.Error() != NeedsSupervisorPrefix+"Discount is above this role's limit." {
		t.Fatalf("got %v", err)
	}
	var ae *apiError
	if errors.As(supervisorError(&apiError{msg: "x", status: 422, code: "credit_limit"}), &ae) == false {
		t.Fatal("unrelated refusal was rewritten")
	}
}

// After the server proved unreachable, cashier calls fail fast without
// touching the network until a probe (status, heartbeat, upload) sees it.
func TestFastFailWhileDown(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer srv.Close()
	app, _ := newPrintApp(t, "http://127.0.0.1:1", false)
	if err := app.request("GET", "/x", nil, nil); !errors.Is(err, ErrOffline) {
		t.Fatalf("dead server: %v", err)
	}
	app.settings.APIBaseURL = srv.URL
	if err := app.request("GET", "/x", nil, nil); !errors.Is(err, ErrOffline) || hits.Load() != 0 {
		t.Fatalf("not fast-failed: %v hits=%d", err, hits.Load())
	}
	if !app.online() {
		t.Fatal("probe failed")
	}
	if err := app.request("GET", "/x", nil, nil); err != nil || hits.Load() != 2 {
		t.Fatalf("after probe: %v hits=%d", err, hits.Load())
	}
}

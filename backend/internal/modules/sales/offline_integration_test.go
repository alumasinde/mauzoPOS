package sales_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/shopspring/decimal"

	"mauzo/internal/core/security"
	"mauzo/internal/modules/sales"
	"mauzo/internal/testutil"
)

// offlineSetup is setup plus cleanup of the conflicts the offline path
// writes (they reference sales, so they go first).
func offlineSetup(t *testing.T) fixture {
	t.Helper()
	f := setup(t)
	testutil.Truncate(t, f.conn, "sync_conflicts")
	return f
}

func conflictKinds(t *testing.T, f fixture, saleID uint64) []string {
	t.Helper()
	var kinds []string
	if err := f.conn.SelectContext(f.ctx, &kinds,
		`SELECT kind FROM sync_conflicts WHERE tenant_id = ? AND sale_id = ? ORDER BY id`,
		f.tenantID, saleID); err != nil {
		t.Fatal(err)
	}
	return kinds
}

// The price changed in the back office while the till was offline: the
// customer paid the old price, so the sale is recorded at the till's prices
// and flagged — never refused.
func TestOfflinePriceMismatchRecordedAtTillPrices(t *testing.T) {
	f := offlineSetup(t)
	in := baseInput(f) // 2 × Bread; the server price is 100
	in.Offline = true
	in.Payments = []sales.PaymentInput{{Method: "cash", Amount: "180.00", Tendered: strptr("200.00")}}
	in.TillLines = []sales.TillLine{{UnitPrice: "90.00", Discount: "0"}}

	d, dup, err := f.svc.Complete(f.ctx, in)
	if err != nil || dup {
		t.Fatalf("offline sale refused: %v", err)
	}
	if !d.Sale.Total.Equal(decimal.NewFromInt(180)) || !d.Items[0].UnitPrice.Equal(decimal.NewFromInt(90)) {
		t.Fatalf("recorded total %s unit %s, want 180 / 90", d.Sale.Total, d.Items[0].UnitPrice)
	}
	if !d.Sale.ChangeDue.Equal(decimal.NewFromInt(20)) {
		t.Fatalf("change %s", d.Sale.ChangeDue)
	}
	if got := conflictKinds(t, f, d.Sale.ID); !slices.Equal(got, []string{sales.ConflictPriceMismatch}) {
		t.Fatalf("conflicts %v", got)
	}
	if len(d.Conflicts) != 1 || d.Conflicts[0].Details["server_total"] != "200.00" {
		t.Fatalf("returned conflicts %+v", d.Conflicts)
	}
	if got := f.balance(t); !got.Equal(decimal.NewFromInt(48)) {
		t.Fatalf("stock %s want 48", got)
	}

	// The same upload again deduplicates: no second sale, no second flag.
	if _, dup, err := f.svc.Complete(f.ctx, in); err != nil || !dup {
		t.Fatalf("retry: dup=%v err=%v", dup, err)
	}
	if got := conflictKinds(t, f, d.Sale.ID); len(got) != 1 {
		t.Fatalf("conflicts after retry %v", got)
	}
}

// Without the till's pricing, or for an online sale, payments that do not
// add up are still refused.
func TestPaymentMismatchStillRefused(t *testing.T) {
	f := offlineSetup(t)
	in := baseInput(f)
	in.Payments = []sales.PaymentInput{{Method: "cash", Amount: "180.00"}}
	in.TillLines = []sales.TillLine{{UnitPrice: "90.00"}}
	if _, _, err := f.svc.Complete(f.ctx, in); !errors.Is(err, sales.ErrUnderpaid) {
		t.Fatalf("online mismatch: %v", err)
	}
	in.Offline, in.TillLines = true, nil
	if _, _, err := f.svc.Complete(f.ctx, in); !errors.Is(err, sales.ErrUnderpaid) {
		t.Fatalf("offline mismatch without till pricing: %v", err)
	}
	// Till pricing that does not explain the payment either.
	in.TillLines = []sales.TillLine{{UnitPrice: "95.00"}}
	if _, _, err := f.svc.Complete(f.ctx, in); !errors.Is(err, sales.ErrUnderpaid) {
		t.Fatalf("offline mismatch with wrong till pricing: %v", err)
	}
	// A discount larger than the line is rejected outright.
	in.TillLines = []sales.TillLine{{UnitPrice: "100.00", Discount: "500"}}
	if _, _, err := f.svc.Complete(f.ctx, in); !errors.Is(err, sales.ErrUnderpaid) {
		t.Fatalf("absurd till discount: %v", err)
	}
	var n int
	if err := f.conn.GetContext(f.ctx, &n, `SELECT COUNT(*) FROM sales WHERE tenant_id = ?`, f.tenantID); err != nil || n != 0 {
		t.Fatalf("sales recorded: %d %v", n, err)
	}
}

// Selling more than the branch holds while offline is recorded and flagged.
func TestOfflineOversellFlagged(t *testing.T) {
	f := offlineSetup(t)
	in := baseInput(f)
	in.Offline = true
	in.Lines[0].Qty = "60" // 50 in stock
	in.Payments = []sales.PaymentInput{{Method: "cash", Amount: "6000.00"}}
	d, _, err := f.svc.Complete(f.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := conflictKinds(t, f, d.Sale.ID); !slices.Equal(got, []string{sales.ConflictOversold}) {
		t.Fatalf("conflicts %v", got)
	}
	if got := f.balance(t); !got.Equal(decimal.NewFromInt(-10)) {
		t.Fatalf("stock %s want -10", got)
	}
	// Online oversells are not flagged by the sync pipeline.
	on := baseInput(f)
	on.Lines[0].Qty = "1"
	on.Payments = []sales.PaymentInput{{Method: "cash", Amount: "100.00"}}
	d2, _, err := f.svc.Complete(f.ctx, on)
	if err != nil {
		t.Fatal(err)
	}
	if got := conflictKinds(t, f, d2.Sale.ID); len(got) != 0 {
		t.Fatalf("online sale flagged %v", got)
	}
}

// A credit sale over the limit made offline is recorded and flagged; the
// same sale online is refused (TestCreditSaleAndLimit).
func TestOfflineCreditOverLimitFlagged(t *testing.T) {
	f := offlineSetup(t)
	custPub := security.NewPublicID()
	if _, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO customers (tenant_id, public_id, name, credit_limit) VALUES (?, ?, 'Otieno', 150.00)`,
		f.tenantID, custPub); err != nil {
		t.Fatal(err)
	}
	in := baseInput(f)
	in.Offline = true
	in.CustomerID = custPub
	in.Payments = []sales.PaymentInput{{Method: "credit", Amount: "200.00"}}
	d, _, err := f.svc.Complete(f.ctx, in)
	if err != nil {
		t.Fatalf("offline credit sale refused: %v", err)
	}
	if got := conflictKinds(t, f, d.Sale.ID); !slices.Equal(got, []string{sales.ConflictCreditLimit}) {
		t.Fatalf("conflicts %v", got)
	}
	if d.Conflicts[0].Details["over_by"] != "50.00" {
		t.Fatalf("over_by %v", d.Conflicts[0].Details)
	}
}

// A product archived after the till's last sync, sold offline, is flagged;
// conflicts handed in by the caller (an offline supervisor PIN) are kept.
func TestOfflineArchivedAndCallerConflicts(t *testing.T) {
	f := offlineSetup(t)
	if _, err := f.conn.ExecContext(f.ctx,
		`UPDATE products SET status = 'archived' WHERE public_id = ?`, f.productID); err != nil {
		t.Fatal(err)
	}
	in := baseInput(f)
	in.Offline = true
	in.Conflicts = []sales.Conflict{{Kind: sales.ConflictOfflineAuth, Summary: "Mary authorised offline"}}
	d, _, err := f.svc.Complete(f.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{sales.ConflictOfflineAuth, sales.ConflictArchived}
	if got := conflictKinds(t, f, d.Sale.ID); !slices.Equal(got, want) {
		t.Fatalf("conflicts %v want %v", got, want)
	}
	// Caller conflicts are ignored on an online sale.
	on := baseInput(f)
	on.Conflicts = in.Conflicts
	d2, _, err := f.svc.Complete(f.ctx, on)
	if err != nil {
		t.Fatal(err)
	}
	if got := conflictKinds(t, f, d2.Sale.ID); len(got) != 0 {
		t.Fatalf("online sale flagged %v", got)
	}
}

// FindByIdempotencyKey returns the recorded sale, or nil.
func TestFindByIdempotencyKey(t *testing.T) {
	f := offlineSetup(t)
	in := baseInput(f)
	if got, err := f.svc.FindByIdempotencyKey(f.ctx, f.tenantID, in.IdempotencyKey); err != nil || got != nil {
		t.Fatalf("before: %v %v", got, err)
	}
	d, _, err := f.svc.Complete(f.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.FindByIdempotencyKey(f.ctx, f.tenantID, in.IdempotencyKey)
	if err != nil || got == nil || got.Sale.ID != d.Sale.ID || len(got.Items) != 1 {
		t.Fatalf("after: %+v %v", got, err)
	}
}

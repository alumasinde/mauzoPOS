package syncmon_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/db"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/branches"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/customers"
	"mauzo/internal/modules/inventory"
	"mauzo/internal/modules/pos"
	"mauzo/internal/modules/pricing"
	_ "mauzo/internal/modules/registerall" // every permission
	"mauzo/internal/modules/sales"
	"mauzo/internal/modules/syncmon"
	"mauzo/internal/testutil"
)

type fixture struct {
	conn      *sqlx.DB
	ctx       context.Context
	pos       *pos.Service
	posRepo   *pos.Repo
	mon       *syncmon.Service
	dev       pos.Device
	tenantID  uint64
	branchID  uint64
	cashier   string // public ids
	super     string
	product   string
	cashierID uint64
}

func exec(t *testing.T, conn *sqlx.DB, q string, args ...any) {
	t.Helper()
	if _, err := conn.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func idOf(t *testing.T, conn *sqlx.DB, q string, args ...any) uint64 {
	t.Helper()
	var id uint64
	if err := conn.GetContext(context.Background(), &id, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return id
}

// role creates a role with permissions and an optional max discount.
func role(t *testing.T, f *fixture, code, maxDiscount string, perms ...string) uint64 {
	t.Helper()
	exec(t, f.conn, `INSERT INTO roles (tenant_id, public_id, code, name, is_system, max_discount_percent)
		VALUES (?, ?, ?, ?, 0, NULLIF(?, ''))`, f.tenantID, security.NewPublicID(), code, code, maxDiscount)
	id := idOf(t, f.conn, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, f.tenantID, code)
	testutil.EnsurePermissions(t, f.conn, perms...)
	for _, p := range perms {
		exec(t, f.conn, `INSERT INTO role_permissions (role_id, permission) VALUES (?, ?)`, id, p)
	}
	return id
}

func user(t *testing.T, f *fixture, name string, roleID uint64) (string, uint64) {
	t.Helper()
	pub := security.NewPublicID()
	exec(t, f.conn, `INSERT INTO users (tenant_id, public_id, name, username, role_id, all_branches, status)
		VALUES (?, ?, ?, ?, ?, 1, 'active')`, f.tenantID, pub, name, name, roleID)
	return pub, idOf(t, f.conn, `SELECT id FROM users WHERE public_id = ?`, pub)
}

func setup(t *testing.T) *fixture {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn,
		"sync_dead_letters", "sync_conflicts", "audit_logs",
		"sale_return_items", "sale_returns", "sale_payments", "sale_items", "sales",
		"tenant_counters", "customers", "stock_movements", "stock_balances", "stock_locations",
		"pos_terminals", "user_branches", "users", "role_permissions", "roles",
		"products", "tenant_modules", "tenant_settings", "tenant_subscriptions", "branches", "tenants")
	f := &fixture{conn: conn, ctx: context.Background()}
	exec(t, conn, `INSERT INTO tenants (public_id, name, slug, status, business_type)
		VALUES (?, 'Sync Shop', 'syncshop', 'active', 'retail')`, security.NewPublicID())
	f.tenantID = idOf(t, conn, `SELECT id FROM tenants WHERE slug = 'syncshop'`)
	branchSvc := branches.NewService(conn, branches.NewRepo(conn))
	b, err := branchSvc.Create(f.ctx, f.tenantID, branches.CreateRequest{Code: "MAIN", Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	if f.branchID, err = branchSvc.BranchByPublicID(f.ctx, f.tenantID, b.PublicID); err != nil {
		t.Fatal(err)
	}

	cashierRole := role(t, f, "cashier", "5", "pos.sale.create", "pos.discount.apply")
	superRole := role(t, f, "supervisor", "", "pos.sale.create", "pos.discount.apply", "pos.discount.override")
	f.cashier, f.cashierID = user(t, f, "jane", cashierRole)
	f.super, _ = user(t, f, "mary", superRole)

	f.product = security.NewPublicID()
	exec(t, conn, `INSERT INTO products (tenant_id, public_id, sku, name, kind, price, track_stock, status)
		VALUES (?, ?, 'SKU-1', 'Bread', 'standard', 100.00, 1, 'active')`, f.tenantID, f.product)
	exec(t, conn, `INSERT INTO pos_terminals (tenant_id, branch_id, public_id, name, status, activated_at)
		VALUES (?, ?, ?, 'Till 1', 'active', NOW(3))`, f.tenantID, f.branchID, security.NewPublicID())
	f.dev = pos.Device{TenantID: f.tenantID, BranchID: f.branchID,
		TerminalID: idOf(t, conn, `SELECT id FROM pos_terminals WHERE tenant_id = ?`, f.tenantID)}

	taxRepo := catalog.NewTaxonomyRepo(conn)
	catalogSvc := catalog.NewService(conn, catalog.NewProductRepo(conn), taxRepo, nil)
	pricingSvc := pricing.NewService(conn, pricing.NewRepo(conn), catalogSvc, branchSvc)
	promoSvc := pricing.NewPromoService(conn, pricing.NewRepo(conn), catalogSvc, catalog.NewTaxonomyService(taxRepo))
	invSvc := inventory.NewService(conn, inventory.NewRepo(conn), inventory.NewDocsRepo(conn), catalogSvc, branchSvc)
	salesSvc := sales.NewService(conn, sales.NewRepo(conn), catalogSvc, pricingSvc, promoSvc, invSvc,
		customers.NewService(customers.NewRepo(conn)))
	err = db.WithTx(f.ctx, conn, func(tx *sqlx.Tx) error {
		return invSvc.PostStockInTx(f.ctx, tx, f.tenantID, f.cashierID, f.branchID, "receive", "test", "seed",
			"", "", []inventory.LineRequest{{ProductID: f.product, Qty: "100"}}, +1)
	})
	if err != nil {
		t.Fatal(err)
	}

	f.posRepo = pos.NewRepo(conn)
	f.pos = pos.NewService(conn, f.posRepo)
	f.pos.BindSales(salesSvc)
	f.mon = syncmon.NewService(syncmon.NewRepo(conn))
	f.mon.BindReplayer(replayer{f.pos})
	return f
}

type replayer struct{ svc *pos.Service }

func (r replayer) ReplayDeadLetter(ctx context.Context, tenantID uint64, id string) (syncmon.ReplayResult, error) {
	a, err := r.svc.ReplayDeadLetter(ctx, tenantID, id)
	return syncmon.ReplayResult{Status: a.Status, SaleID: a.SaleID, Code: a.Code, Message: a.Message,
		Conflicts: a.Conflicts}, err
}

// sale builds an outbox payload: one line of Bread (100.00 each).
func (f *fixture) sale(qty, discount, paid string, mutate func(m map[string]any)) json.RawMessage {
	m := map[string]any{
		"idempotency_key": security.NewPublicID(), "cashier_id": f.cashier,
		"sold_at": "2026-12-14T08:00:00Z", "offline": true, "order_discount": "",
		"lines":    []map[string]any{{"product_id": f.product, "qty": qty, "discount": discount}},
		"payments": []map[string]any{{"method": "cash", "amount": paid}},
	}
	if mutate != nil {
		mutate(m)
	}
	raw, _ := json.Marshal(m)
	return raw
}

func statuses(acks []pos.UploadAck) []string {
	out := make([]string, len(acks))
	for i, a := range acks {
		out[i] = a.Status
	}
	return out
}

func TestOutboxUploadDeadLettersAndReview(t *testing.T) {
	f := setup(t)

	good := f.sale("2", "", "200.00", nil)
	unknown := f.sale("1", "", "100.00", func(m map[string]any) {
		m["lines"] = []map[string]any{{"product_id": security.NewPublicID(), "qty": "1"}}
	})
	// 50 off a 200 line is 25 % - above the cashier's 5 %.
	supervised := f.sale("2", "50", "150.00", func(m map[string]any) {
		m["supervisor_id"] = f.super
		m["supervisor_grant"] = "expired-or-unknown-grant"
	})
	unauthorized := f.sale("2", "50", "150.00", nil)

	acks := f.pos.Upload(f.ctx, f.dev, []json.RawMessage{good, unknown, supervised, unauthorized})
	want := []string{pos.AckAccepted, pos.AckRefused, pos.AckAccepted, pos.AckRefused}
	if got := statuses(acks); !equal(got, want) {
		t.Fatalf("acks %v want %v (%+v)", got, want, acks)
	}
	if acks[0].SaleID == "" || acks[0].ReceiptNo == 0 {
		t.Fatalf("accepted ack without sale ref: %+v", acks[0])
	}
	if !equal(acks[2].Conflicts, []string{sales.ConflictOfflineAuth}) {
		t.Fatalf("supervised sale conflicts %v", acks[2].Conflicts)
	}
	if acks[3].Code != "discount_over_limit" {
		t.Fatalf("unauthorized discount code %q", acks[3].Code)
	}

	// The same outbox item uploaded again is a duplicate, not a second sale.
	if again := f.pos.Upload(f.ctx, f.dev, []json.RawMessage{good}); again[0].Status != pos.AckDuplicate ||
		again[0].SaleID != acks[0].SaleID {
		t.Fatalf("re-upload %+v", again[0])
	}
	// A duplicate is recognised before the grant / cashier checks.
	var withGrant map[string]any
	_ = json.Unmarshal(good, &withGrant)
	withGrant["offline"], withGrant["supervisor_grant"] = false, "never-minted"
	raw, _ := json.Marshal(withGrant)
	if _, dup, err := f.pos.RecordSale(f.ctx, f.dev, decodeReq(t, raw)); err != nil || !dup {
		t.Fatalf("dedupe before grant check: dup=%v err=%v", dup, err)
	}

	// Two dead letters are open; a refused re-upload counts an attempt.
	f.pos.Upload(f.ctx, f.dev, []json.RawMessage{unknown})
	dead, total, err := f.mon.DeadLetters(f.ctx, f.tenantID, syncmon.ListFilter{Status: "open"})
	if err != nil || total != 2 {
		t.Fatalf("dead letters %d %v", total, err)
	}
	var unknownDL, discountDL syncmon.DeadLetter
	for _, d := range dead {
		if d.ErrorCode == "discount_over_limit" {
			discountDL = d
		} else {
			unknownDL = d
		}
	}
	if unknownDL.Attempts != 2 || unknownDL.Sale == nil || unknownDL.Sale.Cashier != "jane" ||
		unknownDL.Sale.Paid != "100.00" {
		t.Fatalf("unknown-product dead letter %+v sale=%+v", unknownDL, unknownDL.Sale)
	}

	// Terminal health: the till reported its outbox; open dead letters need attention.
	if err := f.posRepo.ReportSync(f.ctx, f.dev.TerminalID, pos.SyncReport{
		Pending: 3, Failed: 2, OldestPendingAt: "2026-12-14T07:00:00Z", Version: "1.4.0",
	}); err != nil {
		t.Fatal(err)
	}
	ov, err := f.mon.Overview(f.ctx, f.tenantID, nil)
	if err != nil || ov.Terminals != 1 || ov.Items[0].Health != syncmon.HealthAttention ||
		ov.PendingSales != 3 || ov.OpenDeadLetters != 2 || ov.OpenConflicts != 1 ||
		ov.Items[0].AppVersion == nil || *ov.Items[0].AppVersion != "1.4.0" {
		t.Fatalf("overview %+v err=%v", ov, err)
	}
	// Branch scope hides other branches' terminals and rows.
	if other, _ := f.mon.Overview(f.ctx, f.tenantID, []uint64{f.branchID + 999}); other.Terminals != 0 || other.OpenDeadLetters != 0 {
		t.Fatalf("out-of-scope overview %+v", other)
	}
	if _, err := f.mon.RetryDeadLetter(f.ctx, f.tenantID, []uint64{f.branchID + 999}, discountDL.ID); !errors.Is(err, syncmon.ErrDeadNotFound) {
		t.Fatalf("out-of-scope retry: %v", err)
	}

	// Review the conflict: a note is required.
	conflicts, _, err := f.mon.Conflicts(f.ctx, f.tenantID, syncmon.ListFilter{Status: "open"})
	if err != nil || len(conflicts) != 1 || conflicts[0].Kind != sales.ConflictOfflineAuth ||
		conflicts[0].SaleID != acks[2].SaleID || conflicts[0].TerminalName != "Till 1" {
		t.Fatalf("conflicts %+v err=%v", conflicts, err)
	}
	if err := f.mon.ResolveConflict(f.ctx, f.tenantID, nil, conflicts[0].ID, f.cashierID, "  "); !errors.Is(err, syncmon.ErrNoteRequired) {
		t.Fatalf("empty note: %v", err)
	}
	if err := f.mon.ResolveConflict(f.ctx, f.tenantID, nil, conflicts[0].ID, f.cashierID, "Checked with Mary"); err != nil {
		t.Fatal(err)
	}
	if err := f.mon.ResolveConflict(f.ctx, f.tenantID, nil, conflicts[0].ID, f.cashierID, "again"); !errors.Is(err, syncmon.ErrConflictNotFound) {
		t.Fatalf("double resolve: %v", err)
	}

	// Fix the cause (raise the cashier's limit) and replay from the back office.
	exec(t, f.conn, `UPDATE roles SET max_discount_percent = 50 WHERE tenant_id = ? AND code = 'cashier'`, f.tenantID)
	res, err := f.mon.RetryDeadLetter(f.ctx, f.tenantID, nil, discountDL.ID)
	if err != nil || res.Status != pos.AckAccepted || res.SaleID == "" {
		t.Fatalf("replay %+v err=%v", res, err)
	}
	var status string
	var saleID *uint64
	if err := f.conn.QueryRowxContext(f.ctx, `SELECT status, sale_id FROM sync_dead_letters WHERE public_id = ?`,
		discountDL.ID).Scan(&status, &saleID); err != nil || status != "resolved" || saleID == nil {
		t.Fatalf("replayed dead letter: %s %v %v", status, saleID, err)
	}
	// The till later probes the same sale: it deduplicates.
	if probe := f.pos.Upload(f.ctx, f.dev, []json.RawMessage{unauthorized}); probe[0].Status != pos.AckDuplicate {
		t.Fatalf("probe after replay %+v", probe[0])
	}

	// Dismiss the other one; a later probe keeps it dismissed.
	if err := f.mon.DismissDeadLetter(f.ctx, f.tenantID, nil, unknownDL.ID, f.cashierID, ""); !errors.Is(err, syncmon.ErrNoteRequired) {
		t.Fatalf("dismiss without note: %v", err)
	}
	if err := f.mon.DismissDeadLetter(f.ctx, f.tenantID, nil, unknownDL.ID, f.cashierID, "Re-entered by hand"); err != nil {
		t.Fatal(err)
	}
	f.pos.Upload(f.ctx, f.dev, []json.RawMessage{unknown})
	if err := f.conn.GetContext(f.ctx, &status, `SELECT status FROM sync_dead_letters WHERE public_id = ?`,
		unknownDL.ID); err != nil || status != "dismissed" {
		t.Fatalf("dismissed row reopened: %s %v", status, err)
	}
	if _, err := f.mon.RetryDeadLetter(f.ctx, f.tenantID, nil, unknownDL.ID); !errors.Is(err, syncmon.ErrDeadNotFound) {
		t.Fatalf("retry dismissed: %v", err)
	}
	var sold int
	if err := f.conn.GetContext(f.ctx, &sold, `SELECT COUNT(*) FROM sales WHERE tenant_id = ?`, f.tenantID); err != nil || sold != 3 {
		t.Fatalf("sales recorded %d (want 3: good, supervised, replayed) %v", sold, err)
	}
}

// A malformed item or one without a key is refused on its own; the rest of
// the batch still lands.
func TestUploadItemsAreIndependent(t *testing.T) {
	f := setup(t)
	noKey := f.sale("1", "", "100.00", func(m map[string]any) { delete(m, "idempotency_key") })
	acks := f.pos.Upload(f.ctx, f.dev, []json.RawMessage{
		json.RawMessage(`{"lines": "not-a-list"}`), noKey, f.sale("1", "", "100.00", nil),
	})
	if got := statuses(acks); !equal(got, []string{pos.AckRefused, pos.AckRefused, pos.AckAccepted}) {
		t.Fatalf("acks %v", got)
	}
	if acks[1].Code != "idempotency_key_required" {
		t.Fatalf("no-key code %q", acks[1].Code)
	}
}

func decodeReq(t *testing.T, raw []byte) pos.SaleRequest {
	t.Helper()
	var r pos.SaleRequest
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

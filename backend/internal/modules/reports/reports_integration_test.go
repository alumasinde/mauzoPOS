package reports_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/branches"
	"mauzo/internal/modules/reports"
	"mauzo/internal/testutil"
)

type fixture struct {
	svc       *reports.Service
	conn      *sqlx.DB
	tenant    uint64
	branch    uint64
	branch2   uint64
	branchPub string
	actor     identity.Actor
	ctx       context.Context
}

func setup(t *testing.T) *fixture {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn,
		"sync_dead_letters", "sync_conflicts", "etims_invoices", "etims_items", "etims_devices", "pos_terminals",
		"mpesa_reversals", "mpesa_events", "mpesa_transactions",
		"sale_payments", "sale_items", "sales", "tenant_counters",
		"reorder_levels", "stock_balances", "stock_movements", "product_batches",
		"stock_locations", "product_variants", "products", "categories",
		"user_branches", "users", "role_permissions", "roles",
		"branches", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Rep Shop', 'repshop', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	f := &fixture{conn: conn, ctx: ctx}
	if err := conn.GetContext(ctx, &f.tenant, `SELECT id FROM tenants WHERE slug='repshop'`); err != nil {
		t.Fatal(err)
	}
	branchSvc := branches.NewService(conn, branches.NewRepo(conn))
	b1, err := branchSvc.Create(ctx, f.tenant, branches.CreateRequest{Code: "MAIN", Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	b2, err := branchSvc.Create(ctx, f.tenant, branches.CreateRequest{Code: "EAST", Name: "East"})
	if err != nil {
		t.Fatal(err)
	}
	if f.branch, err = branchSvc.BranchByPublicID(ctx, f.tenant, b1.PublicID); err != nil {
		t.Fatal(err)
	}
	if f.branch2, err = branchSvc.BranchByPublicID(ctx, f.tenant, b2.PublicID); err != nil {
		t.Fatal(err)
	}
	f.branchPub = b1.PublicID
	f.svc = reports.NewService(conn, reports.NewRepo(conn), branchSvc)
	f.actor = identity.Actor{
		Type: identity.ActorUser, TenantID: f.tenant, ID: 1, Role: "owner",
		Access: identity.Access{Perms: authz.AllOf(), AllBranches: true},
	}
	return f
}

// addSale inserts a sale with items + a payment, direct SQL.
func (f *fixture) addSale(t *testing.T, branchID uint64, soldAt time.Time, total, tax string) uint64 {
	t.Helper()
	res, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO sales (tenant_id, branch_id, public_id, receipt_no, status, subtotal, tax, total, paid, sold_at)
		 VALUES (?,?,?,?, 'completed', ?, ?, ?, ?, ?)`,
		f.tenant, branchID, security.NewPublicID(), time.Now().UnixNano(), total, tax, total, total, soldAt)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return uint64(id)
}

func (f *fixture) addItem(t *testing.T, saleID uint64, productID uint64, name, qty, price, taxRate, tax, total string) {
	t.Helper()
	var rate any
	if taxRate != "" {
		rate = taxRate
	}
	if _, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO sale_items (tenant_id, sale_id, line_no, product_id, name, sku, qty, unit_price, tax_rate, tax, total)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		f.tenant, saleID, 1, productID, name, "SKU", qty, price, rate, tax, total); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) addPayment(t *testing.T, saleID uint64, method, amount, status string, at time.Time) {
	t.Helper()
	if _, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO sale_payments (tenant_id, sale_id, method, amount, status, created_at)
		 VALUES (?,?,?,?,?,?)`, f.tenant, saleID, method, amount, status, at); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) product(t *testing.T, name string, catID *uint64) uint64 {
	t.Helper()
	res, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO products (tenant_id, public_id, sku, name, kind, sell_by, price, status, track_stock)
		 VALUES (?,?,?,?, 'standard', 'unit', '100', 'active', 1)`,
		f.tenant, security.NewPublicID(), name, name)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if catID != nil {
		if _, err := f.conn.ExecContext(f.ctx,
			`UPDATE products SET category_id=? WHERE id=?`, *catID, id); err != nil {
			t.Fatal(err)
		}
	}
	return uint64(id)
}

func day(i int) *time.Time {
	t := time.Now().Truncate(24*time.Hour).AddDate(0, 0, -i)
	return &t
}

func TestSalesReportGroupings(t *testing.T) {
	f := setup(t)
	now := time.Now()
	f0 := reports.Filter{From: day(7), To: day(-1)}

	// Two products, a category, sales across two branches.
	var catID uint64
	res, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO categories (tenant_id, public_id, name) VALUES (?,?, 'Grocery')`,
		f.tenant, security.NewPublicID())
	if err != nil {
		t.Fatal(err)
	}
	cid, _ := res.LastInsertId()
	catID = uint64(cid)
	p1 := f.product(t, "Rice", &catID)
	p2 := f.product(t, "Beans", nil)

	s1 := f.addSale(t, f.branch, now, "1000", "160")
	f.addItem(t, s1, p1, "Rice", "2", "500", "16", "160", "1000")
	f.addPayment(t, s1, "cash", "1000", "confirmed", now)
	s2 := f.addSale(t, f.branch2, now, "600", "96")
	f.addItem(t, s2, p2, "Beans", "3", "200", "16", "96", "600")
	f.addPayment(t, s2, "mpesa", "600", "confirmed", now)
	f.addPayment(t, s2, "mpesa", "150", "refunded", now) // nets to 450

	rep, err := f.svc.Sales(f.ctx, f.actor, f0, "day")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Count != 2 || rep.Summary.Total.String() != "1600" || rep.Summary.Refunds.String() != "150" {
		t.Fatalf("summary = %+v", rep.Summary)
	}
	if len(rep.Rows) != 1 { // same day
		t.Fatalf("day rows = %d", len(rep.Rows))
	}

	rep, err = f.svc.Sales(f.ctx, f.actor, f0, "product")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 2 || rep.Rows[0].Label != "Rice" || rep.Rows[0].Qty.String() != "2" {
		t.Fatalf("product rows = %+v", rep.Rows)
	}

	rep, err = f.svc.Sales(f.ctx, f.actor, f0, "category")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 2 {
		t.Fatalf("category rows = %+v", rep.Rows)
	}
	labels := map[string]bool{rep.Rows[0].Label: true, rep.Rows[1].Label: true}
	if !labels["Grocery"] || !labels["Uncategorised"] {
		t.Fatalf("category labels = %v", labels)
	}

	rep, err = f.svc.Sales(f.ctx, f.actor, f0, "branch")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 2 {
		t.Fatalf("branch rows = %+v", rep.Rows)
	}

	rep, err = f.svc.Sales(f.ctx, f.actor, f0, "payment")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 2 {
		t.Fatalf("payment rows = %+v", rep.Rows)
	}
	// mpesa netted: 600 - 150 = 450.
	for _, r := range rep.Rows {
		if r.Label == "mpesa" && r.Total.String() != "450" {
			t.Fatalf("mpesa total = %s", r.Total)
		}
	}

	// Branch scoping: a restricted actor sees only their branch.
	restricted := identity.Actor{
		Type: identity.ActorUser, TenantID: f.tenant, ID: 1, Role: "manager",
		Access: identity.Access{Perms: authz.AllOf(), Branches: []uint64{f.branch}},
	}
	rep, err = f.svc.Sales(f.ctx, restricted, f0, "branch")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Total.String() != "1000" || len(rep.Rows) != 1 || rep.Rows[0].Label != "Main" {
		t.Fatalf("restricted report = %+v", rep)
	}
}

func TestTaxReport(t *testing.T) {
	f := setup(t)
	now := time.Now()
	p := f.product(t, "Milk", nil)
	s := f.addSale(t, f.branch, now, "1160", "160")
	f.addItem(t, s, p, "Milk", "10", "116", "16", "160", "1160")
	s2 := f.addSale(t, f.branch, now, "100", "0")
	f.addItem(t, s2, p, "Milk", "1", "100", "", "0", "100") // exempt line

	rep, err := f.svc.Tax(f.ctx, f.actor, reports.Filter{From: day(1), To: day(-1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 2 {
		t.Fatalf("tax rows = %+v", rep.Rows)
	}
	var rated, exempt reports.TaxRow
	for _, r := range rep.Rows {
		if r.Rate == "16%" {
			rated = r
		} else {
			exempt = r
		}
	}
	if rated.Tax.String() != "160" || rated.Taxable.String() != "1000" {
		t.Fatalf("rated row = %+v", rated)
	}
	if exempt.Taxable.String() != "100" || exempt.Tax.String() != "0" {
		t.Fatalf("exempt row = %+v", exempt)
	}
	if rep.Tax.String() != "160" || rep.Gross.String() != "1260" {
		t.Fatalf("totals = %+v", rep)
	}
}

func TestInventoryReports(t *testing.T) {
	f := setup(t)
	p := f.product(t, "Flour", nil)
	// A location + batch + balances.
	res, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO stock_locations (tenant_id, branch_id, public_id, name, kind)
		 VALUES (?,?,?,'Store','storage')`, f.tenant, f.branch, security.NewPublicID())
	if err != nil {
		t.Fatal(err)
	}
	locID, _ := res.LastInsertId()
	res, err = f.conn.ExecContext(f.ctx,
		`INSERT INTO product_batches (tenant_id, product_id, variant_id, batch_no, expiry_date)
		 VALUES (?,?,0,'B9', DATE_ADD(CURDATE(), INTERVAL 10 DAY))`, f.tenant, p)
	if err != nil {
		t.Fatal(err)
	}
	batchID, _ := res.LastInsertId()
	if _, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO stock_balances (tenant_id, branch_id, location_id, product_id, variant_id, batch_id, qty, avg_cost)
		 VALUES (?,?,?,?,0,?, '20', '50')`, f.tenant, f.branch, locID, p, batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO stock_movements (tenant_id, branch_id, location_id, product_id, qty, kind)
		 VALUES (?,?,?,?,20,'receive'), (?,?,?,?,-5,'sale')`,
		f.tenant, f.branch, locID, p, f.tenant, f.branch, locID, p); err != nil {
		t.Fatal(err)
	}
	filt := reports.Filter{Days: 30}
	val, err := f.svc.Valuation(f.ctx, f.actor, filt)
	if err != nil {
		t.Fatal(err)
	}
	if len(val) != 1 || val[0].Qty.String() != "20" || val[0].Value.String() != "1000" || val[0].AvgCost.String() != "50" {
		t.Fatalf("valuation = %+v", val)
	}
	mov, err := f.svc.Movements(f.ctx, f.actor, reports.Filter{From: day(1), To: day(-1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(mov) != 1 || mov[0].Received.String() != "20" || mov[0].Sold.String() != "5" || mov[0].Net.String() != "15" {
		t.Fatalf("movements = %+v", mov)
	}
	exp, err := f.svc.Expiry(f.ctx, f.actor, filt)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp) != 1 || exp[0].BatchNo != "B9" || exp[0].Days != 10 {
		t.Fatalf("expiry = %+v", exp)
	}
	// Dead stock: last sale just now → not dead with a 90d window.
	dead, err := f.svc.DeadStock(f.ctx, f.actor, reports.Filter{Days: 90})
	if err != nil {
		t.Fatal(err)
	}
	if len(dead) != 0 {
		t.Fatalf("dead stock = %+v", dead)
	}
	// …but dead under a 0-minute window needs an explicit old sale. With Days=0
	// the service defaults to 90, so push the sale back in time.
	if _, err := f.conn.ExecContext(f.ctx,
		`UPDATE stock_movements SET created_at = DATE_SUB(NOW(), INTERVAL 120 DAY)
		 WHERE tenant_id=? AND kind='sale'`, f.tenant); err != nil {
		t.Fatal(err)
	}
	dead, err = f.svc.DeadStock(f.ctx, f.actor, reports.Filter{Days: 90})
	if err != nil {
		t.Fatal(err)
	}
	if len(dead) != 1 || dead[0].Qty.String() != "20" {
		t.Fatalf("dead stock = %+v", dead)
	}
}

func TestMpesaAndBranchReports(t *testing.T) {
	f := setup(t)
	sale := f.addSale(t, f.branch, time.Now(), "500", "80")
	mk := func(amount string, status string, allocated *uint64, branch uint64) {
		var bid any
		if branch != 0 {
			bid = branch
		}
		if _, err := f.conn.ExecContext(f.ctx,
			`INSERT INTO mpesa_transactions (tenant_id, public_id, branch_id, kind, status, trans_id, amount, allocated_sale_id)
			 VALUES (?,?,?, 'c2b', ?, ?, ?, ?)`,
			f.tenant, security.NewPublicID(), bid, status, security.NewPublicID(), amount, allocated); err != nil {
			t.Fatal(err)
		}
	}
	mk("500", "success", &sale, f.branch) // allocated
	mk("300", "success", nil, f.branch)   // unallocated
	mk("200", "success", nil, f.branch2)  // other branch
	mk("100", "pending", nil, f.branch)   // pending

	rep, err := f.svc.Mpesa(f.ctx, f.actor, reports.Filter{From: day(1), To: day(-1)})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Collected.String() != "1000" || rep.Allocated.String() != "500" ||
		rep.Unallocated.String() != "500" || rep.Pending != 1 {
		t.Fatalf("mpesa = %+v", rep)
	}

	rows, err := f.svc.Branches(f.ctx, f.actor, reports.Filter{From: day(1), To: day(-1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("branches = %+v", rows)
	}
	var main, east reports.BranchRow
	for _, r := range rows {
		if r.Branch == "Main" {
			main = r
		} else {
			east = r
		}
	}
	if main.SalesCount != 1 || main.MpesaCollected.String() != "800" || east.MpesaCollected.String() != "200" {
		t.Fatalf("branches = %+v", rows)
	}
}

func TestExportShapes(t *testing.T) {
	f := setup(t)
	s := f.addSale(t, f.branch, time.Now(), "100", "16")
	p := f.product(t, "Bread", nil)
	f.addItem(t, s, p, "Bread", "1", "100", "16", "16", "100")
	tab, err := f.svc.Export(f.ctx, f.actor, "sales",
		reports.Filter{From: day(1), To: day(-1)}, "product", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tab.Columns) != 8 || len(tab.Rows) != 1 || tab.Rows[0][0] != "Bread" {
		t.Fatalf("export = %+v", tab)
	}
	var buf strings.Builder
	if err := tab.WriteCSV(&buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Bread") || !strings.Contains(buf.String(), "subtotal") {
		t.Fatalf("csv = %q", buf.String())
	}
	var pdf strings.Builder
	if err := tab.WritePDF(&pdf, "Sales report - by product", "this week", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pdf.String(), "%PDF-") || !strings.Contains(pdf.String(), "(Bread)") {
		t.Fatalf("pdf export missing content")
	}
	if _, err := f.svc.Export(f.ctx, f.actor, "nope", reports.Filter{}, "day", ""); err == nil {
		t.Fatal("expected error for unknown report")
	}
}

// The platform console sees every till that needs attention, across tenants.
func TestPlatformSyncHealth(t *testing.T) {
	f := setup(t)
	repo := reports.NewRepo(f.conn)
	exec := func(q string, args ...any) uint64 {
		t.Helper()
		res, err := f.conn.ExecContext(f.ctx, q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return uint64(id)
	}
	healthy := exec(`INSERT INTO pos_terminals (tenant_id, branch_id, public_id, name, status, last_seen_at)
		VALUES (?, ?, ?, 'Till 1', 'active', NOW())`, f.tenant, f.branch, security.NewPublicID())
	backlog := exec(`INSERT INTO pos_terminals (tenant_id, branch_id, public_id, name, status, last_seen_at,
		sync_pending, sync_failed) VALUES (?, ?, ?, 'Till 2', 'active', NOW(), 4, 1)`,
		f.tenant, f.branch2, security.NewPublicID())
	exec(`INSERT INTO sync_dead_letters (tenant_id, branch_id, terminal_id, public_id, idempotency_key, payload)
		VALUES (?, ?, ?, ?, 'k1', '{}')`, f.tenant, f.branch2, backlog, security.NewPublicID())
	_ = healthy
	o, err := repo.PlatformOverview(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if o.Sync.PendingSales != 4 || o.Sync.FailedSales != 1 || o.Sync.TillsWithBacklog != 1 || o.Sync.OpenDeadLetters != 1 {
		t.Fatalf("sync totals %+v", o.Sync)
	}
	tills, err := repo.TillsNeedingAttention(f.ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(tills) != 1 || tills[0].Terminal != "Till 2" || tills[0].Tenant != "Rep Shop" || tills[0].OpenDeadLetters != 1 {
		t.Fatalf("tills %+v", tills)
	}
}

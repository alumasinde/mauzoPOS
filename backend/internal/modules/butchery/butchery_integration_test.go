package butchery_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/branches"
	"mauzo/internal/modules/butchery"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/inventory"
	"mauzo/internal/modules/purchasing"
	"mauzo/internal/testutil"
)

type fixture struct {
	svc       *butchery.Service
	cat       *catalog.Service
	conn      *sqlx.DB
	tenant    uint64
	branch    uint64
	branchPub string
	actor     identity.Actor
}

func setup(t *testing.T) *fixture {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn,
		"butchery_breakdowns", "butchery_carcasses", "suppliers",
		"tenant_counters", "reorder_levels", "stock_balances", "stock_movements",
		"product_batches", "stock_locations", "product_images", "product_components",
		"product_barcodes", "product_variants", "products", "categories", "brands",
		"user_branches", "users", "role_permissions", "roles", "branches", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx, `DELETE FROM units WHERE tenant_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Butchery', 'butch', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var tenantID uint64
	if err := conn.GetContext(ctx, &tenantID, `SELECT id FROM tenants WHERE slug='butch'`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO roles (tenant_id, public_id, code, name, is_system)
		 VALUES (?, ?, 'owner', 'Owner', 1)`, tenantID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var roleID uint64
	if err := conn.GetContext(ctx, &roleID,
		`SELECT id FROM roles WHERE tenant_id=? AND code='owner'`, tenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO users (tenant_id, role_id, public_id, name, email, pin_hash, password_hash, status)
		 VALUES (?, ?, ?, 'Butcher', 'b@b.co', '', '', 'active')`,
		tenantID, roleID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var userID uint64
	if err := conn.GetContext(ctx, &userID,
		`SELECT id FROM users WHERE tenant_id=? AND name='Butcher'`, tenantID); err != nil {
		t.Fatal(err)
	}

	images, err := catalog.NewDiskImageStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	taxRepo := catalog.NewTaxonomyRepo(conn)
	catSvc := catalog.NewService(conn, catalog.NewProductRepo(conn), taxRepo, images)
	branchSvc := branches.NewService(conn, branches.NewRepo(conn))
	invSvc := inventory.NewService(conn, inventory.NewRepo(conn), inventory.NewDocsRepo(conn), catSvc, branchSvc)
	purchRepo := purchasing.NewRepo(conn)
	svc := butchery.NewService(conn, butchery.NewRepo(conn), catSvc, invSvc, purchRepo)

	b, err := branchSvc.Create(ctx, tenantID, branches.CreateRequest{Code: "MAIN", Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	bid, err := branchSvc.BranchByPublicID(ctx, tenantID, b.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{
		svc: svc, cat: catSvc, conn: conn,
		tenant: tenantID, branch: bid, branchPub: b.PublicID,
		actor: identity.Actor{
			Type: identity.ActorUser, TenantID: tenantID, ID: userID, Role: "owner",
			Access: identity.Access{Perms: authz.AllOf(), AllBranches: true},
		},
	}
}

func boolP(b bool) *bool { return &b }

func (f *fixture) product(t *testing.T, name, cost string) catalog.Product {
	t.Helper()
	p, err := f.cat.Create(context.Background(), f.tenant, catalog.ProductRequest{
		Name: name, SKU: name, Price: "500", Cost: cost, TrackStock: boolP(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *fixture) stock(t *testing.T, productID uint64) decimal.Decimal {
	t.Helper()
	var q decimal.Decimal
	if err := f.conn.GetContext(context.Background(), &q,
		`SELECT COALESCE(SUM(qty),0) FROM stock_balances WHERE tenant_id=? AND branch_id=? AND product_id=?`,
		f.tenant, f.branch, productID); err != nil {
		t.Fatal(err)
	}
	return q
}

func TestCarcassBreakdownPostsStockAndYield(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	side := f.product(t, "Beef Side", "0")
	fillet := f.product(t, "Beef Fillet", "0")

	c, err := f.svc.Create(ctx, f.actor, f.branch, butchery.CarcassRequest{
		ProductID: side.PublicID, RefNo: "TAG-1", WeightKg: "100", Cost: "40000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != butchery.StatusOpen {
		t.Fatalf("status = %s", c.Status)
	}

	d, err := f.svc.Get(ctx, f.actor, c.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if d.CostPerKg != "400" {
		t.Fatalf("cost per kg = %v, want 400", d.CostPerKg)
	}

	// First cut: 30 kg of fillet at the carcass's per-kg cost basis.
	d, err = f.svc.AddBreakdown(ctx, f.actor, c.PublicID, butchery.BreakdownRequest{
		ProductID: fillet.PublicID, QtyKg: "30", ExpectedPct: "35",
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.YieldPct != "30" || d.UsedKg != "30" {
		t.Fatalf("yield = %+v", d)
	}
	if q := f.stock(t, fillet.ID); q.String() != "30" {
		t.Fatalf("fillet stock = %v, want 30", q)
	}
	if q := f.stock(t, side.ID); q.String() != "-30" {
		t.Fatalf("carcass stock = %v, want -30", q)
	}
	// The cut lands at the carcass's spread cost: 30 kg at 400/kg.
	var mv decimal.Decimal
	if err := f.conn.GetContext(ctx, &mv,
		`SELECT COALESCE(SUM(qty*unit_cost),0) FROM stock_movements
		 WHERE tenant_id=? AND product_id=? AND ref_type='butchery_breakdown' AND qty > 0`,
		f.tenant, fillet.ID); err != nil {
		t.Fatal(err)
	}
	if mv.String() != "12000" {
		t.Fatalf("cut cost basis = %v, want 12000", mv)
	}

	// 80 more kg would exceed the 100 kg carcass.
	if _, err := f.svc.AddBreakdown(ctx, f.actor, c.PublicID, butchery.BreakdownRequest{
		ProductID: fillet.PublicID, QtyKg: "80"}); !errors.Is(err, butchery.ErrOverBreakdown) {
		t.Fatalf("over breakdown: want ErrOverBreakdown, got %v", err)
	}
}

func TestCarcassCloseAndValidation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	side := f.product(t, "Goat Side", "0")
	leg := f.product(t, "Goat Leg", "0")

	c, err := f.svc.Create(ctx, f.actor, f.branch, butchery.CarcassRequest{
		ProductID: side.PublicID, WeightKg: "20", Cost: "8000",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Close-with-line lands the cut and closes the carcass.
	d, err := f.svc.AddBreakdown(ctx, f.actor, c.PublicID, butchery.BreakdownRequest{
		ProductID: leg.PublicID, QtyKg: "8", Close: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Carcass.Status != butchery.StatusClosed {
		t.Fatalf("status = %s", d.Carcass.Status)
	}
	if _, err := f.svc.AddBreakdown(ctx, f.actor, c.PublicID, butchery.BreakdownRequest{
		ProductID: leg.PublicID, QtyKg: "1"}); !errors.Is(err, butchery.ErrClosed) {
		t.Fatalf("closed: want ErrClosed, got %v", err)
	}

	// Validation: bad weight/cost/product all 422.
	if _, err := f.svc.Create(ctx, f.actor, f.branch, butchery.CarcassRequest{
		ProductID: side.PublicID, WeightKg: "0", Cost: "10",
	}); err == nil || !isValidation(err) {
		t.Fatalf("zero weight: want 422, got %v", err)
	}
	if _, err := f.svc.Create(ctx, f.actor, f.branch, butchery.CarcassRequest{
		ProductID: "nope", WeightKg: "5", Cost: "10",
	}); err == nil || !isValidation(err) {
		t.Fatalf("bad product: want 422, got %v", err)
	}

	// A non-stocked cut cannot take stock.
	svc2, err := f.cat.Create(ctx, f.tenant, catalog.ProductRequest{
		Name: "Trim Service", SKU: "TRIM", Price: "50", TrackStock: boolP(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := f.svc.Create(ctx, f.actor, f.branch, butchery.CarcassRequest{
		ProductID: side.PublicID, WeightKg: "10", Cost: "1000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AddBreakdown(ctx, f.actor, c2.PublicID, butchery.BreakdownRequest{
		ProductID: svc2.PublicID, QtyKg: "1"}); !errors.Is(err, butchery.ErrNotStocked) {
		t.Fatalf("non-stocked cut: want ErrNotStocked, got %v", err)
	}
}

func isValidation(err error) bool {
	var h *httpx.Error
	return errors.As(err, &h) && h.Status == 422
}

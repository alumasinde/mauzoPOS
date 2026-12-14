package notifications_test

import (
	"context"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/branches"
	"mauzo/internal/modules/notifications"
	_ "mauzo/internal/modules/registerall" // full permission registry
	"mauzo/internal/testutil"
)

func setup(t *testing.T) (*notifications.Service, *sqlx.DB, uint64, uint64, identity.Actor) {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn,
		"notification_dismissals",
		"supplier_invoices", "suppliers", "mpesa_transactions", "cash_shifts",
		"reorder_levels", "stock_balances", "stock_movements", "product_batches",
		"stock_locations", "product_variants", "products",
		"user_branches", "users", "role_permissions", "roles",
		"branches", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Bell Shop', 'bellshop', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var tenantID uint64
	if err := conn.GetContext(ctx, &tenantID, `SELECT id FROM tenants WHERE slug='bellshop'`); err != nil {
		t.Fatal(err)
	}
	branchSvc := branches.NewService(conn, branches.NewRepo(conn))
	b, err := branchSvc.Create(ctx, tenantID, branches.CreateRequest{Code: "MAIN", Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	branchID, err := branchSvc.BranchByPublicID(ctx, tenantID, b.PublicID)
	if err != nil {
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
		 VALUES (?, ?, ?, 'Boss', 'b@b.co', '', '', 'active')`,
		tenantID, roleID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var userID uint64
	if err := conn.GetContext(ctx, &userID,
		`SELECT id FROM users WHERE tenant_id=? AND name='Boss'`, tenantID); err != nil {
		t.Fatal(err)
	}
	actor := identity.Actor{
		Type: identity.ActorUser, TenantID: tenantID, ID: userID, Role: "owner",
		Access: identity.Access{
			Perms:       authz.AllOf(),
			AllBranches: true,
			Modules:     map[string]bool{"inventory": true, "mpesa": true, "shifts": true, "purchasing": true},
		},
	}
	return notifications.NewService(conn, notifications.NewRepo(conn)), conn, tenantID, branchID, actor
}

func TestFeedSourcesAndDismissal(t *testing.T) {
	svc, conn, tenantID, branchID, actor := setup(t)
	ctx := context.Background()

	// Low stock: reorder level above the on-hand qty.
	var productID uint64
	res, err := conn.ExecContext(ctx,
		`INSERT INTO products (tenant_id, public_id, sku, name, kind, sell_by, price, status, track_stock)
		 VALUES (?,?, 'LOWSKU', 'Low Water', 'standard', 'unit', '50', 'active', 1)`,
		tenantID, security.NewPublicID())
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	productID = uint64(pid)
	res, err = conn.ExecContext(ctx,
		`INSERT INTO stock_locations (tenant_id, branch_id, public_id, name, kind)
		 VALUES (?,?,?,'Store','storage')`, tenantID, branchID, security.NewPublicID())
	if err != nil {
		t.Fatal(err)
	}
	locID, _ := res.LastInsertId()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO stock_balances (tenant_id, branch_id, location_id, product_id, qty, avg_cost)
		 VALUES (?,?,?,?, '2', '10')`, tenantID, branchID, locID, productID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO reorder_levels (tenant_id, branch_id, product_id, variant_id, min_qty, target_qty)
		 VALUES (?,?,?,0,'5','20')`, tenantID, branchID, productID); err != nil {
		t.Fatal(err)
	}

	// An unallocated confirmed M-Pesa payment.
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO mpesa_transactions (tenant_id, public_id, branch_id, kind, status, trans_id, amount)
		 VALUES (?,?,?, 'c2b', 'success', ?, '250')`,
		tenantID, security.NewPublicID(), branchID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}

	// An overdue supplier invoice.
	res, err = conn.ExecContext(ctx,
		`INSERT INTO suppliers (tenant_id, public_id, name) VALUES (?,?, 'Late Ltd')`,
		tenantID, security.NewPublicID())
	if err != nil {
		t.Fatal(err)
	}
	supID, _ := res.LastInsertId()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO supplier_invoices (tenant_id, supplier_id, public_id, invoice_no, invoice_date, due_date, amount, created_by)
		 VALUES (?,?,?,'INV-9', ?, ?, '900', ?)`,
		tenantID, supID, security.NewPublicID(),
		time.Now().AddDate(0, 0, -20), time.Now().AddDate(0, 0, -5), actor.ID); err != nil {
		t.Fatal(err)
	}

	items, unread, err := svc.Feed(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || unread != 3 {
		t.Fatalf("feed = %d items, %d unread: %+v", len(items), unread, items)
	}
	kinds := map[string]bool{}
	for _, n := range items {
		kinds[n.Kind] = true
	}
	for _, want := range []string{"low_stock", "mpesa", "purchasing"} {
		if !kinds[want] {
			t.Fatalf("missing kind %s in %+v", want, items)
		}
	}

	// Dismiss one; unread drops and the item stays marked read.
	if err := svc.MarkRead(ctx, actor, []string{items[0].Key}); err != nil {
		t.Fatal(err)
	}
	items, unread, err = svc.Feed(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	if unread != 2 {
		t.Fatalf("after read: unread = %d", unread)
	}
	var anyRead bool
	for _, n := range items {
		if n.Read {
			anyRead = true
		}
	}
	if !anyRead {
		t.Fatal("no item marked read")
	}

	// A permission-less actor sees an empty feed.
	blind := identity.Actor{
		Type: identity.ActorUser, TenantID: tenantID, ID: 8, Role: "cashier",
		Access: identity.Access{Perms: authz.NewSet(), AllBranches: true},
	}
	items, unread, err = svc.Feed(ctx, blind)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 || unread != 0 {
		t.Fatalf("blind feed = %+v", items)
	}
}

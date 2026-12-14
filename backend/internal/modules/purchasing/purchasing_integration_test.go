package purchasing_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/branches"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/inventory"
	"mauzo/internal/modules/purchasing"
	"mauzo/internal/testutil"
)

type fixture struct {
	svc       *purchasing.Service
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
		"supplier_payments", "supplier_invoices", "supplier_return_items", "supplier_returns",
		"grn_items", "goods_received_notes", "purchase_order_items", "purchase_orders", "suppliers",
		"tenant_counters", "reorder_levels", "stock_balances", "stock_movements",
		"product_batches", "stock_locations", "product_images", "product_components",
		"product_barcodes", "product_variants", "products", "categories", "brands",
		"user_branches", "users", "role_permissions", "roles", "branches", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx, `DELETE FROM units WHERE tenant_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Purch Shop', 'purch', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var tenantID uint64
	if err := conn.GetContext(ctx, &tenantID, `SELECT id FROM tenants WHERE slug='purch'`); err != nil {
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
		 VALUES (?, ?, ?, 'Buyer', 'b@s.co', '', '', 'active')`,
		tenantID, roleID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var userID uint64
	if err := conn.GetContext(ctx, &userID,
		`SELECT id FROM users WHERE tenant_id=? AND name='Buyer'`, tenantID); err != nil {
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
	svc := purchasing.NewService(conn, purchasing.NewRepo(conn), purchasing.NewOrdersRepo(conn),
		invSvc, catSvc, branchSvc)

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

func (f *fixture) supplier(t *testing.T, name string) purchasing.Supplier {
	t.Helper()
	s, err := f.svc.CreateSupplier(context.Background(), f.actor, purchasing.SupplierInput{
		Name: name, Phone: "0700", PaymentTerms: "Net 14",
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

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

func boolP(b bool) *bool    { return &b }
func ptrS(s string) *string { return &s }

func TestSupplierLifecycleAndBalance(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sup := f.supplier(t, "Farm Fresh")

	inv, err := f.svc.CreateInvoice(ctx, f.actor, purchasing.InvoiceInput{
		SupplierID: sup.PublicID, InvoiceNo: "INV-001", InvoiceDate: "2026-12-01",
		DueDate: ptrS("2026-12-15"), Amount: "10000",
	})
	if err != nil {
		t.Fatalf("CreateInvoice: %v", err)
	}
	if inv.Status != purchasing.InvUnpaid {
		t.Fatalf("status = %s", inv.Status)
	}

	// Duplicate supplier invoice number is refused.
	if _, err := f.svc.CreateInvoice(ctx, f.actor, purchasing.InvoiceInput{
		SupplierID: sup.PublicID, InvoiceNo: "INV-001", InvoiceDate: "2026-12-02", Amount: "5",
	}); !errors.Is(err, purchasing.ErrDupInvoiceNo) {
		t.Fatalf("expected ErrDupInvoiceNo, got %v", err)
	}

	// Partial payment → status partial.
	p1, err := f.svc.RecordPayment(ctx, f.actor, purchasing.PaymentInput{
		SupplierID: sup.PublicID, InvoiceID: inv.PublicID, Method: "bank", Amount: "4000",
	})
	if err != nil {
		t.Fatalf("RecordPayment: %v", err)
	}
	inv2, err := f.svc.InvoiceByPublic(ctx, f.tenant, inv.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if inv2.Status != purchasing.InvPartial || inv2.Paid.String() != "4000" {
		t.Fatalf("invoice = %+v", inv2)
	}
	if p1.InvoiceID == nil {
		t.Fatal("payment not allocated to invoice")
	}

	// Overpay is refused.
	if _, err := f.svc.RecordPayment(ctx, f.actor, purchasing.PaymentInput{
		SupplierID: sup.PublicID, InvoiceID: inv.PublicID, Method: "bank", Amount: "7000",
	}); !errors.Is(err, purchasing.ErrOverpay) {
		t.Fatalf("expected ErrOverpay, got %v", err)
	}

	// Remaining balance → paid.
	if _, err := f.svc.RecordPayment(ctx, f.actor, purchasing.PaymentInput{
		SupplierID: sup.PublicID, InvoiceID: inv.PublicID, Method: "mpesa", Amount: "6000",
	}); err != nil {
		t.Fatalf("pay rest: %v", err)
	}
	inv3, err := f.svc.InvoiceByPublic(ctx, f.tenant, inv.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if inv3.Status != purchasing.InvPaid || inv3.Paid.String() != "10000" {
		t.Fatalf("invoice = %+v", inv3)
	}

	// Paying a settled invoice is refused.
	if _, err := f.svc.RecordPayment(ctx, f.actor, purchasing.PaymentInput{
		SupplierID: sup.PublicID, InvoiceID: inv.PublicID, Method: "cash", Amount: "1",
	}); !errors.Is(err, purchasing.ErrInvoicePaid) {
		t.Fatalf("expected ErrInvoicePaid, got %v", err)
	}

	// On-account payment reduces the supplier balance.
	if _, err := f.svc.RecordPayment(ctx, f.actor, purchasing.PaymentInput{
		SupplierID: sup.PublicID, Method: "cash", Amount: "500",
	}); err != nil {
		t.Fatalf("on-account payment: %v", err)
	}
	got, err := f.svc.SupplierByPublic(ctx, f.tenant, sup.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	// invoiced 10000 - paid 10500 = -500 (in credit).
	if got.Balance.String() != "-500" || got.Invoiced.String() != "10000" || got.Paid.String() != "10500" {
		t.Fatalf("balance = %+v", got)
	}
}

func TestOrderApproveReceiveLifecycle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sup := f.supplier(t, "Wholesale Co")
	p := f.product(t, "Sugar 1kg", "120")

	o, err := f.svc.CreateOrder(ctx, f.actor, purchasing.OrderInput{
		SupplierID: sup.PublicID, BranchID: f.branchPub,
		Items: []purchasing.OrderItemInput{
			{ProductID: p.PublicID, Qty: "10", UnitCost: ptrS("100")},
		},
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if o.Status != purchasing.PODraft || o.OrderNo == 0 || o.Total.String() != "1000" {
		t.Fatalf("order = %+v", o)
	}

	// Receiving a draft is refused.
	if _, err := f.svc.Receive(ctx, f.actor, o.PublicID, purchasing.ReceiveInput{
		Items: []purchasing.ReceiveItemInput{{ProductID: p.PublicID, Qty: "1"}},
	}); !errors.Is(err, purchasing.ErrNotReceivable) {
		t.Fatalf("expected ErrNotReceivable, got %v", err)
	}

	o, err = f.svc.ApproveOrder(ctx, f.actor, o.PublicID)
	if err != nil {
		t.Fatalf("ApproveOrder: %v", err)
	}
	if o.Status != purchasing.POApproved || o.ApprovedAt == nil {
		t.Fatalf("order = %+v", o)
	}

	// Over-receive is refused.
	if _, err := f.svc.Receive(ctx, f.actor, o.PublicID, purchasing.ReceiveInput{
		Items: []purchasing.ReceiveItemInput{{ProductID: p.PublicID, Qty: "11"}},
	}); !errors.Is(err, purchasing.ErrOverReceive) {
		t.Fatalf("expected ErrOverReceive, got %v", err)
	}

	// Partial receipt → partially_received, stock in at WAC.
	g, err := f.svc.Receive(ctx, f.actor, o.PublicID, purchasing.ReceiveInput{
		Items: []purchasing.ReceiveItemInput{{ProductID: p.PublicID, Qty: "4", UnitCost: ptrS("100")}},
	})
	if err != nil {
		t.Fatalf("Receive 4: %v", err)
	}
	if g.GRNNo == 0 || len(g.Items) != 1 {
		t.Fatalf("grn = %+v", g)
	}
	o, _ = f.svc.OrderByPublic(ctx, f.actor, o.PublicID)
	if o.Status != purchasing.POPartial || o.Items[0].ReceivedQty.String() != "4" {
		t.Fatalf("order = %+v", o)
	}
	var qty string
	if err := f.conn.GetContext(ctx, &qty,
		`SELECT COALESCE(SUM(qty),0) FROM stock_balances WHERE tenant_id=? AND branch_id=?`, f.tenant, f.branch); err != nil {
		t.Fatal(err)
	}
	if qty != "4.0000" {
		t.Fatalf("stock qty = %s", qty)
	}

	// Receiving is blocked once lines are done → fully received.
	g2, err := f.svc.Receive(ctx, f.actor, o.PublicID, purchasing.ReceiveInput{
		Items: []purchasing.ReceiveItemInput{{ProductID: p.PublicID, Qty: "6"}},
	})
	if err != nil {
		t.Fatalf("Receive 6: %v", err)
	}
	_ = g2
	o, _ = f.svc.OrderByPublic(ctx, f.actor, o.PublicID)
	if o.Status != purchasing.POReceived || o.Items[0].ReceivedQty.String() != "10" {
		t.Fatalf("order = %+v", o)
	}
	if _, err := f.svc.Receive(ctx, f.actor, o.PublicID, purchasing.ReceiveInput{
		Items: []purchasing.ReceiveItemInput{{ProductID: p.PublicID, Qty: "1"}},
	}); !errors.Is(err, purchasing.ErrNotReceivable) {
		t.Fatalf("expected ErrNotReceivable after full receipt, got %v", err)
	}

	// A received order cannot be cancelled.
	if _, err := f.svc.CancelOrder(ctx, f.actor, o.PublicID, "late"); !errors.Is(err, purchasing.ErrNotCancellable) {
		t.Fatalf("expected ErrNotCancellable, got %v", err)
	}
}

func TestOrderCancelAndEditDraft(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sup := f.supplier(t, "Bakery Ltd")
	p := f.product(t, "Flour 2kg", "180")

	o, err := f.svc.CreateOrder(ctx, f.actor, purchasing.OrderInput{
		SupplierID: sup.PublicID, BranchID: f.branchPub,
		Items: []purchasing.OrderItemInput{{ProductID: p.PublicID, Qty: "5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Draft edit replaces the lines.
	o, err = f.svc.UpdateOrder(ctx, f.actor, o.PublicID, purchasing.OrderInput{
		SupplierID: sup.PublicID, BranchID: f.branchPub,
		Items: []purchasing.OrderItemInput{
			{ProductID: p.PublicID, Qty: "8", UnitCost: ptrS("170")},
		},
	})
	if err != nil {
		t.Fatalf("UpdateOrder: %v", err)
	}
	if len(o.Items) != 1 || o.Items[0].Qty.String() != "8" || o.Total.String() != "1360" {
		t.Fatalf("order = %+v", o)
	}
	o, err = f.svc.CancelOrder(ctx, f.actor, o.PublicID, "changed mind")
	if err != nil {
		t.Fatalf("CancelOrder: %v", err)
	}
	if o.Status != purchasing.POCancelled || o.CancelReason != "changed mind" {
		t.Fatalf("order = %+v", o)
	}
}

func TestSupplierReturnPostsStockAndCredit(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sup := f.supplier(t, "Distro")
	p := f.product(t, "Oil 5L", "800")

	o, err := f.svc.CreateOrder(ctx, f.actor, purchasing.OrderInput{
		SupplierID: sup.PublicID, BranchID: f.branchPub,
		Items: []purchasing.OrderItemInput{{ProductID: p.PublicID, Qty: "10", UnitCost: ptrS("800")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ApproveOrder(ctx, f.actor, o.PublicID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Receive(ctx, f.actor, o.PublicID, purchasing.ReceiveInput{
		Items: []purchasing.ReceiveItemInput{{ProductID: p.PublicID, Qty: "10"}},
	}); err != nil {
		t.Fatal(err)
	}

	ret, err := f.svc.CreateReturn(ctx, f.actor, purchasing.ReturnInput{
		SupplierID: sup.PublicID, BranchID: f.branchPub, Reason: "damaged",
		Items: []purchasing.ReturnItemInput{{ProductID: p.PublicID, Qty: "3"}},
	})
	if err != nil {
		t.Fatalf("CreateReturn: %v", err)
	}
	if ret.Total.String() != "2400" {
		t.Fatalf("return = %+v", ret)
	}
	var qty string
	if err := f.conn.GetContext(ctx, &qty,
		`SELECT COALESCE(SUM(qty),0) FROM stock_balances WHERE tenant_id=? AND branch_id=?`, f.tenant, f.branch); err != nil {
		t.Fatal(err)
	}
	if qty != "7.0000" {
		t.Fatalf("stock qty = %s", qty)
	}
	var movKind string
	if err := f.conn.GetContext(ctx, &movKind,
		`SELECT kind FROM stock_movements WHERE tenant_id=? ORDER BY id DESC LIMIT 1`, f.tenant); err != nil {
		t.Fatal(err)
	}
	if movKind != "supplier_return" {
		t.Fatalf("movement kind = %s", movKind)
	}
}

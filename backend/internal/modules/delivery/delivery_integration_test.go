package delivery_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/customers"
	"mauzo/internal/modules/delivery"
	"mauzo/internal/testutil"
)

func isHTTP(err error, status int) bool {
	var e *httpx.Error
	return errors.As(err, &e) && e.Status == status
}

type fixture struct {
	svc     *delivery.Service
	custSvc *customers.Service
	conn    *sqlx.DB
	tenant  uint64
	branch  uint64
	actor   identity.Actor
}

func setup(t *testing.T) *fixture {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn,
		"delivery_orders", "sale_payments", "sale_items", "sales", "customers", "tenant_counters",
		"user_branches", "users", "role_permissions", "roles", "branches", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Deli Shop', 'deli', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var tenantID uint64
	if err := conn.GetContext(ctx, &tenantID, `SELECT id FROM tenants WHERE slug='deli'`); err != nil {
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
		 VALUES (?, ?, ?, 'Dispatcher', 'd@d.co', '', '', 'active')`,
		tenantID, roleID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var userID uint64
	if err := conn.GetContext(ctx, &userID,
		`SELECT id FROM users WHERE tenant_id=? AND name='Dispatcher'`, tenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO branches (tenant_id, public_id, code, name) VALUES (?, ?, 'MAIN', 'Main')`,
		tenantID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var branchID uint64
	if err := conn.GetContext(ctx, &branchID,
		`SELECT id FROM branches WHERE tenant_id=? AND code='MAIN'`, tenantID); err != nil {
		t.Fatal(err)
	}
	custRepo := customers.NewRepo(conn)
	return &fixture{
		svc:     delivery.NewService(conn, delivery.NewRepo(conn), custRepo),
		custSvc: customers.NewService(custRepo), conn: conn,
		tenant: tenantID, branch: branchID,
		actor: identity.Actor{
			Type: identity.ActorUser, TenantID: tenantID, ID: userID, Role: "owner",
			Access: identity.Access{Perms: authz.AllOf(), AllBranches: true},
		},
	}
}

func strP(s string) *string { return &s }

func TestDeliveryLifecycle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	c, err := f.custSvc.Create(ctx, f.tenant, customers.Request{Name: "Home Customer", Phone: "0722"})
	if err != nil {
		t.Fatal(err)
	}
	o, err := f.svc.Create(ctx, f.actor, f.branch, delivery.Request{
		CustomerID: c.PublicID, Address: "12 River Rd", Phone: "0722",
		RiderName: "Kamau", Fee: "150",
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != delivery.StatusPending || o.CustomerID == nil || o.Fee.String() != "150" {
		t.Fatalf("order = %+v", o)
	}

	// pending -> delivered is not a legal jump.
	if _, err := f.svc.Update(ctx, f.actor, o.PublicID, delivery.UpdateRequest{
		Status: strP(delivery.StatusDelivered)}); !errors.Is(err, delivery.ErrBadTransition) {
		t.Fatalf("pending->delivered: want bad transition, got %v", err)
	}
	o, err = f.svc.Update(ctx, f.actor, o.PublicID, delivery.UpdateRequest{
		Status: strP(delivery.StatusDispatched)})
	if err != nil || o.DispatchedAt == nil {
		t.Fatalf("dispatch: %+v, err %v", o, err)
	}
	// A status-only PATCH must not wipe the rider/phone captured at create.
	if o.RiderName != "Kamau" || o.Phone != "0722" {
		t.Fatalf("status PATCH wiped fields: %+v", o)
	}
	// dispatched -> pending is also illegal.
	if _, err := f.svc.Update(ctx, f.actor, o.PublicID, delivery.UpdateRequest{
		Status: strP(delivery.StatusPending)}); !errors.Is(err, delivery.ErrBadTransition) {
		t.Fatalf("dispatched->pending: want bad transition, got %v", err)
	}
	o, err = f.svc.Update(ctx, f.actor, o.PublicID, delivery.UpdateRequest{
		Status: strP(delivery.StatusDelivered)})
	if err != nil || o.DeliveredAt == nil {
		t.Fatalf("deliver: %+v, err %v", o, err)
	}
	// A delivered order is terminal.
	if _, err := f.svc.Update(ctx, f.actor, o.PublicID, delivery.UpdateRequest{
		Status: strP(delivery.StatusCancelled)}); !errors.Is(err, delivery.ErrBadTransition) {
		t.Fatalf("delivered->cancelled: want bad transition, got %v", err)
	}

	list, err := f.svc.List(ctx, f.tenant, delivery.StatusDelivered, nil)
	if err != nil || len(list) != 1 {
		t.Fatalf("list delivered = %+v, err %v", list, err)
	}
}

func TestDeliveryValidationAndBranchScope(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	if _, err := f.svc.Create(ctx, f.actor, f.branch, delivery.Request{Address: " "}); !isHTTP(err, 422) {
		t.Fatalf("missing address: want 422, got %v", err)
	}
	if _, err := f.svc.Create(ctx, f.actor, f.branch, delivery.Request{
		Address: "X", CustomerID: "nope"}); !isHTTP(err, 422) {
		t.Fatalf("bad customer: want 422, got %v", err)
	}

	o, err := f.svc.Create(ctx, f.actor, f.branch, delivery.Request{Address: "12 River Rd"})
	if err != nil {
		t.Fatal(err)
	}
	// An actor scoped to no branch cannot see or touch the order.
	scoped := f.actor
	scoped.Access.AllBranches = false
	scoped.Access.Branches = []uint64{999999}
	if _, err := f.svc.Get(ctx, scoped, o.PublicID); !errors.Is(err, delivery.ErrBranchForbidden) {
		t.Fatalf("scoped get: want 403, got %v", err)
	}
	if _, err := f.svc.Update(ctx, scoped, o.PublicID, delivery.UpdateRequest{
		Status: strP(delivery.StatusDispatched)}); !errors.Is(err, delivery.ErrBranchForbidden) {
		t.Fatalf("scoped update: want 403, got %v", err)
	}
	// And the list filters to the actor's branches.
	list, err := f.svc.List(ctx, f.tenant, "", scoped.Access.Branches)
	if err != nil || len(list) != 0 {
		t.Fatalf("scoped list = %+v", list)
	}
}

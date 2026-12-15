package loyalty_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/customers"
	"mauzo/internal/modules/loyalty"
	"mauzo/internal/testutil"
)

// stubGate lets each test flip module state + config without the registry.
type stubGate struct {
	on  bool
	cfg string
}

func (g stubGate) Enabled(context.Context, uint64, string) (bool, error) { return g.on, nil }
func (g stubGate) Config(context.Context, uint64, string) (json.RawMessage, error) {
	if g.cfg == "" {
		return nil, nil
	}
	return json.RawMessage(g.cfg), nil
}

func isHTTP(err error, status int) bool {
	var e *httpx.Error
	return errors.As(err, &e) && e.Status == status
}

type fixture struct {
	conn     *sqlx.DB
	custSvc  *customers.Service
	custRepo *customers.Repo
	tenant   uint64
	branch   uint64
	receipt  uint64
	actor    identity.Actor
}

func setup(t *testing.T) *fixture {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn,
		"loyalty_txns", "sale_payments", "sale_items", "sales", "customers", "tenant_counters",
		"user_branches", "users", "role_permissions", "roles", "branches", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Loyal Shop', 'loyal', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var tenantID uint64
	if err := conn.GetContext(ctx, &tenantID, `SELECT id FROM tenants WHERE slug='loyal'`); err != nil {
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
		 VALUES (?, ?, ?, 'Teller', 't@l.co', '', '', 'active')`,
		tenantID, roleID, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var userID uint64
	if err := conn.GetContext(ctx, &userID,
		`SELECT id FROM users WHERE tenant_id=? AND name='Teller'`, tenantID); err != nil {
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
		conn: conn, custSvc: customers.NewService(custRepo), custRepo: custRepo,
		tenant: tenantID, branch: branchID,
		actor: identity.Actor{
			Type: identity.ActorUser, TenantID: tenantID, ID: userID, Role: "owner",
			Access: identity.Access{Perms: authz.AllOf(), AllBranches: true},
		},
	}
}

func (f *fixture) customer(t *testing.T) customers.Customer {
	t.Helper()
	c, err := f.custSvc.Create(context.Background(), f.tenant, customers.Request{Name: "Member"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fixture) saleID(t *testing.T) uint64 {
	t.Helper()
	f.receipt++
	res, err := f.conn.ExecContext(context.Background(),
		`INSERT INTO sales (tenant_id, branch_id, public_id, receipt_no, total, paid, sold_at)
		 VALUES (?, ?, ?, ?, 300, 300, NOW(3))`, f.tenant, f.branch, security.NewPublicID(), f.receipt)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return uint64(id)
}

func (f *fixture) svc(g stubGate) *loyalty.Service {
	return loyalty.NewService(f.conn, loyalty.NewRepo(f.conn), g, f.custRepo)
}

func (f *fixture) balance(t *testing.T, customerID uint64) decimal.Decimal {
	t.Helper()
	var b decimal.Decimal
	if err := f.conn.GetContext(context.Background(), &b,
		`SELECT COALESCE(SUM(points),0) FROM loyalty_txns WHERE tenant_id=? AND customer_id=?`,
		f.tenant, customerID); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAdjustAndBalance(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	svc := f.svc(stubGate{on: true})
	c := f.customer(t)

	if _, err := svc.Adjust(ctx, f.actor, c.PublicID, "100", "welcome"); err != nil {
		t.Fatal(err)
	}
	if b := f.balance(t, c.ID); b.String() != "100" {
		t.Fatalf("balance = %v", b)
	}
	if _, err := svc.Adjust(ctx, f.actor, c.PublicID, "-150", "too much"); !errors.Is(err, loyalty.ErrInsufficient) {
		t.Fatalf("overdraw: want insufficient, got %v", err)
	}
	if _, err := svc.Adjust(ctx, f.actor, c.PublicID, "-30", "correction"); err != nil {
		t.Fatal(err)
	}
	if b := f.balance(t, c.ID); b.String() != "70" {
		t.Fatalf("balance = %v", b)
	}

	bal, err := svc.BalanceOf(ctx, f.tenant, c.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if bal.Points != "70" || len(bal.Recent) != 2 {
		t.Fatalf("balance = %+v", bal)
	}
}

func TestValidateRedeem(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c := f.customer(t)

	off := f.svc(stubGate{on: false})
	if err := off.ValidateRedeem(ctx, f.tenant, c.ID, decimal.NewFromInt(10)); !errors.Is(err, loyalty.ErrDisabled) {
		t.Fatalf("disabled: want ErrDisabled, got %v", err)
	}

	on := f.svc(stubGate{on: true, cfg: `{"points_per_100_kes":"1","point_value_kes":"1"}`})
	if _, err := on.Adjust(ctx, f.actor, c.PublicID, "70", "seed"); err != nil {
		t.Fatal(err)
	}
	if err := on.ValidateRedeem(ctx, f.tenant, c.ID, decimal.NewFromInt(80)); !errors.Is(err, loyalty.ErrInsufficient) {
		t.Fatalf("80 > 70: want insufficient, got %v", err)
	}
	if err := on.ValidateRedeem(ctx, f.tenant, c.ID, decimal.NewFromInt(50)); err != nil {
		t.Fatalf("50 <= 70: %v", err)
	}
}

func TestPostSaleTxEarnAndRedeem(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	svc := f.svc(stubGate{on: true, cfg: `{"points_per_100_kes":"2","point_value_kes":"1"}`})
	c := f.customer(t)
	if _, err := svc.Adjust(ctx, f.actor, c.PublicID, "100", "seed"); err != nil {
		t.Fatal(err)
	}
	saleID := f.saleID(t)

	err := db.WithTx(ctx, f.conn, func(tx *sqlx.Tx) error {
		return svc.PostSaleTx(ctx, tx, f.tenant, saleID, c.ID,
			decimal.NewFromInt(20), decimal.NewFromInt(250), &f.actor.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	// Redeem -20, earn 250/100*2 = 5 -> 100 - 20 + 5 = 85.
	if b := f.balance(t, c.ID); b.String() != "85" {
		t.Fatalf("balance = %v, want 85", b)
	}
	var kinds []string
	if err := f.conn.SelectContext(ctx, &kinds,
		`SELECT kind FROM loyalty_txns WHERE tenant_id=? AND sale_id=? ORDER BY id`, f.tenant, saleID); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 2 || kinds[0] != "redeem" || kinds[1] != "earn" {
		t.Fatalf("txn kinds = %v", kinds)
	}

	// A redeem above the balance rolls the whole transaction back.
	err = db.WithTx(ctx, f.conn, func(tx *sqlx.Tx) error {
		return svc.PostSaleTx(ctx, tx, f.tenant, f.saleID(t), c.ID,
			decimal.NewFromInt(200), decimal.Zero, nil)
	})
	if !errors.Is(err, loyalty.ErrInsufficient) {
		t.Fatalf("overspend: want insufficient, got %v", err)
	}
	if b := f.balance(t, c.ID); b.String() != "85" {
		t.Fatalf("balance after failed redeem = %v, want 85", b)
	}
}

func TestBalanceNotFound(t *testing.T) {
	f := setup(t)
	svc := f.svc(stubGate{on: true})
	if _, err := svc.BalanceOf(context.Background(), f.tenant, "nope"); !isHTTP(err, 404) {
		t.Fatalf("want 404, got %v", err)
	}
}

package credit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/authz"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/credit"
	"mauzo/internal/modules/customers"
	"mauzo/internal/testutil"
)

func isHTTP(err error, status int) bool {
	var e *httpx.Error
	return errors.As(err, &e) && e.Status == status
}

type fixture struct {
	svc      *credit.Service
	custSvc  *customers.Service
	custRepo *customers.Repo
	conn     *sqlx.DB
	tenant   uint64
	branch   uint64
	actor    identity.Actor
}

func setup(t *testing.T) *fixture {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn,
		"credit_payments", "sale_payments", "sale_items", "sales",
		"customers", "tenant_counters",
		"user_branches", "users", "role_permissions", "roles", "branches", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Credit Shop', 'credit', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var tenantID uint64
	if err := conn.GetContext(ctx, &tenantID, `SELECT id FROM tenants WHERE slug='credit'`); err != nil {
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
		 VALUES (?, ?, ?, 'Teller', 't@c.co', '', '', 'active')`,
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
		svc:     credit.NewService(conn, credit.NewRepo(conn), custRepo),
		custSvc: customers.NewService(custRepo), custRepo: custRepo, conn: conn,
		tenant: tenantID, branch: branchID,
		actor: identity.Actor{
			Type: identity.ActorUser, TenantID: tenantID, ID: userID, Role: "owner",
			Access: identity.Access{Perms: authz.AllOf(), AllBranches: true},
		},
	}
}

func (f *fixture) customer(t *testing.T, limit string) customers.Customer {
	t.Helper()
	req := customers.Request{Name: "Jane Customer", Phone: "0711"}
	if limit != "" {
		req.CreditLimit = &limit
	}
	c, err := f.custSvc.Create(context.Background(), f.tenant, req)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// charge inserts a completed sale paid on credit - the charge side of a
// statement - and returns the sale id.
func (f *fixture) charge(t *testing.T, customerID uint64, amount string) {
	t.Helper()
	res, err := f.conn.ExecContext(context.Background(),
		`INSERT INTO sales (tenant_id, branch_id, public_id, receipt_no, total, paid, sold_at, customer_id)
		 VALUES (?, ?, ?, 1, ?, ?, NOW(3), ?)`,
		f.tenant, f.branch, security.NewPublicID(), amount, amount, customerID)
	if err != nil {
		t.Fatal(err)
	}
	saleID, _ := res.LastInsertId()
	if _, err := f.conn.ExecContext(context.Background(),
		`INSERT INTO sale_payments (tenant_id, sale_id, method, amount) VALUES (?, ?, 'credit', ?)`,
		f.tenant, saleID, amount); err != nil {
		t.Fatal(err)
	}
}

func TestRepaymentReducesOutstanding(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c := f.customer(t, "1000")
	f.charge(t, c.ID, "500")

	out, err := f.custRepo.OutstandingCredit(ctx, f.tenant, c.ID)
	if err != nil || out.String() != "500" {
		t.Fatalf("outstanding = %v, err %v", out, err)
	}

	p, balance, err := f.svc.RecordPayment(ctx, f.actor, credit.PayRequest{
		CustomerID: c.PublicID, Amount: "200", Method: "cash", Reference: "R1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if balance.String() != "300" {
		t.Fatalf("balance after = %v, want 300", balance)
	}
	if p.Method != "cash" || p.Amount.String() != "200" {
		t.Fatalf("payment = %+v", p)
	}

	st, err := f.svc.GetStatement(ctx, f.tenant, c.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Outstanding != "300.00" {
		t.Fatalf("statement outstanding = %v", st.Outstanding)
	}
	if len(st.Entries) != 2 || st.Entries[0].Kind != "charge" || st.Entries[1].Kind != "repayment" {
		t.Fatalf("entries = %+v", st.Entries)
	}
	if st.Entries[0].Amount.String() != "500" || st.Entries[1].Amount.String() != "-200" {
		t.Fatalf("entry amounts = %+v", st.Entries)
	}

	recent, err := f.svc.Recent(ctx, f.tenant)
	if err != nil || len(recent) != 1 {
		t.Fatalf("recent = %+v, err %v", recent, err)
	}
	if recent[0].CustomerName != "Jane Customer" || recent[0].CustomerPublic != c.PublicID {
		t.Fatalf("recent row not hydrated: %+v", recent[0])
	}
}

func TestRepaymentValidation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c := f.customer(t, "")

	if _, _, err := f.svc.RecordPayment(ctx, f.actor, credit.PayRequest{
		CustomerID: c.PublicID, Amount: "100", Method: "loyalty",
	}); err == nil || !isHTTP(err, 422) {
		t.Fatalf("bad method: want 422, got %v", err)
	}
	if _, _, err := f.svc.RecordPayment(ctx, f.actor, credit.PayRequest{
		CustomerID: c.PublicID, Amount: "0", Method: "cash",
	}); err == nil || !isHTTP(err, 422) {
		t.Fatalf("zero amount: want 422, got %v", err)
	}
	if _, _, err := f.svc.RecordPayment(ctx, f.actor, credit.PayRequest{
		CustomerID: "nope", Amount: "10", Method: "cash",
	}); err == nil || !isHTTP(err, 404) {
		t.Fatalf("unknown customer: want 404, got %v", err)
	}
	// A repayment beyond the balance is allowed - it banks credit.
	f.charge(t, c.ID, "100")
	_, bal, err := f.svc.RecordPayment(ctx, f.actor, credit.PayRequest{
		CustomerID: c.PublicID, Amount: "150", Method: "mpesa",
	})
	if err != nil || bal.String() != "-50" {
		t.Fatalf("overpay: bal = %v, err %v", bal, err)
	}
}

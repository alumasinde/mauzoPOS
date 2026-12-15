package liquor_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/security"
	"mauzo/internal/modules/liquor"
	"mauzo/internal/modules/sales"
	"mauzo/internal/testutil"
)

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

func setup(t *testing.T) (*sqlx.DB, uint64) {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn, "products", "categories", "tenants")
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO tenants (public_id, name, slug, status) VALUES (?, 'Liquor Shop', 'liq', 'active')`,
		security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var tenantID uint64
	if err := conn.GetContext(ctx, &tenantID, `SELECT id FROM tenants WHERE slug='liq'`); err != nil {
		t.Fatal(err)
	}
	return conn, tenantID
}

func intP(v int) *int { return &v }

func TestCheckRequiresAttestation(t *testing.T) {
	conn, tenant := setup(t)
	ctx := context.Background()
	svc := liquor.NewService(conn, stubGate{on: true})

	in := sales.AgeCheckInput{TenantID: tenant, SoldAt: time.Now(),
		Items: []sales.AgeItem{{ProductID: 1, MinAge: intP(18)}}}

	if err := svc.Check(ctx, in); !errors.Is(err, liquor.ErrAgeVerification) {
		t.Fatalf("unverified: want ErrAgeVerification, got %v", err)
	}
	in.Verified = true
	if err := svc.Check(ctx, in); err != nil {
		t.Fatalf("verified: %v", err)
	}
	// No restricted lines -> nothing to verify.
	if err := svc.Check(ctx, sales.AgeCheckInput{TenantID: tenant, SoldAt: time.Now(),
		Items: []sales.AgeItem{{ProductID: 2}}}); err != nil {
		t.Fatalf("unrestricted: %v", err)
	}
	// Module off -> never blocks.
	off := liquor.NewService(conn, stubGate{on: false})
	in.Verified = false
	if err := off.Check(ctx, in); err != nil {
		t.Fatalf("disabled module: %v", err)
	}
}

func TestCategoryMinAgeApplies(t *testing.T) {
	conn, tenant := setup(t)
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO categories (tenant_id, public_id, name, min_age) VALUES (?, ?, 'Spirits', 18)`,
		tenant, security.NewPublicID()); err != nil {
		t.Fatal(err)
	}
	var catID uint64
	if err := conn.GetContext(ctx, &catID,
		`SELECT id FROM categories WHERE tenant_id=? AND name='Spirits'`, tenant); err != nil {
		t.Fatal(err)
	}
	svc := liquor.NewService(conn, stubGate{on: true})

	// A product without its own min_age inherits the category's.
	in := sales.AgeCheckInput{TenantID: tenant, SoldAt: time.Now(),
		Items: []sales.AgeItem{{ProductID: 1, CategoryID: catID}}}
	if err := svc.Check(ctx, in); !errors.Is(err, liquor.ErrAgeVerification) {
		t.Fatalf("category gate: want ErrAgeVerification, got %v", err)
	}
	// A product-level min_age overrides the category (here: none).
	in.Items = []sales.AgeItem{{ProductID: 1, CategoryID: catID, MinAge: intP(0)}}
	if err := svc.Check(ctx, in); err != nil {
		t.Fatalf("product 0 overrides category: %v", err)
	}
}

func TestLicenceHours(t *testing.T) {
	conn, tenant := setup(t)
	ctx := context.Background()
	svc := liquor.NewService(conn, stubGate{on: true,
		cfg: `{"licence_open":"10:00","licence_close":"22:00"}`})

	restricted := func(soldAt time.Time) sales.AgeCheckInput {
		return sales.AgeCheckInput{TenantID: tenant, SoldAt: soldAt, Verified: true,
			Items: []sales.AgeItem{{ProductID: 1, MinAge: intP(18)}}}
	}
	// Build EAT times: 12:00 EAT = 09:00 UTC.
	noon := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	if err := svc.Check(ctx, restricted(noon)); err != nil {
		t.Fatalf("inside hours: %v", err)
	}
	// 05:00 EAT = 02:00 UTC - before the 10:00 open.
	early := time.Date(2026, 1, 5, 2, 0, 0, 0, time.UTC)
	if err := svc.Check(ctx, restricted(early)); !errors.Is(err, liquor.ErrLicenceHours) {
		t.Fatalf("outside hours: want ErrLicenceHours, got %v", err)
	}

	// Overnight window (17:00-02:00) wraps midnight.
	night := liquor.NewService(conn, stubGate{on: true,
		cfg: `{"licence_open":"17:00","licence_close":"02:00"}`})
	// 20:00 EAT = 17:00 UTC - inside.
	if err := night.Check(ctx, restricted(time.Date(2026, 1, 5, 17, 0, 0, 0, time.UTC))); err != nil {
		t.Fatalf("20:00 EAT inside 17-02: %v", err)
	}
	// 01:00 EAT = 22:00 UTC prev day - inside (past midnight).
	if err := night.Check(ctx, restricted(time.Date(2026, 1, 5, 22, 0, 0, 0, time.UTC))); err != nil {
		t.Fatalf("01:00 EAT inside 17-02: %v", err)
	}
	// 12:00 EAT = 09:00 UTC - outside.
	if err := night.Check(ctx, restricted(noon)); !errors.Is(err, liquor.ErrLicenceHours) {
		t.Fatalf("noon outside 17-02: want ErrLicenceHours, got %v", err)
	}
}

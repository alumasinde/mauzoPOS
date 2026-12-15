package tax_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"mauzo/internal/modules/tax"
	"mauzo/internal/testutil"
)

func TestEffectiveDatedRates(t *testing.T) {
	conn := testutil.DB(t)
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx, `DELETE FROM tax_rates WHERE effective_from > '2021-01-01'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = conn.ExecContext(ctx, `DELETE FROM tax_rates WHERE effective_from > '2021-01-01'`) })
	svc := tax.NewService(conn)

	now := time.Now()
	r, err := svc.RateAt(ctx, "B", now)
	if err != nil || !r.Equal(decimal.NewFromInt(16)) {
		t.Fatalf("B now = %s %v", r, err)
	}
	// Before the first row the earliest rate applies.
	if r, _ := svc.RateAt(ctx, "B", time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)); !r.Equal(decimal.NewFromInt(16)) {
		t.Fatalf("B 2019 = %s", r)
	}

	// A change next week: today still 16, from then on 14.
	next := now.AddDate(0, 0, 7)
	added, err := svc.Add(ctx, tax.AddInput{Code: "b", Rate: "14", EffectiveFrom: next.Format("2006-01-02"), Note: "test"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := svc.RateAt(ctx, "B", now); !r.Equal(decimal.NewFromInt(16)) {
		t.Fatalf("today after future change = %s", r)
	}
	if r, _ := svc.RateAt(ctx, "B", next.Add(2*time.Hour)); !r.Equal(decimal.NewFromInt(14)) {
		t.Fatalf("next week = %s", r)
	}
	// Past dates and VAT on exempt are refused; duplicates conflict.
	if _, err := svc.Add(ctx, tax.AddInput{Code: "B", Rate: "15", EffectiveFrom: "2020-01-01"}, 1); !errors.Is(err, tax.ErrPastDate) {
		t.Fatalf("past: %v", err)
	}
	if _, err := svc.Add(ctx, tax.AddInput{Code: "A", Rate: "5", EffectiveFrom: next.Format("2006-01-02")}, 1); err == nil {
		t.Fatal("VAT on exempt accepted")
	}
	if _, err := svc.Add(ctx, tax.AddInput{Code: "B", Rate: "14", EffectiveFrom: next.Format("2006-01-02")}, 1); err == nil {
		t.Fatal("duplicate accepted")
	}
	types, err := svc.Types(ctx)
	if err != nil || len(types) != 5 || types[1].Code != "B" || len(types[1].History) < 2 {
		t.Fatalf("types %+v %v", types, err)
	}
	// A future change can be withdrawn; one in force cannot.
	if err := svc.Remove(ctx, added.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ := svc.RateAt(ctx, "B", next.Add(2*time.Hour)); !r.Equal(decimal.NewFromInt(16)) {
		t.Fatalf("after removal = %s", r)
	}
	if err := svc.Remove(ctx, types[1].History[len(types[1].History)-1].ID); !errors.Is(err, tax.ErrNotFuture) {
		t.Fatalf("remove in-force: %v", err)
	}
}

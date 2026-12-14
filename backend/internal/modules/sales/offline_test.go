package sales

import (
	"testing"

	"github.com/shopspring/decimal"

	"mauzo/internal/modules/catalog"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestApplyTillPricing(t *testing.T) {
	mk := func() []line {
		return []line{
			{name: "Milk", qty: d("2"), unit: d("60"), discount: d("5"), promo: "server promo"},
			{name: "Bread", qty: d("1"), unit: d("65")},
		}
	}
	lines := mk()
	if !applyTillPricing([]TillLine{{UnitPrice: "55", Discount: "0"}, {UnitPrice: "65", Promotion: "Bake day"}}, lines) {
		t.Fatal("valid till pricing rejected")
	}
	if !lines[0].unit.Equal(d("55")) || !lines[0].discount.IsZero() || lines[0].promo != "" {
		t.Fatalf("line 0 %+v", lines[0])
	}
	if lines[1].promo != "Bake day" {
		t.Fatalf("line 1 promo %q", lines[1].promo)
	}
	for name, till := range map[string][]TillLine{
		"count mismatch":    {{UnitPrice: "55"}},
		"bad number":        {{UnitPrice: "x"}, {UnitPrice: "65"}},
		"negative price":    {{UnitPrice: "-1"}, {UnitPrice: "65"}},
		"negative discount": {{UnitPrice: "55", Discount: "-2"}, {UnitPrice: "65"}},
		"discount > line":   {{UnitPrice: "55", Discount: "111"}, {UnitPrice: "65"}},
	} {
		lines := mk()
		if applyTillPricing(till, lines) {
			t.Errorf("%s: accepted", name)
		}
		if !lines[0].unit.Equal(d("60")) || !lines[0].discount.Equal(d("5")) {
			t.Errorf("%s: lines changed on rejection: %+v", name, lines[0])
		}
	}
}

func TestMpesaAndArchivedConflicts(t *testing.T) {
	pays := []SalePayment{
		{Method: "mpesa", Reference: "QWE123", Amount: d("500"), Status: PayUnverified},
		{Method: "mpesa", Reference: "OK1", Amount: d("100"), Status: PayConfirmed},
		{Method: "cash", Amount: d("50"), Status: PayUnverified},
	}
	cs := mpesaConflicts(pays)
	if len(cs) != 1 || cs[0].Kind != ConflictMpesa || cs[0].Details["reference"] != "QWE123" {
		t.Fatalf("mpesa conflicts %+v", cs)
	}
	lines := []line{
		{name: "Old soap", product: catalog.Product{Status: "archived"}, qty: d("1")},
		{name: "Milk", product: catalog.Product{Status: catalog.StatusActive}, qty: d("1")},
	}
	if cs := archivedConflicts(lines); len(cs) != 1 || cs[0].Kind != ConflictArchived {
		t.Fatalf("archived conflicts %+v", cs)
	}
}

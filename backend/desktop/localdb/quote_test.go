package localdb

import (
	"context"
	"testing"
)

// The quote includes price overrides (price-embedded scale labels) and the
// cashier's manual line discount, so the total collected is the total the
// server records.
func TestQuoteIncludesOverrideAndManualDiscount(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	if _, err := db.ApplySync(ctx, bundleJSON(t, `{
	  "cursor": "2026-12-01T10:00:00Z", "full": true,
	  "products": [
	    {"id": 1, "public_id": "p1", "name": "Milk", "kind": "standard", "price": "60.00", "vat_rate": "16", "updated_at": "2026-12-01T09:00:00Z"},
	    {"id": 2, "public_id": "p2", "name": "Beef", "kind": "standard", "price": "700.00", "updated_at": "2026-12-01T09:00:00Z"}
	  ]
	}`)); err != nil {
		t.Fatal(err)
	}
	q, err := db.QuoteCart(ctx, []QuoteLine{
		{ProductID: 1, Qty: "2", LineDiscount: "10"},
		{ProductID: 2, Qty: "0.5", PriceOverride: "680.00"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if q.Lines[0].Total != "110.00" || q.Lines[0].Discount != "10.00" {
		t.Fatalf("milk %+v", q.Lines[0])
	}
	if q.Lines[1].UnitPrice != "680.00" || q.Lines[1].Total != "340.00" || q.Lines[1].Source != "override" {
		t.Fatalf("beef %+v", q.Lines[1])
	}
	if q.Total != "450.00" || q.Subtotal != "460.00" || q.Discount != "10.00" {
		t.Fatalf("totals %+v", q)
	}
	// 110 × 16/116 = 15.17
	if q.Vat != "15.17" {
		t.Fatalf("vat %s", q.Vat)
	}
	// A discount larger than the line caps at the line value.
	q, _ = db.QuoteCart(ctx, []QuoteLine{{ProductID: 1, Qty: "1", LineDiscount: "999"}})
	if q.Total != "0.00" || q.Lines[0].Discount != "60.00" {
		t.Fatalf("capped %+v", q)
	}
}

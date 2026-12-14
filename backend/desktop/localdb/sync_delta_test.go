package localdb

import (
	"context"
	"encoding/json"
	"testing"
)

// bundleJSON builds a bundle from the wire JSON the server sends, which keeps
// these tests independent of the anonymous struct shapes in Bundle.
func bundleJSON(t *testing.T, raw string) Bundle {
	t.Helper()
	var b Bundle
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

const fullBundle = `{
  "cursor": "2026-12-01T10:00:00Z", "full": true,
  "products": [
    {"id": 1, "public_id": "p1", "name": "Milk", "kind": "standard", "price": "60.00", "updated_at": "2026-12-01T09:00:00Z"},
    {"id": 2, "public_id": "p2", "name": "Bread", "kind": "standard", "price": "65.00", "updated_at": "2026-12-01T09:00:00Z"}
  ],
  "barcodes": [
    {"product_id": 1, "barcode": "111", "pack_qty": "1"},
    {"product_id": 2, "barcode": "222", "pack_qty": "1"}
  ]
}`

func productCount(t *testing.T, db *DB) int {
	t.Helper()
	var n int
	if err := db.GetContext(context.Background(), &n, `SELECT COUNT(*) FROM products`); err != nil {
		t.Fatal(err)
	}
	return n
}

// A delta removes archived products from the till, so it stops selling them.
func TestDeltaRemovesArchivedProducts(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	if _, err := db.ApplySync(ctx, bundleJSON(t, fullBundle)); err != nil {
		t.Fatal(err)
	}
	res, err := db.ApplySync(ctx, bundleJSON(t, `{
	  "cursor": "2026-12-01T11:00:00Z", "full": false, "removed_products": [2],
	  "products": [], "barcodes": [{"product_id": 1, "barcode": "111", "pack_qty": "1"}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 1 || res.Orphans != 0 {
		t.Fatalf("result %+v", res)
	}
	if n := productCount(t, db); n != 1 {
		t.Fatalf("products left %d, want 1", n)
	}
	if _, _, err := db.ByBarcode(ctx, "222"); err == nil {
		t.Fatal("archived product still scannable")
	}
	if p, _, err := db.ByBarcode(ctx, "111"); err != nil || p.Name != "Milk" {
		t.Fatalf("milk: %+v %v", p, err)
	}
}

// A full bundle replaces the product mirror: products the server no longer
// sends disappear even without a removed list.
func TestFullBundleReplacesMirror(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	if _, err := db.ApplySync(ctx, bundleJSON(t, fullBundle)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ApplySync(ctx, bundleJSON(t, `{
	  "cursor": "2026-12-01T12:00:00Z", "full": true,
	  "products": [{"id": 1, "public_id": "p1", "name": "Milk 1L", "kind": "standard", "price": "120.00", "updated_at": "2026-12-01T11:30:00Z"}]
	}`)); err != nil {
		t.Fatal(err)
	}
	if n := productCount(t, db); n != 1 {
		t.Fatalf("products %d, want 1", n)
	}
}

// A delta whose variants/barcodes reference a product the till never got
// must not abort the sync (it used to fail the foreign key forever); the
// orphans are counted so the caller pulls a full bundle.
func TestDeltaOrphansAreReportedNotFatal(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	if _, err := db.ApplySync(ctx, bundleJSON(t, fullBundle)); err != nil {
		t.Fatal(err)
	}
	res, err := db.ApplySync(ctx, bundleJSON(t, `{
	  "cursor": "2026-12-01T11:00:00Z", "full": false, "products": [],
	  "variants": [{"id": 70, "product_id": 99, "public_id": "v99", "name": "Large"}],
	  "barcodes": [
	    {"product_id": 1, "barcode": "111", "pack_qty": "1"},
	    {"product_id": 99, "barcode": "999", "pack_qty": "1"}
	  ]
	}`))
	if err != nil {
		t.Fatalf("delta with orphans failed: %v", err)
	}
	if res.Orphans != 2 {
		t.Fatalf("orphans %d, want 2", res.Orphans)
	}
	if _, _, err := db.ByBarcode(ctx, "111"); err != nil {
		t.Fatalf("known barcode lost: %v", err)
	}
}

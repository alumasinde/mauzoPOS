package pos_test

import (
	"slices"
	"testing"
	"time"

	"mauzo/internal/core/security"
	"mauzo/internal/modules/pos"
)

func addProduct(t *testing.T, f fixture, sku, name string) uint64 {
	t.Helper()
	if _, err := f.conn.ExecContext(f.ctx,
		`INSERT INTO products (tenant_id, public_id, sku, name, price) VALUES (?, ?, ?, ?, 100)`,
		f.tenantID, security.NewPublicID(), sku, name); err != nil {
		t.Fatal(err)
	}
	var id uint64
	if err := f.conn.GetContext(f.ctx, &id,
		`SELECT id FROM products WHERE tenant_id = ? AND sku = ?`, f.tenantID, sku); err != nil {
		t.Fatal(err)
	}
	return id
}

func productIDs(b pos.SyncBundle) []uint64 {
	out := make([]uint64, 0, len(b.Products))
	for _, p := range b.Products {
		out = append(out, p.ID)
	}
	return out
}

// The delta download: a full bundle first, then only what changed — with
// archived products listed for removal and changes committed "late" (an
// updated_at just before the cursor) still delivered.
func TestSyncDeltaContract(t *testing.T) {
	f := setup(t)
	d := pos.Device{TenantID: f.tenantID, BranchID: f.branchID}
	milk := addProduct(t, f, "MILK", "Milk")
	bread := addProduct(t, f, "BREAD", "Bread")

	full, err := f.svc.Sync(f.ctx, d, timeZero(), modLister{})
	if err != nil {
		t.Fatal(err)
	}
	if !full.Full || len(full.Products) != 2 || len(full.RemovedProducts) != 0 {
		t.Fatalf("full bundle: full=%v products=%v removed=%v", full.Full, productIDs(full), full.RemovedProducts)
	}
	// The cursor is the database clock, close to now.
	if skew := time.Since(full.Cursor); skew > time.Minute || skew < -time.Minute {
		t.Fatalf("cursor %s is not the DB clock (now %s)", full.Cursor, time.Now().UTC())
	}

	// Bread is archived; milk's price change was written by a transaction
	// that committed after the previous cursor was taken (updated_at 30 s
	// before the cursor).
	if _, err := f.conn.ExecContext(f.ctx,
		`UPDATE products SET status = 'archived' WHERE id = ?`, bread); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.ExecContext(f.ctx,
		`UPDATE products SET price = 120, updated_at = ? WHERE id = ?`,
		full.Cursor.Add(-30*time.Second), milk); err != nil {
		t.Fatal(err)
	}

	delta, err := f.svc.Sync(f.ctx, d, full.Cursor, modLister{})
	if err != nil {
		t.Fatal(err)
	}
	if delta.Full {
		t.Fatal("a ?since= sync must not be marked full")
	}
	if !slices.Equal(delta.RemovedProducts, []uint64{bread}) {
		t.Fatalf("removed %v, want [%d]", delta.RemovedProducts, bread)
	}
	if !slices.Contains(productIDs(delta), milk) {
		t.Fatalf("late-committed change to milk not delivered: %v", productIDs(delta))
	}
	if slices.Contains(productIDs(delta), bread) {
		t.Fatal("archived product sent as sellable")
	}

	// Changes older than the overlap window are not re-sent.
	old, err := f.svc.Sync(f.ctx, d, delta.Cursor.Add(10*time.Minute), modLister{})
	if err != nil {
		t.Fatal(err)
	}
	if len(old.Products) != 0 || len(old.RemovedProducts) != 0 {
		t.Fatalf("future cursor still returned rows: %v %v", productIDs(old), old.RemovedProducts)
	}
}

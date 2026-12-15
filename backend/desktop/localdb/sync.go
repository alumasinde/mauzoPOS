package localdb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jmoiron/sqlx"
)

// Bundle mirrors GET /pos/sync. Decimal fields stay strings end-to-end.
type Bundle struct {
	ServerTime time.Time `json:"server_time"`
	Cursor     time.Time `json:"cursor"`
	// Full: the bundle is the whole catalog - products missing from it are
	// gone. RemovedProducts: archived since the cursor (delta bundles).
	Full            bool     `json:"full"`
	RemovedProducts []uint64 `json:"removed_products"`
	Categories      []struct {
		ID       uint64 `json:"id"`
		PublicID string `json:"public_id"`
		ParentID uint64 `json:"parent_id"`
		Name     string `json:"name"`
		Sort     int    `json:"sort"`
	} `json:"categories"`
	Units []struct {
		ID     uint64 `json:"id"`
		Code   string `json:"code"`
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Factor string `json:"factor"`
	} `json:"units"`
	Products []struct {
		ID         uint64    `json:"id"`
		PublicID   string    `json:"public_id"`
		SKU        string    `json:"sku"`
		Name       string    `json:"name"`
		Kind       string    `json:"kind"`
		CategoryID uint64    `json:"category_id"`
		UnitCode   string    `json:"unit_code"`
		SellBy     string    `json:"sell_by"`
		Price      string    `json:"price"`
		VatRate    *string   `json:"vat_rate"`
		TrackStock bool      `json:"track_stock"`
		MinAge     *int      `json:"min_age"`
		UpdatedAt  time.Time `json:"updated_at"`
	} `json:"products"`
	Variants []struct {
		ID        uint64  `json:"id"`
		ProductID uint64  `json:"product_id"`
		PublicID  string  `json:"public_id"`
		SKU       string  `json:"sku"`
		Name      string  `json:"name"`
		Price     *string `json:"price"`
	} `json:"variants"`
	Barcodes []struct {
		ProductID uint64 `json:"product_id"`
		VariantID uint64 `json:"variant_id"`
		Barcode   string `json:"barcode"`
		PackQty   string `json:"pack_qty"`
	} `json:"barcodes"`
	PriceLists []struct {
		ID            uint64     `json:"id"`
		BranchID      uint64     `json:"branch_id"`
		CustomerGroup string     `json:"customer_group"`
		Priority      int        `json:"priority"`
		ValidFrom     *time.Time `json:"valid_from"`
		ValidTo       *time.Time `json:"valid_to"`
	} `json:"price_lists"`
	PriceItems []struct {
		ListID    uint64 `json:"list_id"`
		ProductID uint64 `json:"product_id"`
		VariantID uint64 `json:"variant_id"`
		MinQty    string `json:"min_qty"`
		Price     string `json:"price"`
	} `json:"price_items"`
	Promotions []struct {
		ID       uint64     `json:"id"`
		Name     string     `json:"name"`
		Kind     string     `json:"kind"`
		Config   string     `json:"config"`
		StartsAt *time.Time `json:"starts_at"`
		EndsAt   *time.Time `json:"ends_at"`
		DaysMask *uint8     `json:"days_mask"`
		Priority int        `json:"priority"`
	} `json:"promotions"`
	PromoTargets []struct {
		PromotionID uint64 `json:"promotion_id"`
		ProductID   uint64 `json:"product_id"`
		CategoryID  uint64 `json:"category_id"`
	} `json:"promotion_targets"`
	Cashiers []struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		RoleName    string   `json:"role_name"`
		PINHash     *string  `json:"pin_hash"`
		Permissions []string `json:"permissions"`
		MaxDiscount *string  `json:"max_discount_percent"`
	} `json:"cashiers"`
	Customers []struct {
		ID            uint64  `json:"id"`
		PublicID      string  `json:"public_id"`
		Name          string  `json:"name"`
		Phone         string  `json:"phone"`
		Code          string  `json:"code"`
		CreditLimit   *string `json:"credit_limit"`
		CreditBalance string  `json:"credit_balance"`
	} `json:"customers"`
	Settings []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"settings"`
	Modules []string `json:"modules"`
	// Receipt is the branch print kit (receiptfmt.Kit), kept verbatim in meta.
	Receipt json.RawMessage `json:"receipt,omitempty"`
}

// ApplyResult reports how a bundle landed in the local mirror.
type ApplyResult struct {
	// Orphans counts variants/barcodes that referenced a product the mirror
	// does not hold. A delta can only produce them when the mirror drifted
	// from the server (e.g. a restored file): the caller then resyncs in full.
	Orphans int
	// Removed is how many archived products were dropped.
	Removed int
}

// ApplySync writes a bundle into the local mirror in one transaction.
// Products are upserted (incremental) and archived ones deleted; a full
// bundle replaces the product mirror outright. The small reference tables are
// rebuilt so deletions propagate.
func (d *DB) ApplySync(ctx context.Context, b Bundle) (ApplyResult, error) {
	var res ApplyResult
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	rebuild := []string{
		"categories", "units", "barcodes", "price_lists", "price_items",
		"promotions", "promo_targets", "cashiers", "settings", "modules", "variants", "customers",
	}
	if b.Full {
		rebuild = append(rebuild, "products")
	}
	for _, t := range rebuild {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t); err != nil {
			return res, err
		}
	}
	for _, id := range b.RemovedProducts {
		r, err := tx.ExecContext(ctx, `DELETE FROM products WHERE id = ?`, id)
		if err != nil {
			return res, err
		}
		if n, _ := r.RowsAffected(); n > 0 {
			res.Removed++
		}
	}
	if res.Orphans, err = applyCatalog(ctx, tx, b); err != nil {
		return res, err
	}
	if err := applyPricing(ctx, tx, b); err != nil {
		return res, err
	}
	if err := applyAccess(ctx, tx, b); err != nil {
		return res, err
	}
	if len(b.Receipt) > 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO meta (key, value) VALUES ('receipt_kit', ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(b.Receipt)); err != nil {
			return res, err
		}
	}
	return res, tx.Commit()
}

// applyCatalog mirrors categories, units, products, variants, and barcodes.
// Variants and barcodes are only written for products the mirror holds (a
// foreign-key failure would otherwise abort every sync from then on); the
// skipped rows are returned as orphans.
func applyCatalog(ctx context.Context, tx *sqlx.Tx, b Bundle) (int, error) {
	for _, c := range b.Categories {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO categories (id, public_id, parent_id, name, sort) VALUES (?,?,?,?,?)`,
			c.ID, c.PublicID, c.ParentID, c.Name, c.Sort); err != nil {
			return 0, err
		}
	}
	for _, u := range b.Units {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO units (id, code, name, kind, factor) VALUES (?,?,?,?,?)`,
			u.ID, u.Code, u.Name, u.Kind, u.Factor); err != nil {
			return 0, err
		}
	}
	for _, p := range b.Products {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO products (id, public_id, sku, name, kind, category_id, unit_code,
				sell_by, price, vat_rate, track_stock, min_age, updated_at)
			 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
			 ON CONFLICT(id) DO UPDATE SET public_id=excluded.public_id, sku=excluded.sku,
				name=excluded.name, kind=excluded.kind, category_id=excluded.category_id,
				unit_code=excluded.unit_code, sell_by=excluded.sell_by, price=excluded.price,
				vat_rate=excluded.vat_rate, track_stock=excluded.track_stock,
				min_age=excluded.min_age, updated_at=excluded.updated_at`,
			p.ID, p.PublicID, p.SKU, p.Name, p.Kind, p.CategoryID, p.UnitCode,
			p.SellBy, p.Price, p.VatRate, b2i(p.TrackStock), p.MinAge, p.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
			return 0, err
		}
	}
	orphans := 0
	for _, v := range b.Variants {
		r, err := tx.ExecContext(ctx,
			`INSERT INTO variants (id, product_id, public_id, sku, name, price)
			 SELECT ?,?,?,?,?,? WHERE EXISTS (SELECT 1 FROM products WHERE id = ?)`,
			v.ID, v.ProductID, v.PublicID, v.SKU, v.Name, v.Price, v.ProductID)
		if err != nil {
			return orphans, err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			orphans++
		}
	}
	for _, bc := range b.Barcodes {
		r, err := tx.ExecContext(ctx,
			`INSERT INTO barcodes (barcode, product_id, variant_id, pack_qty)
			 SELECT ?,?,?,? WHERE EXISTS (SELECT 1 FROM products WHERE id = ?)`,
			bc.Barcode, bc.ProductID, bc.VariantID, bc.PackQty, bc.ProductID)
		if err != nil {
			return orphans, err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			orphans++
		}
	}
	return orphans, nil
}

// applyPricing mirrors price lists/tiers and promotions with their targets.
func applyPricing(ctx context.Context, tx *sqlx.Tx, b Bundle) error {
	for _, l := range b.PriceLists {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO price_lists (id, branch_id, customer_group, priority, valid_from, valid_to)
			 VALUES (?,?,?,?,?,?)`,
			l.ID, l.BranchID, l.CustomerGroup, l.Priority, timePtr(l.ValidFrom), timePtr(l.ValidTo)); err != nil {
			return err
		}
	}
	for _, i := range b.PriceItems {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO price_items (list_id, product_id, variant_id, min_qty, price)
			 VALUES (?,?,?,?,?)`,
			i.ListID, i.ProductID, i.VariantID, i.MinQty, i.Price); err != nil {
			return err
		}
	}
	for _, p := range b.Promotions {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO promotions (id, name, kind, config, starts_at, ends_at, days_mask, priority)
			 VALUES (?,?,?,?,?,?,?,?)`,
			p.ID, p.Name, p.Kind, p.Config, timePtr(p.StartsAt), timePtr(p.EndsAt),
			u8Ptr(p.DaysMask), p.Priority); err != nil {
			return err
		}
	}
	for _, t := range b.PromoTargets {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO promo_targets (promotion_id, product_id, category_id) VALUES (?,?,?)`,
			t.PromotionID, t.ProductID, t.CategoryID); err != nil {
			return err
		}
	}
	return nil
}

// applyAccess mirrors cashiers (with permission sets), settings, and modules.
func applyAccess(ctx context.Context, tx *sqlx.Tx, b Bundle) error {
	for _, c := range b.Cashiers {
		perms, err := json.Marshal(c.Permissions)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cashiers (id, name, role_name, pin_hash, permissions, max_discount) VALUES (?,?,?,?,?,?)`,
			c.ID, c.Name, c.RoleName, c.PINHash, string(perms), c.MaxDiscount); err != nil {
			return err
		}
	}
	for _, cu := range b.Customers {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO customers (id, public_id, name, phone, code, credit_limit, credit_balance)
			 VALUES (?,?,?,?,?,?,?)`,
			cu.ID, cu.PublicID, cu.Name, cu.Phone, cu.Code, cu.CreditLimit, cu.CreditBalance); err != nil {
			return err
		}
	}
	for _, s := range b.Settings {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?,?)`, s.Key, s.Value); err != nil {
			return err
		}
	}
	for _, m := range b.Modules {
		if _, err := tx.ExecContext(ctx, `INSERT INTO modules (code) VALUES (?)`, m); err != nil {
			return err
		}
	}
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func timePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.RFC3339Nano)
	return &s
}

func u8Ptr(u *uint8) *int {
	if u == nil {
		return nil
	}
	i := int(*u)
	return &i
}

// ResetForActivation wipes every tenant-scoped table so activating a device as
// a new terminal (or a different tenant's till) never sees the previous
// terminal's catalog, cashiers or parked work.
//
// The sales outbox is the exception: those are completed sales - money
// already taken - and deleting them would lose them. Each row is tagged with
// the business it belongs to (prevTenant for rows written before tagging
// existed) and only ever uploads to that business, so re-pairing the till to
// the same business uploads them, and pairing it to another business never
// sends one business's sales to another.
func (d *DB) ResetForActivation(ctx context.Context, prevTenant string) error {
	tables := []string{
		"categories", "units", "products", "variants", "barcodes",
		"price_lists", "price_items", "promotions", "promo_targets",
		"cashiers", "settings", "modules", "held_carts",
	}
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, t := range tables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t); err != nil {
			return err
		}
	}
	if prevTenant != "" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE pending_sales SET tenant = ? WHERE tenant = ''`, prevTenant); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM meta WHERE key IN ('sync_cursor','last_sync','last_sync_at','device_token','device_id')`); err != nil {
		return err
	}
	return tx.Commit()
}

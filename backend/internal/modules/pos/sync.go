package pos

import (
	"context"
	"time"

	"mauzo/pkg/receiptfmt"
)

// SyncBundle is the full working set a terminal downloads: catalog, pricing,
// promotions, cashiers and tenant settings. The terminal stores it in local
// SQLite so checkout keeps working offline.
type SyncBundle struct {
	ServerTime time.Time `json:"server_time"`
	Cursor     time.Time `json:"cursor"` // pass back as ?since= next sync
	// Full is true when the bundle is the whole catalog (no ?since=): the
	// till replaces its product mirror instead of merging into it.
	Full bool `json:"full"`
	// RemovedProducts are products archived since the cursor. The till
	// deletes them so it stops selling them (a delta of active rows alone
	// can never tell it a product went away).
	RemovedProducts []uint64          `json:"removed_products"`
	Categories      []SyncCategory    `json:"categories"`
	Units           []SyncUnit        `json:"units"`
	Products        []SyncProduct     `json:"products"`
	Variants        []SyncVariant     `json:"variants"`
	Barcodes        []SyncBarcode     `json:"barcodes"`
	PriceLists      []SyncPriceList   `json:"price_lists"`
	PriceItems      []SyncPriceItem   `json:"price_items"`
	Promotions      []SyncPromotion   `json:"promotions"`
	PromoTargets    []SyncPromoTarget `json:"promotion_targets"`
	Cashiers        []Cashier         `json:"cashiers"`
	Customers       []SyncCustomer    `json:"customers"`
	Settings        []SyncSetting     `json:"settings"`
	Modules         []string          `json:"modules"`
	// Receipt is the branch's print kit (layout, header, logo, policy) so
	// the till prints identically online and offline.
	Receipt *receiptfmt.Kit `json:"receipt,omitempty"`
}

// Cashier is a sign-in candidate with its permissions (role-derived).
type Cashier struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	RoleName    string   `json:"role_name"`
	PINHash     *string  `json:"pin_hash"`
	Permissions []string `json:"permissions"`
	MaxDiscount *string  `json:"max_discount_percent"`
}

// ModuleLister resolves effective module codes for the tenant.
type ModuleLister interface {
	EnabledModules(ctx context.Context, tenantID uint64) ([]string, error)
}

// syncOverlap re-sends products changed shortly before the cursor. The
// cursor is read before the queries run, but a product saved in a
// transaction that commits after that read carries an updated_at older than
// the cursor: without the overlap the till would never receive it. Products
// are upserted on the till, so re-sending a few is harmless.
const syncOverlap = 2 * time.Minute

// Sync assembles the bundle. since filters products incrementally (with
// syncOverlap) and reports products archived since then; reference data
// (categories, units, cashiers, pricing) is small and always full.
func (s *Service) Sync(ctx context.Context, d Device, since time.Time, modules ModuleLister) (SyncBundle, error) {
	now := time.Now()
	// The cursor comes from the database clock — products.updated_at is
	// written by it — so an API host whose clock drifts cannot skip changes.
	cursor, err := s.repo.DBNow(ctx)
	if err != nil {
		return SyncBundle{}, err
	}
	b := SyncBundle{ServerTime: now, Cursor: cursor, Full: since.IsZero(), RemovedProducts: []uint64{}}
	from := since
	if !since.IsZero() {
		from = since.Add(-syncOverlap)
		if b.RemovedProducts, err = s.repo.RemovedProducts(ctx, d.TenantID, from); err != nil {
			return b, err
		}
	}
	if b.Categories, err = s.repo.Categories(ctx, d.TenantID); err != nil {
		return b, err
	}
	if b.Units, err = s.repo.Units(ctx, d.TenantID); err != nil {
		return b, err
	}
	if b.Products, err = s.repo.Products(ctx, d.TenantID, from); err != nil {
		return b, err
	}
	if b.Variants, err = s.repo.Variants(ctx, d.TenantID); err != nil {
		return b, err
	}
	if b.Barcodes, err = s.repo.Barcodes(ctx, d.TenantID); err != nil {
		return b, err
	}
	if b.PriceLists, err = s.repo.PriceLists(ctx, d.TenantID, d.BranchID, now); err != nil {
		return b, err
	}
	if b.PriceItems, err = s.repo.PriceItems(ctx, d.TenantID, d.BranchID, now); err != nil {
		return b, err
	}
	if b.Promotions, err = s.repo.Promotions(ctx, d.TenantID, now); err != nil {
		return b, err
	}
	if b.PromoTargets, err = s.repo.PromoTargets(ctx, d.TenantID, now); err != nil {
		return b, err
	}
	if b.Customers, err = s.repo.Customers(ctx, d.TenantID); err != nil {
		return b, err
	}
	if b.Cashiers, err = s.branchCashiers(ctx, d); err != nil {
		return b, err
	}
	if b.Settings, err = s.repo.TenantSettings(ctx, d.TenantID); err != nil {
		return b, err
	}
	if b.Modules, err = modules.EnabledModules(ctx, d.TenantID); err != nil {
		return b, err
	}
	if s.receipts != nil {
		kit, err := s.receipts.Kit(ctx, d.TenantID, d.BranchID)
		if err != nil {
			return b, err
		}
		b.Receipt = &kit
	}
	return b, nil
}

// branchCashiers lists the cashiers who may sign in on this device's branch,
// with their permissions and discount limit.
func (s *Service) branchCashiers(ctx context.Context, d Device) ([]Cashier, error) {
	cashiers, err := s.repo.Cashiers(ctx, d.TenantID)
	if err != nil {
		return nil, err
	}
	grants, err := s.repo.CashierBranches(ctx, d.TenantID)
	if err != nil {
		return nil, err
	}
	perms, err := s.repo.CashierPermissions(ctx, d.TenantID)
	if err != nil {
		return nil, err
	}
	allowed := map[uint64]bool{}
	for _, g := range grants {
		if g.BranchID == d.BranchID {
			allowed[g.UserID] = true
		}
	}
	var out []Cashier
	for _, c := range cashiers {
		if !c.AllBranches && !allowed[c.ID] {
			continue // cashier has no access to this branch
		}
		out = append(out, Cashier{
			ID: c.PublicID, Name: c.Name, RoleName: c.RoleName,
			PINHash: c.PINHash, Permissions: perms[c.ID], MaxDiscount: c.MaxDiscount,
		})
	}
	return out, nil
}

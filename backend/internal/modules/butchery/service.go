package butchery

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/inventory"
)

// Sentinel errors.
var (
	ErrNotFound        = httpx.ErrNotFound
	ErrClosed          = httpx.NewError(422, "carcass_closed", "This carcass is already closed.")
	ErrOverBreakdown   = httpx.NewError(422, "over_breakdown", "Breakdown exceeds the carcass weight.")
	ErrNotStocked      = httpx.NewError(422, "product_not_stocked", "The cut product must track stock.")
	ErrBranchForbidden = httpx.NewError(403, "branch_forbidden", "You cannot act on this branch.")
)

// Catalog resolves products by public id.
type Catalog interface {
	Get(ctx context.Context, tenantID uint64, publicID string) (catalog.Product, error)
}

// Stock posts inventory movements inside the caller's transaction.
type Stock interface {
	PostStockInTx(ctx context.Context, tx *sqlx.Tx, tenantID, actorID, branchID uint64,
		kind, refType, refID, reason, note string, items []inventory.LineRequest, sign int) error
}

// Suppliers resolves a supplier public id.
type Suppliers interface {
	SupplierIDByPublic(ctx context.Context, q db.Querier, tenantID uint64, publicID string) (uint64, error)
}

// Service owns carcass and breakdown rules.
type Service struct {
	conn      *sqlx.DB
	repo      *Repo
	catalog   Catalog
	stock     Stock
	suppliers Suppliers
}

// NewService builds a Service.
func NewService(conn *sqlx.DB, repo *Repo, c Catalog, st Stock, sp Suppliers) *Service {
	return &Service{conn: conn, repo: repo, catalog: c, stock: st, suppliers: sp}
}

// CarcassRequest is POST /t/butchery/carcasses input.
type CarcassRequest struct {
	ProductID  string `json:"product_id"`  // the raw carcass product
	SupplierID string `json:"supplier_id"` // public id, optional
	RefNo      string `json:"ref_no"`      // ear tag / batch ref
	WeightKg   string `json:"weight_kg"`
	Cost       string `json:"cost"`
	Note       string `json:"note"`
}

// List returns carcasses visible to the actor's branch scope.
func (s *Service) List(ctx context.Context, tenantID uint64, status string, branchIDs []uint64) ([]Carcass, error) {
	return s.repo.List(ctx, tenantID, status, branchIDs, 200)
}

// Create registers a carcass on the actor's branch.
func (s *Service) Create(ctx context.Context, actor identity.Actor, branchID uint64, req CarcassRequest) (Carcass, error) {
	fields := map[string]any{}
	c := Carcass{
		TenantID: actor.TenantID, PublicID: security.NewPublicID(), BranchID: branchID,
		RefNo: strings.TrimSpace(req.RefNo), Note: strings.TrimSpace(req.Note),
		Status: StatusOpen, ReceivedBy: actor.ID,
	}
	w, err := decimal.NewFromString(strings.TrimSpace(req.WeightKg))
	if err != nil || !w.IsPositive() {
		fields["weight_kg"] = "must be a positive number"
	} else {
		c.WeightKg = w
	}
	cost, err := decimal.NewFromString(strings.TrimSpace(req.Cost))
	if err != nil || cost.IsNegative() {
		fields["cost"] = "must be zero or more"
	} else {
		c.Cost = cost
	}
	p, err := s.catalog.Get(ctx, actor.TenantID, req.ProductID)
	if err != nil {
		fields["product_id"] = "invalid"
	} else {
		c.ProductID = p.ID
	}
	if len(fields) > 0 {
		return Carcass{}, httpx.ErrValidation.WithDetails(fields)
	}
	if req.SupplierID != "" {
		id, err := s.suppliers.SupplierIDByPublic(ctx, s.conn, actor.TenantID, req.SupplierID)
		if err != nil {
			return Carcass{}, httpx.ErrValidation.WithDetails(map[string]any{"supplier_id": "invalid"})
		}
		c.SupplierID = &id
	}
	if err := s.repo.Create(ctx, &c); err != nil {
		return Carcass{}, err
	}
	return s.repo.ByPublicID(ctx, s.conn, actor.TenantID, c.PublicID)
}

// Detail is a carcass plus its breakdowns and yield.
type Detail struct {
	Carcass    Carcass     `json:"carcass"`
	Breakdowns []Breakdown `json:"breakdowns"`
	UsedKg     string      `json:"used_kg"`
	YieldPct   string      `json:"yield_pct"`
	CostPerKg  string      `json:"cost_per_kg"`
}

// Get returns a carcass detail view.
func (s *Service) Get(ctx context.Context, actor identity.Actor, publicID string) (Detail, error) {
	c, err := s.repo.ByPublicID(ctx, s.conn, actor.TenantID, publicID)
	if err != nil {
		return Detail{}, ErrNotFound
	}
	if !actor.CanAccessBranch(c.BranchID) {
		return Detail{}, ErrBranchForbidden
	}
	bs, err := s.repo.Breakdowns(ctx, actor.TenantID, c.ID)
	if err != nil {
		return Detail{}, err
	}
	used := decimal.Zero
	for _, b := range bs {
		used = used.Add(b.QtyKg)
	}
	d := Detail{Carcass: c, Breakdowns: bs, UsedKg: used.String()}
	if c.WeightKg.IsPositive() {
		d.YieldPct = used.Div(c.WeightKg).Mul(decimal.NewFromInt(100)).Round(2).String()
		d.CostPerKg = c.Cost.Div(c.WeightKg).Round(4).String()
	}
	return d, nil
}

// BreakdownRequest is POST /t/butchery/carcasses/{id}/breakdowns input.
type BreakdownRequest struct {
	ProductID   string `json:"product_id"` // the cut produced
	QtyKg       string `json:"qty_kg"`
	ExpectedPct string `json:"expected_pct"` // optional yield-share hint
	Note        string `json:"note"`
	Close       bool   `json:"close"` // close the carcass after this line
}

// AddBreakdown records a cut: stock out of the carcass product (when it tracks
// stock) and stock into the cut product at the carcass's per-kg cost, in one
// transaction. Exceeding the carcass weight is refused.
func (s *Service) AddBreakdown(ctx context.Context, actor identity.Actor, carcassPublic string,
	req BreakdownRequest) (Detail, error) {
	fields := map[string]any{}
	qty, err := decimal.NewFromString(strings.TrimSpace(req.QtyKg))
	if err != nil || !qty.IsPositive() {
		fields["qty_kg"] = "must be a positive number"
	}
	var exp *decimal.Decimal
	if req.ExpectedPct != "" {
		d, err := decimal.NewFromString(req.ExpectedPct)
		if err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
			fields["expected_pct"] = "invalid"
		} else {
			exp = &d
		}
	}
	cut, err := s.catalog.Get(ctx, actor.TenantID, req.ProductID)
	if err != nil {
		fields["product_id"] = "invalid"
	} else if !cut.TrackStock {
		return Detail{}, ErrNotStocked
	}
	if len(fields) > 0 {
		return Detail{}, httpx.ErrValidation.WithDetails(fields)
	}

	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		c, err := s.repo.LockByPublicID(ctx, tx, actor.TenantID, carcassPublic)
		if err != nil {
			return ErrNotFound
		}
		if !actor.CanAccessBranch(c.BranchID) {
			return ErrBranchForbidden
		}
		if c.Status != StatusOpen {
			return ErrClosed
		}
		used, err := s.repo.UsedKg(ctx, tx, actor.TenantID, c.ID)
		if err != nil {
			return err
		}
		if used.Add(qty).GreaterThan(c.WeightKg) {
			return ErrOverBreakdown
		}
		// Cost per kg is the whole-carcass cost spread over its weight; trim
		// loss naturally inflates each cut's basis once yield < 100%.
		perKg := decimal.Zero
		if c.WeightKg.IsPositive() {
			perKg = c.Cost.Div(c.WeightKg)
		}
		unitCost := perKg.Round(4).String()
		if err := s.stock.PostStockInTx(ctx, tx, actor.TenantID, actor.ID, c.BranchID,
			inventory.MoveAdjust, "butchery_breakdown", c.PublicID, "breakdown", req.Note,
			[]inventory.LineRequest{{ProductID: cut.PublicID, Qty: qty.String(), UnitCost: &unitCost}}, +1); err != nil {
			return err
		}
		if src, serr := s.carcassProduct(ctx, actor.TenantID, c.ProductID); serr == nil && src.TrackStock {
			if err := s.stock.PostStockInTx(ctx, tx, actor.TenantID, actor.ID, c.BranchID,
				inventory.MoveAdjust, "butchery_breakdown", c.PublicID, "breakdown", req.Note,
				[]inventory.LineRequest{{ProductID: src.PublicID, Qty: qty.String()}}, -1); err != nil {
				return err
			}
		}
		b := Breakdown{TenantID: actor.TenantID, CarcassID: c.ID, ProductID: cut.ID,
			QtyKg: qty, ExpectedPct: exp, Note: strings.TrimSpace(req.Note), CreatedBy: actor.ID}
		if err := s.repo.CreateBreakdown(ctx, tx, &b); err != nil {
			return err
		}
		if req.Close || used.Add(qty).Equal(c.WeightKg) {
			return s.repo.SetStatus(ctx, tx, actor.TenantID, c.ID, StatusClosed)
		}
		return nil
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, actor, carcassPublic)
}

// carcassProduct loads the carcass's own product row by internal id.
func (s *Service) carcassProduct(ctx context.Context, tenantID, productID uint64) (catalog.Product, error) {
	var p catalog.Product
	err := s.conn.GetContext(ctx, &p,
		`SELECT id, tenant_id, public_id, sku, name, kind, sell_by, price, track_stock, status
		 FROM products WHERE tenant_id = ? AND id = ?`, tenantID, productID)
	return p, err
}

// Close marks a carcass closed without a further breakdown.
func (s *Service) Close(ctx context.Context, actor identity.Actor, publicID string) (Detail, error) {
	err := db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		c, err := s.repo.LockByPublicID(ctx, tx, actor.TenantID, publicID)
		if err != nil {
			return ErrNotFound
		}
		if !actor.CanAccessBranch(c.BranchID) {
			return ErrBranchForbidden
		}
		return s.repo.SetStatus(ctx, tx, actor.TenantID, c.ID, StatusClosed)
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, actor, publicID)
}

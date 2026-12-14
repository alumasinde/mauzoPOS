package purchasing

import (
	"context"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/inventory"
)

// branchID resolves a branch public id without an access check (list filters
// scope the results themselves).
func (s *Service) branchID(ctx context.Context, tenantID uint64, pub string) (uint64, error) {
	return s.branches.BranchByPublicID(ctx, tenantID, pub)
}

// branch resolves a branch public id and enforces the actor's branch access.
func (s *Service) branch(ctx context.Context, actor identity.Actor, pub string) (uint64, error) {
	id, err := s.branches.BranchByPublicID(ctx, actor.TenantID, pub)
	if err != nil {
		return 0, err
	}
	if !actor.CanAccessBranch(id) {
		return 0, ErrBranchAccess
	}
	return id, nil
}

// resolveOrderItems validates order lines: stocked products, variant
// ownership, positive qty, no duplicate product+variant lines.
func (s *Service) resolveOrderItems(ctx context.Context, tenantID uint64, items []OrderItemInput) ([]POItem, error) {
	if len(items) == 0 {
		return nil, ErrNoItems
	}
	out := make([]POItem, 0, len(items))
	seen := map[string]bool{}
	for i, in := range items {
		field := func(f string) *httpx.Error {
			return httpx.ErrValidation.WithDetails(map[string]any{
				"items." + strconv.Itoa(i) + "." + f: "required or invalid",
			})
		}
		p, err := s.products.Get(ctx, tenantID, in.ProductID)
		if err != nil {
			return nil, field("product_id")
		}
		if p.Kind == catalog.KindService || !p.TrackStock {
			return nil, ErrNotStocked
		}
		var variantID *uint64
		name := p.Name
		if in.VariantID != "" {
			found := false
			for _, v := range p.Variants {
				if v.PublicID == in.VariantID {
					variantID = &v.ID
					name = p.Name + " — " + v.Name
					found = true
					break
				}
			}
			if !found {
				return nil, field("variant_id")
			}
		}
		key := p.PublicID + "|" + in.VariantID
		if seen[key] {
			return nil, ErrDuplicateItem
		}
		seen[key] = true
		qty, err := decimal.NewFromString(in.Qty)
		if err != nil || !qty.IsPositive() {
			return nil, field("qty")
		}
		cost := decimal.Zero
		if p.Cost != nil {
			cost = *p.Cost
		}
		if in.UnitCost != nil {
			c, err := decimal.NewFromString(*in.UnitCost)
			if err != nil || c.IsNegative() {
				return nil, field("unit_cost")
			}
			cost = c
		}
		out = append(out, POItem{
			TenantID: tenantID, ProductID: p.ID, VariantID: variantID,
			Name: name, SKU: p.SKU, Qty: qty, UnitCost: cost,
			Total: qty.Mul(cost),
		})
	}
	return out, nil
}

// orderTotals recomputes subtotal/total from the lines.
func orderTotals(items []POItem) (subtotal, total decimal.Decimal) {
	subtotal = decimal.Zero
	for _, it := range items {
		subtotal = subtotal.Add(it.Total)
	}
	return subtotal, subtotal
}

// CreateOrder stores a draft purchase order.
func (s *Service) CreateOrder(ctx context.Context, actor identity.Actor, in OrderInput) (PurchaseOrder, error) {
	branchID, err := s.branch(ctx, actor, in.BranchID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	supplierID, err := s.repo.SupplierIDByPublic(ctx, s.conn, actor.TenantID, in.SupplierID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	items, err := s.resolveOrderItems(ctx, actor.TenantID, in.Items)
	if err != nil {
		return PurchaseOrder{}, err
	}
	var expected *time.Time
	if in.ExpectedDate != nil {
		t, err := time.Parse("2006-01-02", *in.ExpectedDate)
		if err != nil {
			return PurchaseOrder{}, httpx.ErrValidation.WithDetails(map[string]any{"expected_date": "YYYY-MM-DD"})
		}
		expected = &t
	}
	o := PurchaseOrder{
		TenantID: actor.TenantID, BranchID: branchID, SupplierID: supplierID,
		PublicID: security.NewPublicID(), Status: PODraft,
		ExpectedDate: expected, Notes: in.Notes, CreatedBy: actor.ID,
		Items: items,
	}
	o.Subtotal, o.Total = orderTotals(items)
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		no, err := s.orders.NextCounter(ctx, tx, actor.TenantID, counterOrder)
		if err != nil {
			return err
		}
		o.OrderNo = no
		return s.orders.InsertOrder(ctx, tx, &o)
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, o.PublicID)
}

// UpdateOrder replaces a draft order's lines and notes.
func (s *Service) UpdateOrder(ctx context.Context, actor identity.Actor, publicID string, in OrderInput) (PurchaseOrder, error) {
	o, err := s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, publicID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if o.Status != PODraft {
		return PurchaseOrder{}, ErrNotDraft
	}
	if !actor.CanAccessBranch(o.BranchID) {
		return PurchaseOrder{}, ErrBranchAccess
	}
	items, err := s.resolveOrderItems(ctx, actor.TenantID, in.Items)
	if err != nil {
		return PurchaseOrder{}, err
	}
	var expected *time.Time
	if in.ExpectedDate != nil {
		t, err := time.Parse("2006-01-02", *in.ExpectedDate)
		if err != nil {
			return PurchaseOrder{}, httpx.ErrValidation.WithDetails(map[string]any{"expected_date": "YYYY-MM-DD"})
		}
		expected = &t
	}
	o.ExpectedDate, o.Notes, o.Items = expected, in.Notes, items
	o.Subtotal, o.Total = orderTotals(items)
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		return s.orders.ReplaceItems(ctx, tx, &o)
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, publicID)
}

// ApproveOrder moves a draft to approved — the stage a supplier would
// confirm against.
func (s *Service) ApproveOrder(ctx context.Context, actor identity.Actor, publicID string) (PurchaseOrder, error) {
	o, err := s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, publicID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if !actor.CanAccessBranch(o.BranchID) {
		return PurchaseOrder{}, ErrBranchAccess
	}
	if o.Status != PODraft {
		return PurchaseOrder{}, ErrNotApprovable
	}
	if len(o.Items) == 0 {
		return PurchaseOrder{}, ErrOrderEmpty
	}
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		return s.orders.ApproveOrder(ctx, tx, o.ID, actor.ID, time.Now())
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, publicID)
}

// CancelOrder voids a draft/approved order that has received nothing.
func (s *Service) CancelOrder(ctx context.Context, actor identity.Actor, publicID, reason string) (PurchaseOrder, error) {
	o, err := s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, publicID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if !actor.CanAccessBranch(o.BranchID) {
		return PurchaseOrder{}, ErrBranchAccess
	}
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		return s.orders.CancelOrder(ctx, tx, o.ID, reason, time.Now())
	})
	if err != nil {
		return PurchaseOrder{}, err
	}
	return s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, publicID)
}

// Orders lists purchase orders.
func (s *Service) Orders(ctx context.Context, actor identity.Actor, f ListOrdersFilter, pg httpx.Page) ([]PurchaseOrder, int, error) {
	if f.BranchID != 0 && !actor.CanAccessBranch(f.BranchID) {
		return nil, 0, ErrBranchAccess
	}
	return s.orders.ListOrders(ctx, actor.TenantID, f, pg)
}

// OrderByPublic returns one order with items.
func (s *Service) OrderByPublic(ctx context.Context, actor identity.Actor, publicID string) (PurchaseOrder, error) {
	o, err := s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, publicID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if !actor.CanAccessBranch(o.BranchID) {
		return PurchaseOrder{}, ErrBranchAccess
	}
	return o, nil
}

// ---- receiving ---------------------------------------------------------------

// Receive posts a GRN against an approved order: stock movements, received
// quantities and the order status all update inside one transaction.
func (s *Service) Receive(ctx context.Context, actor identity.Actor, orderPub string, in ReceiveInput) (GRN, error) {
	o, err := s.orders.OrderByPublic(ctx, s.conn, actor.TenantID, orderPub)
	if err != nil {
		return GRN{}, err
	}
	if !actor.CanAccessBranch(o.BranchID) {
		return GRN{}, ErrBranchAccess
	}
	if o.Status != POApproved && o.Status != POPartial {
		return GRN{}, ErrNotReceivable
	}
	if len(in.Items) == 0 {
		return GRN{}, ErrNoItems
	}

	g := GRN{
		TenantID: actor.TenantID, BranchID: o.BranchID, OrderID: o.ID,
		SupplierID: o.SupplierID, PublicID: security.NewPublicID(),
		Status: "posted", Note: in.Note, ReceivedAt: time.Now(), CreatedBy: actor.ID,
	}
	var stockItems []inventory.LineRequest
	g.Items, stockItems, err = receiveLines(actor.TenantID, &o, in)
	if err != nil {
		return GRN{}, err
	}

	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		no, err := s.orders.NextCounter(ctx, tx, actor.TenantID, counterGRN)
		if err != nil {
			return err
		}
		g.GRNNo = no
		if err := s.orders.InsertGRN(ctx, tx, &g); err != nil {
			return err
		}
		for _, it := range g.Items {
			if err := s.orders.AddReceived(ctx, tx, it.OrderItemID, it.Qty); err != nil {
				return err
			}
		}
		if err := s.stock.PostStockInTx(ctx, tx, actor.TenantID, actor.ID, o.BranchID,
			inventory.MoveReceive, "grn", g.PublicID, "", in.Note, stockItems, +1); err != nil {
			return err
		}
		return s.orders.RefreshOrderStatus(ctx, tx, o.ID)
	})
	if err != nil {
		return GRN{}, err
	}
	return s.orders.GRNByPublic(ctx, actor.TenantID, g.PublicID)
}

// receiveLines matches each incoming line to the order line (product+variant
// is unique per order), checks the remaining qty and builds both the GRN rows
// and the matching stock-in requests.
func receiveLines(tenantID uint64, o *PurchaseOrder, in ReceiveInput) ([]GRNItem, []inventory.LineRequest, error) {
	byKey := map[string]*POItem{}
	for i := range o.Items {
		it := &o.Items[i]
		var vp string
		if it.VariantPublicID != nil {
			vp = *it.VariantPublicID
		}
		byKey[it.ProductPublicID+"|"+vp] = it
	}
	var items []GRNItem
	stockItems := make([]inventory.LineRequest, 0, len(in.Items))
	for i, ri := range in.Items {
		field := func(f string) *httpx.Error {
			return httpx.ErrValidation.WithDetails(map[string]any{
				"items." + strconv.Itoa(i) + "." + f: "required or invalid",
			})
		}
		line, ok := byKey[ri.ProductID+"|"+ri.VariantID]
		if !ok {
			return nil, nil, field("product_id")
		}
		qty, err := decimal.NewFromString(ri.Qty)
		if err != nil || !qty.IsPositive() {
			return nil, nil, field("qty")
		}
		if qty.GreaterThan(line.Remaining()) {
			return nil, nil, ErrOverReceive
		}
		cost := line.UnitCost
		if ri.UnitCost != nil {
			c, err := decimal.NewFromString(*ri.UnitCost)
			if err != nil || c.IsNegative() {
				return nil, nil, field("unit_cost")
			}
			cost = c
		}
		var expiry *time.Time
		if ri.Expiry != nil {
			t, err := time.Parse("2006-01-02", *ri.Expiry)
			if err != nil {
				return nil, nil, field("expiry")
			}
			expiry = &t
		}
		items = append(items, GRNItem{
			TenantID: tenantID, OrderItemID: line.ID,
			ProductID: line.ProductID, VariantID: line.VariantID,
			BatchNo: ri.BatchNo, ExpiryDate: expiry, Qty: qty, UnitCost: cost,
		})
		costStr := cost.String()
		stockItems = append(stockItems, inventory.LineRequest{
			ProductID: ri.ProductID, VariantID: ri.VariantID, LocationID: ri.LocationID,
			BatchNo: ri.BatchNo, Expiry: ri.Expiry, Qty: ri.Qty, UnitCost: &costStr,
		})
	}
	return items, stockItems, nil
}

// GRNs lists goods received notes.
func (s *Service) GRNs(ctx context.Context, actor identity.Actor, f ListOrdersFilter, pg httpx.Page) ([]GRN, int, error) {
	if f.BranchID != 0 && !actor.CanAccessBranch(f.BranchID) {
		return nil, 0, ErrBranchAccess
	}
	return s.orders.ListGRNs(ctx, actor.TenantID, f, pg)
}

// GRNByPublic returns one GRN with items.
func (s *Service) GRNByPublic(ctx context.Context, actor identity.Actor, publicID string) (GRN, error) {
	g, err := s.orders.GRNByPublic(ctx, actor.TenantID, publicID)
	if err != nil {
		return GRN{}, err
	}
	if !actor.CanAccessBranch(g.BranchID) {
		return GRN{}, ErrBranchAccess
	}
	return g, nil
}

// ---- supplier returns ------------------------------------------------------------

// CreateReturn posts stock back to a supplier: a return document plus
// negative stock movements in one transaction.
func (s *Service) CreateReturn(ctx context.Context, actor identity.Actor, in ReturnInput) (SupplierReturn, error) {
	branchID, err := s.branch(ctx, actor, in.BranchID)
	if err != nil {
		return SupplierReturn{}, err
	}
	supplierID, err := s.repo.SupplierIDByPublic(ctx, s.conn, actor.TenantID, in.SupplierID)
	if err != nil {
		return SupplierReturn{}, err
	}
	if len(in.Items) == 0 {
		return SupplierReturn{}, ErrNoItems
	}
	ret := SupplierReturn{
		TenantID: actor.TenantID, BranchID: branchID, SupplierID: supplierID,
		PublicID: security.NewPublicID(), Status: "posted",
		Reason: in.Reason, CreatedBy: actor.ID,
	}
	stockItems, err := s.returnItems(ctx, actor.TenantID, in.Items, &ret)
	if err != nil {
		return SupplierReturn{}, err
	}
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		no, err := s.orders.NextCounter(ctx, tx, actor.TenantID, counterReturn)
		if err != nil {
			return err
		}
		ret.ReturnNo = no
		if err := s.orders.InsertReturn(ctx, tx, &ret); err != nil {
			return err
		}
		return s.stock.PostStockInTx(ctx, tx, actor.TenantID, actor.ID, branchID,
			MoveSupplierReturn, "supplier_return", ret.PublicID, in.Reason, "", stockItems, -1)
	})
	if err != nil {
		return SupplierReturn{}, err
	}
	return s.orders.ReturnByPublic(ctx, actor.TenantID, ret.PublicID)
}

// returnItems validates return lines against the catalog (stocked products,
// real variants, positive qty) and fills ret.Items/ret.Total, returning the
// matching stock-out requests.
func (s *Service) returnItems(ctx context.Context, tenantID uint64, items []ReturnItemInput, ret *SupplierReturn) ([]inventory.LineRequest, error) {
	stockItems := make([]inventory.LineRequest, 0, len(items))
	for i, ri := range items {
		field := func(f string) *httpx.Error {
			return httpx.ErrValidation.WithDetails(map[string]any{
				"items." + strconv.Itoa(i) + "." + f: "required or invalid",
			})
		}
		p, err := s.products.Get(ctx, tenantID, ri.ProductID)
		if err != nil {
			return nil, field("product_id")
		}
		if p.Kind == catalog.KindService || !p.TrackStock {
			return nil, ErrNotStocked
		}
		var variantID *uint64
		if ri.VariantID != "" {
			for _, v := range p.Variants {
				if v.PublicID == ri.VariantID {
					variantID = &v.ID
					break
				}
			}
			if variantID == nil {
				return nil, field("variant_id")
			}
		}
		qty, err := decimal.NewFromString(ri.Qty)
		if err != nil || !qty.IsPositive() {
			return nil, field("qty")
		}
		cost := decimal.Zero
		if p.Cost != nil {
			cost = *p.Cost
		}
		if ri.UnitCost != nil {
			c, err := decimal.NewFromString(*ri.UnitCost)
			if err != nil || c.IsNegative() {
				return nil, field("unit_cost")
			}
			cost = c
		}
		ret.Items = append(ret.Items, SupplierReturnItem{
			ProductID: p.ID, VariantID: variantID,
			BatchNo: ri.BatchNo, Qty: qty, UnitCost: cost,
		})
		ret.Total = ret.Total.Add(qty.Mul(cost))
		costStr := cost.String()
		stockItems = append(stockItems, inventory.LineRequest{
			ProductID: ri.ProductID, VariantID: ri.VariantID, LocationID: ri.LocationID,
			BatchNo: ri.BatchNo, Qty: ri.Qty, UnitCost: &costStr,
		})
	}
	return stockItems, nil
}

// Returns lists supplier returns.
func (s *Service) Returns(ctx context.Context, actor identity.Actor, f ListOrdersFilter, pg httpx.Page) ([]SupplierReturn, int, error) {
	if f.BranchID != 0 && !actor.CanAccessBranch(f.BranchID) {
		return nil, 0, ErrBranchAccess
	}
	return s.orders.ListReturns(ctx, actor.TenantID, f, pg)
}

// ReturnByPublic returns one supplier return with items.
func (s *Service) ReturnByPublic(ctx context.Context, actor identity.Actor, publicID string) (SupplierReturn, error) {
	ret, err := s.orders.ReturnByPublic(ctx, actor.TenantID, publicID)
	if err != nil {
		return SupplierReturn{}, err
	}
	if !actor.CanAccessBranch(ret.BranchID) {
		return SupplierReturn{}, ErrBranchAccess
	}
	return ret, nil
}

package delivery

import (
	"context"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/customers"
)

// Sentinel errors.
var (
	ErrNotFound        = httpx.ErrNotFound
	ErrBadTransition   = httpx.NewError(422, "invalid_status", "That status change is not allowed.")
	ErrBranchForbidden = httpx.NewError(403, "branch_forbidden", "You cannot act on this branch.")
)

// Service owns delivery-order rules.
type Service struct {
	conn      *sqlx.DB
	repo      *Repo
	customers *customers.Repo
}

// NewService builds a Service.
func NewService(conn *sqlx.DB, repo *Repo, customers *customers.Repo) *Service {
	return &Service{conn: conn, repo: repo, customers: customers}
}

// Request is POST/PATCH /t/deliveries input.
type Request struct {
	SaleID     string `json:"sale_id"`     // public id, optional
	CustomerID string `json:"customer_id"` // public id, optional
	Address    string `json:"address"`
	Phone      string `json:"phone"`
	RiderName  string `json:"rider_name"`
	RiderPhone string `json:"rider_phone"`
	Fee        string `json:"fee"`
	Note       string `json:"note"`
}

// List returns orders visible to the actor's branch scope (nil = all).
func (s *Service) List(ctx context.Context, tenantID uint64, status string, branchIDs []uint64) ([]Order, error) {
	return s.repo.List(ctx, tenantID, status, branchIDs, 200)
}

// Get loads one order, enforcing the actor's branch access.
func (s *Service) Get(ctx context.Context, actor identity.Actor, publicID string) (Order, error) {
	o, err := s.repo.ByPublicID(ctx, actor.TenantID, publicID)
	if err != nil {
		return Order{}, ErrNotFound
	}
	if !actor.CanAccessBranch(o.BranchID) {
		return Order{}, ErrBranchForbidden
	}
	return o, nil
}

// Create registers a delivery order on the actor's branch.
func (s *Service) Create(ctx context.Context, actor identity.Actor, branchID uint64, req Request) (Order, error) {
	fields := map[string]any{}
	o := Order{
		TenantID: actor.TenantID, PublicID: security.NewPublicID(), BranchID: branchID,
		Address: strings.TrimSpace(req.Address), Phone: strings.TrimSpace(req.Phone),
		RiderName: strings.TrimSpace(req.RiderName), RiderPhone: strings.TrimSpace(req.RiderPhone),
		Status: StatusPending, Note: strings.TrimSpace(req.Note), CreatedBy: actor.ID,
		Fee: decimal.Zero,
	}
	if o.Address == "" {
		fields["address"] = "required"
	}
	if req.Fee != "" {
		f, err := decimal.NewFromString(req.Fee)
		if err != nil || f.IsNegative() {
			fields["fee"] = "invalid"
		} else {
			o.Fee = f
		}
	}
	if len(fields) > 0 {
		return Order{}, httpx.ErrValidation.WithDetails(fields)
	}
	if req.SaleID != "" {
		id, err := s.repo.SaleIDByPublic(ctx, actor.TenantID, req.SaleID)
		if err != nil {
			return Order{}, httpx.ErrValidation.WithDetails(map[string]any{"sale_id": "invalid"})
		}
		o.SaleID = &id
	}
	if req.CustomerID != "" {
		c, err := s.customers.ByPublicID(ctx, actor.TenantID, req.CustomerID)
		if err != nil {
			return Order{}, httpx.ErrValidation.WithDetails(map[string]any{"customer_id": "invalid"})
		}
		o.CustomerID = &c.ID
	}
	if err := s.repo.Create(ctx, &o); err != nil {
		return Order{}, err
	}
	return s.repo.ByPublicID(ctx, actor.TenantID, o.PublicID)
}

// UpdateRequest is PATCH /t/deliveries/{id} input. Nil fields are unchanged.
type UpdateRequest struct {
	Request
	Status *string `json:"status"`
}

// Update edits an order and moves its status along the allowed transitions.
func (s *Service) Update(ctx context.Context, actor identity.Actor, publicID string, req UpdateRequest) (Order, error) {
	o, err := s.repo.ByPublicID(ctx, actor.TenantID, publicID)
	if err != nil {
		return Order{}, ErrNotFound
	}
	if !actor.CanAccessBranch(o.BranchID) {
		return Order{}, ErrBranchForbidden
	}
	if v := strings.TrimSpace(req.Address); v != "" {
		o.Address = v
	}
	if v := strings.TrimSpace(req.Phone); v != "" {
		o.Phone = v
	}
	if v := strings.TrimSpace(req.RiderName); v != "" {
		o.RiderName = v
	}
	if v := strings.TrimSpace(req.RiderPhone); v != "" {
		o.RiderPhone = v
	}
	if v := strings.TrimSpace(req.Note); v != "" {
		o.Note = v
	}
	if req.Fee != "" {
		f, err := decimal.NewFromString(req.Fee)
		if err != nil || f.IsNegative() {
			return Order{}, httpx.ErrValidation.WithDetails(map[string]any{"fee": "invalid"})
		}
		o.Fee = f
	}
	if req.Status != nil && *req.Status != o.Status {
		if !transitions[o.Status][*req.Status] {
			return Order{}, ErrBadTransition
		}
		now := time.Now()
		switch *req.Status {
		case StatusDispatched:
			o.DispatchedAt = &now
		case StatusDelivered:
			o.DeliveredAt = &now
		}
		o.Status = *req.Status
	}
	if err := s.repo.Update(ctx, &o); err != nil {
		return Order{}, err
	}
	return s.repo.ByPublicID(ctx, actor.TenantID, publicID)
}

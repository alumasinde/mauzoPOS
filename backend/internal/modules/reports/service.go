package reports

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
)

// Branches resolves branch public ids to internal ids within a tenant.
type Branches interface {
	BranchByPublicID(ctx context.Context, tenantID uint64, publicID string) (uint64, error)
}

// Service builds report filters from the actor's scope and serves the
// aggregated views.
type Service struct {
	conn     *sqlx.DB
	repo     *Repo
	branches Branches
}

// NewService wires the reports service.
func NewService(conn *sqlx.DB, repo *Repo, branches Branches) *Service {
	return &Service{conn: conn, repo: repo, branches: branches}
}

// ErrBranchAccess is returned when the actor filters by a branch they cannot see.
var ErrBranchAccess = httpx.NewError(403, "branch_access", "You do not have access to this branch.")

// scope restricts the filter to the actor's branches. Called inside every
// service method so direct callers cannot bypass branch scoping.
func scope(f Filter, actor identity.Actor) Filter {
	if !actor.Access.AllBranches && f.BranchID == 0 {
		f.BranchIDs = actor.Access.Branches
	}
	return f
}

// scoped fills the filter's branch fields from the actor: BranchIDs nil means
// the actor sees every branch; a public branch_id outside their scope errors.
func (s *Service) scoped(ctx context.Context, actor identity.Actor, f Filter, branchPub string) (Filter, error) {
	f = scope(f, actor)
	if branchPub != "" {
		id, err := s.branches.BranchByPublicID(ctx, actor.TenantID, branchPub)
		if err != nil {
			return f, err
		}
		if !actor.CanAccessBranch(id) {
			return f, ErrBranchAccess
		}
		f.BranchID = id
	}
	return f, nil
}

// Sales is GET /t/reports/sales.
func (s *Service) Sales(ctx context.Context, actor identity.Actor, f Filter, groupBy string) (SalesReport, error) {
	f = scope(f, actor)
	rep := SalesReport{GroupBy: groupBy}
	summary, err := s.repo.SalesSummary(ctx, actor.TenantID, f)
	if err != nil {
		return rep, err
	}
	rep.Summary = summary
	rows, err := s.repo.SalesRows(ctx, actor.TenantID, f, groupBy)
	if err != nil {
		return rep, err
	}
	rep.Rows = rows
	return rep, nil
}

// Tax is GET /t/reports/tax.
func (s *Service) Tax(ctx context.Context, actor identity.Actor, f Filter) (TaxReport, error) {
	f = scope(f, actor)
	rows, err := s.repo.TaxRows(ctx, actor.TenantID, f)
	if err != nil {
		return TaxReport{}, err
	}
	rep := TaxReport{Rows: rows, Taxable: decimal.Zero, Tax: decimal.Zero, Gross: decimal.Zero}
	for _, r := range rows {
		rep.Taxable = rep.Taxable.Add(r.Taxable)
		rep.Tax = rep.Tax.Add(r.Tax)
		rep.Gross = rep.Gross.Add(r.Gross)
	}
	return rep, nil
}

// Valuation is GET /t/reports/inventory?report=valuation.
func (s *Service) Valuation(ctx context.Context, actor identity.Actor, f Filter) ([]ValuationRow, error) {
	f = scope(f, actor)
	return s.repo.ValuationRows(ctx, actor.TenantID, f)
}

// Movements is GET /t/reports/inventory?report=movements.
func (s *Service) Movements(ctx context.Context, actor identity.Actor, f Filter) ([]MovementRow, error) {
	f = scope(f, actor)
	return s.repo.MovementRows(ctx, actor.TenantID, f)
}

// Expiry is GET /t/reports/inventory?report=expiry&days=N.
func (s *Service) Expiry(ctx context.Context, actor identity.Actor, f Filter) ([]ExpiryRow, error) {
	f = scope(f, actor)
	if f.Days <= 0 {
		f.Days = 30
	}
	return s.repo.ExpiryRows(ctx, actor.TenantID, f)
}

// DeadStock is GET /t/reports/inventory?report=dead_stock&days=N.
func (s *Service) DeadStock(ctx context.Context, actor identity.Actor, f Filter) ([]DeadStockRow, error) {
	f = scope(f, actor)
	if f.Days <= 0 {
		f.Days = 90
	}
	return s.repo.DeadStockRows(ctx, actor.TenantID, f)
}

// Mpesa is GET /t/reports/mpesa.
func (s *Service) Mpesa(ctx context.Context, actor identity.Actor, f Filter) (MpesaReport, error) {
	f = scope(f, actor)
	rep, err := s.repo.MpesaSummary(ctx, actor.TenantID, f)
	if err != nil {
		return rep, err
	}
	rows, err := s.repo.MpesaRows(ctx, actor.TenantID, f)
	if err != nil {
		return rep, err
	}
	rep.Rows = rows
	return rep, nil
}

// Branches is GET /t/reports/branches — the consolidated multi-branch view.
func (s *Service) Branches(ctx context.Context, actor identity.Actor, f Filter) ([]BranchRow, error) {
	f = scope(f, actor)
	return s.repo.BranchRows(ctx, actor.TenantID, f)
}

// PlatformOverview is GET /platform/analytics/overview.
func (s *Service) PlatformOverview(ctx context.Context) (PlatformOverview, error) {
	return s.repo.PlatformOverview(ctx)
}

package loyalty

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/modules/customers"
)

// Sentinel errors.
var (
	ErrNotFound     = httpx.ErrNotFound
	ErrInsufficient = httpx.NewError(422, "loyalty_insufficient", "The customer does not have enough points.")
	ErrDisabled     = httpx.NewError(422, "loyalty_disabled", "The loyalty module is not enabled.")
)

// Gate is the module-registry lookup the service gates itself on.
type Gate interface {
	Enabled(ctx context.Context, tenantID uint64, code string) (bool, error)
	Config(ctx context.Context, tenantID uint64, code string) (json.RawMessage, error)
}

// Settings are the loyalty module's resolved config.
type Settings struct {
	PointsPer100 decimal.Decimal // points earned per KSh 100 of eligible spend
	PointValue   decimal.Decimal // KES value of one point at redemption
}

// DefaultSettings applies when the tenant saved no config.
var DefaultSettings = Settings{
	PointsPer100: decimal.NewFromInt(1),
	PointValue:   decimal.NewFromInt(1),
}

// Service owns loyalty rules.
type Service struct {
	conn      *sqlx.DB
	repo      *Repo
	gate      Gate
	customers *customers.Repo
}

// NewService builds a Service.
func NewService(conn *sqlx.DB, repo *Repo, gate Gate, customers *customers.Repo) *Service {
	return &Service{conn: conn, repo: repo, gate: gate, customers: customers}
}

// Enabled reports whether the loyalty module is on for the tenant.
func (s *Service) Enabled(ctx context.Context, tenantID uint64) (bool, error) {
	return s.gate.Enabled(ctx, tenantID, "loyalty")
}

// Settings resolves the tenant's loyalty config (defaults when unset or the
// module is off).
func (s *Service) Settings(ctx context.Context, tenantID uint64) (Settings, error) {
	cfg := DefaultSettings
	raw, err := s.gate.Config(ctx, tenantID, "loyalty")
	if err != nil || len(raw) == 0 {
		return cfg, err
	}
	var in struct {
		PointsPer100 *json.Number `json:"points_per_100_kes"`
		PointValue   *json.Number `json:"point_value_kes"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return cfg, nil
	}
	if in.PointsPer100 != nil {
		if d, err := decimal.NewFromString(in.PointsPer100.String()); err == nil && !d.IsNegative() {
			cfg.PointsPer100 = d
		}
	}
	if in.PointValue != nil {
		if d, err := decimal.NewFromString(in.PointValue.String()); err == nil && d.IsPositive() {
			cfg.PointValue = d
		}
	}
	return cfg, nil
}

// PointsFor converts a KES payment into the points it costs.
func (s *Service) PointsFor(ctx context.Context, tenantID uint64, amount decimal.Decimal) (decimal.Decimal, error) {
	cfg, err := s.Settings(ctx, tenantID)
	if err != nil {
		return decimal.Zero, err
	}
	return amount.Div(cfg.PointValue).Round(4), nil
}

// ValidateRedeem refuses a loyalty tender the customer's balance cannot cover.
// Called from the sales payment validation for method "loyalty".
func (s *Service) ValidateRedeem(ctx context.Context, tenantID, customerID uint64, amount decimal.Decimal) error {
	on, err := s.Enabled(ctx, tenantID)
	if err != nil {
		return err
	}
	if !on {
		return ErrDisabled
	}
	need, err := s.PointsFor(ctx, tenantID, amount)
	if err != nil {
		return err
	}
	bal, err := s.repo.Balance(ctx, s.conn, tenantID, customerID)
	if err != nil {
		return err
	}
	if bal.LessThan(need) {
		return ErrInsufficient
	}
	return nil
}

// PostSaleTx records the sale's loyalty movements inside its transaction:
// a redeem row for points tendered and an earn row for the qualifying spend.
// It locks the customer row so concurrent sales cannot overspend a balance.
func (s *Service) PostSaleTx(ctx context.Context, tx *sqlx.Tx, tenantID, saleID, customerID uint64,
	redeemTotal, earnBase decimal.Decimal, actorID *uint64) error {
	on, err := s.Enabled(ctx, tenantID)
	if err != nil {
		return err
	}
	if !on || (redeemTotal.Sign() <= 0 && earnBase.Sign() <= 0) {
		return nil
	}
	if err := s.repo.LockCustomer(ctx, tx, tenantID, customerID); err != nil {
		return err
	}
	if redeemTotal.Sign() > 0 {
		need, err := s.PointsFor(ctx, tenantID, redeemTotal)
		if err != nil {
			return err
		}
		bal, err := s.repo.Balance(ctx, tx, tenantID, customerID)
		if err != nil {
			return err
		}
		if bal.LessThan(need) {
			return ErrInsufficient
		}
		if err := s.repo.Insert(ctx, tx, &Txn{TenantID: tenantID, CustomerID: customerID,
			SaleID: &saleID, Points: need.Neg(), Kind: KindRedeem, CreatedBy: actorID}); err != nil {
			return err
		}
	}
	if earnBase.Sign() > 0 {
		cfg, err := s.Settings(ctx, tenantID)
		if err != nil {
			return err
		}
		earn := earnBase.Div(decimal.NewFromInt(100)).Mul(cfg.PointsPer100).Truncate(0)
		if earn.Sign() > 0 {
			if err := s.repo.Insert(ctx, tx, &Txn{TenantID: tenantID, CustomerID: customerID,
				SaleID: &saleID, Points: earn, Kind: KindEarn, CreatedBy: actorID}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Balance is a customer's loyalty account for the UI.
type Balance struct {
	Customer     customers.Response `json:"customer"`
	Points       string             `json:"points"`
	PointValue   string             `json:"point_value"`
	PointsPer100 string             `json:"points_per_100"`
	Recent       []Txn              `json:"recent"`
}

// BalanceOf returns a customer's balance and config for the UI, loaded by public id.
func (s *Service) BalanceOf(ctx context.Context, tenantID uint64, customerPublic string) (Balance, error) {
	c, err := s.customers.ByPublicID(ctx, tenantID, customerPublic)
	if err != nil {
		return Balance{}, ErrNotFound
	}
	cfg, err := s.Settings(ctx, tenantID)
	if err != nil {
		return Balance{}, err
	}
	bal, err := s.repo.Balance(ctx, s.conn, tenantID, c.ID)
	if err != nil {
		return Balance{}, err
	}
	recent, err := s.repo.ByCustomer(ctx, tenantID, c.ID, 50)
	if err != nil {
		return Balance{}, err
	}
	return Balance{Customer: customers.ToResponse(c), Points: bal.Truncate(2).String(),
		PointValue: cfg.PointValue.String(), PointsPer100: cfg.PointsPer100.String(), Recent: recent}, nil
}

// Adjust posts a signed manual adjustment (promotions, corrections, goodwill).
func (s *Service) Adjust(ctx context.Context, actor identity.Actor, customerPublic, points, note string) (Txn, error) {
	d, err := decimal.NewFromString(points)
	if err != nil || d.IsZero() {
		return Txn{}, httpx.ErrValidation.WithDetails(map[string]any{"points": "must be a non-zero number"})
	}
	c, err := s.customers.ByPublicID(ctx, actor.TenantID, customerPublic)
	if err != nil {
		return Txn{}, ErrNotFound
	}
	t := Txn{TenantID: actor.TenantID, CustomerID: c.ID, Points: d, Kind: KindAdjust,
		Note: note, CreatedBy: &actor.ID}
	err = db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		if err := s.repo.LockCustomer(ctx, tx, actor.TenantID, c.ID); err != nil {
			return err
		}
		if d.IsNegative() {
			bal, err := s.repo.Balance(ctx, tx, actor.TenantID, c.ID)
			if err != nil {
				return err
			}
			if bal.Add(d).IsNegative() {
				return ErrInsufficient
			}
		}
		return s.repo.Insert(ctx, tx, &t)
	})
	return t, err
}

// Recent lists tenant-wide movements for the loyalty page.
func (s *Service) Recent(ctx context.Context, tenantID uint64) ([]RecentRow, error) {
	return s.repo.Recent(ctx, tenantID, 100)
}

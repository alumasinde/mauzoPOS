// Package liquor enforces age-restricted sales at the till: a sale containing
// products (or whole categories) with a minimum age needs the cashier's age
// attestation, and licensed hours from module config gate when such items may
// be sold at all. There are no routes of its own - enforcement runs inside
// sales.Complete via the AgeGate binding; min_age lives on catalog rows.
package liquor

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/httpx"
	"mauzo/internal/modules/sales"
)

// Sentinel errors surfaced through sales.Complete.
var (
	ErrAgeVerification = httpx.NewError(422, "age_verification_required",
		"This sale includes age-restricted items - confirm the buyer's age.")
	ErrLicenceHours = httpx.NewError(422, "outside_licence_hours",
		"Age-restricted items can only be sold within licensed hours.")
)

// Gate is the module-registry lookup gating enforcement.
type Gate interface {
	Enabled(ctx context.Context, tenantID uint64, code string) (bool, error)
	Config(ctx context.Context, tenantID uint64, code string) (json.RawMessage, error)
}

// Service implements sales.AgeGate.
type Service struct {
	conn *sqlx.DB
	gate Gate
}

// NewService builds a Service.
func NewService(conn *sqlx.DB, gate Gate) *Service { return &Service{conn: conn, gate: gate} }

// eat is the trading timezone (Kenya). Loaded once; falls back to fixed UTC+3.
var eat = func() *time.Location {
	l, err := time.LoadLocation("Africa/Nairobi")
	if err != nil {
		return time.FixedZone("EAT", 3*60*60)
	}
	return l
}()

// Check refuses a restricted sale without the age attestation or outside the
// configured licence window. A disabled liquor module means no restriction.
func (s *Service) Check(ctx context.Context, in sales.AgeCheckInput) error {
	on, err := s.gate.Enabled(ctx, in.TenantID, "liquor")
	if err != nil || !on {
		return err
	}
	maxAge, err := s.maxMinAge(ctx, in)
	if err != nil || maxAge == 0 {
		return err
	}
	if !in.Verified {
		return ErrAgeVerification
	}
	return s.withinLicence(ctx, in)
}

// maxMinAge is the strictest restriction across the cart: a product's own
// min_age wins; otherwise its category's applies.
func (s *Service) maxMinAge(ctx context.Context, in sales.AgeCheckInput) (int, error) {
	cats := map[uint64]bool{}
	highest := 0
	for _, it := range in.Items {
		if it.MinAge != nil && *it.MinAge > highest {
			highest = *it.MinAge
		} else if it.MinAge == nil && it.CategoryID != 0 {
			cats[it.CategoryID] = true
		}
	}
	for id := range cats {
		var v *int
		err := s.conn.GetContext(ctx, &v,
			`SELECT min_age FROM categories WHERE tenant_id = ? AND id = ?`, in.TenantID, id)
		if err == nil && v != nil && *v > highest {
			highest = *v
		}
	}
	return highest, nil
}

// withinLicence enforces the configured licence window when both times parse.
// A window past midnight (17:00-02:00) wraps.
func (s *Service) withinLicence(ctx context.Context, in sales.AgeCheckInput) error {
	raw, err := s.gate.Config(ctx, in.TenantID, "liquor")
	if err != nil || len(raw) == 0 {
		return err
	}
	var cfg struct {
		Open  string `json:"licence_open"`
		Close string `json:"licence_close"`
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.Open == "" || cfg.Close == "" {
		return nil
	}
	open, err1 := time.Parse("15:04", cfg.Open)
	closeT, err2 := time.Parse("15:04", cfg.Close)
	if err1 != nil || err2 != nil {
		return nil // bad config never blocks a sale
	}
	at := in.SoldAt.In(eat)
	cur := at.Hour()*60 + at.Minute()
	o := open.Hour()*60 + open.Minute()
	c := closeT.Hour()*60 + closeT.Minute()
	inside := false
	if o <= c {
		inside = cur >= o && cur < c
	} else {
		inside = cur >= o || cur < c
	}
	if !inside {
		return ErrLicenceHours
	}
	return nil
}

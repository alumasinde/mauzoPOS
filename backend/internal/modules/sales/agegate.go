package sales

import (
	"context"
	"time"
)

// AgeItem is one resolved line's age-restriction inputs for the liquor gate:
// the product's own min_age plus its category's (fetched lazily by the gate).
type AgeItem struct {
	ProductID  uint64
	CategoryID uint64
	MinAge     *int
}

// AgeCheckInput is what the liquor module needs to decide a sale.
type AgeCheckInput struct {
	TenantID uint64
	BranchID uint64
	SoldAt   time.Time
	Verified bool
	Items    []AgeItem
}

// AgeGate enforces age-restriction and licence-hours rules; bound by the
// container when the liquor module exists. A nil gate means no enforcement.
type AgeGate interface {
	Check(ctx context.Context, in AgeCheckInput) error
}

// BindAgeGate wires the liquor module's checker (container wiring).
func (s *Service) BindAgeGate(g AgeGate) { s.ageGate = g }

// checkAge runs the liquor gate for an online sale: age-restricted lines must
// carry the cashier's attestation. An offline upload already happened at the
// till, so it is recorded rather than refused.
func (s *Service) checkAge(ctx context.Context, in CompleteInput, lines []line) error {
	if s.ageGate == nil || in.Offline {
		return nil
	}
	return s.ageGate.Check(ctx, ageCheckInput(in, lines))
}

// ageCheckInput projects the resolved lines into the gate's input shape.
func ageCheckInput(in CompleteInput, lines []line) AgeCheckInput {
	out := AgeCheckInput{TenantID: in.TenantID, BranchID: in.BranchID,
		SoldAt: in.SoldAt, Verified: in.AgeVerified}
	for _, l := range lines {
		var cat uint64
		if l.product.CategoryID != nil {
			cat = *l.product.CategoryID
		}
		out.Items = append(out.Items, AgeItem{ProductID: l.product.ID, CategoryID: cat, MinAge: l.product.MinAge})
	}
	return out
}

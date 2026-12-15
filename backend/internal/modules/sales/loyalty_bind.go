package sales

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// Loyalty handles points tendered and earned on a sale. Bound by the
// container; a nil loyalty means the module is not installed and the
// "loyalty" tender is refused by checkMethods.
type Loyalty interface {
	// Enabled reports whether the tenant has the loyalty module on.
	Enabled(ctx context.Context, tenantID uint64) (bool, error)
	// ValidateRedeem refuses a points tender the balance cannot cover.
	ValidateRedeem(ctx context.Context, tenantID, customerID uint64, amount decimal.Decimal) error
	// PostSaleTx records earn/redeem movements inside the sale transaction.
	PostSaleTx(ctx context.Context, tx *sqlx.Tx, tenantID, saleID, customerID uint64,
		redeemTotal, earnBase decimal.Decimal, actorID *uint64) error
}

// BindLoyalty wires the loyalty module (container wiring).
func (s *Service) BindLoyalty(l Loyalty) { s.loyalty = l }

// loyaltyAmounts splits the payment rows into the KES tendered in points and
// the base that still earns points (everything not paid with points).
func loyaltyAmounts(payments []SalePayment, total decimal.Decimal) (redeem, earnBase decimal.Decimal) {
	for _, p := range payments {
		if p.Method == "loyalty" {
			redeem = redeem.Add(p.Amount)
		}
	}
	earnBase = total.Sub(redeem)
	if earnBase.Sign() < 0 {
		earnBase = decimal.Zero
	}
	return redeem, earnBase
}

package loyalty

import (
	"time"

	"github.com/shopspring/decimal"
)

// Transaction kinds.
const (
	KindEarn   = "earn"
	KindRedeem = "redeem"
	KindAdjust = "adjust"
)

// Txn is one signed point movement; a customer's balance is the running sum.
type Txn struct {
	ID         uint64          `db:"id" json:"id"`
	TenantID   uint64          `db:"tenant_id" json:"tenant_id"`
	CustomerID uint64          `db:"customer_id" json:"customer_id"`
	SaleID     *uint64         `db:"sale_id" json:"sale_id"`
	Points     decimal.Decimal `db:"points" json:"points"` // signed
	Kind       string          `db:"kind" json:"kind"`
	Note       string          `db:"note" json:"note"`
	CreatedBy  *uint64         `db:"created_by" json:"created_by"`
	CreatedAt  time.Time       `db:"created_at" json:"created_at"`
}

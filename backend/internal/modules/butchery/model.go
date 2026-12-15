package butchery

import (
	"time"

	"github.com/shopspring/decimal"
)

// Carcass statuses.
const (
	StatusOpen   = "open"
	StatusClosed = "closed"
)

// Carcass is a registered bulk-meat source (whole carcass, side, quarter).
type Carcass struct {
	ID         uint64          `db:"id" json:"id"`
	TenantID   uint64          `db:"tenant_id" json:"tenant_id"`
	PublicID   string          `db:"public_id" json:"public_id"`
	BranchID   uint64          `db:"branch_id" json:"branch_id"`
	ProductID  uint64          `db:"product_id" json:"product_id"`
	SupplierID *uint64         `db:"supplier_id" json:"supplier_id"`
	RefNo      string          `db:"ref_no" json:"ref_no"`
	WeightKg   decimal.Decimal `db:"weight_kg" json:"weight_kg"`
	Cost       decimal.Decimal `db:"cost" json:"cost"`
	Status     string          `db:"status" json:"status"`
	Note       string          `db:"note" json:"note"`
	ReceivedBy uint64          `db:"received_by" json:"received_by"`
	CreatedAt  time.Time       `db:"created_at" json:"created_at"`

	// Hydrated for display.
	ProductName  *string          `db:"product_name" json:"product_name"`
	ProductSKU   *string          `db:"product_sku" json:"product_sku"`
	SupplierName *string          `db:"supplier_name" json:"supplier_name"`
	UsedKg       *decimal.Decimal `db:"used_kg" json:"used_kg"`
}

// Breakdown is one cut produced from a carcass.
type Breakdown struct {
	ID          uint64           `db:"id" json:"id"`
	TenantID    uint64           `db:"tenant_id" json:"tenant_id"`
	CarcassID   uint64           `db:"carcass_id" json:"carcass_id"`
	ProductID   uint64           `db:"product_id" json:"product_id"`
	QtyKg       decimal.Decimal  `db:"qty_kg" json:"qty_kg"`
	ExpectedPct *decimal.Decimal `db:"expected_pct" json:"expected_pct"`
	Note        string           `db:"note" json:"note"`
	CreatedBy   uint64           `db:"created_by" json:"created_by"`
	CreatedAt   time.Time        `db:"created_at" json:"created_at"`

	// Hydrated for display.
	ProductName *string `db:"product_name" json:"product_name"`
	ProductSKU  *string `db:"product_sku" json:"product_sku"`
}

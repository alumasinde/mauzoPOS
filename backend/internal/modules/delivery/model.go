package delivery

import (
	"time"

	"github.com/shopspring/decimal"
)

// Order statuses and the transitions allowed between them.
const (
	StatusPending    = "pending"
	StatusDispatched = "dispatched"
	StatusDelivered  = "delivered"
	StatusFailed     = "failed"
	StatusCancelled  = "cancelled"
)

// transitions maps each status to the statuses it may move to.
var transitions = map[string]map[string]bool{
	StatusPending:    {StatusDispatched: true, StatusCancelled: true},
	StatusDispatched: {StatusDelivered: true, StatusFailed: true, StatusCancelled: true},
	StatusFailed:     {StatusDispatched: true, StatusCancelled: true},
	StatusDelivered:  {},
	StatusCancelled:  {},
}

// Order is a delivery run, optionally attached to a sale.
type Order struct {
	ID           uint64          `db:"id" json:"id"`
	TenantID     uint64          `db:"tenant_id" json:"tenant_id"`
	PublicID     string          `db:"public_id" json:"public_id"`
	BranchID     uint64          `db:"branch_id" json:"branch_id"`
	SaleID       *uint64         `db:"sale_id" json:"sale_id"`
	CustomerID   *uint64         `db:"customer_id" json:"customer_id"`
	Address      string          `db:"address" json:"address"`
	Phone        string          `db:"phone" json:"phone"`
	RiderName    string          `db:"rider_name" json:"rider_name"`
	RiderPhone   string          `db:"rider_phone" json:"rider_phone"`
	Fee          decimal.Decimal `db:"fee" json:"fee"`
	Status       string          `db:"status" json:"status"`
	Note         string          `db:"note" json:"note"`
	CreatedBy    uint64          `db:"created_by" json:"created_by"`
	CreatedAt    time.Time       `db:"created_at" json:"created_at"`
	DispatchedAt *time.Time      `db:"dispatched_at" json:"dispatched_at"`
	DeliveredAt  *time.Time      `db:"delivered_at" json:"delivered_at"`

	// Hydrated for display.
	CustomerName *string `db:"customer_name" json:"customer_name"`
	SalePublic   *string `db:"sale_public" json:"sale_public"`
	SaleTotal    *string `db:"sale_total" json:"sale_total"`
}

// Package purchasing owns suppliers, purchase orders, goods received notes,
// supplier returns, and supplier invoices & payments.
package purchasing

import (
	"time"

	"github.com/shopspring/decimal"
)

// Purchase order statuses.
const (
	PODraft     = "draft"
	POApproved  = "approved"
	POPartial   = "partially_received"
	POReceived  = "received"
	POCancelled = "cancelled"
)

// Supplier statuses.
const (
	SupplierActive   = "active"
	SupplierArchived = "archived"
)

// Invoice statuses.
const (
	InvUnpaid  = "unpaid"
	InvPartial = "partial"
	InvPaid    = "paid"
	InvVoided  = "voided"
)

// MoveSupplierReturn is the stock ledger kind written for supplier returns
// (inbound receives reuse inventory.MoveReceive).
const MoveSupplierReturn = "supplier_return"

// Counter names in tenant_counters.
const (
	counterOrder   = "purchase_order"
	counterGRN     = "grn"
	counterReturn  = "supplier_return"
	counterPayment = "supplier_payment"
)

// Supplier is a vendor the tenant buys stock from.
type Supplier struct {
	ID           uint64    `db:"id" json:"-"`
	TenantID     uint64    `db:"tenant_id" json:"-"`
	PublicID     string    `db:"public_id" json:"id"`
	Code         string    `db:"code" json:"code"`
	Name         string    `db:"name" json:"name"`
	ContactName  string    `db:"contact_name" json:"contact_name"`
	Phone        string    `db:"phone" json:"phone"`
	Email        string    `db:"email" json:"email"`
	KraPin       string    `db:"kra_pin" json:"kra_pin"`
	Address      string    `db:"address" json:"address"`
	PaymentTerms string    `db:"payment_terms" json:"payment_terms"`
	Notes        *string   `db:"notes" json:"notes"`
	Status       string    `db:"status" json:"status"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at" json:"-"`

	// Hydrated balance summary on reads.
	Invoiced     decimal.Decimal `db:"invoiced" json:"invoiced"`
	Paid         decimal.Decimal `db:"paid" json:"paid"`
	ReturnCredit decimal.Decimal `db:"return_credit" json:"return_credit"`
	Balance      decimal.Decimal `db:"balance" json:"balance"`
}

// PurchaseOrder is a replenishment request to a supplier for one branch.
type PurchaseOrder struct {
	ID           uint64          `db:"id" json:"-"`
	TenantID     uint64          `db:"tenant_id" json:"-"`
	BranchID     uint64          `db:"branch_id" json:"-"`
	SupplierID   uint64          `db:"supplier_id" json:"-"`
	PublicID     string          `db:"public_id" json:"id"`
	OrderNo      uint64          `db:"order_no" json:"order_no"`
	Status       string          `db:"status" json:"status"`
	ExpectedDate *time.Time      `db:"expected_date" json:"expected_date"`
	Subtotal     decimal.Decimal `db:"subtotal" json:"subtotal"`
	Total        decimal.Decimal `db:"total" json:"total"`
	Notes        string          `db:"notes" json:"notes"`
	CreatedBy    uint64          `db:"created_by" json:"-"`
	ApprovedBy   *uint64         `db:"approved_by" json:"-"`
	ApprovedAt   *time.Time      `db:"approved_at" json:"approved_at"`
	CancelledAt  *time.Time      `db:"cancelled_at" json:"cancelled_at"`
	CancelReason string          `db:"cancel_reason" json:"cancel_reason"`
	CreatedAt    time.Time       `db:"created_at" json:"created_at"`

	// Joined display fields.
	Branch         string          `db:"branch_name" json:"branch"`
	Supplier       string          `db:"supplier_name" json:"supplier"`
	SupplierPubID  string          `db:"supplier_public_id" json:"supplier_id"`
	CreatedByName  string          `db:"created_by_name" json:"created_by_name"`
	ApprovedByName string          `db:"approved_by_name" json:"approved_by_name"`
	LineCount      int             `db:"line_count" json:"line_count"`     // list only
	OrderedQty     decimal.Decimal `db:"ordered_qty" json:"ordered_qty"`   // list only
	ReceivedQty    decimal.Decimal `db:"received_qty" json:"received_qty"` // list only

	Items []POItem `db:"-" json:"items"`
}

// POItem is one ordered line. variant_id distinguishes same-product lines;
// a PO holds at most one line per product+variant.
type POItem struct {
	ID          uint64          `db:"id" json:"-"`
	TenantID    uint64          `db:"tenant_id" json:"-"`
	OrderID     uint64          `db:"order_id" json:"-"`
	LineNo      int             `db:"line_no" json:"line_no"`
	ProductID   uint64          `db:"product_id" json:"-"`
	VariantID   *uint64         `db:"variant_id" json:"-"`
	Name        string          `db:"name" json:"name"`
	SKU         string          `db:"sku" json:"sku"`
	Qty         decimal.Decimal `db:"qty" json:"qty"`
	ReceivedQty decimal.Decimal `db:"received_qty" json:"received_qty"`
	UnitCost    decimal.Decimal `db:"unit_cost" json:"unit_cost"`
	Total       decimal.Decimal `db:"total" json:"total"`

	// Resolved display fields.
	ProductPublicID string  `db:"product_public_id" json:"product_id"`
	VariantPublicID *string `db:"variant_public_id" json:"variant_id"`
}

// Remaining is the qty still open to receive.
func (i POItem) Remaining() decimal.Decimal { return i.Qty.Sub(i.ReceivedQty) }

// GRN is one posted receiving event against a purchase order.
type GRN struct {
	ID         uint64    `db:"id" json:"-"`
	TenantID   uint64    `db:"tenant_id" json:"-"`
	BranchID   uint64    `db:"branch_id" json:"-"`
	OrderID    uint64    `db:"order_id" json:"-"`
	SupplierID uint64    `db:"supplier_id" json:"-"`
	PublicID   string    `db:"public_id" json:"id"`
	GRNNo      uint64    `db:"grn_no" json:"grn_no"`
	Status     string    `db:"status" json:"status"`
	Note       string    `db:"note" json:"note"`
	ReceivedAt time.Time `db:"received_at" json:"received_at"`
	CreatedBy  uint64    `db:"created_by" json:"-"`
	CreatedAt  time.Time `db:"created_at" json:"created_at"`

	OrderNo       uint64 `db:"order_no" json:"order_no"`
	OrderPublicID string `db:"order_public_id" json:"order_id"`
	Supplier      string `db:"supplier_name" json:"supplier"`
	Branch        string `db:"branch_name" json:"branch"`
	CreatedByName string `db:"created_by_name" json:"created_by_name"`

	Items []GRNItem `db:"-" json:"items"`
}

// GRNItem is one received line.
type GRNItem struct {
	ID          uint64          `db:"id" json:"-"`
	TenantID    uint64          `db:"tenant_id" json:"-"`
	GRNID       uint64          `db:"grn_id" json:"-"`
	OrderItemID uint64          `db:"order_item_id" json:"-"`
	ProductID   uint64          `db:"product_id" json:"-"`
	VariantID   *uint64         `db:"variant_id" json:"-"`
	BatchNo     string          `db:"batch_no" json:"batch_no"`
	ExpiryDate  *time.Time      `db:"expiry_date" json:"expiry_date"`
	Qty         decimal.Decimal `db:"qty" json:"qty"`
	UnitCost    decimal.Decimal `db:"unit_cost" json:"unit_cost"`

	Name            string  `db:"item_name" json:"name"`
	SKU             string  `db:"item_sku" json:"sku"`
	ProductPublicID string  `db:"product_public_id" json:"product_id"`
	VariantPublicID *string `db:"variant_public_id" json:"variant_id"`
}

// SupplierReturn is stock sent back to a supplier (credit).
type SupplierReturn struct {
	ID         uint64          `db:"id" json:"-"`
	TenantID   uint64          `db:"tenant_id" json:"-"`
	BranchID   uint64          `db:"branch_id" json:"-"`
	SupplierID uint64          `db:"supplier_id" json:"-"`
	PublicID   string          `db:"public_id" json:"id"`
	ReturnNo   uint64          `db:"return_no" json:"return_no"`
	Status     string          `db:"status" json:"status"`
	Reason     string          `db:"reason" json:"reason"`
	Total      decimal.Decimal `db:"total" json:"total"`
	CreatedBy  uint64          `db:"created_by" json:"-"`
	CreatedAt  time.Time       `db:"created_at" json:"created_at"`

	Supplier      string `db:"supplier_name" json:"supplier"`
	SupplierPubID string `db:"supplier_public_id" json:"supplier_id"`
	Branch        string `db:"branch_name" json:"branch"`
	CreatedByName string `db:"created_by_name" json:"created_by_name"`

	Items []SupplierReturnItem `db:"-" json:"items"`
}

// SupplierReturnItem is one returned line.
type SupplierReturnItem struct {
	ID        uint64          `db:"id" json:"-"`
	ReturnID  uint64          `db:"return_id" json:"-"`
	ProductID uint64          `db:"product_id" json:"-"`
	VariantID *uint64         `db:"variant_id" json:"-"`
	BatchNo   string          `db:"batch_no" json:"batch_no"`
	Qty       decimal.Decimal `db:"qty" json:"qty"`
	UnitCost  decimal.Decimal `db:"unit_cost" json:"unit_cost"`

	Name            string  `db:"item_name" json:"name"`
	SKU             string  `db:"item_sku" json:"sku"`
	ProductPublicID string  `db:"product_public_id" json:"product_id"`
	VariantPublicID *string `db:"variant_public_id" json:"variant_id"`
}

// Invoice is a supplier's bill; paid derives from allocated payments.
type Invoice struct {
	ID          uint64          `db:"id" json:"-"`
	TenantID    uint64          `db:"tenant_id" json:"-"`
	SupplierID  uint64          `db:"supplier_id" json:"-"`
	OrderID     *uint64         `db:"order_id" json:"-"`
	PublicID    string          `db:"public_id" json:"id"`
	InvoiceNo   string          `db:"invoice_no" json:"invoice_no"`
	InvoiceDate time.Time       `db:"invoice_date" json:"invoice_date"`
	DueDate     *time.Time      `db:"due_date" json:"due_date"`
	Amount      decimal.Decimal `db:"amount" json:"amount"`
	Paid        decimal.Decimal `db:"paid" json:"paid"`
	Status      string          `db:"status" json:"status"`
	Note        string          `db:"note" json:"note"`
	CreatedBy   uint64          `db:"created_by" json:"-"`
	CreatedAt   time.Time       `db:"created_at" json:"created_at"`

	Supplier      string  `db:"supplier_name" json:"supplier"`
	SupplierPubID string  `db:"supplier_public_id" json:"supplier_id"`
	OrderNo       *uint64 `db:"order_no" json:"order_no"`
	CreatedByName string  `db:"created_by_name" json:"created_by_name"`
}

// Outstanding is what is still owed on the invoice.
func (i Invoice) Outstanding() decimal.Decimal { return i.Amount.Sub(i.Paid) }

// SupplierPayment is money paid to a supplier, optionally allocated to an
// invoice (NULL invoice_id = on account).
type SupplierPayment struct {
	ID         uint64          `db:"id" json:"-"`
	TenantID   uint64          `db:"tenant_id" json:"-"`
	SupplierID uint64          `db:"supplier_id" json:"-"`
	InvoiceID  *uint64         `db:"invoice_id" json:"-"`
	PublicID   string          `db:"public_id" json:"id"`
	PaymentNo  uint64          `db:"payment_no" json:"payment_no"`
	Method     string          `db:"method" json:"method"`
	Amount     decimal.Decimal `db:"amount" json:"amount"`
	Reference  string          `db:"reference" json:"reference"`
	PaidAt     time.Time       `db:"paid_at" json:"paid_at"`
	CreatedBy  uint64          `db:"created_by" json:"-"`
	CreatedAt  time.Time       `db:"created_at" json:"created_at"`

	Supplier      string  `db:"supplier_name" json:"supplier"`
	SupplierPubID string  `db:"supplier_public_id" json:"supplier_id"`
	InvoiceNo     *string `db:"invoice_no" json:"invoice_no"`
	CreatedByName string  `db:"created_by_name" json:"created_by_name"`
}

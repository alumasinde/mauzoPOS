package purchasing

// SupplierInput is POST/PATCH /t/suppliers.
type SupplierInput struct {
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	ContactName  string  `json:"contact_name"`
	Phone        string  `json:"phone"`
	Email        string  `json:"email"`
	KraPin       string  `json:"kra_pin"`
	Address      string  `json:"address"`
	PaymentTerms string  `json:"payment_terms"`
	Notes        *string `json:"notes"`
}

// OrderItemInput is one line on create/update of a purchase order.
type OrderItemInput struct {
	ProductID string  `json:"product_id"`           // public id
	VariantID string  `json:"variant_id,omitempty"` // public id
	Qty       string  `json:"qty"`
	UnitCost  *string `json:"unit_cost,omitempty"` // defaults to the product's cost
}

// OrderInput is POST /t/purchase-orders.
type OrderInput struct {
	SupplierID   string           `json:"supplier_id"`             // public id
	BranchID     string           `json:"branch_id"`               // public id
	ExpectedDate *string          `json:"expected_date,omitempty"` // YYYY-MM-DD
	Notes        string           `json:"notes"`
	Items        []OrderItemInput `json:"items"`
}

// ReceiveItemInput is one line on a GRN.
type ReceiveItemInput struct {
	ProductID  string  `json:"product_id"`           // public id — matched to the open order line
	VariantID  string  `json:"variant_id,omitempty"` // public id
	Qty        string  `json:"qty"`
	UnitCost   *string `json:"unit_cost,omitempty"` // defaults to the order line cost
	LocationID string  `json:"location_id,omitempty"`
	BatchNo    string  `json:"batch_no,omitempty"`
	Expiry     *string `json:"expiry,omitempty"`
}

// ReceiveInput is POST /t/purchase-orders/{id}/receive.
type ReceiveInput struct {
	Note  string             `json:"note"`
	Items []ReceiveItemInput `json:"items"`
}

// ReturnItemInput is one line on a supplier return.
type ReturnItemInput struct {
	ProductID  string  `json:"product_id"`
	VariantID  string  `json:"variant_id,omitempty"`
	Qty        string  `json:"qty"`
	UnitCost   *string `json:"unit_cost,omitempty"` // defaults to the product's cost
	LocationID string  `json:"location_id,omitempty"`
	BatchNo    string  `json:"batch_no,omitempty"`
}

// ReturnInput is POST /t/supplier-returns.
type ReturnInput struct {
	SupplierID string            `json:"supplier_id"`
	BranchID   string            `json:"branch_id"`
	Reason     string            `json:"reason"`
	Items      []ReturnItemInput `json:"items"`
}

// InvoiceInput is POST /t/supplier-invoices.
type InvoiceInput struct {
	SupplierID  string  `json:"supplier_id"`
	OrderID     string  `json:"order_id,omitempty"` // purchase order public id
	InvoiceNo   string  `json:"invoice_no"`
	InvoiceDate string  `json:"invoice_date"` // YYYY-MM-DD
	DueDate     *string `json:"due_date,omitempty"`
	Amount      string  `json:"amount"`
	Note        string  `json:"note"`
}

// PaymentInput is POST /t/supplier-payments.
type PaymentInput struct {
	SupplierID string  `json:"supplier_id"`
	InvoiceID  string  `json:"invoice_id,omitempty"` // invoice public id; empty = on account
	Method     string  `json:"method"`
	Amount     string  `json:"amount"`
	Reference  string  `json:"reference"`
	PaidAt     *string `json:"paid_at,omitempty"` // RFC3339; defaults to now
}

package credit

import (
	"time"

	"github.com/shopspring/decimal"
)

// RepayMethods are the repayment tenders: a credit balance can only be
// settled by real tenders.
var RepayMethods = map[string]bool{"cash": true, "mpesa": true, "bank": true, "card": true}

// Payment is a recorded credit repayment (reduces the customer's balance).
type Payment struct {
	ID         uint64          `db:"id" json:"id"`
	TenantID   uint64          `db:"tenant_id" json:"tenant_id"`
	PublicID   string          `db:"public_id" json:"public_id"`
	CustomerID uint64          `db:"customer_id" json:"customer_id"`
	Amount     decimal.Decimal `db:"amount" json:"amount"`
	Method     string          `db:"method" json:"method"`
	Reference  string          `db:"reference" json:"reference"`
	Note       string          `db:"note" json:"note"`
	ReceivedBy uint64          `db:"received_by" json:"received_by"`
	CreatedAt  time.Time       `db:"created_at" json:"created_at"`
}

// StatementEntry is one row of the merged credit timeline.
type StatementEntry struct {
	At     time.Time       `db:"at" json:"at"`
	Kind   string          `db:"kind" json:"kind"` // charge | repayment
	Ref    string          `db:"ref" json:"ref"`
	Amount decimal.Decimal `db:"amount" json:"amount"` // signed: charges positive, repayments negative
}

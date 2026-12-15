package etims

import (
	"time"

	"github.com/shopspring/decimal"
)

// Device statuses.
const (
	DeviceNew    = "new"    // configured, not initialised with KRA
	DeviceActive = "active" // initialised, communication key held
	DeviceError  = "error"  // KRA refused the device; needs attention
)

// Invoice statuses.
const (
	StatusPending   = "pending"   // waiting to be sent (or re-sent)
	StatusSigned    = "signed"    // KRA accepted and signed it
	StatusRejected  = "rejected"  // KRA (or a local check) refused it; fix and retry
	StatusReview    = "review"    // KRA holds the number but the signature was lost
	StatusCancelled = "cancelled" // the sale was voided before it was sent
)

// Source types.
const (
	SourceSale   = "sale"
	SourceReturn = "return"
	SourceVoid   = "void"
)

// Device is one branch's OSCU registration.
type Device struct {
	ID             uint64     `db:"id"`
	TenantID       uint64     `db:"tenant_id"`
	BranchID       uint64     `db:"branch_id"`
	Environment    string     `db:"environment"`
	TIN            string     `db:"tin"`
	BhfID          string     `db:"bhf_id"`
	DeviceSerial   string     `db:"device_serial"`
	CmcKey         []byte     `db:"cmc_key"`
	CUID           string     `db:"cu_id"`
	MrcNo          string     `db:"mrc_no"`
	TaxpayerName   string     `db:"taxpayer_name"`
	KRABranchName  string     `db:"kra_branch_name"`
	Status         string     `db:"status"`
	Enabled        bool       `db:"enabled"`
	EnabledAt      *time.Time `db:"enabled_at"`
	LastInvoiceNo  uint64     `db:"last_invoice_no"`
	LastItemSeq    uint64     `db:"last_item_seq"`
	CodesSyncedAt  *time.Time `db:"codes_synced_at"`
	InitializedAt  *time.Time `db:"initialized_at"`
	LastOKAt       *time.Time `db:"last_ok_at"`
	LastError      string     `db:"last_error"`
	CreatedAt      time.Time  `db:"created_at"`
	UpdatedAt      time.Time  `db:"updated_at"`
	BranchName     string     `db:"branch_name"`
	BranchPublicID string     `db:"branch_public_id"`
}

// Invoice is one fiscal document.
type Invoice struct {
	ID            uint64          `db:"id"`
	TenantID      uint64          `db:"tenant_id"`
	BranchID      uint64          `db:"branch_id"`
	DeviceID      uint64          `db:"device_id"`
	SourceType    string          `db:"source_type"`
	SourceID      uint64          `db:"source_id"`
	SaleID        uint64          `db:"sale_id"`
	ReceiptType   string          `db:"receipt_type"`
	TrdInvcNo     string          `db:"trd_invc_no"`
	InvcNo        *uint64         `db:"invc_no"`
	OrgInvcNo     *uint64         `db:"org_invc_no"`
	Status        string          `db:"status"`
	Attempts      int             `db:"attempts"`
	NextAttemptAt time.Time       `db:"next_attempt_at"`
	LastError     string          `db:"last_error"`
	ResultCd      string          `db:"result_cd"`
	Request       *string         `db:"request"`
	Response      *string         `db:"response"`
	Total         decimal.Decimal `db:"total"`
	RcptNo        *uint64         `db:"rcpt_no"`
	TotRcptNo     *uint64         `db:"tot_rcpt_no"`
	IntrlData     string          `db:"intrl_data"`
	RcptSign      string          `db:"rcpt_sign"`
	SdcDateTime   string          `db:"sdc_datetime"`
	CUID          string          `db:"cu_id"`
	SignedAt      *time.Time      `db:"signed_at"`
	CreatedAt     time.Time       `db:"created_at"`
	UpdatedAt     time.Time       `db:"updated_at"`
	BranchName    string          `db:"branch_name"`
	ReceiptNo     uint64          `db:"receipt_no"`
	SalePublicID  string          `db:"sale_public_id"`
}

// Fiscal is the signed data a receipt prints.
type Fiscal struct {
	Environment string
	TIN         string
	BhfID       string
	CUID        string
	InvoiceNo   string // CU invoice number: CU id / receipt number
	Counter     string // "curRcptNo/totRcptNo NS"
	Internal    string // dashed
	Signature   string // dashed
	SignedAt    time.Time
	QRURL       string
	Pending     bool // eTIMS is on for the branch but KRA has not signed yet
}

// canSend reports whether invoices may go to KRA. A device in error keeps
// sending (on its retry schedule) so it recovers by itself once KRA accepts
// it again; one that was never initialised cannot.
func (d Device) canSend() bool {
	return d.Enabled && len(d.CmcKey) > 0 && (d.Status == DeviceActive || d.Status == DeviceError)
}

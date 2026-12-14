package purchasing

import (
	"net/http"

	"mauzo/internal/core/httpx"
)

// Public errors for the purchasing module.
var (
	ErrNotFound       = httpx.ErrNotFound
	ErrBranchAccess   = httpx.NewError(http.StatusForbidden, "branch_access", "You do not have access to this branch.")
	ErrSupplierActive = httpx.NewError(http.StatusConflict, "supplier_in_use", "This supplier has open purchase orders or unpaid invoices.")
	ErrNoItems        = httpx.NewError(http.StatusUnprocessableEntity, "no_items", "Add at least one item.")
	ErrNotStocked     = httpx.NewError(http.StatusUnprocessableEntity, "not_stocked", "Only stock-tracked products can be purchased.")
	ErrDuplicateItem  = httpx.NewError(http.StatusUnprocessableEntity, "duplicate_item", "The same product (and variant) appears more than once.")
	ErrNotDraft       = httpx.NewError(http.StatusConflict, "not_draft", "Only draft orders can be edited.")
	ErrOrderEmpty     = httpx.NewError(http.StatusUnprocessableEntity, "order_empty", "Add at least one item before approving.")
	ErrNotApprovable  = httpx.NewError(http.StatusConflict, "not_approvable", "Only draft orders can be approved.")
	ErrNotCancellable = httpx.NewError(http.StatusConflict, "not_cancellable", "Orders with received goods can no longer be cancelled.")
	ErrNotReceivable  = httpx.NewError(http.StatusConflict, "not_receivable", "Only approved or partially received orders can be received.")
	ErrOverReceive    = httpx.NewError(http.StatusUnprocessableEntity, "over_receive", "Received quantity exceeds what is still open on the order.")
	ErrInvoicePaid    = httpx.NewError(http.StatusConflict, "invoice_settled", "This invoice is already fully paid or voided.")
	ErrOverpay        = httpx.NewError(http.StatusUnprocessableEntity, "overpay", "The payment exceeds the invoice's outstanding amount.")
	ErrNotVoidable    = httpx.NewError(http.StatusConflict, "not_voidable", "Only unpaid or partially paid invoices can be voided, and paid invoices cannot be voided.")
	ErrBadAmount      = httpx.NewError(http.StatusUnprocessableEntity, "bad_amount", "Enter a valid amount greater than zero.")
	ErrBadMethod      = httpx.NewError(http.StatusUnprocessableEntity, "bad_method", "Unknown payment method.")
	ErrDupInvoiceNo   = httpx.NewError(http.StatusConflict, "duplicate_invoice", "This invoice number is already recorded for the supplier.")
)

// PaymentMethods is the accepted set for supplier payments.
var PaymentMethods = []string{"cash", "bank", "mpesa", "cheque", "other"}

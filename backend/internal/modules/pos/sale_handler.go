package pos

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/httpx"
	"mauzo/internal/modules/sales"
)

// SaleRequest is POST /pos/sales - a completed checkout from a terminal -
// and one item of POST /pos/sync/upload.
type SaleRequest struct {
	IdempotencyKey  string               `json:"idempotency_key"`
	CashierID       string               `json:"cashier_id"` // user public id
	CustomerID      string               `json:"customer_id"`
	SoldAt          string               `json:"sold_at"`
	Lines           []sales.LineInput    `json:"lines"`
	OrderDiscount   string               `json:"order_discount"`
	Payments        []sales.PaymentInput `json:"payments"`
	SupervisorGrant string               `json:"supervisor_grant"`
	DiscountNote    string               `json:"discount_note"`
	// Offline is set by the till on sales it completed while disconnected.
	Offline bool `json:"offline"`
	// SupervisorID is the user (public id) whose PIN the till accepted for
	// this sale. Used only for offline uploads, when no server grant could
	// be minted (or it expired before the upload): the sale is recorded as
	// supervised and flagged for review.
	SupervisorID string `json:"supervisor_id,omitempty"`
	// TillLines is how the till priced each line (offline uploads).
	TillLines []sales.TillLine `json:"till_lines,omitempty"`
	// BuyerPIN / BuyerName put the customer's KRA PIN on the eTIMS invoice
	// (business customers claiming input VAT).
	BuyerPIN  string `json:"buyer_pin,omitempty"`
	BuyerName string `json:"buyer_name,omitempty"`
	// AgeVerified is the cashier's attestation for age-restricted lines.
	AgeVerified bool `json:"age_verified,omitempty"`
}

// Sale handles POST /pos/sales. Idempotent on idempotency_key - a retried
// upload after a network drop returns the original receipt, never a second
// sale.
func (h *Handler) Sale(w http.ResponseWriter, r *http.Request) {
	d, _ := DeviceFrom(r.Context())
	var req SaleRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	detail, deduped, err := h.svc.RecordSale(r.Context(), d, req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var cashierID uint64
	if detail.Sale.CashierID != nil {
		cashierID = *detail.Sale.CashierID
	}
	h.svc.resolveDeadLetter(r.Context(), d, req.IdempotencyKey, detail.Sale.ID)
	wait := checkoutFiscalWait
	if req.Offline {
		wait = 0
	}
	h.svc.fiscalize(r.Context(), d, detail.Sale.ID, wait)
	httpx.OK(w, map[string]any{
		"sale":         sales.ToDetail(detail),
		"receipt_no":   detail.Sale.ReceiptNo,
		"deduplicated": deduped,
		"conflicts":    conflictKinds(detail.Conflicts),
		"receipt":      h.svc.issueReceipt(r.Context(), d, detail, cashierID),
	})
}

// SaleLookup handles GET /pos/sales/{ref} - transaction lookup by receipt
// number or public id, scoped to the terminal's branch.
func (h *Handler) SaleLookup(w http.ResponseWriter, r *http.Request) {
	d, _ := DeviceFrom(r.Context())
	detail, err := h.svc.sales.GetByReceipt(r.Context(), d.TenantID, 0, chi.URLParam(r, "ref"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if detail.Sale.BranchID != d.BranchID {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	httpx.OK(w, sales.ToDetail(detail))
}

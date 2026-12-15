package credit

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
)

// Handler serves /t/credit.
type Handler struct{ svc *Service }

// NewHandler builds a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// PaymentResponse is one repayment on the wire.
type PaymentResponse struct {
	PublicID     string    `json:"public_id"`
	CustomerID   string    `json:"customer_id"`
	CustomerName string    `json:"customer_name,omitempty"`
	Amount       string    `json:"amount"`
	Method       string    `json:"method"`
	Reference    string    `json:"reference"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"created_at"`
}

func toPaymentResponse(p Payment, customerPublic, customerName string) PaymentResponse {
	return PaymentResponse{
		PublicID: p.PublicID, CustomerID: customerPublic, CustomerName: customerName,
		Amount: p.Amount.StringFixed(2),
		Method: p.Method, Reference: p.Reference, Note: p.Note, CreatedAt: p.CreatedAt,
	}
}

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0
}

// Repay handles POST /t/credit/repayments.
func (h *Handler) Repay(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	var req PayRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, balance, err := h.svc.RecordPayment(r.Context(), actor, req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, map[string]any{
		"payment":       toPaymentResponse(p, req.CustomerID, ""),
		"balance_after": balance.StringFixed(2),
	})
}

// Recent handles GET /t/credit/repayments.
func (h *Handler) Recent(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	rows, err := h.svc.Recent(r.Context(), actor.TenantID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]PaymentResponse, 0, len(rows))
	for _, p := range rows {
		out = append(out, toPaymentResponse(p.Payment, p.CustomerPublic, p.CustomerName))
	}
	httpx.OK(w, out)
}

// Statement handles GET /t/credit/accounts/{customer}/statement.
func (h *Handler) Statement(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	st, err := h.svc.GetStatement(r.Context(), actor.TenantID, chi.URLParam(r, "customer"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, st)
}

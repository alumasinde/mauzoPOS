package loyalty

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
)

// Handler serves /t/loyalty.
type Handler struct{ svc *Service }

// NewHandler builds a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0
}

// TxnResponse is one movement on the wire.
type TxnResponse struct {
	ID           uint64    `json:"id"`
	CustomerID   string    `json:"customer_id,omitempty"`
	CustomerName string    `json:"customer_name,omitempty"`
	SaleID       string    `json:"sale_id,omitempty"`
	Points       string    `json:"points"`
	Kind         string    `json:"kind"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"created_at"`
}

func toTxnResponse(r RecentRow) TxnResponse {
	out := TxnResponse{ID: r.ID, CustomerID: r.CustomerPublic, CustomerName: r.CustomerName,
		Points: r.Points.String(), Kind: r.Kind, Note: r.Note, CreatedAt: r.CreatedAt}
	if r.SalePublic != nil {
		out.SaleID = *r.SalePublic
	}
	return out
}

// Balance handles GET /t/loyalty/customers/{customer}.
func (h *Handler) Balance(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	b, err := h.svc.BalanceOf(r.Context(), actor.TenantID, chi.URLParam(r, "customer"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	recent := make([]TxnResponse, 0, len(b.Recent))
	for _, t := range b.Recent {
		recent = append(recent, TxnResponse{ID: t.ID, CustomerID: b.Customer.ID,
			CustomerName: b.Customer.Name, Points: t.Points.String(), Kind: t.Kind,
			Note: t.Note, CreatedAt: t.CreatedAt})
	}
	httpx.OK(w, map[string]any{
		"customer":       b.Customer,
		"points":         b.Points,
		"point_value":    b.PointValue,
		"points_per_100": b.PointsPer100,
		"recent":         recent,
	})
}

// Recent handles GET /t/loyalty/txns.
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
	out := make([]TxnResponse, 0, len(rows))
	for _, t := range rows {
		out = append(out, toTxnResponse(t))
	}
	httpx.OK(w, out)
}

// Adjust handles POST /t/loyalty/customers/{customer}/adjust.
func (h *Handler) Adjust(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	var req struct {
		Points string `json:"points"`
		Note   string `json:"note"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := h.svc.Adjust(r.Context(), actor, chi.URLParam(r, "customer"), req.Points, req.Note)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, TxnResponse{ID: t.ID, CustomerID: chi.URLParam(r, "customer"),
		Points: t.Points.String(), Kind: t.Kind, Note: t.Note, CreatedAt: t.CreatedAt})
}

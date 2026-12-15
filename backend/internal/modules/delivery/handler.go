package delivery

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	"mauzo/internal/core/tenancy"
)

// Handler serves /t/deliveries.
type Handler struct{ svc *Service }

// NewHandler builds a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0
}

// branchScope returns the branch restriction for list filters: nil =
// unrestricted (all-branches user or view_all_branches).
func branchScope(a identity.Actor) []uint64 {
	if a.Access.AllBranches {
		return nil
	}
	return a.Access.Branches
}

// List handles GET /t/deliveries?status=.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	rows, err := h.svc.List(r.Context(), actor.TenantID, r.URL.Query().Get("status"), branchScope(actor))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, rows)
}

// Get handles GET /t/deliveries/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	o, err := h.svc.Get(r.Context(), actor, chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, o)
}

// Create handles POST /t/deliveries (X-Branch-Id picks the branch).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	var req Request
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	branchID, ok := tenancy.BranchID(r.Context())
	if !ok {
		httpx.WriteError(w, r, httpx.ErrValidation.WithDetails(map[string]any{"branch_id": "required"}))
		return
	}
	o, err := h.svc.Create(r.Context(), actor, branchID, req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, o)
}

// Update handles PATCH /t/deliveries/{id}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrForbidden)
		return
	}
	var req UpdateRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	o, err := h.svc.Update(r.Context(), actor, chi.URLParam(r, "id"), req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, o)
}

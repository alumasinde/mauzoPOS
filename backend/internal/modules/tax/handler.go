package tax

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/audit"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	mw "mauzo/internal/core/middleware"
)

// Handler serves the tax endpoints.
type Handler struct {
	svc   *Service
	audit *audit.Writer
}

// NewHandler builds the tax handler.
func NewHandler(svc *Service, aw *audit.Writer) *Handler { return &Handler{svc: svc, audit: aw} }

func (h *Handler) log(r *http.Request, action, id string, data map[string]any) {
	if h.audit == nil {
		return
	}
	h.audit.Log(r.Context(), audit.FromRequest(r, audit.Entry{
		Action: action, EntityType: "tax_rate", EntityID: id, Data: data,
	}))
}

// TenantRoutes mounts GET /t/tax/types. Statutory rates are public reference data
// the product form needs whether or not the tax module is switched on, so
// any employee may read them (the Tax page itself is gated by tax.rate.view).
func TenantRoutes(r chi.Router, h *Handler) {
	r.Get("/tax/types", h.Types)
}

// PlatformRoutes mounts statutory rate administration.
func PlatformRoutes(r chi.Router, h *Handler) {
	r.Route("/tax", func(r chi.Router) {
		r.With(mw.Can(PermPlatformRateView)).Get("/types", h.Types)
		r.With(mw.Can(PermPlatformRateEdit)).Post("/rates", h.Add)
		r.With(mw.Can(PermPlatformRateEdit)).Delete("/rates/{id}", h.Remove)
	})
}

// Types handles GET …/tax/types.
func (h *Handler) Types(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Types(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

// Add handles POST /platform/tax/rates.
func (h *Handler) Add(w http.ResponseWriter, r *http.Request) {
	var in AddInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, _ := identity.ActorFrom(r.Context())
	rate, err := h.svc.Add(r.Context(), in, a.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// A change effective today reaches products (and the tills' price kits)
	// now rather than at the next hourly refresh.
	if _, err := h.svc.RefreshProductRates(r.Context()); err != nil {
		slog.Default().Warn("tax: refresh product rates", "err", err)
	}
	h.log(r, "tax.rate.added", strconv.FormatUint(rate.ID, 10), map[string]any{
		"code": rate.Code, "rate": rate.Rate.String(), "effective_from": rate.EffectiveFrom.Format("2006-01-02")})
	httpx.Created(w, rate)
}

// Remove handles DELETE /platform/tax/rates/{id}.
func (h *Handler) Remove(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	if err := h.svc.Remove(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "tax.rate.removed", strconv.FormatUint(id, 10), nil)
	httpx.NoContent(w)
}

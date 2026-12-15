package credit

import (
	"github.com/go-chi/chi/v5"

	mw "mauzo/internal/core/middleware"
)

// TenantRoutes wires /t/credit.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/credit", func(r chi.Router) {
		r.With(mw.Can(PermPaymentCreate)).Post("/repayments", h.Repay)
		r.With(mw.Can(PermAccountView)).Get("/repayments", h.Recent)
		r.With(mw.Can(PermAccountView)).Get("/accounts/{customer}/statement", h.Statement)
	})
}

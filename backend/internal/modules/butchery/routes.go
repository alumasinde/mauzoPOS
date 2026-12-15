package butchery

import (
	"github.com/go-chi/chi/v5"

	mw "mauzo/internal/core/middleware"
)

// TenantRoutes wires /t/butchery.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/butchery", func(r chi.Router) {
		r.Route("/carcasses", func(r chi.Router) {
			r.With(mw.Can(PermCarcassView)).Get("/", h.List)
			r.With(mw.Can(PermCarcassView)).Get("/{id}", h.Get)
			r.With(mw.Can(PermCarcassManage)).Post("/", h.Create)
			r.With(mw.Can(PermCarcassManage)).Post("/{id}/breakdowns", h.Breakdown)
			r.With(mw.Can(PermCarcassManage)).Post("/{id}/close", h.Close)
		})
	})
}

package delivery

import (
	"github.com/go-chi/chi/v5"

	mw "mauzo/internal/core/middleware"
)

// TenantRoutes wires /t/deliveries.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/deliveries", func(r chi.Router) {
		r.With(mw.Can(PermOrderView)).Get("/", h.List)
		r.With(mw.Can(PermOrderView)).Get("/{id}", h.Get)
		r.With(mw.Can(PermOrderManage)).Post("/", h.Create)
		r.With(mw.Can(PermOrderManage)).Patch("/{id}", h.Update)
	})
}

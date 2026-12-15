package loyalty

import (
	"github.com/go-chi/chi/v5"

	mw "mauzo/internal/core/middleware"
)

// TenantRoutes wires /t/loyalty.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/loyalty", func(r chi.Router) {
		r.With(mw.Can(PermTxnView)).Get("/txns", h.Recent)
		r.With(mw.Can(PermTxnView)).Get("/customers/{customer}", h.Balance)
		r.With(mw.Can(PermTxnManage)).Post("/customers/{customer}/adjust", h.Adjust)
	})
}

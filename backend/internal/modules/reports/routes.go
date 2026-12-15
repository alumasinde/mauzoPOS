package reports

import (
	"github.com/go-chi/chi/v5"

	mw "mauzo/internal/core/middleware"
)

// TenantRoutes mounts the back-office report endpoints under /t/reports.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/reports", func(r chi.Router) {
		r.With(mw.Can(PermSalesView)).Get("/sales", h.Sales)
		r.With(mw.Can(PermTaxView)).Get("/tax", h.Tax)
		r.With(mw.Can(PermInventoryView)).Get("/inventory", h.Inventory)
		r.With(mw.Can(PermFinancialView)).Get("/mpesa", h.Mpesa)
		r.With(mw.Can(PermFinancialView)).Get("/branches", h.Branches)
		r.With(mw.Can(PermExport)).Get("/export/{name}", h.Export)
	})
}

// PlatformRoutes mounts the platform analytics endpoint.
func PlatformRoutes(r chi.Router, h *Handler) {
	r.With(mw.Can(PermPlatformAnalytics)).Get("/analytics/overview", h.Analytics)
	r.With(mw.Can(PermPlatformAnalytics)).Get("/analytics/sync", h.SyncTills)
}

package purchasing

import (
	"github.com/go-chi/chi/v5"

	mw "mauzo/internal/core/middleware"
)

// TenantRoutes mounts the back-office purchasing endpoints.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/suppliers", func(r chi.Router) {
		r.With(mw.Can(PermSupplierView)).Get("/", h.ListSuppliers)
		r.With(mw.Can(PermSupplierManage)).Post("/", h.CreateSupplier)
		r.With(mw.Can(PermSupplierView)).Get("/{id}", h.GetSupplier)
		r.With(mw.Can(PermSupplierManage)).Patch("/{id}", h.UpdateSupplier)
		r.With(mw.Can(PermSupplierManage)).Post("/{id}/archive", h.ArchiveSupplier)
	})
	r.Route("/purchase-orders", func(r chi.Router) {
		r.With(mw.Can(PermOrderView)).Get("/", h.ListOrders)
		r.With(mw.Can(PermOrderCreate)).Post("/", h.CreateOrder)
		r.With(mw.Can(PermOrderView)).Get("/{id}", h.GetOrder)
		r.With(mw.Can(PermOrderCreate)).Patch("/{id}", h.UpdateOrder)
		r.With(mw.Can(PermOrderApprove)).Post("/{id}/approve", h.ApproveOrder)
		r.With(mw.Can(PermOrderApprove)).Post("/{id}/cancel", h.CancelOrder)
		r.With(mw.Can(PermGRNCreate)).Post("/{id}/receive", h.ReceiveOrder)
	})
	r.Route("/grns", func(r chi.Router) {
		r.With(mw.Can(PermGRNView)).Get("/", h.ListGRNs)
		r.With(mw.Can(PermGRNView)).Get("/{id}", h.GetGRN)
	})
	r.Route("/supplier-returns", func(r chi.Router) {
		r.With(mw.Can(PermGRNView)).Get("/", h.ListReturns)
		r.With(mw.Can(PermGRNCreate)).Post("/", h.CreateReturn)
		r.With(mw.Can(PermGRNView)).Get("/{id}", h.GetReturn)
	})
	r.Route("/supplier-invoices", func(r chi.Router) {
		r.With(mw.Can(PermSupplierView)).Get("/", h.ListInvoices)
		r.With(mw.Can(PermSupplierManage)).Post("/", h.CreateInvoice)
		r.With(mw.Can(PermSupplierManage)).Post("/{id}/void", h.VoidInvoice)
	})
	r.Route("/supplier-payments", func(r chi.Router) {
		r.With(mw.Can(PermSupplierView)).Get("/", h.ListPayments)
		r.With(mw.Can(PermSupplierManage)).Post("/", h.CreatePayment)
	})
}

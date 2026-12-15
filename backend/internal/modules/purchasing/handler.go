package purchasing

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/audit"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
)

// Handler serves the tenant-facing purchasing endpoints.
type Handler struct {
	svc   *Service
	audit *audit.Writer
}

// NewHandler builds the handler.
func NewHandler(svc *Service, auditW *audit.Writer) *Handler {
	return &Handler{svc: svc, audit: auditW}
}

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0 && a.Type == identity.ActorUser
}

// branchScope limits the actor's list to branches they can see (nil = all).
func branchScope(a identity.Actor) []uint64 {
	if a.Access.AllBranches {
		return nil
	}
	return a.Access.Branches
}

func (h *Handler) log(r *http.Request, action, entityType, entityID string, data map[string]any) {
	if h.audit == nil {
		return
	}
	h.audit.Log(r.Context(), audit.FromRequest(r, audit.Entry{
		Action: action, EntityType: entityType, EntityID: entityID, Data: data,
	}))
}

// ---- suppliers ---------------------------------------------------------------

// ListSuppliers handles GET /t/suppliers.
func (h *Handler) ListSuppliers(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	q := r.URL.Query()
	items, total, err := h.svc.Suppliers(r.Context(), a.TenantID, q.Get("status"), q.Get("q"), httpx.ParsePage(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pg := httpx.ParsePage(r)
	httpx.List(w, items, pg.Meta(total))
}

// CreateSupplier handles POST /t/suppliers.
func (h *Handler) CreateSupplier(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in SupplierInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sup, err := h.svc.CreateSupplier(r.Context(), a, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "supplier.created", "supplier", sup.PublicID, map[string]any{"name": sup.Name})
	httpx.Created(w, sup)
}

// GetSupplier handles GET /t/suppliers/{id}.
func (h *Handler) GetSupplier(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	sup, err := h.svc.SupplierByPublic(r.Context(), a.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, sup)
}

// UpdateSupplier handles PATCH /t/suppliers/{id}.
func (h *Handler) UpdateSupplier(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in SupplierInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	sup, err := h.svc.UpdateSupplier(r.Context(), a, id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "supplier.updated", "supplier", id, nil)
	httpx.OK(w, sup)
}

// ArchiveSupplier handles POST /t/suppliers/{id}/archive.
func (h *Handler) ArchiveSupplier(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.svc.ArchiveSupplier(r.Context(), a, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "supplier.archived", "supplier", id, nil)
	httpx.NoContent(w)
}

// ---- purchase orders -----------------------------------------------------------

// ListOrders handles GET /t/purchase-orders (?receivable=1 for the receiving desk).
func (h *Handler) ListOrders(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.orderFilter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pg := httpx.ParsePage(r)
	items, total, err := h.svc.Orders(r.Context(), a, f, pg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.List(w, items, pg.Meta(total))
}

func (h *Handler) orderFilter(r *http.Request, a identity.Actor) (ListOrdersFilter, error) {
	f := ListOrdersFilter{BranchIDs: branchScope(a)}
	q := r.URL.Query()
	f.Status = q.Get("status")
	f.Receivable = q.Get("receivable") == "1" || q.Get("receivable") == "true"
	if v := q.Get("branch_id"); v != "" {
		id, err := h.svc.branchID(r.Context(), a.TenantID, v)
		if err != nil {
			return f, err
		}
		if f.BranchIDs == nil || containsID(f.BranchIDs, id) {
			f.BranchID = id
			f.BranchIDs = nil
		} else {
			f.BranchIDs = []uint64{0}
		}
	}
	if v := q.Get("supplier_id"); v != "" {
		id, err := h.svc.SupplierByPublic(r.Context(), a.TenantID, v)
		if err != nil {
			return f, err
		}
		f.SupplierID = id.ID
	}
	return f, nil
}

func containsID(ids []uint64, id uint64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// CreateOrder handles POST /t/purchase-orders.
func (h *Handler) CreateOrder(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in OrderInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	o, err := h.svc.CreateOrder(r.Context(), a, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "purchase_order.created", "purchase_order", o.PublicID, map[string]any{"order_no": o.OrderNo})
	httpx.Created(w, o)
}

// GetOrder handles GET /t/purchase-orders/{id}.
func (h *Handler) GetOrder(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	o, err := h.svc.OrderByPublic(r.Context(), a, chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, o)
}

// UpdateOrder handles PATCH /t/purchase-orders/{id}.
func (h *Handler) UpdateOrder(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in OrderInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	o, err := h.svc.UpdateOrder(r.Context(), a, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "purchase_order.updated", "purchase_order", o.PublicID, nil)
	httpx.OK(w, o)
}

// ApproveOrder handles POST /t/purchase-orders/{id}/approve.
func (h *Handler) ApproveOrder(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	o, err := h.svc.ApproveOrder(r.Context(), a, chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "purchase_order.approved", "purchase_order", o.PublicID, map[string]any{"order_no": o.OrderNo})
	httpx.OK(w, o)
}

// CancelOrder handles POST /t/purchase-orders/{id}/cancel {reason}.
func (h *Handler) CancelOrder(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	_ = httpx.Decode(w, r, &in) // reason is optional; an empty body still cancels
	o, err := h.svc.CancelOrder(r.Context(), a, chi.URLParam(r, "id"), in.Reason)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "purchase_order.cancelled", "purchase_order", o.PublicID, map[string]any{"reason": in.Reason})
	httpx.OK(w, o)
}

// ReceiveOrder handles POST /t/purchase-orders/{id}/receive - posts a GRN.
func (h *Handler) ReceiveOrder(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in ReceiveInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	g, err := h.svc.Receive(r.Context(), a, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "grn.posted", "grn", g.PublicID, map[string]any{"grn_no": g.GRNNo, "order_no": g.OrderNo})
	httpx.Created(w, g)
}

// ---- goods received notes ------------------------------------------------------

// ListGRNs handles GET /t/grns.
func (h *Handler) ListGRNs(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.orderFilter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pg := httpx.ParsePage(r)
	items, total, err := h.svc.GRNs(r.Context(), a, f, pg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.List(w, items, pg.Meta(total))
}

// GetGRN handles GET /t/grns/{id}.
func (h *Handler) GetGRN(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	g, err := h.svc.GRNByPublic(r.Context(), a, chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, g)
}

// ---- supplier returns ------------------------------------------------------------

// ListReturns handles GET /t/supplier-returns.
func (h *Handler) ListReturns(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.orderFilter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pg := httpx.ParsePage(r)
	items, total, err := h.svc.Returns(r.Context(), a, f, pg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.List(w, items, pg.Meta(total))
}

// CreateReturn handles POST /t/supplier-returns.
func (h *Handler) CreateReturn(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in ReturnInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ret, err := h.svc.CreateReturn(r.Context(), a, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "supplier_return.posted", "supplier_return", ret.PublicID, map[string]any{"return_no": ret.ReturnNo})
	httpx.Created(w, ret)
}

// GetReturn handles GET /t/supplier-returns/{id}.
func (h *Handler) GetReturn(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	ret, err := h.svc.ReturnByPublic(r.Context(), a, chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, ret)
}

// ---- invoices & payments -----------------------------------------------------------

// ListInvoices handles GET /t/supplier-invoices.
func (h *Handler) ListInvoices(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	q := r.URL.Query()
	pg := httpx.ParsePage(r)
	items, total, err := h.svc.Invoices(r.Context(), a.TenantID, q.Get("supplier_id"), q.Get("status"), pg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.List(w, items, pg.Meta(total))
}

// CreateInvoice handles POST /t/supplier-invoices.
func (h *Handler) CreateInvoice(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in InvoiceInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	inv, err := h.svc.CreateInvoice(r.Context(), a, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "supplier_invoice.created", "supplier_invoice", inv.PublicID,
		map[string]any{"invoice_no": inv.InvoiceNo, "amount": inv.Amount.String()})
	httpx.Created(w, inv)
}

// VoidInvoice handles POST /t/supplier-invoices/{id}/void.
func (h *Handler) VoidInvoice(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.svc.VoidInvoice(r.Context(), a.TenantID, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "supplier_invoice.voided", "supplier_invoice", id, nil)
	httpx.NoContent(w)
}

// ListPayments handles GET /t/supplier-payments.
func (h *Handler) ListPayments(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	pg := httpx.ParsePage(r)
	items, total, err := h.svc.Payments(r.Context(), a.TenantID, r.URL.Query().Get("supplier_id"), pg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.List(w, items, pg.Meta(total))
}

// CreatePayment handles POST /t/supplier-payments.
func (h *Handler) CreatePayment(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in PaymentInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := h.svc.RecordPayment(r.Context(), a, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "supplier_payment.recorded", "supplier_payment", p.PublicID,
		map[string]any{"payment_no": p.PaymentNo, "amount": p.Amount.String(), "method": p.Method})
	httpx.Created(w, p)
}

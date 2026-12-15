package etims

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/audit"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	mw "mauzo/internal/core/middleware"
	"mauzo/internal/core/tenancy"
)

// Handler serves /t/etims.
type Handler struct {
	svc   *Service
	audit *audit.Writer
}

// NewHandler builds the handler.
func NewHandler(svc *Service, aw *audit.Writer) *Handler { return &Handler{svc: svc, audit: aw} }

// TenantRoutes mounts the back-office endpoints.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/etims", func(r chi.Router) {
		r.With(mw.Can(PermInvoiceView)).Get("/devices", h.Devices)
		r.With(mw.Can(PermDeviceManage)).Put("/devices/{branch}", h.Configure)
		r.With(mw.Can(PermDeviceManage)).Post("/devices/{branch}/initialize", h.Initialize)
		r.With(mw.Can(PermDeviceManage)).Post("/devices/{branch}/codes", h.SyncCodes)
		r.With(mw.Can(PermDeviceManage)).Post("/devices/{branch}/enable", h.Enable)
		r.With(mw.Can(PermInvoiceView)).Get("/readiness", h.Readiness)
		r.With(mw.Can(PermInvoiceView)).Get("/summary", h.Summary)
		r.With(mw.Can(PermInvoiceView)).Get("/invoices", h.List)
		r.With(mw.Can(PermInvoiceView)).Get("/invoices/{id}", h.Get)
		r.With(mw.Can(PermInvoiceRetry)).Post("/invoices/{id}/retry", h.Retry)
		r.With(mw.Can(PermInvoiceRetry)).Post("/send-now", h.SendNow)
		r.Get("/item-classes", h.ItemClasses) // product form lookup (any signed-in user)
		r.Get("/codes/{class}", h.Codes)
	})
}

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0 && a.Type == identity.ActorUser
}

// visible is the actor's branches (nil = all), narrowed to the picked one.
func visible(r *http.Request, a identity.Actor) []uint64 {
	if picked, ok := tenancy.BranchID(r.Context()); ok && picked != 0 {
		return []uint64{picked}
	}
	if a.Access.AllBranches {
		return nil
	}
	return a.Access.Branches
}

// DeviceView is a branch and its eTIMS device.
type DeviceView struct {
	BranchID      string     `json:"branch_id"`
	BranchName    string     `json:"branch_name"`
	Configured    bool       `json:"configured"`
	Environment   string     `json:"environment"`
	TIN           string     `json:"tin"`
	BhfID         string     `json:"bhf_id"`
	DeviceSerial  string     `json:"device_serial"`
	Status        string     `json:"status"`
	Enabled       bool       `json:"enabled"`
	EnabledAt     *time.Time `json:"enabled_at"`
	HasKey        bool       `json:"has_key"`
	CUID          string     `json:"cu_id"`
	TaxpayerName  string     `json:"taxpayer_name"`
	KRABranchName string     `json:"kra_branch_name"`
	LastInvoiceNo uint64     `json:"last_invoice_no"`
	CodesSyncedAt *time.Time `json:"codes_synced_at"`
	InitializedAt *time.Time `json:"initialized_at"`
	LastOKAt      *time.Time `json:"last_ok_at"`
	LastError     string     `json:"last_error"`
}

func toView(d Device) DeviceView {
	return DeviceView{BranchID: d.BranchPublicID, BranchName: d.BranchName, Configured: true,
		Environment: d.Environment, TIN: d.TIN, BhfID: d.BhfID, DeviceSerial: d.DeviceSerial, Status: d.Status,
		Enabled: d.Enabled, EnabledAt: d.EnabledAt, HasKey: len(d.CmcKey) > 0, CUID: d.CUID,
		TaxpayerName: d.TaxpayerName, KRABranchName: d.KRABranchName, LastInvoiceNo: d.LastInvoiceNo,
		CodesSyncedAt: d.CodesSyncedAt, InitializedAt: d.InitializedAt, LastOKAt: d.LastOKAt, LastError: d.LastError}
}

// Devices handles GET /t/etims/devices: every branch, configured or not.
func (h *Handler) Devices(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	out, err := h.svc.DeviceViews(r.Context(), a.TenantID, visible(r, a))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

func (h *Handler) deviceAction(w http.ResponseWriter, r *http.Request, action string,
	fn func(ctx context.Context, tenantID uint64, branch string) (Device, error)) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	branch := chi.URLParam(r, "branch")
	if !h.branchAllowed(r, a, branch) {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	d, err := fn(r.Context(), a.TenantID, branch)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "etims.device."+action, "etims_device", branch, map[string]any{"environment": d.Environment,
		"tin": d.TIN, "bhf_id": d.BhfID, "serial": d.DeviceSerial, "status": d.Status, "enabled": d.Enabled})
	httpx.OK(w, toView(d))
}

// Configure handles PUT /t/etims/devices/{branch}.
func (h *Handler) Configure(w http.ResponseWriter, r *http.Request) {
	var in ConfigInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.deviceAction(w, r, "configured", func(ctx context.Context, t uint64, b string) (Device, error) {
		return h.svc.Configure(ctx, t, b, in)
	})
}

// Initialize handles POST /t/etims/devices/{branch}/initialize.
func (h *Handler) Initialize(w http.ResponseWriter, r *http.Request) {
	h.deviceAction(w, r, "initialized", h.svc.Initialize)
}

// Enable handles POST /t/etims/devices/{branch}/enable {"enabled": bool}.
func (h *Handler) Enable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	action := "disabled"
	if in.Enabled {
		action = "enabled"
	}
	h.deviceAction(w, r, action, func(ctx context.Context, t uint64, b string) (Device, error) {
		return h.svc.SetEnabled(ctx, t, b, in.Enabled)
	})
}

// SyncCodes handles POST /t/etims/devices/{branch}/codes.
func (h *Handler) SyncCodes(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	branch := chi.URLParam(r, "branch")
	if !h.branchAllowed(r, a, branch) {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	codes, classes, err := h.svc.SyncCodes(r.Context(), a.TenantID, branch)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]int{"codes": codes, "item_classes": classes})
}

// Readiness handles GET /t/etims/readiness.
func (h *Handler) Readiness(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	out, err := h.svc.Readiness(r.Context(), a.TenantID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

// Summary handles GET /t/etims/summary.
func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	c, err := h.svc.repo.Summary(r.Context(), a.TenantID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

// InvoiceView is an invoice for the back office.
type InvoiceView struct {
	ID          uint64     `json:"id"`
	Branch      string     `json:"branch"`
	Kind        string     `json:"kind"` // sale | return | void
	ReceiptType string     `json:"receipt_type"`
	TraderNo    string     `json:"trader_invoice_no"`
	ReceiptNo   uint64     `json:"receipt_no"`
	SaleID      string     `json:"sale_id"`
	InvoiceNo   *uint64    `json:"invoice_no"`
	OriginalNo  *uint64    `json:"original_invoice_no"`
	Status      string     `json:"status"`
	Total       string     `json:"total"`
	Attempts    int        `json:"attempts"`
	NextAttempt time.Time  `json:"next_attempt_at"`
	ResultCode  string     `json:"result_code"`
	LastError   string     `json:"last_error"`
	CUInvoiceNo string     `json:"cu_invoice_no"`
	Signature   string     `json:"signature"`
	SignedAt    *time.Time `json:"signed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	Request     string     `json:"request,omitempty"`
	Response    string     `json:"response,omitempty"`
}

func invoiceView(inv Invoice, full bool) InvoiceView {
	v := InvoiceView{ID: inv.ID, Branch: inv.BranchName, Kind: inv.SourceType, ReceiptType: inv.ReceiptType,
		TraderNo: inv.TrdInvcNo, ReceiptNo: inv.ReceiptNo, SaleID: inv.SalePublicID, InvoiceNo: inv.InvcNo,
		OriginalNo: inv.OrgInvcNo, Status: inv.Status, Total: inv.Total.StringFixed(2), Attempts: inv.Attempts,
		NextAttempt: inv.NextAttemptAt, ResultCode: inv.ResultCd, LastError: inv.LastError,
		Signature: Dashed(inv.RcptSign), SignedAt: inv.SignedAt, CreatedAt: inv.CreatedAt}
	if inv.RcptNo != nil && inv.CUID != "" {
		v.CUInvoiceNo = inv.CUID + "/" + strconv.FormatUint(*inv.RcptNo, 10)
	}
	if full {
		if inv.Request != nil {
			v.Request = *inv.Request
		}
		if inv.Response != nil {
			v.Response = *inv.Response
		}
	}
	return v
}

// List handles GET /t/etims/invoices.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	pg := httpx.ParsePage(r)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", "all":
		status = ""
	case StatusPending, StatusSigned, StatusRejected, StatusReview, StatusCancelled:
	default:
		httpx.WriteError(w, r, httpx.ErrValidation.WithDetails(map[string]any{"status": "unknown status"}))
		return
	}
	rows, total, err := h.svc.repo.List(r.Context(), a.TenantID, ListFilter{Status: status,
		BranchIDs: visible(r, a), Search: pg.Query, Page: pg.Page, PerPage: pg.PerPage})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]InvoiceView, 0, len(rows))
	for _, inv := range rows {
		out = append(out, invoiceView(inv, false))
	}
	httpx.List(w, out, pg.Meta(total))
}

func (h *Handler) invoice(w http.ResponseWriter, r *http.Request) (identity.Actor, Invoice, bool) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return a, Invoice{}, false
	}
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return a, Invoice{}, false
	}
	inv, err := h.svc.repo.Invoice(r.Context(), a.TenantID, id)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return a, Invoice{}, false
	}
	if vis := visible(r, a); vis != nil && !contains(vis, inv.BranchID) {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return a, Invoice{}, false
	}
	return a, inv, true
}

// Get handles GET /t/etims/invoices/{id} (with the KRA request/response).
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	_, inv, ok := h.invoice(w, r)
	if !ok {
		return
	}
	httpx.OK(w, invoiceView(inv, true))
}

// Retry handles POST /t/etims/invoices/{id}/retry.
func (h *Handler) Retry(w http.ResponseWriter, r *http.Request) {
	a, inv, ok := h.invoice(w, r)
	if !ok {
		return
	}
	if err := h.svc.Retry(r.Context(), a.TenantID, inv.ID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "etims.invoice.retried", "etims_invoice", strconv.FormatUint(inv.ID, 10),
		map[string]any{"trader_invoice_no": inv.TrdInvcNo})
	h.svc.SendTenantSoon(a.TenantID)
	httpx.NoContent(w)
}

// SendNow handles POST /t/etims/send-now: process this tenant's queues now.
func (h *Handler) SendNow(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	if err := h.svc.SweepTenant(r.Context(), a.TenantID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.svc.repo.Summary(r.Context(), a.TenantID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

// ItemClasses handles GET /t/etims/item-classes?q=.
func (h *Handler) ItemClasses(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 2 {
		httpx.OK(w, []ItemClass{})
		return
	}
	out, err := h.svc.repo.SearchItemClasses(r.Context(), q, 30)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []ItemClass{}
	}
	httpx.OK(w, out)
}

// Codes handles GET /t/etims/codes/{class} (10 qty units, 17 packaging, 05 countries).
func (h *Handler) Codes(w http.ResponseWriter, r *http.Request) {
	class := chi.URLParam(r, "class")
	if class != ClassQtyUnit && class != ClassPkgUnit && class != ClassNation {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	out, err := h.svc.repo.Codes(r.Context(), class)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []Code{}
	}
	httpx.OK(w, out)
}

// branchAllowed keeps a branch-limited manager to their own branches.
func (h *Handler) branchAllowed(r *http.Request, a identity.Actor, branch string) bool {
	vis := visible(r, a)
	if vis == nil {
		return true
	}
	b, err := h.svc.repo.BranchByPublicID(r.Context(), a.TenantID, branch)
	return err == nil && contains(vis, b.ID)
}

func contains(v []uint64, x uint64) bool {
	for _, y := range v {
		if y == x {
			return true
		}
	}
	return false
}

func (h *Handler) log(r *http.Request, action, entity, id string, data map[string]any) {
	if h.audit == nil {
		return
	}
	h.audit.Log(r.Context(), audit.FromRequest(r, audit.Entry{
		Action: action, EntityType: entity, EntityID: id, Data: data,
	}))
}

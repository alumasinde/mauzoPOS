package reports

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
)

// Handler serves the report endpoints.
type Handler struct {
	svc *Service
}

// NewHandler builds the handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// ErrBadGroupBy rejects an unknown grouping/invReport value.
var ErrBadGroupBy = httpx.NewError(422, "bad_report", "Unknown report or grouping.")

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0 && a.Type == identity.ActorUser
}

func platformActor(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.Type == identity.ActorPlatformUser
}

// filter parses ?from&until&branch_id&days into a branch-scoped Filter.
func (h *Handler) filter(r *http.Request, a identity.Actor) (Filter, error) {
	var f Filter
	q := r.URL.Query()
	if v := q.Get("from"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err == nil {
			f.From = &t
		}
	}
	if v := q.Get("until"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err == nil {
			u := t.Add(24 * time.Hour)
			f.To = &u
		}
	}
	f.Days, _ = strconv.Atoi(q.Get("days"))
	return h.svc.scoped(r.Context(), a, f, q.Get("branch_id"))
}

// Sales handles GET /t/reports/sales?group_by=day|product|category|cashier|branch|payment.
func (h *Handler) Sales(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.filter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	groupBy := r.URL.Query().Get("group_by")
	if groupBy == "" {
		groupBy = "day"
	}
	rep, err := h.svc.Sales(r.Context(), a, f, groupBy)
	if err != nil {
		httpx.WriteError(w, r, ErrBadGroupBy)
		return
	}
	httpx.OK(w, rep)
}

// Tax handles GET /t/reports/tax.
func (h *Handler) Tax(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.filter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rep, err := h.svc.Tax(r.Context(), a, f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, rep)
}

// Inventory handles GET /t/reports/inventory?report=valuation|movements|expiry|dead_stock.
func (h *Handler) Inventory(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.filter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out any
	switch r.URL.Query().Get("report") {
	case "", "valuation":
		out, err = h.svc.Valuation(r.Context(), a, f)
	case "movements":
		out, err = h.svc.Movements(r.Context(), a, f)
	case "expiry":
		out, err = h.svc.Expiry(r.Context(), a, f)
	case "dead_stock":
		out, err = h.svc.DeadStock(r.Context(), a, f)
	default:
		err = ErrBadGroupBy
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

// Mpesa handles GET /t/reports/mpesa.
func (h *Handler) Mpesa(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.filter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rep, err := h.svc.Mpesa(r.Context(), a, f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, rep)
}

// Branches handles GET /t/reports/branches — consolidated multi-branch view.
func (h *Handler) Branches(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.filter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := h.svc.Branches(r.Context(), a, f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, rows)
}

// Export handles GET /t/reports/export/{name}?format=csv|xlsx.
func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f, err := h.filter(r, a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	name := chi.URLParam(r, "name")
	// Exporting a report also requires the report's own view permission.
	viewPerm := map[string]string{
		"sales": PermSalesView, "tax": PermTaxView, "inventory": PermInventoryView,
		"mpesa": PermFinancialView, "branches": PermFinancialView,
	}[name]
	if viewPerm == "" || !a.Can(viewPerm) {
		httpx.WriteError(w, r, ErrBadGroupBy)
		return
	}
	groupBy := q.Get("group_by")
	if groupBy == "" {
		groupBy = "day"
	}
	t, err := h.svc.Export(r.Context(), a, name, f, groupBy, q.Get("report"))
	if err != nil {
		httpx.WriteError(w, r, ErrBadGroupBy)
		return
	}
	var buf bytes.Buffer
	format := strings.ToLower(q.Get("format"))
	switch format {
	case "xlsx":
		err = t.WriteXLSX(&buf)
	case "pdf":
		err = t.WritePDF(&buf, exportTitle(name, groupBy, q.Get("report")), periodLabel(f), time.Now())
	default:
		format = "csv"
		err = t.WriteCSV(&buf)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", map[string]string{
		"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"pdf":  "application/pdf",
		"csv":  "text/csv; charset=utf-8",
	}[format])
	w.Header().Set("Content-Disposition", `attachment; filename="`+t.Name+`.`+format+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// Analytics handles GET /platform/analytics/overview.
func (h *Handler) Analytics(w http.ResponseWriter, r *http.Request) {
	if _, ok := platformActor(r); !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	o, err := h.svc.PlatformOverview(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, o)
}

// SyncTills handles GET /platform/analytics/sync: tills across every
// tenant that need attention (backlog, refused uploads, conflicts, silent).
func (h *Handler) SyncTills(w http.ResponseWriter, r *http.Request) {
	if _, ok := platformActor(r); !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	out, err := h.svc.repo.TillsNeedingAttention(r.Context(), 200)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

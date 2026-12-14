package syncmon

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/audit"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	mw "mauzo/internal/core/middleware"
	"mauzo/internal/core/tenancy"
)

// Handler serves /t/sync.
type Handler struct {
	svc   *Service
	audit *audit.Writer
}

// NewHandler builds the handler.
func NewHandler(svc *Service, aw *audit.Writer) *Handler { return &Handler{svc: svc, audit: aw} }

// TenantRoutes mounts the back-office sync endpoints.
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/sync", func(r chi.Router) {
		r.With(mw.Can(PermSyncView)).Get("/overview", h.Overview)
		r.With(mw.Can(PermSyncView)).Get("/conflicts", h.Conflicts)
		r.With(mw.Can(PermSyncManage)).Post("/conflicts/{id}/resolve", h.Resolve)
		r.With(mw.Can(PermSyncView)).Get("/dead-letters", h.DeadLetters)
		r.With(mw.Can(PermSyncManage)).Post("/dead-letters/{id}/retry", h.Retry)
		r.With(mw.Can(PermSyncManage)).Post("/dead-letters/{id}/dismiss", h.Dismiss)
	})
}

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0 && a.Type == identity.ActorUser
}

// branches is the actor's visible branches (nil = all), narrowed to the
// branch picked in the top bar (X-Branch-Id) when there is one.
func branches(r *http.Request, a identity.Actor) []uint64 {
	if picked, ok := tenancy.BranchID(r.Context()); ok && picked != 0 {
		return []uint64{picked}
	}
	if a.Access.AllBranches {
		return nil
	}
	return a.Access.Branches
}

func listFilter(r *http.Request, a identity.Actor) ListFilter {
	q := r.URL.Query()
	f := ListFilter{Status: q.Get("status"), Kind: q.Get("kind"), BranchIDs: branches(r, a)}
	if f.Status == "all" {
		f.Status = ""
	} else if f.Status == "" {
		f.Status = "open"
	}
	f.Page, _ = strconv.Atoi(q.Get("page"))
	f.PerPage, _ = strconv.Atoi(q.Get("per_page"))
	return f
}

// Overview handles GET /t/sync/overview.
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	out, err := h.svc.Overview(r.Context(), a.TenantID, branches(r, a))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

// Conflicts handles GET /t/sync/conflicts?status=open|resolved|all&kind=.
func (h *Handler) Conflicts(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	f := listFilter(r, a)
	items, total, err := h.svc.Conflicts(r.Context(), a.TenantID, f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"items": items, "total": total})
}

type noteBody struct {
	Note string `json:"note"`
}

// Resolve handles POST /t/sync/conflicts/{id}/resolve {note}.
func (h *Handler) Resolve(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in noteBody
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.svc.ResolveConflict(r.Context(), a.TenantID, branches(r, a), id, a.ID, in.Note); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "sync.conflict.resolved", "sync_conflict", id, map[string]any{"note": in.Note})
	httpx.NoContent(w)
}

// DeadLetters handles GET /t/sync/dead-letters?status=open|resolved|dismissed|all.
func (h *Handler) DeadLetters(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	items, total, err := h.svc.DeadLetters(r.Context(), a.TenantID, listFilter(r, a))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"items": items, "total": total})
}

// Retry handles POST /t/sync/dead-letters/{id}/retry.
func (h *Handler) Retry(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	id := chi.URLParam(r, "id")
	res, err := h.svc.RetryDeadLetter(r.Context(), a.TenantID, branches(r, a), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "sync.dead_letter.retried", "sync_dead_letter", id, map[string]any{
		"status": res.Status, "sale_id": res.SaleID, "code": res.Code})
	httpx.OK(w, res)
}

// Dismiss handles POST /t/sync/dead-letters/{id}/dismiss {note}.
func (h *Handler) Dismiss(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in noteBody
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.svc.DismissDeadLetter(r.Context(), a.TenantID, branches(r, a), id, a.ID, in.Note); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "sync.dead_letter.dismissed", "sync_dead_letter", id, map[string]any{"note": in.Note})
	httpx.NoContent(w)
}

func (h *Handler) log(r *http.Request, action, entity, id string, data map[string]any) {
	if h.audit == nil {
		return
	}
	h.audit.Log(r.Context(), audit.FromRequest(r, audit.Entry{
		Action: action, EntityType: entity, EntityID: id, Data: data,
	}))
}

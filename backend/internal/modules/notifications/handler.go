package notifications

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
)

// Handler serves the notification feed endpoints. Every authenticated tenant
// user has a feed; sources are permission-filtered inside the service.
type Handler struct {
	svc *Service
}

// NewHandler builds the handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func actorOf(r *http.Request) (identity.Actor, bool) {
	a, ok := identity.ActorFrom(r.Context())
	return a, ok && a.TenantID != 0 && a.Type == identity.ActorUser
}

// Feed handles GET /t/notifications → {items, unread}.
func (h *Handler) Feed(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	items, unread, err := h.svc.Feed(r.Context(), a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"items": items, "unread": unread})
}

// Read handles POST /t/notifications/read {keys:[...]}.
func (h *Handler) Read(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	var in struct {
		Keys []string `json:"keys"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.svc.MarkRead(r.Context(), a, in.Keys); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// ReadAll handles POST /t/notifications/read-all - dismisses the whole feed.
func (h *Handler) ReadAll(w http.ResponseWriter, r *http.Request) {
	a, ok := actorOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrUnauthorized)
		return
	}
	items, _, err := h.svc.Feed(r.Context(), a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	keys := make([]string, 0, len(items))
	for _, n := range items {
		keys = append(keys, n.Key)
	}
	if err := h.svc.MarkRead(r.Context(), a, keys); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// TenantRoutes mounts /t/notifications (no permission gate: the bell is for
// every tenant user; sources are permission-filtered in the feed).
func TenantRoutes(r chi.Router, h *Handler) {
	r.Route("/notifications", func(r chi.Router) {
		r.Get("/", h.Feed)
		r.Post("/read", h.Read)
		r.Post("/read-all", h.ReadAll)
	})
}

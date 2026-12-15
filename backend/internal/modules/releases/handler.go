package releases

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"mauzo/internal/core/audit"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	mw "mauzo/internal/core/middleware"
)

// Handler serves /platform/app-releases.
type Handler struct {
	svc   *Service
	audit *audit.Writer
}

// NewHandler builds the handler.
func NewHandler(svc *Service, aw *audit.Writer) *Handler { return &Handler{svc: svc, audit: aw} }

// PlatformRoutes mounts the release admin endpoints.
func PlatformRoutes(r chi.Router, h *Handler) {
	r.Route("/app-releases", func(r chi.Router) {
		r.With(mw.Can(PermView)).Get("/", h.List)
		r.With(mw.Can(PermManage)).Post("/", h.Publish)
		r.With(mw.Can(PermManage)).Post("/{id}/withdraw", h.Withdraw)
	})
}

// List handles GET /platform/app-releases.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, out)
}

// Publish handles POST /platform/app-releases.
func (h *Handler) Publish(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, _ := identity.ActorFrom(r.Context())
	rel, err := h.svc.Publish(r.Context(), in, a.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "app_release.published", rel.ID, map[string]any{"version": rel.Version, "channel": rel.Channel,
		"min_supported": rel.MinSupported})
	httpx.Created(w, rel)
}

// Withdraw handles POST /platform/app-releases/{id}/withdraw.
func (h *Handler) Withdraw(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, ErrNotFound)
		return
	}
	if err := h.svc.Withdraw(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log(r, "app_release.withdrawn", id, nil)
	httpx.NoContent(w)
}

func (h *Handler) log(r *http.Request, action string, id uint64, data map[string]any) {
	if h.audit == nil {
		return
	}
	h.audit.Log(r.Context(), audit.FromRequest(r, audit.Entry{
		Action: action, EntityType: "app_release", EntityID: strconv.FormatUint(id, 10), Data: data,
	}))
}

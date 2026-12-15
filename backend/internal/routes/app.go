// Package routes is the master router. It applies global middleware and mounts
// every module's routes under the correct authentication context. Modules own
// their route definitions in modules/<name>/routes.go.
package routes

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"mauzo/internal/app"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/identity"
	mw "mauzo/internal/core/middleware"
	auditmod "mauzo/internal/modules/audit"
	"mauzo/internal/modules/auth"
	"mauzo/internal/modules/branches"
	"mauzo/internal/modules/businesstypes"
	"mauzo/internal/modules/butchery"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/credit"
	"mauzo/internal/modules/customers"
	"mauzo/internal/modules/dashboard"
	"mauzo/internal/modules/delivery"
	"mauzo/internal/modules/etims"
	"mauzo/internal/modules/inventory"
	"mauzo/internal/modules/loyalty"
	"mauzo/internal/modules/mpesa"
	"mauzo/internal/modules/notifications"
	"mauzo/internal/modules/onboarding"
	"mauzo/internal/modules/pos"
	"mauzo/internal/modules/pricing"
	"mauzo/internal/modules/purchasing"
	"mauzo/internal/modules/receipts"
	"mauzo/internal/modules/registry"
	"mauzo/internal/modules/releases"
	"mauzo/internal/modules/reports"
	"mauzo/internal/modules/roles"
	"mauzo/internal/modules/sales"
	"mauzo/internal/modules/settings"
	"mauzo/internal/modules/shifts"
	"mauzo/internal/modules/subscriptions"
	"mauzo/internal/modules/syncmon"
	"mauzo/internal/modules/system"
	"mauzo/internal/modules/tax"
	"mauzo/internal/modules/tenants"
	"mauzo/internal/modules/terminals"
	"mauzo/internal/modules/users"
)

// New builds the HTTP router: global middleware and module routes.
func New(c *app.Container) http.Handler {
	r := chi.NewRouter()
	// The real client address first: everything after it (rate limit, audit,
	// logs) must see the customer, not nginx.
	r.Use(mw.ClientIP(c.Config.TrustedProxies))
	r.Use(chimw.RequestID)
	if c.Metrics != nil {
		r.Use(c.Metrics.Middleware)
	}
	r.Use(mw.RequestLogger(c.Log))
	r.Use(mw.Recoverer)
	r.Use(mw.CORS(c.Config.HTTP.AllowedOrigins))

	r.NotFound(func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, httpx.ErrNotFound) })
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NewError(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed."))
	})

	system.Routes(r, c.System)
	if c.Metrics != nil {
		// Scraped from inside the deployment network; nginx never exposes it.
		r.Method(http.MethodGet, "/metrics", c.Metrics.Handler(c.Config.MetricsToken))
	}

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(c.RateLimiter.Handler)
		r.Route("/platform", func(r chi.Router) { platformRoutes(r, c) })
		r.Route("/t", func(r chi.Router) { tenantRoutes(r, c) })
		r.Route("/pos", func(r chi.Router) { posRoutes(r, c) })
		r.Route("/hooks", func(r chi.Router) { webhookRoutes(r, c) })
	})
	return r
}

// platformRoutes: platform-admin auth context. Public auth endpoints sit next
// to a group guarded by platform sessions.
func platformRoutes(r chi.Router, c *app.Container) {
	auth.PublicRoutes(r, c.Auth, "platform")
	r.Group(func(r chi.Router) {
		r.Use(mw.Authenticate(c.AuthSvc))
		r.Use(mw.RequireActor(identity.ActorPlatformUser))
		auth.PrivateRoutes(r, c.Auth)
		tenants.Routes(r, c.Tenants)
		users.PlatformRoutes(r, c.PlatformUsers)
		auditmod.PlatformRoutes(r, c.AuditLogs)
		businesstypes.PlatformRoutes(r, c.BusinessTypes)
		subscriptions.PlatformRoutes(r, c.Plans)
		registry.PlatformRoutes(r, c.Modules)
		reports.PlatformRoutes(r, c.Reports)
		tax.PlatformRoutes(r, c.Tax)
		releases.PlatformRoutes(r, c.Releases)
	})
}

// tenantRoutes: tenant employee auth context.
func tenantRoutes(r chi.Router, c *app.Container) {
	auth.PublicRoutes(r, c.Auth, "tenant")
	r.Group(func(r chi.Router) {
		r.Use(mw.Authenticate(c.AuthSvc))
		r.Use(mw.RequireActor(identity.ActorUser))
		r.Use(mw.BranchScope(c.BranchSvc))
		auth.PrivateRoutes(r, c.Auth)
		auditmod.TenantRoutes(r, c.AuditLogs)
		dashboard.TenantRoutes(r)
		registry.TenantRoutes(r, c.Modules)
		roles.TenantRoutes(r, c.Roles)
		users.TenantRoutes(r, c.Employees)
		settings.TenantRoutes(r, c.Settings)
		branches.TenantRoutes(r, c.Branches)
		terminals.TenantRoutes(r, c.Terminals)
		catalog.TenantRoutes(r, c.Catalog, c.CatalogTax)
		inventory.TenantRoutes(r, c.Inventory, c.InventoryDocs)
		pricing.TenantRoutes(r, c.Pricing)
		customers.TenantRoutes(r, c.Customers)
		sales.TenantRoutes(r, c.Sales)
		credit.TenantRoutes(r, c.Credit)
		loyalty.TenantRoutes(r, c.Loyalty)
		delivery.TenantRoutes(r, c.Delivery)
		butchery.TenantRoutes(r, c.Butchery)
		receipts.TenantRoutes(r, c.Receipts)
		mpesa.TenantRoutes(r, c.MPesa)
		shifts.TenantRoutes(r, c.Shifts)
		purchasing.TenantRoutes(r, c.Purchasing)
		reports.TenantRoutes(r, c.Reports)
		notifications.TenantRoutes(r, c.Notifications)
		syncmon.TenantRoutes(r, c.Sync)
		tax.TenantRoutes(r, c.Tax)
		etims.TenantRoutes(r, c.Etims)
		onboarding.TenantRoutes(r, c.Onboarding)
	})
}

// posRoutes: device-token auth context. POST /pos/activate is public but
// one-time-code guarded; everything else needs the terminal bearer token.
func posRoutes(r chi.Router, c *app.Container) {
	pos.PublicRoutes(r, c.POS)
	r.Group(func(r chi.Router) {
		r.Use(pos.DeviceAuth(c.POSSvc))
		pos.DeviceRoutes(r, c.POS)
	})
}

// webhookRoutes: provider callbacks - M-Pesa Daraja now, eTIMS later.
func webhookRoutes(r chi.Router, c *app.Container) {
	mpesa.HookRoutes(r, c.MPesa)
}

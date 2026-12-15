// Package app wires configuration, infrastructure and modules together.
// Each module contributes its handlers here; routes/app.go mounts them.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/config"
	"mauzo/internal/core/audit"
	"mauzo/internal/core/db"
	"mauzo/internal/core/logger"
	"mauzo/internal/core/mail"
	"mauzo/internal/core/metrics"
	"mauzo/internal/core/middleware"
	coresettings "mauzo/internal/core/settings"
	auditmod "mauzo/internal/modules/audit"
	"mauzo/internal/modules/auth"
	"mauzo/internal/modules/branches"
	"mauzo/internal/modules/businesstypes"
	"mauzo/internal/modules/butchery"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/credit"
	"mauzo/internal/modules/customers"
	"mauzo/internal/modules/delivery"
	"mauzo/internal/modules/etims"
	"mauzo/internal/modules/inventory"
	"mauzo/internal/modules/liquor"
	"mauzo/internal/modules/loyalty"
	"mauzo/internal/modules/mpesa"
	"mauzo/internal/modules/notifications"
	"mauzo/internal/modules/onboarding"
	"mauzo/internal/modules/pos"
	"mauzo/internal/modules/pricing"
	"mauzo/internal/modules/purchasing"
	"mauzo/internal/modules/receipts"
	_ "mauzo/internal/modules/registerall" // complete permission registry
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
	"mauzo/internal/worker"
	"mauzo/pkg/barcode"
)

// Version is overridden at build time: -ldflags "-X mauzo/internal/app.Version=1.2.3"
var Version = "dev"

// Container holds shared infrastructure and every module's handlers.
type Container struct {
	Config      config.Config
	Log         *slog.Logger
	DB          *sqlx.DB
	RateLimiter *middleware.RateLimiter
	Audit       *audit.Writer
	Metrics     *metrics.Registry

	// Services shared by routes (middleware) and boot tasks.
	AuthSvc     *auth.Service
	RoleSvc     *roles.Service
	RegistrySvc *registry.Service
	BranchSvc   *branches.Service

	// Module handlers (one field per module).
	System        *system.Handler
	Auth          *auth.Handler
	Tenants       *tenants.Handler
	PlatformUsers *users.PlatformUserHandler
	Employees     *users.EmployeeHandler
	AuditLogs     *auditmod.Handler
	BusinessTypes *businesstypes.Handler
	Plans         *subscriptions.Handler
	Settings      *settings.Handler
	Branches      *branches.Handler
	Terminals     *terminals.Handler
	Catalog       *catalog.Handler
	CatalogTax    *catalog.TaxonomyHandler
	Inventory     *inventory.Handler
	InventoryDocs *inventory.DocsHandler
	Pricing       *pricing.Handler
	Onboarding    *onboarding.Handler
	Roles         *roles.Handler
	Modules       *registry.Handler
	POS           *pos.Handler
	POSSvc        *pos.Service
	Customers     *customers.Handler
	Sales         *sales.Handler
	Receipts      *receipts.Handler
	MPesa         *mpesa.Handler
	Shifts        *shifts.Handler
	Purchasing    *purchasing.Handler
	Reports       *reports.Handler
	Notifications *notifications.Handler
	Sync          *syncmon.Handler
	Tax           *tax.Handler
	Etims         *etims.Handler
	Releases      *releases.Handler
	Credit        *credit.Handler
	Loyalty       *loyalty.Handler
	Delivery      *delivery.Handler
	Butchery      *butchery.Handler

	// Jobs are the background jobs cmd/worker runs.
	Jobs []worker.Job
}

// NewContainer builds the logger, database pool and module services.
func NewContainer(ctx context.Context, cfg config.Config) (*Container, error) {
	log := logger.New(cfg.Log.Level, cfg.IsDevelopment())
	slog.SetDefault(log)

	conn, err := db.Open(ctx, cfg.DB, cfg.DB.Name)
	if err != nil {
		return nil, err
	}

	auditW := audit.NewWriter(conn, log)
	mailer := mail.New(cfg.Mail, log)
	params := cfg.Auth.Argon2Params()

	tenantRepo, platformUserRepo, userRepo := tenants.NewRepo(conn), users.NewPlatformUserRepo(conn), users.NewUserRepo(conn)

	// Plans gate modules; module enablement and roles feed per-request access.
	planSvc := subscriptions.NewService(subscriptions.NewRepo(conn), cfg.Onboarding.TrialDays)
	registrySvc := registry.NewService(registry.NewRepo(conn), planSvc)
	planSvc.OnPlanChange(registrySvc.Invalidate)
	roleRepo := roles.NewRepo(conn)
	accessSvc := roles.NewAccessService(roleRepo, registrySvc, userRepo)
	roleSvc := roles.NewService(roleRepo, accessSvc)

	authSvc := authStack(cfg, conn, tenantRepo, platformUserRepo, userRepo, mailer, auditW, accessSvc)

	tenantSvc, settingsStore, btSvc, branchSvc, terminalSvc := tenantTooling(conn, tenantRepo, authSvc, roleSvc, registrySvc)

	catalogSvc, taxSvc, err := catalogStack(conn, cfg, settingsStore) // taxonomy, products, images
	if err != nil {
		return nil, err
	}
	pricingSvc, promoSvc, invSvc := stockPricingStack(conn, catalogSvc, taxSvc, branchSvc)
	customerSvc := customers.NewService(customers.NewRepo(conn))
	salesSvc := sales.NewService(conn, sales.NewRepo(conn), catalogSvc, pricingSvc, promoSvc, invSvc, customerSvc)
	posSvc, mpesaSvc, receiptSvc, shiftSvc, err := posPaymentsStack(conn, cfg, auditW, salesSvc)
	if err != nil {
		return nil, err
	}
	fiscal, err := fiscalStack(conn, cfg, log, auditW, catalogSvc, salesSvc, posSvc, receiptSvc)
	if err != nil {
		return nil, err
	}
	userSvc := users.NewUserService(userRepo, params,
		users.Deps{Roles: roleSvc, Branches: branchSvc, Sessions: authSvc, Seats: planSvc, Access: accessSvc})

	onboardH := onboardingStack(tenantSvc, btSvc, planSvc, registrySvc, branchSvc, userSvc, settingsStore, terminalSvc)
	purchasingH, reportsH, notifH := opsStack(conn, auditW, invSvc, catalogSvc, branchSvc)
	growth := growthStack(conn, registrySvc, customerSvc, salesSvc, invSvc, catalogSvc,
		purchasing.NewRepo(conn))

	return &Container{
		Config: cfg, Log: log, DB: conn,
		RateLimiter: middleware.NewRateLimiter(cfg.HTTP.RateLimitRPS, cfg.HTTP.RateLimitBurst),
		Metrics:     newMetrics(conn), Audit: auditW,
		AuthSvc: authSvc, RoleSvc: roleSvc, RegistrySvc: registrySvc, BranchSvc: branchSvc,
		System:  system.NewHandler(Version, map[string]system.Pinger{"database": conn}),
		Auth:    auth.NewHandler(authSvc, auditW),
		Tenants: tenants.NewHandler(tenantSvc, auditW),
		PlatformUsers: users.NewPlatformUserHandler(
			users.NewPlatformUserService(platformUserRepo, params), auditW),
		Employees:     users.NewEmployeeHandler(userSvc, auditW),
		AuditLogs:     auditmod.NewHandler(auditmod.NewRepo(conn)),
		BusinessTypes: businesstypes.NewHandler(btSvc),
		Plans:         subscriptions.NewHandler(planSvc),
		Settings:      settings.NewHandler(settingsStore),
		Branches:      branches.NewHandler(branchSvc),
		Terminals:     terminals.NewHandler(terminalSvc),
		Catalog:       catalog.NewHandler(catalogSvc, taxSvc),
		CatalogTax:    catalog.NewTaxonomyHandler(taxSvc),
		Inventory:     inventory.NewHandler(invSvc),
		InventoryDocs: inventory.NewDocsHandler(invSvc),
		Pricing:       pricing.NewHandler(pricingSvc, promoSvc, branchSvc),
		Onboarding:    onboardH,
		Roles:         roles.NewHandler(roleSvc, auditW),
		Modules:       registry.NewHandler(registrySvc, tenantSvc, auditW),
		POS:           pos.NewHandler(posSvc, registrySvc), POSSvc: posSvc,
		Customers: customers.NewHandler(customerSvc),
		Sales:     sales.NewHandler(salesSvc, branchSvc), Receipts: receipts.NewHandler(receiptSvc, salesSvc),
		MPesa: mpesa.NewHandler(mpesaSvc), Shifts: shifts.NewHandler(shiftSvc),
		Purchasing: purchasingH, Reports: reportsH, Notifications: notifH,
		Sync: syncHandler(conn, auditW, posSvc),
		Tax:  fiscal.tax, Etims: fiscal.etims, Releases: fiscal.releases, Jobs: fiscal.jobs,
		Credit: growth.credit, Loyalty: growth.loyalty, Delivery: growth.delivery,
		Butchery: growth.butchery,
	}, nil
}

// growthParts are the Phase 16 optional-module handlers.
type growthParts struct {
	credit   *credit.Handler
	loyalty  *loyalty.Handler
	delivery *delivery.Handler
	butchery *butchery.Handler
}

// growthStack builds the Phase 16 industry modules and binds them into the
// sales pipeline: loyalty posts movements inside the sale transaction, the
// liquor gate checks restricted lines before payment validation.
func growthStack(conn *sqlx.DB, registrySvc *registry.Service, customerSvc *customers.Service,
	salesSvc *sales.Service, invSvc *inventory.Service, catalogSvc *catalog.Service,
	purchasingRepo *purchasing.Repo) growthParts {
	custRepo := customers.NewRepo(conn)
	loyaltySvc := loyalty.NewService(conn, loyalty.NewRepo(conn), registrySvc, custRepo)
	salesSvc.BindLoyalty(loyaltySvc)
	salesSvc.BindAgeGate(liquor.NewService(conn, registrySvc))
	return growthParts{
		credit:   credit.NewHandler(credit.NewService(conn, credit.NewRepo(conn), custRepo)),
		loyalty:  loyalty.NewHandler(loyaltySvc),
		delivery: delivery.NewHandler(delivery.NewService(conn, delivery.NewRepo(conn), custRepo)),
		butchery: butchery.NewHandler(butchery.NewService(conn, butchery.NewRepo(conn),
			catalogSvc, invSvc, purchasingRepo)),
	}
}

// fiscalStack builds the tax engine and the KRA eTIMS integration: sales
// price VAT from the effective-dated rates; the till submits each sale and
// receipts carry KRA's stamp.
func fiscalStack(conn *sqlx.DB, cfg config.Config, log *slog.Logger, auditW *audit.Writer, catalogSvc *catalog.Service,
	salesSvc *sales.Service, posSvc *pos.Service, receiptSvc *receipts.Service) (fiscalParts, error) {
	vatSvc := tax.NewService(conn)
	salesSvc.BindTax(vatSvc)
	catalogSvc.SetTaxRates(func(ctx context.Context, code string) (decimal.Decimal, error) {
		return vatSvc.RateAt(ctx, code, time.Now())
	})
	etimsSvc, err := etims.NewService(conn, etims.NewRepo(conn), etimsKey(cfg), cfg.EtimsBaseURL, vatSvc, log)
	if err != nil {
		return fiscalParts{}, err
	}
	posSvc.BindFiscal(etimsSvc)
	receiptSvc.BindFiscal(etimsSvc)
	relSvc := releases.NewService(conn)
	posSvc.BindUpdates(relSvc)
	return fiscalParts{
		tax: tax.NewHandler(vatSvc, auditW), etims: etims.NewHandler(etimsSvc, auditW),
		releases: releases.NewHandler(relSvc, auditW),
		jobs:     []worker.Job{etims.NewJob(etimsSvc), tax.NewRefreshJob(vatSvc)},
	}, nil
}

// fiscalParts are the tax/eTIMS handlers, the POS release channel and their
// background jobs.
type fiscalParts struct {
	tax      *tax.Handler
	etims    *etims.Handler
	releases *releases.Handler
	jobs     []worker.Job
}

// etimsKey resolves the eTIMS key encryption key (dev falls back like M-Pesa).
func etimsKey(cfg config.Config) string {
	if cfg.EtimsKey != "" {
		return cfg.EtimsKey
	}
	if cfg.IsDevelopment() {
		return "dev-etims-key:" + cfg.DB.Name
	}
	return ""
}

// posPaymentsStack builds the till, M-Pesa and receipt services and binds the
// cross-module deps: sales consumes confirmed txns inside Complete, mpesa
// reads sales for allocation verification, the till initiates pushes and
// streams the feed.
func posPaymentsStack(conn *sqlx.DB, cfg config.Config, auditW *audit.Writer,
	salesSvc *sales.Service) (*pos.Service, *mpesa.Service, *receipts.Service, *shifts.Service, error) {
	posSvc := pos.NewService(conn, pos.NewRepo(conn))
	posSvc.BindSales(salesSvc)
	mpesaSvc, err := mpesa.NewService(conn, mpesa.NewRepo(conn),
		mpesaKey(cfg), cfg.PublicBaseURL, auditW)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	salesSvc.BindMpesa(mpesaSvc)
	mpesaSvc.BindSales(salesSvc)
	posSvc.BindMpesa(mpesaSvc)
	receiptSvc := receipts.NewService(conn, receipts.NewRepo(conn))
	posSvc.BindReceipts(receiptSvc)
	shiftSvc := shifts.NewService(conn, shifts.NewRepo(conn))
	salesSvc.BindShifts(shiftSvc)
	posSvc.BindShifts(shiftSvc)
	return posSvc, mpesaSvc, receiptSvc, shiftSvc, nil
}

// mpesaKey resolves the credential-encryption key. Production requires the env
// var; development derives a stable local key so saved configs keep working.
func mpesaKey(cfg config.Config) string {
	if cfg.MpesaCredKey != "" {
		return cfg.MpesaCredKey
	}
	if cfg.IsDevelopment() {
		return "dev-mpesa-key:" + cfg.DB.Name
	}
	return "" // NewService errors - a production boot without a key must fail
}

// tenantTooling builds the tenant-scoped services shared by onboarding and the
// back-office modules (kept out of NewContainer for readability).
func tenantTooling(
	conn *sqlx.DB, tenantRepo *tenants.Repo, authSvc *auth.Service,
	roleSvc *roles.Service, registrySvc *registry.Service,
) (*tenants.Service, *coresettings.Store, *businesstypes.Service, *branches.Service, *terminals.Service) {
	tenantSvc := tenants.NewService(tenantRepo, authSvc)
	tenantSvc.AddProvisioner(roleSvc)
	settingsStore := coresettings.NewStore(conn)
	btSvc := businesstypes.NewService(businesstypes.NewRepo(conn), settingsStore, tenantSvc, registrySvc)
	branchSvc := branches.NewService(conn, branches.NewRepo(conn))
	return tenantSvc, settingsStore, btSvc, branchSvc,
		terminals.NewService(terminals.NewRepo(conn), branchSvc)
}

// authStack builds the auth service with its repos and account stores (kept
// out of NewContainer for readability).
func authStack(
	cfg config.Config, conn *sqlx.DB, tenantRepo *tenants.Repo,
	platformUserRepo *users.PlatformUserRepo, userRepo *users.UserRepo,
	mailer mail.Mailer, auditW *audit.Writer, accessSvc *roles.AccessService,
) *auth.Service {
	return auth.NewService(cfg, auth.ServiceDeps{
		Sessions: auth.NewSessionRepo(conn),
		History:  auth.NewHistoryRepo(conn),
		Resets:   auth.NewResetRepo(conn),
		Platform: auth.NewPlatformAccountStore(platformUserRepo),
		Tenant:   auth.NewTenantAccountStore(userRepo),
		Tenants:  auth.NewTenantStore(tenantRepo),
		Mailer:   mailer,
		Audit:    auditW,
		Access:   accessSvc,
	})
}

// catalogStack builds the catalog module's services (kept out of NewContainer
// for readability).
func catalogStack(conn *sqlx.DB, cfg config.Config, settings *coresettings.Store) (
	*catalog.Service, *catalog.TaxonomyService, error) {
	imageStore, err := catalog.NewDiskImageStore(cfg.UploadDir)
	if err != nil {
		return nil, nil, err
	}
	taxRepo := catalog.NewTaxonomyRepo(conn)
	svc := catalog.NewService(conn, catalog.NewProductRepo(conn), taxRepo, imageStore)
	svc.SetScaleResolver(scaleResolver(settings))
	return svc, catalog.NewTaxonomyService(taxRepo), nil
}

// scaleResolver reads the tenant's pos.scale_barcode_prefix setting so stores
// can narrow the in-store scale range (e.g. only "21") and reuse the rest of
// 20-29 for normal barcodes. Falls back to the full default on missing/bad data.
func scaleResolver(settings *coresettings.Store) catalog.ScaleResolver {
	return func(ctx context.Context, tenantID uint64) barcode.ScaleConfig {
		cfg := barcode.DefaultScale()
		e, err := settings.Get(ctx, tenantID, "pos.scale_barcode_prefix")
		if err != nil {
			return cfg
		}
		var prefixes []string
		if json.Unmarshal(e.Value, &prefixes) == nil && len(prefixes) > 0 {
			cfg.Prefixes = prefixes
		}
		return cfg
	}
}

// stockPricingStack builds the inventory + pricing services (kept out of
// NewContainer for readability).
func stockPricingStack(conn *sqlx.DB, catalogSvc *catalog.Service, taxSvc *catalog.TaxonomyService,
	branchSvc *branches.Service) (*pricing.Service, *pricing.PromoService, *inventory.Service) {
	repo := pricing.NewRepo(conn)
	pricingSvc := pricing.NewService(conn, repo, catalogSvc, branchSvc)
	promoSvc := pricing.NewPromoService(conn, repo, catalogSvc, taxSvc)
	catalogSvc.WatchPrices(pricingSvc.RecordPrice)
	invSvc := inventory.NewService(conn, inventory.NewRepo(conn),
		inventory.NewDocsRepo(conn), catalogSvc, branchSvc)
	return pricingSvc, promoSvc, invSvc
}

// onboardingStack builds the setup-wizard handler (kept out of NewContainer
// for readability).
func onboardingStack(tenantSvc *tenants.Service, btSvc *businesstypes.Service,
	planSvc *subscriptions.Service, registrySvc *registry.Service, branchSvc *branches.Service,
	userSvc *users.UserService, settingsStore *coresettings.Store, terminalSvc *terminals.Service) *onboarding.Handler {
	return onboarding.NewHandler(onboarding.NewService(onboarding.Deps{
		Tenants: tenantSvc, Types: btSvc, Profile: btSvc, Plans: planSvc, Subs: planSvc,
		Mods: registrySvc, Branch: branchSvc, Admins: userSvc, Prefs: settingsStore, Term: terminalSvc,
	}))
}

// opsStack builds the Phase 11/13 handlers: purchasing reaches into inventory,
// catalog and branches; reports and notifications are feed services.
func opsStack(conn *sqlx.DB, auditW *audit.Writer, invSvc *inventory.Service,
	catalogSvc *catalog.Service, branchSvc *branches.Service) (*purchasing.Handler, *reports.Handler, *notifications.Handler) {
	p := purchasing.NewHandler(
		purchasing.NewService(conn, purchasing.NewRepo(conn), purchasing.NewOrdersRepo(conn),
			invSvc, catalogSvc, branchSvc), auditW)
	r := reports.NewHandler(reports.NewService(conn, reports.NewRepo(conn), branchSvc))
	n := notifications.NewHandler(notifications.NewService(conn, notifications.NewRepo(conn)))
	return p, r, n
}

// Close releases container resources (the database pool).
func (c *Container) Close() error {
	return c.DB.Close()
}

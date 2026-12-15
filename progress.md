# Mauzo POS - Progress Tracker

**Legend:** ⬜ Not started · 🟡 In progress · ✅ Done · ⛔ Blocked · ➖ Not applicable

**Columns:** **DB** = schema + migration + seed · **API** = repo, service, handler, routes,
permissions, validation · **UI** = working Svelte screen(s) wired to the API · **Tests** =
automated unit/integration tests · **Status** = overall (✅ only when every applicable
column is ✅ and docs are updated).

> Rule: a feature that only has a visual interface is **not done**. Money, payment,
> inventory, tax and authorization features must work end to end before you tick them.

---

## Summary

| # | Phase | Status |
|---|---|---|
| 0 | Project foundation & tooling | 🟡 (CI not yet run - no remote) |
| 1 | Platform foundation, tenants & authentication | ✅ |
| 2 | Business profiles & onboarding | ✅ |
| 3 | Module registry & permissions | ✅ (platform modules UI not yet clicked through) |
| 4 | Products, categories & barcodes | ✅ |
| 5 | Inventory & pricing | ✅ |
| 6 | POS desktop & checkout | ✅ |
| 7 | Sales & payments | ✅ |
| 8 | Receipt printing & designer | 🟡 (built + tested; designer and printing not yet verified by hand / on a printer) |
| 9 | M-Pesa integrations | ✅ |
| 10 | Tax engine & eTIMS | 🟡 (built + tested against a fake KRA OSCU; needs each business's KRA details and a sandbox run - see docs/etims.md) |
| 11 | Purchasing & suppliers | ✅ |
| 12 | Branches & cashier shifts | ✅ |
| 13 | Reports & analytics | ✅ |
| 14 | Offline synchronization | ✅ |
| 15 | Production deployment & monitoring (Docker) | 🟡 (stack, backups, metrics, CI, POS release channel done; code signing needs a certificate; Redis deferred (single replica); images not yet built on a real Docker host) |
| 16 | Industry modules (restaurant, butchery, loyalty…) | ⬜ |

---

## Phase 0 - Project foundation & tooling

| Feature | Status |
|---|---|
| Repo structure (`backend/`, `frontend/`, `docs/`) | ✅ |
| README.md, progress.md, docs/permissions.md | ✅ |
| `backend/go.mod`, small `cmd/api/main.go`, `cmd/worker`, `cmd/migrate` | ✅ |
| `internal/config` (env vars + `.env` in dev) | ✅ |
| `internal/app` container wiring + graceful shutdown | ✅ |
| `internal/routes/app.go` master router (`/platform`, `/t`, `/pos`, `/hooks` contexts) | ✅ |
| `core/db` pool, `WithTx`, tenant-scoped querier (+ integration tests) | ✅ |
| `core/httpx` JSON responses, error envelope, strict decode, pagination (+ tests) | ✅ |
| Middleware: request ID, slog logging, recover, CORS, rate limit (+ tests) | ✅ |
| `/healthz` and `/readyz` (+ tests, verified live against MariaDB) | ✅ |
| goose migrations (embedded) + `migrate up/down/status/seed/create` | ✅ |
| `core` audit_logs table (migration 00001) | ✅ |
| Background worker runner (`internal/worker`, panic-safe, + tests) | ✅ |
| `pkg/money` decimal helpers, rounding modes, allocation, cash increments (+ tests) | ✅ |
| Integration-test harness against the `mauzo_test` DB (`internal/testutil`) | ✅ |
| Frontend pnpm workspace (`packages/ui`, `api-client`, `types`, `utils`) | ✅ |
| Design tokens + base components (Button, TextField, DataTable, Modal, Toaster, Spinner, StatusDot) | ✅ |
| Scaffold `apps/platform`, `apps/web`, `apps/pos` (Svelte 5 + TS strict, SvelteKit 3) | ✅ |
| Wails shell `backend/desktop` building `MauzoPOS.exe` (Go↔UI binding, API check) | ✅ |
| Lint/format: `gofmt`, ESLint, Prettier, `svelte-check` passing | ✅ |
| `golangci-lint` config (`backend/.golangci.yml`) - run locally, **0 issues** | ✅ |
| `.gitignore`, `.gitattributes` | ✅ |
| CI pipeline `.github/workflows/ci.yml` - written, not yet run (no remote) | 🟡 |

## Phase 1 - Platform foundation, tenants & authentication

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| `core/security`: argon2id hashing, token generation | ➖ | ✅ | ➖ | ✅ | ✅ |
| Platform users (CRUD, roles) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Platform login / logout / sessions | ✅ | ✅ | ✅ | ✅ | ✅ |
| Platform MFA (TOTP) for privileged users | ✅ | ✅ | ✅ | ✅ | ✅ |
| Password recovery (email token) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Login history & session management (revoke) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Tenants: create / activate / suspend / view | ✅ | ✅ | ✅ | ✅ | ✅ |
| Tenant context middleware (tenant from token, never from the request) | ➖ | ✅ | ➖ | ✅ | ✅ |
| Tenant employee login (email/username + password) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Tenant optional MFA | ✅ | ✅ | ✅ | ✅ | ✅ |
| Audit log writer + platform audit log viewer | ✅ | ✅ | ✅ | ✅ | ✅ |
| Login rate limiting / lockout | ✅ | ✅ | ➖ | ✅ | ✅ |
| Platform dashboard shell (layout, nav, auth guard) | ➖ | ➖ | ✅ | ➖ | ✅ |
| Back-office shell (layout, auth guard) | ➖ | ➖ | ✅ | ➖ | ✅ |

## Phase 2 - Business profiles & onboarding

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Business types (supermarket, minimart, butchery, grocery, liquor, restaurant, custom) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Business profile templates (default modules, categories, settings, receipt, POS layout) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Profile Engine: apply profile to tenant (idempotent) | ✅ | ✅ | ➖ | ✅ | ✅ |
| Subscription plans & tenant subscriptions | ✅ | ✅ | ✅ | ✅ | ✅ |
| Onboarding wizard step 1-3: business info, type, profile | ✅ | ✅ | ✅ | ✅ | ✅ |
| Wizard step 4-5: plan, enabled modules | ✅ | ✅ | ✅ | ✅ | ✅ |
| Wizard step 6-7: branches, initial administrator | ✅ | ✅ | ✅ | ✅ | ✅ |
| Wizard step 8-10: tax, payment methods, receipt config | ✅ | ✅ | ✅ | ✅ | ✅ |
| Wizard step 11-12: terminal config, activation | ✅ | ✅ | ✅ | ✅ | ✅ |
| Tenant settings (key/value + JSON-schema validation) | ✅ | ✅ | ✅ | ✅ | ✅ |

## Phase 3 - Module registry & permissions

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Module registry (id, deps, permissions, config schema, availability, plan) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Dependency resolution on enable/disable | ➖ | ✅ | ✅ | ✅ | ✅ |
| Tenant module overrides + config | ✅ | ✅ | ✅ | ✅ | ✅ |
| `RequireModule` middleware (backend enforcement) | ➖ | ✅ | ➖ | ✅ | ✅ |
| Permission registry (`permissions.go` per module → DB sync, boot validation) | ✅ | ✅ | ➖ | ✅ | ✅ |
| Roles CRUD + default role templates per tenant | ✅ | ✅ | ✅ | ✅ | ✅ |
| `Can(perm)` middleware + branch-scope check | ➖ | ✅ | ➖ | ✅ | ✅ |
| Employees: CRUD, roles, branch assignment | ✅ | ✅ | ✅ | ✅ | ✅ |
| Dynamic navigation API (modules × permissions) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Platform: module & feature management screen | ➖ | ✅ | 🟡 | ✅ | 🟡 (built + type-checked, not yet clicked through) |

## Phase 4 - Products, categories & barcodes

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Categories / departments (tree) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Brands | ✅ | ✅ | ✅ | ✅ | ✅ |
| Units of measure + conversions | ✅ | ✅ | ✅ | ✅ | ✅ |
| Products: standard, service, packaged | ✅ | ✅ | ✅ | ✅ | ✅ |
| Variable-weight products (price per kg) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Product variants | ✅ | ✅ | ✅ | ✅ | ✅ |
| Composite / deposit products | ✅ | ✅ | ✅ | ✅ | ✅ |
| Multiple barcodes per product (+ pack-size barcodes) | ✅ | ✅ | ✅ | ✅ | ✅ |
| `pkg/barcode`: EAN/UPC validation, weighted-barcode parsing rules | ➖ | ✅ | ✅ | ✅ | ✅ |
| Custom attributes | ✅ | ✅ | ✅ | ✅ | ✅ |
| Product images (storage interface) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Import / export (CSV/XLSX) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Barcode label printing | ➖ | ✅ | ✅ | ✅ | ✅ |

## Phase 5 - Inventory & pricing

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Stock locations per branch | ✅ | ✅ | ✅ | ✅ | ✅ |
| Stock movement ledger (only way to change stock) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Stock balances (per branch / location) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Stock adjustments (reason codes, approval) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Stock transfers between branches | ✅ | ✅ | ✅ | ✅ | ✅ |
| Stocktaking / cycle counts | ✅ | ✅ | ✅ | ✅ | ✅ |
| Batch & expiry tracking + expiry alerts | ✅ | ✅ | ✅ | ✅ | ✅ |
| Wastage | ✅ | ✅ | ✅ | ✅ | ✅ |
| Reorder levels + low-stock alerts | ✅ | ✅ | ✅ | ✅ | ✅ |
| Inventory valuation (weighted average cost) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Price lists (per branch / customer group) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Bulk / tiered pricing | ✅ | ✅ | ✅ | ✅ | ✅ |
| Promotions engine (`pkg/pricecalc`) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Price change history + audit | ✅ | ✅ | ✅ | ✅ | ✅ |

## Phase 6 - POS desktop & checkout

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Terminal registration & activation (device identity, licence) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Local SQLite schema (`desktop/localdb`) | ✅ | ➖ | ➖ | ✅ | ✅ |
| Initial catalog / price / tax / cashier download | ✅ | ✅ | ✅ | ✅ | ✅ |
| Cashier selection + PIN login (argon2id, lockout) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Auto-lock + cashier switching | ➖ | ➖ | ✅ | ➖ | ✅ |
| Supervisor PIN authorization | ✅ | ✅ | ✅ | ✅ | ✅ |
| Checkout screen layout (per reference image) | ➖ | ➖ | ✅ | ➖ | ✅ |
| Persistent scanner focus + HID scanner handling | ➖ | ✅ | ✅ | ➖ | ✅ |
| Barcode lookup (local) + auto add / qty increment | ➖ | ✅ | ✅ | ✅ | ✅ |
| Unknown barcode handling | ➖ | ✅ | ✅ | ✅ | ✅ |
| Weighted / price-embedded barcode parsing | ➖ | ✅ | ✅ | ✅ | ✅ |
| Product search + category tiles | ➖ | ✅ | ✅ | ✅ | ✅ |
| Cart: qty, remove, line discount | ➖ | ✅ | ✅ | ✅ | ✅ |
| Price check (F6) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Hold sale (F5) / recall held sales | ✅ | ✅ | ✅ | ✅ | ✅ |
| Keyboard shortcuts (Esc, F5-F10) | ➖ | ➖ | ✅ | ➖ | ✅ |
| Business-type adaptive POS layout | ✅ | ✅ | ✅ | ➖ | ✅ |
| Online / offline / printer status indicators | ➖ | ✅ | ✅ | ➖ | ✅ |
| Terminal settings screen | ➖ | ✅ | ✅ | ➖ | ✅ |

## Phase 7 - Sales & payments

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Sale lifecycle (draft → active → held → pending payment → completed / cancelled / returned) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Sale completion in one DB transaction (sale + items + payments + stock + audit) | ✅ | ✅ | ➖ | ✅ | ✅ |
| Idempotency keys / duplicate-sale prevention | ✅ | ✅ | ➖ | ✅ | ✅ |
| Payment engine (method registry) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Cash payment + change | ✅ | ✅ | ✅ | ✅ | ✅ |
| Card payment (reference capture) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Bank transfer / customer credit | ✅ | ✅ | ✅ | ✅ | ✅ |
| Split payments | ✅ | ✅ | ✅ | ✅ | ✅ |
| Order / cart discounts (permission + supervisor) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Voids (controlled, audited) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Returns & refunds (linked to original sale) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Customers (basic accounts) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Transaction lookup (POS + back-office) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Back-office sales list & sale detail | ➖ | ✅ | ✅ | ✅ | ✅ |
| Terminal registry page + activation codes (`/terminals`) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Terminal heartbeat → live online/offline status | ✅ | ✅ | ✅ | ✅ | ✅ |
| POS online-first pay + offline `pending_sales` queue + auto upload | ✅ | ✅ | ✅ | ✅ | ✅ |
| Dashboard sales widgets (KPIs, chart, methods donut, recent/held) | ➖ | ✅ | ✅ | ✅ | ✅ |

## Phase 8 - Receipt printing & designer

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Receipt reference photos added to `docs/reference/receipts/` | ➖ | ➖ | ➖ | ➖ | ⛔ (none supplied - layouts designed from common Kenyan receipts) |
| Versioned JSON receipt template schema (`pkg/receiptfmt`, schema v1, strict validation) | ✅ | ✅ | ➖ | ✅ | ✅ |
| `pkg/receiptfmt` render tree (header, transaction, items, payments, tax, fiscal, footer, conditionals) | ➖ | ✅ | ➖ | ✅ | ✅ |
| Default templates: supermarket, minimart (M-Pesa), restaurant (fiscal) | ✅ | ✅ | ➖ | ✅ | ✅ |
| Branch-specific templates (assignment per branch / all branches → profile default) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Visual receipt designer + live preview (blocks, variables, conditions, version history) | ➖ | ✅ | ✅ | ✅ | 🟡 (not clicked through in a browser yet) |
| Issued-receipt snapshot (content + template version) | ✅ | ✅ | ➖ | ✅ | ✅ |
| ESC/POS driver 58mm / 80mm (Windows spooler RAW, network 9100) | ➖ | ✅ | ✅ | ✅ | 🟡 (no physical printer tested) |
| Logo + QR code printing (1-bit dithered logo, native QR / Code 128) | ✅ | ✅ | ✅ | ✅ | 🟡 (no physical printer tested) |
| Auto print on completion + reprint (audited, supervisor PIN) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Provisional offline receipt (PROVISIONAL banner, real receipt on upload) | ➖ | ➖ | ✅ | ✅ | ✅ |
| A4 invoice / PDF receipt (browser "Save as PDF") | ➖ | ✅ | ✅ | ➖ | 🟡 (not clicked through) |
| Printer configuration screen (POS: printer, test print, drawer; back office: auto-print, copies, drawer, M-Pesa details) | ✅ | ✅ | ✅ | ✅ | ✅ |

## Phase 9 - M-Pesa integrations (Daraja)

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Per-tenant Daraja credentials (encrypted, server-only) | ✅ | ✅ | ✅ | ✅ | ✅ |
| C2B URL registration (Till / Paybill) | ✅ | ✅ | ✅ | ✅ | ✅ |
| C2B confirmation/validation callbacks (dedupe by transaction code) | ✅ | ✅ | ➖ | ✅ | ✅ |
| Incoming payment feed to POS (SSE) | ➖ | ✅ | ✅ | ➖ | ✅ |
| Manual allocation to sale (all verification rules) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Matching suggestions (never amount-only proof) | ➖ | ✅ | ✅ | ✅ | ✅ |
| STK Push initiate | ✅ | ✅ | ✅ | ✅ | ✅ |
| STK callback handling + status query fallback | ✅ | ✅ | ✅ | ✅ | ✅ |
| Reconciliation screen (unallocated, allocated, disputed) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Refund / reversal tracking | ✅ | ✅ | ✅ | ✅ | ✅ |
| Feed scoped per branch (till / store number → branch, last 3 h, masked phones) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Overpayment by M-Pesa handled as change (received vs applied) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Offline M-Pesa codes recorded as unverified → reconciled, never a stuck upload | ✅ | ✅ | ✅ | ✅ | ✅ |
| Prompt results pushed live to the waiting till (poll only as fallback) | ➖ | ✅ | ✅ | ➖ | 🟡 (no live Daraja test) |
| Payment screen redesign (quick cash, received list, prompt, card code) | ➖ | ➖ | ✅ | ➖ | 🟡 (not run on a till by hand) |

## Phase 10 - Tax engine & eTIMS

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| KRA tax types A-E (exempt, 16 %, zero-rated, non-VAT, 8 %) on products | ✅ | ✅ | ✅ | ✅ | ✅ |
| Effective-dated tax rates (platform, future-only; hourly product refresh) | ✅ | ✅ | ✅ | ✅ | ✅ |
| `pkg/taxcalc`: inclusive tax per line, half-up rounding, breakdowns | ➖ | ✅ | ➖ | ✅ | ✅ |
| Tax snapshot on each sale line (`tax_code` + rate) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Credit notes for refunds and voids (rcptTyCd R against the original) | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Verify current KRA eTIMS requirements (OSCU/VSCU)** | ➖ | ➖ | ➖ | ➖ | ✅ (OSCU spec v2.0 + TIS spec; docs/etims.md) |
| eTIMS integration layer (device init, code/classification sync, item registration, invoice submit) | ✅ | ✅ | ✅ | ✅ | 🟡 (fake OSCU; sandbox run per business pending) |
| Fiscal invoice records + SCU block and KRA QR on receipts (late fill on reprint) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Submission queue: gap-free numbering under a device lock, retries, status, resend | ✅ | ✅ | ✅ | ✅ | ✅ |
| Buyer PIN capture at POS (validated at the till and server, carried offline) | ✅ | ✅ | ✅ | ✅ | ✅ |

## Phase 11 - Purchasing & suppliers

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Suppliers | ✅ | ✅ | ✅ | ✅ | ✅ |
| Purchase orders (draft → approved → received / partial) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Goods received notes (stock in + cost update + batches) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Supplier returns | ✅ | ✅ | ✅ | ✅ | ✅ |
| Supplier invoices & balances | ✅ | ✅ | ✅ | ✅ | ✅ |

## Phase 12 - Branches & cashier shifts

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Branches CRUD + branch settings | ✅ | ✅ | ✅ | ✅ | ✅ |
| Branch-level access enforcement | ➖ | ✅ | ➖ | ✅ | ✅ |
| POS terminal management (back-office) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Shift open (float) / close (blind count) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Cash in / cash out / drawer open (audited) | ✅ | ✅ | ✅ | ✅ | ✅ |
| X-report / Z-report | ➖ | ✅ | ✅ | ✅ | ✅ |
| Shift variance review | ➖ | ✅ | ✅ | ✅ | ✅ |

## Phase 13 - Reports & analytics

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Back-office shell: sectioned collapsible sidebar ("Soon" for unbuilt pages), branch picker (`X-Branch-Id`), online status, user menu, navy dark theme, mobile drawer | ➖ | ✅ | ✅ | ✅ | ✅ |
| Dashboard layout + widget registry (`GET /t/dashboard`: module × permission; period picker; KPI row + panel grid) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Dashboard widgets live: inventory alerts (low stock + expiry), terminal registration status | ➖ | ✅ | ✅ | ➖ | ✅ |
| Dashboard widgets live: sales KPIs, sales overview, recent transactions, held sales, cash collections + payment methods (Phase 7); M-Pesa collections (Phase 9); terminal online/offline (Phase 6 heartbeat) | ➖ | ✅ | ✅ | ➖ | ✅ |
| Notifications (top-bar bell) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Sales reports (by day, product, category, cashier, branch, payment) | ➖ | ✅ | ✅ | ✅ | ✅ |
| Tax / VAT report | ➖ | ✅ | ✅ | ✅ | ✅ |
| Inventory reports (valuation, movement, expiry, dead stock) | ➖ | ✅ | ✅ | ✅ | ✅ |
| M-Pesa reconciliation report | ➖ | ✅ | ✅ | ✅ | ✅ |
| Consolidated multi-branch reports | ➖ | ✅ | ✅ | ✅ | ✅ |
| Export (CSV / XLSX / PDF) | ➖ | ✅ | ✅ | ✅ | ✅ (PDF via `pkg/pdftable`, no dependencies) |
| Platform analytics & tenant usage stats | ➖ | ✅ | ✅ | ✅ | ✅ (platform dashboard incl. sync + eTIMS health) |

## Phase 14 - Offline synchronization

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Local transactional outbox (SQLite) | ✅ | ➖ | ➖ | ✅ | ✅ |
| Offline cash sales with client UUIDs | ✅ | ✅ | ✅ | ✅ | ✅ |
| Upload endpoint: idempotent, acknowledgements | ✅ | ✅ | ➖ | ✅ | ✅ |
| Delta download (catalog, prices, tax, cashiers, config) by version cursor | ✅ | ✅ | ➖ | ✅ | ✅ |
| Retry with backoff + dead-letter view | ✅ | ✅ | ✅ | ✅ | ✅ |
| Conflict detection (stock oversell, price change) + review | ✅ | ✅ | ✅ | ✅ | ✅ |
| Offline M-Pesa never marked confirmed | ➖ | ✅ | ✅ | ✅ | ✅ |
| Sync status indicator (POS) + monitoring (back-office/platform) | ✅ | ✅ | ✅ | ✅ | ✅ (platform: Offline sync page, tills needing attention across tenants) |

## Phase 15 - Production deployment & monitoring

| Feature | Status |
|---|---|
| `deploy/Dockerfile` (api, worker, migrate on distroless non-root; web on nginx) | 🟡 (written; CI builds it - not yet built on a Docker host) |
| `deploy/docker-compose.yml` (mariadb, migrate, api, worker, nginx, backup, prometheus) | 🟡 (validated as YAML; first real `up` pending) |
| nginx: TLS, static `web` + `platform`, `/api` proxy, SSE settings | ✅ (config run live with nginx: SPA fallback, headers, proxy, SSE, `/metrics` blocked) |
| Secrets management (env file, no secrets in images, prod config validation) | ✅ |
| Real client IP behind the proxy (`TRUSTED_PROXIES`) | ✅ |
| Redis (sessions cache, rate limit, SSE fan-out) | ⬜ (single API replica until then) |
| Background job queue for workers | ✅ (worker runs eTIMS sweep every 30 s and the hourly tax-rate refresh; queues live in MariaDB, cross-process safe via named locks) |
| Structured logs + error tracking | 🟡 (JSON logs, panics with stack; no external error tracker) |
| Metrics & uptime monitoring (`/metrics`, alert rules, `/readyz` for uptime) | ✅ |
| Automated DB backups + **tested restore** | ✅ (nightly dump + restore check; tested against MariaDB incl. failure cases) |
| CI/CD (image build in CI, GHCR release on tags, `update.sh`) | 🟡 (workflows written, not yet run on GitHub) |
| First platform admin in production (`migrate admin`) | ✅ |
| App version management + POS auto-update channel | ✅ (platform POS releases per channel, min supported version, withdraw; tills show the notice from their heartbeat and open the https installer link; installs stay manual until the .exe is code-signed) |
| Code signing for the POS .exe + installer | ⬜ (needs a code-signing certificate) |

## Phase 16 - Industry & optional modules

| Feature | DB | API | UI | Tests | Status |
|---|---|---|---|---|---|
| Weighing scale integration (serial) | ✅ | ✅ | ✅ | ✅ | ✅ |
| Butchery: cuts, yield tracking, carcass breakdown | ✅ | ✅ | ✅ | ✅ | ✅ |
| Restaurant: tables & floor plan | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| Restaurant: menu management & modifiers | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| Restaurant: kitchen orders (KOT / KDS) | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| Recipes (stock deduction by ingredients) | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| Service charge, waiters/servers | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| Liquor: age-check prompt, licence hours | ✅ | ✅ | ✅ | ✅ | ✅ |
| Loyalty & rewards | ✅ | ✅ | ✅ | ✅ | ✅ |
| Customer credit accounts | ✅ | ✅ | ✅ | ✅ | ✅ |
| Delivery management | ✅ | ✅ | ✅ | ✅ | ✅ |

---

## Change log

| Date | Change |
|---|---|
| 2026-11-22 | Project initialised: README.md, progress.md, docs/permissions.md, `.env.example`, POS reference image |
| 2026-11-22 | Phase 0: Go backend skeleton (config, db, httpx, middleware, health, migrations, worker, `pkg/money`), pnpm workspace with 4 shared packages, web/platform/pos apps, Wails POS .exe, lint + CI config. Go tests incl. DB integration pass; 14 frontend tests pass; all apps build. |
| 2026-11-22 | `golangci-lint run` → 0 issues. Fixed 58 findings: errcheck (deferred `Close`), errorlint (`errors.Is` for `http.ErrAbortHandler`), gocritic exitAfterDefer (`cmd/*` restructured to `run() error`), revive exported doc comments. |
| 2026-11-23 | Phase 1 (mostly): `core/security` (argon2id, tokens, TOTP, ULID), `core/identity`, `core/authz`, auth middleware, `core/mail`, `core/audit`; migrations 00002-00004 (tenants+slug, auth sessions/history/resets, platform+tenant users); modules tenants/auth/users/audit with platform + tenant auth contexts; foundation seed (`admin@mauzo.local` / `ChangeMe123!`, demo tenant `demo` / `owner@demo.local`); 5 auth integration tests vs `mauzo_test`; platform app (login+MFA challenge, forgot/reset, shell, tenants, users, audit) + web app (slug login+MFA, forgot/reset, shell, audit). Verified live via Vite proxy: platform + tenant login, `/me`. All checks green: `golangci-lint` 0 issues, `go test`, `svelte-check`, eslint+prettier, `pnpm -r build`. |
| 2026-11-23 | Phase 1 completed: `MfaPanel` (shared TOTP setup/disable, recovery codes) + Account page (sessions list + revoke, sign-in history) in both apps; tenant edit modal (PATCH); integration tests for tenants/users/audit; `testutil` serialized on a MySQL named lock to stop cross-package truncation races; `audit.Log.Data` NULL-scan fix. |
| 2026-11-23 | Phase 2: migrations 00005-00007 (business_types/profiles, plans/tenant_subscriptions, tenant cols + tenant_settings + tenant_modules + branches + pos_terminals); `core/modules` catalogue, `core/settings` key/value store + JSON-schema validator; modules businesstypes (profile CRUD + idempotent apply engine), subscriptions (plan CRUD + assign/cancel + trial), settings (`/t/settings`), branches + terminals (minimal create/list), onboarding (8-step wizard state machine: business → profile → plan → modules → branch → admin → preferences → terminal → complete, guard: branch+terminal required); `ONBOARDING_TRIAL_DAYS` config; catalogue seed (7 business types + default profiles, 3 plans); platform UI (Business types, Plans); web UI (onboarding wizard `/onboarding`, `/settings`, dashboard banner). Integration test walks the whole wizard against `mauzo_test`. Verified live: full wizard run end-to-end on demo tenant. `golangci-lint` 0 issues, all tests green, frontend check/lint/build green. |
| 2026-11-23 | Review fixes. **Auth:** MFA tickets revoked after `LOGIN_MAX_ATTEMPTS` bad codes and redeemable once (conditional `MarkMFAVerified`); password checked before account/tenant status; argon2 timing equaliser for unknown/PIN-only identities; lockout map pruned and bounded; reset tokens consumed atomically before the password change; reset mail goes to `Account.Email` only (username-only/PIN-only accounts skipped). **Users:** usernames may not contain `@`, emails must. **Tests:** `testutil` refuses a `TEST_DB_NAME` equal to `DB_NAME` or without "test". **Profiles:** `Apply` and profile save run in transactions, DB errors no longer reported as 404, `SetDefaults` no longer uses `INSERT IGNORE`. **DB:** migration 00008 composite FK `pos_terminals(tenant_id, branch_id) → branches(tenant_id, id)` (validated up/down on `mauzo_test`, applied to dev). Build + vet clean; tests not run (new `lockout_test.go` included). |
| 2026-11-23 | Phase 3: module registry (`core/modules`: deps, config schemas, nav; `modules` + `tenant_modules.source`; effective = core ∪ enabled ∩ plan ∩ platform-active, dependency closure, cascade disable, plan downgrade hides). Permission metadata + `permissions` table synced at boot (guarded by `registerall`). Tenant roles + `role_permissions`, 7 templates that auto-follow until customised, locked owner, no-escalation everywhere. Employees CRUD with role, branch access (`user_branches`), PIN (argon2id), seat limit, last-owner/self guards, session revoke. `Can()` = module + permission, `RequireModule`, `BranchScope` (`X-Branch-Id`); `RequireUserRole` removed. `/me` returns permissions/modules; `GET /t/navigation`. Web: dynamic sidebar, Employees, Roles (permission picker), Modules (config forms); platform: Modules page + per-tenant overrides. Migrations 00009 (RBAC) + 00010 (Go backfill: system roles, `users.role` → `role_id`) validated up/down on `mauzo_test`, **not yet applied to dev**. Also fixed: 15 handlers ignoring JSON decode errors, onboarding admin-step role escalation, apps crashing on load (`auth.ts` used `$state` → `auth.svelte.ts`), lockout prune O(n²). ADR 0001. All Go tests pass; svelte-check/eslint/prettier clean. |

| 2026-11-23 | Phase 4: `pkg/barcode` (EAN-8/13, UPC-A check digits, reserved-prefix weighted-label parsing, Code128 encoder for label sheets). Migration 00011: categories (parent tree), brands, units+conversions (kind, base, factor), products (kind/sell_by/track_stock/vat/deposit/attributes JSON), variants, product_barcodes (code+variant+pack_qty unique per tenant), components, images. `modules/catalog`: taxonomy CRUD; product CRUD in transactions with child-row replace; business rules enforced (services can't stock-track/weight-sell, weight→mass units only, composites need non-composite components, no self/cycles, tenant-scoped barcode uniqueness incl. variants/pack codes); lookup by barcode/SKU/weighted scale label; local image store (`STORAGE_LOCAL_PATH`) + upload/serve/delete; CSV+XLSX (excelize) import/export sharing one record pipeline - upsert by SKU, auto-create category/brand, per-row errors; label-sheet endpoint with Code128 patterns. Web: `/catalog` (list/search/filter/archive, import/export CSV+XLSX, label print), `/catalog/taxonomy`, `/catalog/labels`, reusable `ProductForm` + `RowSection`/`UnitsPanel`/`ProductActions`/`transfer.ts`; dynamic nav via module registry. Integration test covers taxonomy/products/weighted/variants/composite/pack barcodes/lookup/import-export/images; live-verified end-to-end on demo tenant. `golangci-lint` 0 issues, `go test ./...` green, svelte-check/eslint/prettier clean, `pnpm -r build` green. |
| 2026-11-23 | Phase 6: migration 00013 - pos_terminals device identity (activation code hash, device token hash, device_id/name, last_seen) + held_sales. `modules/pos`: public `/pos/activate` (one-time code → device token), terminal-auth middleware (ActorTerminal), `/pos/sync` bundle (categories, units, products, variants, barcodes, price lists+items, promotions+targets, cashiers+permissions, settings, modules), `/pos/signin` (argon2id PIN), `/pos/authorize` (supervisor override), held-sale CRUD; `/t/terminals/{id}/code` issues activation codes. `desktop/localdb`: SQLite schema + ApplySync + catalog/barcode lookups, price-list/tier/promotion quote engine, cached cashiers (offline VerifyPIN/AuthorizePIN), held carts, pending sales. `desktop/bindings`: activate (device fingerprint), sync, scan (scale label → barcode → SKU), quote, hold/recall, pay → pending sale, PIN login + lockout, supervisor auth (online with offline fallback), settings, status, business-type Layout (profile.pos_layout). POS frontend: activation → sync → cashier select → PIN pad → lock/auto-lock → checkout per reference image - dark navy top bar, cart panel, category tiles + product grid, F5-F10 action bar, pay/held/price-check/qty/discount/supervisor/more/unknown modals, settings screen, online/offline/printer status. Integration tests: activate/replay, device auth, sync bundle, PIN sign-in, supervisor authorize, held lifecycle; localdb tests for sync/lookup/quote/cashiers/held. Live-verified on demo tenant (activate → sync → sign-in → authorize → hold → recall → cancel). Wails build produces MauzoPOS.exe. All checks green. |
| 2026-11-24 | Phase 5: migration 00012 - stock_locations, product_batches, append-only stock_movements ledger, stock_balances (derived in-tx), adjustments+items, transfers+items (public item ids), counts+items, reorder_levels, price_lists+items, promotions+targets, price_history. `pkg/pricecalc`: percent/amount/buy-X-get-Y promos, product/category targets, date+time+weekday windows, deterministic best-per-line (max discount → priority → id). `modules/inventory`: receive/wastage/auto-provisioned first location, optional batches+expiry, weighted-avg cost on inbound, FEFO batch allocation on outbound, balances/movements/filters, batch+expiry alerts, reorder+low-stock, branch valuation; adjustments draft→approve→post with self-approval guard; transfers draft→sent→received carrying source avg cost; stocktakes create→count→post/cancel with variance lines. `modules/pricing`: price lists (scope/branch/customer group/priority/validity) + min-qty tiers, promotions CRUD, quote endpoint (tier resolution + promo application), price_history hook inside catalog product update tx (variants matched by name). Permissions per docs/permissions.md; role templates auto-follow via wildcards. Web: `/inventory` (stock/movements/reorders/valuation, receive+wastage modals, expiry banner, low-stock filter), `/inventory/documents` (adjustments/transfers/counts panels), `/pricing` + `/pricing/promotions` + `/pricing/history`; routes whitelisted in layout; nav entries in module catalogue. Integration tests for ledger/documents/FEFO/alerts/valuation + tiers/promos/quote/history; live-verified on demo tenant (receive→waste→adjust→transfer→count→FEFO→reorder→valuation; quote 65→50 tier→45 promo, subtotal 2400/discount 60/total 2340; history 900→950). All checks green. |
| 2026-11-24 | Phase 7 + terminal gaps: migration 00014 - customers, tenant_counters (receipt/return numbers), sales, sale_items, sale_payments (incl. negative refund rows), sale_returns + items, idempotency keys on sales. `modules/customers`: CRUD/archive, credit_limit + outstanding-credit read, synced to tills. `modules/sales`: Complete() runs the whole pipeline in one tx - resolve products/variants by public id, server-side repricing (price lists → variant → base, never trusting client totals), shared promo engine at sold_at, manual/order discounts gated by pos.discount.* and role max_discount_percent (or supervisor grant), payment registry (cash+tendered/change, card+bank require reference, credit requires customer + credit limit), exact split reconciliation, receipt numbering, stock decrement via inventory.PostStockInTx, audit row - all or nothing. Idempotency: same key → original sale (deduplicated=true), dup-race falls back to the winner. Void/returns restore stock, negative refund payments net method totals, max_refund_amount enforced. `modules/pos`: /pos/authorize now returns a single-use tenant-bound supervisor grant consumed by /pos/sales; POST /pos/sales (idempotent upload), GET /pos/sales/{ref} branch-scoped lookup, POST /pos/heartbeat. Desktop: online-first Pay (queued to pending_sales on ErrOffline), SyncPending replay, Heartbeat binding + 60s timer + pending flush, customer picker + variant public ids for upload. Terminals: last_seen_at + online (3-min window) in responses, `/terminals` back-office page (list/create/issue-code), dashboard TerminalStatus now shows real online state. Web: `/sales` (filters+paging+KPIs), `/sales/history`, `/sales/returns`, `/sales/held`, SaleDetail+ReturnModal shared components, `/customers`, six live dashboard widgets (sales_total/count/average KPIs with trends+deltas, sales_overview chart, payment_methods donut, recent/held panels) fed by new /sales/summary|daily|methods endpoints. Fixed wire bugs: Summary/MethodSplit/DailyPoint/MethodSpec json tags, OutstandingCredit float64 → decimal. Integration tests cover cash/change, split, reference required, under/overpaid, credit+limit, idempotent replay, void+restock, partial/full returns, atomic rollback, discount/override gates. Live-verified on demo tenant end to end. |
| 2026-11-23 | Dashboard shell. Backend: nav entries gained `Section` (`core/modules/sections.go`: Sales, Inventory, Pricing, Purchasing, Payments, Reports, Team & access, Configuration) and the full sidebar from the design is declared up front, including unbuilt pages; modules declare dashboard `Widgets`; `GET /t/dashboard` returns the user's widgets (module enabled × permission); `GET /t/branches/accessible` for the branch picker; `/me` returns `role_name`. Permission files for the pending modules (sales, purchasing - adds `.view` perms, payments, mpesa, reports, receipts) and `registerall` now also links inventory and pricing (they were missing, so `migrate seed` would have synced a partial registry). Web: sidebar + top bar split into `lib/shell`, API client sends the picked branch as `X-Branch-Id`, inventory pages take `?tab=` from the URL and start on the picked branch; UI kit adds `Icon`, `Sparkline`, `AreaChart`, `DonutChart` and navy dark-theme tokens. `AreaChart`/`DonutChart` are unused until the sales/payments widgets plug in. |
| 2026-11-23 | Phase 8: `pkg/receiptfmt` (template schema v1 + validation, layout engine, banners the template cannot remove, VAT breakdown, ESC/POS encoder with logo raster / native QR / Code 128 / drawer kick / cut, Floyd-Steinberg logo dithering, 3 builtins, print kit). Migration 00015: receipt_templates (+ immutable versions), receipt_assignments, receipt_logos, issued_receipts. `modules/receipts`: designer API (`/t/receipts/*`), snapshot on sale completion, audited reprints (`receipt.reprinted`), A4 invoice data, kit in the POS sync bundle. POS: `POST /pos/sales` returns the receipt, `POST /pos/sales/{ref}/reprint`. Desktop: `desktop/printing` (Windows spooler RAW + TCP 9100 + file), auto-print, print-once, offline provisional receipt, printer settings, test print, open drawer. Web: receipt designer (layouts, branches, logo & details), sale receipt viewer with copy history, A4 invoice page. New settings: receipt.mpesa_till/paybill/account, receipt.auto_print, receipt.copies, receipt.open_drawer. Business types now name their default receipt layout. ADR 0002. **Fixed (pre-existing):** owners (locked role, no stored permission rows) were refused at the till - sales/POS permission lookups now treat locked roles as all-permission; migration 00014's down section was truncated (`DROP TABLE sale_re`) so it could not roll back. |
| 2026-11-24 | Design-system overhaul (reference screens): `@mauzo/ui` gains `PageHeader` (icon tile + title + subtitle + actions), `StatCard` (tinted tile KPI, delta chip, sparkline) and `Select` (pill filter); `Icon` library expanded to ~120 glyphs (payments, actions, retail/food categories); `@mauzo/utils` adds `icons.ts` (category/method → icon mapping). Backend: `GET /t/catalog/overview` - real totals/active/archived/low-stock plus 30-day per-status trends replayed from `stock_movements`; product list rows gain `image_url`, `stock`, `low_stock` (branch-scoped stock_balances + reorder_levels); list filters extended (category/brand/kind/status incl. `status=all`). Web: every back-office page migrated to `PageHeader` (dashboard, catalog, taxonomy → "Catalogue settings" tabs, inventory, pricing, sales, customers, employees, roles, modules, terminals, audit, settings, receipts, onboarding wizard w/ check-circle stepper + progress card); `/catalog` redesigned to the reference (4 StatCards, filter pills, thumb+category-chip table); `SaleList` gains StatCard KPIs + shared Select filters; import/export moved to `TransferMenu`. POS: all emoji replaced with `Icon` glyphs across ActionBar (payment methods, F-key actions), MoreModal, ProductArea (category tiles, weighted badge, barcode/search), TopBar (logo, printer, clock, settings, lock), LockScreen; `PaidDone` check icon; `✕/✓` dingbats replaced in POS + web row components. Lint hardening: gosec `//nolint` audit comments on printer spooler/ESC-POS marshalling; funlen extractions (`lowStockTrend`, `NewContainer`). Verified: `go test -p 1` all green, `golangci-lint` 0 issues, svelte-check web+POS 0/0, eslint+prettier clean, web+POS builds clean, Wails exe rebuilt, overview endpoint live-verified, zero `Extended_Pictographic` left in frontend source. |
| 2026-11-24 | Phase 9 - M-Pesa (Daraja). `pkg/daraja`: OAuth client with cached tokens, STK Push + STK Query (ResultInt normaliser - Daraja returns codes as strings *or* numbers), RegisterC2B v2 (till + paybill), Reversal, C2B simulate, typed decoders for every callback. Migration 00016: `mpesa_credentials` (AES-256-GCM sealed secrets via `MPESA_CRED_KEY` - production boot fails without it), `mpesa_transactions` (NULLable `trans_id`/`checkout_request_id` unique keys so dedupe never collides on empty), `mpesa_events` (raw callback audit - unsigned payloads are stored before processing; the unguessable `callback_token` in the registered URL path is the shared secret), `mpesa_reversals`. `modules/mpesa`: config save/view with masked secrets + masked re-save preserving stored values, C2B register/confirm/validate ingestion with trans_id dedupe + pending-row merge, STK initiate (E.164 normalisation, per-day push ceiling), callback + status-query fallback, verification-gated allocate/reallocate (amount must match, sale must be payable, ref-cited payments verify), amount/ref matching suggestions, reversal request + async result handling (failed reversal restores the collection), summary stats, SSE feed broker. `modules/sales`: `methods["mpesa"]` + `MpesaConsumer` - confirmed txns are consumed inside the sale's Complete tx (atomic) and released on void. `modules/pos`: device-auth `/pos/mpesa` stk/status/feed/recent/allocate under cashier perms. Desktop: Wails bindings incl. SSE pump → `mpesa:feed` events. POS UI: `MpesaPay` (phone → push → poll → auto-fill ref), feed modal with live unallocated collections, cart seeds picked codes. Web: `/mpesa` reconciliation (StatCards, tab filters, detail drawer with allocate picker + reversal + event trail), `SettingsModal` (masked creds, register URLs, test push), `mpesa_collections` dashboard KPI live. Tests: `pkg/daraja` httptest suite; `modules/mpesa` integration (masked re-save, STK success/cancel/fallback, C2B dedupe + merge, allocate happy/mismatch/ref-cited, in-tx consume/release/rollback, full reversal flow, token resolution, phone normalisation, suggestions) - caught and fixed two real bugs (`UpdateStatus` arg-order silently swallowed; reversal result couldn't transition `rev_pending`). `go test -p 1 ./...` all green, `golangci-lint` 0 issues, svelte-check web+POS 0/0. |
| 2026-11-24 | Payments review fixes. Server: `payments.methods` is enforced (switched-off methods refused, not just hidden); M-Pesa lines carry `tendered` = amount received, so a rounded-up payment applies the bill and the excess is cash change (allocation/suggestions match on the received amount); offline uploads carry `offline` and an unmatched M-Pesa code is stored as `unverified` instead of failing the sale, then verified when reconciliation allocates the real payment (new "offline code" suggestions); migration 00017 maps till / store numbers to branches - tills only receive their branch's payments (or unmapped ones), list the last 3 hours, see masked phones; prompt results are pushed on the feed (`stk` events) and also via the status-query fallback. Till: methods come from settings; refused offline uploads are parked ("Needs attention" with retry) instead of retried forever; 5xx/timeouts still retry. POS payment screen rebuilt full-screen: big totals and change, quick-cash notes (Exact / round-ups), keypad, M-Pesa opens on "received at this till" with the matching payment highlighted, prompt with phone prefilled from the customer and amount rounded up to whole shillings, SMS-code fallback, card approval code + last 4, customer only on demand; F1-F4 / Enter / Esc, and checkout shortcuts no longer fire behind modals (Esc used to cancel the sale under an open modal). Back office: till numbers per branch in M-Pesa settings; offline-code warning on the reconciliation page. |
| 2026-11-24 | Terminal pairing fixes. **Bug:** a new code for a till that had been activated before was always rejected ("invalid or already used") - activation refused any terminal with `activated_at` set; re-pairing (new PC / reinstall) now works and signs the old device out. **Bug:** tills upgraded from an older version failed to sync ("table cashiers has no column named max_discount") - `CREATE TABLE IF NOT EXISTS` never adds columns; the local DB now adds any missing column on open (`desktop/localdb/upgrade.go`, tested against an old-layout file). Codes are now 10 characters from an unambiguous alphabet shown as `ABCDE-FGH23` (no 0/O/1/I/L), accepted in any case with or without the dash, and expire after 24 h (migration 00018; expired codes get their own message). Back office: "Add till" registers and shows the code in one step; code card with big code, expiry, server address and steps; clear statuses (Not activated / code waiting until… / Online / Offline / Disabled); Re-pair, Rename, Disable (signs the till out at once) and Enable (needs a new code). Issuing codes and changes check branch access. Till activation screen formats the code as you type. |
| 2026-11-24 | Till payment fixes. **Bug:** every Pay failed with "bad cart" - the till UI sends `qty` as a number and the discount as `line_discount`, but the Go binding expected `qty` as a string and `discount`, so decoding refused the cart. `CartLine` now has its own `UnmarshalJSON` that takes numbers or strings and either discount name (test `cartline_json_test.go`). **UI:** payment is now a centred popup over the cart instead of a full screen - header with item count and Back to cart (Esc, or click outside), summary on the left, method tabs (`pay/MethodTabs.svelte`) + panel on the right, a footer Complete button that shows what is still owed; on narrow windows it stacks. |
| 2026-11-24 | Till payment drawer. Payment now slides in from the right over the product grid (cart stays visible): navy header ("Complete payment · New sale · {till}", close), amount-due card (big number that turns into the change, items count, VAT included, payments taken with remove), method cards with icon + hint + F1-F4, the method's panel, footer Complete (Enter) + Back to products (Esc / click outside). No sale number before payment - numbers are issued by the server on save (no gaps, offline-safe). M-Pesa keeps "Paid to till" first; Send prompt gains an editable amount for splits (never above the balance). `pay/methods.svelte.ts` is the single enabled-methods list (setting `payments.methods`, reloaded after sync) - the bottom bar no longer shows switched-off methods. |
| 2026-11-24 | Till sale-complete + PDF receipts. **Bug:** the payment drawer never closed after a sale and "Done" did nothing visible - the pay modal's `onpaid` cleared the cart but nobody closed the modal. Now completing closes the drawer at once and the empty cart shows a "Sale complete" card (big change due, receipt #, print/open/reprint) until the next item is scanned. **Bug:** with the till's printer set to "Microsoft Print to PDF", receipts came out as 0 KB files - raw ESC/POS cannot go through a document printer. New `receiptfmt.EncodePDF` (receipt-width Courier PDF, Code 128 bars) and printer kind `pdf` ("No receipt printer - save receipts as PDF"); Windows PDF/XPS/OneNote/Fax printers are detected and also save PDF. Files go to Documents\Mauzo Receipts (`MAUZO_RECEIPTS_DIR` overrides) and open in the default viewer; `OpenReceiptFile` reopens them (receipts folder only). **UI:** STK prompt redone (`pay/PhoneForm.svelte`): formatted phone field (0712 345 678) with validation, one-tap picked-customer number, optional keypad, amount with KSh prefix (part payments), info note, big green Send; waiting state shows seconds and "Stop waiting". Tests: `pdf_test.go` (receiptfmt, printing). |
| 2026-11-24 | Phase 12 - branches & cashier shifts. Migration 00019: `cash_shifts` (one open shift per till via partial unique key), `cash_movements` (float/cash in/out/drawer opens), `sales.shift_id`. `modules/shifts`: open with float, manual cash in/out (role `max_cash_out_amount` cap, `pos.cash.in_out`), audited no-sale drawer opens, blind-count close (declared vs expected → variance, `shifts.variance.approve` for over-limit, `shifts.shift.close_others`), expected-cash = float + cash sales − refunds + in − out, X-report (running totals) and Z-report (close), summary + detail + payments + movement timeline for back office. `modules/sales`: `sale.shift_id` stamped inside Complete's tx - terminal's open shift, else the `[opened_at, closed_at)` window a late offline upload falls into. `modules/pos`: device-auth `/pos/shift/*` (status, open, close, cash-in-out, drawer, report) with `cashierCan` checks (`pos.shift.open/close`, `pos.drawer.open`, `pos.report.x/z`). Desktop: `ShiftStatus/Open/Close/CashInOut/DrawerOpen/ShiftReport` bindings + `PrintShiftReport` rendering X/Z on the receipt kit. POS: `shift.svelte.ts` store, `ShiftModal` (float / cash i/o / blind count), `ShiftReportModal`, `ShiftFlow` host, soft shift-gate after unlock, More-menu actions, `UnknownBarcode`+`PriceCheck` extracted. Web: `/shifts` page (StatCards, filters, detail drawer: payments + movements + variance + approve/close-others), `/branches` CRUD page + `PATCH /t/branches/{id}` (status, close-time shift guard). Tests: 7 integration tests (open/float dedupe, movements, expected math incl. no float double-count, blind close + variance, window attribution, drawer-without-shift, review). **Bugs the tests caught:** `InsertMovement` FK deadlock (autocommit conn vs uncommitted shift row → `sqlx.ExtContext`), float double-counted into expected (1,850 vs 1,350), fixture FK truncation order. Also: `testutil.EnsurePermissions` - fixtures self-seed granted perms instead of relying on whichever package's `rbactest.Setup` ran last (mpesa suite failed that way). `go test -p 1 ./...` all green, `golangci-lint` 0 issues, svelte-check web+POS 0/0, eslint+prettier clean, builds clean, `MauzoPOS.exe` rebuilt. |
| 2026-11-24 | Back-office fixes. **Sidebar:** `lib/shell/routes.ts` ROUTES list was stale - `/branches`, `/shifts`, `/mpesa` (and `/account`) pages existed but rendered as 'Coming Soon'; added to ROUTES. `/payments/cash` (Cash management) and `/reports/*` remain genuinely unbuilt. **Stale API:** the running API was a `go run` binary from mid-development (16:52) without Phase 12 routes - restarted on the rebuilt `api.exe`; `shifts` module enabled for the demo tenant via `PUT /t/modules/shifts` (it predated Phase 12, so `/t/shifts` 404'd). **Tests:** `testutil.EnsurePermissions` - fixtures self-seed granted permissions instead of relying on ambient rows (mpesa suite failed when `modules/auth`'s `rbactest.Setup` synced a partial registry and deleted `mpesa.*`/`pos.*` codes first). POS: `ShiftFlow`/`UnknownBarcode`/`PriceCheck` extracted from `Modals.svelte` (300-line rule), wire DTOs moved to `lib/types.ts` (re-exported from `desktop.ts`), MoreModal's 4 shift callbacks collapsed into `onshift(m)`. Verified: `go test -p 1 ./...` all green, `golangci-lint` 0 issues, svelte-check web+POS 0/0, eslint+prettier clean, all builds clean, `api.exe` + `MauzoPOS.exe` rebuilt, `/t/sales` + `/t/shifts` + `/t/branches` live-verified 200. |
| 2026-12-12 | Phase 11 - purchasing & suppliers. Migration 00020: `suppliers`, `purchase_orders` + `purchase_order_items`, `grns` + `grn_items`, `supplier_returns` + `supplier_return_items`, `supplier_invoices`, `supplier_payments` (doc numbers via `tenant_counters`). `modules/purchasing`: supplier CRUD + archive (blocked by open POs/unpaid invoices) with hydrated invoiced/paid/return-credit/balance summary; PO lifecycle draft -> approve -> receive with draft edits, approval stamp and guarded cancel (no received goods); GRN receiving per line with qty-vs-ordered cap, optional batch no/expiry and stock-location pick - posts `inventory.Service.PostStockInTx` inside one tx so stock, WAC and batches land atomically, order flips to partially_received/received; supplier returns post negative stock + a credit note total; supplier invoices (per-PO link, due dates, paid derived from allocated payments, void) and payments (invoice allocation or on-account, payment methods). Branch-scoped lists; audit entries on every mutation. List responses carry `line_count`/ordered/received aggregates for the receiving desk. Integration test walks supplier -> PO -> approve -> partial + full GRN (stock balance asserted) -> return -> invoice -> payment -> balance against `mauzo_test`. |
| 2026-12-12 | Phase 13 - reports + notifications bell. `modules/reports` under `/t/reports`: sales grouped by day/product/category/cashier/branch/payment-method with a KPI summary (count, subtotal, discount, tax, total, refunds); VAT report per rate band; inventory valuation (per product+branch at WAC), movement totals, expiry exposure and dead stock (look-back window); M-Pesa reconciliation (collected vs allocated vs unallocated per day + pending/reversed); consolidated per-branch view (sales, tax, M-Pesa, stock value, low-stock count). Every report is date-window + branch filtered and scoped to the actor's visible branches inside the service. `GET /t/reports/export/{name}?format=csv|xlsx` streams the same rows (excelize for XLSX) and also demands the report's own view permission. `GET /platform/analytics/overview` (new `platform.analytics.view` perm) returns tenant counts by status, user/terminal totals, 30-day active tenants + sales volume and top tenants. Web: `/reports/sales` (group-by switcher, KPI cards, M-Pesa + branch-comparison tabs), `/reports/inventory` (4 report tabs + expiry window picker), `/reports/tax`; shared `FilterBar` (date range, branch, CSV/Excel download with bearer-token fetch); `/purchasing/suppliers` (search + balances + detail modal with invoice/payment recording, void), `/purchasing/orders` (status/supplier filters, create/edit modal with priced lines, detail with approve/cancel/edit), `/purchasing/receiving` (to-receive list with progress + late flag, ReceiveModal posting per-line qty/cost/batch/expiry into a location, GRN history, supplier-return form). All six paths added to the ROUTES whitelist. `modules/notifications`: derived feed (no stored rows) - low stock vs reorder levels, expiring batches (14-day window), unallocated M-Pesa, pending shift variances, overdue supplier invoices - permission-filtered per source, `notification_dismissals` (migration 00021) for read state; `BellMenu` in the top bar polls 60 s, badge + mark-read/-all, links into the pages. Integration tests: reports (grouping, tax bands, valuation math, M-Pesa recon, branch scoping) and notifications (3 sources, dismiss + permission-blind actor). **Bugs tests caught:** `created_by` FK needed a real user, `db` tags missing on `MpesaReport`, truncate order, decimal string compares, blank `registerall` import for the feed's `actor.Can` gates. `go test -p 1 ./...` all green, svelte-check 0/0, eslint+prettier clean, `pnpm -r build` clean. Pending: PDF export, platform analytics UI. |
| 2026-12-14 | Phase 14 - offline synchronization. Migration 00022: `sync_conflicts`, `sync_dead_letters` (unique per tenant + idempotency key), sync telemetry columns on `pos_terminals`. **Catalog delta:** the cursor now comes from the DB clock (`CURRENT_TIMESTAMP(3)`) with a 2-minute overlap, so late commits and app-server clock skew can't drop rows; archived products go out as `removed_products`; a `full` flag replaces the catalog; variants and barcodes whose product is missing are skipped and trigger one full re-pull (before, one FK failure broke sync for good). **Till outbox:** `pending_sales` gained tenant, attempts, `next_attempt_at` (backoff 15 s doubling to 15 min, with jitter), probe and upload stamps, sale ref, receipt no and conflicts. Uploads go in batches (`POST /pos/sync/upload`, ≤50 items, 20 per chunk / 600 KB) with one acknowledgement per sale (accepted / duplicate / refused / retry), with a one-by-one fallback for older APIs. Refused sales are re-checked every 30 min; uploaded rows are pruned after 14 days. Re-activating a till no longer wipes unsent sales; they are tagged with their business. **Server:** the dedupe check runs before authz/grant checks; offline sales are recorded with conflicts instead of being refused, for `price_mismatch` (the till's prices are applied), `oversold`, `offline_authorization` (supervisor PIN checked on the till, supervisor holds `pos.discount.override`), `credit_limit`, `mpesa_unverified` (never confirmed) and `product_archived`. Sales still refused are kept as dead letters and can be replayed. Heartbeat reports pending/failed counts, oldest pending, last catalog/upload and last error. **Back office:** `modules/syncmon` + `/sync` page (terminal health, conflict review with notes, refused uploads with replay/dismiss), permissions `terminals.sync.view` / `terminals.sync.manage` (manager: both; supervisor: view). **POS:** quote prices the line `price_override` and `line_discount` like the server does (before, the amount collected differed and the upload was refused as overpaid); `SyncState` in the top bar (online, N waiting, next retry, failed). **Dev runner:** `dev.cmd` / `./dev.sh` (`backend/cmd/dev`): creates `.env`, creates + migrates the DB, seeds a new DB, builds api/worker to `backend/bin`, frees ports held by a previous run, installs frontend deps, runs api + worker + web + platform + POS with prefixed logs, and Ctrl+C stops the whole tree; `dev build`, `dev doctor`. Tests: localdb delta/quote, outbox upload (fake server), pos delta + sales offline + syncmon integration. `go test -p 1 ./...` all green, migration 00022 down/up, svelte-check web+POS 0/0, eslint 0 errors, prettier clean, web + POS builds clean. **Known gap:** a scale-label (price-embedded barcode) price is sent as `price_override`, which needs `pos.price.override` on the server. |
| 2026-12-14 | Live smoke test of Phase 11/13 via `dev` + browser (demo tenant, modules enabled via `/modules`). Flows verified end-to-end: supplier create + balances, PO create -> approve -> partial GRN (10/24, batch captured) with stock on hand asserted (WHEAT-2KG 0 -> 10), GRN history, invoice INV-001 -> partial payment (unpaid -> partial, paid/balance live), all 5 sales groupings + tax/inventory/mpesa/branches reports 200, all CSV/XLSX exports (incl. the 4 inventory views), bell feed + mark-all-read. **Bugs the live run caught:** (1) every purchasing submit 400'd - Svelte `bind:value` on `type="number"` posts numbers but the wire DTOs take decimal strings; qty/cost/invoice+payment amounts now `String(...)`-ified in `OrderForm`, `ReceiveModal`, receiving return form and the supplier detail modal. (2) `GET /t/notifications` 500'd on a seeded batch with zero-date expiry (`0000-00-00` -> NULL `DATEDIFF` into int); zero dates are excluded and the diff `COALESCE`d, same hardening in the reports expiry query. (3) Sales report showed raw `2026-11-24T00:00:00Z` labels and 0 units - `DATE()` scans through the driver as RFC3339 and `day|cashier|branch` hardcoded `0 AS qty`; now `DATE_FORMAT('%Y-%m-%d')` and real per-sale unit sums. (4) Supplier detail modal stat cards kept stale balances after invoice/payment/void - `openDetail` re-resolves the row from the refreshed list. Re-verified after fixes: svelte-check 0/0, prettier clean, `go test` reports+notifications green, `golangci-lint` 0 issues on both modules, zero API errors in the dev log. |
| 2026-12-15 | POS checkout speed + rights. **Bug:** a supervisor PIN never cleared an over-limit discount online - the till minted the grant for `pos.supervisor.authorize`, the sale consumes `pos.discount.override` (grant_invalid at payment). Discount approval now happens in the Discount dialog (amount or %, quick 5-50%, the cashier's limit shown), checked with the till's own copy of the server rule (`SupervisorReason`), and the approval lives 30 min (other grants 2 min). Payment refusals a supervisor can clear (`needs_supervisor:`) open the PIN pad and pay again; offline, a sale above the limit is stopped before it is queued. Buttons follow the role: greyed + lock when a supervisor can approve, disabled when the role cannot (cancel, hold/recall, discount, drawer, cash in/out, X report, open/close shift). One global supervisor prompt (keyboard works). Faster: payment-method buttons open the drawer on that method, **Exact cash (F9)** completes in one step, a cash note that settles the sale completes it; scanning into the search box adds the item; no grid reload per scan; debounced search; newest quote wins (no flicker); the till fails fast offline (3 s connect, 20 s offline window until the status probe sees the server) instead of waiting 10 s per action; online sign-in no longer re-hashes the PIN locally. Bridge errors now show the real message (Wails rejects with strings - every screen showed its generic fallback). Scale-label prices are accepted without `pos.price.override` when the label decodes to that product at that price (`scale_code`). Fixed image upload URL (`/api/t` → `/api/v1/t`). |
| 2026-12-15 | Phase 15 - production. `deploy/`: Dockerfile (distroless api/worker/migrate with `api healthcheck`, nginx web), compose stack with MariaDB, one-shot migrate, backups and optional Prometheus, nginx (TLS, SPA caching, security headers, `/api` proxy, SSE, `/metrics` blocked, unknown hosts dropped), backup/restore/verify-restore scripts (consistent dump, checksum, manifest, scratch-DB restore check, retention after success, off-site copy hook), `update.sh` (backup + check → images → migrate → health wait), alert rules, `env.production.example`, deploy guide. API: `/metrics` (Prometheus text, route patterns, DB pool, tills online, offline backlog, open sync items; optional `METRICS_TOKEN`), `TRUSTED_PROXIES` client-IP middleware (before: behind nginx every client shared one rate-limit bucket and audit IP), production config validation, `migrate admin`. CI builds the images and checks nginx; tags push to GHCR. `golangci-lint` 0 issues (also fixed Phase 14 findings), `go test -race` clean on changed packages, full suite green. |
| 2026-12-15 | Phase 10 - tax engine & KRA eTIMS (OSCU), plus the pre-Phase-16 gaps. **Tax:** migration 00023 - `tax_rates` (effective-dated, seeded A 0 / B 16 / C 0 / D - / E 8), products `tax_code` + eTIMS attributes (item class, packaging/quantity unit, origin; backfilled from `vat_rate`), `sale_items.tax_code`, `sales.buyer_pin/buyer_name`. `pkg/taxcalc` (inclusive tax per line, half-up, bucket summaries). `modules/tax`: rates per day in Nairobi, platform add/remove (future-only, audited), hourly `tax-rate-refresh` job so tills price at the rate in force; the product form prices a new type at today's rate. Sales snapshot the code and rate per line and accept a buyer KRA PIN (refused online if malformed, dropped offline). **eTIMS:** `modules/etims` - device per branch (identity locked once it has numbered invoices; `cmcKey` AES-GCM with `ENCRYPTION_KEY`; 902 "already installed" handled with a manual key), initialise, code + item-classification sync, item registration (`saveItem`, fingerprinted), invoices for sales, refunds and voids (credit notes against the original; unsent voids cancelled), FIFO queue under `GET_LOCK` per device, number taken at first send - accepted / unknown (resend same number with backoff) / 994 (review, or skip ahead when our counter was behind) / rejected (number reused) / device refused (error state that recovers by itself). The checkout waits up to 6 s for the signature; otherwise the receipt prints "awaiting KRA signature" and the stored snapshot gets the SCU block + KRA QR when read later (reprints, back office). `etims-sweep` worker job every 30 s derives owed invoices from the database. Back office: **KRA eTIMS** page (readiness checklist, device setup/initialise/codes/go-live, invoices with KRA request/answer, resend, send now), **Tax types** page, product form tax type + eTIMS fields with KRA classification search, buyer PIN and tax codes on the sale detail. POS: buyer KRA PIN in the pay drawer (checked at the till, carried through the offline outbox; `Pay` binding gained `buyerPIN, buyerName`). Platform: **Tax rates** page. Docs: `docs/etims.md` (go-live guide), ADR 0003, env examples. **Pre-Phase-16:** PDF report export (`pkg/pdftable`, standard fonts, no dependency); platform dashboard analytics (tenants, trading, tills, top tenants, sync + eTIMS health) and **Offline sync** page (tills needing attention across tenants); POS release channel - migration 00024 `app_releases`, platform **POS releases** (publish per stable/beta channel, minimum supported version, withdraw, audited), heartbeat answers with the update and tills show it in the top bar (required when below the minimum; opens the https installer link). **Fixes found on the way:** an eTIMS device in error never recovered (the queue skipped it and success never reset the status); branch-limited managers could configure another branch's device; platform tax-rate changes were not audited. Tests: eTIMS integration (11, incl. concurrent gap-free numbering, lost answers, outages, counter behind KRA, refused numbers reused, credit notes, device recovery) against `etims/etimstest` fake OSCU; tax, receipts late fiscal fill, reports platform health + PDF, releases, desktop buyer PIN + update notice. `go test -p 1 ./...` green, `-race` clean on changed packages, `golangci-lint` 0 issues, migrations 00023/00024 down/up, svelte-check web/platform/POS 0/0, eslint 0 errors, prettier clean, all builds clean. **Not yet done against KRA:** a sandbox run per business (initialise, sale, refund, void, outage) before production. |
| 2026-12-15 | Phase 16 - industry & optional modules (supermarket/butchery/liquor). Migration 00025: `credit_payments`, `loyalty_txns`, `butchery_carcasses` + `butchery_breakdowns`, `delivery_orders`, `min_age` on products + categories, `pos.scale_serial_port/baud` settings schemas. **Credit:** `/t/credit` repayments (method registry, per-customer row lock, balance read inside the tx - the outer-conn read returned the pre-payment balance), per-customer statement (charges vs repayments), `default_limit` module config, `OutstandingCredit` subtracts repayments. **Loyalty:** `loyalty` tender method (KES tender converted to points at `point_value_kes`, needs customer + module on), earn posted post-commit at `points_per_100_kes`, `BindLoyalty` hook in Complete; `/t/loyalty` balance+recent feed. **Delivery:** `/t/deliveries` CRUD with status machine pending->dispatched->delivered/failed (failed can re-dispatch), timestamps on each hop, `fee_kes` default config. **Butchery:** `/t/butchery/carcasses` register (supplier link, ref no, cost) + per-cut breakdown that posts `PostStockInTx` (+cut / -carcass) in one tx, used-kg and yield/cost-per-kg derived; `product_not_stocked` guard. **Liquor:** `min_age` on products with category fallback, `BindAgeGate` in Complete (needs `age_verified` online, skipped for offline uploads), licence-window gate from module config (EAT, overnight windows, bad config never blocks). **Scale:** `bindings/scale.go` serial reader (go.bug.st/serial, continuous-read frames, unit tests on the parser), POS "Weigh" button on `sell_by=weight` cart rows. **POS:** age-attestation prompt blocks Complete until confirmed, loyalty in the pay methods, `min_age` carried on cart rows. **Web:** `/customers/credit`, `/loyalty`, `/deliveries`, `/butchery` pages + nav entries, `min_age` on product + category forms. Till sync carries `min_age` (`COALESCE(p.min_age, c.min_age)`); localdb `products.min_age` auto-migrated. Integration tests per module (credit, loyalty, delivery, butchery, liquor) + `go test` green, `golangci-lint` 0 issues, svelte-check 0/0. |
| 2026-12-15 | Live test of Phase 16 on the demo tenant (device activated via the real terminal/code/activate flow, sales posted over `/pos/sales`). Verified end-to-end: loyalty earn (KSh 350 -> 3 pts) + redeem (-3 pts against a KSh 30 sale) + balance/feed; credit sale -> statement -> repayment reduces balance in-tx -> `credit_limit` refusal at limit; carcass TAG-101 -> UI breakdown posts stock movements (+40 kg STEAK-BF / -40 kg CARCASS-BF, `butchery_breakdown` ref) with yield 33.3% / KSh 400 per kg; delivery pending->dispatched->delivered with skipped/backward transitions refused; age gate (BEER-TUSKER `min_age=18`) refuses without `age_verified`, passes with it, and `outside_licence_hours` fires when the window excludes sale time; `min_age` reaches the till via sync, including category fallback (VODKA-SMIRN inherits 18 from Alcohol). **Bugs the live run caught:** (1) `GET /t/catalog/products` 500'd - `prodCols` is multi-line so the `p.` ReplaceAll qualified only mid-line columns; `min_age` sits at a line start and stayed ambiguous against `categories.min_age`. prodCols is now one line. (2) `payments.methods` schema enum lacked `loyalty` - the setting could never be saved through the API; added. Tests + lint re-run green. |
| 2026-12-15 | **Cash management** (`/payments/cash`): the PAYMENTS nav item renders "coming soon" no more. Backend: `shifts.RecentMovements` - a tenant-wide drawer-movement feed (`GET /t/shifts/movements`) joining shift, cashier, terminal and branch, branch-scoped, `drawer_open` markers filtered out (the float `cash_in` already marks the opening). Page: KPIs (drawers open, expected in drawers, cash collected today, variance today), open-drawer table (click-through to `ShiftDetail`), per-method collections for today via `/t/sales/methods`, and the movement feed. **UI/UX bugs fixed this round:** (1) `StatCard` clipped long money values ("KSh 67,005." cut mid-string) - `.body`/`.txt` had no flex grow so the fixed sparkline starved the text; card is now a CSS container, spark hides under 320px width, value steps text-2xl->xl->lg and ellipsises with a `title` fallback. (2) `StatCard` dropped a `deltaLabel` when `delta` was null - the M-Pesa "N unallocated" note never rendered. (3) M-Pesa dashboard KPI showed "KSh KSh 0.00" - `formatMoney` already prefixes. (4) Dashboard sales chart read "No sales in this period yet" with KSh 8,460 sold - `fill()` keyed rows by `toISOString()` (UTC) while the API buckets EAT days; and deeper, every `from`/`to`/`since`/`until` filter was parsed as a UTC day (a "today" window rolled at 03:00 EAT, not midnight). New `httpx.ParseDay` parses filter dates in Africa/Nairobi; `DATE(x)=CURDATE()`/`GROUP BY DATE(sold_at)`/STK-push daily cap/expiry+overdue CURDATE() sites now shift to EAT day boundaries; frontend date params go through `dayISO()` (EAT), incl. reports pages, SaleList, sales history, tax pages and platform tax. (5) `AreaChart` clipped long y labels ("h 7,500.00") - left gutter now derives from the widest tick label; sparse series (<=14 pts) draw point markers so a single-day window is visible. (6) `delivery.Update` wiped rider/phone/note on status-only PATCHes (the UI's `move()`); fields now guard like `Address`. Same wipe class fixed in `customers.Update` (phone/email/kra_pin - a credit-limit PATCH no longer erases contact data). (7) Deliveries `move()` buttons were re-clickable mid-flight - disabled while saving. (8) POS `ShiftModal` cash in/out accepted empty/zero/non-numeric amounts - validated per mode (cash requires >0, close requires a number, float may be 0). (9) Butchery pickers listed every product incl. non-stocked/unit items and the carcass itself - filtered to `track_stock && sell_by='weight'`, carcass excluded by SKU. Verified: go build/test + golangci-lint clean on touched packages, svelte-check web/platform/pos 0/0, prettier clean, deliveries rider survives a status-only PATCH live, `/t/shifts/movements` returns the float row, dashboard chart + KPIs render correctly. **Remaining "coming soon":** `/settings/integrations` only (intentional stub). |

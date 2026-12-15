// Package reports serves the back-office reports: sales, tax/VAT, inventory,
// M-Pesa reconciliation and consolidated multi-branch views, plus CSV/XLSX
// export and the platform analytics overview.
package reports

import (
	"time"

	"github.com/shopspring/decimal"
)

// Filter scopes every report: a date window (on sold_at / created_at)
// and the actor's visible branches (nil = all accessible).
type Filter struct {
	From      *time.Time
	To        *time.Time // exclusive
	BranchIDs []uint64   // nil = all accessible branches
	BranchID  uint64     // explicit single-branch pick
	Days      int        // lookback for expiry/dead-stock reports
}

// SalesSummary is the KPI row above a sales report.
type SalesSummary struct {
	Count    int             `db:"count" json:"count"`
	Subtotal decimal.Decimal `db:"subtotal" json:"subtotal"`
	Discount decimal.Decimal `db:"discount" json:"discount"`
	Tax      decimal.Decimal `db:"tax" json:"tax"`
	Total    decimal.Decimal `db:"total" json:"total"`
	Refunds  decimal.Decimal `db:"refunds" json:"refunds"`
}

// SalesRow is one grouped line of the sales report. Which grouping the label
// carries depends on group_by (day, product, category, cashier, branch,
// payment method).
type SalesRow struct {
	Label    string          `db:"label" json:"label"`
	Detail   string          `db:"detail" json:"detail"`
	Count    int             `db:"count" json:"count"`
	Qty      decimal.Decimal `db:"qty" json:"qty"`
	Subtotal decimal.Decimal `db:"subtotal" json:"subtotal"`
	Discount decimal.Decimal `db:"discount" json:"discount"`
	Tax      decimal.Decimal `db:"tax" json:"tax"`
	Total    decimal.Decimal `db:"total" json:"total"`
}

// SalesReport is the sales report payload.
type SalesReport struct {
	GroupBy string       `json:"group_by"`
	Summary SalesSummary `json:"summary"`
	Rows    []SalesRow   `json:"rows"`
}

// TaxRow is one VAT-rate band of the tax report.
type TaxRow struct {
	Rate    string          `db:"rate" json:"rate"`
	Sales   int             `db:"sales" json:"sales"`
	Qty     decimal.Decimal `db:"qty" json:"qty"`
	Taxable decimal.Decimal `db:"taxable" json:"taxable"`
	Tax     decimal.Decimal `db:"tax" json:"tax"`
	Gross   decimal.Decimal `db:"gross" json:"gross"`
}

// TaxReport is the VAT report payload.
type TaxReport struct {
	Rows    []TaxRow        `json:"rows"`
	Taxable decimal.Decimal `json:"taxable"`
	Tax     decimal.Decimal `json:"tax"`
	Gross   decimal.Decimal `json:"gross"`
}

// ValuationRow is one product's stock value in a branch.
type ValuationRow struct {
	Product string          `db:"product" json:"product"`
	SKU     string          `db:"sku" json:"sku"`
	Variant string          `db:"variant" json:"variant"`
	Branch  string          `db:"branch" json:"branch"`
	Qty     decimal.Decimal `db:"qty" json:"qty"`
	AvgCost decimal.Decimal `db:"avg_cost" json:"avg_cost"`
	Value   decimal.Decimal `db:"value" json:"value"`
}

// MovementRow is one product's movement totals over the window.
type MovementRow struct {
	Product  string          `db:"product" json:"product"`
	SKU      string          `db:"sku" json:"sku"`
	Received decimal.Decimal `db:"received" json:"received"`
	Sold     decimal.Decimal `db:"sold" json:"sold"`
	Returned decimal.Decimal `db:"returned" json:"returned"`
	Adjusted decimal.Decimal `db:"adjusted" json:"adjusted"`
	Wasted   decimal.Decimal `db:"wasted" json:"wasted"`
	Net      decimal.Decimal `db:"net" json:"net"`
}

// ExpiryRow is one batch approaching its expiry date.
type ExpiryRow struct {
	Product string          `db:"product" json:"product"`
	SKU     string          `db:"sku" json:"sku"`
	Variant string          `db:"variant" json:"variant"`
	Branch  string          `db:"branch" json:"branch"`
	BatchNo string          `db:"batch_no" json:"batch_no"`
	Expiry  time.Time       `db:"expiry" json:"expiry"`
	Days    int             `db:"days" json:"days"`
	Qty     decimal.Decimal `db:"qty" json:"qty"`
	Value   decimal.Decimal `db:"value" json:"value"`
}

// DeadStockRow is a product holding stock with no sales in the window.
type DeadStockRow struct {
	Product  string          `db:"product" json:"product"`
	SKU      string          `db:"sku" json:"sku"`
	Variant  string          `db:"variant" json:"variant"`
	Branch   string          `db:"branch" json:"branch"`
	Qty      decimal.Decimal `db:"qty" json:"qty"`
	Value    decimal.Decimal `db:"value" json:"value"`
	LastSale *time.Time      `db:"last_sale" json:"last_sale"`
}

// MpesaRow is one day's M-Pesa reconciliation line.
type MpesaRow struct {
	Day         string          `db:"day" json:"day"`
	Collections int             `db:"collections" json:"collections"`
	Collected   decimal.Decimal `db:"collected" json:"collected"`
	Allocated   decimal.Decimal `db:"allocated" json:"allocated"`
	Unallocated decimal.Decimal `db:"unallocated" json:"unallocated"`
}

// MpesaReport is the M-Pesa reconciliation payload.
type MpesaReport struct {
	Rows             []MpesaRow      `db:"-" json:"rows"`
	Collected        decimal.Decimal `db:"collected" json:"collected"`
	Collections      int             `db:"collections" json:"collections"`
	Allocated        decimal.Decimal `db:"allocated" json:"allocated"`
	AllocatedCount   int             `db:"allocated_count" json:"allocated_count"`
	Unallocated      decimal.Decimal `db:"unallocated" json:"unallocated"`
	UnallocatedCount int             `db:"unallocated_count" json:"unallocated_count"`
	Pending          int             `db:"-" json:"pending"`
	Reversed         decimal.Decimal `db:"-" json:"reversed"`
}

// BranchRow is one line of the consolidated multi-branch report.
type BranchRow struct {
	Branch         string          `db:"branch" json:"branch"`
	BranchID       uint64          `db:"branch_id" json:"-"`
	SalesCount     int             `db:"sales_count" json:"sales_count"`
	SalesTotal     decimal.Decimal `db:"sales_total" json:"sales_total"`
	Tax            decimal.Decimal `db:"tax" json:"tax"`
	MpesaCollected decimal.Decimal `db:"mpesa_collected" json:"mpesa_collected"`
	StockValue     decimal.Decimal `db:"stock_value" json:"stock_value"`
	LowStock       int             `db:"low_stock" json:"low_stock"`
}

// TenantSales is one tenant's recent trading volume (platform analytics).
type TenantSales struct {
	Tenant string          `db:"tenant" json:"tenant"`
	Slug   string          `db:"slug" json:"slug"`
	Status string          `db:"status" json:"status"`
	Sales  int             `db:"sales" json:"sales"`
	Total  decimal.Decimal `db:"total" json:"total"`
}

// PlatformOverview is the platform analytics payload.
type PlatformOverview struct {
	TenantsTotal     int             `json:"tenants_total"`
	TenantsByStatus  map[string]int  `json:"tenants_by_status"`
	UsersTotal       int             `json:"users_total"`
	TerminalsTotal   int             `json:"terminals_total"`
	TerminalsOnline  int             `json:"terminals_online"`
	ActiveTenants30d int             `json:"active_tenants_30d"`
	SalesTotal30d    decimal.Decimal `json:"sales_total_30d"`
	TopTenants       []TenantSales   `json:"top_tenants"`
	Sync             SyncTotals      `json:"sync"`
	Etims            EtimsTotals     `json:"etims"`
}

// SyncTotals is offline-sync health across every till (platform).
type SyncTotals struct {
	PendingSales     int `db:"pending_sales" json:"pending_sales"`
	FailedSales      int `db:"failed_sales" json:"failed_sales"`
	TillsWithBacklog int `db:"tills_backlog" json:"tills_with_backlog"`
	OpenConflicts    int `db:"-" json:"open_conflicts"`
	OpenDeadLetters  int `db:"-" json:"open_dead_letters"`
}

// EtimsTotals is KRA eTIMS health across tenants (platform).
type EtimsTotals struct {
	DevicesLive  int `db:"devices_live" json:"devices_live"`
	DevicesError int `db:"devices_error" json:"devices_error"`
	Pending      int `db:"pending" json:"pending"`
	Rejected     int `db:"rejected" json:"rejected"`
	Review       int `db:"review" json:"review"`
}

// TillHealth is one till that needs attention (platform sync view).
type TillHealth struct {
	Tenant          string     `db:"tenant" json:"tenant"`
	Slug            string     `db:"slug" json:"slug"`
	Branch          string     `db:"branch" json:"branch"`
	Terminal        string     `db:"terminal" json:"terminal"`
	AppVersion      *string    `db:"app_version" json:"app_version"`
	LastSeenAt      *time.Time `db:"last_seen_at" json:"last_seen_at"`
	Pending         int        `db:"sync_pending" json:"pending"`
	Failed          int        `db:"sync_failed" json:"failed"`
	OldestPendingAt *time.Time `db:"sync_oldest_pending_at" json:"oldest_pending_at"`
	LastError       string     `db:"sync_last_error" json:"last_error"`
	OpenConflicts   int        `db:"open_conflicts" json:"open_conflicts"`
	OpenDeadLetters int        `db:"open_dead_letters" json:"open_dead_letters"`
}

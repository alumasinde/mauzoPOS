package sales

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/security"
	"mauzo/internal/modules/catalog"
)

// Offline uploads (Phase 14).
//
// A sale a till completed while disconnected has already happened: the
// customer paid and left with the goods. When the server disagrees with the
// till about it — the price changed in the back office meanwhile, stock ran
// out, a supervisor approved a discount with a PIN only the till could
// check — refusing the upload would lose a real sale. Instead the sale is
// recorded the way it happened and a sync conflict is raised for a manager
// to review. Only uploads that are wrong in themselves (malformed, payments
// that cannot add up under any pricing, an unauthorized discount) are
// refused, and those land in the dead-letter queue.

// Conflict kinds.
const (
	ConflictPriceMismatch = "price_mismatch"
	ConflictOversold      = "oversold"
	ConflictOfflineAuth   = "offline_authorization"
	ConflictCreditLimit   = "credit_limit"
	ConflictMpesa         = "mpesa_unverified"
	ConflictArchived      = "product_archived"
)

// Conflict is one review flag raised while recording an offline sale.
type Conflict struct {
	Kind    string         `json:"kind"`
	Summary string         `json:"summary"`
	Details map[string]any `json:"details,omitempty"`
}

// TillLine is how the till priced one line when it sold it offline: the unit
// price it charged (list price or authorized override) and the line's own
// discount (promotion + manual, without the order-discount share).
type TillLine struct {
	UnitPrice string `json:"unit_price"`
	Discount  string `json:"discount"`
	Promotion string `json:"promotion,omitempty"`
}

// archivedConflicts flags lines whose product was archived after the till
// last synced.
func archivedConflicts(lines []line) []Conflict {
	var out []Conflict
	for _, l := range lines {
		if l.product.Status != "" && l.product.Status != catalog.StatusActive {
			out = append(out, Conflict{
				Kind:    ConflictArchived,
				Summary: fmt.Sprintf("%s was sold offline after it was archived", l.name),
				Details: map[string]any{"product": l.name, "sku": l.sku, "qty": l.qty.String()},
			})
		}
	}
	return out
}

// applyTillPricing re-prices the resolved lines with the till's own figures.
// It reports false when the upload carries no usable till pricing — the
// caller then keeps the server's verdict.
func applyTillPricing(till []TillLine, lines []line) bool {
	if len(till) != len(lines) {
		return false
	}
	units := make([]decimal.Decimal, len(lines))
	discs := make([]decimal.Decimal, len(lines))
	for i, tl := range till {
		u, err := decimal.NewFromString(strings.TrimSpace(tl.UnitPrice))
		if err != nil || u.IsNegative() {
			return false
		}
		d := decimal.Zero
		if s := strings.TrimSpace(tl.Discount); s != "" {
			if d, err = decimal.NewFromString(s); err != nil || d.IsNegative() {
				return false
			}
		}
		if d.GreaterThan(lines[i].qty.Mul(u)) {
			return false
		}
		units[i], discs[i] = u, d
	}
	for i := range lines {
		lines[i].unit = units[i]
		lines[i].discount = discs[i]
		lines[i].promo = till[i].Promotion
	}
	return true
}

// priceDiffs lists the lines whose unit price differs between server and
// till, for the conflict details.
func priceDiffs(server []decimal.Decimal, lines []line) []map[string]any {
	out := []map[string]any{}
	for i, l := range lines {
		if i < len(server) && !server[i].Equal(l.unit) {
			out = append(out, map[string]any{
				"product": l.name, "qty": l.qty.String(),
				"server_price": server[i].StringFixed(2), "till_price": l.unit.StringFixed(2),
			})
		}
	}
	return out
}

// oversoldConflicts checks, inside the sale's transaction, the branch stock
// left for each stock-tracked line and flags any that went negative.
func (s *Service) oversoldConflicts(ctx context.Context, tx *sqlx.Tx, tenantID, branchID uint64,
	lines []line) ([]Conflict, error) {
	type key struct{ product, variant uint64 }
	seen := map[key]bool{}
	var out []Conflict
	for _, l := range lines {
		if !l.product.TrackStock || l.product.Kind == catalog.KindService {
			continue
		}
		k := key{l.product.ID, l.variantID}
		if seen[k] {
			continue
		}
		seen[k] = true
		left, err := s.repo.BranchStock(ctx, tx, tenantID, branchID, l.product.ID, l.variantID)
		if err != nil {
			return nil, err
		}
		if left.IsNegative() {
			out = append(out, Conflict{
				Kind:    ConflictOversold,
				Summary: fmt.Sprintf("%s oversold offline — branch stock is now %s", l.name, left.String()),
				Details: map[string]any{"product": l.name, "sku": l.sku, "sold": l.qty.String(), "stock_after": left.String()},
			})
		}
	}
	return out, nil
}

// mpesaConflicts flags M-Pesa payments recorded unverified.
func mpesaConflicts(payments []SalePayment) []Conflict {
	var out []Conflict
	for _, p := range payments {
		if p.Method == "mpesa" && p.Status == PayUnverified {
			out = append(out, Conflict{
				Kind:    ConflictMpesa,
				Summary: fmt.Sprintf("M-Pesa code %s (KSh %s) could not be matched to a confirmed payment", p.Reference, p.Amount.StringFixed(2)),
				Details: map[string]any{"reference": p.Reference, "amount": p.Amount.StringFixed(2)},
			})
		}
	}
	return out
}

// recordConflicts writes the sale's conflicts inside its transaction, so a
// rolled-back sale never leaves a dangling flag.
func (s *Service) recordConflicts(ctx context.Context, tx *sqlx.Tx, in CompleteInput, saleID uint64,
	conflicts []Conflict) error {
	for _, c := range conflicts {
		details, err := json.Marshal(c.Details)
		if err != nil {
			return err
		}
		summary := c.Summary
		if len(summary) > 255 {
			summary = summary[:255]
		}
		if err := s.repo.InsertConflict(ctx, tx, ConflictRow{
			TenantID: in.TenantID, BranchID: in.BranchID, TerminalID: in.TerminalID, SaleID: saleID,
			PublicID: security.NewPublicID(), Kind: c.Kind, Summary: summary, Details: string(details),
		}); err != nil {
			return err
		}
	}
	return nil
}

// ConflictRow is the stored shape of a conflict (see migration 00022).
type ConflictRow struct {
	TenantID   uint64
	BranchID   uint64
	TerminalID *uint64
	SaleID     uint64
	PublicID   string
	Kind       string
	Summary    string
	Details    string
}

// InsertConflict writes one sync conflict inside tx.
func (r *Repo) InsertConflict(ctx context.Context, tx *sqlx.Tx, c ConflictRow) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO sync_conflicts (tenant_id, branch_id, terminal_id, sale_id, public_id, kind, summary, details)
		 VALUES (?,?,?,?,?,?,?,?)`,
		c.TenantID, c.BranchID, c.TerminalID, c.SaleID, c.PublicID, c.Kind, c.Summary, c.Details)
	return err
}

// BranchStock is the branch's on-hand quantity of a product/variant across
// every location and batch, read inside tx (after the sale's own movement).
func (r *Repo) BranchStock(ctx context.Context, tx *sqlx.Tx, tenantID, branchID, productID, variantID uint64) (decimal.Decimal, error) {
	var q decimal.Decimal
	err := tx.GetContext(ctx, &q,
		`SELECT COALESCE(SUM(qty), 0) FROM stock_balances
		 WHERE tenant_id = ? AND branch_id = ? AND product_id = ? AND variant_id = ?`,
		tenantID, branchID, productID, variantID)
	return q, err
}

// FindByIdempotencyKey returns the sale already recorded under key, or nil.
// Uploads check it first: a sale that reached the server once (its reply
// lost on the way back) must deduplicate even if the cashier's permissions
// or the supervisor grant it carried have since changed or expired.
func (s *Service) FindByIdempotencyKey(ctx context.Context, tenantID uint64, key string) (*SaleDetail, error) {
	if key == "" {
		return nil, nil
	}
	sale, err := s.repo.ByIdempotencyKey(ctx, tenantID, key)
	if err != nil || sale == nil {
		return nil, err
	}
	d, err := s.detail(ctx, *sale)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

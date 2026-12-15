package sales

import (
	"context"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/db"
	"mauzo/internal/core/security"
	"mauzo/internal/modules/catalog"
	"mauzo/internal/modules/customers"
	"mauzo/internal/modules/inventory"
)

// LineInput is one line the client submits. Prices are recomputed
// server-side; override/discounts are applied only within the acting user's
// permissions (a supervisor grant is required beyond role limits).
type LineInput struct {
	ProductID     string  `json:"product_id"` // public id
	VariantID     string  `json:"variant_id"` // public id, optional
	Qty           string  `json:"qty"`
	PriceOverride *string `json:"price_override"` // final unit price - needs pos.price.override
	Discount      string  `json:"discount"`       // manual absolute discount
	// ScaleCode is the scale label the line was scanned from. A price-embedded
	// label's price is accepted as the line price without pos.price.override
	// when the label decodes to this product at exactly that price.
	ScaleCode string `json:"scale_code,omitempty"`
}

// PaymentInput is one tendered payment (multiple rows = split payment).
type PaymentInput struct {
	Method    string  `json:"method"`
	Amount    string  `json:"amount"`              // applied to the sale
	Tendered  *string `json:"tendered,omitempty"`  // cash given / M-Pesa amount received
	Reference string  `json:"reference,omitempty"` // card/bank
}

// CompleteInput is everything needed to record a sale.
type CompleteInput struct {
	TenantID   uint64
	BranchID   uint64
	TerminalID *uint64
	CashierID  *uint64 // user who rang it (device sign-in or actor)
	CustomerID string  // public id, optional
	// BuyerPIN / BuyerName: the buyer's KRA PIN for a tax invoice (optional).
	BuyerPIN      string
	BuyerName     string
	CustomerGroup string

	IdempotencyKey string
	Source         string
	SoldAt         time.Time
	Lines          []LineInput
	OrderDiscount  string
	Payments       []PaymentInput

	// Authorization: the acting user's role perms/limits are loaded by the
	// service. SupervisorID marks elevated operations authorized by a
	// supervisor grant (POS) or left nil.
	ActorID      uint64
	ActorType    string
	SupervisorID *uint64
	DiscountNote string
	// AgeVerified is the cashier's attestation for age-restricted lines
	// (liquor). Required online when the cart's max min_age > 0.
	AgeVerified bool
	// Offline marks a sale the till completed without the server. Its M-Pesa
	// codes are verified on upload; one that cannot be matched is recorded
	// as unverified instead of rejecting a sale that already happened.
	// Disagreements are recorded as sync conflicts (see offline.go).
	Offline bool
	// TillLines is how the till priced each line (offline uploads only):
	// used when the server's current prices no longer match what the
	// customer paid.
	TillLines []TillLine
	// Conflicts raised by the caller before Complete (e.g. a supervisor PIN
	// verified only on the till). Recorded with the sale, offline only.
	Conflicts []Conflict
}

// line is a resolved line mid-pipeline.
type line struct {
	product    catalog.Product
	variantID  uint64
	variantPub string
	name       string
	sku        string
	qty        decimal.Decimal
	unit       decimal.Decimal // after list price / override, before discounts
	promo      string
	override   bool
	discount   decimal.Decimal // promo + manual + order share
	total      decimal.Decimal // qty*unit - discount (2dp)
	tax        decimal.Decimal
	taxRate    *decimal.Decimal
	taxCode    string
}

// offlineConflicts collects review flags for a sale the till recorded while
// disconnected: the till's own conflicts plus any lines the server has since
// archived. Online sales carry none.
func offlineConflicts(in CompleteInput, lines []line) []Conflict {
	if !in.Offline {
		return nil
	}
	return append(in.Conflicts, archivedConflicts(lines)...)
}

// Complete records a sale atomically: lines + payments + stock decrement +
// audit row in one transaction. Idempotent on IdempotencyKey - a retried
// upload returns the original sale with deduplicated=true.
func (s *Service) Complete(ctx context.Context, in CompleteInput) (SaleDetail, bool, error) {
	if in.IdempotencyKey != "" {
		if dup, err := s.repo.ByIdempotencyKey(ctx, in.TenantID, in.IdempotencyKey); err != nil {
			return SaleDetail{}, false, err
		} else if dup != nil {
			d, err := s.detail(ctx, *dup)
			return d, true, err
		}
	}
	if len(in.Lines) == 0 {
		return SaleDetail{}, false, ErrNoLines
	}
	if len(in.Payments) == 0 {
		return SaleDetail{}, false, ErrNoPayments
	}
	normalizeCompleteInput(&in)
	if err := normalizeBuyer(&in); err != nil {
		return SaleDetail{}, false, err
	}
	authz, lines, priced, err := s.priceSale(ctx, in)
	if err != nil {
		return SaleDetail{}, false, err
	}
	if err := s.checkAge(ctx, in, lines); err != nil {
		return SaleDetail{}, false, err
	}

	conflicts := offlineConflicts(in, lines)

	customer, err := s.resolveCustomer(ctx, in)
	if err != nil {
		return SaleDetail{}, false, err
	}
	var customerID *uint64
	if customer != nil {
		customerID = &customer.ID
	}
	payments, change, creditOver, err := s.validatePayments(ctx, in.TenantID, customer, priced.total, in.Payments, in.Offline)
	if in.Offline && (errors.Is(err, ErrUnderpaid) || errors.Is(err, ErrOverpaid)) {
		var t saleTotals
		var mismatch *Conflict
		t, payments, change, creditOver, mismatch, err = s.repriceAtTill(ctx, in, authz, customer, lines, priced.total, err)
		if mismatch != nil {
			priced = t
			conflicts = append(conflicts, *mismatch)
		}
	}
	if err != nil {
		return SaleDetail{}, false, err
	}
	if creditOver != nil {
		conflicts = append(conflicts, creditConflict(*creditOver, customer.Name))
	}

	sale := Sale{
		TenantID: in.TenantID, BranchID: in.BranchID, TerminalID: in.TerminalID,
		CashierID: in.CashierID, CustomerID: customerID, BuyerPIN: in.BuyerPIN, BuyerName: in.BuyerName,
		PublicID: security.NewPublicID(), Status: StatusCompleted, Source: in.Source,
		Currency: "KES", Subtotal: priced.subtotal, Discount: priced.discount, Tax: priced.tax, Total: priced.total,
		Paid: priced.total, ChangeDue: change, DiscountNote: in.DiscountNote, SoldAt: in.SoldAt,
	}
	if in.IdempotencyKey != "" {
		sale.IdemKey = &in.IdempotencyKey
	}
	s.stampShift(ctx, in, &sale)

	if err := s.insertSale(ctx, in, &sale, lines, payments, &conflicts); err != nil {
		if errors.Is(err, ErrDuplicateSale) && in.IdempotencyKey != "" {
			// Concurrent retry won the insert - return its sale.
			dup, derr := s.repo.ByIdempotencyKey(ctx, in.TenantID, in.IdempotencyKey)
			if derr == nil && dup != nil {
				d, derr := s.detail(ctx, *dup)
				return d, true, derr
			}
		}
		return SaleDetail{}, false, err
	}
	d, err := s.detail(ctx, sale)
	d.Conflicts = conflicts
	return d, false, err
}

// cashierAuthz loads the acting user's permissions and role limits.
func (s *Service) cashierAuthz(ctx context.Context, in CompleteInput) (*CashierAuthz, error) {
	id := in.ActorID
	if in.CashierID != nil {
		id = *in.CashierID
	}
	a, err := s.repo.CashierAuthz(ctx, in.TenantID, id)
	if err != nil {
		return nil, ErrCashierNotFound
	}
	return a, nil
}

// insertSale is the transactional half of Complete.
func (s *Service) insertSale(ctx context.Context, in CompleteInput, sale *Sale,
	lines []line, payments []SalePayment, conflicts *[]Conflict) error {
	pre := len(*conflicts)
	return db.WithTx(ctx, s.conn, func(tx *sqlx.Tx) error {
		no, err := s.repo.NextCounter(ctx, tx, sale.TenantID, counterReceipt)
		if err != nil {
			return err
		}
		sale.ReceiptNo = no
		if err := s.repo.InsertSale(ctx, tx, sale); err != nil {
			if isDup(err) {
				return ErrDuplicateSale
			}
			return err
		}
		stockItems := make([]inventory.LineRequest, 0, len(lines))
		for i, l := range lines {
			it := SaleItem{
				TenantID: sale.TenantID, SaleID: sale.ID, LineNo: i + 1,
				ProductID: l.product.ID, Name: l.name, SKU: l.sku, Qty: l.qty,
				UnitPrice: l.unit, Discount: l.discount, TaxRate: l.taxRate, TaxCode: strPtr(l.taxCode), Tax: l.tax,
				Total: l.total, PriceOverride: l.override, Promotion: l.promo,
			}
			if l.variantID != 0 {
				it.VariantID = &l.variantID
			}
			if err := s.repo.InsertItem(ctx, tx, &it); err != nil {
				return err
			}
			if l.product.TrackStock && l.product.Kind != catalog.KindService {
				req := inventory.LineRequest{ProductID: l.product.PublicID, Qty: l.qty.String()}
				if l.variantPub != "" {
					req.VariantID = l.variantPub
				}
				stockItems = append(stockItems, req)
			}
		}
		// Claim the M-Pesa transactions cited by payment references - a
		// mismatched or unconfirmed code rolls the whole sale back (online),
		// or is recorded as unverified (offline upload).
		if err := s.consumeMpesa(ctx, tx, sale.TenantID, payments, sale.ID, in.Offline); err != nil {
			return err
		}
		for i := range payments {
			payments[i].SaleID = sale.ID
			if err := s.repo.InsertPayment(ctx, tx, &payments[i]); err != nil {
				return err
			}
		}
		// Loyalty: debit tendered points and credit the earn on the
		// non-points spend, atomically with the sale.
		if s.loyalty != nil && sale.CustomerID != nil {
			redeem, earnBase := loyaltyAmounts(payments, sale.Total)
			if err := s.loyalty.PostSaleTx(ctx, tx, sale.TenantID, sale.ID, *sale.CustomerID,
				redeem, earnBase, in.CashierID); err != nil {
				return err
			}
		}
		if len(stockItems) > 0 {
			if err := s.stock.PostStockInTx(ctx, tx, sale.TenantID, in.ActorID, sale.BranchID,
				"sale", "sale", sale.PublicID, "", "", stockItems, -1); err != nil {
				return err
			}
		}
		if in.Offline {
			// A retried transaction must not double the in-tx conflicts.
			*conflicts = (*conflicts)[:pre]
			*conflicts = append(*conflicts, mpesaConflicts(payments)...)
			over, err := s.oversoldConflicts(ctx, tx, sale.TenantID, sale.BranchID, lines)
			if err != nil {
				return err
			}
			*conflicts = append(*conflicts, over...)
			if err := s.recordConflicts(ctx, tx, in, sale.ID, *conflicts); err != nil {
				return err
			}
		}
		return s.repo.InsertAudit(ctx, tx, sale.TenantID, sale.BranchID, in.ActorID,
			in.ActorType, "sale.completed", sale.PublicID, map[string]any{
				"receipt_no": sale.ReceiptNo, "total": sale.Total.String(),
				"payments": len(payments), "source": sale.Source,
				"supervisor_id": in.SupervisorID,
			})
	})
}

// saleTotals are the money totals finalizeLines computes.
type saleTotals struct{ subtotal, discount, tax, total decimal.Decimal }

// repriceAtTill handles an offline sale whose payment no longer matches the
// server's prices: the sale is recorded at the till's prices (what the
// customer paid) and a price_mismatch conflict is returned for review. When
// the till's pricing is missing or still does not balance, the original
// payment error stands (mismatch is nil).
func (s *Service) repriceAtTill(ctx context.Context, in CompleteInput, authz *CashierAuthz,
	customer *customers.Customer, lines []line, serverTotal decimal.Decimal, payErr error,
) (t saleTotals, payments []SalePayment, change decimal.Decimal, creditOver *decimal.Decimal, mismatch *Conflict, err error) {
	serverUnits := make([]decimal.Decimal, len(lines))
	for i := range lines {
		serverUnits[i] = lines[i].unit
	}
	if !applyTillPricing(in.TillLines, lines) {
		return t, nil, change, nil, nil, payErr
	}
	t.subtotal, t.discount, t.tax, t.total, err = finalizeLines(in.OrderDiscount, lines, authz, in.SupervisorID != nil)
	if err != nil {
		return t, nil, change, nil, nil, err
	}
	payments, change, creditOver, err = s.validatePayments(ctx, in.TenantID, customer, t.total, in.Payments, in.Offline)
	if err != nil {
		return t, nil, change, nil, nil, err
	}
	return t, payments, change, creditOver, &Conflict{
		Kind: ConflictPriceMismatch,
		Summary: "Sold offline for KSh " + t.total.StringFixed(2) +
			"; current prices total KSh " + serverTotal.StringFixed(2),
		Details: map[string]any{
			"server_total": serverTotal.StringFixed(2), "till_total": t.total.StringFixed(2),
			"lines": priceDiffs(serverUnits, lines),
		},
	}, nil
}

// priceSale resolves the lines and prices them: list prices, promotions, the
// cashier's discounts and the order discount. The acting user's permissions
// and role limits govern overrides and discounts server-side - the PIN screen
// is not the security boundary.
func (s *Service) priceSale(ctx context.Context, in CompleteInput) (*CashierAuthz, []line, saleTotals, error) {
	var t saleTotals
	authz, err := s.cashierAuthz(ctx, in)
	if err != nil {
		return nil, nil, t, err
	}
	lines, err := s.resolveLines(ctx, in, authz)
	if err != nil {
		return nil, nil, t, err
	}
	if err := s.applyPromos(ctx, in.TenantID, in.SoldAt, lines); err != nil {
		return nil, nil, t, err
	}
	if err := applyManualDiscounts(in.Lines, lines, authz, in.SupervisorID != nil); err != nil {
		return nil, nil, t, err
	}
	t.subtotal, t.discount, t.tax, t.total, err = finalizeLines(in.OrderDiscount, lines, authz, in.SupervisorID != nil)
	return authz, lines, t, err
}

// creditConflict flags an offline credit sale that took the customer over
// their limit.
func creditConflict(over decimal.Decimal, customer string) Conflict {
	return Conflict{
		Kind:    ConflictCreditLimit,
		Summary: "Credit sale offline took the customer KSh " + over.StringFixed(2) + " over their limit",
		Details: map[string]any{"over_by": over.StringFixed(2), "customer": customer},
	}
}

package bindings

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"mauzo/desktop/localdb"
	"mauzo/internal/core/security"
	"mauzo/pkg/receiptfmt"
)

// PayLine is the wire shape of one cart line for POST /pos/sales.
type PayLine struct {
	ProductID     string `json:"product_id"`
	VariantID     string `json:"variant_id,omitempty"`
	Qty           string `json:"qty"`
	PriceOverride string `json:"price_override,omitempty"`
	Discount      string `json:"discount,omitempty"`
	ScaleCode     string `json:"scale_code,omitempty"`
}

// PayMethod is one tendered payment in the request.
type PayMethod struct {
	Method    string `json:"method"`
	Amount    string `json:"amount"`
	Tendered  string `json:"tendered,omitempty"`
	Reference string `json:"reference,omitempty"`
}

// salePayload is the POST /pos/sales body - also what pending_sales stores so
// the upload pipeline replays the exact same request.
type salePayload struct {
	IdempotencyKey  string      `json:"idempotency_key"`
	CashierID       string      `json:"cashier_id"`
	CustomerID      string      `json:"customer_id,omitempty"`
	SoldAt          string      `json:"sold_at"`
	Lines           []PayLine   `json:"lines"`
	OrderDiscount   string      `json:"order_discount"`
	Payments        []PayMethod `json:"payments"`
	SupervisorGrant string      `json:"supervisor_grant,omitempty"`
	DiscountNote    string      `json:"discount_note,omitempty"`
	// Offline tells the server this sale already happened at the till: an
	// M-Pesa code it cannot match is recorded as unverified, not refused,
	// and disagreements become review flags instead of refusals.
	Offline bool `json:"offline,omitempty"`
	// SupervisorID names the supervisor whose PIN approved the sale (used by
	// the server only for offline uploads, when no live grant exists).
	SupervisorID string `json:"supervisor_id,omitempty"`
	// TillLines is how the till priced each line, so an offline sale is
	// recorded at the price the customer paid even if prices changed since.
	TillLines []TillLine `json:"till_lines,omitempty"`
	// BuyerPIN / BuyerName put a business customer's KRA PIN on the eTIMS
	// invoice (so they can claim the input VAT).
	BuyerPIN  string `json:"buyer_pin,omitempty"`
	BuyerName string `json:"buyer_name,omitempty"`
	// AgeVerified is the cashier's attestation for age-restricted lines.
	AgeVerified bool `json:"age_verified,omitempty"`
}

// TillLine is the till's pricing of one line (see sales.TillLine).
type TillLine struct {
	UnitPrice string `json:"unit_price"`
	Discount  string `json:"discount"`
	Promotion string `json:"promotion,omitempty"`
}

// PayResult is what the UI shows after tendering.
type PayResult struct {
	SaleID    string `json:"sale_id"`
	ReceiptNo uint64 `json:"receipt_no"`
	Total     string `json:"total"`
	ChangeDue string `json:"change_due"`
	Offline   bool   `json:"offline"`
	// Printing outcome (a printer problem never fails the sale).
	Printed    bool   `json:"printed"`
	CanPrint   bool   `json:"can_print"` // PrintLast has a receipt to print
	PrintError string `json:"print_error,omitempty"`
	// ReceiptFile is the saved PDF when the till prints to PDF.
	ReceiptFile string `json:"receipt_file,omitempty"`
}

// saleResponse is the server reply to POST /pos/sales.
type saleResponse struct {
	Sale         saleDetailWire `json:"sale"`
	ReceiptNo    uint64         `json:"receipt_no"`
	Deduplicated bool           `json:"deduplicated"`
	Receipt      *struct {
		ID     string            `json:"id"`
		Output receiptfmt.Output `json:"output"`
	} `json:"receipt"`
}

// buildPayload converts the local cart into the server request. Public ids
// are resolved from the local mirror - never trusted from the UI.
func (a *App) buildPayload(cartJSON string, payments []PayMethod,
	orderDiscount, customerID, grant, note string, buyer Buyer, ageVerified bool) ([]byte, string, error) {
	var lines []CartLine
	if err := json.Unmarshal([]byte(cartJSON), &lines); err != nil {
		return nil, "", errors.New("bad cart")
	}
	if len(lines) == 0 {
		return nil, "", errors.New("empty cart")
	}
	ids := make([]uint64, 0, len(lines)*2)
	for _, l := range lines {
		ids = append(ids, l.ProductID)
		if l.VariantID != 0 {
			ids = append(ids, l.VariantID)
		}
	}
	refs, err := a.db.ProductRefs(a.ctx, ids)
	if err != nil {
		return nil, "", err
	}
	key := security.NewPublicID()
	pl := salePayload{
		IdempotencyKey: key, CashierID: a.cashierID(), CustomerID: customerID,
		SoldAt: time.Now().UTC().Format(time.RFC3339), Payments: payments,
		OrderDiscount: orderDiscount, DiscountNote: note,
		SupervisorID: a.grantSupervisor(grant),
		BuyerPIN:     buyer.PIN, BuyerName: buyer.Name,
		AgeVerified: ageVerified,
	}
	if !strings.HasPrefix(grant, offlineGrantPrefix) {
		pl.SupervisorGrant = grant // a till-minted grant means nothing to the server
	}
	for _, l := range lines {
		pub, ok := refs.Products[l.ProductID]
		if !ok {
			return nil, "", errors.New("product missing from local mirror - sync first")
		}
		line := PayLine{ProductID: pub, VariantID: refs.Variants[l.VariantID],
			Qty: l.Qty, PriceOverride: l.PriceOverride, Discount: l.Discount}
		if l.PriceOverride != "" {
			line.ScaleCode = l.ScaleCode
		}
		pl.Lines = append(pl.Lines, line)
	}
	raw, err := json.Marshal(pl)
	return raw, key, err
}

// Pay completes a sale: online it posts straight to the API (server recomputes
// pricing, decrements stock, writes the audit row in one transaction);
// offline it queues the same payload in pending_sales for the sync pipeline.
//
// buyerPIN / buyerName (optional) print a business customer's KRA PIN on the
// eTIMS invoice.
func (a *App) Pay(paymentsJSON, cartJSON, orderDiscount, customerID, grant, note,
	buyerPIN, buyerName string, ageVerified bool) (PayResult, error) {
	if a.db == nil {
		return PayResult{}, errors.New("local database not ready")
	}
	var payments []PayMethod
	if err := json.Unmarshal([]byte(paymentsJSON), &payments); err != nil || len(payments) == 0 {
		return PayResult{}, errors.New("at least one payment is required")
	}
	buyer, err := NormalizeBuyer(buyerPIN, buyerName)
	if err != nil {
		return PayResult{}, err
	}
	payload, key, err := a.buildPayload(cartJSON, payments, orderDiscount, customerID, grant, note, buyer, ageVerified)
	if err != nil {
		return PayResult{}, err
	}
	var out saleResponse
	err = a.request("POST", "/api/v1/pos/sales", json.RawMessage(payload), &out)
	if err == nil {
		res := PayResult{SaleID: out.Sale.ID, ReceiptNo: out.ReceiptNo,
			Total: out.Sale.Total, ChangeDue: out.Sale.ChangeDue}
		var rc receiptfmt.Output
		if out.Receipt != nil {
			rc = out.Receipt.Output // the server's issued snapshot
		} else {
			rc = a.receiptFromDetail(out.Sale)
		}
		a.afterSale(&res, &rc, hasCash(payments))
		return res, nil
	}
	if !errors.Is(err, ErrOffline) {
		return PayResult{}, supervisorError(err) // validation errors surface to the cashier
	}
	// Offline: queue the payload, flagged offline and carrying the till's
	// own pricing; the idempotency key makes replay safe.
	var lines []CartLine
	_ = json.Unmarshal([]byte(cartJSON), &lines)
	// The server will judge this sale by the same limits later; a sale it is
	// bound to refuse is stopped now, while the supervisor is still here.
	if err := a.checkLimits(lines, grant); err != nil {
		return PayResult{}, err
	}
	queued, err := a.markOffline(payload, lines)
	if err != nil {
		return PayResult{}, err
	}
	tenant, _ := a.db.Meta(a.ctx, "tenant_slug")
	if err := a.db.RecordPendingSale(a.ctx, key, string(queued), "{}", "", a.cashierID(), tenant); err != nil {
		return PayResult{}, err
	}
	res := PayResult{SaleID: key, Offline: true}
	if len(lines) > 0 {
		if rc, perr := a.provisionalReceipt(key, lines, payments, orderDiscount); perr == nil {
			a.afterSale(&res, &rc, hasCash(payments))
		} else {
			res.PrintError = perr.Error()
		}
	}
	return res, nil
}

// SaleDetail fetches one sale for the transaction-lookup screen.
func (a *App) SaleDetail(ref string) (json.RawMessage, error) {
	var out json.RawMessage
	err := a.request("GET", "/api/v1/pos/sales/"+urlQuery(ref), nil, &out)
	return out, err
}

// Customers lists synced customer accounts (credit picker).
func (a *App) Customers(search string) (json.RawMessage, error) {
	if a.db == nil {
		return nil, errors.New("local database not ready")
	}
	rows, err := a.db.Customers(a.ctx, search, 50)
	if err != nil {
		return nil, err
	}
	return json.Marshal(rows)
}

// markOffline flags a payload as an offline sale and attaches the till's
// pricing of each line (the same quote the cashier saw).
func (a *App) markOffline(payload []byte, lines []CartLine) ([]byte, error) {
	var p salePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, err
	}
	p.Offline = true
	if till, err := a.tillLines(lines); err == nil && len(till) == len(p.Lines) {
		p.TillLines = till
	}
	return json.Marshal(p)
}

// tillLines prices the cart with the local mirror exactly as the cashier
// saw it: the unit price charged (an override wins) and the line's promotion
// + manual discount.
func (a *App) tillLines(lines []CartLine) ([]TillLine, error) {
	if len(lines) == 0 {
		return nil, errors.New("empty cart")
	}
	q, err := a.db.QuoteCart(a.ctx, quoteLines(lines))
	if err != nil {
		return nil, err
	}
	out := make([]TillLine, len(lines))
	for i := range lines {
		pl := q.Lines[i]
		out[i] = TillLine{UnitPrice: pl.UnitPrice, Discount: pl.Discount, Promotion: pl.PromoName}
	}
	return out, nil
}

// quoteLines maps cart lines to the local pricing request.
func quoteLines(lines []CartLine) []localdb.QuoteLine {
	ql := make([]localdb.QuoteLine, len(lines))
	for i, l := range lines {
		ql[i] = localdb.QuoteLine{ProductID: l.ProductID, VariantID: l.VariantID, CategoryID: l.CategoryID,
			Qty: l.Qty, PriceOverride: l.PriceOverride, LineDiscount: l.Discount}
	}
	return ql
}

// PaymentMethods returns the methods this business accepts, in display order
// (the payments.methods setting synced from the back office).
func (a *App) PaymentMethods() []string {
	order := []string{"cash", "mpesa", "card", "bank", "credit", "loyalty"}
	allowed := map[string]bool{"cash": true, "mpesa": true, "card": true}
	if a.db != nil {
		if raw, _ := a.db.Setting(a.ctx, "payments.methods"); raw != "" {
			var list []string
			if json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
				allowed = map[string]bool{}
				for _, m := range list {
					allowed[m] = true
				}
			}
		}
	}
	out := []string{}
	for _, m := range order {
		if allowed[m] {
			out = append(out, m)
		}
	}
	return out
}

// Buyer is the customer named on the eTIMS invoice.
type Buyer struct {
	PIN  string
	Name string
}

var kraPIN = regexp.MustCompile(`^[AP][0-9]{9}[A-Z]$`)

// NormalizeBuyer checks a buyer KRA PIN at the till, so a typo is fixed
// while the customer is still at the counter (the server checks it again).
func NormalizeBuyer(pin, name string) (Buyer, error) {
	pin = strings.ToUpper(strings.TrimSpace(pin))
	name = strings.TrimSpace(name)
	if pin == "" {
		return Buyer{}, nil
	}
	if !kraPIN.MatchString(pin) {
		return Buyer{}, errors.New("the buyer's KRA PIN looks wrong - it is 11 characters, e.g. P051234567X")
	}
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return Buyer{PIN: pin, Name: name}, nil
}

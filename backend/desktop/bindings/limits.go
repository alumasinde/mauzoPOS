package bindings

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/shopspring/decimal"
)

// NeedsSupervisorPrefix starts the message of every Pay error a supervisor
// PIN can clear. The checkout screen asks for the PIN and pays again.
const NeedsSupervisorPrefix = "needs_supervisor: "

// supervisorCodes are the server refusals a supervisor grant resolves.
var supervisorCodes = map[string]bool{
	"discount_over_limit":   true,
	"price_override_denied": true,
	"grant_invalid":         true, // the approval expired or the API restarted
}

// supervisorError marks a server refusal that a supervisor PIN can clear.
func supervisorError(err error) error {
	var ae *apiError
	if errors.As(err, &ae) && supervisorCodes[ae.code] {
		return errors.New(NeedsSupervisorPrefix + ae.msg)
	}
	return err
}

// Permission codes the till checks before queueing an offline sale.
const (
	permDiscountApply    = "pos.discount.apply"
	permDiscountOverride = "pos.discount.override"
	permPriceOverride    = "pos.price.override"
)

// checkLimits applies the server's discount and price-override rules to a
// cart with the signed-in cashier's rights. A supervisor grant (online or
// till-minted) clears them, as it does on the server. Scale-label prices need
// no right. Used before an offline sale is queued.
func (a *App) checkLimits(lines []CartLine, grant string) error {
	if grant != "" {
		return nil
	}
	a.mu.Lock()
	sess := a.session
	a.mu.Unlock()
	if sess == nil {
		return errors.New("no cashier signed in")
	}
	has := map[string]bool{}
	for _, p := range sess.Permissions {
		has[p] = true
	}
	quoted := false
	var unit []decimal.Decimal
	for i, l := range lines {
		if l.PriceOverride != "" && l.ScaleCode == "" && !has[permPriceOverride] {
			return errors.New(NeedsSupervisorPrefix + "Changing a price needs a supervisor")
		}
		d, err := decimal.NewFromString(strings.TrimSpace(l.Discount))
		if err != nil || d.Sign() <= 0 {
			continue
		}
		if !has[permDiscountApply] && !has[permDiscountOverride] {
			return errors.New(NeedsSupervisorPrefix + "This cashier may not give discounts")
		}
		if has[permDiscountOverride] || sess.MaxDiscount == nil {
			continue
		}
		maxPct, err := decimal.NewFromString(*sess.MaxDiscount)
		if err != nil || maxPct.Sign() < 0 {
			continue
		}
		if !quoted {
			q, qerr := a.db.QuoteCart(a.ctx, quoteLines(withoutDiscounts(lines)))
			if qerr != nil || len(q.Lines) != len(lines) {
				return nil // cannot price locally: leave the judgement to the server
			}
			for _, pl := range q.Lines {
				u, _ := decimal.NewFromString(pl.UnitPrice)
				unit = append(unit, u)
			}
			quoted = true
		}
		qty, err := decimal.NewFromString(l.Qty)
		if err != nil {
			continue
		}
		gross := qty.Mul(unit[i])
		if d.Mul(decimal.NewFromInt(100)).GreaterThan(gross.Mul(maxPct)) {
			return errors.New(NeedsSupervisorPrefix + "Discount is above this cashier's limit")
		}
	}
	return nil
}

// withoutDiscounts copies lines with the manual discount cleared, so the
// quote's unit price is the undiscounted one the limit is measured against.
func withoutDiscounts(lines []CartLine) []CartLine {
	out := make([]CartLine, len(lines))
	for i, l := range lines {
		l.Discount = ""
		out[i] = l
	}
	return out
}

// SupervisorReason reports why this cart would need a supervisor PIN with
// the signed-in cashier's rights ("" when it would not). The checkout calls
// it the moment a discount or price is entered, so approval is asked for
// then — not at payment.
func (a *App) SupervisorReason(cartJSON string) string {
	var lines []CartLine
	if err := json.Unmarshal([]byte(cartJSON), &lines); err != nil {
		return ""
	}
	if err := a.checkLimits(lines, ""); err != nil {
		return strings.TrimPrefix(err.Error(), NeedsSupervisorPrefix)
	}
	return ""
}

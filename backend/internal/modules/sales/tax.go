package sales

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"mauzo/internal/core/httpx"
	"mauzo/internal/modules/catalog"
	"mauzo/pkg/taxcalc"
)

// Rates resolves the statutory rate of a KRA tax type on a day.
type Rates interface {
	RateAt(ctx context.Context, code string, at time.Time) (decimal.Decimal, error)
}

// BindTax wires the effective-dated tax rates (container wiring). Without
// it the product's own VAT rate is used.
func (s *Service) BindTax(r Rates) { s.rates = r }

// taxOf is the tax type and rate a product is sold under on a day: its
// classification (or the type its legacy VAT rate maps to) at the rate in
// force when it was sold. Non-VAT supplies carry no rate at all.
func (s *Service) taxOf(ctx context.Context, p catalog.Product, at time.Time) (string, *decimal.Decimal, error) {
	code := taxcalc.CodeForRate(p.VatRate)
	if p.TaxCode != nil && taxcalc.Valid(*p.TaxCode) {
		code = *p.TaxCode
	}
	if code == taxcalc.CodeNonVAT {
		return code, nil, nil
	}
	if s.rates == nil {
		if p.VatRate == nil {
			z := decimal.Zero
			return code, &z, nil
		}
		r := *p.VatRate
		return code, &r, nil
	}
	r, err := s.rates.RateAt(ctx, code, at)
	if err != nil {
		return "", nil, err
	}
	if !taxcalc.Charges(code) {
		r = decimal.Zero
	}
	return code, &r, nil
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// kraPIN is a KRA PIN: A (individual) or P (non-individual), 9 digits, a letter.
var kraPIN = regexp.MustCompile(`^[AP][0-9]{9}[A-Z]$`)

// ValidKRAPIN reports whether pin is a well-formed KRA PIN.
func ValidKRAPIN(pin string) bool { return kraPIN.MatchString(pin) }

// normalizeBuyer cleans the buyer's PIN and name. A malformed PIN refuses an
// online sale (the cashier can fix it); an offline sale already happened, so
// the PIN is dropped instead of refusing the upload.
func normalizeBuyer(in *CompleteInput) error {
	in.BuyerPIN = strings.ToUpper(strings.TrimSpace(in.BuyerPIN))
	in.BuyerName = strings.TrimSpace(in.BuyerName)
	if r := []rune(in.BuyerName); len(r) > 60 {
		in.BuyerName = string(r[:60])
	}
	if in.BuyerPIN != "" && !ValidKRAPIN(in.BuyerPIN) {
		if in.Offline {
			in.BuyerPIN = ""
			return nil
		}
		return httpx.ErrValidation.WithDetails(map[string]any{
			"buyer_pin": "a KRA PIN is A or P, 9 digits and a letter (e.g. P051234567X)",
		})
	}
	return nil
}

// Package taxcalc is the VAT arithmetic shared by the sales pipeline, receipts
// and eTIMS. Kenyan shelf prices include VAT, so tax is always extracted from
// a VAT-inclusive amount. Every amount is rounded half-up to the cent per
// line, and totals are sums of rounded lines — the rule KRA eTIMS checks
// (line taxable + header totals must tie exactly).
package taxcalc

import (
	"fmt"
	"sort"

	"github.com/shopspring/decimal"
)

// KRA eTIMS tax type codes.
const (
	CodeExempt   = "A" // exempt, 0%
	CodeStandard = "B" // standard VAT (16%)
	CodeZero     = "C" // zero-rated, 0%
	CodeNonVAT   = "D" // non-VAT supplies
	CodeReduced  = "E" // reduced rate (8%)
)

// Codes lists the tax types in KRA order.
var Codes = []string{CodeExempt, CodeStandard, CodeZero, CodeNonVAT, CodeReduced}

// Labels are the receipt/back-office names of the tax types.
var Labels = map[string]string{
	CodeExempt: "Exempt", CodeStandard: "Standard VAT", CodeZero: "Zero-rated",
	CodeNonVAT: "Non-VAT", CodeReduced: "Reduced VAT",
}

// ShortLabel is the receipt label KRA's own receipts use ("A-EX", "B-16%").
func ShortLabel(code string, rate decimal.Decimal) string {
	switch code {
	case CodeExempt:
		return "A-EX"
	case CodeNonVAT:
		return "D-NV"
	}
	return code + "-" + rate.String() + "%"
}

// DefaultRates are the statutory rates the database is seeded with. The live
// rates are effective-dated (tax_rates); these are only a fallback.
var DefaultRates = map[string]decimal.Decimal{
	CodeExempt: decimal.Zero, CodeStandard: decimal.NewFromInt(16), CodeZero: decimal.Zero,
	CodeNonVAT: decimal.Zero, CodeReduced: decimal.NewFromInt(8),
}

// Valid reports whether code is a KRA tax type.
func Valid(code string) bool {
	_, ok := Labels[code]
	return ok
}

// Charges reports whether a tax type carries VAT at all (A, C and D never do;
// B and E do when their rate is above zero).
func Charges(code string) bool { return code == CodeStandard || code == CodeReduced }

// CodeForRate maps a legacy product VAT rate to a tax type: no rate means a
// non-VAT supply, 0% is treated as zero-rated (an exempt item must be
// classified explicitly), 8% is the reduced rate, anything else standard.
func CodeForRate(rate *decimal.Decimal) string {
	switch {
	case rate == nil:
		return CodeNonVAT
	case rate.IsZero():
		return CodeZero
	case rate.Equal(decimal.NewFromInt(8)):
		return CodeReduced
	default:
		return CodeStandard
	}
}

// Round rounds half-up to the cent (amounts here are never negative; credit
// notes carry positive amounts with a credit-note receipt type).
func Round(d decimal.Decimal) decimal.Decimal { return d.Round(2) }

// InclusiveTax is the VAT contained in a VAT-inclusive amount at rate percent:
// amount × rate / (100 + rate), rounded to the cent.
func InclusiveTax(amount, rate decimal.Decimal) decimal.Decimal {
	if rate.Sign() <= 0 || amount.IsZero() {
		return decimal.Zero
	}
	return Round(amount.Mul(rate).Div(decimal.NewFromInt(100).Add(rate)))
}

// Line is one priced line for a breakdown.
type Line struct {
	Code   string
	Rate   decimal.Decimal // percent
	Amount decimal.Decimal // VAT-inclusive line total (after discounts), 2dp
	Tax    decimal.Decimal // VAT inside Amount, 2dp
}

// NewLine prices a VAT-inclusive amount under a tax type and rate.
func NewLine(code string, rate, amount decimal.Decimal) Line {
	amount = Round(amount)
	l := Line{Code: code, Rate: rate, Amount: amount}
	if Charges(code) {
		l.Tax = InclusiveTax(amount, rate)
	}
	return l
}

// Bucket is the total of one tax type.
type Bucket struct {
	Code    string
	Rate    decimal.Decimal
	Taxable decimal.Decimal // VAT-inclusive amount (what eTIMS calls taxblAmt)
	Tax     decimal.Decimal
}

// Net is the amount excluding VAT.
func (b Bucket) Net() decimal.Decimal { return b.Taxable.Sub(b.Tax) }

// Summary is a sale's tax breakdown.
type Summary struct {
	Buckets  map[string]Bucket // every code A–E, zero when unused
	Taxable  decimal.Decimal
	Tax      decimal.Decimal
	LineSize int
}

// Summarize sums lines per tax type. rates supplies the rate printed for an
// unused type (KRA headers carry all five).
func Summarize(lines []Line, rates map[string]decimal.Decimal) (Summary, error) {
	s := Summary{Buckets: map[string]Bucket{}, LineSize: len(lines)}
	for _, c := range Codes {
		r, ok := rates[c]
		if !ok {
			r = DefaultRates[c]
		}
		s.Buckets[c] = Bucket{Code: c, Rate: r}
	}
	for i, l := range lines {
		b, ok := s.Buckets[l.Code]
		if !ok {
			return Summary{}, fmt.Errorf("line %d: unknown tax type %q", i+1, l.Code)
		}
		if l.Amount.IsNegative() || l.Tax.IsNegative() {
			return Summary{}, fmt.Errorf("line %d: negative amount", i+1)
		}
		if !b.Rate.Equal(l.Rate) && (b.Taxable.Sign() > 0 || b.Tax.Sign() > 0) {
			return Summary{}, fmt.Errorf("line %d: tax type %s has two rates (%s, %s) in one sale", i+1, l.Code, b.Rate, l.Rate)
		}
		b.Rate = l.Rate
		b.Taxable = b.Taxable.Add(l.Amount)
		b.Tax = b.Tax.Add(l.Tax)
		s.Buckets[l.Code] = b
		s.Taxable = s.Taxable.Add(l.Amount)
		s.Tax = s.Tax.Add(l.Tax)
	}
	return s, nil
}

// Used returns the buckets that carry an amount, in KRA order.
func (s Summary) Used() []Bucket {
	var out []Bucket
	for _, c := range Codes {
		if b := s.Buckets[c]; b.Taxable.Sign() != 0 || b.Tax.Sign() != 0 {
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

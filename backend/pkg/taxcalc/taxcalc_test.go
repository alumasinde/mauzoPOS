package taxcalc

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestInclusiveTax(t *testing.T) {
	cases := []struct{ amount, rate, want string }{
		{"116", "16", "16"},
		{"100", "16", "13.79"},      // 13.7931 → 13.79
		{"100000", "16", "13793.1"}, // KRA sandbox receipt
		{"10.50", "16", "1.45"},     // 1.4483
		{"0.07", "16", "0.01"},      // 0.00966 → 0.01 (half-up)
		{"108", "8", "8"},
		{"500", "0", "0"},
	}
	for _, c := range cases {
		if got := InclusiveTax(d(c.amount), d(c.rate)); !got.Equal(d(c.want)) {
			t.Errorf("InclusiveTax(%s,%s) = %s, want %s", c.amount, c.rate, got, c.want)
		}
	}
}

func TestSummarizeTiesOut(t *testing.T) {
	lines := []Line{
		NewLine(CodeStandard, d("16"), d("100")),
		NewLine(CodeStandard, d("16"), d("100")),
		NewLine(CodeExempt, d("0"), d("50")),
		NewLine(CodeReduced, d("8"), d("54")),
		NewLine(CodeNonVAT, d("0"), d("20")),
	}
	s, err := Summarize(lines, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Totals are sums of rounded lines (13.79 × 2), not the tax of the sum (27.59).
	if !s.Buckets[CodeStandard].Tax.Equal(d("27.58")) {
		t.Fatalf("B tax %s", s.Buckets[CodeStandard].Tax)
	}
	if !s.Taxable.Equal(d("324")) || !s.Tax.Equal(d("31.58")) {
		t.Fatalf("totals %s / %s", s.Taxable, s.Tax)
	}
	if s.Buckets[CodeExempt].Tax.Sign() != 0 || s.Buckets[CodeNonVAT].Tax.Sign() != 0 {
		t.Fatal("A/D charged VAT")
	}
	if len(s.Used()) != 4 || s.Buckets[CodeZero].Rate.Sign() != 0 {
		t.Fatalf("used %v", s.Used())
	}
	// An exempt line never charges VAT even when given a rate.
	if l := NewLine(CodeExempt, d("16"), d("116")); !l.Tax.IsZero() {
		t.Fatal("exempt charged")
	}
}

func TestSummarizeRejects(t *testing.T) {
	if _, err := Summarize([]Line{{Code: "Z", Amount: d("1")}}, nil); err == nil {
		t.Fatal("unknown code accepted")
	}
	two := []Line{NewLine(CodeStandard, d("16"), d("116")), NewLine(CodeStandard, d("14"), d("114"))}
	if _, err := Summarize(two, nil); err == nil {
		t.Fatal("two rates in one bucket accepted")
	}
}

func TestCodeForRate(t *testing.T) {
	sixteen, eight, zero := d("16"), d("8"), d("0")
	for _, c := range []struct {
		r    *decimal.Decimal
		want string
	}{{nil, "D"}, {&zero, "C"}, {&eight, "E"}, {&sixteen, "B"}} {
		if got := CodeForRate(c.r); got != c.want {
			t.Errorf("CodeForRate(%v)=%s want %s", c.r, got, c.want)
		}
	}
}

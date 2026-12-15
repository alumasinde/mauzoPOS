package sales_test

import (
	"errors"
	"strconv"
	"testing"

	"github.com/shopspring/decimal"

	"mauzo/internal/core/security"
	"mauzo/internal/modules/sales"
	"mauzo/pkg/barcode"
)

// scaleLabel builds a valid price-embedded EAN-13: 20 IIIII VVVVV C.
func scaleLabel(item string, cents int) string {
	v := strconv.Itoa(cents)
	for len(v) < 5 {
		v = "0" + v
	}
	body := "20" + item + v
	return body + strconv.Itoa(barcode.CheckDigit(body))
}

// A price printed on the shop's own scale label is accepted without
// pos.price.override; a tampered price or a label for another item is not.
func TestScaleLabelPriceNeedsNoOverride(t *testing.T) {
	f := setup(t)
	if _, err := f.conn.ExecContext(f.ctx,
		`UPDATE products SET sku = '12345' WHERE tenant_id = ? AND public_id = ?`,
		f.tenantID, f.productID); err != nil {
		t.Fatal(err)
	}
	label := scaleLabel("12345", 8750) // KES 87.50

	in := baseInput(f)
	in.Lines = []sales.LineInput{{ProductID: f.productID, Qty: "1",
		PriceOverride: strptr("87.50"), ScaleCode: label}}
	in.Payments = []sales.PaymentInput{{Method: "cash", Amount: "87.50"}}
	d, _, err := f.svc.Complete(f.ctx, in)
	if err != nil {
		t.Fatalf("scale-label price refused: %v", err)
	}
	if !d.Sale.Total.Equal(decimal.RequireFromString("87.50")) {
		t.Fatalf("total %s", d.Sale.Total)
	}

	// The label says 87.50 but the line claims 10.00.
	in2 := baseInput(f)
	in2.Lines = []sales.LineInput{{ProductID: f.productID, Qty: "1",
		PriceOverride: strptr("10.00"), ScaleCode: label}}
	in2.Payments = []sales.PaymentInput{{Method: "cash", Amount: "10.00"}}
	if _, _, err := f.svc.Complete(f.ctx, in2); !errors.Is(err, sales.ErrPriceOverride) {
		t.Fatalf("tampered price: %v", err)
	}

	// A label for an item code that is not this product.
	in3 := baseInput(f)
	in3.IdempotencyKey = security.NewPublicID()
	in3.Lines = []sales.LineInput{{ProductID: f.productID, Qty: "1",
		PriceOverride: strptr("87.50"), ScaleCode: scaleLabel("99999", 8750)}}
	in3.Payments = []sales.PaymentInput{{Method: "cash", Amount: "87.50"}}
	if _, _, err := f.svc.Complete(f.ctx, in3); !errors.Is(err, sales.ErrPriceOverride) {
		t.Fatalf("foreign label: %v", err)
	}
}

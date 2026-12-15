package etims

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Fixed OSCU code values (OSCU specification §4).
const (
	SalesTypeNormal   = "N"  // salesTyCd
	ReceiptSale       = "S"  // rcptTyCd: sale
	ReceiptCreditNote = "R"  // rcptTyCd: credit note
	SaleApproved      = "02" // salesSttsCd
	RefundReasonOther = "06" // rfdRsnCd: refund
	ItemTypeFinished  = "2"  // itemTyCd
	ItemTypeService   = "3"
	DefaultPkgUnit    = "NT"
	DefaultQtyUnit    = "U"
	WeightQtyUnit     = "KG"
	DefaultOrigin     = "KE"
)

// Code list classes downloaded with selectCodeList.
const (
	ClassTaxType     = "04"
	ClassNation      = "05"
	ClassQtyUnit     = "10"
	ClassPkgUnit     = "17"
	ClassPaymentType = "07"
)

// Payment type codes (pmtTyCd).
var paymentTypes = map[string]string{
	"cash": "01", "credit": "02", "bank": "07", "card": "05", "mpesa": "06",
}

// PaymentType maps the sale's tenders to one pmtTyCd: the method that paid
// most of it, "03" (cash/credit) for a sale split between cash and account.
func PaymentType(amounts map[string]decimal.Decimal) string {
	if amounts["cash"].Sign() > 0 && amounts["credit"].Sign() > 0 {
		return "03"
	}
	best, bestAmt := "", decimal.Zero
	for m, a := range amounts {
		if a.GreaterThan(bestAmt) || (a.Equal(bestAmt) && m < best) {
			best, bestAmt = m, a
		}
	}
	if code, ok := paymentTypes[best]; ok {
		return code
	}
	return "07" // other
}

// ItemCode builds a KRA item code: country, item type, packaging unit,
// quantity unit and a 7-digit sequence (e.g. KE2NTU0000012).
func ItemCode(origin, itemType, pkgUnit, qtyUnit string, seq uint64) string {
	return fmt.Sprintf("%s%s%s%s%07d", strings.ToUpper(origin), itemType, strings.ToUpper(pkgUnit),
		strings.ToUpper(qtyUnit), seq)
}

// nairobi is KRA's clock.
var nairobi = func() *time.Location {
	if l, err := time.LoadLocation("Africa/Nairobi"); err == nil {
		return l
	}
	return time.FixedZone("EAT", 3*3600)
}()

// DateTime is yyyyMMddHHmmss in Nairobi time.
func DateTime(t time.Time) string { return t.In(nairobi).Format("20060102150405") }

// Date is yyyyMMdd in Nairobi time.
func Date(t time.Time) string { return t.In(nairobi).Format("20060102") }

// Dashed groups a value in fours ("ABCD-EFGH-…"), as KRA prints signatures.
func Dashed(s string) string {
	s = strings.ReplaceAll(s, "-", "")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// VerifyURL is the KRA receipt verification link printed as the QR code:
// the taxpayer PIN, branch id and receipt signature.
func VerifyURL(environment, tin, bhfID, signature string) string {
	host := "https://etims.kra.go.ke"
	if environment != EnvProduction {
		host = "https://etims-sbx.kra.go.ke"
	}
	return host + "/common/link/etims/receipt/indexEtimsReceiptData?Data=" +
		tin + bhfID + strings.ReplaceAll(signature, "-", "")
}

// Environments.
const (
	EnvSandbox    = "sandbox"
	EnvProduction = "production"
)

// BaseURL is the OSCU endpoint for an environment (override wins: local
// testing against a stand-in server).
func BaseURL(environment, override string) string {
	if override != "" {
		return override
	}
	if environment == EnvProduction {
		return ProductionURL
	}
	return SandboxURL
}

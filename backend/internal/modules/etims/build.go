package etims

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"mauzo/pkg/taxcalc"
)

// num renders money as an exact JSON number with two decimals.
func num(d decimal.Decimal) json.Number { return json.Number(d.StringFixed(2)) }

// qtyNum renders a quantity (up to 3 decimals, no trailing zeros).
func qtyNum(d decimal.Decimal) json.Number { return json.Number(d.Round(3).String()) }

// docLine is one line of a sale or credit note, ready for KRA.
type docLine struct {
	item      Item
	name      string
	barcode   string
	pkgUnit   string
	qtyUnit   string
	qty       decimal.Decimal
	unitPrice decimal.Decimal
	amount    decimal.Decimal // VAT-inclusive amount after discounts
	code      string
	rate      decimal.Decimal
}

// docHead is the header of a sale or credit note.
type docHead struct {
	trdInvcNo   string
	invcNo      uint64
	orgInvcNo   uint64
	receiptType string
	when        time.Time
	saleDay     time.Time
	custTIN     string
	custName    string
	payment     string
	userID      string
	userName    string
	tradeName   string
	address     string
	refund      bool
}

// lineCode is the tax type a sold line was charged under: the snapshot when
// recorded, else the one its VAT rate maps to.
func lineCode(l SaleLine) string {
	if l.TaxCode != nil && taxcalc.Valid(*l.TaxCode) {
		return *l.TaxCode
	}
	return taxcalc.CodeForRate(l.TaxRate)
}

func lineRate(l SaleLine, rates map[string]decimal.Decimal) decimal.Decimal {
	code := lineCode(l)
	if !taxcalc.Charges(code) {
		return decimal.Zero
	}
	if l.TaxRate != nil {
		return *l.TaxRate
	}
	return rates[code]
}

// buildDocument turns a document into the saveTrnsSalesOsdc body. Every
// amount is rounded per line and the header totals are the sums of the
// rounded lines — KRA checks that they tie exactly.
func buildDocument(dev Device, h docHead, lines []docLine, rates map[string]decimal.Decimal) (map[string]any, decimal.Decimal, error) {
	if len(lines) == 0 {
		return nil, decimal.Zero, fmt.Errorf("the document has no lines")
	}
	tax := make([]taxcalc.Line, 0, len(lines))
	items := make([]map[string]any, 0, len(lines))
	for i, l := range lines {
		if l.qty.Sign() <= 0 {
			return nil, decimal.Zero, fmt.Errorf("line %d (%s): quantity must be positive", i+1, l.name)
		}
		amount := taxcalc.Round(l.amount)
		if amount.IsNegative() {
			return nil, decimal.Zero, fmt.Errorf("line %d (%s): negative amount", i+1, l.name)
		}
		prc := taxcalc.Round(l.unitPrice)
		supply := taxcalc.Round(l.qty.Mul(prc))
		if supply.LessThan(amount) {
			supply = amount // rounding can leave the list amount a cent short of the charged one
		}
		disc := supply.Sub(amount)
		dcRt := decimal.Zero
		if supply.Sign() > 0 {
			dcRt = taxcalc.Round(disc.Mul(decimal.NewFromInt(100)).Div(supply))
		}
		tl := taxcalc.NewLine(l.code, l.rate, amount)
		tax = append(tax, tl)
		var bcd any
		if l.barcode != "" {
			bcd = truncate(l.barcode, 20)
		}
		items = append(items, map[string]any{
			"itemSeq": i + 1, "itemClsCd": l.item.ItemClsCd, "itemCd": l.item.ItemCd,
			"itemNm": truncate(l.name, 200), "bcd": bcd,
			"pkgUnitCd": l.pkgUnit, "pkg": qtyNum(l.qty), "qtyUnitCd": l.qtyUnit, "qty": qtyNum(l.qty),
			"prc": num(prc), "splyAmt": num(supply), "dcRt": num(dcRt), "dcAmt": num(disc),
			"isrccCd": nil, "isrccNm": nil, "isrcRt": nil, "isrcAmt": nil,
			"taxTyCd": l.code, "taxblAmt": num(tl.Amount), "taxAmt": num(tl.Tax), "totAmt": num(tl.Amount),
		})
	}
	sum, err := taxcalc.Summarize(tax, rates)
	if err != nil {
		return nil, decimal.Zero, err
	}
	var custTIN, custName any
	if h.custTIN != "" {
		custTIN = h.custTIN
	}
	if h.custName != "" {
		custName = truncate(h.custName, 60)
	}
	user := truncate(firstNonEmpty(h.userID, "mauzo"), 20)
	userName := truncate(firstNonEmpty(h.userName, "Mauzo POS"), 60)
	body := map[string]any{
		"trdInvcNo": truncate(h.trdInvcNo, 50), "invcNo": h.invcNo, "orgInvcNo": h.orgInvcNo,
		"custTin": custTIN, "custNm": custName,
		"salesTyCd": SalesTypeNormal, "rcptTyCd": h.receiptType, "pmtTyCd": h.payment,
		"salesSttsCd": SaleApproved, "cfmDt": DateTime(h.when), "salesDt": Date(h.saleDay),
		"stockRlsDt": DateTime(h.when), "cnclReqDt": nil, "cnclDt": nil, "rfdDt": nil, "rfdRsnCd": nil,
		"totItemCnt": len(items), "totTaxblAmt": num(sum.Taxable), "totTaxAmt": num(sum.Tax),
		"totAmt": num(sum.Taxable), "prchrAcptcYn": "N", "remark": nil,
		"regrId": user, "regrNm": userName, "modrId": user, "modrNm": userName,
		"receipt": map[string]any{
			"custTin": custTIN, "custMblNo": nil, "rptNo": nil, "rcptPbctDt": DateTime(h.when),
			"trdeNm": truncate(firstNonEmpty(dev.TaxpayerName, h.tradeName), 60),
			"adrs":   truncate(h.address, 200), "topMsg": nil, "btmMsg": nil, "prchrAcptcYn": "N",
		},
		"itemList": items,
	}
	if h.refund {
		body["rfdDt"], body["rfdRsnCd"] = DateTime(h.when), RefundReasonOther
	}
	letters := map[string]string{"A": "A", "B": "B", "C": "C", "D": "D", "E": "E"}
	for _, c := range taxcalc.Codes {
		b := sum.Buckets[c]
		body["taxblAmt"+letters[c]] = num(b.Taxable)
		body["taxRt"+letters[c]] = num(b.Rate)
		body["taxAmt"+letters[c]] = num(b.Tax)
	}
	return body, sum.Taxable, nil
}

// itemAttrs are the KRA attributes of a sold product.
type itemAttrs struct {
	class, pkgUnit, qtyUnit, origin, itemType, taxCode, name, barcode string
	price                                                             decimal.Decimal
}

// attrsOf derives a product's KRA attributes, with the defaults KRA's own
// examples use (net packaging, pieces, Kenya, finished product).
func attrsOf(l SaleLine) itemAttrs {
	a := itemAttrs{pkgUnit: DefaultPkgUnit, qtyUnit: DefaultQtyUnit, origin: DefaultOrigin,
		itemType: ItemTypeFinished, name: l.Name, price: l.Price}
	if l.ItemClass != nil {
		a.class = strings.TrimSpace(*l.ItemClass)
	}
	if l.PkgUnit != nil && *l.PkgUnit != "" {
		a.pkgUnit = *l.PkgUnit
	}
	if l.SellBy == "weight" {
		a.qtyUnit = WeightQtyUnit
	}
	if l.QtyUnit != nil && *l.QtyUnit != "" {
		a.qtyUnit = *l.QtyUnit
	}
	if l.Origin != nil && *l.Origin != "" {
		a.origin = *l.Origin
	}
	if l.Kind == "service" {
		a.itemType = ItemTypeService
	}
	a.taxCode = taxcalc.CodeForRate(l.ProductVat)
	if l.ProductTax != nil && taxcalc.Valid(*l.ProductTax) {
		a.taxCode = *l.ProductTax
	}
	if l.Barcode != nil {
		a.barcode = *l.Barcode
	}
	return a
}

// fingerprint identifies what was registered; a change re-registers.
func (a itemAttrs) fingerprint() string {
	h := sha256.Sum256([]byte(strings.Join([]string{a.class, a.pkgUnit, a.qtyUnit, a.origin,
		a.itemType, a.taxCode, a.name}, "|")))
	return hex.EncodeToString(h[:])
}

// itemBody is the saveItem request.
func itemBody(it Item, a itemAttrs) map[string]any {
	var bcd any
	if a.barcode != "" {
		bcd = truncate(a.barcode, 20)
	}
	return map[string]any{
		"itemCd": it.ItemCd, "itemClsCd": a.class, "itemTyCd": a.itemType, "itemNm": truncate(a.name, 200),
		"itemStdNm": nil, "orgnNatCd": a.origin, "pkgUnitCd": a.pkgUnit, "qtyUnitCd": a.qtyUnit,
		"taxTyCd": a.taxCode, "btchNo": nil, "bcd": bcd, "dftPrc": num(a.price),
		"grpPrcL1": nil, "grpPrcL2": nil, "grpPrcL3": nil, "grpPrcL4": nil, "grpPrcL5": nil,
		"addInfo": nil, "sftyQty": nil, "isrcAplcbYn": "N", "useYn": "Y",
		"regrId": "mauzo", "regrNm": "Mauzo POS", "modrId": "mauzo", "modrNm": "Mauzo POS",
	}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

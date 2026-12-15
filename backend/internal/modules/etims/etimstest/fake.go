// Package etimstest is a stand-in KRA OSCU server for tests and local
// development. It enforces what KRA enforces and the integration relies on:
// the device identity on every call, items registered before they are sold,
// invoice numbers in sequence with no gaps (994 for a number already used),
// line and header amounts that tie exactly, and credit notes that point at
// an invoice it holds.
package etimstest

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

// Mode is a one-shot fault injected into the next sales call.
type Mode int

const (
	// None answers normally.
	None Mode = iota
	// DropAfterSave records the invoice, then drops the connection (the
	// answer is lost — the integration must resend the same number).
	DropAfterSave
	// ServerError answers HTTP 500 without recording anything.
	ServerError
	// Reject answers 910 without recording anything.
	Reject
)

// Server is the fake OSCU.
type Server struct {
	*httptest.Server
	mu        sync.Mutex
	TIN       string
	BhfID     string
	Serial    string
	CmcKey    string
	SdcID     string
	Installed bool // a second initialisation answers 902 without the key
	items     map[string]map[string]any
	invoices  map[int64]map[string]any
	last      int64
	rcpt      int64
	next      Mode
	Calls     map[string]int
}

// New starts a fake for one device.
func New(tin, bhfID, serial string) *Server {
	f := &Server{TIN: tin, BhfID: bhfID, Serial: serial, CmcKey: "CMC-" + rnd(24), SdcID: "KRACU0100000042",
		items: map[string]map[string]any{}, invoices: map[int64]map[string]any{}, Calls: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Fail arms a fault for the next sales call.
func (f *Server) Fail(m Mode) {
	f.mu.Lock()
	f.next = m
	f.mu.Unlock()
}

// Invoice returns a recorded invoice (nil when KRA does not hold it).
func (f *Server) Invoice(no int64) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.invoices[no]
}

// Last is the highest invoice number held.
func (f *Server) Last() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

// SetLast pretends another system already used numbers up to n.
func (f *Server) SetLast(n int64) {
	f.mu.Lock()
	f.last = n
	f.mu.Unlock()
}

func rnd(n int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[k.Int64()]
	}
	return string(b)
}

func reply(w http.ResponseWriter, code, msg string, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"resultCd": code, "resultMsg": msg, "resultDt": time.Now().Format("20060102150405"), "data": data,
	})
}

func (f *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	var body map[string]any
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		reply(w, "911", "no request body", nil)
		return
	}
	f.mu.Lock()
	f.Calls[path]++
	f.mu.Unlock()
	if path == "selectInitOsdcInfo" {
		f.init(w, body)
		return
	}
	if r.Header.Get("tin") == "" || r.Header.Get("cmcKey") == "" {
		reply(w, "900", "There is no Header information", nil)
		return
	}
	if r.Header.Get("tin") != f.TIN || r.Header.Get("bhfId") != f.BhfID || r.Header.Get("cmcKey") != f.CmcKey {
		reply(w, "901", "It is not valid device", nil)
		return
	}
	switch path {
	case "selectCodeList":
		reply(w, "000", "It is succeeded", map[string]any{"clsList": []any{
			map[string]any{"cdCls": "10", "cdClsNm": "Quantity Unit", "useYn": "Y", "dtlList": []any{
				map[string]any{"cd": "U", "cdNm": "Pieces/item", "srtOrd": 1, "useYn": "Y"},
				map[string]any{"cd": "KG", "cdNm": "Kilo-Gramme", "srtOrd": 2, "useYn": "Y"},
			}},
			map[string]any{"cdCls": "17", "cdClsNm": "Packing Unit", "useYn": "Y", "dtlList": []any{
				map[string]any{"cd": "NT", "cdNm": "Net", "srtOrd": 1, "useYn": "Y"},
				map[string]any{"cd": "BG", "cdNm": "Bag", "srtOrd": 2, "useYn": "Y"},
			}},
		}})
	case "selectItemClsList":
		reply(w, "000", "It is succeeded", map[string]any{"itemClsList": []any{
			map[string]any{"itemClsCd": "5020230100", "itemClsNm": "Bread", "itemClsLvl": 4, "taxTyCd": "A", "useYn": "Y"},
			map[string]any{"itemClsCd": "5020110300", "itemClsNm": "Soft drinks", "itemClsLvl": 4, "taxTyCd": "B", "useYn": "Y"},
		}})
	case "saveItem":
		f.saveItem(w, body)
	case "saveTrnsSalesOsdc":
		f.save(w, body)
	default:
		reply(w, "912", "unknown function", nil)
	}
}

func (f *Server) init(w http.ResponseWriter, body map[string]any) {
	if body["tin"] != f.TIN || body["bhfId"] != f.BhfID || body["dvcSrlNo"] != f.Serial {
		reply(w, "901", "It is not valid device", nil)
		return
	}
	f.mu.Lock()
	installed := f.Installed
	f.Installed = true
	f.mu.Unlock()
	if installed {
		reply(w, "902", "This device is installed", nil)
		return
	}
	reply(w, "000", "It is succeeded", map[string]any{"info": map[string]any{
		"tin": f.TIN, "taxprNm": "TEST TRADERS LTD", "bhfId": f.BhfID, "bhfNm": "Headquarter",
		"dvcId": "00001", "sdcId": f.SdcID, "mrcNo": "WIS00000042", "cmcKey": f.CmcKey,
	}})
}

func (f *Server) saveItem(w http.ResponseWriter, body map[string]any) {
	for _, k := range []string{"itemCd", "itemClsCd", "itemTyCd", "itemNm", "orgnNatCd", "pkgUnitCd",
		"qtyUnitCd", "taxTyCd", "dftPrc", "isrcAplcbYn", "useYn"} {
		if v, ok := body[k]; !ok || v == nil || v == "" {
			reply(w, "910", "Request parameter error: "+k, nil)
			return
		}
	}
	f.mu.Lock()
	f.items[body["itemCd"].(string)] = body
	f.mu.Unlock()
	reply(w, "000", "It is succeeded", nil)
}

func dec(v any) decimal.Decimal {
	switch x := v.(type) {
	case json.Number:
		d, _ := decimal.NewFromString(x.String())
		return d
	case string:
		d, _ := decimal.NewFromString(x)
		return d
	}
	return decimal.Zero
}

// check reproduces KRA's arithmetic: each line ties (supply − discount =
// taxable = total; tax extracted at the line's rate) and the header totals
// are exactly the line sums.
func check(body map[string]any) string {
	items, _ := body["itemList"].([]any)
	if len(items) == 0 {
		return "no items"
	}
	if n, _ := body["totItemCnt"].(json.Number).Int64(); int(n) != len(items) {
		return "totItemCnt mismatch"
	}
	rates := map[string]decimal.Decimal{}
	for _, c := range []string{"A", "B", "C", "D", "E"} {
		rates[c] = dec(body["taxRt"+c])
	}
	taxbl, tax := map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	var totTaxbl, totTax decimal.Decimal
	for i, it := range items {
		l := it.(map[string]any)
		code, _ := l["taxTyCd"].(string)
		qty, prc := dec(l["qty"]), dec(l["prc"])
		sply, dc, tb, ta, ta2 := dec(l["splyAmt"]), dec(l["dcAmt"]), dec(l["taxblAmt"]), dec(l["taxAmt"]), dec(l["totAmt"])
		if !sply.Equal(qty.Mul(prc).Round(2)) && !sply.Equal(tb) {
			return fmt.Sprintf("line %d: splyAmt %s != qty × prc", i+1, sply)
		}
		if !sply.Sub(dc).Equal(tb) {
			return fmt.Sprintf("line %d: splyAmt − dcAmt != taxblAmt", i+1)
		}
		if !ta2.Equal(tb) {
			return fmt.Sprintf("line %d: totAmt != taxblAmt", i+1)
		}
		want := decimal.Zero
		if (code == "B" || code == "E") && rates[code].Sign() > 0 {
			want = tb.Mul(rates[code]).Div(decimal.NewFromInt(100).Add(rates[code])).Round(2)
		}
		if !ta.Equal(want) {
			return fmt.Sprintf("line %d: taxAmt %s, expected %s", i+1, ta, want)
		}
		taxbl[code] = taxbl[code].Add(tb)
		tax[code] = tax[code].Add(ta)
		totTaxbl, totTax = totTaxbl.Add(tb), totTax.Add(ta)
	}
	for _, c := range []string{"A", "B", "C", "D", "E"} {
		if !dec(body["taxblAmt"+c]).Equal(taxbl[c]) || !dec(body["taxAmt"+c]).Equal(tax[c]) {
			return "tax bucket " + c + " does not equal the sum of its lines"
		}
	}
	if !dec(body["totTaxblAmt"]).Equal(totTaxbl) || !dec(body["totTaxAmt"]).Equal(totTax) ||
		!dec(body["totAmt"]).Equal(totTaxbl) {
		return "header totals do not equal the line sums"
	}
	return ""
}

func (f *Server) save(w http.ResponseWriter, body map[string]any) {
	f.mu.Lock()
	mode := f.next
	f.next = None
	f.mu.Unlock()
	switch mode {
	case ServerError:
		w.WriteHeader(http.StatusInternalServerError)
		return
	case Reject:
		reply(w, "910", "Request parameter error", nil)
		return
	}
	no, err := body["invcNo"].(json.Number).Int64()
	if err != nil {
		reply(w, "910", "invcNo", nil)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, held := f.invoices[no]; held || no <= f.last {
		reply(w, "994", "duplicate data", nil)
		return
	}
	if no != f.last+1 {
		reply(w, "910", fmt.Sprintf("invoice number gap: expected %d, got %d", f.last+1, no), nil)
		return
	}
	for _, it := range body["itemList"].([]any) {
		code, _ := it.(map[string]any)["itemCd"].(string)
		if _, ok := f.items[code]; !ok {
			reply(w, "910", "item "+code+" is not registered", nil)
			return
		}
	}
	if msg := check(body); msg != "" {
		reply(w, "910", msg, nil)
		return
	}
	if body["rcptTyCd"] == "R" {
		org, _ := body["orgInvcNo"].(json.Number).Int64()
		if _, ok := f.invoices[org]; !ok || org == 0 {
			reply(w, "910", "original invoice not found", nil)
			return
		}
	}
	f.invoices[no], f.last = body, no
	f.rcpt++
	data := map[string]any{"curRcptNo": f.rcpt, "totRcptNo": f.rcpt, "intrlData": rnd(26),
		"rcptSign": rnd(16), "sdcDateTime": time.Now().Format("20060102150405")}
	if mode == DropAfterSave {
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close() // KRA recorded it; the answer never arrives
				return
			}
		}
	}
	reply(w, "000", "It is succeeded", data)
}

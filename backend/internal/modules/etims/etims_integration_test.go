package etims_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/security"
	"mauzo/internal/modules/etims"
	"mauzo/internal/modules/etims/etimstest"
	"mauzo/internal/modules/tax"
	"mauzo/internal/testutil"
	"mauzo/pkg/taxcalc"
)

const pin = "P051234567X"

type fixture struct {
	t        *testing.T
	ctx      context.Context
	conn     *sqlx.DB
	svc      *etims.Service
	kra      *etimstest.Server
	tenantID uint64
	branchID uint64
	branch   string
	userID   uint64
	products map[string]uint64
	receipt  uint64
}

func setup(t *testing.T) *fixture {
	t.Helper()
	conn := testutil.DB(t)
	testutil.Truncate(t, conn, "etims_invoices", "etims_items", "etims_devices", "sale_return_items",
		"sale_returns", "sale_payments", "sale_items", "sales", "product_barcodes", "products",
		"users", "roles", "branches", "tenants")
	ctx := context.Background()
	f := &fixture{t: t, ctx: ctx, conn: conn, products: map[string]uint64{}}
	exec := func(q string, args ...any) uint64 {
		t.Helper()
		res, err := conn.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return uint64(id)
	}
	f.tenantID = exec(`INSERT INTO tenants (public_id, name, slug, status, business_type, kra_pin)
		VALUES (?, 'Test Traders', 'testtraders', 'active', 'retail', ?)`, security.NewPublicID(), pin)
	f.branch = security.NewPublicID()
	f.branchID = exec(`INSERT INTO branches (tenant_id, public_id, code, name, is_main) VALUES (?, ?, 'MAIN', 'Main', 1)`,
		f.tenantID, f.branch)
	roleID := exec(`INSERT INTO roles (tenant_id, public_id, code, name) VALUES (?, ?, 'cashier', 'Cashier')`,
		f.tenantID, security.NewPublicID())
	f.userID = exec(`INSERT INTO users (tenant_id, public_id, name, username, role_id, all_branches, status)
		VALUES (?, ?, 'Wanjiru', 'wanjiru', ?, 1, 'active')`, f.tenantID, security.NewPublicID(), roleID)
	for _, p := range []struct {
		sku, name, price, code, class string
	}{
		{"SODA", "Soda 500ml", "60.00", "B", "5020110300"},
		{"BREAD", "Bread 400g", "65.00", "A", "5020230100"},
		{"FUEL", "Paraffin 1L", "150.00", "E", "5020110300"},
		{"BAG", "Carrier bag", "10.00", "D", "5020110300"},
		{"NOCLASS", "Mystery item", "20.00", "B", ""},
	} {
		var cls any
		if p.class != "" {
			cls = p.class
		}
		f.products[p.sku] = exec(`INSERT INTO products (tenant_id, public_id, sku, name, price, vat_rate, tax_code,
			etims_item_class, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active')`, f.tenantID, security.NewPublicID(),
			p.sku, p.name, p.price, taxcalc.DefaultRates[p.code], p.code, cls)
	}
	f.kra = etimstest.New(pin, "00", "SN-TEST-001")
	t.Cleanup(f.kra.Close)
	svc, err := etims.NewService(conn, etims.NewRepo(conn), "test-encryption-key-0123456789abcdef", f.kra.URL,
		tax.NewService(conn), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

// activate configures, initialises and enables the branch device.
func (f *fixture) activate() {
	f.t.Helper()
	if _, err := f.svc.Configure(f.ctx, f.tenantID, f.branch, etims.ConfigInput{
		Environment: "sandbox", TIN: strings.ToLower(pin), BhfID: "00", DeviceSerial: "SN-TEST-001"}); err != nil {
		f.t.Fatal(err)
	}
	d, err := f.svc.Initialize(f.ctx, f.tenantID, f.branch)
	if err != nil {
		f.t.Fatal(err)
	}
	if d.Status != etims.DeviceActive || d.CUID != f.kra.SdcID {
		f.t.Fatalf("device %+v", d)
	}
	if _, _, err := f.svc.SyncCodes(f.ctx, f.tenantID, f.branch); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.SetEnabled(f.ctx, f.tenantID, f.branch, true); err != nil {
		f.t.Fatal(err)
	}
}

type line struct {
	sku      string
	qty      string
	discount string
}

// sale records a completed sale the way the sales pipeline stores it.
func (f *fixture) sale(lines ...line) uint64 {
	f.t.Helper()
	f.receipt++
	var total, taxSum decimal.Decimal
	type row struct {
		pid                       uint64
		name, code                string
		qty, unit, disc, tot, tax decimal.Decimal
		rate                      *decimal.Decimal
	}
	var rows []row
	for _, l := range lines {
		var p struct {
			Name  string           `db:"name"`
			Price decimal.Decimal  `db:"price"`
			Code  string           `db:"tax_code"`
			Rate  *decimal.Decimal `db:"vat_rate"`
		}
		if err := f.conn.GetContext(f.ctx, &p, `SELECT name, price, tax_code, vat_rate FROM products WHERE id = ?`,
			f.products[l.sku]); err != nil {
			f.t.Fatal(err)
		}
		qty := decimal.RequireFromString(l.qty)
		disc := decimal.Zero
		if l.discount != "" {
			disc = decimal.RequireFromString(l.discount)
		}
		tot := qty.Mul(p.Price).Sub(disc).Round(2)
		r := row{pid: f.products[l.sku], name: p.Name, code: p.Code, qty: qty, unit: p.Price, disc: disc, tot: tot}
		if p.Code != "D" {
			rate := taxcalc.DefaultRates[p.Code]
			r.rate = &rate
		}
		if taxcalc.Charges(p.Code) {
			r.tax = taxcalc.InclusiveTax(tot, *r.rate)
		}
		total, taxSum = total.Add(tot), taxSum.Add(r.tax)
		rows = append(rows, r)
	}
	res, err := f.conn.ExecContext(f.ctx, `INSERT INTO sales (tenant_id, branch_id, cashier_id, public_id, receipt_no,
		status, subtotal, tax, total, paid, sold_at) VALUES (?, ?, ?, ?, ?, 'completed', ?, ?, ?, ?, ?)`,
		f.tenantID, f.branchID, f.userID, security.NewPublicID(), f.receipt, total, taxSum, total, total, time.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	for i, r := range rows {
		if _, err := f.conn.ExecContext(f.ctx, `INSERT INTO sale_items (tenant_id, sale_id, line_no, product_id, name,
			qty, unit_price, discount, tax_rate, tax_code, tax, total) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			f.tenantID, id, i+1, r.pid, r.name, r.qty, r.unit, r.disc, r.rate, r.code, r.tax, r.tot); err != nil {
			f.t.Fatal(err)
		}
	}
	if _, err := f.conn.ExecContext(f.ctx, `INSERT INTO sale_payments (tenant_id, sale_id, method, amount)
		VALUES (?, ?, 'mpesa', ?)`, f.tenantID, id, total); err != nil {
		f.t.Fatal(err)
	}
	return uint64(id)
}

func (f *fixture) invoice(kind string, id uint64) map[string]any {
	f.t.Helper()
	var row struct {
		Status string  `db:"status"`
		No     *uint64 `db:"invc_no"`
		Org    *uint64 `db:"org_invc_no"`
		Err    string  `db:"last_error"`
		Sign   string  `db:"rcpt_sign"`
	}
	if err := f.conn.GetContext(f.ctx, &row, `SELECT status, invc_no, org_invc_no, last_error, rcpt_sign
		FROM etims_invoices WHERE tenant_id = ? AND source_type = ? AND source_id = ?`, f.tenantID, kind, id); err != nil {
		f.t.Fatalf("invoice %s %d: %v", kind, id, err)
	}
	out := map[string]any{"status": row.Status, "error": row.Err, "sign": row.Sign}
	if row.No != nil {
		out["no"] = *row.No
	}
	if row.Org != nil {
		out["org"] = *row.Org
	}
	return out
}

func (f *fixture) sweep() {
	f.t.Helper()
	if err := f.svc.Sweep(f.ctx); err != nil {
		f.t.Fatal(err)
	}
}

// makeDue lets retries go now instead of after their backoff.
func (f *fixture) makeDue() {
	f.t.Helper()
	if _, err := f.conn.ExecContext(f.ctx, `UPDATE etims_invoices SET next_attempt_at = NOW(3) - INTERVAL 1 SECOND`); err != nil {
		f.t.Fatal(err)
	}
}

func TestDeviceSetupKeepsKeySecret(t *testing.T) {
	f := setup(t)
	f.activate()
	var key []byte
	if err := f.conn.GetContext(f.ctx, &key, `SELECT cmc_key FROM etims_devices`); err != nil {
		t.Fatal(err)
	}
	if len(key) == 0 || strings.Contains(string(key), f.kra.CmcKey) {
		t.Fatal("communication key stored in clear")
	}
	// A second initialisation (KRA: 902, no key) is explained, not a crash.
	if _, err := f.svc.Initialize(f.ctx, f.tenantID, f.branch); err == nil ||
		!strings.Contains(err.Error(), "already initialised") {
		t.Fatalf("re-init: %v", err)
	}
	// Bad identity is refused before KRA is called.
	if _, err := f.svc.Configure(f.ctx, f.tenantID, f.branch, etims.ConfigInput{
		Environment: "live", TIN: "123", BhfID: "0", DeviceSerial: ""}); err == nil {
		t.Fatal("bad config accepted")
	}
}

func TestSaleSignedAtCheckoutWithMixedTaxTypes(t *testing.T) {
	f := setup(t)
	f.activate()
	id := f.sale(line{"SODA", "3", "10.00"}, line{"BREAD", "1", ""}, line{"FUEL", "2", ""}, line{"BAG", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, id, 5*time.Second)
	inv := f.invoice("sale", id)
	if inv["status"] != etims.StatusSigned || inv["no"] != uint64(1) {
		t.Fatalf("invoice %+v", inv)
	}
	held := f.kra.Invoice(1)
	if held == nil || held["pmtTyCd"] != "06" || held["rcptTyCd"] != "S" {
		t.Fatalf("KRA holds %v", held)
	}
	if b := held["taxblAmtB"].(json.Number).String(); b != "170.00" {
		t.Fatalf("taxblAmtB %s", b)
	}
	fiscal, err := f.svc.Fiscal(f.ctx, f.tenantID, f.branchID, id)
	if err != nil || fiscal == nil || fiscal.Pending {
		t.Fatalf("fiscal %+v %v", fiscal, err)
	}
	if fiscal.InvoiceNo != f.kra.SdcID+"/1" || !strings.Contains(fiscal.QRURL, "indexEtimsReceiptData?Data="+pin+"00") ||
		strings.Count(fiscal.Signature, "-") != 3 {
		t.Fatalf("fiscal %+v", fiscal)
	}
}

func TestUnclassifiedItemRejectedThenRetriedWithoutGap(t *testing.T) {
	f := setup(t)
	f.activate()
	bad := f.sale(line{"NOCLASS", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, bad, 3*time.Second)
	inv := f.invoice("sale", bad)
	if inv["status"] != etims.StatusRejected || !strings.Contains(inv["error"].(string), "Mystery item") || inv["no"] != nil {
		t.Fatalf("unclassified: %+v", inv)
	}
	good := f.sale(line{"SODA", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, good, 3*time.Second)
	if inv := f.invoice("sale", good); inv["no"] != uint64(1) {
		t.Fatalf("number gap after a refused invoice: %+v", inv)
	}
	// Owner classifies the product and resends.
	if _, err := f.conn.ExecContext(f.ctx, `UPDATE products SET etims_item_class = '5020110300' WHERE sku = 'NOCLASS'`); err != nil {
		t.Fatal(err)
	}
	var invID uint64
	_ = f.conn.GetContext(f.ctx, &invID, `SELECT id FROM etims_invoices WHERE source_id = ? AND source_type = 'sale'`, bad)
	if err := f.svc.Retry(f.ctx, f.tenantID, invID); err != nil {
		t.Fatal(err)
	}
	f.sweep()
	if inv := f.invoice("sale", bad); inv["status"] != etims.StatusSigned || inv["no"] != uint64(2) {
		t.Fatalf("after retry: %+v", inv)
	}
}

func TestLostAnswerIsResentWithSameNumber(t *testing.T) {
	f := setup(t)
	f.activate()
	first := f.sale(line{"SODA", "1", ""})
	f.kra.Fail(etimstest.DropAfterSave)
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, first, 3*time.Second)
	if inv := f.invoice("sale", first); inv["status"] != etims.StatusPending || inv["no"] != uint64(1) {
		t.Fatalf("after lost answer: %+v", inv)
	}
	// A later sale must not take number 2 while number 1 is unsettled.
	second := f.sale(line{"BREAD", "2", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, second, 2*time.Second)
	if inv := f.invoice("sale", second); inv["no"] != nil {
		t.Fatalf("second numbered past an unsettled invoice: %+v", inv)
	}
	f.makeDue()
	f.sweep()
	// KRA already held 1 (994): flagged for review, the sequence continues at 2.
	if inv := f.invoice("sale", first); inv["status"] != etims.StatusReview || inv["no"] != uint64(1) {
		t.Fatalf("first: %+v", inv)
	}
	if inv := f.invoice("sale", second); inv["status"] != etims.StatusSigned || inv["no"] != uint64(2) {
		t.Fatalf("second: %+v", inv)
	}
	if f.kra.Last() != 2 {
		t.Fatalf("KRA last %d", f.kra.Last())
	}
}

func TestOutageQueuesInOrder(t *testing.T) {
	f := setup(t)
	f.activate()
	a := f.sale(line{"SODA", "1", ""})
	f.kra.Fail(etimstest.ServerError)
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, a, 2*time.Second)
	if inv := f.invoice("sale", a); inv["status"] != etims.StatusPending {
		t.Fatalf("a: %+v", inv)
	}
	b := f.sale(line{"BREAD", "1", ""})
	f.sweep() // enqueues b; a still in backoff and holds number 1
	f.makeDue()
	f.sweep()
	ia, ib := f.invoice("sale", a), f.invoice("sale", b)
	if ia["status"] != etims.StatusSigned || ib["status"] != etims.StatusSigned || ia["no"] != uint64(1) || ib["no"] != uint64(2) {
		t.Fatalf("a %+v b %+v", ia, ib)
	}
	// Fiscal data for a pending sale says so.
	c := f.sale(line{"BREAD", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, c, 0)
	if fi, _ := f.svc.Fiscal(f.ctx, f.tenantID, f.branchID, c); fi == nil || !fi.Pending {
		t.Fatalf("pending fiscal %+v", fi)
	}
}

func TestCounterBehindKRAAdvances(t *testing.T) {
	f := setup(t)
	f.activate()
	f.kra.SetLast(5) // another system used 1–5 on this device
	id := f.sale(line{"SODA", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, id, 5*time.Second)
	if inv := f.invoice("sale", id); inv["status"] != etims.StatusSigned || inv["no"] != uint64(6) {
		t.Fatalf("%+v", inv)
	}
}

func TestRejectedNumberIsReused(t *testing.T) {
	f := setup(t)
	f.activate()
	a := f.sale(line{"SODA", "1", ""})
	f.kra.Fail(etimstest.Reject)
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, a, 3*time.Second)
	if inv := f.invoice("sale", a); inv["status"] != etims.StatusRejected || inv["no"] != nil {
		t.Fatalf("a %+v", inv)
	}
	b := f.sale(line{"SODA", "2", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, b, 3*time.Second)
	if inv := f.invoice("sale", b); inv["no"] != uint64(1) {
		t.Fatalf("b %+v", inv)
	}
}

func TestRefundsAndVoidsBecomeCreditNotes(t *testing.T) {
	f := setup(t)
	f.activate()
	sold := f.sale(line{"SODA", "3", ""}, line{"BREAD", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, sold, 3*time.Second)
	// Refund one soda.
	res, err := f.conn.ExecContext(f.ctx, `INSERT INTO sale_returns (tenant_id, sale_id, public_id, return_no,
		refund_amount, created_by) VALUES (?, ?, ?, 1, 60, ?)`, f.tenantID, sold, security.NewPublicID(), f.userID)
	if err != nil {
		t.Fatal(err)
	}
	rid, _ := res.LastInsertId()
	var itemID uint64
	_ = f.conn.GetContext(f.ctx, &itemID, `SELECT id FROM sale_items WHERE sale_id = ? AND line_no = 1`, sold)
	if _, err := f.conn.ExecContext(f.ctx, `INSERT INTO sale_return_items (tenant_id, return_id, sale_item_id, qty, amount)
		VALUES (?, ?, ?, 1, 60)`, f.tenantID, rid, itemID); err != nil {
		t.Fatal(err)
	}
	// Void a signed sale, and a sale nobody sent yet.
	signedThenVoided := f.sale(line{"FUEL", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, signedThenVoided, 3*time.Second)
	if _, err := f.conn.ExecContext(f.ctx, `UPDATE sales SET status = 'voided', voided_at = NOW(3) WHERE id = ?`,
		signedThenVoided); err != nil {
		t.Fatal(err)
	}
	unsent := f.sale(line{"BAG", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, unsent, 0) // queued only
	if _, err := f.conn.ExecContext(f.ctx, `UPDATE sales SET status = 'voided', voided_at = NOW(3) WHERE id = ?`, unsent); err != nil {
		t.Fatal(err)
	}
	f.sweep()
	cn := f.invoice("return", uint64(rid))
	if cn["status"] != etims.StatusSigned || cn["org"] != uint64(1) {
		t.Fatalf("refund credit note %+v", cn)
	}
	held := f.kra.Invoice(int64(cn["no"].(uint64)))
	if held["rcptTyCd"] != "R" || held["totAmt"].(json.Number).String() != "60.00" || held["rfdRsnCd"] != "06" {
		t.Fatalf("credit note at KRA %v", held)
	}
	void := f.invoice("void", signedThenVoided)
	if void["status"] != etims.StatusSigned || void["org"] != f.invoice("sale", signedThenVoided)["no"] {
		t.Fatalf("void credit note %+v", void)
	}
	if inv := f.invoice("sale", unsent); inv["status"] != etims.StatusCancelled {
		t.Fatalf("unsent void %+v", inv)
	}
	// Sweeping again changes nothing (idempotent).
	before := f.kra.Last()
	f.sweep()
	if f.kra.Last() != before {
		t.Fatal("second sweep sent documents again")
	}
}

func TestIdentityLockedOnceUsed(t *testing.T) {
	f := setup(t)
	f.activate()
	id := f.sale(line{"SODA", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, id, 3*time.Second)
	if _, err := f.svc.Configure(f.ctx, f.tenantID, f.branch, etims.ConfigInput{
		Environment: "production", TIN: pin, BhfID: "00", DeviceSerial: "SN-TEST-001"}); err == nil {
		t.Fatal("device identity changed after invoices were sent")
	}
	r, err := f.svc.Readiness(f.ctx, f.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Checks {
		if c.Key == "item_classes" && (c.OK || c.Count != 1) {
			t.Fatalf("readiness %+v", c)
		}
	}
}

func TestDeviceErrorRecoversByItself(t *testing.T) {
	f := setup(t)
	f.activate()
	key := f.kra.CmcKey
	f.kra.CmcKey = "rotated-at-kra" // KRA refuses the device (901)
	a := f.sale(line{"SODA", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, a, 2*time.Second)
	var status string
	if err := f.conn.GetContext(f.ctx, &status, `SELECT status FROM etims_devices WHERE tenant_id = ?`, f.tenantID); err != nil {
		t.Fatal(err)
	}
	if status != etims.DeviceError {
		t.Fatalf("device status %q", status)
	}
	if inv := f.invoice("sale", a); inv["status"] != etims.StatusPending || inv["no"] != nil {
		t.Fatalf("a while device refused: %+v", inv)
	}
	b := f.sale(line{"BREAD", "1", ""})
	f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, b, 0) // still queued while in error
	f.kra.CmcKey = key
	f.makeDue()
	f.sweep()
	ia, ib := f.invoice("sale", a), f.invoice("sale", b)
	if ia["status"] != etims.StatusSigned || ib["status"] != etims.StatusSigned || ia["no"] != uint64(1) || ib["no"] != uint64(2) {
		t.Fatalf("after recovery a %+v b %+v", ia, ib)
	}
	if err := f.conn.GetContext(f.ctx, &status, `SELECT status FROM etims_devices WHERE tenant_id = ?`, f.tenantID); err != nil {
		t.Fatal(err)
	}
	if status != etims.DeviceActive {
		t.Fatalf("device not recovered: %q", status)
	}
}

// Tills and the worker racing on one device never skip or reuse a number.
func TestConcurrentSubmissionsAreGapFree(t *testing.T) {
	f := setup(t)
	f.activate()
	const n = 16
	ids := make([]uint64, n)
	for i := range ids {
		ids[i] = f.sale(line{"SODA", "1", ""}, line{"BREAD", "2", ""})
	}
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func(i int, id uint64) {
			defer wg.Done()
			if i%4 == 0 {
				_ = f.svc.Sweep(f.ctx) // the worker joins in
			}
			f.svc.SubmitSale(f.ctx, f.tenantID, f.branchID, id, 5*time.Second)
		}(i, id)
	}
	wg.Wait()
	f.sweep()
	seen := map[uint64]bool{}
	for _, id := range ids {
		inv := f.invoice("sale", id)
		if inv["status"] != etims.StatusSigned {
			t.Fatalf("sale %d: %+v", id, inv)
		}
		no := inv["no"].(uint64)
		if seen[no] {
			t.Fatalf("number %d used twice", no)
		}
		seen[no] = true
	}
	for i := uint64(1); i <= n; i++ {
		if !seen[i] {
			t.Fatalf("gap at %d (numbers %v)", i, seen)
		}
	}
	if f.kra.Last() != n {
		t.Fatalf("KRA holds %d invoices, want %d", f.kra.Last(), n)
	}
}

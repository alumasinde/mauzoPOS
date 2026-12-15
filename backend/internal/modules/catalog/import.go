package catalog

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"

	"mauzo/internal/core/db"
	"mauzo/internal/core/httpx"
	"mauzo/internal/core/security"
)

// importColumns is the canonical CSV header (order matters).
var importColumns = []string{
	"sku", "name", "kind", "sell_by", "price", "cost", "vat_rate", "deposit",
	"track_stock", "category", "brand", "unit", "barcodes", "components",
	"tax_code", "etims_item_class", "etims_pkg_unit", "etims_qty_unit", "origin_country",
}

// ImportResult is a per-row outcome of a CSV import.
type ImportResult struct {
	Created int        `json:"created"`
	Updated int        `json:"updated"`
	Errors  []RowError `json:"errors"`
}

// ImportCSV upserts products from a CSV stream. Category/brand names are
// auto-created when missing; barcodes is a |-separated list. Existing SKUs are
// updated; rows failing validation are collected and skipped, not fatal.
func (s *Service) ImportCSV(ctx context.Context, tenantID uint64, r io.Reader) (ImportResult, error) {
	rd := csv.NewReader(r)
	rd.TrimLeadingSpace = true
	records, err := rd.ReadAll()
	if err != nil {
		return ImportResult{}, ErrImportRow
	}
	return s.importRecords(ctx, tenantID, records)
}

// ImportXLSX upserts products from the first sheet of an .xlsx workbook. The
// header row must use the same column names as the CSV format.
func (s *Service) ImportXLSX(ctx context.Context, tenantID uint64, r io.Reader) (ImportResult, error) {
	f, err := excelize.OpenReader(r)
	if err != nil {
		return ImportResult{}, ErrImportRow
	}
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	if sheet == "" {
		return ImportResult{}, ErrImportRow
	}
	rows, err := f.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil {
		return ImportResult{}, ErrImportRow
	}
	return s.importRecords(ctx, tenantID, rows)
}

// importRecords upserts rows where records[0] is the header. Row numbering in
// errors is 1-based and matches the source file (header = row 1).
func (s *Service) importRecords(ctx context.Context, tenantID uint64, records [][]string) (ImportResult, error) {
	if len(records) == 0 {
		return ImportResult{}, ErrImportRow
	}
	colIdx := map[string]int{}
	for i, h := range records[0] {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	if _, ok := colIdx["sku"]; !ok {
		return ImportResult{}, ErrImportRow
	}
	if _, ok := colIdx["name"]; !ok {
		return ImportResult{}, ErrImportRow
	}
	res := ImportResult{Errors: []RowError{}}
	// Two passes: composites import last so a component SKU appearing later in
	// the file already exists when the composite resolves it.
	for _, wantComposite := range []bool{false, true} {
		for i, rec := range records[1:] {
			if emptyRow(rec) || rowKind(colIdx, rec) == "composite" != wantComposite {
				continue
			}
			if err := s.importRow(ctx, tenantID, colIdx, rec, &res); err != nil {
				res.Errors = append(res.Errors, RowError{Row: i + 2, Message: rowErrorMessage(err)})
			}
		}
	}
	return res, nil
}

// rowKind returns the row's kind column, lowercased.
func rowKind(col map[string]int, rec []string) string {
	if i, ok := col["kind"]; ok && i < len(rec) {
		return strings.ToLower(strings.TrimSpace(rec[i]))
	}
	return ""
}

// rowErrorMessage flattens a fielded validation error into "field: why" so the
// import report names the column to fix, not just "Some fields are invalid".
func rowErrorMessage(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) && len(he.Details) > 0 {
		parts := make([]string, 0, len(he.Details))
		for k, v := range he.Details {
			parts = append(parts, fmt.Sprintf("%s %v", k, v))
		}
		sort.Strings(parts)
		return strings.Join(parts, "; ")
	}
	return err.Error()
}

func emptyRow(rec []string) bool {
	for _, c := range rec {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func (s *Service) importRow(ctx context.Context, tenantID uint64, col map[string]int, rec []string, res *ImportResult) error {
	get := func(name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	req := ProductRequest{
		SKU:      get("sku"),
		Name:     get("name"),
		Kind:     or(get("kind"), KindStandard),
		SellBy:   or(get("sell_by"), SellByUnit),
		Price:    or(moneyCell(get("price")), "0"),
		Cost:     moneyCell(get("cost")),
		VatRate:  moneyCell(get("vat_rate")),
		Deposit:  moneyCell(get("deposit")),
		UnitCode: unitCode(get("unit")),
	}
	// Tax/eTIMS columns only when the file has them: an older export without
	// them must not wipe classifications.
	opt := func(name string) *string {
		if _, ok := col[name]; !ok {
			return nil
		}
		v := get(name)
		return &v
	}
	req.TaxCode, req.EtimsItemClass = opt("tax_code"), opt("etims_item_class")
	req.EtimsPkgUnit, req.EtimsQtyUnit, req.OriginCountry = opt("etims_pkg_unit"), opt("etims_qty_unit"), opt("origin_country")
	if ts := get("track_stock"); ts != "" {
		v, err := boolCell(ts)
		if err != nil {
			return fmt.Errorf("track_stock must be true/false")
		}
		req.TrackStock = &v
	}
	if cat := get("category"); cat != "" {
		pub, err := s.ensureCategory(ctx, tenantID, cat)
		if err != nil {
			return fmt.Errorf("category %q: %w", cat, err)
		}
		req.CategoryID = &pub
	}
	if brand := get("brand"); brand != "" {
		pub, err := s.ensureBrand(ctx, tenantID, brand)
		if err != nil {
			return fmt.Errorf("brand %q: %w", brand, err)
		}
		req.BrandID = &pub
	}
	for _, code := range strings.Split(get("barcodes"), "|") {
		if code = strings.TrimSpace(code); code != "" {
			req.Barcodes = append(req.Barcodes, BarcodeRequest{Code: code})
		}
	}
	if err := s.importComponents(ctx, tenantID, get("components"), &req); err != nil {
		return err
	}
	existing, err := s.repo.BySKU(ctx, tenantID, req.SKU)
	switch {
	case db.IsNotFound(err):
		if _, err := s.Create(ctx, tenantID, req); err != nil {
			return err
		}
		res.Created++
	case err != nil:
		return err
	default:
		if _, err := s.Update(ctx, tenantID, existing.PublicID, req); err != nil {
			return err
		}
		res.Updated++
	}
	return nil
}

// importComponents parses "SKU:qty|SKU:qty" into the request, resolving each
// SKU to a product public id (missing SKUs fail the row).
func (s *Service) importComponents(ctx context.Context, tenantID uint64, cell string, req *ProductRequest) error {
	for _, part := range strings.Split(cell, "|") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		sku, qty, _ := strings.Cut(part, ":")
		sku, qty = strings.TrimSpace(sku), strings.TrimSpace(qty)
		if sku == "" {
			return fmt.Errorf("components must be SKU:qty pairs (e.g. SODA-350:1)")
		}
		if qty == "" {
			qty = "1"
		}
		comp, err := s.repo.BySKU(ctx, tenantID, sku)
		if db.IsNotFound(err) {
			return fmt.Errorf("component SKU %q not found", sku)
		}
		if err != nil {
			return err
		}
		req.Components = append(req.Components, ComponentRequest{ProductID: comp.PublicID, Qty: qty})
	}
	return nil
}

// ensureCategory returns the public id of a category named name, creating it.
func (s *Service) ensureCategory(ctx context.Context, tenantID uint64, name string) (string, error) {
	cats, err := s.tax.ListCategories(ctx, tenantID)
	if err != nil {
		return "", err
	}
	for _, c := range cats {
		if strings.EqualFold(c.Name, name) {
			return c.PublicID, nil
		}
	}
	c := Category{TenantID: tenantID, Name: name}
	pub := security.NewPublicID()
	c.PublicID = pub
	if err := s.tax.CreateCategory(ctx, &c); err != nil {
		return "", err
	}
	return pub, nil
}

// ensureBrand returns the public id of a brand named name, creating it.
func (s *Service) ensureBrand(ctx context.Context, tenantID uint64, name string) (string, error) {
	b, err := s.tax.BrandByName(ctx, tenantID, name)
	if err == nil {
		return b.PublicID, nil
	}
	if !db.IsNotFound(err) {
		return "", err
	}
	nb := Brand{TenantID: tenantID, PublicID: security.NewPublicID(), Name: name}
	if err := s.tax.CreateBrand(ctx, &nb); err != nil {
		return "", err
	}
	return nb.PublicID, nil
}

// exportRecords renders the catalog as a table: header row + one row per product.
func (s *Service) exportRecords(ctx context.Context, tenantID uint64) ([][]string, error) {
	rows, err := s.repo.ExportRows(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([][]string, 0, len(rows)+1)
	out = append(out, importColumns)
	for _, r := range rows {
		out = append(out, []string{
			r.SKU, r.Name, r.Kind, r.SellBy, r.Price,
			str(r.Cost), str(r.VatRate), str(r.Deposit),
			strconv.FormatBool(r.TrackStock), str(r.Category), str(r.Brand),
			str(r.Unit), str(r.Barcodes), str(r.Components),
			str(r.TaxCode), str(r.EtimsItemClass), str(r.EtimsPkgUnit), str(r.EtimsQtyUnit), str(r.OriginCountry),
		})
	}
	return out, nil
}

// ExportCSV writes the catalog as CSV with the import header — an export can
// be edited and re-imported.
func (s *Service) ExportCSV(ctx context.Context, tenantID uint64, w io.Writer) error {
	records, err := s.exportRecords(ctx, tenantID)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.WriteAll(records); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

// ExportXLSX writes the catalog as an .xlsx workbook with the same columns.
func (s *Service) ExportXLSX(ctx context.Context, tenantID uint64, w io.Writer) error {
	records, err := s.exportRecords(ctx, tenantID)
	if err != nil {
		return err
	}
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	for i, rec := range records {
		for j, cell := range rec {
			ref, err := excelize.CoordinatesToCellName(j+1, i+1)
			if err != nil {
				return err
			}
			if err := f.SetCellStr(sheet, ref, cell); err != nil {
				return err
			}
		}
	}
	return f.Write(w)
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// moneyCell normalizes a spreadsheet-formatted amount: a currency prefix
// ("KES 260.00", "Ksh1,250"), thousands separators, and a trailing % are
// stripped so Excel exports import directly. Anything left that isn't a
// number still fails product validation.
func moneyCell(s string) string {
	s = strings.TrimSpace(s)
	// Drop a leading currency code/symbol — everything up to the first digit,
	// sign or decimal point (KES, Ksh, $, €, £).
	s = strings.TrimLeftFunc(s, func(r rune) bool {
		return !unicode.IsDigit(r) && r != '-' && r != '.'
	})
	s = strings.ReplaceAll(s, ",", "")
	s = strings.TrimSuffix(strings.TrimSpace(s), "%")
	return strings.TrimSpace(s)
}

// unitAliases maps common spreadsheet unit names to catalog unit codes.
// Packaging words all mean "sell one of these" — the count unit.
var unitAliases = map[string]string{
	"piece": "pc", "pieces": "pc", "pcs": "pc", "each": "pc", "ea": "pc",
	"unit": "pc", "pack": "pc", "pkt": "pc", "packet": "pc",
	"bag": "pc", "bar": "pc", "bottle": "pc", "box": "pc", "cake": "pc",
	"can": "pc", "carton": "pc", "combo": "pc", "jar": "pc", "jerrycan": "pc",
	"kit": "pc", "loaf": "pc", "refill": "pc", "sachet": "pc", "tin": "pc",
	"tray": "pc", "tub": "pc", "tube": "pc",
}

func unitCode(s string) string {
	if a, ok := unitAliases[strings.ToLower(s)]; ok {
		return a
	}
	return s
}

// boolCell parses TRUE/FALSE plus spreadsheet-friendly yes/no/1/0.
func boolCell(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "y", "on":
		return true, nil
	case "no", "n", "off":
		return false, nil
	}
	return strconv.ParseBool(s)
}

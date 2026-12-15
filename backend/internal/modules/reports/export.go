package reports

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"mauzo/internal/core/identity"
	"mauzo/pkg/pdftable"
)

// Table is one rendered report: a header row plus string rows. Money values
// are already decimal strings so Excel opens them as numbers.
type Table struct {
	Name    string
	Columns []string
	Rows    [][]string
}

// Export renders the named report (sales|tax|inventory|mpesa|branches) into a
// Table ready for CSV or XLSX.
func (s *Service) Export(ctx context.Context, actor identity.Actor, name string, f Filter, groupBy, invReport string) (Table, error) {
	switch name {
	case "sales":
		rep, err := s.Sales(ctx, actor, f, groupBy)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "sales-" + groupBy,
			Columns: []string{groupBy, "detail", "sales", "qty", "subtotal", "discount", "tax", "total"}}
		for _, r := range rep.Rows {
			t.Rows = append(t.Rows, []string{r.Label, r.Detail, fmt.Sprint(r.Count),
				r.Qty.String(), r.Subtotal.String(), r.Discount.String(), r.Tax.String(), r.Total.String()})
		}
		return t, nil
	case "tax":
		rep, err := s.Tax(ctx, actor, f)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "tax",
			Columns: []string{"rate", "sales", "qty", "taxable", "tax", "gross"}}
		for _, r := range rep.Rows {
			t.Rows = append(t.Rows, []string{r.Rate, fmt.Sprint(r.Sales), r.Qty.String(),
				r.Taxable.String(), r.Tax.String(), r.Gross.String()})
		}
		return t, nil
	case "inventory":
		return s.exportInventory(ctx, actor, f, invReport)
	case "mpesa":
		rep, err := s.Mpesa(ctx, actor, f)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "mpesa",
			Columns: []string{"day", "collections", "collected", "allocated", "unallocated"}}
		for _, r := range rep.Rows {
			t.Rows = append(t.Rows, []string{r.Day, fmt.Sprint(r.Collections),
				r.Collected.String(), r.Allocated.String(), r.Unallocated.String()})
		}
		return t, nil
	case "branches":
		rows, err := s.Branches(ctx, actor, f)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "branches",
			Columns: []string{"branch", "sales_count", "sales_total", "tax",
				"mpesa_collected", "stock_value", "low_stock"}}
		for _, r := range rows {
			t.Rows = append(t.Rows, []string{r.Branch, fmt.Sprint(r.SalesCount),
				r.SalesTotal.String(), r.Tax.String(), r.MpesaCollected.String(),
				r.StockValue.String(), fmt.Sprint(r.LowStock)})
		}
		return t, nil
	}
	return Table{}, fmt.Errorf("unknown report %q", name)
}

// exportInventory renders one inventory report tab.
func (s *Service) exportInventory(ctx context.Context, actor identity.Actor, f Filter, kind string) (Table, error) {
	switch kind {
	case "valuation":
		rows, err := s.Valuation(ctx, actor, f)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "stock-valuation",
			Columns: []string{"product", "sku", "variant", "branch", "qty", "avg_cost", "value"}}
		for _, r := range rows {
			t.Rows = append(t.Rows, []string{r.Product, r.SKU, r.Variant, r.Branch,
				r.Qty.String(), r.AvgCost.String(), r.Value.String()})
		}
		return t, nil
	case "movements":
		rows, err := s.Movements(ctx, actor, f)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "stock-movements",
			Columns: []string{"product", "sku", "received", "sold", "returned", "adjusted", "wasted", "net"}}
		for _, r := range rows {
			t.Rows = append(t.Rows, []string{r.Product, r.SKU, r.Received.String(),
				r.Sold.String(), r.Returned.String(), r.Adjusted.String(), r.Wasted.String(), r.Net.String()})
		}
		return t, nil
	case "expiry":
		rows, err := s.Expiry(ctx, actor, f)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "expiry",
			Columns: []string{"product", "sku", "variant", "branch", "batch_no", "expiry", "days", "qty", "value"}}
		for _, r := range rows {
			t.Rows = append(t.Rows, []string{r.Product, r.SKU, r.Variant, r.Branch, r.BatchNo,
				r.Expiry.Format("2006-01-02"), fmt.Sprint(r.Days), r.Qty.String(), r.Value.String()})
		}
		return t, nil
	case "dead_stock":
		rows, err := s.DeadStock(ctx, actor, f)
		if err != nil {
			return Table{}, err
		}
		t := Table{Name: "dead-stock",
			Columns: []string{"product", "sku", "variant", "branch", "qty", "value", "last_sale"}}
		for _, r := range rows {
			last := ""
			if r.LastSale != nil {
				last = r.LastSale.Format("2006-01-02")
			}
			t.Rows = append(t.Rows, []string{r.Product, r.SKU, r.Variant, r.Branch,
				r.Qty.String(), r.Value.String(), last})
		}
		return t, nil
	}
	return Table{}, fmt.Errorf("unknown inventory report %q", kind)
}

// WriteCSV streams the table as CSV.
func (t Table) WriteCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(t.Columns); err != nil {
		return err
	}
	if err := cw.WriteAll(t.Rows); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

// WriteXLSX streams the table as an .xlsx workbook.
func (t Table) WriteXLSX(w io.Writer) error {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	for i, rec := range append([][]string{t.Columns}, t.Rows...) {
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

// WritePDF renders the table as a landscape A4 PDF.
func (t Table) WritePDF(w io.Writer, title, subtitle string, at time.Time) error {
	return pdftable.Write(w, pdftable.Doc{Title: title, Subtitle: subtitle, Columns: t.Columns, Rows: t.Rows,
		Generated: at.In(nairobi)})
}

var nairobi = func() *time.Location {
	if loc, err := time.LoadLocation("Africa/Nairobi"); err == nil {
		return loc
	}
	return time.FixedZone("EAT", 3*3600)
}()

// exportTitle is the heading printed on a PDF export.
func exportTitle(name, groupBy, invReport string) string {
	switch name {
	case "sales":
		return "Sales report - by " + strings.ReplaceAll(groupBy, "_", " ")
	case "tax":
		return "VAT report"
	case "inventory":
		if invReport == "" {
			invReport = "valuation"
		}
		return "Inventory report - " + strings.ReplaceAll(invReport, "_", " ")
	case "mpesa":
		return "M-Pesa reconciliation"
	case "branches":
		return "Branch comparison"
	}
	return name
}

// periodLabel describes the export's date window (To is exclusive).
func periodLabel(f Filter) string {
	const layout = "02 Jan 2006"
	switch {
	case f.From != nil && f.To != nil:
		return f.From.In(nairobi).Format(layout) + " - " + f.To.Add(-time.Second).In(nairobi).Format(layout)
	case f.From != nil:
		return "From " + f.From.In(nairobi).Format(layout)
	case f.To != nil:
		return "Up to " + f.To.Add(-time.Second).In(nairobi).Format(layout)
	}
	return "All dates"
}

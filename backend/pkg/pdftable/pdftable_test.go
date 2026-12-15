package pdftable

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWriteIsWellFormedAndPaginates(t *testing.T) {
	d := Doc{Title: "Sales report (by day)", Subtitle: "01 Dec 2026 \u2013 15 Dec 2026 · Main (Nairobi)",
		Columns: []string{"Date", "Product name", "Qty", "Total (KES)"}, Generated: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}
	for i := 0; i < 120; i++ {
		d.Rows = append(d.Rows, []string{"2026-12-01", fmt.Sprintf("Item (%d) \\ with a very long name that cannot possibly fit in its column because it keeps going and going and going, on and on past the right-hand edge of a landscape A4 page, and then some more words again", i), "2", "1,250.00"})
	}
	var buf bytes.Buffer
	if err := Write(&buf, d); err != nil {
		t.Fatal(err)
	}
	pdf := buf.Bytes()
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || !bytes.HasSuffix(pdf, []byte("%%EOF\n")) {
		t.Fatal("not a PDF")
	}
	// The xref offsets must point at their objects.
	m := regexp.MustCompile(`startxref\n(\d+)`).FindSubmatch(pdf)
	xref, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(pdf[xref:], []byte("xref")) {
		t.Fatal("startxref is wrong")
	}
	entries := regexp.MustCompile(`(\d{10}) 00000 n`).FindAllSubmatch(pdf[xref:], -1)
	for i, e := range entries {
		off, _ := strconv.Atoi(string(e[1]))
		if !bytes.HasPrefix(pdf[off:], []byte(fmt.Sprintf("%d 0 obj", i+1))) {
			t.Fatalf("xref entry %d points at %q", i+1, pdf[off:off+10])
		}
	}
	pages := bytes.Count(pdf, []byte("/Type /Page "))
	if pages < 3 {
		t.Fatalf("120 rows on %d pages", pages)
	}
	s := string(pdf)
	for _, want := range []string{"Sales report \\(by day\\)", "Item \\(7\\) \\\\ with", "\\205", "Page 3", "\\226"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	// Stream lengths must match.
	for _, sm := range regexp.MustCompile(`(?s)<< /Length (\d+) >>\nstream\n(.*?)endstream`).FindAllStringSubmatch(s, -1) {
		if n, _ := strconv.Atoi(sm[1]); n != len(sm[2]) {
			t.Fatalf("stream length %d vs %d", n, len(sm[2]))
		}
	}
}

func TestEmptyAndNumericAlignment(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, Doc{Title: "Empty", Columns: []string{"A"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "No data for this period.") {
		t.Fatal("empty table not explained")
	}
	r := numericColumns(Doc{Columns: []string{"n", "s"}, Rows: [][]string{{"1,200.50", "x"}, {"", "2"}}})
	if !r[0] || r[1] {
		t.Fatalf("alignment %v", r)
	}
	if err := Write(&buf, Doc{}); err == nil {
		t.Fatal("no columns accepted")
	}
}

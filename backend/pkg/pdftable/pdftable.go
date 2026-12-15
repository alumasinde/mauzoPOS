// Package pdftable writes a paginated table as a PDF using only the PDF
// standard fonts (Helvetica), so report exports need no font files or
// third-party library. Text outside Windows-1252 prints as "?".
package pdftable

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Doc is one report.
type Doc struct {
	Title    string
	Subtitle string // e.g. the date range and branch
	Columns  []string
	Rows     [][]string
	// Generated is printed in the footer (zero = omitted).
	Generated time.Time
}

// A4 landscape, in points.
const (
	pageW, pageH = 842.0, 595.0
	margin       = 36.0
	bodySize     = 8.0
	headSize     = 8.0
	titleSize    = 14.0
	rowH         = 12.0
	cellPad      = 3.0
	slack        = 1.0 // keeps a value that sized its column from being cut by rounding
	minCol       = 28.0
)

// Write renders d to w.
func Write(w io.Writer, d Doc) error {
	if len(d.Columns) == 0 {
		return fmt.Errorf("pdftable: no columns")
	}
	widths := layout(d)
	right := numericColumns(d)
	pages := paginate(d, widths, right)
	return assemble(w, pages)
}

// layout sizes columns by content, shrinking wide ones to fit the page.
func layout(d Doc) []float64 {
	avail := pageW - 2*margin
	n := len(d.Columns)
	natural := make([]float64, n)
	for i, c := range d.Columns {
		natural[i] = textWidth(c, headSize, true) + 2*cellPad + slack
	}
	for r, row := range d.Rows {
		if r >= 1000 { // enough to size columns
			break
		}
		for i := 0; i < n && i < len(row); i++ {
			if w := textWidth(row[i], bodySize, false) + 2*cellPad + slack; w > natural[i] {
				natural[i] = w
			}
		}
	}
	total := 0.0
	for i := range natural {
		natural[i] = max(natural[i], minCol)
		total += natural[i]
	}
	if total <= avail {
		return natural
	}
	// Shrink only columns wider than the fair share, proportionally.
	fair := avail / float64(n)
	fixed, flexible := 0.0, 0.0
	for _, w := range natural {
		if w <= fair {
			fixed += w
		} else {
			flexible += w
		}
	}
	scale := (avail - fixed) / flexible
	out := make([]float64, n)
	for i, w := range natural {
		if w <= fair {
			out[i] = w
		} else {
			out[i] = max(w*scale, minCol)
		}
	}
	return out
}

// numericColumns right-aligns columns whose every value is a number.
func numericColumns(d Doc) []bool {
	out := make([]bool, len(d.Columns))
	for i := range d.Columns {
		seen, numeric := false, true
		for _, row := range d.Rows {
			if i >= len(row) || strings.TrimSpace(row[i]) == "" {
				continue
			}
			seen = true
			if _, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(row[i]), ",", ""), 64); err != nil {
				numeric = false
				break
			}
		}
		out[i] = seen && numeric
	}
	return out
}

// paginate turns the table into page content streams.
func paginate(d Doc, widths []float64, right []bool) []string {
	var pages []string
	var b *bytes.Buffer
	y := 0.0
	pageNo := 0
	newPage := func() {
		if b != nil {
			pages = append(pages, b.String())
		}
		b = &bytes.Buffer{}
		pageNo++
		y = pageH - margin
		if pageNo == 1 {
			text(b, margin, y-titleSize, titleSize, true, d.Title)
			y -= titleSize + 6
			if d.Subtitle != "" {
				text(b, margin, y-9, 9, false, d.Subtitle)
				y -= 9 + 4
			}
			y -= 6
		}
		y = header(b, d.Columns, widths, right, y)
		footer(b, pageNo, d.Generated)
	}
	newPage()
	if len(d.Rows) == 0 {
		text(b, margin+cellPad, y-rowH+3, bodySize, false, "No data for this period.")
	}
	for r, row := range d.Rows {
		if y-rowH < margin+14 {
			newPage()
		}
		if r%2 == 1 { // zebra stripe
			fmt.Fprintf(b, "0.96 g %.2f %.2f %.2f %.2f re f 0 g\n", margin, y-rowH, sum(widths), rowH)
		}
		x := margin
		for i, w := range widths {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			cellText(b, x, y, w, cell, bodySize, false, right[i])
			x += w
		}
		y -= rowH
	}
	pages = append(pages, b.String())
	return pages
}

func header(b *bytes.Buffer, cols []string, widths []float64, right []bool, y float64) float64 {
	fmt.Fprintf(b, "0.88 g %.2f %.2f %.2f %.2f re f 0 g\n", margin, y-rowH-2, sum(widths), rowH+2)
	x := margin
	for i, w := range widths {
		cellText(b, x, y-1, w, cols[i], headSize, true, right[i])
		x += w
	}
	y -= rowH + 2
	fmt.Fprintf(b, "0.5 w %.2f %.2f m %.2f %.2f l S\n", margin, y, margin+sum(widths), y)
	return y
}

func footer(b *bytes.Buffer, page int, at time.Time) {
	s := "Page " + strconv.Itoa(page)
	if !at.IsZero() {
		s = "Generated " + at.Format("02 Jan 2006 15:04") + "   ·   " + s
	}
	text(b, pageW-margin-textWidth(s, 7, false), margin-14, 7, false, s)
}

// cellText draws s in a cell, truncated with an ellipsis to fit.
func cellText(b *bytes.Buffer, x, top, w float64, s string, size float64, bold, alignRight bool) {
	s = fit(s, w-2*cellPad, size, bold)
	tx := x + cellPad
	if alignRight {
		tx = x + w - cellPad - textWidth(s, size, bold)
	}
	text(b, tx, top-rowH+3, size, bold, s)
}

func fit(s string, w, size float64, bold bool) string {
	s = strings.Join(strings.Fields(s), " ")
	if textWidth(s, size, bold) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && textWidth(string(r)+"…", size, bold) > w {
		r = r[:len(r)-1]
	}
	if len(r) == 0 {
		return ""
	}
	return string(r) + "…"
}

func text(b *bytes.Buffer, x, y, size float64, bold bool, s string) {
	font := "F1"
	if bold {
		font = "F2"
	}
	fmt.Fprintf(b, "BT /%s %.1f Tf %.2f %.2f Td (%s) Tj ET\n", font, size, x, y, escape(s))
}

func sum(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t
}

// escape encodes s as a WinAnsi PDF string body.
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		c, ok := winAnsi(r)
		if !ok {
			c = '?'
		}
		switch c {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			if c < 32 || c > 126 {
				fmt.Fprintf(&b, "\\%03o", c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

// winAnsi maps a rune to Windows-1252.
func winAnsi(r rune) (byte, bool) {
	switch {
	case r >= 32 && r <= 126, r >= 0xA0 && r <= 0xFF:
		return byte(r), true
	}
	if c, ok := cp1252[r]; ok {
		return c, true
	}
	return 0, false
}

var cp1252 = map[rune]byte{
	'€': 0x80, '‚': 0x82, '„': 0x84, '…': 0x85, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94,
	'•': 0x95, '\u2013': 0x96, '\u2014': 0x97, '™': 0x99,
}

// textWidth is the width of s in points (Helvetica metrics; bold ≈ 6% wider).
func textWidth(s string, size float64, bold bool) float64 {
	units := 0
	for _, r := range s {
		c, ok := winAnsi(r)
		if !ok {
			c = '?'
		}
		if c >= 32 && c <= 126 {
			units += helvetica[c-32]
		} else {
			units += 556
		}
	}
	w := float64(units) * size / 1000
	if bold {
		w *= 1.06
	}
	return w
}

// helvetica holds the AFM widths of characters 32-126.
var helvetica = [95]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278, // space-/
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, // 0-9
	278, 278, 584, 584, 584, 556, 1015, // :-@
	667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778, 667, 778, 722, 667, 611,
	722, 667, 944, 667, 667, 611, // A-Z
	278, 278, 278, 469, 556, 333, // [-`
	556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556, 556, 556, 333, 500, 278,
	556, 500, 722, 500, 500, 500, // a-z
	334, 260, 334, 584, // {-~
}

// assemble writes the PDF objects and cross-reference table.
func assemble(w io.Writer, pages []string) error {
	var out bytes.Buffer
	offsets := []int{0}
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets)-1, body)
	}
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	n := len(pages)
	// 1 catalog, 2 pages, 3-4 fonts, then (page, content) pairs.
	kids := make([]string, n)
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 5+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	for i, content := range pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] "+
			"/Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", pageW, pageH, 6+2*i))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, off := range offsets[1:] {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	_, err := w.Write(out.Bytes())
	return err
}

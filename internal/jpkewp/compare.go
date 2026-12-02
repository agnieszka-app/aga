package jpkewp

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// File is a JPK_EWP(4) read for a comparison: its year, purpose and rows
type File struct {
	Year, Purpose int
	Rows          []books.EWPRow
}

// ParseFile reads a JPK_EWP(4); another document or another version is an
// error naming it
func ParseFile(data []byte) (File, error) {
	var d struct {
		XMLName  xml.Name
		Naglowek struct {
			KodFormularza struct {
				KodSystemowy string `xml:"kodSystemowy,attr"`
			}
			CelZlozenia int
			DataOd      string
		}
	}
	if err := xml.Unmarshal(data, &d); err != nil {
		return File{}, i18n.Errorf("not an XML file: %v", err)
	}
	system := strings.TrimSpace(d.Naglowek.KodFormularza.KodSystemowy)
	switch {
	case d.XMLName.Local != "JPK":
		return File{}, i18n.Errorf("not a JPK file: its root element is %s", d.XMLName.Local)
	case system != "JPK_EWP (4)" && system != "":
		return File{}, i18n.Errorf("the file is a %s, not a JPK_EWP (4)", system)
	case d.XMLName.Space != Namespace:
		return File{}, i18n.Errorf("the file is a JPK of namespace %s, not a JPK_EWP (4)", d.XMLName.Space)
	}
	year := 0
	if len(d.Naglowek.DataOd) >= 4 {
		year, _ = strconv.Atoi(d.Naglowek.DataOd[:4])
	}
	rows, err := ParseRows(data)
	if err != nil {
		return File{}, err
	}
	return File{Year: year, Purpose: d.Naglowek.CelZlozenia, Rows: rows}, nil
}

// FieldDiff is a column of a row the two files do not write the same
type FieldDiff struct {
	Field string
	A, B  string
	// Class is formview.Differs, or formview.Different for the same value
	// written differently
	Class formview.Class
}

// RowPair is a register row of each file matched, or of one file only
type RowPair struct {
	Document, Rate string
	A, B           *books.EWPRow // nil when the row is only in the other file
	// Ambiguous is a row whose document and rate another row of its file
	// shares, so it is not matched
	Ambiguous bool
	Diffs     []FieldDiff
}

// Comparison is aga's rows of the year compared with the other file's
type Comparison struct {
	// Rows holds the rows not written the same, aga's order first
	Rows []RowPair
}

// columns are the compared columns of a row, with their kind; K_1 (the lp)
// is not compared, K_4 and K_9 match the rows
var columns = []struct {
	name string
	kind formview.Kind
	of   func(books.EWPRow) string
}{
	{"K_2", formview.Date, func(r books.EWPRow) string { return r.K2 }},
	{"K_3", formview.Date, func(r books.EWPRow) string { return r.K3 }},
	{"K_5", formview.Text, func(r books.EWPRow) string { return r.K5 }},
	{"K_6", formview.Text, func(r books.EWPRow) string { return r.K6 }},
	{"K_7", formview.Text, func(r books.EWPRow) string { return r.K7 }},
	{"K_8", formview.Amount, func(r books.EWPRow) string { return r.K8 }},
	{"K_10", formview.Text, func(r books.EWPRow) string { return r.K10 }},
}

// rateKey is a rate as a number: 12, 12.0 and 12.00 alike
func rateKey(s string) string {
	if d, err := decimal.NewFromString(strings.TrimSpace(s)); err == nil {
		return d.String()
	}
	return strings.TrimSpace(s)
}

// Compare matches aga's rows with the other file's on the document number
// (K_4), the rate (K_9) and the revenue date (K_3); then the rows left on the
// document and the rate alone, as a correction without a correction invoice
// carries the corrected invoice's number; and weighs the other columns
func Compare(a, b []books.EWPRow) Comparison {
	docRate := func(r books.EWPRow) string { return strings.ToUpper(strings.TrimSpace(r.K4)) + "\x00" + rateKey(r.K9) }
	withDate := func(r books.EWPRow) string { return docRate(r) + "\x00" + strings.TrimSpace(r.K3) }
	pairA := make([]int, len(a)) // the matched row of b, -1 when none
	for i := range pairA {
		pairA[i] = -1
	}
	usedB := make([]bool, len(b))
	ambA, ambB := make([]bool, len(a)), make([]bool, len(b))
	match := func(key func(books.EWPRow) string, last bool) {
		ia, ib := map[string][]int{}, map[string][]int{}
		for i, r := range a {
			if pairA[i] < 0 {
				ia[key(r)] = append(ia[key(r)], i)
			}
		}
		for j, r := range b {
			if !usedB[j] {
				ib[key(r)] = append(ib[key(r)], j)
			}
		}
		for k, xs := range ia {
			ys := ib[k]
			switch {
			case len(xs) == 1 && len(ys) == 1:
				pairA[xs[0]], usedB[ys[0]] = ys[0], true
			case last && len(ys) > 0:
				for _, i := range xs {
					ambA[i] = true
				}
				for _, j := range ys {
					ambB[j] = true
				}
			}
		}
	}
	match(withDate, false)
	match(docRate, true)

	var c Comparison
	for i := range a {
		x := a[i]
		p := RowPair{Document: x.K4, Rate: x.K9, A: &a[i], Ambiguous: ambA[i]}
		j := pairA[i]
		if j < 0 {
			c.Rows = append(c.Rows, p)
			continue
		}
		p.B = &b[j]
		for _, col := range columns {
			va, vb := col.of(x), col.of(b[j])
			if va == vb {
				continue // an empty column of both too
			}
			if cl := formview.Weigh(va, true, vb, true, col.kind); cl != formview.Same {
				p.Diffs = append(p.Diffs, FieldDiff{Field: col.name, A: va, B: vb, Class: cl})
			}
		}
		if len(p.Diffs) > 0 {
			c.Rows = append(c.Rows, p)
		}
	}
	for j := range b {
		if !usedB[j] {
			y := b[j]
			c.Rows = append(c.Rows, RowPair{Document: y.K4, Rate: y.K9, B: &b[j], Ambiguous: ambB[j]})
		}
	}
	return c
}

// Summary is the comparison in one line, for the year
func (c Comparison) Summary(year int) string {
	var onlyA, onlyB, differs, ambiguous, written int
	for _, p := range c.Rows {
		switch {
		case p.Ambiguous:
			ambiguous++
		case p.B == nil:
			onlyA++
		case p.A == nil:
			onlyB++
		default:
			n := 0
			for _, d := range p.Diffs {
				if d.Class == formview.Differs {
					n++
				} else {
					written++
				}
			}
			if n > 0 {
				differs++
			}
		}
	}
	var out []string
	if onlyA > 0 {
		out = append(out, i18n.N("%d row(s) only in aga's file", onlyA, onlyA))
	}
	if onlyB > 0 {
		out = append(out, i18n.N("%d row(s) only in the other file", onlyB, onlyB))
	}
	if differs > 0 {
		out = append(out, i18n.N("%d row(s) differ", differs, differs))
	}
	if ambiguous > 0 {
		out = append(out, i18n.N("%d row(s) not matched", ambiguous, ambiguous))
	}
	if len(out) == 0 {
		out = append(out, i18n.T("0 rows differ"))
	}
	line := i18n.Sprintf("JPK_EWP %d: %s", year, strings.Join(out, ", "))
	if written > 0 {
		line += i18n.N("; %d field(s) written differently", written, written)
	}
	return line
}

// Line is one difference, as the terminal prints it; Written marks a column
// written differently with the same value, which the terminal dims
type Line struct {
	Text    string
	Written bool
}

// Lines are the differences one by one
func (c Comparison) Lines() []Line {
	var out []Line
	for _, p := range c.Rows {
		row := i18n.Sprintf("row %s at %s%%", p.Document, p.Rate)
		switch {
		case p.Ambiguous:
			in := i18n.T("aga's file")
			if p.A == nil {
				in = i18n.T("the other file")
			}
			out = append(out, Line{Text: i18n.Sprintf("%s, %s: another row of that file has the same document and rate, so it is not matched", row, in)})
		case p.B == nil:
			out = append(out, Line{Text: i18n.Sprintf("%s: only in aga's file", row)})
		case p.A == nil:
			out = append(out, Line{Text: i18n.Sprintf("%s: only in the other file", row)})
		default:
			for _, d := range p.Diffs {
				value := func(s string) string {
					if s == "" {
						return i18n.T("none")
					}
					return s
				}
				text := i18n.Sprintf("%s %s: aga %s, the other file %s", row, d.Field, value(d.A), value(d.B))
				if d.Class == formview.Different {
					text += " " + i18n.T("(written differently)")
				}
				out = append(out, Line{Text: text, Written: d.Class == formview.Different})
			}
		}
	}
	return out
}

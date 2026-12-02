package jpkv7m

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// File is a JPK_V7M(3) or JPK_V7K(3) read field by field, as another
// program or aga wrote it, for a comparison: its structure, purpose and
// period, the declaration's positions and the ledger's rows, each field by
// its element name
type File struct {
	Structure   Structure
	Purpose     int
	Year, Month int
	// Quarter is the quarter a VAT-7K declares (Kwartal); 0 without one
	Quarter int
	// HasDeclaration and HasLedger tell the parts the file carries; a korekta
	// may carry one only
	HasDeclaration, HasLedger bool
	Declaration               map[string]string
	Sales, Purchases          []Row
}

// Row is a ledger row's fields by element name
type Row map[string]string

// ParseFile reads a JPK_V7M(3) or JPK_V7K(3); another document, or another
// version of either, is an error naming what it is
func ParseFile(data []byte) (File, error) {
	f := File{Declaration: map[string]string{}}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var path []string
	var text strings.Builder
	var row Row
	var root xml.Name
	system := ""
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return File{}, i18n.Errorf("not an XML file: %v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(path) == 0 {
				root = t.Name
			}
			path = append(path, t.Name.Local)
			text.Reset()
			switch {
			case len(path) == 3 && path[1] == "Naglowek" && t.Name.Local == "KodFormularza":
				for _, a := range t.Attr {
					if a.Name.Local == "kodSystemowy" {
						system = strings.TrimSpace(a.Value)
					}
				}
			case len(path) == 2 && t.Name.Local == "Deklaracja":
				f.HasDeclaration = true
			case len(path) == 2 && t.Name.Local == "Ewidencja":
				f.HasLedger = true
			case len(path) == 3 && path[1] == "Ewidencja" && (t.Name.Local == "SprzedazWiersz" || t.Name.Local == "ZakupWiersz"):
				row = Row{}
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			name, v := t.Name.Local, strings.TrimSpace(text.String())
			switch {
			case len(path) == 3 && path[1] == "Naglowek":
				switch name {
				case "CelZlozenia":
					f.Purpose, _ = strconv.Atoi(v)
				case "Rok":
					f.Year, _ = strconv.Atoi(v)
				case "Miesiac":
					f.Month, _ = strconv.Atoi(v)
				}
			case len(path) == 4 && path[1] == "Deklaracja" && path[2] == "PozycjeSzczegolowe":
				f.Declaration[name] = v
			case len(path) == 4 && path[1] == "Deklaracja" && path[2] == "Naglowek" && name == "Kwartal":
				f.Quarter, _ = strconv.Atoi(v)
			case len(path) == 4 && path[1] == "Ewidencja" && row != nil:
				row[name] = v
			case len(path) == 3 && path[1] == "Ewidencja" && name == "SprzedazWiersz":
				f.Sales, row = append(f.Sales, row), nil
			case len(path) == 3 && path[1] == "Ewidencja" && name == "ZakupWiersz":
				f.Purchases, row = append(f.Purchases, row), nil
			}
			text.Reset()
			path = path[:len(path)-1]
		}
	}
	switch {
	case root.Local == "":
		return File{}, i18n.Errorf("not an XML file: %v", i18n.T("no element"))
	case root.Local != "JPK":
		return File{}, i18n.Errorf("not a JPK file: its root element is %s", root.Local)
	case system != "" && system != V7M.codes().system && system != V7K.codes().system:
		return File{}, i18n.Errorf("the file is a %s, not a JPK_V7M (3) or JPK_V7K (3)", system)
	}
	if system == V7K.codes().system {
		f.Structure = V7K
	}
	if c := f.Structure.codes(); root.Space != c.namespace {
		return File{}, i18n.Errorf("the file is a JPK of namespace %s, not a %s", root.Space, c.system)
	}
	return f, nil
}

// FieldDiff is a field the two files do not write the same
type FieldDiff struct {
	Field string
	A, B  string // the value in each file; empty when absent
	// Class is formview.Differs, or formview.Different for the same value
	// written differently (0.00 against none)
	Class formview.Class
}

// RowPair is a ledger row of each file matched, or of one file only
type RowPair struct {
	Purchase bool   // a purchase row; else a sale row
	Document string // DowodSprzedazy or DowodZakupu
	Party    string // NrKontrahenta or NrDostawcy
	A, B     Row    // nil when the row is only in the other file
	// Ambiguous is a row whose document and counterparty another row of its
	// file shares, so it is not matched
	Ambiguous bool
	Diffs     []FieldDiff
}

// Differ counts the fields of the pair that differ
func (p RowPair) Differ() int { return differ(p.Diffs) }

func differ(d []FieldDiff) int {
	n := 0
	for _, x := range d {
		if x.Class == formview.Differs {
			n++
		}
	}
	return n
}

// Comparison is file A, aga's, compared with file B, the other program's
type Comparison struct {
	A, B File
	// Declaration holds the positions not written the same; it is compared
	// only when both files carry the declaration
	Declaration []FieldDiff
	// Rows holds the ledger rows that are not the same: rows of one file
	// only, rows not matched, and matched rows with a field not written the
	// same; A's order first, then the rows only in B
	Rows []RowPair
}

// Compare compares a with b: the declaration position by position, the
// ledger row by row. Rows are matched on the KSeF number when both carry the
// same one, else on the document number and the counterparty; the rows'
// numbers (Lp) are not compared
func Compare(a, b File) Comparison {
	c := Comparison{A: a, B: b}
	if a.HasDeclaration && b.HasDeclaration {
		c.Declaration = compareFields(a.Declaration, b.Declaration)
	}
	if a.HasLedger && b.HasLedger {
		c.Rows = append(matchRows(a.Sales, b.Sales, false), matchRows(a.Purchases, b.Purchases, true)...)
	}
	return c
}

// ignored are the fields a comparison passes over: the rows' numbers
var ignored = map[string]bool{"LpSprzedazy": true, "LpZakupu": true}

func compareFields(a, b map[string]string) []FieldDiff {
	names := map[string]bool{}
	for k := range a {
		names[k] = true
	}
	for k := range b {
		names[k] = true
	}
	var out []FieldDiff
	for _, k := range sortedFields(names) {
		if ignored[k] {
			continue
		}
		x, inA := a[k]
		y, inB := b[k]
		cl := formview.Weigh(x, inA, y, inB, kindOf(k))
		if cl == formview.Differs && sameWritten(k, x, y) {
			cl = formview.Different
		}
		if cl != formview.Same {
			out = append(out, FieldDiff{Field: k, A: x, B: y, Class: cl})
		}
	}
	return out
}

// kindOf weighs the amounts and marks of the declaration and the ledger (P_,
// K_, and the GTU and procedure marks, 1 when set) as amounts, the dates as
// dates and the rest as text
func kindOf(field string) formview.Kind {
	switch {
	case strings.HasPrefix(field, "Data"):
		return formview.Date
	case strings.HasPrefix(field, "Nr"), strings.HasPrefix(field, "Nazwa"), strings.HasPrefix(field, "Dowod"),
		strings.HasPrefix(field, "Kod"), field == "DokumentZakupu", field == "TypDokumentu":
		return formview.Text
	}
	return formview.Amount
}

// sameWritten reports names and counterparty numbers that differ only in
// how they are written: punctuation, spaces and case in a name, the country
// prefix of a VAT number
func sameWritten(field, x, y string) bool {
	switch {
	case strings.HasPrefix(field, "Nazwa"):
		return plainName(x) == plainName(y)
	case field == "NrKontrahenta", field == "NrDostawcy":
		return partyNumber(x) == partyNumber(y)
	}
	return false
}

// plainName is a name with only its letters and digits, in lower case
func plainName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// partyNumber is a counterparty's number with only its letters and digits, in
// upper case, without a country prefix (LT123456789 and 123456789 alike)
func partyNumber(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	n := b.String()
	if len(n) > 2 && unicode.IsLetter(rune(n[0])) && unicode.IsLetter(rune(n[1])) && unicode.IsDigit(rune(n[2])) {
		return n[2:]
	}
	return n
}

// matchRows pairs the rows of a and b: on the KSeF number when both carry the
// same one, unique in each file; then on the document number and the
// counterparty
func matchRows(a, b []Row, purchase bool) []RowPair {
	doc, party := "DowodSprzedazy", "NrKontrahenta"
	if purchase {
		doc, party = "DowodZakupu", "NrDostawcy"
	}
	pairA := make([]int, len(a)) // the matched row of b, -1 when none
	for i := range pairA {
		pairA[i] = -1
	}
	usedB := make([]bool, len(b))
	ambA, ambB := make([]bool, len(a)), make([]bool, len(b))

	index := func(rows []Row, used func(int) bool, key func(Row) string) map[string][]int {
		m := map[string][]int{}
		for i, r := range rows {
			if k := key(r); k != "" && !used(i) {
				m[k] = append(m[k], i)
			}
		}
		return m
	}
	match := func(key func(Row) string, markAmbiguous bool) {
		ia := index(a, func(i int) bool { return pairA[i] >= 0 }, key)
		ib := index(b, func(i int) bool { return usedB[i] }, key)
		for k, xs := range ia {
			ys := ib[k]
			switch {
			case len(xs) == 1 && len(ys) == 1:
				pairA[xs[0]], usedB[ys[0]] = ys[0], true
			case markAmbiguous && len(ys) > 0:
				for _, i := range xs {
					ambA[i] = true
				}
				for _, j := range ys {
					ambB[j] = true
				}
			}
		}
	}
	match(func(r Row) string { return r["NrKSeF"] }, false)
	match(func(r Row) string {
		return strings.ToUpper(strings.TrimSpace(r[doc])) + "\x00" + partyNumber(r[party])
	}, true)

	var out []RowPair
	pair := func(x, y Row) RowPair {
		r := x
		if r == nil {
			r = y
		}
		return RowPair{Purchase: purchase, Document: r[doc], Party: r[party], A: x, B: y}
	}
	for i, x := range a {
		if j := pairA[i]; j >= 0 {
			p := pair(x, b[j])
			p.Diffs = compareFields(x, b[j])
			if len(p.Diffs) > 0 {
				out = append(out, p)
			}
			continue
		}
		p := pair(x, nil)
		p.Ambiguous = ambA[i]
		out = append(out, p)
	}
	for j, y := range b {
		if !usedB[j] {
			p := pair(nil, y)
			p.Ambiguous = ambB[j]
			out = append(out, p)
		}
	}
	return out
}

// sortedFields orders field names as the schema numbers them: P_10 before
// P_11 before P_100, then the rest by name
func sortedFields(names map[string]bool) []string {
	out := make([]string, 0, len(names))
	for k := range names {
		out = append(out, k)
	}
	num := func(s string) (string, int, bool) {
		i := strings.LastIndex(s, "_")
		if i < 0 {
			return s, 0, false
		}
		n, err := strconv.Atoi(s[i+1:])
		return s[:i], n, err == nil
	}
	less := func(x, y string) bool {
		px, nx, okx := num(x)
		py, ny, oky := num(y)
		if okx && oky && px == py {
			return nx < ny
		}
		return x < y
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && less(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Summary is the comparison in one line, for the month period
func (c Comparison) Summary(period string) string {
	var decl string
	switch {
	case !c.A.HasDeclaration && !c.B.HasDeclaration:
		decl = i18n.T("no declaration")
	case !c.A.HasDeclaration || !c.B.HasDeclaration:
		decl = i18n.T("declaration not in both files")
	default:
		decl = i18n.N("declaration %d field(s) differ", differ(c.Declaration), differ(c.Declaration))
	}
	var ledger []string
	if !c.A.HasLedger || !c.B.HasLedger {
		ledger = append(ledger, i18n.T("ledger not in both files"))
	} else {
		for _, purchase := range []bool{false, true} {
			var onlyA, onlyB, differs, ambiguous int
			for _, p := range c.Rows {
				switch {
				case p.Purchase != purchase:
				case p.Ambiguous:
					ambiguous++
				case p.B == nil:
					onlyA++
				case p.A == nil:
					onlyB++
				case p.Differ() > 0:
					differs++
				}
			}
			if purchase {
				ledger = appendIf(ledger, onlyA, i18n.N("%d purchase(s) only in aga's file", onlyA, onlyA))
				ledger = appendIf(ledger, onlyB, i18n.N("%d purchase(s) only in the other file", onlyB, onlyB))
				ledger = appendIf(ledger, differs, i18n.N("%d purchase(s) differ", differs, differs))
				ledger = appendIf(ledger, ambiguous, i18n.N("%d purchase(s) not matched", ambiguous, ambiguous))
			} else {
				ledger = appendIf(ledger, onlyA, i18n.N("%d sale(s) only in aga's file", onlyA, onlyA))
				ledger = appendIf(ledger, onlyB, i18n.N("%d sale(s) only in the other file", onlyB, onlyB))
				ledger = appendIf(ledger, differs, i18n.N("%d sale(s) differ", differs, differs))
				ledger = appendIf(ledger, ambiguous, i18n.N("%d sale(s) not matched", ambiguous, ambiguous))
			}
		}
		if len(ledger) == 0 {
			ledger = append(ledger, i18n.T("0 rows differ"))
		}
	}
	line := i18n.Sprintf("%s %s: %s; ledger: %s", c.A.Structure.Form(), period, decl, strings.Join(ledger, ", "))
	if w := c.written(); w > 0 {
		line += i18n.N("; %d field(s) written differently", w, w)
	}
	return line
}

// appendIf appends s when n is not zero
func appendIf(out []string, n int, s string) []string {
	if n == 0 {
		return out
	}
	return append(out, s)
}

// written counts the fields written differently, with the same value
func (c Comparison) written() int {
	n := 0
	for _, d := range c.Declaration {
		if d.Class == formview.Different {
			n++
		}
	}
	for _, p := range c.Rows {
		for _, d := range p.Diffs {
			if d.Class == formview.Different {
				n++
			}
		}
	}
	return n
}

// Line is one difference, as the terminal prints it; Written marks a field
// written differently with the same value, which the terminal dims
type Line struct {
	Text    string
	Written bool
}

// Lines are the differences one by one: the purposes when they differ, the
// declaration's positions, then the ledger's rows
func (c Comparison) Lines() []Line {
	var out []Line
	if c.A.Purpose != c.B.Purpose {
		out = append(out, Line{Text: i18n.Sprintf("aga's file is %s, the other file %s", purposeName(c.A.Purpose), purposeName(c.B.Purpose))})
	}
	for _, d := range c.Declaration {
		out = append(out, fieldLine(i18n.T("declaration"), d))
	}
	for _, p := range c.Rows {
		what := i18n.Sprintf("sale %s (%s)", p.Document, p.Party)
		if p.Purchase {
			what = i18n.Sprintf("purchase %s (%s)", p.Document, p.Party)
		}
		switch {
		case p.Ambiguous:
			in := i18n.T("aga's file")
			if p.A == nil {
				in = i18n.T("the other file")
			}
			out = append(out, Line{Text: i18n.Sprintf("%s, %s: another row of that file has the same document and counterparty, so it is not matched", what, in)})
		case p.B == nil:
			out = append(out, Line{Text: i18n.Sprintf("%s: only in aga's file", what)})
		case p.A == nil:
			out = append(out, Line{Text: i18n.Sprintf("%s: only in the other file", what)})
		default:
			for _, d := range p.Diffs {
				out = append(out, fieldLine(what, d))
			}
		}
	}
	return out
}

func fieldLine(what string, d FieldDiff) Line {
	value := func(s string) string {
		if s == "" {
			return i18n.T("none")
		}
		return s
	}
	text := i18n.Sprintf("%s %s: aga %s, the other file %s", what, d.Field, value(d.A), value(d.B))
	if d.Class == formview.Different {
		text += " " + i18n.T("(written differently)")
	}
	return Line{Text: text, Written: d.Class == formview.Different}
}

// purposeName names a file's purpose (CelZlozenia)
func purposeName(p int) string {
	switch p {
	case PurposeFirst:
		return i18n.T("a first file (CelZlozenia 1)")
	case PurposeCorrection:
		return i18n.T("a korekta (CelZlozenia 2)")
	}
	return i18n.Sprintf("CelZlozenia %d", p)
}

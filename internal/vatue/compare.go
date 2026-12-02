package vatue

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// File is a VAT-UE(5) read for a comparison: its period and purpose, the
// rows of part E (services) and those of its other parts
type File struct {
	Purpose     int
	Year, Month int
	// Services are part E's rows (Grupa3): country, VAT ID and amount as
	// the file writes them
	Services []Row
	// Others are the rows of parts C, D and F (goods supplied and acquired,
	// call-off stock), which aga's books do not hold
	Others []Row
}

// Row is a row of the form: the buyer's country and VAT ID, and the amount
// in whole PLN as written; Part names the part of a row outside part E
type Row struct {
	Part                   string
	Country, VATID, Amount string
}

// parts are the groups of the VAT-UE(5) by the part they fill
var parts = map[string]string{"Grupa1": "C", "Grupa2": "D", "Grupa3": "E", "Grupa4": "F"}

// ParseFile reads a VAT-UE(5); a VAT-UEK(5) or another document is an error
// naming it
func ParseFile(data []byte) (File, error) {
	var f File
	dec := xml.NewDecoder(bytes.NewReader(data))
	var path []string
	var text strings.Builder
	var row *Row
	var root xml.Name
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
			if part, ok := parts[t.Name.Local]; ok && len(path) == 3 && path[1] == "PozycjeSzczegolowe" {
				row = &Row{Part: part}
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
			case len(path) == 4 && row != nil:
				// P_Ua, P_Ub, P_Uc in part E; P_Da…, P_Na…, P_Pa… in the others
				switch {
				case strings.HasSuffix(name, "a"):
					row.Country = v
				case strings.HasSuffix(name, "b"):
					row.VATID = v
				case strings.HasSuffix(name, "c"):
					row.Amount = v
				}
			case len(path) == 3 && row != nil && parts[name] != "":
				if row.Part == "E" {
					f.Services = append(f.Services, *row)
				} else {
					f.Others = append(f.Others, *row)
				}
				row = nil
			}
			text.Reset()
			path = path[:len(path)-1]
		}
	}
	switch {
	case root.Local == "":
		return File{}, i18n.Errorf("not an XML file: %v", i18n.T("no element"))
	case root.Space == NamespaceVATUEK:
		return File{}, i18n.Errorf("the file is a VAT-UEK(5), a correction: compare the month's VAT-UE instead")
	case root.Local != "Deklaracja" || root.Space != NamespaceVATUE:
		return File{}, i18n.Errorf("the file is not a VAT-UE(5): its root element is %s of namespace %s", root.Local, root.Space)
	}
	return f, nil
}

// RowDiff is a buyer the two files do not write the same
type RowDiff struct {
	Country, VATID string
	// A and B are the amounts in each file; empty when the buyer is only in
	// the other one
	A, B string
	// OnlyA, OnlyB tell a buyer of one file only
	OnlyA, OnlyB bool
	// Ambiguous is a buyer whose country and VAT ID another row of the other
	// file shares, so it is not matched
	Ambiguous bool
	// Class is formview.Differs, or formview.Different for the same amount
	// written differently, for a buyer in both
	Class formview.Class
}

// Comparison is aga's rows of the month compared with the other file's
type Comparison struct {
	Rows   []RowDiff // the buyers not written the same, aga's order first
	Others []Row     // the other file's rows outside part E
}

// Compare matches aga's rows of the month with the other file's part E by
// country and VAT ID (with or without the country prefix) and weighs the
// amounts
func Compare(aga []books.VATUERow, other File) Comparison {
	key := func(country, id string) string {
		c := strings.ToUpper(strings.TrimSpace(country))
		var b strings.Builder
		for _, r := range id {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(unicode.ToUpper(r))
			}
		}
		return c + "\x00" + strings.TrimPrefix(b.String(), c)
	}
	byKey := map[string][]int{}
	for j, r := range other.Services {
		k := key(r.Country, r.VATID)
		byKey[k] = append(byKey[k], j)
	}
	used := make([]bool, len(other.Services))
	c := Comparison{Others: other.Others}
	for _, r := range aga {
		d := RowDiff{Country: r.Country, VATID: r.VATID, A: r.Amount.StringFixed(0)}
		js := byKey[key(r.Country, r.VATID)]
		switch len(js) {
		case 0:
			d.OnlyA = true
			c.Rows = append(c.Rows, d)
		case 1:
			used[js[0]] = true
			d.B = other.Services[js[0]].Amount
			if d.Class = formview.Weigh(d.A, true, d.B, true, formview.Amount); d.Class != formview.Same {
				c.Rows = append(c.Rows, d)
			}
		default:
			d.Ambiguous = true
			c.Rows = append(c.Rows, d)
			for _, j := range js {
				used[j] = true
				o := other.Services[j]
				c.Rows = append(c.Rows, RowDiff{Country: o.Country, VATID: o.VATID, B: o.Amount, OnlyB: true, Ambiguous: true})
			}
		}
	}
	for j, o := range other.Services {
		if !used[j] {
			c.Rows = append(c.Rows, RowDiff{Country: o.Country, VATID: o.VATID, B: o.Amount, OnlyB: true})
		}
	}
	return c
}

// Summary is the comparison in one line, for the month period
func (c Comparison) Summary(period string) string {
	var onlyA, onlyB, differs, ambiguous, written int
	for _, d := range c.Rows {
		switch {
		case d.Ambiguous:
			ambiguous++
		case d.OnlyA:
			onlyA++
		case d.OnlyB:
			onlyB++
		case d.Class == formview.Differs:
			differs++
		case d.Class == formview.Different:
			written++
		}
	}
	var out []string
	if onlyA > 0 {
		out = append(out, i18n.N("%d buyer(s) only in aga's file", onlyA, onlyA))
	}
	if onlyB > 0 {
		out = append(out, i18n.N("%d buyer(s) only in the other file", onlyB, onlyB))
	}
	if differs > 0 {
		out = append(out, i18n.N("%d buyer(s) differ", differs, differs))
	}
	if ambiguous > 0 {
		out = append(out, i18n.N("%d buyer(s) not matched", ambiguous, ambiguous))
	}
	if n := len(c.Others); n > 0 {
		out = append(out, i18n.N("%d row(s) of other parts, not in aga's books", n, n))
	}
	if len(out) == 0 {
		out = append(out, i18n.T("0 buyers differ"))
	}
	line := i18n.Sprintf("VAT-UE %s: %s", period, strings.Join(out, ", "))
	if written > 0 {
		line += i18n.N("; %d field(s) written differently", written, written)
	}
	return line
}

// Line is one difference, as the terminal prints it; Written marks an amount
// written differently with the same value, which the terminal dims
type Line struct {
	Text    string
	Written bool
}

// Lines are the differences one by one
func (c Comparison) Lines() []Line {
	var out []Line
	for _, d := range c.Rows {
		buyer := d.Country + d.VATID
		switch {
		case d.Ambiguous:
			out = append(out, Line{Text: i18n.Sprintf("buyer %s: another row of the other file has the same country and VAT ID, so it is not matched", buyer)})
		case d.OnlyA:
			out = append(out, Line{Text: i18n.Sprintf("buyer %s: only in aga's file (%s PLN)", buyer, d.A)})
		case d.OnlyB:
			out = append(out, Line{Text: i18n.Sprintf("buyer %s: only in the other file (%s PLN)", buyer, d.B)})
		default:
			text := i18n.Sprintf("buyer %s: aga %s PLN, the other file %s PLN", buyer, d.A, d.B)
			if d.Class == formview.Different {
				text += " " + i18n.T("(written differently)")
			}
			out = append(out, Line{Text: text, Written: d.Class == formview.Different})
		}
	}
	for _, o := range c.Others {
		out = append(out, Line{Text: i18n.Sprintf("part %s, %s%s: in the other file only; aga's books hold services (part E)", o.Part, o.Country, o.VATID)})
	}
	return out
}

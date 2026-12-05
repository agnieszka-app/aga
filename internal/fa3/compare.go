package fa3

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// Leaf is an element of an FA(3) invoice that holds a value: its path under
// Faktura, a repeating element with its position from 1
// (Fa/FaWiersz[2]/P_7), and its value as xsd:token
type Leaf struct {
	Path  string
	Value string
}

// repeating are the elements FA(3) lets repeat (maxOccurs above 1 in
// schemas/fa3/schemat.xsd); they always carry their position, so two
// invoices name the same element alike however many of it each holds
var repeating = map[string]bool{
	"Akapit": true, "BlokDanych": true, "DaneFaKorygowanej": true, "DaneKontaktowe": true,
	"DodatkowyOpis": true, "FaWiersz": true, "FakturaZaliczkowa": true, "Informacje": true,
	"Kol": true, "MetaDane": true, "NowySrodekTransportu": true, "NrPartiiTowaru": true,
	"Obciazenia": true, "Odliczenia": true, "Podmiot2K": true, "Podmiot3": true,
	"RachunekBankowy": true, "RachunekBankowyFaktora": true, "Rejestry": true, "SKom": true,
	"TMetaDane": true, "Tabela": true, "TerminPlatnosci": true, "Transport": true,
	"Umowy": true, "WKom": true, "WZ": true, "Wiersz": true,
	"WysylkaPrzez": true, "ZaliczkaCzesciowa": true, "Zamowienia": true, "ZamowienieWiersz": true,
	"ZaplataCzesciowa": true,
}

// Leaves reads an FA(3) invoice into the elements that hold a value, in
// document order. It fails on XML that is not well-formed, an element outside
// the FA(3) namespace, or a document that is no Faktura
func Leaves(data []byte) ([]Leaf, error) {
	type frame struct {
		segment  string
		counts   map[string]int
		children bool
		text     strings.Builder
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*frame
	var out []Leaf
	root := false
	path := func() string {
		segs := make([]string, 0, len(stack))
		for _, f := range stack[1:] {
			segs = append(segs, f.segment)
		}
		return strings.Join(segs, "/")
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, i18n.Errorf("read the FA(3) XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if len(stack) == 0 {
				if name != "Faktura" {
					return nil, i18n.Errorf("the XML is a %s, not an FA(3) invoice", name)
				}
				root = true
			}
			segment := name
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = true
				if repeating[name] {
					parent.counts[name]++
					segment = name + "[" + strconv.Itoa(parent.counts[name]) + "]"
				}
			}
			stack = append(stack, &frame{segment: segment, counts: map[string]int{}})
			if t.Name.Space != Namespace {
				full := "Faktura"
				if p := path(); p != "" {
					full += "/" + p
				}
				return nil, i18n.Errorf("%s: element in namespace %q, expected the FA(3) namespace %s", full, t.Name.Space, Namespace)
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.EndElement:
			f := stack[len(stack)-1]
			if len(stack) > 1 && !f.children {
				out = append(out, Leaf{Path: path(), Value: token(f.text.String())})
			}
			stack = stack[:len(stack)-1]
		}
	}
	if !root {
		return nil, i18n.Errorf("read the FA(3) XML: %w", io.ErrUnexpectedEOF)
	}
	return out, nil
}

// ignored are the elements two invoices of the same sale differ in by
// nature: when and by which program the XML was made
var ignored = map[string]bool{
	"Naglowek/DataWytworzeniaFa": true,
	"Naglowek/SystemInfo":        true,
}

// FieldDiff is an element both invoices hold with values that are not
// written alike: another value (formview.Differs) or the same one written
// otherwise (formview.Different)
type FieldDiff struct {
	Path       string
	Aga, Other string
	Class      formview.Class
}

// XMLComparison is aga's invoice set against another program's, element by
// element
type XMLComparison struct {
	// Fields are the elements both hold that differ, in aga's order
	Fields []FieldDiff
	// OnlyOther are the elements only the other invoice holds, in its order:
	// what aga's invoice will not carry; OnlyAga the other way round
	OnlyOther, OnlyAga []Leaf
}

// CompareXML sets aga's FA(3) invoice against another's, element by
// element: values weighed by their kind (KindOf), the time and the program
// that made each XML left out
func CompareXML(aga, other []byte) (XMLComparison, error) {
	a, err := Leaves(aga)
	if err != nil {
		return XMLComparison{}, err
	}
	b, err := Leaves(other)
	if err != nil {
		return XMLComparison{}, err
	}
	inA, inB := values(a), values(b)
	var c XMLComparison
	for _, l := range a {
		if ignored[l.Path] {
			continue
		}
		v, ok := inB[l.Path]
		if !ok {
			c.OnlyAga = append(c.OnlyAga, l)
			continue
		}
		if cl := formview.Weigh(l.Value, true, v, true, KindOf(l.Path)); cl != formview.Same {
			c.Fields = append(c.Fields, FieldDiff{Path: l.Path, Aga: l.Value, Other: v, Class: cl})
		}
	}
	for _, l := range b {
		if _, ok := inA[l.Path]; !ok && !ignored[l.Path] {
			c.OnlyOther = append(c.OnlyOther, l)
		}
	}
	return c, nil
}

// values are the leaves by path, the first of a path that occurs twice
func values(ls []Leaf) map[string]string {
	m := make(map[string]string, len(ls))
	for _, l := range ls {
		if _, ok := m[l.Path]; !ok {
			m[l.Path] = l.Value
		}
	}
	return m
}

// differ counts the fields with another value, written counts those with
// the same value written otherwise
func (c XMLComparison) counts() (differ, written int) {
	for _, f := range c.Fields {
		if f.Class == formview.Different {
			written++
		} else {
			differ++
		}
	}
	return differ, written
}

// Match reports whether the invoices say the same, written alike or not
func (c XMLComparison) Match() bool {
	differ, _ := c.counts()
	return differ == 0 && len(c.OnlyOther) == 0 && len(c.OnlyAga) == 0
}

// Summary is the comparison in one line, for the invoice number
func (c XMLComparison) Summary(number string) string {
	differ, written := c.counts()
	var parts []string
	parts = appendIf(parts, differ, i18n.N("%d field(s) differ", differ, differ))
	parts = appendIf(parts, len(c.OnlyOther), i18n.N("%d element(s) only in the other invoice", len(c.OnlyOther), len(c.OnlyOther)))
	parts = appendIf(parts, len(c.OnlyAga), i18n.N("%d element(s) only in aga's invoice", len(c.OnlyAga), len(c.OnlyAga)))
	if len(parts) == 0 {
		parts = append(parts, i18n.T("the invoices match"))
	}
	line := "FA(3) " + number + ": " + strings.Join(parts, ", ")
	if written > 0 {
		line += i18n.N("; %d field(s) written differently", written, written)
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

// CompareLine is one line of a comparison; Written marks the same value
// written otherwise, which a terminal dims
type CompareLine struct {
	Text    string
	Written bool
}

// Lines are the differences one by one: the fields both invoices hold, then
// what only the other invoice holds, then what only aga's does; an element
// aga writes is named with its label
func (c XMLComparison) Lines() []CompareLine {
	var out []CompareLine
	for _, f := range c.Fields {
		text := i18n.Sprintf("%s: aga %s, the other invoice %s", named(f.Path), orNone(f.Aga), orNone(f.Other))
		if f.Class == formview.Different {
			text += " " + i18n.T("(written differently)")
		}
		out = append(out, CompareLine{Text: text, Written: f.Class == formview.Different})
	}
	for _, l := range c.OnlyOther {
		out = append(out, CompareLine{Text: onlyLine(l, i18n.T("only in the other invoice"))})
	}
	for _, l := range c.OnlyAga {
		out = append(out, CompareLine{Text: onlyLine(l, i18n.T("only in aga's invoice"))})
	}
	return out
}

// named is a path with the label of an element aga writes
func named(path string) string {
	if label := Label(path); label != "" {
		return path + " (" + label + ")"
	}
	return path
}

func onlyLine(l Leaf, where string) string {
	if l.Value == "" {
		return named(l.Path) + ": " + where
	}
	return named(l.Path) + ": " + where + ", " + l.Value
}

func orNone(s string) string {
	if s == "" {
		return i18n.T("none")
	}
	return s
}

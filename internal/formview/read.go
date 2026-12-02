// Package formview shows a declaration file as its official form: it reads
// the file into documents of fields, draws each document on its form's layout
// as HTML, and compares two files field by field. It reads KEDU files (ZUS DRA,
// ZUS RCA, ZUS DRA cz. II) from any program, aga's and others'.
package formview

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/kedu"
)

// the documents aga shows; a file with any other is refused
const (
	DocDRA  = "ZUSDRA"
	DocRCA  = "ZUSRCA"
	DocDRA2 = "ZUSDRA2"
)

// File is a declaration file read into fields
type File struct {
	Name      string     // the file name, as the page and a comparison name it
	Namespace string     // the KEDU namespace, which picks the layouts
	Header    []Field    // naglowek.KEDU: shown, never compared
	Docs      []Document // in file order, from the root or from its zestaw wrappers
}

// Mapped reports whether aga has the layouts of f's namespace; another
// namespace is shown as raw fields
func (f File) Mapped() bool { return f.Namespace == kedu.Namespace }

// HeaderValue is the header field at key, "" when the file has none
func (f File) HeaderValue(key string) string { return value(f.Header, key) }

// Document is one document of the file: ZUSDRA, ZUSRCA, ZUSDRA2
type Document struct {
	Name string
	// Period is what its identifier names, for matching: a month (DRA, RCA)
	// or a year (DRA2)
	Period string
	// Fields are in file order, keyed by their path inside the document;
	// attributes and the program's metadata are left out
	Fields []Field
	// Reports are an RCA's III blocks, one per insured person and title,
	// however the file packs them
	Reports []Report
}

// Value is the document's field at key, "" when it has none
func (d Document) Value(key string) string { return value(d.Fields, key) }

// Report is one III block of an RCA
type Report struct {
	Index  int     // its place among the document's III blocks, from 1
	Fields []Field // keyed III/A/p4 …, whatever its place
}

// Value is the report's field at key, "" when it has none
func (r Report) Value(key string) string { return value(r.Fields, key) }

// Field is one value, keyed by its path inside the document: I/p2/p1, IV/p29,
// III/B/p4; a block repeated in one parent is keyed III#2/… from its second
// occurrence; the value is the file's text, trimmed
type Field struct{ Key, Value string }

func value(fields []Field, key string) string {
	for _, f := range fields {
		if f.Key == key {
			return f.Value
		}
	}
	return ""
}

// shown are the documents aga has forms for
var shown = []string{DocDRA, DocRCA, DocDRA2}

// envelope are the KEDU elements around the documents, never read as fields
var envelope = []string{"cechy.KEDU", "stopka.KEDU", "identyfikacja.PL", "cechy.zestawu", "stopka.ZDP"}

// Read reads a KEDU file into documents of fields. It refuses a file that is
// not KEDU and one holding a document aga has no form for, naming them; a
// namespace other than KEDU 5.7's is read with a warning
func Read(name string, data []byte) (File, []i18n.Msg, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	root, err := nextStart(d)
	if err != nil {
		return File{}, nil, i18n.Errorf("%s is not an XML file: %v", name, err)
	}
	if root.Name.Local != "KEDU" {
		return File{}, nil, i18n.Errorf("%s is not a KEDU file: its root is %s", name, root.Name.Local)
	}
	f := File{Name: name, Namespace: root.Name.Space}
	var warnings []i18n.Msg
	if !f.Mapped() {
		warnings = append(warnings, i18n.M("%s is in the namespace %s, not KEDU 5.7's: aga shows its fields as they are, without the form", name, root.Name.Space))
	}
	r := reader{ns: f.Namespace}
	var other []string
	if err := r.children(d, func(e xml.StartElement) error {
		return r.top(d, e, &f, &other)
	}); err != nil {
		return File{}, nil, i18n.Errorf("read %s: %v", name, err)
	}
	if len(other) > 0 {
		return File{}, nil, i18n.Errorf("%s holds %s, which aga does not show: only ZUSDRA, ZUSRCA and ZUSDRA2", name, strings.Join(other, ", "))
	}
	if len(f.Docs) == 0 {
		return File{}, nil, i18n.Errorf("%s holds no ZUSDRA, ZUSRCA or ZUSDRA2", name)
	}
	return f, warnings, nil
}

// reader walks one file's elements in its KEDU namespace
type reader struct{ ns string }

// top reads one element under the root or under a zestaw
func (r reader) top(d *xml.Decoder, e xml.StartElement, f *File, other *[]string) error {
	switch n := e.Name.Local; {
	case e.Name.Space != r.ns:
		return d.Skip() // a signature, or another schema's element
	case n == "naglowek.KEDU":
		fields, err := r.fields(d)
		f.Header = append(f.Header, fields...)
		return err
	case slices.Contains(envelope, n):
		return d.Skip()
	case n == "zestaw":
		return r.children(d, func(e xml.StartElement) error { return r.top(d, e, f, other) })
	case slices.Contains(shown, n):
		doc, err := r.document(d, n)
		if err != nil {
			return err
		}
		f.Docs = append(f.Docs, doc)
		return nil
	default:
		if !slices.Contains(*other, n) {
			*other = append(*other, n)
		}
		return d.Skip()
	}
}

// document reads one document's fields, and an RCA's reports
func (r reader) document(d *xml.Decoder, name string) (Document, error) {
	fields, err := r.fields(d)
	if err != nil {
		return Document{}, err
	}
	doc := Document{Name: name, Fields: fields}
	switch name {
	case DocDRA:
		doc.Period = doc.Value("I/p2/p2")
	case DocRCA:
		doc.Period = doc.Value("I/p1/p2")
		doc.Reports = reports(fields)
	case DocDRA2:
		doc.Period = doc.Value("I/p2")
	}
	return doc, nil
}

// reports splits an RCA's fields into its III blocks, each keyed III/…
func reports(fields []Field) []Report {
	var out []Report
	for _, f := range fields {
		block, rest, ok := strings.Cut(f.Key, "/")
		if !ok || (block != "III" && !strings.HasPrefix(block, "III#")) {
			continue
		}
		index := 1
		if n, found := strings.CutPrefix(block, "III#"); found {
			index, _ = strconv.Atoi(n)
		}
		for len(out) < index {
			out = append(out, Report{Index: len(out) + 1})
		}
		out[index-1].Fields = append(out[index-1].Fields, Field{Key: "III/" + rest, Value: f.Value})
	}
	return out
}

// fields reads the children of the element just opened as fields: a leaf is
// a field, an element with children a path
func (r reader) fields(d *xml.Decoder) ([]Field, error) {
	sub, _, _, err := r.element(d, "")
	return sub, err
}

// element reads the element just opened at key: its fields when it has
// children, else its text. The program's metadata (an element whose name has
// a dot, such as identyfikacja.UB) and other namespaces are left out
func (r reader) element(d *xml.Decoder, key string) (fields []Field, text string, leaf bool, err error) {
	var b strings.Builder
	leaf = true
	seen := map[string]int{}
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, "", false, err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.StartElement:
			n := t.Name.Local
			if t.Name.Space != r.ns || strings.Contains(n, ".") {
				if err := d.Skip(); err != nil {
					return nil, "", false, err
				}
				continue
			}
			leaf = false
			seen[n]++
			child := n
			if seen[n] > 1 {
				child += "#" + strconv.Itoa(seen[n])
			}
			if key != "" {
				child = key + "/" + child
			}
			sub, s, isLeaf, err := r.element(d, child)
			if err != nil {
				return nil, "", false, err
			}
			if isLeaf {
				fields = append(fields, Field{Key: child, Value: strings.TrimSpace(s)})
			} else {
				fields = append(fields, sub...)
			}
		case xml.EndElement:
			return fields, b.String(), leaf, nil
		}
	}
}

// children calls each for every child element of the element just opened,
// which each must read to its end, and returns at that element's end
func (r reader) children(d *xml.Decoder, each func(xml.StartElement) error) error {
	for {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if err := each(t); err != nil {
				return err
			}
		case xml.EndElement:
			return nil
		}
	}
}

// nextStart is the first element of the file
func nextStart(d *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return xml.StartElement{}, errors.New("no element")
		}
		if err != nil {
			return xml.StartElement{}, err
		}
		if t, ok := tok.(xml.StartElement); ok {
			return t, nil
		}
	}
}

package fa3

import (
	"encoding/xml"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	fa3schema "github.com/agnieszka-app/aga/schemas/fa3"
)

// xsdNode is any element of an XML schema, kept generic so the walk sees
// every construct the schema uses
type xsdNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []xsdNode  `xml:",any"`
}

func (n xsdNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// schemaWalk collects the element and attribute paths of an FA(3) document
// from schemat.xsd: named and anonymous complex types, sequences, choices
// (every branch), extensions of a named type and attributes. The etd: types
// it imports are simple, so they end a path
type schemaWalk struct {
	t       *testing.T
	complex map[string]xsdNode
	paths   map[string]bool
}

func schemaPaths(t *testing.T) map[string]bool {
	t.Helper()
	data, err := fa3schema.FS.ReadFile(fa3schema.RootFile)
	require.NoError(t, err)
	var root xsdNode
	require.NoError(t, xml.Unmarshal(data, &root))

	w := &schemaWalk{t: t, complex: map[string]xsdNode{}, paths: map[string]bool{}}
	var faktura *xsdNode
	for i, c := range root.Children {
		switch c.XMLName.Local {
		case "complexType":
			w.complex[c.attr("name")] = c
		case "element":
			if c.attr("name") == "Faktura" {
				faktura = &root.Children[i]
			}
		}
	}
	require.NotNil(t, faktura, "schemat.xsd declares no Faktura element")
	w.element(*faktura, "")
	return w.paths
}

func (w *schemaWalk) element(el xsdNode, parent string) {
	require.Empty(w.t, el.attr("ref"), "element references are not walked")
	path := el.attr("name")
	if parent != "" {
		path = parent + "/" + path
	}
	require.Less(w.t, strings.Count(path, "/"), 20, "the walk does not end at %s", path)
	w.paths[path] = true
	for _, c := range el.Children {
		if c.XMLName.Local == "complexType" {
			w.content(c, path)
			return
		}
	}
	if typ, ok := strings.CutPrefix(el.attr("type"), "tns:"); ok {
		if ct, ok := w.complex[typ]; ok {
			w.content(ct, path)
		}
	}
}

// content walks what a complex type, a group or an extension holds
func (w *schemaWalk) content(n xsdNode, path string) {
	for _, c := range n.Children {
		switch c.XMLName.Local {
		case "element":
			w.element(c, path)
		case "sequence", "choice", "all", "complexContent", "simpleContent", "restriction":
			w.content(c, path)
		case "extension":
			if base, ok := strings.CutPrefix(c.attr("base"), "tns:"); ok {
				if ct, ok := w.complex[base]; ok {
					w.content(ct, path)
				}
			}
			w.content(c, path)
		case "attribute":
			w.paths[path+"/@"+c.attr("name")] = true
		case "annotation", "documentation", "simpleType", "enumeration", "pattern",
			"minLength", "maxLength", "totalDigits", "fractionDigits", "minInclusive", "maxInclusive",
			"minExclusive", "maxExclusive", "length", "whiteSpace":
		default:
			w.t.Fatalf("%s: the walk does not know xsd:%s", path, c.XMLName.Local)
		}
	}
}

// every element and attribute of the schema has a label, through its own path
// or a refused or ignored one above it, and every label names a schema path:
// ReadSale never drops an element unseen
func TestSaleLabelsCoverTheSchema(t *testing.T) {
	paths := schemaPaths(t)
	require.Greater(t, len(paths), 400, "the walk found too few paths")

	var unlabelled, unknown []string
	for p := range paths {
		if _, ok := saleLabelOf(p); !ok {
			unlabelled = append(unlabelled, p)
		}
	}
	for p := range saleLabels {
		if !paths[p] {
			unknown = append(unknown, p)
		}
	}
	sort.Strings(unlabelled)
	sort.Strings(unknown)
	assert.Empty(t, unlabelled, "schema paths without a label")
	assert.Empty(t, unknown, "labels for paths the schema lacks")
}

// a read label covers its own path only; refused and ignored ones cover what
// is under them
func TestSaleLabelOf(t *testing.T) {
	l, ok := saleLabelOf("Faktura/Stopka/Informacje/StopkaFaktury")
	require.True(t, ok)
	assert.Equal(t, saleShown, l.kind)

	l, ok = saleLabelOf("Faktura/Fa/Rozliczenie/Obciazenia/Kwota")
	require.True(t, ok)
	assert.Equal(t, saleRefused, l.kind)
	assert.Equal(t, reasonSettlement, l.reason)

	l, ok = saleLabelOf("Faktura/Podmiot3/Rola")
	require.True(t, ok)
	assert.Equal(t, saleRead, l.kind)
	l, ok = saleLabelOf("Faktura/Podmiot3/Udzial")
	require.True(t, ok)
	assert.Equal(t, saleShown, l.kind)

	l, ok = saleLabelOf("Faktura/Zalacznik/BlokDanych/Tabela/TNaglowek/Kol/@Typ")
	require.True(t, ok)
	assert.Equal(t, saleShown, l.kind)

	_, ok = saleLabelOf("Faktura/Fa/Adnotacje/Zwolnienie/Unknown")
	assert.False(t, ok, "a read parent does not cover an element under it")
	_, ok = saleLabelOf("Faktura/Fa/Unknown")
	assert.False(t, ok)
}

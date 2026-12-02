package formview

import (
	"encoding/xml"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/kedu"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// xsdLeaves are the leaf paths of complex type name in the KEDU 5.7 schema,
// the program's metadata (names with a dot) left out
func xsdLeaves(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile("../../schemas/kedu57/kedu.xsd")
	require.NoError(t, err)
	type element struct {
		Name string `xml:"name,attr"`
		Type string `xml:"type,attr"`
	}
	type complexType struct {
		Name     string    `xml:"name,attr"`
		Elements []element `xml:"sequence>element"`
	}
	var schema struct {
		Types []complexType `xml:"complexType"`
	}
	require.NoError(t, xml.Unmarshal(data, &schema))
	types := map[string]complexType{}
	for _, c := range schema.Types {
		types[c.Name] = c
	}
	var out []string
	var walk func(typ, prefix string)
	walk = func(typ, prefix string) {
		for _, e := range types[typ].Elements {
			if e.Name == "" || strings.Contains(e.Name, ".") {
				continue
			}
			path := e.Name
			if prefix != "" {
				path = prefix + "/" + e.Name
			}
			if c, ok := types[e.Type]; ok && len(c.Elements) > 0 {
				walk(e.Type, path)
				continue
			}
			out = append(out, path)
		}
	}
	walk(name, "")
	require.NotEmpty(t, out, name)
	return out
}

// layoutKeys are the field keys a layout's boxes show
func layoutKeys(l *Layout) []string {
	var out []string
	for _, b := range l.boxes() {
		for _, p := range b.Parts {
			out = append(out, p.Key)
		}
	}
	return out
}

// every field of the schema type has a box, or a reason on skip, and every
// box shows a field of the schema
func checkCoverage(t *testing.T, doc, xsdType string, skip map[string]string) {
	t.Helper()
	l := layoutFor(kedu.Namespace, doc)
	require.NotNil(t, l, doc)
	leaves := xsdLeaves(t, xsdType)
	keys := layoutKeys(l)
	for _, leaf := range leaves {
		if _, skipped := skip[leaf]; !skipped {
			assert.Contains(t, keys, leaf, "%s: the schema's %s has no box", doc, leaf)
		}
	}
	for _, k := range keys {
		assert.Contains(t, leaves, k, "%s: box %s shows no field of the schema", doc, k)
	}
	for k := range skip {
		assert.Contains(t, leaves, k, "%s: skipped %s is not in the schema", doc, k)
	}
}

func TestLayout_DRACoverage(t *testing.T) {
	checkCoverage(t, DocDRA, "t_DRA", nil)
}

// a layout's boxes: keys used once, every box numbered and labelled, rows of
// at most 12 columns, tables with a cell per column
func checkLayout(t *testing.T, l *Layout) {
	t.Helper()
	seen := map[string]bool{}
	for _, b := range l.boxes() {
		assert.NotEmpty(t, b.No, "%s: a box without a number", l.Symbol)
		for _, p := range b.Parts {
			assert.False(t, seen[p.Key], "%s: %s shown twice", l.Symbol, p.Key)
			seen[p.Key] = true
		}
	}
	for _, pg := range l.Pages {
		for _, bl := range pg.Blocks {
			assert.NotEmpty(t, bl.Title)
			for _, it := range bl.Items {
				span := 0
				for _, x := range it.Boxes {
					assert.NotEmpty(t, x.Label, "%s %s %s: no label", l.Symbol, bl.Key, x.No)
					assert.True(t, x.Span >= 1 && x.Span <= 12, "%s %s %s: span %d", l.Symbol, bl.Key, x.No, x.Span)
					span += x.Span
				}
				assert.LessOrEqual(t, span, 12, "%s %s: a row wider than the page", l.Symbol, bl.Key)
				if it.Table != nil {
					for _, r := range it.Table.Rows {
						assert.Len(t, r.Cells, len(it.Table.Columns), "%s %s: %s", l.Symbol, bl.Key, r.Label)
					}
				}
			}
		}
	}
}

func TestLayout_DRA(t *testing.T) {
	l := layoutFor(kedu.Namespace, DocDRA)
	require.NotNil(t, l)
	checkLayout(t, l)
	assert.Len(t, l.Pages, 4, "the form has four pages")
	// the form's order: a block's fields ascend within it
	var order []string
	for _, k := range layoutKeys(l) {
		block, _, _ := strings.Cut(k, "/")
		if len(order) == 0 || order[len(order)-1] != block {
			order = append(order, block)
		}
	}
	assert.Equal(t, []string{"I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI", "XII", "XIII"}, order)
	assert.True(t, slices.ContainsFunc(l.boxes(), func(b Box) bool { return b.No == "02" && len(b.Parts) == 2 }), "the identifier I 02 is one box")
}

func TestLayout_RCACoverage(t *testing.T) {
	checkCoverage(t, DocRCA, "t_RCA", nil)
}

func TestLayout_RCA(t *testing.T) {
	l := layoutFor(kedu.Namespace, DocRCA)
	require.NotNil(t, l)
	checkLayout(t, l)
	assert.Len(t, l.Pages, 3, "the form has three pages")
	for _, pg := range l.Pages {
		for _, b := range pg.Blocks {
			assert.Equal(t, strings.HasPrefix(b.Key, "III/"), b.Repeated, "%s: the insured person's blocks repeat, and only they", b.Key)
		}
	}
}

func TestLayout_DRA2(t *testing.T) {
	checkCoverage(t, DocDRA2, "t_DRR2", nil)
	l := layoutFor(kedu.Namespace, DocDRA2)
	require.NotNil(t, l)
	checkLayout(t, l)
	assert.Len(t, l.Pages, 1, "the form has one page")
}

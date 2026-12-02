package formview

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassify(t *testing.T) {
	for _, tt := range []struct {
		name string
		x    string
		inA  bool
		y    string
		inB  bool
		kind Kind
		want Class
	}{
		{"the same amount", "1.00", true, "1.00", true, Amount, Same},
		{"0.00 against none", "0.00", true, "", false, Amount, Different},
		{"none against 0", "", false, "0", true, Amount, Different},
		{"100.0 against 100.00", "100.0", true, "100.00", true, Amount, Different},
		{"another amount", "41250.00", true, "41200.00", true, Amount, Differs},
		{"an amount against none", "5.00", true, "", false, Amount, Differs},
		{"no amount", "12a", true, "12", true, Amount, Differs},
		{"no amount, the same text", "12a", true, "12a", true, Amount, Same},
		{"a count of 0 against none", "0", true, "", false, Count, Different},
		{"another case", "Kowalski", true, "KOWALSKI", true, Text, Different},
		{"spaces around", " JAN ", true, "JAN", true, Text, Different},
		{"another name", "JAN", true, "JANUSZ", true, Text, Differs},
		{"empty against none", "", true, "", false, Text, Different},
		{"a code", "0510", true, "0570", true, Code, Differs},
		{"true against 1", "true", true, "1", true, Tick, Different},
		{"false against none", "false", true, "", false, Tick, Different},
		{"ticked against none", "true", true, "", false, Tick, Differs},
		{"a tick that is none", "yes", true, "1", true, Tick, Differs},
		{"the same date", "2026-05-01", true, "2026-05-01", true, Date, Same},
		{"another date", "2026-05-01", true, "2026-05-02", true, Date, Differs},
		{"a date against none", "2026-05-01", true, "", false, Date, Differs},
		{"a month", "2026-05", true, "2026-06", true, Month, Differs},
	} {
		assert.Equal(t, tt.want, classify(tt.x, tt.inA, tt.y, tt.inB, tt.kind), tt.name)
	}
}

// aga's file against one in ePłatnik's layout: the zeros and XI 12 written
// differently, XI 13 another value
func TestCompare_EPlatnikStyle(t *testing.T) {
	c := Compare(readFile(t, "../kedu/testdata/full.xml"), readFile(t, "testdata/eplatnik-style.xml"))
	assert.True(t, c.Typed)
	require.Len(t, c.Pairs, 1)
	p := c.Pairs[0]
	require.NotNil(t, p.A)
	require.NotNil(t, p.B)
	assert.Equal(t, Differs, p.Classes["XI/p13"])
	assert.Equal(t, Different, p.Classes["XI/p12"])
	assert.Equal(t, Different, p.Classes["IV/p7"])
	assert.Equal(t, Different, p.Classes["VIII/p1"])
	assert.Equal(t, Same, p.Classes["II/p1"])
	assert.Equal(t, 1, p.Differ)
	assert.Equal(t, 38, p.Written)
	assert.Equal(t, []string{"ZUSDRA 05 2026: 1 field(s) differ, 38 written differently"}, c.Summary())

	// and the other way round
	c = Compare(readFile(t, "testdata/eplatnik-style.xml"), readFile(t, "../kedu/testdata/full.xml"))
	assert.Equal(t, 1, c.Pairs[0].Differ)
	assert.Equal(t, 38, c.Pairs[0].Written)
}

// splitRCA is f with its RCA's reports packed one per document
func splitRCA(f File) File {
	out := f
	out.Docs = nil
	for _, d := range f.Docs {
		if d.Name != DocRCA {
			out.Docs = append(out.Docs, d)
			continue
		}
		for _, r := range d.Reports {
			one := reportDocument(d, r.Index)
			out.Docs = append(out.Docs, one)
		}
	}
	return out
}

// reports are matched one by one, however the files pack them and in any
// order
func TestCompare_ReportsRepacked(t *testing.T) {
	a := readFile(t, "../../schemas/kedu57/testdata/DRA_RCA.xml")
	b := splitRCA(a)
	b.Name = "split.xml"
	require.Len(t, b.Docs, 3)
	c := Compare(a, b)
	require.Len(t, c.Pairs, 3)
	for _, p := range c.Pairs {
		require.NotNil(t, p.A)
		require.NotNil(t, p.B)
		assert.Zero(t, p.Differ, p.A.Label)
	}
	assert.Equal(t, 1, c.Pairs[1].A.Report)
	assert.Equal(t, 1, c.Pairs[1].B.Doc)
	assert.Equal(t, 2, c.Pairs[2].A.Report)
	assert.Equal(t, 2, c.Pairs[2].B.Doc)

	// the reports in the other order
	b.Docs[1], b.Docs[2] = b.Docs[2], b.Docs[1]
	c = Compare(a, b)
	assert.Equal(t, 2, c.Pairs[1].B.Doc, "report 1 matches the document now second")
	for _, p := range c.Pairs {
		assert.Zero(t, p.Differ)
	}
}

// withReportField is f with field key of report index of document doc set
// to v
func withReportField(f File, doc, index int, key, v string) File {
	out := f
	out.Docs = append([]Document(nil), f.Docs...)
	d := out.Docs[doc]
	d.Reports = append([]Report(nil), d.Reports...)
	r := d.Reports[index-1]
	r.Fields = append([]Field(nil), r.Fields...)
	for i := range r.Fields {
		if r.Fields[i].Key == key {
			r.Fields[i].Value = v
		}
	}
	d.Reports[index-1] = r
	out.Docs[doc] = d
	return out
}

func TestCompare_Matching(t *testing.T) {
	a := readFile(t, "../../schemas/kedu57/testdata/DRA_RCA.xml")

	// a title code that differs in its last two digits is another key; the
	// one report left on each side is matched all the same
	b := withReportField(a, 1, 2, "III/B/p1/p2", "1")
	b.Name = "b.xml"
	c := Compare(a, b)
	require.Len(t, c.Pairs, 3)
	assert.Equal(t, Differs, c.Pairs[2].Classes["III/B/p1/p2"])
	assert.Equal(t, 1, c.Pairs[2].Differ)

	// two reports with the same key in one file are not matched
	b = withReportField(a, 1, 2, "III/A/p4", "70010177771")
	b = withReportField(b, 1, 2, "III/A/p1", "TESTOWSKI")
	b.Name = "b.xml"
	c = Compare(a, b)
	var ambiguous []string
	for _, p := range c.Pairs {
		if p.Ambiguous {
			u := p.A
			if u == nil {
				u = p.B
			}
			ambiguous = append(ambiguous, u.Label)
		}
	}
	assert.Len(t, ambiguous, 3, "a's report and b's two reports of that key")
	summary := strings.Join(c.Summary(), "\n")
	assert.Contains(t, summary, "ZUSRCA 01 2022, 0110 0 0, P 70010177771 in b.xml: another of its file has the same document, period, payer and insured person, so it is not matched")

	// a document only in one file
	a2 := a
	a2.Docs = a.Docs[:1]
	c = Compare(a2, a)
	require.Len(t, c.Pairs, 3)
	assert.Nil(t, c.Pairs[1].A)
	assert.Equal(t, "ZUSRCA 01 2022, 0110 0 0, P 70010177771: only in DRA_RCA.xml", c.Summary()[1])
}

// files of another namespace compare as text: no typed comparison
func TestCompare_Raw(t *testing.T) {
	a := File{Name: "a.xml", Namespace: "http://www.zus.pl/2022/KEDU_5_5", Docs: []Document{{Name: DocDRA, Period: "2022-01",
		Fields: []Field{{"I/p2/p2", "2022-01"}, {"IV/p1", "0.00"}, {"IV/p2", "1.0"}}}}}
	b := a
	b.Name = "b.xml"
	b.Docs = []Document{{Name: DocDRA, Period: "2022-01", Fields: []Field{{"I/p2/p2", "2022-01"}, {"IV/p2", "1.00"}}}}
	c := Compare(a, b)
	assert.False(t, c.Typed)
	require.Len(t, c.Pairs, 1)
	assert.Equal(t, Differs, c.Pairs[0].Classes["IV/p1"], "0.00 against none is text that differs")
	assert.Equal(t, Differs, c.Pairs[0].Classes["IV/p2"])
}

// the comparison page: file A's boxes marked, B's values beneath them, a
// field only B has shown too
func TestRenderComparison(t *testing.T) {
	a := readFile(t, "../kedu/testdata/full.xml")
	b := readFile(t, "testdata/eplatnik-style.xml")
	b.Docs[0].Fields = append(b.Docs[0].Fields, Field{"IX/p9", "7.00"})
	c := Compare(a, b)
	page, err := RenderComparison(c, Options{Version: "test"})
	require.NoError(t, err)
	golden(t, "compare.html", page)
	s := string(page)
	nbsp := func(s string) string { return strings.ReplaceAll(s, "~", "\u00a0") }
	assert.Contains(t, s, nbsp(`<div class="box s12 differs"><span class="no">13.</span><span class="label">Suma przychodów w bieżącym roku kalendarzowym</span><span class="val">41~250,00</span><span class="theirs">eplatnik-style.xml: 41~200,00</span></div>`))
	assert.Contains(t, s, `<code>IX/p9</code>  <span class="was">(eplatnik-style.xml: 7.00)</span>`, "a field only B has")
	assert.Contains(t, s, "ZUSDRA 05 2026: 2 field(s) differ, 38 written differently")
	assert.Contains(t, s, "Przykladowy producent ePłatnik 1.10", "the other file's program")
}

// a unit only in B is drawn after A's documents, named so
func TestRenderComparison_OnlyInB(t *testing.T) {
	b := readFile(t, "../../schemas/kedu57/testdata/DRA_RCA.xml")
	a := b
	a.Name = "a.xml"
	a.Docs = b.Docs[:1]
	c := Compare(a, b)
	v, err := RenderComparison(c, Options{})
	require.NoError(t, err)
	s := string(v)
	assert.Equal(t, 4, strings.Count(s, "only in DRA_RCA.xml"), "the summary line and the note of each report only in B")
	assert.Contains(t, s, `id="only-2"`)
	assert.Contains(t, s, `id="only-3"`)
}

package formview

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite the golden pages in testdata")

// golden compares got with testdata/name, or rewrites it with -update
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := "testdata/" + name
	if *update {
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "run go test ./internal/formview -update to write it")
	assert.Equal(t, string(want), string(got), "the page changed: check it, then go test ./internal/formview -update")
}

// testNS is a namespace only these tests have layouts for
const testNS = "urn:aga:test"

func init() {
	register(&Layout{Doc: "ZUSTEST", Namespace: testNS, Symbol: "ZUS TEST", Name: "FORMULARZ", Pages: []Page{
		{Blocks: []Block{
			{Key: "I", Title: "I. DANE ORGANIZACYJNE", Items: []Item{row(
				composite("02", "Identyfikator", 6, "", Part{"I/p2/p1", Code}, Part{"I/p2/p2", Month}),
				field("03", "Data", 6, "I/p3", Date))}},
			{Key: "IV", Title: "IV. SKŁADKI", Items: []Item{heading("Ubezpieczenie"), {Table: &Table{
				Columns: []string{"emerytalne", "rentowe"},
				Rows: []TableRow{{Label: "ubezpieczony", Cells: []Box{
					field("01", "", 1, "IV/p1", Amount), field("02", "", 1, "IV/p2", Amount)}}},
			}}}},
		}},
		{Blocks: []Block{
			{Key: "IV", Title: "IV. SKŁADKI", Continued: true, Items: []Item{row(field("03", "Razem", 12, "IV/p3", Amount))}},
			{Key: "III/A", Title: "III.A. DANE UBEZPIECZONEGO", Repeated: true, Items: []Item{row(
				field("01", "Nazwisko", 6, "III/A/p1", Text), field("04", "Identyfikator", 6, "III/A/p4", Code))}},
		}},
		{Blocks: []Block{
			{Key: "V", Title: "V. OŚWIADCZENIE", Items: []Item{row(field("01", "Wypełniono", 4, "V/p1", Tick))}},
		}},
	}})
}

func testFile() File {
	d := Document{Name: "ZUSTEST", Fields: []Field{
		{"I/p2/p1", "01"}, {"I/p2/p2", "2026-05"}, {"I/p3", "2026-06-15"}, {"I/p9", "extra"},
		{"IV/p1", "1234.5"}, {"IV/p2", "x1"}, {"IV/p3", "-1234567.891"},
		{"III/A/p1", "kowalski"}, {"III/A/p4", "90010112349"}, {"III/A/p7", "late"},
		{"III#2/A/p1", "nowak"}, {"III#2/A/p4", "85041201234"},
		{"V/p1", "true"}, {"Z/p1", "nowhere"},
	}}
	d.Reports = reports(d.Fields)
	return File{Name: "test.xml", Namespace: testNS, Docs: []Document{d},
		Header: []Field{{"program/producent", "Producer"}, {"program/symbol", "Tool"}, {"program/wersja", "1.0"}, {"data_utworzenia_KEDU", "2026-06-16"}}}
}

func boxValue(v viewDoc, title, no string) string {
	for _, p := range v.Pages {
		for _, b := range p.Blocks {
			if b.Title != title {
				continue
			}
			for _, it := range b.Items {
				for _, x := range it.Boxes {
					if x.No == no {
						return x.Value
					}
				}
				if it.Table != nil {
					for _, r := range it.Table.Rows {
						for _, x := range r.Cells {
							if x.No == no {
								return x.Value
							}
						}
					}
				}
			}
		}
	}
	return "<no box>"
}

func TestRender_Layout(t *testing.T) {
	v := viewOf(testFile(), Options{Version: "1.2.3", Notes: []string{"a warning"}})
	assert.Equal(t, []viewField{{"file", "test.xml"}, {"program", "Producer Tool 1.0"}, {"created", "16-06-2026"},
		{"namespace", testNS}, {"shown by", "aga 1.2.3"}}, v.Meta)
	assert.Equal(t, []string{"a warning"}, v.Banner)
	require.Len(t, v.Docs, 1)
	d := v.Docs[0]
	assert.Equal(t, "ZUS TEST FORMULARZ", d.Title)

	// page 1, page 2 with each report's copy of the repeated block, page 3
	require.Len(t, d.Pages, 4)
	assert.Equal(t, "ZUS TEST FORMULARZ, page 1 of 4", d.Pages[0].Caption)
	assert.Equal(t, 2, d.Pages[1].Number)
	assert.Equal(t, "01 05 2026", boxValue(d, "I. DANE ORGANIZACYJNE", "02"), "a composite box")
	assert.Equal(t, "15-06-2026", boxValue(d, "I. DANE ORGANIZACYJNE", "03"))
	assert.Equal(t, "1 234,50", boxValue(d, "IV. SKŁADKI", "01"))
	assert.Equal(t, "x1", boxValue(d, "IV. SKŁADKI", "02"), "an invalid amount stays as the file has it")
	assert.Equal(t, "-1 234 567,89", boxValue(d, "IV. SKŁADKI (continued)", "03"))
	assert.Equal(t, []string{"IV. SKŁADKI (continued)", "III.A. DANE UBEZPIECZONEGO, report 1"}, titles(d.Pages[1]))
	assert.Equal(t, []string{"III.A. DANE UBEZPIECZONEGO, report 2"}, titles(d.Pages[2]))
	assert.Equal(t, "KOWALSKI", boxValue(d, "III.A. DANE UBEZPIECZONEGO, report 1", "01"))
	assert.Equal(t, "85041201234", boxValue(d, "III.A. DANE UBEZPIECZONEGO, report 2", "04"))
	assert.Equal(t, "X", boxValue(d, "V. OŚWIADCZENIE", "01"))

	// what no box shows: in its block, its report's block, or the document's
	assert.Equal(t, []viewOther{{Key: "I/p9", Value: "extra"}}, d.Pages[0].Blocks[0].Other)
	assert.Equal(t, []viewOther{{Key: "III/A/p7", Value: "late"}}, d.Pages[1].Blocks[1].Other)
	assert.Equal(t, []viewOther{{Key: "Z/p1", Value: "nowhere"}}, d.Other)

	page, err := Render(testFile(), Options{Version: "1.2.3", Notes: []string{"a warning <b>"}})
	require.NoError(t, err)
	assert.Contains(t, string(page), "a warning &lt;b&gt;", "the banner is escaped")
	golden(t, "render-test.html", page)
}

func titles(p viewPage) []string {
	var out []string
	for _, b := range p.Blocks {
		out = append(out, b.Title)
	}
	return out
}

// a single report names no report number
func TestRender_OneReport(t *testing.T) {
	f := testFile()
	d := &f.Docs[0]
	var kept []Field
	for _, fl := range d.Fields {
		if !strings.HasPrefix(fl.Key, "III#2") {
			kept = append(kept, fl)
		}
	}
	d.Fields, d.Reports = kept, reports(kept)
	v := viewOf(f, Options{})
	assert.Equal(t, []string{"IV. SKŁADKI (continued)", "III.A. DANE UBEZPIECZONEGO"}, titles(v.Docs[0].Pages[1]))
	assert.Len(t, v.Docs[0].Pages, 3)
	assert.NotContains(t, v.Meta, viewField{"shown by", "aga "})
}

// a document without a layout is shown as raw fields, block by block
func TestRender_Raw(t *testing.T) {
	f := File{Name: "old.xml", Namespace: "http://www.zus.pl/2022/KEDU_5_5", Docs: []Document{{Name: "ZUSDRA",
		Fields: []Field{{"I/p1", "6"}, {"I/p2/p1", "01"}, {"II/p1", "5555555555"}}}}}
	v := viewOf(f, Options{})
	d := v.Docs[0]
	assert.Empty(t, d.Pages)
	assert.Equal(t, []viewRawBlock{
		{Title: "I", Fields: []viewOther{{Key: "I/p1", Value: "6"}, {Key: "I/p2/p1", Value: "01"}}},
		{Title: "II", Fields: []viewOther{{Key: "II/p1", Value: "5555555555"}}},
	}, d.Raw)
	page, err := Render(f, Options{})
	require.NoError(t, err)
	assert.Contains(t, string(page), "fields as the file has them, without the form")
}

func TestFormat(t *testing.T) {
	for _, tt := range []struct {
		v    string
		k    Kind
		want string
	}{
		{"kowalski jan", Text, "KOWALSKI JAN"},
		{"0510", Code, "0510"},
		{"0", Amount, "0,00"},
		{"999.999", Amount, "1 000,00"},
		{"123456", Amount, "123 456,00"},
		{"-0.5", Amount, "-0,50"},
		{"12,5", Amount, "12,5"},
		{"1.67", Rate, "1,67"},
		{"2026-11-06", Date, "06-11-2026"},
		{"06-11-2026", Date, "06-11-2026"},
		{"2026-05", Month, "05 2026"},
		{"2026", Year, "2026"},
		{"true", Tick, "X"},
		{"1", Tick, "X"},
		{"false", Tick, ""},
		{"0", Tick, ""},
		{"maybe", Tick, "maybe"},
		{"", Amount, ""},
	} {
		assert.Equal(t, tt.want, format(tt.v, tt.k), "%q as %d", tt.v, tt.k)
	}
}

// aga's own files on the KEDU 5.7 layouts, as golden pages
func TestRender_KEDUGoldens(t *testing.T) {
	for _, tt := range []struct{ in, out string }{
		{"../kedu/testdata/april-top-up.xml", "dra.html"},
		{"../../schemas/kedu57/testdata/DRA_RCA.xml", "rca.html"},
		{"../kedu/testdata/small-plus-first-month.xml", "dra2.html"},
	} {
		f := readFile(t, tt.in)
		page, err := Render(f, Options{Version: "test"})
		require.NoError(t, err)
		golden(t, tt.out, page)
		v := viewOf(f, Options{})
		for _, d := range v.Docs {
			assert.Empty(t, d.Other, "%s: every field has a box", tt.in)
			assert.Empty(t, d.Raw, tt.in)
			for _, p := range d.Pages {
				for _, b := range p.Blocks {
					assert.Empty(t, b.Other, "%s %s: every field has a box", tt.in, b.Title)
				}
			}
		}
	}
	d := viewOf(readFile(t, "../kedu/testdata/april-top-up.xml"), Options{}).Docs[0]
	assert.Equal(t, "ZUS DRA DEKLARACJA ROZLICZENIOWA", d.Title)
	assert.Len(t, d.Pages, 4)
	assert.Equal(t, "X", boxValue(d, draXIITitle+" (continued)", "21"))
}

// two reports in one RCA are drawn one after the other, each on its own
// pages; a holiday month's two RCA are a document each
func TestRender_RCA(t *testing.T) {
	v := viewOf(readFile(t, "../../schemas/kedu57/testdata/DRA_RCA.xml"), Options{})
	require.Len(t, v.Docs, 2)
	rca := v.Docs[1]
	assert.Equal(t, "ZUS RCA IMIENNY RAPORT MIESIĘCZNY O NALEŻNYCH SKŁADKACH I WYPŁACONYCH ŚWIADCZENIACH", rca.Title)
	// each report on the form's three pages, IV after the last
	require.Len(t, rca.Pages, 6)
	assert.Equal(t, []string{"I. DANE ORGANIZACYJNE", "II. DANE IDENTYFIKACYJNE PŁATNIKA SKŁADEK",
		"III.A. DANE IDENTYFIKACYJNE OSOBY UBEZPIECZONEJ, report 1"}, titles(rca.Pages[0])[:3])
	assert.Equal(t, "III.A. DANE IDENTYFIKACYJNE OSOBY UBEZPIECZONEJ, report 2", titles(rca.Pages[3])[0])
	assert.Equal(t, "IV. OŚWIADCZENIE PŁATNIKA SKŁADEK", titles(rca.Pages[5])[len(rca.Pages[5].Blocks)-1])
	assert.Equal(t, "70010177771", boxValue(rca, "III.A. DANE IDENTYFIKACYJNE OSOBY UBEZPIECZONEJ, report 1", "04"))
	assert.Equal(t, "0110 0 0", boxValue(rca, "III.B. ZESTAWIENIE NALEŻNYCH SKŁADEK NA UBEZPIECZENIA SPOŁECZNE, report 1", "01"))

	v = viewOf(readFile(t, "../kedu/testdata/holiday.xml"), Options{})
	require.Len(t, v.Docs, 3)
	for _, d := range v.Docs[1:] {
		assert.Len(t, d.Pages, 3)
		assert.Empty(t, d.Other)
		assert.Equal(t, "III.A. DANE IDENTYFIKACYJNE OSOBY UBEZPIECZONEJ", titles(d.Pages[0])[2], "one report is not numbered")
	}
	assert.Equal(t, "0514 0 0", boxValue(v.Docs[1], "III.B. ZESTAWIENIE NALEŻNYCH SKŁADEK NA UBEZPIECZENIA SPOŁECZNE", "01"))
}

// a cz. II keyed by a year gets its layout, from aga and from Płatnik
func TestRender_DRA2(t *testing.T) {
	v := viewOf(readFile(t, "../../schemas/kedu57/testdata/DRA2.xml"), Options{})
	require.Len(t, v.Docs, 1)
	d := v.Docs[0]
	assert.Empty(t, d.Raw)
	assert.Empty(t, d.Other)
	assert.Len(t, d.Pages, 1)
	assert.Equal(t, "2023", boxValue(d, "I. DANE ORGANIZACYJNE", "02"))
	assert.Equal(t, "3\u00a0000,00", boxValue(d, "III. PODSTAWA WYMIARU SKŁADEK NA UBEZPIECZENIA EMERYTALNE I RENTOWE", "01"))

	v = viewOf(readFile(t, "../kedu/testdata/small-plus-first-month.xml"), Options{})
	require.Len(t, v.Docs, 2)
	assert.Equal(t, "2027", boxValue(v.Docs[1], "I. DANE ORGANIZACYJNE", "02"))
}

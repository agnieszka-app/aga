package formview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readFile reads a test file through Read, with no warnings
func readFile(t *testing.T, path string) File {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	f, warnings, err := Read(filepath.Base(path), data)
	require.NoError(t, err, path)
	assert.Empty(t, warnings, path)
	return f
}

func names(f File) string {
	var out []string
	for _, d := range f.Docs {
		out = append(out, d.Name)
	}
	return strings.Join(out, " ")
}

// every file aga writes reads back, in its order
func TestRead_Goldens(t *testing.T) {
	paths, err := filepath.Glob("../kedu/testdata/*.xml")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, p := range paths {
		f := readFile(t, p)
		assert.True(t, f.Mapped(), p)
		assert.NotEmpty(t, f.Docs, p)
		assert.Equal(t, "aga", f.HeaderValue("program/symbol"), p)
		for _, d := range f.Docs {
			assert.NotEmpty(t, d.Period, p)
			assert.NotEmpty(t, d.Fields, p)
		}
	}

	f := readFile(t, "../kedu/testdata/full.xml")
	assert.Equal(t, "ZUSDRA", names(f))
	dra := f.Docs[0]
	assert.Equal(t, "2026-05", dra.Period)
	assert.Equal(t, []Field{{"I/p1", "6"}, {"I/p2/p1", "01"}, {"I/p2/p2", "2026-05"}, {"II/p1", "5555555555"}}, dra.Fields[:4])
	assert.Equal(t, "0510", dra.Value("X/p1/p1"))
	assert.Equal(t, "true", dra.Value("XI/p12"))
	assert.Equal(t, "2026-11-06", dra.Value("XIII/p1"))
	assert.Empty(t, dra.Reports)

	f = readFile(t, "../kedu/testdata/holiday.xml")
	assert.Equal(t, "ZUSDRA ZUSRCA ZUSRCA", names(f))
	for _, rca := range f.Docs[1:] {
		require.Len(t, rca.Reports, 1)
		assert.Equal(t, 1, rca.Reports[0].Index)
		assert.Equal(t, "90010112349", rca.Reports[0].Value("III/A/p4"))
		assert.Equal(t, rca.Value("I/p1/p2"), rca.Period)
	}

	f = readFile(t, "../kedu/testdata/small-plus-first-month.xml")
	assert.Equal(t, "ZUSDRA ZUSDRA2", names(f))
	assert.Equal(t, "2027-01", f.Docs[0].Period)
	assert.Equal(t, "2027", f.Docs[1].Period, "a cz. II's identifier names a year")
}

// ZUS's own samples, written by Płatnik: the program's metadata and the
// status attributes are not fields; two III in one RCA are two reports
func TestRead_ZUSSamples(t *testing.T) {
	f := readFile(t, "../../schemas/kedu57/testdata/DRA.xml")
	assert.Equal(t, "ZUSDRA", names(f))
	assert.Equal(t, "2022-02", f.Docs[0].Period, "a 5.7 file for a month before the 2026 forms")
	assert.Equal(t, "Płatnik", f.HeaderValue("program/symbol"))

	f = readFile(t, "../../schemas/kedu57/testdata/DRA2.xml")
	assert.Equal(t, "ZUSDRA2", names(f))
	assert.Equal(t, "2023", f.Docs[0].Period)

	f = readFile(t, "../../schemas/kedu57/testdata/DRA_RCA.xml")
	assert.Equal(t, "ZUSDRA ZUSRCA", names(f))
	assert.Equal(t, "2026-04-01", f.HeaderValue("data_utworzenia_KEDU"))
	rca := f.Docs[1]
	require.Len(t, rca.Reports, 2)
	assert.Equal(t, 2, rca.Reports[1].Index)
	assert.Equal(t, "70010177771", rca.Reports[0].Value("III/A/p4"))
	assert.Equal(t, "0110", rca.Reports[0].Value("III/B/p1/p1"))
	assert.NotEmpty(t, rca.Value("III#2/A/p4"), "the second III keeps its place in the document")
	assert.Equal(t, rca.Value("III#2/A/p4"), rca.Reports[1].Value("III/A/p4"))
	for _, d := range f.Docs {
		for _, fl := range d.Fields {
			assert.NotContains(t, fl.Key, "identyfikacja", "metadata is no field")
			assert.NotContains(t, fl.Key, "status", "attributes are no fields")
		}
	}
}

// a file in ePłatnik's layout: its zeros are fields like any other
func TestRead_EPlatnikStyle(t *testing.T) {
	f := readFile(t, "testdata/eplatnik-style.xml")
	assert.Equal(t, "ZUSDRA", names(f))
	d := f.Docs[0]
	assert.Equal(t, "0.00", d.Value("IV/p7"))
	assert.Equal(t, "1", d.Value("XI/p12"))
	assert.Equal(t, "", f.HeaderValue("data_utworzenia_KEDU"))
	assert.Equal(t, "ePłatnik", f.HeaderValue("program/symbol"))
}

const kedu57 = `<KEDU xmlns="http://www.zus.pl/2026/KEDU_5_7" wersja_schematu="1"><naglowek.KEDU><program><symbol>x</symbol></program></naglowek.KEDU>`

func TestRead_Envelope(t *testing.T) {
	// documents inside zestaw wrappers, a signature, another namespace's element
	data := kedu57 + `<zestaw id_zestawu="1"><identyfikacja.PL><id_PL_ZUS_status>B</id_PL_ZUS_status></identyfikacja.PL>` +
		`<ZUSDRA id_dokumentu="1"><I><p2><p1>01</p1><p2>2026-05</p2></p2></I><II xmlns:o="urn:other"><p1>5555555555</p1><o:note>x</o:note></II></ZUSDRA></zestaw>` +
		`<zestaw id_zestawu="2"><ZUSDRA2 id_dokumentu="2"><I><p1>01</p1><p2>2026</p2></I></ZUSDRA2></zestaw>` +
		`<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:SignedInfo/></ds:Signature></KEDU>`
	f, warnings, err := Read("set.xml", []byte(data))
	require.NoError(t, err)
	assert.Empty(t, warnings)
	assert.Equal(t, "ZUSDRA ZUSDRA2", names(f))
	assert.Equal(t, []Field{{"I/p2/p1", "01"}, {"I/p2/p2", "2026-05"}, {"II/p1", "5555555555"}}, f.Docs[0].Fields)
	assert.Equal(t, "2026", f.Docs[1].Period)

	// a prefixed KEDU namespace reads alike
	data = `<k:KEDU xmlns:k="http://www.zus.pl/2026/KEDU_5_7"><k:ZUSDRA><k:I><k:p1>6</k:p1></k:I></k:ZUSDRA></k:KEDU>`
	f, _, err = Read("prefixed.xml", []byte(data))
	require.NoError(t, err)
	assert.Equal(t, []Field{{"I/p1", "6"}}, f.Docs[0].Fields)
}

func TestRead_Refused(t *testing.T) {
	for _, tt := range []struct{ name, data, want string }{
		{"not XML", "PESEL 90010112349", "a.xml is not an XML file: no element"},
		{"another root", `<JPK xmlns="http://crd.gov.pl/wzor/2025/12/19/14090/"><Naglowek/></JPK>`, "a.xml is not a KEDU file: its root is JPK"},
		{"a ZIPA", kedu57 + `<ZUSDRA><I><p1>6</p1></I></ZUSDRA><ZUSZIPA><II/></ZUSZIPA><ZUSRSA/></KEDU>`,
			"a.xml holds ZUSZIPA, ZUSRSA, which aga does not show: only ZUSDRA, ZUSRCA and ZUSDRA2"},
		{"a ZIPA inside zestaw", kedu57 + `<zestaw><ZUSZIPA><II/></ZUSZIPA></zestaw></KEDU>`,
			"a.xml holds ZUSZIPA, which aga does not show: only ZUSDRA, ZUSRCA and ZUSDRA2"},
		{"no document", kedu57 + `</KEDU>`, "a.xml holds no ZUSDRA, ZUSRCA or ZUSDRA2"},
		{"cut short", kedu57 + `<ZUSDRA><I>`, "read a.xml: XML syntax error on line 1: unexpected EOF"},
	} {
		_, _, err := Read("a.xml", []byte(tt.data))
		assert.EqualError(t, err, tt.want, tt.name)
	}
}

// another KEDU namespace is read with a warning and shown as raw fields
func TestRead_OtherNamespace(t *testing.T) {
	data := `<KEDU xmlns="http://www.zus.pl/2022/KEDU_5_5"><ZUSDRA><I><p1>6</p1></I></ZUSDRA></KEDU>`
	f, warnings, err := Read("old.xml", []byte(data))
	require.NoError(t, err)
	assert.False(t, f.Mapped())
	require.Len(t, warnings, 1)
	assert.Equal(t, "old.xml is in the namespace http://www.zus.pl/2022/KEDU_5_5, not KEDU 5.7's: aga shows its fields as they are, without the form", warnings[0].English())
	assert.Equal(t, []Field{{"I/p1", "6"}}, f.Docs[0].Fields)
}

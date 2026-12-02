package jpkv7m

import (
	"os"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/formview"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func goldenFull(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/v7m-2026-11-full.xml")
	require.NoError(t, err)
	return string(data)
}

// edit replaces each old with its new in s, every old found once
func edit(t *testing.T, s string, pairs ...string) string {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		require.Equal(t, 1, strings.Count(s, pairs[i]), pairs[i])
		s = strings.Replace(s, pairs[i], pairs[i+1], 1)
	}
	return s
}

func parse(t *testing.T, s string) File {
	t.Helper()
	f, err := ParseFile([]byte(s))
	require.NoError(t, err)
	return f
}

func TestParseFile(t *testing.T) {
	f := parse(t, goldenFull(t))
	assert.Equal(t, PurposeFirst, f.Purpose)
	assert.Equal(t, 2026, f.Year)
	assert.Equal(t, 11, f.Month)
	assert.True(t, f.HasDeclaration)
	assert.True(t, f.HasLedger)
	assert.Len(t, f.Declaration, 19)
	assert.Equal(t, "2184", f.Declaration["P_62"])
	require.Len(t, f.Sales, 3)
	require.Len(t, f.Purchases, 3)
	assert.Equal(t, "5555555555-20261130-0A1B2C3D4E5F-03", f.Sales[0]["NrKSeF"])
	assert.Equal(t, "MK", f.Purchases[2]["DokumentZakupu"])
}

func TestParseFile_Refused(t *testing.T) {
	full := goldenFull(t)
	for name, tt := range map[string]struct{ data, want string }{
		"not XML":                           {"PDF-1.7", "not an XML file"},
		"no JPK":                            {`<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/"/>`, "not a JPK file: its root element is Faktura"},
		"quarterly code, monthly namespace": {strings.Replace(full, `kodSystemowy="JPK_V7M (3)"`, `kodSystemowy="JPK_V7K (3)"`, 1), "the file is a JPK of namespace " + Namespace + ", not a JPK_V7K (3)"},
		"version 2": {strings.Replace(strings.Replace(full, `kodSystemowy="JPK_V7M (3)"`, `kodSystemowy="JPK_V7M (2)"`, 1),
			Namespace, "http://crd.gov.pl/wzor/2021/12/27/11148/", 1), "the file is a JPK_V7M (2), not a JPK_V7M (3)"},
		"namespace": {strings.Replace(full, Namespace, "http://example.com/jpk/", 1), "the file is a JPK of namespace http://example.com/jpk/, not a JPK_V7M (3)"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFile([]byte(tt.data))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestCompare_Same(t *testing.T) {
	f := parse(t, goldenFull(t))
	c := Compare(f, f)
	assert.Empty(t, c.Declaration)
	assert.Empty(t, c.Rows)
	assert.Equal(t, "JPK_V7M 2026-11: declaration 0 field(s) differ; ledger: 0 rows differ", c.Summary("2026-11"))
	assert.Empty(t, c.Lines())
}

func TestCompare_Differences(t *testing.T) {
	full := goldenFull(t)
	other := edit(t, full,
		// the declaration: a figure, and a position written as 0
		"<P_62>2184</P_62>", "<P_62>2200</P_62>",
		"<P_11>21240</P_11>", "<P_10>0</P_10>\n      <P_11>21240</P_11>",
		// a sale with another amount, matched on its KSeF number
		"<K_11>21240.00</K_11>", "<K_11>21300.00</K_11>",
		// a sale left out, the rows numbered again
		`    <SprzedazWiersz>
      <LpSprzedazy>2</LpSprzedazy>
      <NrKontrahenta>BRAK</NrKontrahenta>
      <NazwaKontrahenta>Acme Software Inc</NazwaKontrahenta>
      <DowodSprzedazy>INV-2026-1103</DowodSprzedazy>
      <DataWystawienia>2026-11-03</DataWystawienia>
      <BFK>1</BFK>
      <K_27>756.24</K_27>
      <K_28>173.94</K_28>
    </SprzedazWiersz>
`, "",
		"<LpSprzedazy>3</LpSprzedazy>", "<LpSprzedazy>2</LpSprzedazy>",
		// a purchase only in the other file
		"    <ZakupCtrl>", `    <ZakupWiersz>
      <LpZakupu>4</LpZakupu>
      <NrDostawcy>5260250274</NrDostawcy>
      <NazwaDostawcy>Coworking sp. z o.o.</NazwaDostawcy>
      <DowodZakupu>FV/112/11/2026</DowodZakupu>
      <DataZakupu>2026-11-28</DataZakupu>
      <K_42>800.00</K_42>
      <K_43>184.00</K_43>
    </ZakupWiersz>
    <ZakupCtrl>`,
		// written differently: a VAT number with its country, a name in capitals
		"<NrDostawcy>1234567T</NrDostawcy>", "<NrDostawcy>IE1234567T</NrDostawcy>",
		"<NazwaDostawcy>Biuro Rachunkowe Anna Nowak</NazwaDostawcy>", "<NazwaDostawcy>BIURO RACHUNKOWE ANNA NOWAK</NazwaDostawcy>",
	)
	c := Compare(parse(t, full), parse(t, other))
	assert.Equal(t, []FieldDiff{
		{Field: "P_10", A: "", B: "0", Class: formview.Different},
		{Field: "P_62", A: "2184", B: "2200", Class: formview.Differs},
	}, c.Declaration)
	assert.Equal(t, "JPK_V7M 2026-11: declaration 1 field(s) differ; ledger: 1 sale(s) only in aga's file, 1 sale(s) differ, 1 purchase(s) only in the other file; 3 field(s) written differently",
		c.Summary("2026-11"))

	var lines []string
	for _, l := range c.Lines() {
		lines = append(lines, l.Text)
	}
	assert.Equal(t, []string{
		"declaration P_10: aga none, the other file 0 (written differently)",
		"declaration P_62: aga 2184, the other file 2200",
		"sale FV/2026/11/001 (9876543W) K_11: aga 21240.00, the other file 21300.00",
		"sale INV-2026-1103 (BRAK): only in aga's file",
		"purchase IE-77 (1234567T) NrDostawcy: aga 1234567T, the other file IE1234567T (written differently)",
		"purchase 12/11/2026 (7251801126) NazwaDostawcy: aga Biuro Rachunkowe Anna Nowak, the other file BIURO RACHUNKOWE ANNA NOWAK (written differently)",
		"purchase FV/112/11/2026 (5260250274): only in the other file",
	}, lines)
}

func TestCompare_Ambiguous(t *testing.T) {
	full := goldenFull(t)
	// two rows of one invoice in the other file: neither is matched
	row := `    <SprzedazWiersz>
      <LpSprzedazy>2</LpSprzedazy>
      <NrKontrahenta>BRAK</NrKontrahenta>
      <NazwaKontrahenta>Acme Software Inc</NazwaKontrahenta>
      <DowodSprzedazy>INV-2026-1103</DowodSprzedazy>
      <DataWystawienia>2026-11-03</DataWystawienia>
      <BFK>1</BFK>
      <K_27>756.24</K_27>
      <K_28>173.94</K_28>
    </SprzedazWiersz>
`
	other := edit(t, full, row, row+row)
	c := Compare(parse(t, full), parse(t, other))
	assert.Equal(t, "JPK_V7M 2026-11: declaration 0 field(s) differ; ledger: 3 sale(s) not matched", c.Summary("2026-11"))
	assert.Contains(t, c.Lines()[0].Text, "sale INV-2026-1103 (BRAK), aga's file: another row of that file has the same document and counterparty, so it is not matched")
}

func TestCompare_PurposeAndParts(t *testing.T) {
	full := goldenFull(t)
	i, j := strings.Index(full, "  <Deklaracja>"), strings.Index(full, "  <Ewidencja>")
	korekta := edit(t, full[:i]+full[j:], `<CelZlozenia poz="P_7">1</CelZlozenia>`, `<CelZlozenia poz="P_7">2</CelZlozenia>`)
	c := Compare(parse(t, full), parse(t, korekta))
	assert.Equal(t, "JPK_V7M 2026-11: declaration not in both files; ledger: 0 rows differ", c.Summary("2026-11"))
	assert.Equal(t, "aga's file is a first file (CelZlozenia 1), the other file a korekta (CelZlozenia 2)", c.Lines()[0].Text)
}

// a JPK_V7K reads as one: its structure, and the quarter its VAT-7K names
func TestParseFile_V7K(t *testing.T) {
	data, err := os.ReadFile("testdata/v7k-2026-12-quarter.xml")
	require.NoError(t, err)
	f := parse(t, string(data))
	assert.Equal(t, V7K, f.Structure)
	assert.Equal(t, 4, f.Quarter)
	assert.True(t, f.HasDeclaration && f.HasLedger)
	assert.Equal(t, "2184", f.Declaration["P_62"])

	data, err = os.ReadFile("testdata/v7k-2026-10-ledger.xml")
	require.NoError(t, err)
	f = parse(t, string(data))
	assert.Equal(t, V7K, f.Structure)
	assert.False(t, f.HasDeclaration)
	c := Compare(f, f)
	assert.Equal(t, "JPK_V7K 2026-10: no declaration; ledger: 0 rows differ", c.Summary("2026-10"))
}

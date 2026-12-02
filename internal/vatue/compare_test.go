package vatue

import (
	"os"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/formview"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func golden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	return string(data)
}

func parseVATUE(t *testing.T, s string) File {
	t.Helper()
	f, err := ParseFile([]byte(s))
	require.NoError(t, err)
	return f
}

// agaRows are the golden file's rows as aga's model holds them
func agaRows() []books.VATUERow {
	return []books.VATUERow{
		{Country: "DE", VATID: "123456789", Amount: books.NewWholePLN(decimal.NewFromInt(4203))},
		{Country: "LT", VATID: "100017725117", Amount: books.NewWholePLN(decimal.NewFromInt(31777))},
	}
}

func TestParseFile(t *testing.T) {
	f := parseVATUE(t, golden(t, "vat-ue-2026-09.xml"))
	assert.Equal(t, 1, f.Purpose)
	assert.Equal(t, 2026, f.Year)
	assert.Equal(t, 9, f.Month)
	assert.Equal(t, []Row{{Part: "E", Country: "DE", VATID: "123456789", Amount: "4203"}, {Part: "E", Country: "LT", VATID: "100017725117", Amount: "31777"}}, f.Services)
	assert.Empty(t, f.Others)
}

func TestParseFile_Refused(t *testing.T) {
	for name, tt := range map[string]struct{ data, want string }{
		"not XML":    {"PDF-1.7", "not an XML file"},
		"a VAT-UEK":  {golden(t, "vat-uek-2026-09-change.xml"), "the file is a VAT-UEK(5), a correction: compare the month's VAT-UE instead"},
		"a JPK file": {`<JPK xmlns="http://crd.gov.pl/wzor/2025/12/19/14090/"/>`, "the file is not a VAT-UE(5): its root element is JPK of namespace http://crd.gov.pl/wzor/2025/12/19/14090/"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFile([]byte(tt.data))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestCompare_Same(t *testing.T) {
	c := Compare(agaRows(), parseVATUE(t, golden(t, "vat-ue-2026-09.xml")))
	assert.Empty(t, c.Rows)
	assert.Equal(t, "VAT-UE 2026-09: 0 buyers differ", c.Summary("2026-09"))
	assert.Empty(t, c.Lines())
}

func TestCompare_Differences(t *testing.T) {
	other := strings.NewReplacer(
		// the German buyer left out
		"<Grupa3>\n      <P_Ua>DE</P_Ua>\n      <P_Ub>123456789</P_Ub>\n      <P_Uc>4203</P_Uc>\n    </Grupa3>\n    ", "",
		// the Lithuanian one with its country prefix, another amount; a French one only there; a row of goods
		"<P_Ub>100017725117</P_Ub>\n      <P_Uc>31777</P_Uc>\n    </Grupa3>",
		"<P_Ub>LT100017725117</P_Ub>\n      <P_Uc>31800</P_Uc>\n    </Grupa3>\n    <Grupa3>\n      <P_Ua>FR</P_Ua>\n      <P_Ub>12345678901</P_Ub>\n      <P_Uc>900</P_Uc>\n    </Grupa3>\n    <Grupa1>\n      <P_Da>CZ</P_Da>\n      <P_Db>12345678</P_Db>\n      <P_Dc>500</P_Dc>\n    </Grupa1>",
	).Replace(golden(t, "vat-ue-2026-09.xml"))
	c := Compare(agaRows(), parseVATUE(t, other))
	assert.Equal(t, "VAT-UE 2026-09: 1 buyer(s) only in aga's file, 1 buyer(s) only in the other file, 1 buyer(s) differ, 1 row(s) of other parts, not in aga's books", c.Summary("2026-09"))
	var lines []string
	for _, l := range c.Lines() {
		lines = append(lines, l.Text)
	}
	assert.Equal(t, []string{
		"buyer DE123456789: only in aga's file (4203 PLN)",
		"buyer LT100017725117: aga 31777 PLN, the other file 31800 PLN",
		"buyer FR12345678901: only in the other file (900 PLN)",
		"part C, CZ12345678: in the other file only; aga's books hold services (part E)",
	}, lines)
}

func TestCompare_WrittenDifferentlyAndAmbiguous(t *testing.T) {
	f := parseVATUE(t, strings.Replace(golden(t, "vat-ue-2026-09.xml"), "<P_Uc>4203</P_Uc>", "<P_Uc>4203.00</P_Uc>", 1))
	c := Compare(agaRows(), f)
	require.Len(t, c.Rows, 1)
	assert.Equal(t, formview.Different, c.Rows[0].Class)
	assert.Equal(t, "VAT-UE 2026-09: 0 buyers differ; 1 field(s) written differently", c.Summary("2026-09"))
	assert.True(t, c.Lines()[0].Written)

	// the same buyer twice in the other file: not matched
	row := "<Grupa3>\n      <P_Ua>DE</P_Ua>\n      <P_Ub>123456789</P_Ub>\n      <P_Uc>4203</P_Uc>\n    </Grupa3>\n    "
	f = parseVATUE(t, strings.Replace(golden(t, "vat-ue-2026-09.xml"), row, row+row, 1))
	c = Compare(agaRows(), f)
	assert.Equal(t, "VAT-UE 2026-09: 3 buyer(s) not matched", c.Summary("2026-09"))
	assert.Equal(t, "buyer DE123456789: another row of the other file has the same country and VAT ID, so it is not matched", c.Lines()[0].Text)
}

package jpkewp

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func goldenEWP(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/ewp-2026.xml")
	require.NoError(t, err)
	return string(data)
}

func parseEWP(t *testing.T, s string) File {
	t.Helper()
	f, err := ParseFile([]byte(s))
	require.NoError(t, err)
	return f
}

func TestParseFile(t *testing.T) {
	f := parseEWP(t, goldenEWP(t))
	assert.Equal(t, 2026, f.Year)
	assert.Equal(t, 1, f.Purpose)
	require.Len(t, f.Rows, 5)
	assert.Equal(t, "DW/RK/P/FV/2026/01/001", f.Rows[3].K4)
}

func TestParseFile_Refused(t *testing.T) {
	full := goldenEWP(t)
	for name, tt := range map[string]struct{ data, want string }{
		"not XML":   {"PDF-1.7", "not an XML file"},
		"no JPK":    {`<Deklaracja xmlns="http://crd.gov.pl/wzor/2021/01/12/10293/"/>`, "not a JPK file: its root element is Deklaracja"},
		"a V7M":     {strings.Replace(full, `kodSystemowy="JPK_EWP (4)"`, `kodSystemowy="JPK_V7M (3)"`, 1), "the file is a JPK_V7M (3), not a JPK_EWP (4)"},
		"namespace": {strings.Replace(full, Namespace, "http://example.com/jpk/", 1), "the file is a JPK of namespace http://example.com/jpk/, not a JPK_EWP (4)"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFile([]byte(tt.data))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestCompare_Same(t *testing.T) {
	f := parseEWP(t, goldenEWP(t))
	c := Compare(f.Rows, f.Rows)
	assert.Empty(t, c.Rows, "the correction row with the corrected invoice's number is matched on its date")
	assert.Equal(t, "JPK_EWP 2026: 0 rows differ", c.Summary(2026))
}

func TestCompare_Differences(t *testing.T) {
	full := goldenEWP(t)
	other := strings.NewReplacer(
		// another amount, and the rate written as 12.0 (matched all the same)
		"<K_8>21015.00</K_8>\n    <K_9>12</K_9>", "<K_8>21100.00</K_8>\n    <K_9>12.0</K_9>",
		// the exchange difference left out
		`  <EWPWiersz>
    <K_1>3</K_1>
    <K_2>2026-02-10</K_2>
    <K_3>2026-02-10</K_3>
    <K_4>DW/RK/P/FV/2026/01/001</K_4>
    <K_8>-8.50</K_8>
    <K_9>12</K_9>
    <K_10>różnice kursowe FV/2026/01/001</K_10>
  </EWPWiersz>
`, "",
		// the correction entered on another day, its notes as another program writes them
		"<K_2>2026-03-15</K_2>", "<K_2>2026-03-16</K_2>",
		"<K_10>korekta FV/2026/02/001 z 2026-02</K_10>", "<K_10>KOREKTA FV/2026/02/001 Z 2026-02</K_10>",
	).Replace(full)
	c := Compare(parseEWP(t, full).Rows, parseEWP(t, other).Rows)
	assert.Equal(t, "JPK_EWP 2026: 1 row(s) only in aga's file, 2 row(s) differ; 1 field(s) written differently", c.Summary(2026))
	var lines []string
	for _, l := range c.Lines() {
		lines = append(lines, l.Text)
	}
	assert.Equal(t, []string{
		"row FV/2026/01/001 at 12% K_8: aga 21015.00, the other file 21100.00",
		"row DW/RK/P/FV/2026/01/001 at 12%: only in aga's file",
		"row FV/2026/02/001 at 12% K_2: aga 2026-03-15, the other file 2026-03-16",
		"row FV/2026/02/001 at 12% K_10: aga korekta FV/2026/02/001 z 2026-02, the other file KOREKTA FV/2026/02/001 Z 2026-02 (written differently)",
	}, lines)
}

func TestCompare_NotMatched(t *testing.T) {
	full := goldenEWP(t)
	row := `  <EWPWiersz>
    <K_1>1</K_1>
    <K_2>2026-02-02</K_2>
    <K_3>2026-01-31</K_3>
    <K_4>FV/2026/01/001</K_4>
    <K_5>5555555555-20260202-0A1B2C3D4E5F-01</K_5>
    <K_6>LT</K_6>
    <K_7>123456789</K_7>
    <K_8>21015.00</K_8>
    <K_9>12</K_9>
  </EWPWiersz>
`
	// the January invoice twice in the other file, the same day: neither is matched
	require.Equal(t, 1, strings.Count(full, row))
	c := Compare(parseEWP(t, full).Rows, parseEWP(t, strings.Replace(full, row, row+row, 1)).Rows)
	assert.Equal(t, "JPK_EWP 2026: 3 row(s) not matched", c.Summary(2026))
	assert.Equal(t, "row FV/2026/01/001 at 12%, aga's file: another row of that file has the same document and rate, so it is not matched", c.Lines()[0].Text)
}

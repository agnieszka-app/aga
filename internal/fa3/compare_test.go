package fa3

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// realInFakt is a real inFakt invoice as KSeF gave it, every element
// prefixed tns:
func realInFakt(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/real/infakt.xml")
	require.NoError(t, err)
	return string(b)
}

// edit replaces old with new in s once, failing when old is not there
func edit(t *testing.T, s, old, new string) string {
	t.Helper()
	require.Contains(t, s, old)
	return strings.Replace(s, old, new, 1)
}

func compare(t *testing.T, aga, other string) XMLComparison {
	t.Helper()
	c, err := CompareXML([]byte(aga), []byte(other))
	require.NoError(t, err)
	return c
}

func TestLeaves(t *testing.T) {
	leaves, err := Leaves([]byte(realInFakt(t)))
	require.NoError(t, err)
	got := map[string]string{}
	for _, l := range leaves {
		got[l.Path] = l.Value
	}
	assert.Equal(t, "inFakt", got["Naglowek/SystemInfo"])
	assert.Equal(t, "001/092026/1", got["Fa/P_2"])
	assert.Equal(t, "Usługi tworzenia oprogramowania / Software development services", got["Fa/FaWiersz[1]/P_7"])
	assert.Equal(t, "2026-10-19", got["Fa/Platnosc/TerminPlatnosci[1]/Termin"])
	assert.Equal(t, "61109010140000071219812874", got["Fa/Platnosc/RachunekBankowy[1]/NrRB"])
	assert.Equal(t, "1", got["Fa/Adnotacje/PMarzy/P_PMarzyN"])
	assert.NotContains(t, got, "Fa", "an element holding others is no leaf")
	assert.Equal(t, "Naglowek/KodFormularza", leaves[0].Path, "document order")
}

func TestLeaves_TokenAndNamespacePrefix(t *testing.T) {
	prefixed := realInFakt(t)
	// the same invoice in the default namespace, without the tns: prefixes
	plain := strings.ReplaceAll(strings.ReplaceAll(prefixed, "<tns:", "<"), "</tns:", "</")
	plain = edit(t, plain, "<P_7>Usługi tworzenia", "<P_7>\n   Usługi   tworzenia")
	c := compare(t, prefixed, plain)
	assert.True(t, c.Match())
	assert.Empty(t, c.Fields, "whitespace is collapsed as xsd:token")
}

func TestCompareXML_Kinds(t *testing.T) {
	aga := realInFakt(t)

	// the same amount written otherwise is no difference, only dimmed
	c := compare(t, aga, edit(t, aga, "<tns:P_9A>8000</tns:P_9A>", "<tns:P_9A>8000.00</tns:P_9A>"))
	require.Len(t, c.Fields, 1)
	assert.Equal(t, FieldDiff{Path: "Fa/FaWiersz[1]/P_9A", Aga: "8000", Other: "8000.00", Class: formview.Different}, c.Fields[0])
	assert.True(t, c.Match())

	// text is compared as written: leading zeros of a number or an account
	// are another value
	c = compare(t, aga, edit(t, aga, "<tns:P_2>001/092026/1</tns:P_2>", "<tns:P_2>1/092026/1</tns:P_2>"))
	require.Len(t, c.Fields, 1)
	assert.Equal(t, formview.Differs, c.Fields[0].Class)
	c = compare(t, aga, edit(t, aga, "<tns:NrRB>61109010140000071219812874</tns:NrRB>", "<tns:NrRB>061109010140000071219812874</tns:NrRB>"))
	require.Len(t, c.Fields, 1)
	assert.Equal(t, formview.Differs, c.Fields[0].Class)

	// another due date
	c = compare(t, aga, edit(t, aga, "<tns:Termin>2026-10-19</tns:Termin>", "<tns:Termin>2026-10-20</tns:Termin>"))
	assert.Equal(t, []FieldDiff{{Path: "Fa/Platnosc/TerminPlatnosci[1]/Termin", Aga: "2026-10-19", Other: "2026-10-20", Class: formview.Differs}}, c.Fields)
	assert.False(t, c.Match())
}

func TestCompareXML_OnlyOneSide(t *testing.T) {
	aga := realInFakt(t)
	footer := "<tns:Stopka><tns:Informacje><tns:StopkaFaktury>KRS 0000123456</tns:StopkaFaktury></tns:Informacje></tns:Stopka></Faktura>"
	other := edit(t, aga, "</Faktura>", footer)
	// a second item row on aga's side
	row := "</tns:FaWiersz><tns:FaWiersz><tns:NrWierszaFa>2</tns:NrWierszaFa><tns:P_7>Hosting</tns:P_7></tns:FaWiersz>"
	aga = edit(t, aga, "</tns:FaWiersz>", row)

	c := compare(t, aga, other)
	assert.Empty(t, c.Fields)
	assert.Equal(t, []Leaf{{Path: "Stopka/Informacje[1]/StopkaFaktury", Value: "KRS 0000123456"}}, c.OnlyOther)
	assert.Equal(t, []Leaf{{Path: "Fa/FaWiersz[2]/NrWierszaFa", Value: "2"}, {Path: "Fa/FaWiersz[2]/P_7", Value: "Hosting"}}, c.OnlyAga)
	assert.False(t, c.Match())
}

func TestCompareXML_IgnoresTimeAndProgram(t *testing.T) {
	aga := realInFakt(t)
	other := edit(t, aga, "<tns:SystemInfo>inFakt</tns:SystemInfo>", "<tns:SystemInfo>Agnieszka</tns:SystemInfo>")
	other = edit(t, other, "2026-10-05T13:37:19Z", "2026-12-01T08:00:00Z")
	assert.True(t, compare(t, aga, other).Match())
	assert.Empty(t, compare(t, aga, other).Fields)
}

func TestXMLComparison_SummaryAndLines(t *testing.T) {
	defer i18n.Set(i18n.EN)
	aga := realInFakt(t)
	other := edit(t, aga, "<tns:P_18>1</tns:P_18>", "<tns:P_18>2</tns:P_18>")
	other = edit(t, other, "<tns:P_9A>8000</tns:P_9A>", "<tns:P_9A>8000.00</tns:P_9A>")
	other = edit(t, other, "</Faktura>", "<tns:Stopka><tns:Informacje><tns:StopkaFaktury>KRS 1</tns:StopkaFaktury></tns:Informacje></tns:Stopka></Faktura>")
	c := compare(t, aga, other)

	assert.Equal(t, "FA(3) 1/11/2026: 1 field(s) differ, 1 element(s) only in the other invoice; 1 field(s) written differently", c.Summary("1/11/2026"))
	assert.Equal(t, []CompareLine{
		{Text: "Fa/Adnotacje/P_18 (reverse charge): aga 1, the other invoice 2"},
		{Text: "Fa/FaWiersz[1]/P_9A (net unit price): aga 8000, the other invoice 8000.00 (written differently)", Written: true},
		{Text: "Stopka/Informacje[1]/StopkaFaktury: only in the other invoice, KRS 1"},
	}, c.Lines())
	assert.Equal(t, "FA(3) 1/11/2026: the invoices match", compare(t, aga, aga).Summary("1/11/2026"))

	i18n.Set(i18n.PL)
	assert.Equal(t, "FA(3) 1/11/2026: 1 pole się różni, 1 element tylko w drugiej fakturze; 1 pole zapisane inaczej", c.Summary("1/11/2026"))
	assert.Equal(t, "Fa/Adnotacje/P_18 (odwrotne obciążenie): aga 1, druga faktura 2", c.Lines()[0].Text)
	assert.Equal(t, "Stopka/Informacje[1]/StopkaFaktury: tylko w drugiej fakturze, KRS 1", c.Lines()[2].Text)
	assert.Equal(t, "FA(3) 1/11/2026: faktury się zgadzają", compare(t, aga, aga).Summary("1/11/2026"))
}

func TestLeaves_Errors(t *testing.T) {
	for name, tc := range map[string]struct{ xml, err string }{
		"not XML":         {"<<", "read the FA(3) XML"},
		"empty":           {"", "read the FA(3) XML"},
		"another root":    {`<JPK xmlns="http://crd.gov.pl/wzor/2021/12/27/11148/"><Naglowek/></JPK>`, "the XML is a JPK, not an FA(3) invoice"},
		"other namespace": {`<Faktura xmlns="http://example.com/"><Fa/></Faktura>`, "Faktura: element in namespace"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Leaves([]byte(tc.xml))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.err)
		})
	}
}

// TestRepeatingMatchesSchema holds the list of repeating elements to the
// FA(3) schema: every element it lets occur more than once
func TestRepeatingMatchesSchema(t *testing.T) {
	b, err := os.ReadFile("../../schemas/fa3/schemat.xsd")
	require.NoError(t, err)
	elem := regexp.MustCompile(`<xsd:element\b([^>]*)>`)
	name := regexp.MustCompile(`\bname="([^"]+)"`)
	max := regexp.MustCompile(`\bmaxOccurs="([^"]+)"`)
	want := map[string]bool{}
	for _, m := range elem.FindAllStringSubmatch(string(b), -1) {
		n, mo := name.FindStringSubmatch(m[1]), max.FindStringSubmatch(m[1])
		if n != nil && mo != nil && mo[1] != "1" {
			want[n[1]] = true
		}
	}
	keys := func(m map[string]bool) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	assert.Equal(t, keys(want), keys(repeating))
}

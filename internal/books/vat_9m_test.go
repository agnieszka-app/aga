package books

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// usImportOn is the US subscription (199.00 USD) for the 1st to end, unpaid,
// so taxed on end
func usImportOn(t *testing.T, number, end string) PurchaseInvoice {
	t.Helper()
	p := decodePurchase(t, usPurchaseJSON)
	e := mustDate(end)
	p.Number, p.IssueDate, p.Payments = number, e, nil
	p.ServicePeriod = Period{From: e.Month().FirstDay(), To: e}
	return p
}

// vat9MBooks are limitBooks with the records, flat rates of 4.0000 for EUR
// and USD, and the purchases
func vat9MBooks(t *testing.T, records []VATStatus, purchases ...PurchaseInvoice) Inputs {
	t.Helper()
	in := limitBooks(t, records)
	in.FX = []FXRates{flatRates("EUR", "4.0000"), flatRates("USD", "4.0000")}
	for _, p := range purchases {
		in.Purchases = append(in.Purchases, StoredPurchase{Invoice: p})
	}
	return in
}

func deadlineNames(e PeriodExport) []string {
	var out []string
	for _, d := range e.Deadlines {
		out = append(out, d.What)
	}
	return out
}

// two Irish subscriptions of 80.00 PLN (VAT 18.40 each) and a US one of
// 796.00 PLN (VAT 183.08) in October, exempt all month: P_12/P_13 and
// P_10/P_11, each field rounded once (P_13 37, not 18 + 18), P_18 their VAT
func TestVAT9M_EUAndUSImports(t *testing.T) {
	in := vat9MBooks(t, []VATStatus{exemptFrom("2026-01-01")},
		importOn(t, "IE-1", "2026-10-10"), importOn(t, "IE-2", "2026-10-25"), usImportOn(t, "INV-1", "2026-10-20"))
	l := Replay(in, nil, nil)

	v, ok := l.VAT9M(october)
	require.True(t, ok)
	assert.Equal(t, "796", v.P10.StringFixed(0))
	assert.Equal(t, "183", v.P11.StringFixed(0))
	assert.Equal(t, "160", v.P12.StringFixed(0))
	assert.Equal(t, "37", v.P13.StringFixed(0), "36.80 rounded once")
	assert.Equal(t, "220", v.P18.StringFixed(0))
	assert.Equal(t, "2026-11-25", v.Due.String())
	require.Len(t, v.Rows, 3)
	fields := map[string]string{}
	for _, r := range v.Rows {
		fields[r.Document] = r.Field
	}
	assert.Equal(t, map[string]string{"IE-1": FieldVAT9MEU, "IE-2": FieldVAT9MEU, "INV-1": FieldVAT9MNonEU}, fields)

	e := l.Export(october)
	require.NotNil(t, e.VAT9M)
	assert.True(t, e.VAT.Exempt)
	assert.Empty(t, e.VAT.ImportRows, "no JPK_V7M")
	assert.Equal(t, []string{"PPE (ryczałt advance)", "ZUS DRA", "VAT-9M", "VAT-UE"}, deadlineNames(e))
	assert.Empty(t, problemsOfKind(l, KindVATDeductionLost), "no deduction to lose: VAT-9M has none")

	var buf bytes.Buffer
	WriteSummary(&buf, e)
	out := squash(buf.String())
	assert.Contains(t, out, "VAT-9M 2026-10, the imports of services of a month of the exemption (due 2026-11-25)")
	assert.Contains(t, out, "US Acme Software Inc. INV-1 tax point 2026-10-20 P_10 796.00 P_11 183.08")
	assert.Contains(t, out, "IE Cloud Ireland Ltd IE-1 tax point 2026-10-10 P_12 80.00 P_13 18.40")
	assert.Contains(t, out, "P_10 796 P_11 183 P_12 160 P_13 37 P_18 220")
	assert.Contains(t, out, "VAT to pay 220 PLN (P_18), with no right to deduct it, by 2026-11-25")

	raw, err := MarshalExport(e)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	assert.Equal(t, "220", doc["vat_9m"].(map[string]any)["p_18"])
}

// an exempt month with no import has neither a VAT-9M nor a JPK_V7M
func TestVAT9M_ExemptMonthWithoutImports(t *testing.T) {
	l := Replay(vat9MBooks(t, []VATStatus{exemptFrom("2026-01-01")}), nil, nil)
	_, ok := l.VAT9M(september)
	assert.False(t, ok)
	e := l.Export(september)
	assert.Nil(t, e.VAT9M)
	assert.Equal(t, []string{"PPE (ryczałt advance)", "ZUS DRA", "VAT-UE"}, deadlineNames(e))
	_, err := l.Close(september)
	require.NoError(t, err)
}

// the month of the loss has an active day: its imports are in its JPK_V7M,
// and it has no VAT-9M
func TestVAT9M_LossMonth(t *testing.T) {
	in := vat9MBooks(t, []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-10-20", VATCauseLimit)},
		importOn(t, "IE-1", "2026-10-10"), importOn(t, "IE-2", "2026-10-25"))
	l := Replay(in, nil, nil)
	_, ok := l.VAT9M(october)
	assert.False(t, ok)
	e := l.Export(october)
	assert.Nil(t, e.VAT9M)
	assert.Len(t, e.VAT.ImportRows, 2)
	assert.Equal(t, []string{"PPE (ryczałt advance)", "ZUS DRA", "JPK_V7M", "VAT-UE"}, deadlineNames(e))
}

// a month before VAT-9M(11) gets a note with the figures to file on
// VAT-9M(10) by hand, and closes
func TestVAT9M_BeforeVAT9M11(t *testing.T) {
	defer func(start Month) { VAT9MStart = start }(VAT9MStart)
	VAT9MStart = october
	in := vat9MBooks(t, []VATStatus{exemptFrom("2026-01-01")}, importOn(t, "IE-1", "2026-09-20"))
	l := Replay(in, nil, nil)
	text := problemsOfKindText(l, KindVAT9MByHand)
	assert.Contains(t, text, "VAT-9M 2026-09: 2026-09, a month of the exemption, has an import of services, whose VAT is declared on VAT-9M(10) for a month before March 2025, which aga does not write: file it by hand by 2026-10-25 with P_10 0, P_11 0, P_12 80, P_13 18 and P_18 18 PLN, the VAT to pay")
	assert.True(t, IsNote(KindVAT9MByHand))
	assert.True(t, monthNoteKinds[KindVAT9MByHand], "the close step says it")
	e := l.Export(september)
	require.NotNil(t, e.VAT9M, "the export still has the figures")
	_, err := l.Close(september)
	require.NoError(t, err)

	VAT9MStart = september
	assert.Empty(t, problemsOfKind(Replay(in, nil, nil), KindVAT9MByHand), "VAT-9M(11) months have no note")
}

// books filed quarterly and exempt all quarter: a VAT-9M for each month
// with an import, as monthly books
func TestVAT9M_QuarterlyBooks(t *testing.T) {
	in := vat9MBooks(t, []VATStatus{exemptFrom("2026-01-01")}, importOn(t, "IE-1", "2026-10-10"), importOn(t, "IE-2", "2026-11-10"))
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATFiling = VATFilingQuarterly
	}
	l := Replay(in, nil, nil)
	for _, m := range []Month{october, november} {
		v, ok := l.VAT9M(m)
		require.True(t, ok, m.String())
		assert.Equal(t, "80", v.P12.StringFixed(0), m.String())
		assert.Equal(t, m.Next().Day(25), v.Due)
	}
	_, ok := l.VAT9M(NewMonth(2026, time.December))
	assert.False(t, ok)
}

// books with no VAT status export as before: no vat_9m, the four deadlines
func TestVAT9M_BooksWithoutStatus(t *testing.T) {
	in := vat9MBooks(t, nil, importOn(t, "IE-1", "2026-09-20"))
	l := Replay(in, nil, nil)
	e := l.Export(september)
	assert.Nil(t, e.VAT9M)
	assert.Len(t, e.VAT.ImportRows, 1)
	assert.Equal(t, []string{"PPE (ryczałt advance)", "ZUS DRA", "JPK_V7M", "VAT-UE"}, deadlineNames(e))
	raw, err := MarshalExport(e)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "vat_9m")
}

func TestVAT9MPaths(t *testing.T) {
	file, record := VAT9MPaths(october, 1)
	assert.Equal(t, "jpk/2026/VAT-9M_2026-10.xml jpk/2026/VAT-9M_2026-10.json", file+" "+record)
	file, _ = VAT9MPaths(october, 2)
	assert.Equal(t, "jpk/2026/VAT-9M_2026-10.v2.xml", file)
	for path, want := range map[string]string{
		"jpk/2026/VAT-9M_2026-10.json":    "2026-10 1",
		"jpk/2026/VAT-9M_2026-10.v3.json": "2026-10 3",
		"jpk/2026/VAT-9M_2026-10.v1.json": "",
		"jpk/2025/VAT-9M_2026-10.json":    "",
		"jpk/2026/VAT-UE_2026-10.json":    "",
	} {
		m, v, ok := ParseVAT9MRecordPath(path)
		got := ""
		if ok {
			got = m.String() + " " + strconv.Itoa(v)
		}
		assert.Equal(t, want, got, path)
	}
}

// the baseline is the last filed file, else a closed snapshot's VAT-9M,
// else nothing; the next version follows the last filed one
func TestVAT9MBaseline(t *testing.T) {
	l := Replay(vat9MBooks(t, []VATStatus{exemptFrom("2026-01-01")}, importOn(t, "IE-1", "2026-10-10")), nil, nil)
	b := l.VAT9MBaseline(october)
	assert.False(t, b.Filed)
	assert.True(t, b.Figures.IsZero())
	assert.Equal(t, 1, l.VAT9MNextVersion(october))

	v, _ := l.VAT9M(october)
	rec := VAT9MRecord{FilingHeader: FilingHeader{Period: october, Version: 1, Status: FilingGenerated}, Purpose: 1, VAT9MFigures: v.Figures()}
	l.VAT9MRecords = map[Month][]VAT9MRecord{october: {rec}}
	assert.False(t, l.VAT9MBaseline(october).Filed, "written, not filed")
	assert.Equal(t, 1, l.VAT9MNextVersion(october), "the candidate's version")
	l.VAT9MRecords[october][0].Status = FilingFiled
	b = l.VAT9MBaseline(october)
	assert.Equal(t, "v1", b.From)
	assert.True(t, b.Filed && b.Figures.Equal(v.Figures()))
	assert.Equal(t, 2, l.VAT9MNextVersion(october))

	l.VAT9MRecords = nil
	zero := VAT9MFiguresOf(nil).Month()
	l.Closed = []Closed{{Month: october, Version: 2, Exempt: true, VAT9M: &zero}}
	b = l.VAT9MBaseline(october)
	assert.Equal(t, "snapshot v2", b.From)
	assert.True(t, b.Filed && b.Figures.IsZero(), "a korekta to zero filed by hand")
}

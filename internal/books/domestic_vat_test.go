package books

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// accrual makes every settings period settle VAT on accrual
func accrual(in *Inputs) {
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
}

// accrualDomestic are closableInputs on accrual with the domestic
// FV/2026/10/007 (October, net 1600.00, VAT 275.00) and its KSeF number
func accrualDomestic(t *testing.T) Inputs {
	t.Helper()
	in := closableInputs(t)
	accrual(&in)
	inv := validDomestic(t)
	in.Sales = append(in.Sales, StoredSale{Invoice: inv, Meta: ImportMeta{Schema: SchemaImportMeta, Invoice: inv.Number, ImportedOn: mustDate("2026-11-03"), SourceFile: "FV.xml"}})
	in.KSeF = []KSeFNumber{
		{Invoice: "FV/2026/09/001", KSeFNumber: "5555555555-20261006-0A1B2C3D4E5F-01", RecordedOn: mustDate("2026-10-06")},
		{Invoice: inv.Number, KSeFNumber: "5555555555-20261102-0A1B2C3D4E5F-02", RecordedOn: mustDate("2026-11-03")},
	}
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{}
	}
	return in
}

// an np row keeps the JSON every row always had; a domestic row has its own
func TestJPKRow_JSON(t *testing.T) {
	np := JPKRow{Invoice: "FV/1", BuyerCountry: "LT", BuyerVATID: "123456789", BuyerName: "UAB", IssueDate: mustDate("2026-10-01"),
		SaleDate: mustDate("2026-09-30"), TaxPoint: mustDate("2026-09-30"), Cause: "completion"}
	out, err := json.Marshal(np)
	require.NoError(t, err)
	assert.Equal(t, `{"invoice":"FV/1","buyer_country":"LT","buyer_vat_id":"123456789","buyer_name":"UAB","issue_date":"2026-10-01","sale_date":"2026-09-30","tax_point":"2026-09-30","cause":"completion","k_11":"0.00","k_12":"0.00"}`, string(out),
		"k_11 and k_12 written also at zero, in their old place")

	dom := JPKRow{Invoice: "FV/2", BuyerCountry: "PL", BuyerVATID: "5260250274", BuyerName: "ACME", IssueDate: mustDate("2026-11-02"),
		SaleDate: mustDate("2026-10-31"), TaxPoint: mustDate("2026-10-31"), Cause: "completion", VATTreatment: VATDomestic}
	dom.setDomestic(domesticOf([]RateVAT{{Rate: "23", Net: NewMoney(dec("1000.00")), VAT: NewMoney(dec("230.00"))}}))
	out, err = json.Marshal(dom)
	require.NoError(t, err)
	assert.Equal(t, `{"invoice":"FV/2","buyer_country":"PL","buyer_vat_id":"5260250274","buyer_name":"ACME","issue_date":"2026-11-02","sale_date":"2026-10-31","tax_point":"2026-10-31","cause":"completion","vat_treatment":"domestic","k_19":"1000.00","k_20":"230.00"}`, string(out))
	var back JPKRow
	require.NoError(t, json.Unmarshal(out, &back))
	assert.Equal(t, dom, back)
}

func TestDomesticVAT_MonthOnAccrual(t *testing.T) {
	l := Replay(accrualDomestic(t), nil, nil)
	require.Empty(t, problemTexts(l))

	v, ue := l.VAT(october)
	require.Len(t, v.Rows, 1)
	r := v.Rows[0]
	assert.True(t, r.Domestic())
	assert.Equal(t, "PL 5260250274 ACME Sp. z o.o.", r.BuyerCountry+" "+r.BuyerVATID+" "+r.BuyerName)
	assert.Equal(t, "K_15 100.00, K_16 5.00, K_17 500.00, K_18 40.00, K_19 1000.00, K_20 230.00", r.domestic().String())
	assert.True(t, r.K11.IsZero())
	assert.Equal(t, "2026-10-31", r.TaxPoint.String(), "at completion")
	assert.Equal(t, "100 5 500 40 1000 230", strings.Join([]string{v.P15.StringFixed(0), v.P16.StringFixed(0), v.P17.StringFixed(0), v.P18.StringFixed(0), v.P19.StringFixed(0), v.P20.StringFixed(0)}, " "))
	assert.True(t, v.P11.IsZero(), "no np sale in October")
	assert.Equal(t, "275", v.P38.StringFixed(0))
	assert.Equal(t, "275", v.P51.StringFixed(0))
	assert.Equal(t, "275", v.VATDue.StringFixed(0))
	assert.Empty(t, ue.Services, "a domestic sale is never in VAT-UE")

	sept, sue := l.VAT(september)
	require.Len(t, sept.Rows, 1)
	assert.False(t, sept.Rows[0].Domestic())
	assert.Len(t, sue.Services, 1, "the EU buyer stays")
	assert.True(t, sept.P38.IsZero(), "an np month declares no output VAT")
}

// the domestic VAT eats a surplus carried into the month
func TestDomesticVAT_EatsTheCarriedSurplus(t *testing.T) {
	in := accrualDomestic(t)
	in.Opening = &Opening{Schema: SchemaOpening, Start: october, VATCarryIn: NewWholePLN(dec("300"))}
	in.Sales = in.Sales[1:]
	l := Replay(in, nil, nil)
	v, _ := l.VAT(october)
	assert.Equal(t, "275 300 300 0 25 25", strings.Join([]string{v.P38.StringFixed(0), v.P39.StringFixed(0), v.P48.StringFixed(0), v.P51.StringFixed(0), v.P53.StringFixed(0), v.P62.StringFixed(0)}, " "))
}

func TestDomesticVAT_JPKModel(t *testing.T) {
	l := Replay(accrualDomestic(t), nil, nil)
	model, err := l.JPKV7MModel(october)
	require.NoError(t, err)
	require.Len(t, model.Ledger.Sales, 1)
	s := model.Ledger.Sales[0]
	assert.Equal(t, "PL 5260250274", s.CountryCode+" "+s.TaxID)
	assert.Equal(t, "1000.00 230.00", s.K19.StringFixed(2)+" "+s.K20.StringFixed(2))
	assert.True(t, s.K11.IsZero())
	assert.Equal(t, "275.00", model.Ledger.SalesVAT.StringFixed(2), "the control sum of output VAT")
	d := model.Declaration
	assert.Equal(t, "1600 275 275", d.P37.StringFixed(0)+" "+d.P38.StringFixed(0)+" "+d.P51.StringFixed(0))

	// a month of np sales only writes none of the new fields, so the
	// digests of files filed before stay valid
	np, err := l.JPKV7MModel(september)
	require.NoError(t, err)
	decl, err := json.Marshal(np.Declaration)
	require.NoError(t, err)
	ledger, err := json.Marshal(np.Ledger)
	require.NoError(t, err)
	for _, key := range []string{"p_15", "p_16", "p_17", "p_18", "p_19", "p_20", "k_15", "k_16", "k_17", "k_18", "k_19", "k_20", "vat_treatment"} {
		assert.NotContains(t, string(decl)+string(ledger), `"`+key+`"`)
	}
}

func TestDomesticVAT_QuarterFigures(t *testing.T) {
	l := Replay(accrualDomestic(t), nil, nil)
	oct, _ := l.VAT(october)
	d := QuarterFigures([]VATMonth{oct, oct}, NewWholePLN(dec("100")))
	assert.Equal(t, "2000 460 3200 550 100 450", strings.Join([]string{d.P19.StringFixed(0), d.P20.StringFixed(0), d.P37.StringFixed(0), d.P38.StringFixed(0), d.P39.StringFixed(0), d.P51.StringFixed(0)}, " "))
}

func TestDomesticVAT_EWPAndRegister(t *testing.T) {
	l := Replay(accrualDomestic(t), nil, nil)
	rows, _, err := l.EWPRowsOf(2026)
	require.NoError(t, err)
	var found []string
	for _, r := range rows {
		if r.K6 == "PL" {
			found = append(found, r.K6+" "+r.K7)
		}
	}
	assert.Equal(t, []string{"PL 5260250274"}, found, "the buyer's NIP in K_7")
}

// a closed month with a domestic sale verifies clean; a later change of its
// VAT, even one that keeps the net, is a difference that asks for a JPK
// korekta of that month only
func TestDomesticVAT_ClosedMonth(t *testing.T) {
	in := accrualDomestic(t)
	l := Replay(in, nil, nil)
	sept := closeMonth(t, l, september, "c1")
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sept}))
	oct := closeMonth(t, l, october, "c2")
	closed := ClosedFrom([]PeriodExport{sept, oct})
	l = Replay(in, nil, closed)
	assert.Empty(t, l.diffs, "nothing changed")

	// the 8% line was 5%: same net, other VAT
	inv := &in.Sales[1].Invoice
	inv.Items[1].VATRate = "5"
	inv.VAT = []RateVAT{{Rate: "23", Net: NewMoney(dec("1000.00")), VAT: NewMoney(dec("230.00"))}, {Rate: "5", Net: NewMoney(dec("600.00")), VAT: NewMoney(dec("30.00"))}}
	g := NewMoney(dec("1860.00"))
	inv.GrossTotal = &g
	l = Replay(in, nil, closed)
	require.Len(t, l.diffs, 1)
	d := l.diffs[0]
	assert.True(t, d.vatDiff().IsZero(), "no np VAT")
	assert.Equal(t, "K_15 500.00, K_16 25.00, K_17 -500.00, K_18 -40.00", d.domesticDiff().String())
	assert.Contains(t, problemTexts(l), "changed since 2026-10 was closed (PIT 1600.00 -> 1600.00 PLN, domestic VAT K_15 100.00, K_16 5.00, K_17 500.00, K_18 40.00, K_19 1000.00, K_20 230.00 -> K_15 600.00, K_16 30.00, K_19 1000.00, K_20 230.00); its VAT is corrected in 2026-10 itself, by a JPK korekta")

	current := Correction{Schema: SchemaCorrection, Invoice: inv.Number, Period: october, Target: CorrectCurrent, DecidedOn: mustDate("2026-11-20"), Reason: "wrong rate"}
	in.Corrections = []Correction{current}
	l = Replay(in, nil, closed)
	assert.Contains(t, problemTexts(l), "and it is corrected in 2026-10 itself, by a JPK korekta, not in the current month", "target current refused")

	current.Target = CorrectOriginal
	in.Corrections = []Correction{current}
	l = Replay(in, nil, closed)
	assert.NotContains(t, problemTexts(l), "JPK korekta")
	k := l.korekty()
	require.Len(t, k, 1)
	assert.Equal(t, []string{DeclJPK}, k[0].Declarations, "never VAT-UE")
	assert.Equal(t, "275.00 260.00", k[0].OldPLN.StringFixed(2)+" "+k[0].NewPLN.StringFixed(2), "the VAT before and after")
}

// verify compares a closed month's domestic figures per rate
func TestDomesticVAT_VerifyFigures(t *testing.T) {
	in := accrualDomestic(t)
	l := Replay(in, nil, nil)
	e := l.Export(october)
	assert.True(t, freshFigures(l, october).equal(filedFigures(e)))
	fresh := freshFigures(l, october)
	assert.Equal(t, "1000.00 230.00", NewMoney(fresh["domestic FV/2026/10/007 23"][0]).StringFixed(2)+" "+NewMoney(fresh["domestic FV/2026/10/007 23"][1]).StringFixed(2))
	_, np := fresh["FV/2026/10/007"]
	assert.False(t, np, "no np figure for a domestic sale")
}

// in a quarter filed quarterly a closed month's domestic change is the same
// difference, for that month's JPK_V7K ledger korekta
func TestDomesticVAT_ClosedQuarterlyMonth(t *testing.T) {
	in := accrualDomestic(t)
	q := in.Settings.Periods[len(in.Settings.Periods)-1]
	q.From, q.VATFiling = october, VATFilingQuarterly
	in.Settings.Periods = append(in.Settings.Periods, q)
	l := Replay(in, nil, nil)
	sept := closeMonth(t, l, september, "c1")
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sept}))
	v, _ := l.VAT(october)
	require.True(t, v.LedgerOnly())
	require.Len(t, v.Rows, 1)
	assert.True(t, v.Rows[0].Domestic(), "the ledger-only month keeps its domestic row")
	oct := closeMonth(t, l, october, "c2")
	closed := ClosedFrom([]PeriodExport{sept, oct})
	assert.Empty(t, Replay(in, nil, closed).diffs)

	in.Sales[1].Invoice.Items[0].NetPrice = NewMoney(dec("1100.00"))
	in.Sales[1].Invoice.NetTotal = NewMoney(dec("1700.00"))
	in.Sales[1].Invoice.VAT[0] = RateVAT{Rate: "23", Net: NewMoney(dec("1100.00")), VAT: NewMoney(dec("253.00"))}
	g := NewMoney(dec("1998.00"))
	in.Sales[1].Invoice.GrossTotal = &g
	l = Replay(in, nil, closed)
	require.Len(t, l.diffs, 1)
	assert.Equal(t, october, l.diffs[0].Period)
	assert.Equal(t, "K_19 100.00, K_20 23.00", l.diffs[0].domesticDiff().String())
}

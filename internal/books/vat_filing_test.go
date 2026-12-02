package books

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMonth_Quarter(t *testing.T) {
	tests := []struct {
		month      Month
		quarter    int
		start, end string
		label      string
	}{
		{NewMonth(2026, time.January), 1, "2026-01", "2026-03", "2026-Q1"},
		{NewMonth(2026, time.March), 1, "2026-01", "2026-03", "2026-Q1"},
		{NewMonth(2026, time.May), 2, "2026-04", "2026-06", "2026-Q2"},
		{NewMonth(2026, time.September), 3, "2026-07", "2026-09", "2026-Q3"},
		{NewMonth(2026, time.November), 4, "2026-10", "2026-12", "2026-Q4"},
	}
	for _, tt := range tests {
		t.Run(tt.month.String(), func(t *testing.T) {
			assert.Equal(t, tt.quarter, tt.month.Quarter())
			assert.Equal(t, tt.start, tt.month.QuarterStart().String())
			assert.Equal(t, tt.end, tt.month.QuarterEnd().String())
			assert.Equal(t, tt.label, tt.month.QuarterLabel())
			assert.Equal(t, tt.month.String() == tt.start, tt.month.IsQuarterStart())
			assert.Equal(t, tt.month.String() == tt.end, tt.month.IsQuarterEnd())
		})
	}
}

// periods of the user's own case: the cash method throughout, monthly to
// September 2026, quarterly from Q4
func cashQuarterlyFromQ4() Settings {
	return Settings{TaxpayerNIP: "5555555555", RyczaltRate: NewFraction(dec("0.12")), Periods: []SettingsPeriod{
		{From: NewMonth(2026, time.January), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion},
		{From: NewMonth(2026, time.October), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly},
	}}
}

func TestSettings_VATFiling(t *testing.T) {
	s := cashQuarterlyFromQ4()
	assert.Equal(t, VATFilingMonthly, s.VATFiling(NewMonth(2025, time.December)), "no period: monthly")
	assert.Equal(t, VATFilingMonthly, s.VATFiling(NewMonth(2026, time.September)), "absent: monthly")
	assert.Equal(t, VATFilingQuarterly, s.VATFiling(NewMonth(2026, time.October)))
	assert.True(t, s.Quarterly(NewMonth(2026, time.December)))
	assert.False(t, s.Quarterly(NewMonth(2026, time.June)))
	assert.Empty(t, s.Validate(), "a change at a quarter's first month is valid")
}

func TestSettings_VATFilingDecodesAndValidates(t *testing.T) {
	data := `{"schema":"settings/v1","taxpayer_nip":"5555555555","ryczalt_rate":"0.12","vat_registration":"2024-05",
	  "periods":[{"from":"2026-01","vat_method":"cash","eu_services_vat_tax_point":"completion"},
	             {"from":"2026-10","vat_method":"cash","eu_services_vat_tax_point":"completion","vat_filing":"quarterly"}]}`
	s, err := Decode[Settings]([]byte(data))
	require.NoError(t, err)
	assert.Empty(t, s.Validate())
	assert.Equal(t, "2024-05", s.VATRegistration.String())
	assert.True(t, s.Quarterly(NewMonth(2026, time.November)))
}

func TestSettings_VATFilingRefusals(t *testing.T) {
	tests := []struct {
		name    string
		periods []SettingsPeriod
		want    string
	}{
		{"quarterly from a quarter's second month", []SettingsPeriod{
			{From: NewMonth(2026, time.January)},
			{From: NewMonth(2026, time.November), VATFiling: VATFilingQuarterly},
		}, "the settings period from 2026-11 starts quarterly VAT filing inside a quarter"},
		{"back to monthly inside a quarter", []SettingsPeriod{
			{From: NewMonth(2026, time.January), VATFiling: VATFilingQuarterly},
			{From: NewMonth(2026, time.May)},
		}, "the settings period from 2026-05 returns to monthly VAT filing inside a quarter"},
		{"an unknown value", []SettingsPeriod{
			{From: NewMonth(2026, time.January), VATFiling: "yearly"},
		}, `vat_filing "yearly" of the settings period from 2026-01 must be monthly or quarterly`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i := range tt.periods {
				tt.periods[i].VATMethod, tt.periods[i].EUServicesVATTaxPoint = VATCash, TaxPointCompletion
			}
			s := Settings{TaxpayerNIP: "5555555555", RyczaltRate: NewFraction(dec("0.12")), Periods: tt.periods}
			assert.Contains(t, joinProblems(s.Validate()), tt.want)
		})
	}

	// the first period's form is no change: it may start a month before the
	// books, for that month's ZUS DRA; the books' first month is checkStart's
	first := Settings{TaxpayerNIP: "5555555555", RyczaltRate: NewFraction(dec("0.12")), Periods: []SettingsPeriod{
		{From: NewMonth(2026, time.March), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly},
	}}
	assert.NotContains(t, joinProblems(first.Validate()), "inside a quarter", "the first period quarterly from a quarter's last month")

	// a change inside a quarterly run that keeps the form is no change of
	// form, wherever it starts
	s := cashQuarterlyFromQ4()
	s.Periods = append(s.Periods, SettingsPeriod{From: NewMonth(2026, time.November), VATMethod: VATAccrual, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly})
	assert.NotContains(t, joinProblems(s.Validate()), "inside a quarter")
}

func TestSettings_VATFilingWarnings(t *testing.T) {
	registered := func(s Settings) Settings { s.VATRegistration = NewMonth(2024, time.May); return s }
	monthlyCash := Settings{Periods: []SettingsPeriod{{From: NewMonth(2024, time.May), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion}}}
	quarterlyAccrual := Settings{Periods: []SettingsPeriod{{From: NewMonth(2024, time.April), VATMethod: VATAccrual, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly}}}
	accrualMonthly := Settings{Periods: []SettingsPeriod{{From: NewMonth(2024, time.May), VATMethod: VATAccrual, EUServicesVATTaxPoint: TaxPointCompletion}}}

	// inside the 12 months (May 2024 to April 2025) cash and monthly match
	assert.Empty(t, registered(monthlyCash).VATFilingWarnings(NewMonth(2025, time.April)))
	got := registered(monthlyCash).VATFilingWarnings(NewMonth(2025, time.May))
	require.Len(t, got, 1)
	assert.Equal(t, `vat_method is cash and vat_filing is monthly for 2025-05: the 12 months of art. 99 ust. 3a pkt 1 from the VAT registration in 2024-05 ended with 2025-04, and a small taxpayer on the cash method then files VAT for quarters, as JPK_V7K (art. 99 ust. 2), unless another case of ust. 3a applies (annex 15 supplies above 50,000 zł net, an import under art. 33a, a breach of the payment-terminal duty); check which form you must file, and set "vat_filing": "quarterly" in settings.json from the quarter it starts with`, got[0])
	assert.NotContains(t, got[0], "2025-Q", "never names the quarter quarterly filing starts with")

	got = monthlyCash.VATFilingWarnings(NewMonth(2026, time.October))
	require.Len(t, got, 1, "no registration month: the general warning")
	assert.Contains(t, got[0], `give the month of your VAT registration as "vat_registration" in settings.json`)

	got = registered(quarterlyAccrual).VATFilingWarnings(NewMonth(2024, time.October))
	require.Len(t, got, 1)
	assert.Equal(t, "vat_filing is quarterly for 2024-10, within the 12 months from the VAT registration in 2024-05 (to 2025-04), when art. 99 ust. 3a pkt 1 ustawy o VAT keeps the filing monthly; check which form you must file", got[0])

	assert.Empty(t, registered(quarterlyAccrual).VATFilingWarnings(NewMonth(2025, time.July)), "quarterly by choice after the 12 months (ust. 3)")
	assert.Empty(t, accrualMonthly.VATFilingWarnings(NewMonth(2026, time.October)), "accrual and monthly")
	assert.Empty(t, registered(cashQuarterlyFromQ4()).VATFilingWarnings(NewMonth(2026, time.November)), "cash and quarterly after the 12 months")
	assert.Empty(t, monthlyCash.VATFilingWarnings(NewMonth(2023, time.January)), "no settings period")
}

// a quarterly quarter must lie inside the books: its declaration covers its
// three months
func TestReplay_QuarterlyQuarterStartsBeforeTheBooks(t *testing.T) {
	quarterly := func(start string) Ledger {
		in := testInputs(t)
		in.Settings.Periods = append(in.Settings.Periods, SettingsPeriod{From: month("2026-10"), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly})
		in.Opening = &Opening{Schema: SchemaOpening, Start: month(start), YTDRevenue: money("0.00"), PITCarry: money("0.00"), YTDSocialPaid: money("0.00")}
		return *Replay(in, nil, nil)
	}
	l := quarterly("2026-11")
	assert.Contains(t, joinProblems(l.Problems), "the books start 2026-11 inside a quarter filed quarterly (vat_filing)")
	l = quarterly("2026-10")
	assert.NotContains(t, joinProblems(l.Problems), "inside a quarter filed quarterly")

	// settings quarterly from the month before the books, for its ZUS DRA:
	// the books start with the quarter
	from := func(first string, opening string) Ledger {
		in := testInputs(t)
		in.Settings.Periods = []SettingsPeriod{{From: month(first), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly}}
		in.Opening = nil
		if opening != "" {
			in.Opening = &Opening{Schema: SchemaOpening, Start: month(opening), YTDRevenue: money("0.00"), PITCarry: money("0.00"), YTDSocialPaid: money("0.00")}
		}
		return *Replay(in, nil, nil)
	}
	l = from("2026-03", "2026-04")
	assert.NotContains(t, joinProblems(l.Problems), "inside a quarter")

	// books without an opening start with their first settings period
	l = from("2026-02", "")
	assert.Contains(t, joinProblems(l.Problems), "the books start 2026-02 inside a quarter filed quarterly (vat_filing)")
	l = from("2026-04", "")
	assert.NotContains(t, joinProblems(l.Problems), "inside a quarter")
}

// a monthly period's export carries no vat_filing, so period files of books
// from before the field stay byte for byte as they were; a quarterly one does
func TestExport_VATFilingOnlyWhenQuarterly(t *testing.T) {
	in := testInputs(t)
	l := Replay(in, nil, nil)
	data, err := json.Marshal(l.Export(month("2026-09")))
	require.NoError(t, err)
	assert.NotContains(t, string(data), "vat_filing")

	in.Settings.Periods = append(in.Settings.Periods, SettingsPeriod{From: month("2026-10"), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly})
	l = Replay(in, nil, nil)
	data, err = json.Marshal(l.Export(month("2026-10")))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"vat_filing":"quarterly"`)
}

// a quarterly month 1 or 2's first file is the ledger only; month 3 and every
// monthly month carry both parts
func TestLedger_JPKFirstParts(t *testing.T) {
	l := Replay(quarterlyInputs(t), nil, nil)
	assert.Equal(t, JPKV7MParts{Ledger: true}, l.JPKFirstParts(month("2026-10")))
	assert.Equal(t, JPKV7MParts{Ledger: true}, l.JPKFirstParts(month("2026-11")))
	assert.Equal(t, JPKV7MParts{Declaration: true, Ledger: true}, l.JPKFirstParts(month("2026-12")))
	assert.Equal(t, JPKV7MParts{Declaration: true, Ledger: true}, l.JPKFirstParts(month("2026-09")), "monthly")
}

// smallPurchase is a Polish invoice of month (YYYY-MM) with 0.46 VAT, which
// rounds to 0 PLN on its own
func smallPurchase(t *testing.T, month string) DomesticPurchase {
	t.Helper()
	return decodeDomestic(t, `{"schema": "domestic-purchase/v1", "number": "FV/S/`+month+`", "issue_date": "`+month+`-15", "currency": "PLN",
	  "supplier": {"name": "Sklep", "nip": "3333333333"},
	  "lines": [{"name": "Pens", "net": "2.00", "vat_rate": "23", "vat": "0.46"}],
	  "net_total": "2.00", "vat_total": "0.46", "gross_total": "2.46",
	  "source": {"file": "FV_S.pdf", "sha256": "`+testSHA+`"}}`)
}

// quarterOfSmallPurchases: Q4 2026 filed quarterly on the accrual method, a
// 0.46 VAT purchase in each of its months, and January 2027 filed monthly
// with one more
func quarterOfSmallPurchases(t *testing.T) Inputs {
	t.Helper()
	in := accrualInputs(t, smallPurchase(t, "2026-10"), smallPurchase(t, "2026-11"), smallPurchase(t, "2026-12"), smallPurchase(t, "2027-01"))
	in.Settings.Periods = append(in.Settings.Periods,
		SettingsPeriod{From: month("2026-10"), VATMethod: VATAccrual, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly},
		SettingsPeriod{From: month("2027-01"), VATMethod: VATAccrual, EUServicesVATTaxPoint: TaxPointCompletion})
	return in
}

// the quarter's declaration rounds the three months' rows once: 1.38 is
// 1 PLN, where three months rounded alone would give 0
func TestVAT_QuarterDeclarationRoundsOnce(t *testing.T) {
	l := Replay(quarterOfSmallPurchases(t), nil, nil)
	for _, m := range []string{"2026-10", "2026-11"} {
		v, _ := l.VAT(month(m))
		require.True(t, v.LedgerOnly(), m)
		assert.Len(t, v.PurchaseRows, 1, "%s keeps its own row", m)
	}
	assert.Equal(t, "0", NewWholePLN(l.monthSums(month("2026-12")).k43).StringFixed(0), "December alone rounds to 0")

	dec, _ := l.VAT(month("2026-12"))
	assert.Len(t, dec.PurchaseRows, 1, "the ledger is December's")
	assert.Equal(t, "6", dec.P40.Add(dec.P42.Decimal).StringFixed(0), "the quarter's net, 6.00")
	assert.Equal(t, "1", dec.P43.StringFixed(0), "the quarter's 1.38")
	assert.Equal(t, "0 0 1 0 1 0 1", chainFigures(l, month("2026-12")))
	assert.Equal(t, "2027-01-25", dec.Due.String(), "the VAT-7K and its VAT are due on the 25th after the quarter")

	// back to monthly: January starts from the quarter's P_62
	jan, _ := l.VAT(month("2027-01"))
	assert.False(t, jan.LedgerOnly())
	assert.Empty(t, jan.Filing, "monthly")
	assert.Equal(t, "1", jan.P39.StringFixed(0))
}

// a quarter's refund is asked for in its VAT-7K: recorded for month 3; one
// recorded for month 1 or 2 is a problem
func TestVAT_QuarterRefund(t *testing.T) {
	in := quarterOfSmallPurchases(t)
	in.VATRefunds = []VATRefund{{Schema: SchemaVATRefund, Month: month("2026-12"), Amount: NewWholePLN(dec("1")), Days: 40, RecordedOn: mustDate("2027-01-10")}}
	l := Replay(in, nil, nil)
	assert.Equal(t, "0 0 1 0 1 1 0", chainFigures(l, month("2026-12")), "refunded from the quarter's surplus")
	assert.NotContains(t, joinProblems(l.Problems), "a month of a quarter filed quarterly")

	in.VATRefunds[0].Month = month("2026-11")
	l = Replay(in, nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "2026-11 is a month of a quarter filed quarterly, which has no declaration of its own: the quarter's refund goes with its third month, 2026-12")
	assert.Equal(t, "0 0 1 0 1 0 1", chainFigures(l, month("2026-12")), "a refund in month 2 is no part of the chain")
}

// a past quarter's figures from its months' rows: each field rounded once,
// the carry in P_39, no refund
func TestQuarterFigures(t *testing.T) {
	row := func(vat string) PurchaseRow {
		return PurchaseRow{SupplierCountry: "PL", K42: money("2.00"), K43: money(vat)}
	}
	months := []VATMonth{
		{Rows: []JPKRow{{K11: money("1000.40")}}, PurchaseRows: []PurchaseRow{row("0.46")}},
		{Rows: []JPKRow{{K11: money("1000.40")}}, PurchaseRows: []PurchaseRow{row("0.46")}},
		{ImportRows: []ImportRow{{Field: FieldImportEU, Net: money("100.00"), VAT: money("23.00")}}, PurchaseRows: []PurchaseRow{row("0.46")}},
	}
	d := QuarterFigures(months, NewWholePLN(dec("50")))
	assert.Equal(t, "2001", d.P11.StringFixed(0), "2000.80, rounded once")
	assert.Equal(t, "2101", d.P37.StringFixed(0))
	assert.Equal(t, "23", d.P38.StringFixed(0))
	assert.Equal(t, "6 1", d.P42.StringFixed(0)+" "+d.P43.StringFixed(0), "1.38 VAT, rounded once")
	assert.Equal(t, "50 51", d.P39.StringFixed(0)+" "+d.P48.StringFixed(0))
	assert.Equal(t, "0 28 28", d.P51.StringFixed(0)+" "+d.P53.StringFixed(0)+" "+d.P62.StringFixed(0))
	assert.True(t, d.P54.IsZero(), "no refund")
}

// polishPurchase is a Polish invoice of 100.00 net with vat on day
func polishPurchase(t *testing.T, number, day, vat string) DomesticPurchase {
	t.Helper()
	gross := NewMoney(dec("100").Add(dec(vat))).StringFixed(2)
	return decodeDomestic(t, `{"schema": "domestic-purchase/v1", "number": "`+number+`", "issue_date": "`+day+`", "currency": "PLN",
	  "supplier": {"name": "Sklep", "nip": "3333333333"},
	  "lines": [{"name": "Desk", "net": "100.00", "vat_rate": "23", "vat": "`+vat+`"}],
	  "net_total": "100.00", "vat_total": "`+vat+`", "gross_total": "`+gross+`",
	  "source": {"file": "`+number+`.pdf", "sha256": "`+testSHA+`"}}`)
}

// closedQ4: September filed monthly, Q4 filed quarterly on the accrual
// method with a purchase in October and one in December, each of the four
// months closed in turn; octVAT is October's VAT
func closedQ4(t *testing.T, octVAT string) (Inputs, []PeriodExport) {
	t.Helper()
	in := quarterlyChainInputs(t)
	in.DomesticPurchases = append(in.DomesticPurchases,
		StoredDomesticPurchase{Invoice: polishPurchase(t, "FV/O/1", "2026-10-15", octVAT)},
		StoredDomesticPurchase{Invoice: polishPurchase(t, "FV/D/1", "2026-12-15", "23.00")})
	var snaps []PeriodExport
	for _, m := range []Month{september, october, november, NewMonth(2026, time.December)} {
		l := Replay(in, nil, ClosedFrom(snaps))
		snaps = append(snaps, closeMonth(t, l, m, "c-"+m.String()))
	}
	return in, snaps
}

// reprice sets October's purchase to vat, as a corrected input would
func reprice(t *testing.T, in *Inputs, vat string) {
	t.Helper()
	for i, d := range in.DomesticPurchases {
		if d.Invoice.Number == "FV/O/1" {
			in.DomesticPurchases[i].Invoice = polishPurchase(t, "FV/O/1", "2026-10-15", vat)
		}
	}
}

func problemsOf(l *Ledger, kind string) string {
	var out []string
	for _, p := range problemsOfKind(l, kind) {
		out = append(out, ProblemText(p))
	}
	return strings.Join(out, "\n")
}

// a change in month 1 while month 3 is open: month 1's ledger korekta only;
// the quarter's declaration takes the change when written
func TestKorekta_QuarterlyMonth1BeforeTheQuarterIsFiled(t *testing.T) {
	in, snaps := closedQ4(t, "23.00")
	snaps = snaps[:2] // September and October closed, the quarter open
	reprice(t, &in, "46.00")
	l := Replay(in, nil, ClosedFrom(snaps))
	assert.Contains(t, problemsOf(l, KindClosedVATChanged), "purchase sklep--FV-O-1 in 2026-10")
	assert.NotContains(t, problemsOf(l, KindClosedVATChanged), "VAT-7K")
	assert.NotEmpty(t, l.JPKV7MBlockers(NewMonth(2026, time.December)), "the quarter waits for October's korekta")

	oct, err := l.Amend(october, "the October invoice corrected")
	require.NoError(t, err)
	assert.True(t, oct.VAT.LedgerOnly())
	l = Replay(in, nil, ClosedFrom(append(snaps[:1], oct)))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))
	dec, _ := l.VAT(NewMonth(2026, time.December))
	assert.Equal(t, "69", dec.P43.StringFixed(0), "46 of October and 23 of December")
}

// the quarter filed, and a change in month 1 that moves no whole-PLN figure
// of its VAT-7K: month 1's ledger korekta only
func TestKorekta_QuarterFiledFiguresUnmoved(t *testing.T) {
	in, snaps := closedQ4(t, "23.00")
	reprice(t, &in, "23.20")
	l := Replay(in, nil, ClosedFrom(snaps))
	assert.Contains(t, problemsOf(l, KindClosedVATChanged), "purchase sklep--FV-O-1 in 2026-10")
	assert.NotContains(t, problemsOf(l, KindClosedVATChanged), "VAT-7K", "46.20 is still 46")
}

// the quarter filed, and a change in month 1 that moves its VAT-7K: month
// 1's ledger korekta, then the declaration's
func TestKorekta_QuarterFiledFiguresMoved(t *testing.T) {
	in, snaps := closedQ4(t, "23.00")
	reprice(t, &in, "46.00")
	l := Replay(in, nil, ClosedFrom(snaps))
	problems := problemsOf(l, KindClosedVATChanged)
	assert.Contains(t, problems, "purchase sklep--FV-O-1 in 2026-10")
	assert.Contains(t, problems, "the VAT-7K of 2026-Q4: filed with P_38 0 and P_48 144, the quarter's months now give P_38 0 and P_48 167; write the korekta of its declaration (aga books jpk-v7k 2026-12), file it, and run: aga books period amend 2026-12")

	_, err := l.Amend(NewMonth(2026, time.December), "the quarter")
	assert.EqualError(t, err, "2026-10 changed too, and VAT carries from month to month: amend 2026-10 first")
	oct, err := l.Amend(october, "the October invoice corrected")
	require.NoError(t, err)

	snaps[1] = oct
	l = Replay(in, nil, ClosedFrom(snaps))
	require.Len(t, l.quarterDiffs, 1, "the declaration still waits")
	decAmended, err := l.Amend(NewMonth(2026, time.December), "the quarter's korekta")
	require.NoError(t, err)
	var k Korekta
	for _, kk := range decAmended.KorektaNeeded {
		if kk.Document == DocumentVATQuarter {
			k = kk
		}
	}
	assert.Equal(t, "VAT-7K 2026-Q4", k.Invoice)
	assert.Equal(t, "-144.00 -167.00", k.OldPLN.StringFixed(2)+" "+k.NewPLN.StringFixed(2), "the surplus, as filed and now")
	assert.Equal(t, "167", decAmended.VAT.P48.StringFixed(0))

	snaps[3] = decAmended
	l = Replay(in, nil, ClosedFrom(snaps))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged), "both korekty filed")
}

// aga next gives a quarterly month both rhythms: the ledger and VAT-UE every
// month, the VAT-7K and its VAT after the quarter
func TestNextSteps_QuarterlyMonths(t *testing.T) {
	in := quarterlyChainInputs(t)
	in.Settings.JPK = jpkBlock()
	in.Settings.JPK.Email = "jan@example.com"
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{}
	}
	snaps := []PeriodExport{closeMonth(t, Replay(in, nil, nil), september, "c1")}
	l := Replay(in, nil, ClosedFrom(snaps))
	oct := stepTitled(t, l.NextSteps(mustDate("2026-11-05"), NextOptions{}), "File 2026-10")
	assert.Contains(t, oct.Why[0], "PPE and DRA are due on 2026-11-20, the JPK_V7K ledger on 2026-11-25; the VAT-7K of 2026-Q4 and its VAT on 2027-01-25")
	assert.Contains(t, strings.Join(oct.Commands, "\n"), "aga books jpk-v7k 2026-10 --validate   # the JPK_V7K to upload in Klient JPK WEB")
	assert.NotContains(t, strings.Join(oct.Commands, "\n"), "jpk-v7m")

	snaps = append(snaps, closeMonth(t, l, october, "c2"))
	l = Replay(in, nil, ClosedFrom(snaps))
	snaps = append(snaps, closeMonth(t, l, november, "c3"))
	l = Replay(in, nil, ClosedFrom(snaps))
	dec := stepTitled(t, l.NextSteps(mustDate("2027-01-05"), NextOptions{}), "File 2026-12")
	assert.Contains(t, dec.Why[0], "PPE and DRA are due on 2027-01-20; the JPK_V7K with the VAT-7K of 2026-Q4 and its VAT on 2027-01-25")
}

// the last two of the 12 months from the VAT registration under the cash
// method remind that quarterly filing follows, never naming its quarter
func TestSettings_Ust3aReminder(t *testing.T) {
	s := Settings{VATRegistration: NewMonth(2025, time.November), Periods: []SettingsPeriod{{From: NewMonth(2025, time.November), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion}}}
	assert.Empty(t, s.ust3aReminder(NewMonth(2026, time.August)))
	for _, m := range []Month{NewMonth(2026, time.September), NewMonth(2026, time.October)} {
		got := s.ust3aReminder(m)
		require.Len(t, got, 1, m.String())
		assert.Equal(t, `the 12 months of art. 99 ust. 3a pkt 1 from your VAT registration in 2025-11 end with 2026-10: after them a small taxpayer on the cash method files VAT for quarters (JPK_V7K); ask your accountant from which quarter, and set "vat_filing": "quarterly" in settings.json from it`, got[0])
	}
	assert.Empty(t, s.ust3aReminder(NewMonth(2026, time.November)), "after the 12 months the warning takes over")
	s.Periods[0].VATMethod = VATAccrual
	assert.Empty(t, s.ust3aReminder(NewMonth(2026, time.October)), "accrual may stay monthly")
}

// a changed closed quarterly month names the JPK_V7K korekta
func TestNextSteps_QuarterlyKorekta(t *testing.T) {
	in, snaps := closedQ4(t, "23.00")
	in.Settings.JPK = jpkBlock()
	reprice(t, &in, "46.00")
	l := Replay(in, nil, ClosedFrom(snaps))
	var cmds []string
	for _, s := range l.NextSteps(mustDate("2027-01-10"), NextOptions{}) {
		cmds = append(cmds, s.Commands...)
	}
	joined := strings.Join(cmds, "\n")
	assert.Contains(t, joined, "aga books jpk-v7k")
	assert.Contains(t, joined, "the JPK_V7K korekta to file")
	assert.NotContains(t, joined, "the JPK_V7M korekta to file")
}

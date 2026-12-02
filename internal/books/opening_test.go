package books

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startInputs is testInputs (a September invoice) with the books starting in
// October: the invoice is from before the books
func startInputs(t *testing.T, start Month) Inputs {
	t.Helper()
	in := testInputs(t)
	in.Opening = &Opening{Schema: SchemaOpening, Start: start, YTDRevenue: NewMoney(dec("0")), PITCarry: NewMoney(dec("0"))}
	return in
}

func adjustment(date, document, amount string) RegisterAdjustment {
	return RegisterAdjustment{Schema: SchemaAdjustment, Date: mustDate(date), Document: document, Amount: NewMoney(dec(amount)), Reason: "korekta " + document}
}

func TestStart_PreStartInputsDoNotOpenMonths(t *testing.T) {
	in := startInputs(t, october)
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-10-18"), ForMonth: september, Social: NewMoney(dec("1788.29")), Health: NewMoney(dec("483.95"))}}

	l := Replay(in, nil, nil)
	assert.Equal(t, []string{"2026-10"}, monthStrings(l.Open))
	assert.Empty(t, l.Register[2026], "the September revenue was booked before aga")
	assert.True(t, l.Export(october).PIT.Revenue.IsZero())
}

func TestStart_EmptyBooksOpenTheStartMonth(t *testing.T) {
	l := Replay(Inputs{Settings: testInputs(t).Settings, Opening: &Opening{Start: NewMonth(2026, time.January)}}, nil, nil)
	assert.Equal(t, []string{"2026-01"}, monthStrings(l.Open))
}

func TestStart_RegisterContinuesFromOpeningLP(t *testing.T) {
	in := startInputs(t, september)
	in.Opening.RegisterLastLP = 7

	l := Replay(in, nil, nil)
	require.Len(t, l.Register[2026], 1)
	assert.Equal(t, 8, l.Register[2026][0].LP)

	// January of the next year starts from 1 again
	addSale(t, &in, "FV/2027/01/001", "2027-01-31", "100", "2027-02-02")
	in.FX = append(in.FX, rates("2027-01-15", "2027-01-31"))
	l = Replay(in, nil, nil)
	require.Len(t, l.Register[2027], 1)
	assert.Equal(t, 1, l.Register[2027][0].LP)
}

func TestStart_Adjustments(t *testing.T) {
	in := startInputs(t, october)
	in.Adjustments = []RegisterAdjustment{adjustment("2026-10-15", "FV/2026/08/003", "-120.00")}

	l := Replay(in, nil, nil)
	require.Empty(t, l.Problems)
	oct := l.Export(october)
	require.Len(t, oct.Register, 1)
	assert.Equal(t, "FV/2026/08/003", oct.Register[0].Document)
	assert.Equal(t, "korekta FV/2026/08/003", oct.Register[0].Notes)
	assert.Equal(t, 1, oct.Register[0].LP)
	assert.Equal(t, "-120.00", oct.PIT.Revenue.StringFixed(2))

	// an adjustment alone opens its month
	in.Adjustments = append(in.Adjustments, adjustment("2026-12-02", "FV/2026/07/001", "50.00"))
	assert.Equal(t, []string{"2026-10", "2026-11", "2026-12"}, monthStrings(Replay(in, nil, nil).Open))
}

func TestStart_AdjustmentInClosedMonthIsNotACorrection(t *testing.T) {
	in := startInputs(t, october)
	in.Adjustments = []RegisterAdjustment{adjustment("2026-10-15", "FV/2026/08/003", "-120.00")}
	l := Replay(in, nil, nil)
	snap := closeMonth(t, l, october, "c1")

	after := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, after.diffs)
	assert.Empty(t, after.Problems)
	assert.Equal(t, Change{Period: october}, ClassifyChange(snap, after, l))
}

func TestStart_AmendNumbersAfterOpeningLP(t *testing.T) {
	in := startInputs(t, october)
	snap := closeMonth(t, Replay(in, nil, nil), october, "c1") // nothing in October

	// a pre-books correction that should have been in October
	in.Adjustments = []RegisterAdjustment{adjustment("2026-10-20", "FV/2026/08/003", "-120.00")}
	in.Corrections = []Correction{{Invoice: "FV/2026/08/003", Period: october, Target: CorrectOriginal, DecidedOn: mustDate("2026-11-03"), Reason: "late"}}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	require.Len(t, l.diffs, 1)

	july := startInputs(t, NewMonth(2026, time.July))
	july.Opening.RegisterLastLP = 7
	july.Opening.YTDRevenue = NewMoney(dec("10000"))
	july.Sales = nil
	julySnap := closeMonth(t, Replay(july, nil, nil), NewMonth(2026, time.July), "c1")
	july.Adjustments = []RegisterAdjustment{adjustment("2026-07-20", "FV/2026/05/002", "-50.00")}
	july.Corrections = []Correction{{Invoice: "FV/2026/05/002", Period: NewMonth(2026, time.July), Target: CorrectOriginal, DecidedOn: mustDate("2026-08-03"), Reason: "late"}}
	v2, err := Replay(july, nil, ClosedFrom([]PeriodExport{julySnap})).Amend(NewMonth(2026, time.July), "korekta filed")
	require.NoError(t, err)
	require.Len(t, v2.Register, 1)
	assert.Equal(t, 8, v2.Register[0].LP, "an amend in an empty start-year month continues after register_last_lp")
}

func TestStart_Problems(t *testing.T) {
	in := startInputs(t, october)
	in.Adjustments = []RegisterAdjustment{adjustment("2026-09-15", "FV/2026/08/003", "-120.00")}
	closed := []Closed{{Month: september}}

	l := Replay(in, nil, closed)
	byKind := map[string]Problem{}
	for _, p := range l.Problems {
		byKind[p.Kind] = p
	}
	require.Contains(t, byKind, "start_after_closed")
	assert.Empty(t, byKind["start_after_closed"].Period, "blocks every month")
	require.Contains(t, byKind, "before_start")
	assert.Equal(t, "2026-10", byKind["before_start"].Period)
}

// rates returns a fetch covering from..to with business-day rates 4.2000 + day/10000
func rates(from, to string) FXRates {
	f := FXRates{Schema: SchemaFXRates, Source: "nbp", Currency: "EUR", Covered: Period{From: mustDate(from), To: mustDate(to)}}
	for d := f.Covered.From; !d.After(f.Covered.To); d = d.AddDays(1) {
		if wd := d.Time().Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		f.Rates = append(f.Rates, FXRate{Table: "T-" + d.String(), EffectiveDate: d, Rate: NewRate(dec("4.2000").Add(dec("0.0001").Mul(dec(d.Time().Format("2")))))})
	}
	return f
}

func TestStart_FXDifferenceOfPreStartInvoice(t *testing.T) {
	in := startInputs(t, october)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}

	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, l.Problems)
	oct := l.Export(october)
	require.Len(t, oct.Register, 1)
	assert.Equal(t, "-8.00", oct.Register[0].Amount.StringFixed(2), "5000 × (4.2013 - 4.2029), against the September rate")
	assert.Equal(t, 1, oct.Register[0].LP)
	assert.Equal(t, "-8.00", oct.PIT.Revenue.StringFixed(2))
	assert.Empty(t, oct.VAT.Rows, "completion tax point: the VAT was settled in September, before the books")
	assert.Empty(t, l.Register[2026][1:], "no September line")
}

func TestStart_PreStartInvoicePaidInTheBooks(t *testing.T) {
	in := startInputs(t, october)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-09-25", "2000", 1), pay("FV/2026/09/001", "2026-10-14", "3000", 1)}

	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, l.Problems)
	oct := l.Export(october)

	assert.Empty(t, oct.VAT.Rows, "the VAT of a September service belongs to September, before the books")
	require.Len(t, oct.Register, 1)
	assert.Equal(t, "-4.80", oct.Register[0].Amount.StringFixed(2), "difference only on the 3000 paid in the books")
}

func TestStart_SettingsFromTheStartMonth(t *testing.T) {
	in := startInputs(t, october)
	in.Settings.Periods = []SettingsPeriod{in.Settings.Periods[1]}
	in.Settings.Periods[0].From = october
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}

	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, l.Problems, "a September invoice uses the settings in force at the start")
	assert.Len(t, l.Sales[0].FXDifferences, 1)
}

func TestStart_MissingPreStartRateBlocksTheStartMonth(t *testing.T) {
	in := startInputs(t, october)
	in.FX = []FXRates{rates("2026-10-01", "2026-10-31")} // no September rates
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}

	l := Replay(in, nil, nil)
	require.Len(t, l.Problems, 1)
	assert.Equal(t, "fx_missing", l.Problems[0].Kind)
	assert.Equal(t, "2026-10", l.Problems[0].Period, "re-scoped from September to the start month")

	_, err := l.Close(october)
	assert.ErrorContains(t, err, "EUR rate for 2026-09-30: not fetched yet")
}

func TestStart_NeededFXDates(t *testing.T) {
	in := startInputs(t, october)
	in.FX = nil
	assert.Empty(t, Replay(in, nil, nil).NeededFXDates(), "an unpaid pre-start invoice needs no rate")

	in.Payments = []Payment{pay("FV/2026/09/001", "2026-09-25", "2000", 1), pay("FV/2026/09/001", "2026-10-14", "3000", 1)}
	got := Replay(in, nil, nil).NeededFXDates()
	assert.Equal(t, []string{"2026-09-30", "2026-10-14"}, dateStrings(got["EUR"]), "the revenue date for the difference; not the pre-start payment")
}

func TestStart_JanuaryDeductsDecemberZUS(t *testing.T) {
	in := startInputs(t, october)
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-10-19"), ForMonth: september, Social: NewMoney(dec("1788.29")), Health: NewMoney(dec("483.95"))}}
	addSale(t, &in, "FV/2026/10/001", "2026-10-31", "1000", "2026-11-04")
	in.FX = append(in.FX, rates("2026-10-15", "2026-10-31"))

	l := Replay(in, nil, nil)
	require.Empty(t, l.Problems)
	assert.Equal(t, []string{"2026-10"}, monthStrings(l.Open), "the September ZUS never opens September")
	oct := l.Export(october)
	assert.Equal(t, "1788.29", oct.PIT.SocialPaid.StringFixed(2), "September's ZUS paid in October is October's deduction")
	assert.Equal(t, "241.98", oct.PIT.HealthPaidHalf.StringFixed(2))
}

func TestStart_MidYearOpening(t *testing.T) {
	july := NewMonth(2026, time.July)
	in := startInputs(t, july)
	in.Sales = nil
	in.Opening.RegisterLastLP = 7
	in.Opening.YTDRevenue = NewMoney(dec("59000"))
	in.Opening.PITCarry = NewMoney(dec("500"))
	addSale(t, &in, "FV/2026/07/001", "2026-07-31", "500", "2026-08-03")
	in.FX = []FXRates{rates("2026-07-15", "2026-07-31")}
	in.ZUS = []ZUSPayment{
		{Date: mustDate("2026-06-18"), ForMonth: NewMonth(2026, time.June), Social: NewMoney(dec("5000")), Health: NewMoney(dec("0"))},
		{Date: mustDate("2026-07-20"), ForMonth: july, Social: NewMoney(dec("1000")), Health: NewMoney(dec("0"))},
	}

	l := Replay(in, nil, nil)
	require.Empty(t, l.Problems)
	e := l.Export(july)

	require.Len(t, e.Register, 1)
	assert.Equal(t, 8, e.Register[0].LP)
	// 500 EUR at 4.2030 (30 July) = 2101.50; minus July ZUS 1000 and the 500 carry
	assert.Equal(t, "2101.50", e.PIT.Revenue.StringFixed(2))
	assert.Equal(t, "500.00", e.PIT.CarryIn.StringFixed(2))
	assert.Equal(t, "1000.00", e.PIT.SocialPaid.StringFixed(2), "June ZUS was before the books")
	assert.Equal(t, "602", e.PIT.Base.StringFixed(0))
	// 59 000 + 2 101.50 less July's 1 000 social contributions crosses the 60 000
	// threshold (June's, paid before the books, would come from ytd_social_paid)
	assert.Equal(t, "60101.50", e.ZUS.HealthBracket.Basis.StringFixed(2))
	assert.Equal(t, "806.58", e.ZUS.Expected.Health.StringFixed(2))
}

func TestAdjustment_RateOfALegacyFile(t *testing.T) {
	in := startInputs(t, october)
	legacy := adjustment("2026-10-15", "FV/2026/08/003", "120.00")
	withRate := adjustment("2026-10-16", "FV/2026/08/004", "50.00")
	withRate.Rate = NewFraction(dec("0.085"))
	in.Adjustments = []RegisterAdjustment{legacy, withRate}
	in.Settings.RyczaltRate = NewFraction(dec("0.15"))

	l := Replay(in, nil, nil)
	require.Empty(t, l.Problems)
	require.Len(t, l.Register[2026], 2)
	assert.Equal(t, "0.15", l.Register[2026][0].Rate.String(), "a file without a rate follows the settings in an open month")
	assert.Equal(t, "0.085", l.Register[2026][1].Rate.String())

	withRate.Rate = NewFraction(dec("0.2"))
	assert.Contains(t, joinProblems(withRate.Validate()), "rate 0.2 is not a supported ryczałt rate")
}

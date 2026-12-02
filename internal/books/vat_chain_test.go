package books

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var november = NewMonth(2026, time.November)

// chainFigures lists P_38, P_39, P_48, P_51, P_53, P_54 and P_62 of month m
func chainFigures(l *Ledger, m Month) string {
	v, _ := l.VAT(m)
	return strings.Join([]string{v.P38.StringFixed(0), v.P39.StringFixed(0), v.P48.StringFixed(0), v.P51.StringFixed(0),
		v.P53.StringFixed(0), v.P54.StringFixed(0), v.P62.StringFixed(0)}, " ")
}

// chainInputs: the workstation invoice deducted in October (2760 + 115 VAT),
// November kept open by a ZUS payment, and a non-deductible US subscription
// paid in November, self-assessed at 174
func chainInputs(t *testing.T) Inputs {
	t.Helper()
	in := accrualInputs(t, decodeDomestic(t, domesticJSON))
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-11-18"), ForMonth: november, Social: NewMoney(dec("1")), Health: NewMoney(dec("1"))}}
	return in
}

func TestVATChain_AcrossOpenMonths(t *testing.T) {
	in := chainInputs(t)
	l := Replay(in, nil, nil)
	require.Equal(t, []string{"2026-09", "2026-10", "2026-11"}, monthStrings(l.Open))

	sep, _ := l.VAT(september)
	assert.True(t, sep.P48.IsZero() && sep.P39.IsZero(), "nothing deducted, nothing carried")
	assert.Equal(t, "0 0 2875 0 2875 0 2875", chainFigures(l, october))
	assert.Equal(t, "0 2875 2875 0 2875 0 2875", chainFigures(l, november), "carried as P_39")

	no := false
	us := decodePurchase(t, usPurchaseJSON)
	us.Deductible = &no
	us.IssueDate, us.ServicePeriod = mustDate("2026-11-03"), Period{From: mustDate("2026-11-03"), To: mustDate("2027-11-02")}
	us.Payments = []DocumentPayment{{Date: mustDate("2026-11-03"), Amount: NewMoney(dec("199.00"))}}
	in.Purchases = []StoredPurchase{{Invoice: us}}
	in.FX = append(in.FX, usdRates("2026-10-20", "2026-11-30"))
	l = Replay(in, nil, nil)
	nov, _ := l.VAT(november)
	assert.Equal(t, "2701", nov.P53.StringFixed(0), "the self-assessed VAT is paid from the carried surplus")
	assert.Equal(t, nov.P28.StringFixed(0)+" 2875 2875 0 2701 0 2701", chainFigures(l, november))
	assert.Equal(t, "0", nov.VATDue.StringFixed(0))
}

func TestVATChain_DueWhenNoSurplus(t *testing.T) {
	no := false
	us := decodePurchase(t, usPurchaseJSON)
	us.Deductible = &no
	l := Replay(purchaseInputs(t, us), nil, nil)
	assert.Equal(t, "174 0 0 174 0 0 0", chainFigures(l, september))
	v, _ := l.VAT(september)
	assert.Equal(t, "174", v.VATDue.StringFixed(0), "vat_due is P_51")
}

func TestVATChain_OpeningCarryIn(t *testing.T) {
	in := startInputs(t, NewMonth(2026, time.January))
	in.Opening.VATCarryIn = NewWholePLN(dec("500"))
	assert.Empty(t, in.Opening.Validate(), "a VAT surplus carries into January")
	l := Replay(in, nil, nil)
	jan := NewMonth(2026, time.January)
	assert.Equal(t, "0 500 500 0 500 0 500", chainFigures(l, jan))
	assert.Equal(t, "0 500 500 0 500 0 500", chainFigures(l, NewMonth(2026, time.February)), "and on")

	in.Opening.VATCarryIn = NewWholePLN(dec("-1"))
	assert.Contains(t, joinProblems(in.Opening.Validate()), "vat_carry_in cannot be negative")
}

func TestVATChain_FirstOpenMonthUsesTheFiledCarry(t *testing.T) {
	in := closablePurchaseInputs(t)
	in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: decodeDomestic(t, domesticEURJSON)}}
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Equal(t, "98", snap.VAT.P62.StringFixed(0), "97.78 deducted in September, carried")

	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Equal(t, "0 98 98 0 98 0 98", chainFigures(l, october))

	// a snapshot closed before P_62 existed carries its vat_surplus
	legacy := snap
	legacy.VAT.P62, legacy.VAT.LegacySurplus = WholePLN{}, NewWholePLN(dec("3"))
	l = Replay(in, nil, ClosedFrom([]PeriodExport{roundTrip(t, legacy)}))
	assert.Equal(t, "0 3 3 0 3 0 3", chainFigures(l, october))
}

func TestVATChain_NoFiguresWithoutPurchases(t *testing.T) {
	b, err := MarshalExport(Replay(testInputs(t), nil, nil).Export(september))
	require.NoError(t, err)
	for _, field := range []string{"p_38", "p_39", "p_48", "p_51", "p_53", "p_62", "refund_days"} {
		assert.NotContains(t, string(b), `"`+field+`"`)
	}
}

func TestWriteSummary_Chain(t *testing.T) {
	l := Replay(chainInputs(t), nil, nil)
	print := func(lang i18n.Lang) string {
		setLang(t, lang)
		var buf bytes.Buffer
		WriteSummary(&buf, l.Export(november))
		return squash(buf.String())
	}
	en := print(i18n.EN)
	assert.Contains(t, en, " P_38 0 P_39 2875 P_48 2875 P_51 0\n")
	assert.Contains(t, en, " VAT surplus (nadwyżka) P_53 2875: refund P_54 0, carried to the next month P_62 2875\n")
	assert.Contains(t, print(i18n.PL), " nadwyżka VAT naliczonego nad należnym P_53 2875: zwrot P_54 0, do przeniesienia na następny miesiąc P_62 2875\n")
}

func refund(month Month, amount string, days int) VATRefund {
	return VATRefund{Schema: SchemaVATRefund, Month: month, Amount: NewWholePLN(dec(amount)), Days: days, RecordedOn: mustDate("2026-12-01")}
}

func TestVATChain_Refund(t *testing.T) {
	in := chainInputs(t)
	in.VATRefunds = []VATRefund{refund(october, "2000", 60)}
	l := Replay(in, nil, nil)
	assert.Equal(t, "0 0 2875 0 2875 2000 875", chainFigures(l, october))
	assert.Equal(t, "0 875 875 0 875 0 875", chainFigures(l, november), "only the rest is carried")
	oct, _ := l.VAT(october)
	assert.Equal(t, 60, oct.RefundDays)
	assert.Empty(t, problemsOfKind(l, KindVATRefundExceeds))

	in.VATRefunds = []VATRefund{refund(october, "3000", 180)}
	l = Replay(in, nil, nil)
	found := problemsOfKind(l, KindVATRefundExceeds)
	require.Len(t, found, 1)
	assert.Equal(t, "2026-10", found[0].Period)
	assert.Equal(t, "VAT refund 2026-10: refund 3000 PLN is more than the surplus 2875 PLN; file a korekta of the refund and run: aga books vat-refund 2026-10 --amount ... --reason ...", found[0].String())
	assert.Equal(t, "0 0 2875 0 2875 2875 0", chainFigures(l, october), "never more than the surplus, and the problem blocks closing")
}

func TestRefundTerms_ByPeriod(t *testing.T) {
	jan, feb := NewMonth(2026, time.January), NewMonth(2026, time.February)
	assert.Equal(t, [2]int{60, 180}, RefundTerms(jan))
	assert.Equal(t, [2]int{40, 180}, RefundTerms(feb))
	assert.True(t, IsRefundTerm(jan, 60))
	assert.False(t, IsRefundTerm(jan, 40), "40 days is the basic term only from February 2026")
	assert.True(t, IsRefundTerm(feb, 40))
	assert.False(t, IsRefundTerm(feb, 60), "JPK_V7M(3) has no 60-day refund")
	assert.True(t, IsRefundTerm(jan, 180))
	assert.True(t, IsRefundTerm(feb, 180))
}

// a refund recorded with a term its month does not have is a problem of that
// open month only, and the figures keep what is recorded
func TestVATRefund_TermOfTheMonth(t *testing.T) {
	in := chainInputs(t)
	in.VATRefunds = []VATRefund{refund(october, "100", 60)}
	l := Replay(in, nil, nil)
	found := problemsOfKind(l, KindVATRefundTerm)
	require.Len(t, found, 1)
	assert.Equal(t, "2026-10", found[0].Period)
	assert.Equal(t, "VAT refund 2026-10: recorded with a term of 60 days, but 2026-10 has 40 or 180 days; record it again: aga books vat-refund 2026-10 --amount 100 --days 40 --reason ...", found[0].String())
	v, _ := l.VAT(october)
	assert.Equal(t, 60, v.RefundDays)

	in.VATRefunds = []VATRefund{refund(october, "100", 40)}
	assert.Empty(t, problemsOfKind(Replay(in, nil, nil), KindVATRefundTerm))
}

func TestVATRefund_Input(t *testing.T) {
	assert.Empty(t, refund(october, "1", 60).Validate())
	r := refund(october, "0", 25)
	msg := joinProblems(r.Validate())
	assert.Contains(t, msg, "amount must be positive")
	assert.Contains(t, msg, "days 25 is not 40, 60 or 180")

	fsys := validInputsFS()
	fsys["inputs/vat-refunds/2026-10.json"] = &fstest.MapFile{Data: []byte(`{"schema":"vat-refund/v1","month":"2026-10","amount":"100","days":40,"recorded_on":"2026-11-02"}`)}
	fsys["inputs/vat-refunds/2026-12.json"] = &fstest.MapFile{Data: []byte(`{"schema":"vat-refund/v1","month":"2026-11","amount":"100","days":40,"recorded_on":"2026-11-02"}`)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	require.Len(t, in.VATRefunds, 1)
	assert.Contains(t, joinProblems(probs), "VAT refund for 2026-11 belongs at inputs/vat-refunds/2026-11.json")

	in.VATRefunds = []VATRefund{refund(NewMonth(2026, time.December), "1", 60)}
	l := Replay(in, nil, nil)
	assert.Contains(t, monthStrings(l.Open), "2026-12", "a refund record opens its month")
}

// quarterlyChainInputs: September deducts 97.78 (P_62 98), filed monthly; Q4
// is filed quarterly; ZUS payments keep November and December open
func quarterlyChainInputs(t *testing.T) Inputs {
	t.Helper()
	in := closablePurchaseInputs(t)
	in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: decodeDomestic(t, domesticEURJSON)}}
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
	in.Settings.Periods = append(in.Settings.Periods, SettingsPeriod{From: october, VATMethod: VATAccrual, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly})
	december := NewMonth(2026, time.December)
	in.ZUS = append(in.ZUS,
		ZUSPayment{Date: mustDate("2026-11-18"), ForMonth: november, Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))},
		ZUSPayment{Date: mustDate("2026-12-18"), ForMonth: december, Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))})
	return in
}

// the hazard of a ledger-only month: its snapshot has no P_62, which the
// chain must neither read as a zero carry nor as a legacy vat_surplus
func TestVATChain_QuarterlyMonthsPassTheCarry(t *testing.T) {
	in := quarterlyChainInputs(t)
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Equal(t, "98", sep.VAT.P62.StringFixed(0))

	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	oct, _ := l.VAT(october)
	assert.True(t, oct.LedgerOnly(), "October is month 1 of Q4")
	assert.Equal(t, "98", oct.Carry.StringFixed(0), "September's filed P_62 passes on")
	assert.True(t, oct.P39.IsZero() && oct.P62.IsZero() && oct.VATDue.IsZero(), "no declaration figures")

	octSnap := closeMonth(t, l, october, "c2")
	assert.True(t, octSnap.VAT.LedgerOnly(), "read back as a ledger-only month")
	assert.True(t, octSnap.VAT.LegacySurplus.IsZero(), "never a legacy vat_surplus")
	assert.Equal(t, "98", octSnap.VAT.CarriedOut().StringFixed(0), "not zero")

	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep, octSnap}))
	nov, _ := l.VAT(november)
	assert.True(t, nov.LedgerOnly(), "November is month 2")
	assert.Equal(t, "98", nov.Carry.StringFixed(0), "the carry does not reset after a closed month 1")
	dec, _ := l.VAT(NewMonth(2026, time.December))
	assert.False(t, dec.LedgerOnly(), "December is month 3")
	assert.Equal(t, "2026-10-01", dec.Quarter.From.String())
	assert.Equal(t, "98", dec.P39.StringFixed(0), "the quarter's declaration starts from September's P_62")
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged), "a closed month 1 filed no carry to differ from")
}

// a month filed monthly marshals exactly as it did before the quarterly
// fields existed
func TestVATMonth_MonthlyJSONUnchanged(t *testing.T) {
	in := quarterlyChainInputs(t)
	l := Replay(in, nil, nil)
	sep, _ := l.VAT(september)
	type plain VATMonth
	want, err := json.Marshal(plain(sep))
	require.NoError(t, err)
	got, err := json.Marshal(sep)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
	assert.NotContains(t, string(got), `"filing"`)
	assert.NotContains(t, string(got), `"carry"`)
}

// books whose quarterly filing starts at the books start take the opening
// carry-in into the quarter
func TestVATChain_QuarterlyFromTheBooksStart(t *testing.T) {
	in := startInputs(t, NewMonth(2026, time.January))
	in.Opening.VATCarryIn = NewWholePLN(dec("500"))
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATFiling = VATFilingQuarterly
		in.Settings.Periods[i].From = NewMonth(2026, time.January)
	}
	in.Settings.Periods = in.Settings.Periods[:1]
	l := Replay(in, nil, nil)
	jan, _ := l.VAT(NewMonth(2026, time.January))
	assert.Equal(t, "500", jan.Carry.StringFixed(0))
	assert.Equal(t, "0 500 500 0 500 0 500", chainFigures(l, NewMonth(2026, time.March)), "March declares the quarter from the carry-in")
}

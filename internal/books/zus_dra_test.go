package books

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// draModel builds month m's DRA model from what replay computes
func draModel(t *testing.T, l *Ledger, m Month) ZUSDRAModel {
	t.Helper()
	z, probs := l.ExpectedZUS(m)
	require.Empty(t, probs)
	d, err := l.ZUSDRAModel(m, z)
	require.NoError(t, err)
	return d
}

func settlementLine(s ZUSDRASettlement) string {
	return strconv.Itoa(s.Year) + " " + s.Revenue.StringFixed(2) + " " + s.AnnualBase.StringFixed(2) + " " + s.Annual.StringFixed(2) + " " +
		s.Declared.StringFixed(2) + " " + s.TopUp.StringFixed(2) + " " + s.Refund.StringFixed(2)
}

func contributionsLine(c ZUSDRAContributions) string {
	return c.Pension.StringFixed(2) + " " + c.Disability.StringFixed(2) + " " + c.Sickness.StringFixed(2) + " " + c.Accident.StringFixed(2)
}

// full ZUS with sickness on 5652 zł: the ZUS guide's May 2026 example
func TestZUSDRAModel_Full(t *testing.T) {
	l := zusLedger(t, nil) // full with sickness from 2026-07
	sep := NewMonth(2026, time.September)
	d := draModel(t, l, sep)
	assert.Equal(t, TitleFull, d.Code)
	assert.Equal(t, "0.0167", d.AccidentRate.String())
	assert.Equal(t, "5652.00 5652.00 5652.00", d.SocialBase.StringFixed(2)+" "+d.SicknessBase.StringFixed(2)+" "+d.AccidentBase.StringFixed(2))
	assert.Equal(t, "1103.27 452.16 138.47 94.39", contributionsLine(d.Insured))
	assert.Equal(t, "1788.29", d.Insured.Total().StringFixed(2))
	assert.Equal(t, "138.47", d.LabourFund.StringFixed(2))
	z, _ := l.ExpectedZUS(sep)
	assert.Equal(t, z.Expected.Health, d.Health)
	assert.Equal(t, NewMoney(HealthBase(l.Params[2026], z.HealthBracket.BaseFraction)), d.HealthBase)
	assert.Equal(t, ZUSDRATaxation{Revenue: z.HealthBracket.Basis, Base: d.HealthBase, Contribution: z.Expected.Health}, d.Taxation)
	assert.Equal(t, NewMoney(dec("1926.76").Add(d.Health.Decimal)).StringFixed(2), d.Due().StringFixed(2), "1788.29 + 138.47 + health")
	assert.Nil(t, d.Settlement)
	assert.Nil(t, d.Holiday)
	assert.Nil(t, d.SmallPlus)

	assert.Equal(t, d.Digest(), draModel(t, l, sep).Digest(), "the same model, the same digest")
	data, err := json.Marshal(z)
	require.NoError(t, err)
	var frozen ZUSMonth
	require.NoError(t, json.Unmarshal(data, &frozen))
	fromSnapshot, err := l.ZUSDRAModel(sep, frozen)
	require.NoError(t, err)
	assert.Equal(t, d.Digest(), fromSnapshot.Digest(), "a snapshot read back gives the same model")
	other := d
	other.Health = NewMoney(dec("1.00"))
	assert.NotEqual(t, d.Digest(), other.Digest())
}

// preferential without sickness: no sickness base, no Fundusz Pracy
func TestZUSDRAModel_Preferential(t *testing.T) {
	d := draModel(t, zusLedger(t, nil), NewMonth(2026, time.May))
	assert.Equal(t, TitlePreferential, d.Code)
	assert.Equal(t, "1441.80 0.00 1441.80", d.SocialBase.StringFixed(2)+" "+d.SicknessBase.StringFixed(2)+" "+d.AccidentBase.StringFixed(2))
	assert.Equal(t, "0.00", d.Insured.Sickness.StringFixed(2))
	assert.Equal(t, "0.00", d.LabourFund.StringFixed(2))
}

// ulga na start: health only
func TestZUSDRAModel_StartRelief(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-04"), month("2026-05"),
		zusRecord("2026-04", ZUSStartRelief, `"business_start":"2026-04-01"`))
	l.Params = map[int]Params{2026: paramsFor(t, 2026)}
	d := draModel(t, l, month("2026-05"))
	assert.Equal(t, TitleStartRelief, d.Code)
	assert.Equal(t, "0.00 0.00 0.00", d.SocialBase.StringFixed(2)+" "+d.SicknessBase.StringFixed(2)+" "+d.AccidentBase.StringFixed(2))
	assert.Equal(t, "0.00", d.Insured.Total().StringFixed(2))
	assert.Equal(t, d.Health, d.Due())
}

// the business's first month started after the 1st: the reduced base
func TestZUSDRAModel_PartialFirstMonth(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: NewMonth(2026, time.May), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-16")})
	d := draModel(t, Replay(in, nil, nil), NewMonth(2026, time.May))
	assert.Equal(t, TitlePreferential, d.Code)
	assert.Equal(t, "744.15", d.SocialBase.StringFixed(2), "1441.80 × 16 ÷ 31")
	assert.Equal(t, d.SocialBase, d.AccidentBase)
}

// a Mały ZUS Plus record's first month carries the cz. II, a later one not
func TestZUSDRAModel_SmallPlus(t *testing.T) {
	l := smallPlusLedger(t, "", "84000.00")
	jan, feb := month("2027-01"), month("2027-02")
	assert.True(t, l.ZUSDRACz2Month(jan))
	assert.False(t, l.ZUSDRACz2Month(feb))
	assert.False(t, l.ZUSDRACz2Month(month("2026-12")))

	d := draModel(t, l, jan)
	assert.Equal(t, TitleSmallPlus, d.Code)
	require.NotNil(t, d.SmallPlus)
	sp := d.SmallPlus
	assert.Equal(t, "2026 84000.00 42000.00 1726.03", strconv.Itoa(sp.Year)+" "+sp.Revenue.StringFixed(2)+" "+sp.Income.StringFixed(2)+" "+sp.Base.StringFixed(2))
	assert.Equal(t, "1726.03", d.SocialBase.StringFixed(2))

	assert.Nil(t, draModel(t, l, feb).SmallPlus)
}

// wakacje składkowe: the budget pays the social contributions, chorobowe as
// the decision or the books say, Fundusz Pracy waived
func TestZUSDRAModel_Holiday(t *testing.T) {
	l := zusLedger(t, nil)
	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-09")}
	d := draModel(t, l, month("2026-09"))
	require.NotNil(t, d.Holiday)
	assert.Equal(t, TitleHolidayFull, d.Holiday.Code)
	assert.True(t, d.Holiday.SicknessExempt)
	assert.Equal(t, "1103.27 452.16 138.47 94.39", contributionsLine(d.Holiday.Exempt))
	assert.Equal(t, "0.00 0.00 0.00 0.00", contributionsLine(d.Insured))
	assert.Equal(t, "0.00", d.LabourFund.StringFixed(2))
	assert.Equal(t, "5652.00 5652.00", d.SicknessBase.StringFixed(2)+" "+d.AccidentBase.StringFixed(2))
	assert.Equal(t, d.Health, d.Due())

	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessDue)}
	d = draModel(t, l, month("2026-09"))
	assert.False(t, d.Holiday.SicknessExempt)
	assert.Equal(t, "1103.27 452.16 0.00 94.39", contributionsLine(d.Holiday.Exempt))
	assert.Equal(t, "0.00 0.00 138.47 0.00", contributionsLine(d.Insured))
	assert.Equal(t, "5652.00", d.SicknessBase.StringFixed(2))

	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-05")}
	assert.Equal(t, TitleHolidayPreferential, draModel(t, l, month("2026-05")).Holiday.Code)
}

// April settles the year before: a top-up adds to the health to pay, a
// refund does not lower it
func TestZUSDRAModel_April(t *testing.T) {
	l := reconciliationLedger(t)
	apr := month("2027-04")
	d := draModel(t, l, apr)
	require.NotNil(t, d.Settlement)
	assert.Equal(t, "2026 70000.00 107544.00 9678.96 6452.66 3226.30 0.00", settlementLine(*d.Settlement))
	assert.Equal(t, "3710.25", d.Health.StringFixed(2), "483.95 and the top-up")
	assert.Equal(t, "483.95", d.Taxation.Contribution.StringFixed(2), "block XI keeps the month's own")

	z, _ := l.ExpectedZUS(apr)
	r := *z.HealthReconciliation
	r.Declared, r.Difference = NewMoney(dec("9700.00")), NewMoney(dec("-21.04"))
	z.HealthReconciliation = &r
	d, err := l.ZUSDRAModel(apr, z)
	require.NoError(t, err)
	assert.Equal(t, "0.00 21.04", d.Settlement.TopUp.StringFixed(2)+" "+d.Settlement.Refund.StringFixed(2))
	assert.Equal(t, "483.95", d.Health.StringFixed(2))

	// a snapshot frozen before the annual base: it is derived
	r.AnnualBase = nil
	d, err = l.ZUSDRAModel(apr, z)
	require.NoError(t, err)
	assert.Equal(t, "107544.00", d.Settlement.AnnualBase.StringFixed(2))
}

// the previous-year mode marks block XI 14
func TestZUSDRAModel_PreviousYear(t *testing.T) {
	l := zusLedger(t, nil)
	z, _ := l.ExpectedZUS(month("2026-09"))
	z.HealthBracket.BasisYear = 2025
	d, err := l.ZUSDRAModel(month("2026-09"), z)
	require.NoError(t, err)
	assert.True(t, d.Taxation.PreviousYear)
}

func TestZUSDRAModel_Refused(t *testing.T) {
	l := zusLedger(t, nil)
	z, _ := l.ExpectedZUS(month("2026-03"))
	_, err := l.ZUSDRAModel(month("2026-03"), z)
	assert.EqualError(t, err, "aga writes ZUS DRA files from 2026-04, the first settlement on the KEDU 5.7 forms; file 2026-03 with Płatnik or ePłatnik")

	_, err = l.ZUSDRAModel(month("2026-09"), ZUSMonth{Period: month("2026-09")})
	assert.EqualError(t, err, "no ZUS status in force in 2026-09")
	_, err = l.ZUSDRAModel(month("2026-09"), ZUSMonth{Period: month("2026-09"), ZUSType: ZUSSmallPlus})
	assert.EqualError(t, err, "Mały ZUS Plus: no contribution base, the income figures are missing")

	// April without a settlement, for a business older than the year
	rl := reconciliationLedger(t)
	apr := month("2027-04")
	az, _ := rl.ExpectedZUS(apr)
	az.HealthReconciliation = nil
	_, err = rl.ZUSDRAModel(apr, az)
	assert.EqualError(t, err, "the April DRA of 2027 needs the rozliczenie roczne of 2026, which aga cannot compute: add prev_year_revenue_after_social to inputs/opening.json, and record the health contributions declared for the whole of 2026 (aga books health-declared 2026 <amount>)")
	assert.Error(t, rl.DRAUncomputable(month("2025-09")), "no parameters for 2025 in this ledger")

	// a business started that year has nothing to settle
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: NewMonth(2026, time.February), Type: ZUSFull, BusinessStart: ptrDate("2026-02-01")})
	d := draModel(t, Replay(in, nil, nil), month("2026-04"))
	assert.Nil(t, d.Settlement)
}

func TestZUSDRAPaths(t *testing.T) {
	file, record := ZUSDRAPaths(month("2026-10"), 1)
	assert.Equal(t, "zus/2026/ZUS_DRA_2026-10.xml zus/2026/ZUS_DRA_2026-10.json", file+" "+record)
	file, record = ZUSDRAPaths(month("2026-10"), 2)
	assert.Equal(t, "zus/2026/ZUS_DRA_2026-10.v2.xml zus/2026/ZUS_DRA_2026-10.v2.json", file+" "+record)

	for _, rel := range []string{"zus/2026/ZUS_DRA_2026-10.json", "zus/2026/ZUS_DRA_2026-10.v2.json"} {
		m, v, ok := ParseZUSDRARecordPath(rel)
		require.True(t, ok, rel)
		_, again := ZUSDRAPaths(m, v)
		assert.Equal(t, rel, again)
	}
	for _, rel := range []string{"zus/2025/ZUS_DRA_2026-10.json", "zus/2026/ZUS_DRA_2026-10.v1.json", "jpk/2026/ZUS_DRA_2026-10.json", "zus/2026/ZUS_DRA_2026-10.xml"} {
		_, _, ok := ParseZUSDRARecordPath(rel)
		assert.False(t, ok, rel)
	}
}

// draRecord is version of month m's record for model, filed or not
func draRecord(t *testing.T, l *Ledger, m Month, model ZUSDRAModel, c ZUSDRAContent, version int, filed bool) ZUSDRARecord {
	t.Helper()
	h := FilingHeader{Schema: SchemaZUSDRA, Period: m, Version: version, Status: FilingGenerated, WrittenOn: mustDate("2026-10-06")}
	if filed {
		h.MarkFiled(FiledByClose, mustDate("2026-10-20"))
	}
	return l.ZUSDRARecordFor(m, model, c, h, "header")
}

func TestZUSDRAContent_Identifiers(t *testing.T) {
	l := zusLedger(t, nil)
	sep := month("2026-09")
	model := draModel(t, l, sep)
	changed := model
	changed.Health = NewMoney(dec("1.00"))

	c, err := l.ZUSDRAContent(sep, model, "")
	require.NoError(t, err)
	assert.Equal(t, ZUSDRAContent{DRA: true, DRAIdentifier: "01"}, c, "the first file")
	assert.Equal(t, []string{DocDRA}, c.Documents(model))

	c, err = l.ZUSDRAContent(sep, model, "02")
	require.NoError(t, err)
	assert.Equal(t, "02", c.DRAIdentifier, "an open month already filed by hand")

	l.ZUSDRA = map[Month][]ZUSDRARecord{sep: {draRecord(t, l, sep, model, ZUSDRAContent{DRA: true, DRAIdentifier: "01"}, 1, true)}}
	c, err = l.ZUSDRAContent(sep, model, "")
	require.NoError(t, err)
	assert.True(t, c.Nothing, "as filed")
	c, err = l.ZUSDRAContent(sep, changed, "")
	require.NoError(t, err)
	assert.Equal(t, ZUSDRAContent{DRA: true, DRAIdentifier: "02", Baseline: "v1"}, c)

	_, err = l.ZUSDRAContent(sep, changed, "01")
	assert.EqualError(t, err, "--identifier 01 is not above 01, the last identifier aga knows was sent for 2026-09")
	c, err = l.ZUSDRAContent(sep, changed, "03")
	require.NoError(t, err)
	assert.Equal(t, "03", c.DRAIdentifier, "a korekta 02 sent outside aga")
	_, err = l.ZUSDRAContent(sep, changed, "40")
	assert.EqualError(t, err, `--identifier "40" must be a number from 01 to 39`)

	// an unfiled candidate keeps its number when replaced
	l.ZUSDRA[sep] = append(l.ZUSDRA[sep], draRecord(t, l, sep, changed, ZUSDRAContent{DRA: true, DRAIdentifier: "02"}, 2, false))
	again := changed
	again.Health = NewMoney(dec("2.00"))
	c, err = l.ZUSDRAContent(sep, again, "")
	require.NoError(t, err)
	assert.Equal(t, "02", c.DRAIdentifier)

	// 39 is the last
	last := draRecord(t, l, sep, model, ZUSDRAContent{DRA: true, DRAIdentifier: "39"}, 1, true)
	l.ZUSDRA = map[Month][]ZUSDRARecord{sep: {last}}
	_, err = l.ZUSDRAContent(sep, changed, "")
	assert.EqualError(t, err, "a korekta of 2026-09 would take identifier 40, above 39, the last a payer's own DRA can have")
}

// a month closed without an aga file was filed as its snapshot froze it: a
// korekta needs the identifier from the user
func TestZUSDRAContent_ClosedWithoutAFile(t *testing.T) {
	l := zusLedger(t, nil)
	sep := month("2026-09")
	z, _ := l.ExpectedZUS(sep)
	l.Closed = []Closed{{Month: sep, ZUS: &z}}
	model := draModel(t, l, sep)

	c, err := l.ZUSDRAContent(sep, model, "")
	require.NoError(t, err)
	assert.True(t, c.Nothing)

	changed := model
	changed.Health = NewMoney(dec("1.00"))
	_, err = l.ZUSDRAContent(sep, changed, "")
	var need *IdentifierNeededError
	require.ErrorAs(t, err, &need)
	assert.EqualError(t, err, "the DRA of 2026-09 was filed outside aga, so aga does not know its identifier: give the korekta's with --identifier, the next number after the last one sent (02 after 01)")
	c, err = l.ZUSDRAContent(sep, changed, "02")
	require.NoError(t, err)
	assert.Equal(t, ZUSDRAContent{DRA: true, DRAIdentifier: "02", Baseline: "snapshot"}, c)
}

// the cz. II has its own state and number: alone when only it changed
func TestZUSDRAContent_Cz2(t *testing.T) {
	l := smallPlusLedger(t, "", "84000.00")
	jan := month("2027-01")
	model := draModel(t, l, jan)
	c, err := l.ZUSDRAContent(jan, model, "")
	require.NoError(t, err)
	assert.Equal(t, ZUSDRAContent{DRA: true, DRAIdentifier: "01", Cz2: true, Cz2Identifier: "01"}, c)
	assert.Equal(t, []string{DocDRA, DocDRA2}, c.Documents(model))
	rec := draRecord(t, l, jan, model, c, 1, true)
	require.NotNil(t, rec.Cz2)
	assert.True(t, rec.Matches(model))
	l.ZUSDRA = map[Month][]ZUSDRARecord{jan: {rec}}

	// the income figure changes, the clamped base does not
	onlyCz2 := model
	sp := *model.SmallPlus
	sp.Income = NewMoney(dec("42001.00"))
	onlyCz2.SmallPlus = &sp
	assert.False(t, rec.Matches(onlyCz2))
	c, err = l.ZUSDRAContent(jan, onlyCz2, "")
	require.NoError(t, err)
	assert.Equal(t, ZUSDRAContent{Cz2: true, Cz2Identifier: "02", Baseline: "v1"}, c)
	assert.Equal(t, []string{DocDRA2}, c.Documents(onlyCz2))
	next := draRecord(t, l, jan, onlyCz2, c, 2, true)
	assert.Equal(t, "01 02", next.DRA.Identifier+" "+next.Cz2.Identifier, "the DRA keeps its number")
	l.ZUSDRA[jan] = append(l.ZUSDRA[jan], next)

	// then the DRA alone
	onlyDRA := onlyCz2
	onlyDRA.Health = NewMoney(dec("1.00"))
	c, err = l.ZUSDRAContent(jan, onlyDRA, "")
	require.NoError(t, err)
	assert.Equal(t, ZUSDRAContent{DRA: true, DRAIdentifier: "02", Baseline: "v2"}, c)
	assert.Equal(t, "02 02", draRecord(t, l, jan, onlyDRA, c, 3, false).DRA.Identifier+" "+draRecord(t, l, jan, onlyDRA, c, 3, false).Cz2.Identifier)
}

// a holiday month's file holds the DRA and its two RCAs
func TestZUSDRAContent_HolidayDocuments(t *testing.T) {
	l := zusLedger(t, nil)
	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessExempt)}
	model := draModel(t, l, month("2026-09"))
	assert.Equal(t, []string{DocDRA, DocRCA, DocRCA}, ZUSDRAContent{DRA: true}.Documents(model))
}

func TestZUSDRABlockers(t *testing.T) {
	sep := month("2026-09")
	l := zusLedger(t, nil)
	assert.Empty(t, l.ZUSDRABlockers(sep))

	l.Problems = []Problem{
		newProblem(KindZUSStatus, i18n.M("ZUS status 2026-03"), "2026-03", i18n.M("an earlier month of the year")),
		newProblem(KindFXMissing, i18n.M("purchase X"), "", i18n.M("a purchase's missing rate")),
		newProblem(KindZUSUnderpaid, i18n.M("ZUS 2026-09"), "2026-09", i18n.M("a payment")),
		newProblem(KindClosedVATChanged, i18n.M("VAT 2026-08"), "2026-08", i18n.M("VAT")),
		newProblem(KindZUSStatus, i18n.M("ZUS status 2026-10"), "2026-10", i18n.M("a later month")),
		newProblem(KindZUSStatus, i18n.M("ZUS status 2025-05"), "2025-05", i18n.M("the year before")),
	}
	assert.Equal(t, []string{"ZUS status 2026-03: an earlier month of the year"}, l.ZUSDRABlockers(sep))
	got := l.ZUSDRABlockers(month("2027-04"))
	assert.NotContains(t, got, "ZUS status 2025-05: the year before", "April settles 2026, not 2025")

	l.Params[2027] = l.Params[2026]
	l.Problems = []Problem{newProblem(KindZUSStatus, i18n.M("ZUS status 2026-05"), "2026-05", i18n.M("the year before"))}
	assert.Contains(t, l.ZUSDRABlockers(month("2027-04")), "ZUS status 2026-05: the year before", "April settles 2026")
	assert.NotContains(t, l.ZUSDRABlockers(month("2027-03")), "ZUS status 2026-05: the year before")
	l.Problems = nil

	// a legacy holiday record, a DRA aga cannot compute
	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-09")}
	assert.Contains(t, l.ZUSDRABlockers(sep), "wakacje składkowe 2026-09 were recorded before ZUS's decision; once ZUS has granted them, confirm them with the decision on chorobowe: aga books zus-holiday 2026-09 --sickness exempt or --sickness due")
	l.ZUSHolidays = nil
	assert.NotEmpty(t, l.ZUSDRABlockers(month("2025-09")), "no parameters for 2025")
}

// a sale whose PLN revenue is missing in a month that feeds the DRA blocks it
func TestZUSDRABlockers_RevenueWithoutPLN(t *testing.T) {
	in := testInputs(t)
	in.FX = nil
	l := Replay(in, nil, nil)
	got := l.ZUSDRABlockers(october)
	assert.Contains(t, got, "invoice FV/2026/09/001 has no PLN revenue for 2026-09 yet: its NBP rate is missing")
}

// a korekta that withdraws a filed holiday, or changes its code, cancels the
// old RCA
func TestZUSDRAContent_CancelHoliday(t *testing.T) {
	l := zusLedger(t, nil)
	sep := month("2026-09")
	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessExempt)}
	withHoliday := draModel(t, l, sep)
	l.ZUSDRA = map[Month][]ZUSDRARecord{sep: {draRecord(t, l, sep, withHoliday, ZUSDRAContent{DRA: true, DRAIdentifier: "01"}, 1, true)}}

	l.ZUSHolidays = nil
	without := draModel(t, l, sep)
	c, err := l.ZUSDRAContent(sep, without, "")
	require.NoError(t, err)
	assert.Equal(t, ZUSDRAContent{DRA: true, DRAIdentifier: "02", CancelHoliday: TitleHolidayFull, Baseline: "v1"}, c)
	assert.Equal(t, []string{DocDRA, DocRCA}, c.Documents(without))

	other := withHoliday
	h := *other.Holiday
	h.Code = TitleHolidayPreferential
	other.Holiday = &h
	c, err = l.ZUSDRAContent(sep, other, "")
	require.NoError(t, err)
	assert.Equal(t, TitleHolidayFull, c.CancelHoliday)
	assert.Equal(t, []string{DocDRA, DocRCA, DocRCA, DocRCA}, c.Documents(other))

	same := withHoliday
	same.Health = NewMoney(dec("1.00"))
	c, err = l.ZUSDRAContent(sep, same, "")
	require.NoError(t, err)
	assert.Empty(t, c.CancelHoliday, "the same holiday is sent again under its code")
}

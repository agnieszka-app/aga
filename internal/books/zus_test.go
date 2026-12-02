package books

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func zusLedger(t *testing.T, revenue map[string]string, zus ...ZUSPayment) *Ledger {
	t.Helper()
	settings, err := Decode[Settings]([]byte(validSettingsJSON))
	require.NoError(t, err)
	params, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	l := pitLedger(revenue, zus...)
	l.Settings = &settings
	l.Params = map[int]Params{2026: params}
	return l
}

func TestZUS_Preferential(t *testing.T) {
	// settings: preferential without sickness until June
	l := zusLedger(t, nil)
	got, probs := l.ExpectedZUS(NewMonth(2026, time.March))
	require.Empty(t, probs)

	assert.Equal(t, "preferential", got.ZUSType)
	assert.Equal(t, "1441.80", got.SocialBase.StringFixed(2), "30% of 4806")
	assert.Equal(t, "281.44", got.Expected.Pension.StringFixed(2))
	assert.Equal(t, "115.34", got.Expected.Disability.StringFixed(2))
	assert.Equal(t, "24.08", got.Expected.Accident.StringFixed(2))
	assert.Equal(t, "0.00", got.Expected.Sickness.StringFixed(2), "not insured")
	assert.Equal(t, "0.00", got.Expected.LabourFund.StringFixed(2), "no Labour Fund on preferential")
	assert.Equal(t, "420.86", got.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, "2026-04-20", got.Due.String())
}

func TestZUS_FullWithSicknessFromJuly(t *testing.T) {
	l := zusLedger(t, nil)
	got, probs := l.ExpectedZUS(NewMonth(2026, time.September))
	require.Empty(t, probs)

	assert.Equal(t, "full", got.ZUSType)
	assert.Equal(t, "5652.00", got.SocialBase.StringFixed(2), "60% of 9420")
	assert.Equal(t, "1103.27", got.Expected.Pension.StringFixed(2))
	assert.Equal(t, "452.16", got.Expected.Disability.StringFixed(2))
	assert.Equal(t, "138.47", got.Expected.Sickness.StringFixed(2))
	assert.Equal(t, "94.39", got.Expected.Accident.StringFixed(2))
	assert.Equal(t, "1788.29", got.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, "138.47", got.Expected.LabourFund.StringFixed(2))
}

func TestZUS_HealthBrackets(t *testing.T) {
	tests := []struct {
		name    string
		revenue map[string]string
		month   time.Month
		want    string
	}{
		{"no revenue, lowest bracket", nil, time.January, "483.95"},
		{"exactly at the threshold stays low", map[string]string{"2026-01-31": "60000"}, time.January, "483.95"},
		{"one grosz above moves up", map[string]string{"2026-01-31": "60000.01"}, time.January, "806.58"},
		{"top bracket", map[string]string{"2026-01-31": "300000.01"}, time.January, "1451.84"},
		{"later revenue does not count yet", map[string]string{"2026-02-28": "70000"}, time.January, "483.95"},
		{"bracket changes mid-year", map[string]string{"2026-01-31": "40000", "2026-02-28": "30000"}, time.February, "806.58"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := zusLedger(t, tt.revenue)
			got, probs := l.ExpectedZUS(NewMonth(2026, tt.month))
			require.Empty(t, probs)
			assert.Equal(t, tt.want, got.Expected.Health.StringFixed(2))
		})
	}
}

func TestZUS_PaidVersusExpected(t *testing.T) {
	paid := ZUSPayment{Date: mustDate("2026-10-18"), ForMonth: NewMonth(2026, time.September),
		Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("800"))}
	l := zusLedger(t, nil, paid)

	got, probs := l.ExpectedZUS(NewMonth(2026, time.September))
	require.Empty(t, probs)
	assert.Equal(t, "1788.29", got.Paid.Social.StringFixed(2))
	assert.Equal(t, "0.00", got.Difference.Social.StringFixed(2))
	assert.Equal(t, "0.00", got.Difference.LabourFund.StringFixed(2))
	assert.Equal(t, "316.05", got.Difference.Health.StringFixed(2), "800 paid against 483.95 expected")
}

func TestZUS_Problems(t *testing.T) {
	l := zusLedger(t, nil)

	_, probs := l.ExpectedZUS(NewMonth(2027, time.January))
	require.Len(t, probs, 1)
	assert.Equal(t, "missing_params", probs[0].Kind)
	assert.Equal(t, "2027-01", probs[0].Period)

	_, probs = l.ExpectedZUS(NewMonth(2025, time.December))
	kinds := []string{probs[0].Kind, probs[1].Kind}
	assert.ElementsMatch(t, []string{"missing_settings", "missing_params"}, kinds)
}

// paramsFor returns the test parameters (2026 figures) as the given year's
func paramsFor(t *testing.T, year int) Params {
	t.Helper()
	p, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	p.Year = year
	return p
}

func TestZUS_StartRelief(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-02"), month("2026-02"),
		zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`))
	l.Params = map[int]Params{2026: paramsFor(t, 2026)}

	got, probs := l.ExpectedZUS(month("2026-03"))
	require.Empty(t, probs)
	assert.Equal(t, ZUSStartRelief, got.ZUSType)
	require.NotNil(t, got.ReliefEnds)
	assert.Equal(t, "2026-08-31", got.ReliefEnds.String())
	assert.Equal(t, "0.00", got.SocialBase.StringFixed(2))
	assert.Equal(t, "0.00", got.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, "0.00", got.Expected.LabourFund.StringFixed(2))
	assert.True(t, got.Expected.Health.IsPositive(), "health is still due")
}

func TestZUS_SmallPlusFromRecord(t *testing.T) {
	tests := []struct {
		name     string
		income   string
		days     int
		sickness bool
		computed string
		base     string
		social   string
		fund     string
	}{
		// the revenue is twice the income; the average income is rounded
		// before it is halved: 84000 ÷ 319 × 30 = 7899.69, halved 3949.85
		{"inside the bounds", "168000.00", 319, false, "3949.85", "3949.85", "1152.96", "0.00"},
		{"with sickness", "168000.00", 319, true, "3949.85", "3949.85", "1249.73", "0.00"},
		{"below the preferential base", "40000.00", 365, false, "821.92", "1441.80", "420.86", "0.00"},
		{"above the full base", "400000.00", 365, false, "8219.18", "5652.00", "1649.82", "138.47"},
		{"Labour Fund from the minimum wage", "233892.00", 365, false, "4806.00", "4806.00", "1402.87", "117.75"},
		{"just below the minimum wage", "233890.00", 365, false, "4805.96", "4805.96", "1402.86", "0.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extra := fmt.Sprintf(`"sickness_insurance":%t,"small_plus":{"income_year":2026,"annual_revenue":%q,"business_days":%d}`, tt.sickness, tt.income, tt.days)
			l := statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2027-01"), zusRecord("2027-01", ZUSSmallPlus, extra))
			l.Params = map[int]Params{2027: paramsFor(t, 2027)}

			got, probs := l.ExpectedZUS(month("2027-01"))
			require.Empty(t, probs)
			require.NotNil(t, got.SmallPlus)
			assert.Equal(t, ZUSSmallPlus, got.ZUSType)
			assert.Equal(t, tt.computed, got.SmallPlus.ComputedBase.StringFixed(2))
			assert.Equal(t, "record", got.SmallPlus.IncomeSource)
			assert.Equal(t, tt.base, got.SocialBase.StringFixed(2))
			assert.Equal(t, tt.social, got.Expected.SocialTotal.StringFixed(2))
			assert.Equal(t, tt.fund, got.Expected.LabourFund.StringFixed(2))
		})
	}
}

func TestZUS_SmallPlusWithoutFigures(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2027-01"),
		zusRecord("2027-01", ZUSSmallPlus, `"small_plus":{"income_year":2026}`))
	l.Params = map[int]Params{2027: paramsFor(t, 2027)}

	got, probs := l.ExpectedZUS(month("2027-01"))
	assert.Empty(t, probs, "replay reports the missing figures")
	assert.Nil(t, got.SmallPlus)
	assert.True(t, got.Expected.SocialTotal.IsZero())
	assert.True(t, got.Expected.Health.IsPositive())
}

func TestZUS_NoStatus(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-01"))
	l.Params = map[int]Params{2026: paramsFor(t, 2026)}
	_, probs := l.ExpectedZUS(month("2026-01"))
	require.Len(t, probs, 1)
	assert.Equal(t, "missing_zus_status", probs[0].Kind)
	assert.Equal(t, "ZUS 2026-01: no ZUS status in force in 2026-01 (record one with: aga books zus-status)", probs[0].String())

	l.Settings = nil
	_, probs = l.ExpectedZUS(month("2026-01"))
	require.Len(t, probs, 1)
	assert.Equal(t, "missing_settings", probs[0].Kind)
}

func TestZUS_PartialFirstMonth(t *testing.T) {
	tests := []struct {
		name, typ, start, extra string
		days                    int
		base, social, fund      string
	}{
		// 1441.80 × 16 ÷ 31 = 744.1548…
		{"preferential from 16 May", ZUSPreferential, "2026-05-16", "", 16, "744.15", "217.22", "0.00"},
		{"full from 15 February", ZUSFull, "2026-02-15", `"sickness_insurance":true`, 14, "2826.00", "894.15", "69.24"},
		{"full from 15 February of a leap year", ZUSFull, "2028-02-15", `"sickness_insurance":true`, 15, "2923.45", "924.98", "71.62"},
		{"full from the last day of April", ZUSFull, "2026-04-30", `"sickness_insurance":true`, 1, "188.40", "59.62", "4.62"},
		{"full from 16 May", ZUSFull, "2026-05-16", `"sickness_insurance":true`, 16, "2917.16", "922.99", "71.47"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := mustDate(tt.start)
			extra := `"business_start":"` + tt.start + `"`
			if tt.extra != "" {
				extra += "," + tt.extra
			}
			l := statusLedger(t, noZUSSettingsJSON, start.Month(), start.Month().Next(), zusRecord(start.Month().String(), tt.typ, extra))
			y := start.Time().Year()
			l.Params = map[int]Params{y: paramsFor(t, y)}
			l.HealthModes[y] = HealthMode{Year: y, Mode: HealthCurrentYear}

			got, probs := l.ExpectedZUS(start.Month())
			require.Empty(t, probs)
			require.NotNil(t, got.PartialMonth)
			assert.Equal(t, tt.days, got.PartialMonth.InsuredDays)
			assert.Equal(t, tt.base, got.SocialBase.StringFixed(2))
			assert.Equal(t, tt.social, got.Expected.SocialTotal.StringFixed(2))
			assert.Equal(t, tt.fund, got.Expected.LabourFund.StringFixed(2), "judged on the full-month base")
			assert.Equal(t, "483.95", got.Expected.Health.StringFixed(2), "health is not reduced")

			next, probs := l.ExpectedZUS(start.Month().Next())
			require.Empty(t, probs)
			assert.Nil(t, next.PartialMonth)
			assert.Equal(t, got.PartialMonth.FullMonthBase.StringFixed(2), next.SocialBase.StringFixed(2), "the next month has the full base")
		})
	}
}

func TestZUS_NoPartialMonth(t *testing.T) {
	for _, record := range []string{
		zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-01"`),
		zusRecord("2026-05", ZUSStartRelief, `"business_start":"2026-05-16"`),
		zusRecord("2026-05", ZUSPreferential, ""),
	} {
		l := statusLedger(t, noZUSSettingsJSON, month("2026-05"), month("2026-05"), record)
		l.Params = map[int]Params{2026: paramsFor(t, 2026)}
		got, probs := l.ExpectedZUS(month("2026-05"))
		require.Empty(t, probs, record)
		assert.Nil(t, got.PartialMonth, record)
	}
}

func TestZUS_PartialFirstMonthShown(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-05"), month("2026-06"),
		zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-16"`))
	l.Params = map[int]Params{2026: paramsFor(t, 2026)}
	may, _ := l.ExpectedZUS(month("2026-05"))
	june, _ := l.ExpectedZUS(month("2026-06"))

	// period show, the pre-start DRA and the zus-status preview all explain the base this way
	var buf bytes.Buffer
	writeZUSBlock(&buf, SummaryStyle{}, month("2026-05"), may)
	out := buf.String()
	assert.Contains(t, out, "  preferencyjny ZUS, contribution base (podstawa wymiaru) 744.15\n")
	assert.Contains(t, out, "  partial first month from 2026-05-16: 1441.80 × 16/31 = 744.15\n")

	buf.Reset()
	writeZUSBlock(&buf, SummaryStyle{}, month("2026-06"), june)
	assert.NotContains(t, buf.String(), "partial first month", "a full month prints as before")

	setLang(t, i18n.PL)
	buf.Reset()
	WriteZUSStatus(&buf, may)
	assert.Equal(t, "  niepełny pierwszy miesiąc od 2026-05-16: 1441.80 × 16/31 = 744.15\n", buf.String())
}

func TestZUSRest(t *testing.T) {
	ledger := func(payments ...ZUSPayment) *Ledger {
		l := statusLedger(t, noZUSSettingsJSON, month("2026-05"), month("2026-06"),
			zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-01"`))
		l.Params = map[int]Params{2026: paramsFor(t, 2026)}
		l.ZUS = payments
		return l
	}
	paid := func(date, social, health string) ZUSPayment {
		return ZUSPayment{Date: mustDate(date), ForMonth: month("2026-05"), Social: NewMoney(dec(social)), Health: NewMoney(dec(health))}
	}
	str := func(p ZUSPaid) string {
		return p.Social.StringFixed(2) + " " + p.LabourFund.StringFixed(2) + " " + p.Health.StringFixed(2)
	}

	rest, _, err := ledger().ZUSRest(month("2026-05"))
	require.NoError(t, err)
	assert.Equal(t, "420.86 0.00 483.95", str(rest), "nothing recorded: the whole DRA")

	rest, z, err := ledger(paid("2026-06-10", "420.86", "432.54")).ZUSRest(month("2026-05"))
	require.NoError(t, err)
	assert.Equal(t, "0.00 0.00 51.41", str(rest), "only the missing health")
	assert.Equal(t, "432.54", z.Paid.Health.StringFixed(2))

	rest, _, err = ledger(paid("2026-06-10", "420.86", "432.54"), paid("2026-06-12", "0", "51.41")).ZUSRest(month("2026-05"))
	require.NoError(t, err)
	assert.Equal(t, "0.00 0.00 0.00", str(rest), "all recorded")

	rest, _, err = ledger(paid("2026-06-10", "500.00", "483.95")).ZUSRest(month("2026-05"))
	require.NoError(t, err)
	assert.Equal(t, "0.00 0.00 0.00", str(rest), "an overpaid part has nothing left")

	l := ledger()
	l.Params = nil
	_, _, err = l.ZUSRest(month("2026-05"))
	assert.ErrorContains(t, err, "no parameters for 2026")
}

// the monthly ryczałt health contribution is 9% of a base rounded first (the
// DRA guide, 2026 edition: 5537.18, 9228.64 and 16 611.55)
func TestHealthBase_2026(t *testing.T) {
	w, ok := ShippedWages(2026)
	require.True(t, ok)
	p, err := NewParams(2026, w)
	require.NoError(t, err)
	for _, tt := range []struct{ fraction, base, amount string }{
		{"0.6", "5537.18", "498.35"}, {"1", "9228.64", "830.58"}, {"1.8", "16611.55", "1495.04"},
	} {
		base := HealthBase(p, Fraction{dec(tt.fraction)})
		assert.Equal(t, tt.base, NewMoney(base).StringFixed(2), tt.fraction)
		assert.Equal(t, tt.amount, NewMoney(RoundGrosze(p.Health.Rate.Mul(base))).StringFixed(2), tt.fraction)
	}
}

package books

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var december2025 = NewMonth(2025, time.December)

// params2025 are the 2025 figures, so December 2025 is computed with them
func params2025(t *testing.T) Params {
	t.Helper()
	p, err := Decode[Params]([]byte(strings.NewReplacer(`"year":2026`, `"year":2025`,
		`"minimum_wage":"4806.00"`, `"minimum_wage":"4666.00"`,
		`"forecast_average_wage":"9420.00"`, `"forecast_average_wage":"8673.00"`,
		`"q4_average_wage_prev_year":"8962.00"`, `"q4_average_wage_prev_year":"8549.18"`).Replace(validParamsJSON)))
	require.NoError(t, err)
	return p
}

// januaryStart are books starting in January 2026 whose settings (full ZUS
// with sickness) are in force from December 2025
func januaryStart(t *testing.T, prevYearRevenue string) Inputs {
	t.Helper()
	in := startInputs(t, NewMonth(2026, time.January))
	yes := true
	in.Settings.Periods = append([]SettingsPeriod{{From: december2025, ZUSType: ZUSFull, SicknessInsurance: &yes,
		VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion}}, in.Settings.Periods...)
	in.Params[2025] = params2025(t)
	if prevYearRevenue != "" {
		rev, social := NewMoney(dec(prevYearRevenue)), NewMoney(dec("20000"))
		in.Opening.PrevYearRevenue, in.Opening.PrevYearSocialPaid = &rev, &social
	}
	return in
}

func TestPreStart_DecemberWithLastYearsFigures(t *testing.T) {
	l := Replay(januaryStart(t, "250000"), nil, nil)
	e, ok := l.PreStart()
	require.True(t, ok)
	assert.Equal(t, december2025, e.Period)
	assert.Equal(t, StatusBeforeStart, e.Status)
	assert.Empty(t, e.Problems)

	z := e.ZUS
	assert.Equal(t, ZUSFull, z.ZUSType)
	// 60% of the 2025 forecast average wage 8673.00
	assert.Equal(t, "5203.80", z.SocialBase.StringFixed(2))
	assert.Equal(t, "2026-01-20", z.Due.String())
	// 250000 of 2025 revenue less 20000 social contributions: the middle
	// bracket, 9% × 100% × 8549.18 (Q4 2024)
	assert.Equal(t, "230000.00", z.HealthBracket.Basis.StringFixed(2))
	assert.Equal(t, "769.43", z.Expected.Health.StringFixed(2))

	jan, _ := l.ExpectedZUS(NewMonth(2026, time.January))
	assert.Equal(t, ZUSPreferential, jan.ZUSType)
	assert.Equal(t, "1441.80", jan.SocialBase.StringFixed(2), "January with the 2026 figures: 30% of 4806.00")
	assert.Equal(t, "0.00", jan.HealthBracket.Basis.StringFixed(2), "current_year: January's own revenue")
	assert.Equal(t, "2026-01", l.Open[0].String(), "December is still not a books month")
}

func TestPreStart_PaidInTheStartMonth(t *testing.T) {
	in := januaryStart(t, "250000")
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-01-15"), ForMonth: december2025, Social: NewMoney(dec("1647.67")),
		LabourFund: NewMoney(dec("127.49")), Health: NewMoney(dec("769.43"))}}
	l := Replay(in, nil, nil)
	e, _ := l.PreStart()
	assert.Equal(t, "1647.67 769.43", e.ZUS.Paid.Social.StringFixed(2)+" "+e.ZUS.Paid.Health.StringFixed(2))
	assert.Equal(t, "1647.67", l.Export(NewMonth(2026, time.January)).PIT.SocialPaid.StringFixed(2), "deducted from January's PPE")
}

func TestPreStart_MissingRevenueOrSettings(t *testing.T) {
	l := Replay(januaryStart(t, ""), nil, nil)
	e, _ := l.PreStart()
	require.Len(t, e.Problems, 1)
	assert.Equal(t, "missing_revenue", e.Problems[0].Kind)
	assert.Contains(t, e.Problems[0].String(), "the health contribution needs the revenue of 2025 less the social contributions paid in it: add prev_year_revenue_after_social to inputs/opening.json")
	assert.True(t, e.ZUS.Expected.Health.IsZero())
	assert.False(t, e.ZUS.Expected.SocialTotal.IsZero(), "social contributions need no revenue")
	assert.NotContains(t, joinProblems(l.Problems), "missing_revenue", "a problem of the pre-start view only")

	in := startInputs(t, NewMonth(2026, time.January))
	e, _ = Replay(in, nil, nil).PreStart()
	assert.Contains(t, joinProblems(e.Problems), "no settings in force in 2025-12", "settings must start a month early")
}

func TestPreStart_MidYear(t *testing.T) {
	in := startInputs(t, october)
	in.Opening.YTDRevenue = NewMoney(dec("70000"))
	e, ok := Replay(in, nil, nil).PreStart()
	require.True(t, ok)
	assert.Equal(t, september, e.Period)
	assert.Empty(t, e.Problems)
	assert.Equal(t, "70000.00", e.ZUS.HealthBracket.Basis.StringFixed(2), "the opening year-to-date revenue (no social contributions before the books given)")

	_, ok = Replay(testInputs(t), nil, nil).PreStart()
	assert.False(t, ok, "books without a start have no month before it")
}

func TestOpening_PrevYearRevenue(t *testing.T) {
	o := Opening{Schema: SchemaOpening, Start: NewMonth(2026, time.January)}
	rev := NewMoney(dec("250000"))
	o.PrevYearRevenue = &rev
	assert.Empty(t, o.Validate(), "allowed with a January start")
	neg := NewMoney(dec("-1"))
	o.PrevYearRevenue = &neg
	assert.Contains(t, joinProblems(o.Validate()), "prev_year_revenue_after_social, prev_year_revenue, prev_year_social_paid, prev_year_health_declared, ytd_social_paid, ytd_health_declared and domestic_sales_ytd cannot be negative")
}

func TestWritePreStartSummary(t *testing.T) {
	e, _ := Replay(januaryStart(t, "250000"), nil, nil).PreStart()
	var buf bytes.Buffer
	WritePreStartSummary(&buf, e)
	out := squash(buf.String())
	assert.Contains(t, out, "2025-12 (before the books start: ZUS DRA only)\n")
	assert.Contains(t, out, "ZUS DRA 2025-12 (due 2026-01-20)\n")
	assert.Contains(t, out, "(revenue less social contributions, YTD 230000.00)")
	assert.NotContains(t, out, "JPK_V7M")
}

func TestNextSteps_PreStartZUS(t *testing.T) {
	in := januaryStart(t, "250000")
	l := Replay(in, nil, nil)
	s := stepTitled(t, l.NextSteps(mustDate("2026-01-10"), NextOptions{}), "Pay ZUS for 2025-12 and record it")
	assert.Equal(t, "aga books zus-paid --date YYYY-MM-DD --for 2025-12 --as-expected", s.Commands[0])

	// once January is closed, a payment would change its PPE: no reminder
	l.Closed = append(l.Closed, Closed{Month: NewMonth(2026, time.January)})
	_, ok := l.preStartZUSStep(map[string]bool{})
	assert.False(t, ok)

	// recorded: nothing left to ask
	z, _ := l.ExpectedZUS(december2025)
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-01-20"), ForMonth: december2025,
		Social: z.Expected.SocialTotal, LabourFund: z.Expected.LabourFund, Health: z.Expected.Health}}
	for _, st := range Replay(in, nil, nil).NextSteps(mustDate("2026-01-21"), NextOptions{}) {
		assert.NotContains(t, st.Title, "2025-12")
	}

	// no status in force before the books: aga cannot compute the DRA, so it
	// asks for the payment as made, if it was made in the books' first month
	in = startInputs(t, NewMonth(2026, time.January))
	s, ok = Replay(in, nil, nil).preStartZUSStep(map[string]bool{})
	require.True(t, ok)
	assert.Equal(t, "If you paid ZUS for 2025-12 in 2026-01, record the payment", s.Title)
	assert.Equal(t, []string{
		"ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half",
		"aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed",
	}, s.Why)
	assert.Equal(t, []string{"aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>"}, s.Commands)

	noStep := func(name string, in Inputs) {
		t.Helper()
		_, ok := Replay(in, nil, nil).preStartZUSStep(map[string]bool{})
		assert.False(t, ok, name)
	}
	started := startInputs(t, NewMonth(2026, time.January))
	day := mustDate("2026-01-05")
	started.ZUSStatuses = []ZUSStatus{{Schema: SchemaZUSStatus, From: NewMonth(2026, time.January), Type: ZUSStartRelief, BusinessStart: &day}}
	noStep("a business started in the books' first month (ZUS status)", started)

	exempt := startInputs(t, NewMonth(2026, time.January))
	yes := true
	exempt.VATStatuses = []VATStatus{{Schema: SchemaVATStatus, From: day, Status: VATStatusExempt, NoExcludedServices: &yes, BusinessStart: &day}}
	noStep("a business started in the books' first month (VAT status)", exempt)

	paid := startInputs(t, NewMonth(2026, time.January))
	paid.ZUS = append(paid.ZUS, ZUSPayment{Date: mustDate("2026-01-12"), ForMonth: december2025,
		Social: NewMoney(dec("1000.00")), LabourFund: NewMoney(dec("0")), Health: NewMoney(dec("400.00"))})
	noStep("a payment for the month recorded", paid)

	closed := Replay(startInputs(t, NewMonth(2026, time.January)), nil, nil)
	closed.Closed = append(closed.Closed, Closed{Month: NewMonth(2026, time.January)})
	_, ok = closed.preStartZUSStep(map[string]bool{})
	assert.False(t, ok, "the books' first month closed")
}

// a payment for the month before the books, typed without a status there,
// lowers the first month's PPE: the social contributions in full, the health
// contribution by half
func TestPreStart_TypedPaymentWithoutAStatus(t *testing.T) {
	in := startInputs(t, NewMonth(2026, time.January))
	before := Replay(in, nil, nil).Export(NewMonth(2026, time.January)).PIT
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-01-12"), ForMonth: december2025,
		Social: NewMoney(dec("1000.00")), LabourFund: NewMoney(dec("100.00")), Health: NewMoney(dec("400.00"))})
	l := Replay(in, nil, nil)
	assert.Empty(t, problemTexts(l))
	after := l.Export(NewMonth(2026, time.January)).PIT
	assert.Equal(t, "1000.00", after.SocialPaid.Sub(before.SocialPaid.Decimal).StringFixed(2))
	assert.Equal(t, "200.00", after.HealthPaidHalf.Sub(before.HealthPaidHalf.Decimal).StringFixed(2))
}

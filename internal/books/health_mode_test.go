package books

import (
	"bytes"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHealthMode_Missing(t *testing.T) {
	in := testInputs(t)
	in.HealthModes = healthModes(HealthCurrentYear, 2025)
	l := Replay(in, nil, nil)
	z, probs := l.ExpectedZUS(september)
	require.Len(t, probs, 1)
	assert.Equal(t, KindMissingHealthMode, probs[0].Kind)
	assert.Equal(t, "ZUS 2026-09: choose the health contribution mode for 2026: aga books health-mode 2026 --mode current-year|previous-year", probs[0].String())
	assert.True(t, z.Expected.Health.IsZero())
	assert.False(t, z.Expected.SocialTotal.IsZero(), "social contributions need no mode")

	_, err := l.Close(september)
	assert.ErrorContains(t, err, "choose the health contribution mode for 2026", "the month does not close")

	s := stepTitled(t, l.NextSteps(mustDate("2026-10-05"), NextOptions{}), "Choose the health contribution mode for 2026")
	assert.Equal(t, []string{"aga books health-mode 2026 --mode current-year", "aga books health-mode 2026 --mode previous-year"}, s.Commands)
}

func TestHealthMode_CurrentYearLessSocialPaid(t *testing.T) {
	l := zusLedger(t, map[string]string{"2026-02-28": "62000"},
		ZUSPayment{Date: mustDate("2026-01-15"), ForMonth: NewMonth(2025, time.December), Social: NewMoney(dec("1500"))},
		ZUSPayment{Date: mustDate("2026-02-15"), ForMonth: NewMonth(2026, time.January), Social: NewMoney(dec("1000")), Health: NewMoney(dec("483.95"))})
	feb, probs := l.ExpectedZUS(NewMonth(2026, time.February))
	require.Empty(t, probs)
	// 62000 less 2500 social contributions paid in January and February: under 60000
	assert.Equal(t, "59500.00", feb.HealthBracket.Basis.StringFixed(2))
	assert.Equal(t, "483.95", feb.Expected.Health.StringFixed(2))
}

func TestHealthMode_PreviousYear(t *testing.T) {
	in := testInputs(t)
	in.Params[2027] = in.Params[2026]
	in.HealthModes = append(healthModes(HealthCurrentYear, 2026), healthModes(HealthPreviousYear, 2027)...)
	in.ZUS = []ZUSPayment{
		{Date: mustDate("2026-10-18"), ForMonth: september, Social: NewMoney(dec("1788.29"))},
		{Date: mustDate("2027-03-18"), ForMonth: NewMonth(2027, time.March), Social: NewMoney(dec("1"))},
	}
	l := Replay(in, nil, nil)
	for _, m := range []time.Month{time.January, time.March} {
		z, probs := l.ExpectedZUS(NewMonth(2027, m))
		require.Empty(t, probs)
		// 2026: 21014.50 of revenue less 1788.29 social contributions
		assert.Equal(t, "19226.21", z.HealthBracket.Basis.StringFixed(2), m)
		assert.Equal(t, 2026, z.HealthBracket.BasisYear, m)
	}

	var buf bytes.Buffer
	WriteSummary(&buf, l.Export(NewMonth(2027, time.January)))
	assert.Contains(t, squash(buf.String()), "(revenue less social contributions, 2026: 19226.21)")

	// a business started during the previous year cannot use it
	in.ZUSStatuses = []ZUSStatus{{Schema: SchemaZUSStatus, From: NewMonth(2026, time.March), Type: ZUSStartRelief, BusinessStart: ptrDate("2026-03-02")}}
	assert.Contains(t, joinProblems(Replay(in, nil, nil).Problems), "health contribution mode 2027: previous_year needs the business run through all of 2026, but it started on 2026-03-02")
}

func ptrDate(s string) *Date {
	d := mustDate(s)
	return &d
}

func TestHealthMode_PreviousYearFromTheOpening(t *testing.T) {
	in := januaryStart(t, "250000")
	in.HealthModes = append(healthModes(HealthCurrentYear, 2025), healthModes(HealthPreviousYear, 2026)...)
	jan, probs := Replay(in, nil, nil).ExpectedZUS(NewMonth(2026, time.January))
	require.Empty(t, probs)
	assert.Equal(t, "230000.00 2025", jan.HealthBracket.Basis.StringFixed(2)+" "+strconv.Itoa(jan.HealthBracket.BasisYear))

	// half the legacy pair stays unknown, and the message says what replaces it
	in.Opening.PrevYearSocialPaid = nil
	_, probs = Replay(in, nil, nil).ExpectedZUS(NewMonth(2026, time.January))
	assert.Contains(t, joinProblems(probs), "needs the revenue of 2025 less the social contributions paid in it: add prev_year_revenue_after_social to inputs/opening.json in place of prev_year_revenue")
}

// reconciliationLedger has 2026 open through April 2027 with revenue crossing
// 60000 in November
func reconciliationLedger(t *testing.T) *Ledger {
	t.Helper()
	l := zusLedger(t, map[string]string{"2026-03-31": "30000", "2026-11-30": "40000"})
	l.Params[2027] = l.Params[2026]
	for m := NewMonth(2026, time.January); !NewMonth(2027, time.April).Before(m); m = m.Next() {
		l.Open = append(l.Open, m)
	}
	return l
}

func TestHealthReconciliation_CurrentYear(t *testing.T) {
	l := reconciliationLedger(t)
	apr, probs := l.ExpectedZUS(NewMonth(2027, time.April))
	require.Empty(t, probs)
	r := apr.HealthReconciliation
	require.NotNil(t, r)
	// 70000 over the year: 100% for all 12 months; the DRAs declared 60% for
	// January to October (483.95) and 100% for November and December (806.58)
	assert.Equal(t, 2026, r.Year)
	assert.Equal(t, "70000.00 1 12", r.Basis.StringFixed(2)+" "+r.BaseFraction.String()+" "+strconv.Itoa(r.Months))
	assert.Equal(t, "9678.96", r.Annual.StringFixed(2))
	assert.Equal(t, "6452.66", r.Declared.StringFixed(2))
	assert.Equal(t, "3226.30", r.Difference.StringFixed(2))

	may, _ := l.ExpectedZUS(NewMonth(2027, time.March))
	assert.Nil(t, may.HealthReconciliation, "only in the April DRA")

	var buf bytes.Buffer
	writeZUSBlock(&buf, SummaryStyle{}, NewMonth(2027, time.April), apr)
	out := squash(buf.String())
	assert.Contains(t, out, "rozliczenie roczne 2026: 12 months × 100% bracket (revenue less social contributions 70000.00) = 9678.96, declared 6452.66\n")
	assert.Contains(t, out, "to pay with this DRA: 3226.30\n")
}

func TestHealthReconciliation_JanuaryStart(t *testing.T) {
	in := januaryStart(t, "250000")
	in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
	l := Replay(in, nil, nil)
	_, probs := l.ExpectedZUS(NewMonth(2026, time.April))
	require.Len(t, probs, 1)
	assert.Equal(t, KindMissingHealthDeclared, probs[0].Kind)
	assert.Equal(t, "the rozliczenie roczne of 2025 needs the health contributions declared for the whole of 2025: aga books health-declared 2025 <amount>", probs[0].Message)

	// the whole year, December included: 12 × 769.43
	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
	apr, probs := Replay(in, nil, nil).ExpectedZUS(NewMonth(2026, time.April))
	require.Empty(t, probs)
	r := apr.HealthReconciliation
	require.NotNil(t, r)
	// the record as typed, aga's December not added; the annual contribution
	// is 9% of 12 × 8549.18 = 102 590.16, 5 groszy below twelve monthly 769.43
	assert.Equal(t, "12 9233.11 9233.16 -0.05", strconv.Itoa(r.Months)+" "+r.Annual.StringFixed(2)+" "+r.Declared.StringFixed(2)+" "+r.Difference.StringFixed(2))
	require.NotNil(t, r.AnnualBase)
	assert.Equal(t, "102590.16", r.AnnualBase.StringFixed(2))

	// ZUS's example: 5539.87 declared for the year leaves 3693.24 to pay
	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "5539.87")}
	apr, probs = Replay(in, nil, nil).ExpectedZUS(NewMonth(2026, time.April))
	require.Empty(t, probs)
	assert.Equal(t, "5539.87 3693.24", apr.HealthReconciliation.Declared.StringFixed(2)+" "+apr.HealthReconciliation.Difference.StringFixed(2))
}

func TestHealthReconciliation_FromTheRecord(t *testing.T) {
	settle := func(t *testing.T, in Inputs, april Month) (*HealthReconciliation, []Problem) {
		t.Helper()
		z, probs := Replay(in, nil, nil).ExpectedZUS(april)
		return z.HealthReconciliation, probs
	}
	apr := NewMonth(2026, time.April)
	withYear := func(in Inputs) Inputs {
		in.Params[2025] = params2025(t)
		in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
		after := NewMoney(dec("230000"))
		in.Opening.PrevYearRevenueAfterSocial = &after
		return in
	}
	business := func(from Month, start string) Inputs {
		in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: from, Type: ZUSPreferential, BusinessStart: ptrDate(start)})
		in.Opening.Start = NewMonth(2026, time.January)
		return withYear(in)
	}

	t.Run("a february start", func(t *testing.T) {
		in := withYear(startInputs(t, NewMonth(2026, time.February)))
		in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
		r, probs := settle(t, in, apr)
		require.Empty(t, probs)
		require.NotNil(t, r)
		assert.Equal(t, "12 9233.16", strconv.Itoa(r.Months)+" "+r.Declared.StringFixed(2))
	})
	t.Run("a business from May 2025", func(t *testing.T) {
		in := business(NewMonth(2025, time.May), "2025-05-12")
		in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "6155.44")} // 8 × 769.43
		r, probs := settle(t, in, apr)
		require.Empty(t, probs)
		require.NotNil(t, r)
		assert.Equal(t, "8 6155.44", strconv.Itoa(r.Months)+" "+r.Declared.StringFixed(2))
	})
	t.Run("a business from December 2025, no record", func(t *testing.T) {
		r, probs := settle(t, business(december2025, "2025-12-01"), apr)
		require.Empty(t, probs, "aga computes every month of 2025")
		require.NotNil(t, r)
		assert.Equal(t, 1, r.Months)
	})
	t.Run("a business from December 2025, a record", func(t *testing.T) {
		in := business(december2025, "2025-12-01")
		in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "700.00")}
		r, probs := settle(t, in, apr)
		require.Empty(t, probs)
		require.NotNil(t, r)
		assert.Equal(t, "1 700.00", strconv.Itoa(r.Months)+" "+r.Declared.StringFixed(2), "used as typed")
	})
	t.Run("a may start with april computed", func(t *testing.T) {
		in := withYear(startInputs(t, NewMonth(2026, time.May)))
		_, probs := settle(t, in, apr)
		require.Len(t, probs, 1)
		assert.Equal(t, KindMissingHealthDeclared, probs[0].Kind)
		in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
		r, probs := settle(t, in, apr)
		require.Empty(t, probs)
		require.NotNil(t, r)
		assert.Equal(t, "12 9233.16", strconv.Itoa(r.Months)+" "+r.Declared.StringFixed(2))
	})
}

// the annual base is rounded once: ZUS's 2025 bases for ryczałt (the DRA
// guide, 2026 edition), and 9% of the middle one
func TestAnnualHealthBase(t *testing.T) {
	wage := dec("8549.18") // Q4 2024
	for _, tt := range []struct{ fraction, want string }{{"0.6", "61554.10"}, {"1", "102590.16"}, {"1.8", "184662.29"}} {
		assert.Equal(t, tt.want, NewMoney(annualHealthBase(12, Fraction{dec(tt.fraction)}, wage)).StringFixed(2), tt.fraction)
	}
	assert.Equal(t, "9233.11", NewMoney(RoundGrosze(dec("0.09").Mul(dec("102590.16")))).StringFixed(2))
	assert.Equal(t, "61554.12", NewMoney(dec("5129.51").Mul(decimal.NewFromInt(12))).StringFixed(2), "what twelve rounded monthly bases give")
}

func TestHealthReconciliation_NothingKnown(t *testing.T) {
	apr, probs := Replay(testInputs(t), nil, nil).ExpectedZUS(NewMonth(2026, time.April))
	assert.Empty(t, probs)
	assert.Nil(t, apr.HealthReconciliation, "the books hold nothing of 2025")
}

// newBusinessInputs are books opened at a business start with nothing carried
// in, through April 2027
func newBusinessInputs(t *testing.T, z ZUSStatus) Inputs {
	t.Helper()
	s, err := Decode[Settings]([]byte(noZUSSettingsJSON))
	require.NoError(t, err)
	p, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	zero := NewMoney(dec("0"))
	return Inputs{Settings: &s, Params: map[int]Params{2026: p, 2027: p},
		Opening:     &Opening{Schema: SchemaOpening, Start: z.From, YTDRevenue: zero, PITCarry: zero, YTDSocialPaid: zero},
		ZUSStatuses: []ZUSStatus{z}, HealthModes: healthModes(HealthCurrentYear, 2026, 2027), Hash: "test"}
}

func TestHealthReconciliation_BusinessStartedThatYear(t *testing.T) {
	tests := []struct {
		name   string
		status ZUSStatus
		months int
	}{
		{"preferential from May", ZUSStatus{From: NewMonth(2026, time.May), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-01")}, 8},
		{"preferential from mid-May, a partial first month", ZUSStatus{From: NewMonth(2026, time.May), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-16")}, 8},
		{"ulga na start from mid-February", ZUSStatus{From: NewMonth(2026, time.February), Type: ZUSStartRelief, BusinessStart: ptrDate("2026-02-16")}, 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apr, probs := Replay(newBusinessInputs(t, tt.status), nil, nil).ExpectedZUS(NewMonth(2027, time.April))
			require.Empty(t, probs, "no months before the business to declare")
			r := apr.HealthReconciliation
			require.NotNil(t, r)
			assert.Equal(t, tt.months, r.Months)
			// every month was declared at the bracket of the year: the annual
			// figure, rounded once, is at most a few groszy below their sum
			require.NotNil(t, r.AnnualBase)
			assert.True(t, !r.Difference.IsPositive() && r.Difference.GreaterThan(dec("-0.10")), r.Difference.StringFixed(2))
		})
	}
}

func TestHealthDue_AprilSurcharge(t *testing.T) {
	l := reconciliationLedger(t)
	apr := NewMonth(2027, time.April)
	rest, z, err := l.ZUSRest(apr)
	require.NoError(t, err)
	require.NotNil(t, z.HealthReconciliation)
	assert.Equal(t, "483.95", z.Expected.Health.StringFixed(2), "the export keeps the month's own amount")
	assert.Equal(t, "3710.25", rest.Health.StringFixed(2), "483.95 and the 3226.30 surcharge")

	// only the monthly amount paid: short by the surcharge
	l.ZUS = []ZUSPayment{{Date: mustDate("2027-05-15"), ForMonth: apr, Social: z.Expected.SocialTotal, LabourFund: z.Expected.LabourFund, Health: NewMoney(dec("483.95"))}}
	z, probs := l.ExpectedZUS(apr)
	got := l.zusPaymentProblems(apr, z, probs)
	require.Len(t, got, 1)
	assert.Contains(t, got[0].String(), "health 483.95 of 3710.25 (3226.30 short)")

	l.ZUS[0].Health = NewMoney(dec("3710.25"))
	z, probs = l.ExpectedZUS(apr)
	assert.Empty(t, l.zusPaymentProblems(apr, z, probs))

	// an overpaid year is refunded or credited: April pays its own amount
	z.HealthReconciliation = &HealthReconciliation{Difference: NewMoney(dec("-100.00"))}
	assert.Equal(t, "483.95", z.HealthDue().StringFixed(2))
}

// the settlement sums the health the closed months filed, not a fresh
// figure: November filed at 60% counts at 60% although its revenue moves it to
// 100% now; revenue stays in its own year
func TestHealthReconciliation_DeclaredIsWhatWasFiled(t *testing.T) {
	l := reconciliationLedger(t)
	nov := NewMonth(2026, time.November)
	filed, _ := l.ExpectedZUS(nov)
	require.Equal(t, "806.58", filed.Expected.Health.StringFixed(2))
	filed.Expected.Health = NewMoney(dec("483.95"))
	l.Closed = []Closed{{Month: nov, ZUS: &filed}}
	l.Open = slices.DeleteFunc(l.Open, func(m Month) bool { return m == nov })

	apr, probs := l.ExpectedZUS(NewMonth(2027, time.April))
	require.Empty(t, probs)
	r := apr.HealthReconciliation
	require.NotNil(t, r)
	assert.Equal(t, "6130.03 3548.93", r.Declared.StringFixed(2)+" "+r.Difference.StringFixed(2), "11 × 483.95 and December's 806.58")

	jan, _ := l.ExpectedZUS(NewMonth(2027, time.January))
	assert.Equal(t, "0.00", jan.HealthBracket.Basis.StringFixed(2), "2026 revenue does not count in 2027")
	assert.Equal(t, "70000.00", r.Basis.StringFixed(2), "it counts in the 2026 settlement")
}

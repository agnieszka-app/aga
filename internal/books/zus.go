package books

import (
	"slices"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// ZUSAmounts are contribution amounts for one month
type ZUSAmounts struct {
	Pension     Money `json:"pension"`
	Disability  Money `json:"disability"`
	Sickness    Money `json:"sickness"`
	Accident    Money `json:"accident"`
	SocialTotal Money `json:"social_total"`
	LabourFund  Money `json:"labour_fund"`
	Health      Money `json:"health"`
}

// HealthBracketChoice shows which ryczałt health bracket applied and why
type HealthBracketChoice struct {
	Basis        Money    `json:"basis"`
	UpTo         *Money   `json:"up_to,omitempty"`
	BaseFraction Fraction `json:"base_fraction"`
	// BasisYear is set when the basis is the previous year's (previous_year
	// mode)
	BasisYear int `json:"basis_year,omitempty"`
}

// ZUSPaid is what was recorded as paid for a month
type ZUSPaid struct {
	Social     Money `json:"social"`
	LabourFund Money `json:"labour_fund"`
	Health     Money `json:"health"`
}

// ZUSMonth is the expected DRA for a month next to what was paid for it
type ZUSMonth struct {
	Period     Month  `json:"period"`
	ZUSType    string `json:"zus_type"`
	SocialBase Money  `json:"social_base"`
	// ReliefEnds is the last day of ulga na start, for a start_relief month
	ReliefEnds *Date `json:"relief_ends,omitempty"`
	// SmallPlus shows how a Mały ZUS Plus base was computed
	SmallPlus *SmallPlusBase `json:"small_plus,omitempty"`
	// PartialMonth shows how the social base of the business's first, partial
	// month was reduced
	PartialMonth *PartialMonth `json:"partial_month,omitempty"`
	// Holiday shows what wakacje składkowe took off the month's DRA
	Holiday       *ZUSHolidayMonth    `json:"holiday,omitempty"`
	Expected      ZUSAmounts          `json:"expected"`
	HealthBracket HealthBracketChoice `json:"health_bracket"`
	Paid          ZUSPaid             `json:"paid"`
	Difference    ZUSPaid             `json:"difference"`
	Due           Date                `json:"due"`
	// HealthReconciliation is the previous year's rozliczenie roczne, in the
	// April DRA
	HealthReconciliation *HealthReconciliation `json:"health_reconciliation,omitempty"`
}

// SmallPlusBase is the Mały ZUS Plus base and the figures it comes from;
// sources are "books" (computed by aga) or "record" (from the zus-status
// record). AnnualIncome is the revenue × 0.5 (art. 18c ust. 12); snapshots
// frozen before annual_revenue existed hold no AnnualRevenue and took the
// revenue as AnnualIncome.
type SmallPlusBase struct {
	IncomeYear    int    `json:"income_year"`
	AnnualRevenue *Money `json:"annual_revenue,omitempty"`
	AnnualIncome  Money  `json:"annual_income"`
	// IncomeSource is where the revenue comes from
	IncomeSource string `json:"income_source"`
	BusinessDays int    `json:"business_days"`
	DaysSource   string `json:"days_source"`
	// ComputedBase is 50% of the average monthly income, before the base is
	// held between the preferential and the full base
	ComputedBase Money `json:"computed_base"`
}

// ExpectedZUS computes the expected contributions for month m from the yearly
// parameters and the ZUS status in force, and compares them with the payments
// recorded for m. Problems are returned for a missing status or parameters;
// a Mały ZUS Plus record without the figures its base needs is reported by
// replay, and the month then has no expected social contributions.
func (l *Ledger) ExpectedZUS(m Month) (ZUSMonth, []Problem) {
	result := ZUSMonth{Period: m, Due: m.Next().Day(20)}
	var probs []Problem
	missing := func(kind string, msg i18n.Msg) {
		probs = append(probs, newProblem(kind, i18n.M("ZUS %s", m), m.String(), msg))
	}

	state, ok := l.ZUSStatusFor(m)
	if !ok {
		if _, hasSettings := l.settingsFor(m); hasSettings {
			missing(KindMissingZUSStatus, i18n.M("no ZUS status in force in %s (record one with: aga books zus-status)", m))
		} else {
			missing(KindMissingSettings, i18n.M("no settings in force in %s", m))
		}
	}
	params, hasParams := l.Params[m.Year()]
	if !hasParams {
		missing(KindMissingParams, missingParams(m.Year()))
	}

	result.Paid = l.zusPaid(m)
	if !ok || !hasParams {
		// the mode is chosen in the year's first DRA whatever its figures, so
		// it is asked while they are still to come
		if ok && !l.hasHealthMode(m.Year()) {
			_, _, prob := l.healthBasis(m)
			missing(KindMissingHealthMode, prob)
		}
		return result, probs
	}

	result.ZUSType = state.Type
	if state.Type == ZUSStartRelief && state.BusinessStart != nil {
		end := ReliefEnd(*state.BusinessStart)
		result.ReliefEnds = &end
	}
	base, hasBase := socialBase(params, state)
	if state.Type == ZUSSmallPlus {
		if sp, _ := l.smallPlusFigures(state); sp.IncomeSource != "" && sp.DaysSource != "" {
			result.SmallPlus = &sp
			base, hasBase = clampSmallPlus(params, sp.ComputedBase.Decimal), true
		}
	}
	if hasBase {
		full := base
		if days, ok := partialMonth(state, m); ok {
			base = RoundGrosze(full.Mul(decimal.NewFromInt(int64(days))).Div(decimal.NewFromInt(int64(daysInMonth(m)))))
			result.PartialMonth = &PartialMonth{FullMonthBase: NewMoney(full), InsuredDays: days}
		}
		result.SocialBase, result.Expected = socialContributions(params, full, base, state.Sickness)
		if l.holidayApplies(m) {
			result.Holiday, result.Expected = exemptHoliday(result.Expected, l.holidaySicknessExempt(m))
		}
	}
	if m == NewMonth(m.Year(), 4) && (l.Opening == nil || l.Opening.Start.Year() <= m.Year()) {
		rec, kind, prob := l.healthReconciliation(m.Year() - 1)
		switch {
		case !prob.IsZero():
			missing(kind, prob)
		case rec != nil:
			result.HealthReconciliation = rec
		}
	}
	switch _, _, prob := l.healthBasis(m); {
	case prob.IsZero():
		result.HealthBracket, result.Expected.Health = l.healthContribution(params, m)
	case !l.hasHealthMode(m.Year()):
		missing(KindMissingHealthMode, prob)
	default:
		missing(KindMissingRevenue, prob)
	}
	result.Difference = ZUSPaid{
		Social:     NewMoney(result.Paid.Social.Sub(result.Expected.SocialTotal.Decimal)),
		LabourFund: NewMoney(result.Paid.LabourFund.Sub(result.Expected.LabourFund.Decimal)),
		Health:     NewMoney(result.Paid.Health.Sub(result.Expected.Health.Decimal)),
	}
	return result, probs
}

// PartialMonth is the full-month social base and the days of the month the
// business was insured, for the month it started in
type PartialMonth struct {
	FullMonthBase Money `json:"full_month_base"`
	InsuredDays   int   `json:"insured_days"`
}

// partialMonth returns the insured days of month m when a business on full or
// preferential ZUS started in it after the 1st: the minimum base is reduced to
// those days (ulga na start has no social base, and every later status starts
// on the 1st)
func partialMonth(s ZUSState, m Month) (int, bool) {
	if (s.Type != ZUSFull && s.Type != ZUSPreferential) || s.BusinessStart == nil || s.BusinessStart.Month() != m {
		return 0, false
	}
	day := s.BusinessStart.Time().Day()
	if day == 1 {
		return 0, false
	}
	return daysInMonth(m) - day + 1, true
}

func daysInMonth(m Month) int { return m.LastDay().Time().Day() }

// socialBase returns the social contribution base of a fixed-base status:
// full on 60% of the forecast average wage, preferential on 30% of the minimum
// wage, nothing under ulga na start. Mały ZUS Plus has no fixed base (false).
func socialBase(p Params, s ZUSState) (decimal.Decimal, bool) {
	switch s.Type {
	case ZUSFull:
		return fullBase(p), true
	case ZUSPreferential:
		return preferentialBase(p), true
	case ZUSStartRelief:
		return decimal.Zero, true
	}
	return decimal.Zero, false
}

func fullBase(p Params) decimal.Decimal {
	return RoundGrosze(p.ForecastAverageWage.Mul(p.SocialBases.Full.Decimal))
}

func preferentialBase(p Params) decimal.Decimal {
	return RoundGrosze(p.MinimumWage.Mul(p.SocialBases.Preferential.Decimal))
}

// smallPlusComputedBase is 50% of the average monthly income (art. 18c ust.
// 2 and 4): the average income ÷ days × 30 is rounded to grosze, then halved
// and rounded again
func smallPlusComputedBase(income decimal.Decimal, days int) decimal.Decimal {
	average := RoundGrosze(income.Div(decimal.NewFromInt(int64(days))).Mul(decimal.NewFromInt(30)))
	return RoundGrosze(average.Mul(half))
}

// smallPlusIncomeOf is the yearly income under ryczałt that a Mały ZUS Plus
// base is computed from: the revenue × 0.5, rounded to grosze (art. 18c ust.
// 12 and 13)
func smallPlusIncomeOf(revenue decimal.Decimal) decimal.Decimal {
	return RoundGrosze(revenue.Mul(half))
}

// smallPlusLimit is the Mały ZUS Plus revenue limit for an income year of
// days of business: the limit × days ÷ the days of the year, rounded to
// grosze (art. 18c ust. 7); the whole limit for a full year
func smallPlusLimit(limit decimal.Decimal, year, days int) decimal.Decimal {
	total := daysInYear(year)
	if days >= total {
		return limit
	}
	return RoundGrosze(limit.Mul(decimal.NewFromInt(int64(days))).Div(decimal.NewFromInt(int64(total))))
}

var half = decimal.RequireFromString("0.5")

func daysInYear(year int) int {
	return NewDate(year, time.December, 31).Time().YearDay()
}

// clampSmallPlus holds a Mały ZUS Plus base between the preferential and the
// full base of the month's year
func clampSmallPlus(p Params, computed decimal.Decimal) decimal.Decimal {
	if low := preferentialBase(p); computed.LessThan(low) {
		return low
	}
	if high := fullBase(p); computed.GreaterThan(high) {
		return high
	}
	return computed
}

// socialContributions returns the social contributions on base. The Labour
// Fund is due only when the full-month base is at least the minimum wage, so
// full ZUS pays it, also on a partial first month's reduced base, and
// preferential ZUS does not; sickness only when insured. A zero base (ulga na
// start) gives no social contributions at all.
func socialContributions(p Params, fullMonthBase, base decimal.Decimal, sickness bool) (Money, ZUSAmounts) {
	labourFund := p.SocialRates.LabourFund.Decimal
	if fullMonthBase.LessThan(p.MinimumWage.Decimal) {
		labourFund = decimal.Zero
	}

	part := func(rate decimal.Decimal) Money { return NewMoney(RoundGrosze(base.Mul(rate))) }
	a := ZUSAmounts{
		Pension:    part(p.SocialRates.Pension.Decimal),
		Disability: part(p.SocialRates.Disability.Decimal),
		Accident:   part(p.SocialRates.Accident.Decimal),
		Sickness:   NewMoney(decimal.Zero),
		LabourFund: part(labourFund),
	}
	if sickness {
		a.Sickness = part(p.SocialRates.Sickness.Decimal)
	}
	a.SocialTotal = NewMoney(a.Pension.Add(a.Disability.Decimal).Add(a.Sickness.Decimal).Add(a.Accident.Decimal))
	return NewMoney(base), a
}

// healthContribution picks the ryczałt bracket for month m and returns its
// fixed contribution
func (l *Ledger) healthContribution(p Params, m Month) (HealthBracketChoice, Money) {
	basis, year, _ := l.healthBasis(m)
	bracket := p.Health.Brackets[len(p.Health.Brackets)-1]
	for _, b := range p.Health.Brackets {
		if b.UpTo != nil && !basis.GreaterThan(b.UpTo.Decimal) {
			bracket = b
			break
		}
	}
	amount := RoundGrosze(p.Health.Rate.Mul(HealthBase(p, bracket.BaseFraction)))
	choice := HealthBracketChoice{Basis: NewMoney(basis), UpTo: bracket.UpTo, BaseFraction: bracket.BaseFraction}
	if year != m.Year() {
		choice.BasisYear = year
	}
	return choice, NewMoney(amount)
}

// HealthBase is the monthly health base of a ryczałt bracket: the fraction ×
// the Q4 average wage, rounded to grosze. The contribution is the rate × this
// rounded base, as the DRA states them (blocks X 05 and XI 16, 17).
func HealthBase(p Params, fraction Fraction) decimal.Decimal {
	return RoundGrosze(fraction.Mul(p.Q4AverageWagePrevYear.Decimal))
}

// ytdRevenue is the register revenue from January through month m, plus the
// opening year-to-date revenue in the year the books start
func (l *Ledger) ytdRevenue(m Month) decimal.Decimal {
	total := decimal.Zero
	// revenue of the start year booked before aga
	if l.Opening != nil && l.Opening.Start.Year() == m.Year() {
		total = l.Opening.YTDRevenue.Decimal
	}
	for _, e := range l.Register[m.Year()] {
		if !m.Before(e.RevenueDate.Month()) {
			total = total.Add(e.Amount.Decimal)
		}
	}
	return total
}

// HealthDue is the health contribution to pay with z's DRA: the month's own
// amount, plus in April the rozliczenie roczne surcharge when the previous
// year comes out short (an overpaid year is refunded or credited, so it does
// not lower the payment)
func (z ZUSMonth) HealthDue() Money {
	if r := z.HealthReconciliation; r != nil && r.Difference.IsPositive() {
		return NewMoney(z.Expected.Health.Add(r.Difference.Decimal))
	}
	return z.Expected.Health
}

// draUncomputable says why aga cannot compute the whole DRA z, or nil
func draUncomputable(z ZUSMonth, probs []Problem) error {
	switch {
	case len(probs) > 0:
		return i18n.NewError("%v", probs[0].msg)
	case z.ZUSType == ZUSSmallPlus && z.SmallPlus == nil:
		return i18n.NewError("Mały ZUS Plus: no contribution base, the income figures are missing")
	}
	return nil
}

// zusPaymentProblems reports a recorded payment for open month m that falls
// short of the expected DRA z in any part. Closed months, months outside the
// books and months with nothing recorded are not checked; an overpaid part is
// not a problem.
func (l *Ledger) zusPaymentProblems(m Month, z ZUSMonth, probs []Problem) []Problem {
	if !slices.Contains(l.Open, m) || draUncomputable(z, probs) != nil {
		return nil
	}
	if z.Paid.Social.IsZero() && z.Paid.LabourFund.IsZero() && z.Paid.Health.IsZero() {
		return nil
	}
	// parts stay messages, so the problem is English in files
	var short i18n.Msg
	part := func(label i18n.Msg, paid, exp Money) {
		d := exp.Sub(paid.Decimal)
		if !d.IsPositive() {
			return
		}
		p := i18n.M("%s %s of %s (%s short)", label, paid.StringFixed(2), exp.StringFixed(2), NewMoney(d).StringFixed(2))
		if short.IsZero() {
			short = p
		} else {
			short = i18n.M("%s, %s", short, p)
		}
	}
	part(i18n.M("social"), z.Paid.Social, z.Expected.SocialTotal)
	part(i18n.M("Fundusz Pracy"), z.Paid.LabourFund, z.Expected.LabourFund)
	part(i18n.M("health"), z.Paid.Health, z.HealthDue())
	if short.IsZero() {
		return nil
	}
	return []Problem{newProblem(KindZUSUnderpaid, i18n.M("ZUS %s", m), m.String(),
		i18n.M("recorded %s: pay and record the rest (aga books zus-paid --date YYYY-MM-DD --for %s --as-expected), or take a payment recorded wrong out (aga books unpay --zus --date YYYY-MM-DD --for %s --reason …) and record it again", short, m, m))}
}

// ZUSRest returns what is still to pay for month m's DRA, part by part:
// expected less recorded, never below zero (an overpaid part has nothing
// left). It fails when aga cannot compute the DRA.
func (l *Ledger) ZUSRest(m Month) (ZUSPaid, ZUSMonth, error) {
	z, probs := l.ExpectedZUS(m)
	if err := draUncomputable(z, probs); err != nil {
		return ZUSPaid{}, z, err
	}
	rest := func(expected, paid Money) Money {
		return NewMoney(decimal.Max(expected.Sub(paid.Decimal), decimal.Zero))
	}
	return ZUSPaid{
		Social:     rest(z.Expected.SocialTotal, z.Paid.Social),
		LabourFund: rest(z.Expected.LabourFund, z.Paid.LabourFund),
		Health:     rest(z.HealthDue(), z.Paid.Health),
	}, z, nil
}

// ZUSCredited is what ZUS settled for month m from an overpayment: the
// credits recorded for it
func (l *Ledger) ZUSCredited(m Month) Money {
	total := decimal.Zero
	for _, z := range l.ZUS {
		if z.ForMonth == m && z.Credit {
			total = total.Add(z.Social.Add(z.LabourFund.Decimal).Add(z.Health.Decimal))
		}
	}
	return NewMoney(total)
}

// ZUSCreditRoom is the most ZUS can settle for month m from the overpayments
// the books show: what was paid in cash for each other month beyond what its
// DRA asks, over all funds, less the credits recorded so far
func (l *Ledger) ZUSCreditRoom(m Month) Money {
	room := decimal.Zero
	for _, o := range l.zusOverpaidMonths() {
		if o.month != m {
			room = room.Add(o.amount)
		}
	}
	for _, z := range l.ZUS {
		if z.Credit {
			room = room.Sub(z.Social.Add(z.LabourFund.Decimal).Add(z.Health.Decimal))
		}
	}
	return NewMoney(decimal.Max(room, decimal.Zero))
}

type zusOverpaidMonth struct {
	month  Month
	amount decimal.Decimal
}

// zusOverpaidMonths returns the months paid in cash beyond what their DRA
// asks, over social, Fundusz Pracy and health, in month order: against a
// closed month's frozen figures (the live ones for a holiday granted after
// its close, until the amend), the live figures of any other month; a month
// whose DRA aga cannot compute is left out
func (l *Ledger) zusOverpaidMonths() []zusOverpaidMonth {
	cash := map[Month]ZUSPaid{}
	var months []Month
	for _, z := range l.ZUS {
		if z.Credit {
			continue
		}
		p, seen := cash[z.ForMonth]
		if !seen {
			months = append(months, z.ForMonth)
		}
		cash[z.ForMonth] = ZUSPaid{Social: NewMoney(p.Social.Add(z.Social.Decimal)), LabourFund: NewMoney(p.LabourFund.Add(z.LabourFund.Decimal)), Health: NewMoney(p.Health.Add(z.Health.Decimal))}
	}
	slices.SortFunc(months, func(a, b Month) int { return a.Compare(b) })
	var out []zusOverpaidMonth
	for _, m := range months {
		z, ok := l.zusCorrected(m)
		if !ok {
			continue
		}
		p := cash[m]
		over := decimal.Max(p.Social.Sub(z.Expected.SocialTotal.Decimal), decimal.Zero).
			Add(decimal.Max(p.LabourFund.Sub(z.Expected.LabourFund.Decimal), decimal.Zero)).
			Add(decimal.Max(p.Health.Sub(z.HealthDue().Decimal), decimal.Zero))
		if over.IsPositive() {
			out = append(out, zusOverpaidMonth{m, over})
		}
	}
	return out
}

// ZUSOverpaidMonths returns the months other than m the books show paid
// beyond what their DRA asks
func (l *Ledger) ZUSOverpaidMonths(m Month) []Month {
	var out []Month
	for _, o := range l.zusOverpaidMonths() {
		if o.month != m {
			out = append(out, o.month)
		}
	}
	return out
}

// zusCorrected is the DRA month m's overpayment is measured against: a
// closed month's frozen ZUS block, unless the year's holiday is granted for m
// and the block does not have it yet, else the live figures
func (l *Ledger) zusCorrected(m Month) (ZUSMonth, bool) {
	for _, c := range l.Closed {
		if c.Month != m || c.ZUS == nil {
			continue
		}
		if h, ok := l.ZUSHolidays[m.Year()]; ok && h.Month == m && h.Confirmed() && c.ZUS.Holiday == nil {
			break
		}
		return *c.ZUS, true
	}
	z, probs := l.ExpectedZUS(m)
	return z, draUncomputable(z, probs) == nil
}

func (l *Ledger) zusPaid(m Month) ZUSPaid {
	social, fund, health := decimal.Zero, decimal.Zero, decimal.Zero
	for _, z := range l.ZUS {
		if z.ForMonth == m {
			social = social.Add(z.Social.Decimal)
			fund = fund.Add(z.LabourFund.Decimal)
			health = health.Add(z.Health.Decimal)
		}
	}
	return ZUSPaid{Social: NewMoney(social), LabourFund: NewMoney(fund), Health: NewMoney(health)}
}

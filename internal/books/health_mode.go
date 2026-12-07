package books

import (
	"fmt"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaHealthMode is the schema of a health contribution mode record
const SchemaHealthMode = "health-mode/v1"

// how the ryczałt health contribution is computed in a year (art. 81 ust. 2h
// ustawy o świadczeniach), chosen in the year's first DRA
const (
	// HealthCurrentYear: each month by the year's revenue from January through
	// the month, less the social contributions paid in that time
	HealthCurrentYear = "current_year"
	// HealthPreviousYear: every month of the year by the previous year's
	// revenue less the social contributions paid in it; only for a business
	// run through the whole previous year
	HealthPreviousYear = "previous_year"
)

// HealthMode is health-mode/v1: the health contribution mode of one year
type HealthMode struct {
	Schema     string `json:"schema"`
	Year       int    `json:"year"`
	Mode       string `json:"mode"`
	RecordedOn Date   `json:"recorded_on"`
	Reason     string `json:"reason,omitempty"`
}

func (HealthMode) schemaName() string { return SchemaHealthMode }

// HealthModePath returns the path of year's health mode record
func HealthModePath(year int) string { return fmt.Sprintf("inputs/health-mode/%d.json", year) }

// Validate checks the record on its own
func (h HealthMode) Validate() []Problem {
	p := problems{subject: i18n.M("health contribution mode %d", h.Year)}
	if h.Year < 2000 || h.RecordedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("year and recorded_on are required"))
	}
	if h.Mode != HealthCurrentYear && h.Mode != HealthPreviousYear {
		p.add(KindInvalidInput, i18n.M("mode %q is not current_year or previous_year", h.Mode))
	}
	return p.list
}

// healthBasis returns the revenue month m's health bracket is chosen by and
// the year it belongs to. The year's mode decides: current_year takes the
// year's revenue from January through m less the social contributions paid
// in that time, previous_year the whole previous year's. prob is set when
// the mode or the figures are missing.
func (l *Ledger) healthBasis(m Month) (basis decimal.Decimal, year int, prob i18n.Msg) {
	mode, ok := l.HealthModes[m.Year()]
	if !ok {
		return decimal.Zero, m.Year(), i18n.M("choose the health contribution mode for %d: aga books health-mode %d --mode current-year|previous-year", m.Year(), m.Year())
	}
	year, through := m.Year(), m
	if mode.Mode == HealthPreviousYear {
		year, through = m.Year()-1, NewMonth(m.Year()-1, time.December)
	}
	basis, ok = l.revenueLessSocial(through)
	if !ok {
		if f := l.Opening.legacyPrevYearField(); f != "" {
			return decimal.Zero, year, i18n.M("the health contribution needs the revenue of %d less the social contributions paid in it: add prev_year_revenue_after_social to %s in place of %s", year, OpeningFile, f)
		}
		return decimal.Zero, year, i18n.M("the health contribution needs the revenue of %d less the social contributions paid in it: add prev_year_revenue_after_social to %s", year, OpeningFile)
	}
	return basis, year, i18n.Msg{}
}

// revenueLessSocial returns the register revenue from January of m's year
// through m less the social contributions paid in that time, never below 0.
// Before the books, the opening carries it: ytd_revenue and ytd_social_paid
// for the start year up to the start, prev_year_revenue_after_social for the
// whole year before. ok is false when the books cannot know it.
func (l *Ledger) revenueLessSocial(m Month) (basis decimal.Decimal, ok bool) {
	if o := l.Opening; o != nil && o.Start.Year() > m.Year() {
		if o.Start.Year() != m.Year()+1 || m != NewMonth(m.Year(), time.December) {
			return decimal.Zero, false
		}
		return o.prevYearAfterSocial()
	}
	revenue, social := l.ytdRevenue(m), decimal.Zero
	if o := l.Opening; o != nil && o.Start.Year() == m.Year() {
		social = o.YTDSocialPaid.Decimal
	}
	for _, z := range l.ZUS {
		if z.Date.Time().Year() == m.Year() && !m.Before(z.Date.Month()) && l.inBooks(z.Date.Month()) && !z.Credit {
			social = social.Add(z.Social.Decimal)
		}
	}
	return decimal.Max(revenue.Sub(social), decimal.Zero), true
}

// prevYearAfterSocial returns the year before the start's revenue less the
// social contributions paid in it, never below 0: prev_year_revenue_after_social,
// or in books made before it the difference of prev_year_revenue and
// prev_year_social_paid. ok is false when the opening has neither form whole.
func (o *Opening) prevYearAfterSocial() (decimal.Decimal, bool) {
	if o.PrevYearRevenueAfterSocial != nil {
		return decimal.Max(o.PrevYearRevenueAfterSocial.Decimal, decimal.Zero), true
	}
	if o.PrevYearRevenue == nil || o.PrevYearSocialPaid == nil {
		return decimal.Zero, false
	}
	return decimal.Max(o.PrevYearRevenue.Decimal.Sub(o.PrevYearSocialPaid.Decimal), decimal.Zero), true
}

// legacyPrevYearField names the half of the old pair an opening holds when
// it has only one, for a message to say the new field goes in its place;
// empty otherwise (a nil opening included)
func (o *Opening) legacyPrevYearField() string {
	if o == nil || o.PrevYearRevenueAfterSocial != nil {
		return ""
	}
	switch {
	case o.PrevYearRevenue != nil && o.PrevYearSocialPaid == nil:
		return "prev_year_revenue"
	case o.PrevYearSocialPaid != nil && o.PrevYearRevenue == nil:
		return "prev_year_social_paid"
	}
	return ""
}

// previousYearCheck reports a previous_year mode for a year whose previous
// year the business did not run through, as far as the ZUS status records
// tell (a business start after its 1 January)
func (l *Ledger) previousYearCheck() {
	for y, mode := range l.HealthModes {
		if mode.Mode != HealthPreviousYear {
			continue
		}
		if start := l.startedAfter(NewDate(y-1, time.January, 1)); start != nil {
			l.problem(KindInvalidInput, i18n.M("health contribution mode %d", y), "",
				i18n.M("previous_year needs the business run through all of %d, but it started on %s", y-1, *start))
		}
	}
}

// startedAfter returns the business start of a ZUS status record when it is
// after d
func (l *Ledger) startedAfter(d Date) *Date {
	for _, s := range l.ZUSStatuses {
		if s.BusinessStart != nil && s.BusinessStart.After(d) {
			return s.BusinessStart
		}
	}
	return nil
}

func (l *Ledger) hasHealthMode(year int) bool {
	_, ok := l.HealthModes[year]
	return ok
}

// HealthReconciliation is the yearly settlement of the ryczałt health
// contribution (rozliczenie roczne), shown in the April DRA of the next year:
// the year's contribution by its whole revenue less the social contributions
// paid in it, against what the monthly DRAs declared
type HealthReconciliation struct {
	Year int `json:"year"`
	// Basis is the year's revenue less the social contributions paid in it
	Basis        Money    `json:"basis"`
	UpTo         *Money   `json:"up_to,omitempty"`
	BaseFraction Fraction `json:"base_fraction"`
	// Months is how many months of the year owed the contribution
	Months int `json:"months"`
	// AnnualBase is the months × the bracket fraction × the Q4 average wage,
	// rounded to grosze once; Annual is the rate × it. Snapshots frozen
	// before it was stored have none.
	AnnualBase *Money `json:"annual_base,omitempty"`
	Annual     Money  `json:"annual"`
	// Declared is the sum of the monthly contributions declared: the closed
	// months' snapshots, aga's figure for open months, the opening's for the
	// months before the books
	Declared Money `json:"declared"`
	// Difference is Annual - Declared: to pay when positive, overpaid when
	// negative
	Difference Money `json:"difference"`
}

// healthReconciliation settles year y's health contribution; nil when the
// books know nothing of y, a problem kind and message when figures are
// missing
func (l *Ledger) healthReconciliation(y int) (*HealthReconciliation, string, i18n.Msg) {
	if !l.knowsYear(y) {
		return nil, "", i18n.Msg{}
	}
	params, ok := l.Params[y]
	if !ok {
		if y < FirstParamsYear() {
			return nil, KindMissingRevenue, i18n.M("the rozliczenie roczne of %d needs the %d parameters (add %s)", y, y, ParamsPath(y))
		}
		return nil, KindMissingRevenue, i18n.M("the rozliczenie roczne of %d needs the %d parameters (aga books params %d)", y, y, y)
	}
	basis, ok := l.revenueLessSocial(NewMonth(y, time.December))
	if !ok {
		if f := l.Opening.legacyPrevYearField(); f != "" {
			return nil, KindMissingRevenue, i18n.M("the rozliczenie roczne of %d needs the revenue of %d less the social contributions paid in it: add prev_year_revenue_after_social to %s in place of %s", y, y, OpeningFile, f)
		}
		return nil, KindMissingRevenue, i18n.M("the rozliczenie roczne of %d needs the revenue of %d less the social contributions paid in it: add prev_year_revenue_after_social to %s", y, y, OpeningFile)
	}
	bracket := params.Health.Brackets[len(params.Health.Brackets)-1]
	for _, b := range params.Health.Brackets {
		if b.UpTo != nil && !basis.GreaterThan(b.UpTo.Decimal) {
			bracket = b
			break
		}
	}
	// the declared sum is what the monthly DRAs say ("wynikająca ze
	// złożonych dokumentów"): a closed month counts with the health its
	// snapshot froze, an open one with aga's figure; months before the books
	// were declared by the earlier bookkeeping and come from the opening
	filed := map[Month]Money{}
	for _, c := range l.Closed {
		if c.ZUS != nil && c.Month.Year() == y {
			filed[c.Month] = c.ZUS.Expected.Health
		}
	}
	settled := func(months int, declared decimal.Decimal) *HealthReconciliation {
		annualBase := NewMoney(annualHealthBase(months, bracket.BaseFraction, params.Q4AverageWagePrevYear.Decimal))
		annual := RoundGrosze(params.Health.Rate.Mul(annualBase.Decimal))
		return &HealthReconciliation{Year: y, Basis: NewMoney(basis), UpTo: bracket.UpTo, BaseFraction: bracket.BaseFraction,
			Months: months, AnnualBase: &annualBase, Annual: NewMoney(annual), Declared: NewMoney(declared), Difference: NewMoney(annual.Sub(declared))}
	}
	year := l.healthYearMonths(y)
	if rec, ok := l.yearDeclared(y); ok {
		// the whole year as recorded, the month aga computes included: what
		// the DRAs filed, not aga's figure for them
		if year.Months() == 0 {
			return nil, "", i18n.Msg{} // the business started after y
		}
		return settled(year.Months(), rec.Amount.Decimal), "", i18n.Msg{}
	}
	declared, months := decimal.Zero, 0
	before := year.Before
	for _, m := range year.Own {
		if health, ok := filed[m]; ok {
			declared, months = declared.Add(health.Decimal), months+1
			continue
		}
		z, probs := l.ExpectedZUS(m)
		if len(probs) > 0 {
			return nil, KindMissingRevenue, i18n.M("the rozliczenie roczne of %d needs the health contribution of %s, which cannot be computed yet", y, m)
		}
		declared, months = declared.Add(z.Expected.Health.Decimal), months+1
	}
	if months == 0 && (before == 0 || l.Opening == nil) {
		return nil, "", i18n.Msg{} // the books know nothing of y
	}
	if before > 0 {
		earlier, ok := l.declaredBefore(y)
		switch {
		case !ok && l.Opening != nil && l.Opening.Start.Year() == y+1:
			return nil, KindMissingHealthDeclared, i18n.M("the rozliczenie roczne of %d needs the health contributions declared for the whole of %d: aga books health-declared %d <amount>", y, y, y)
		case !ok:
			return nil, KindMissingRevenue, i18n.M("the rozliczenie roczne of %d needs the health contributions declared for its months before the books: add %s to %s", y, "ytd_health_declared", OpeningFile)
		}
		declared, months = declared.Add(earlier), months+before
	}
	return settled(months, declared), "", i18n.Msg{}
}

// yearDeclared returns the record of the health contributions declared for
// y when y is the year before the books
func (l *Ledger) yearDeclared(y int) (HealthDeclared, bool) {
	if l.Opening == nil || l.Opening.Start.Year() != y+1 {
		return HealthDeclared{}, false
	}
	rec, ok := l.HealthDeclared[y]
	return rec, ok
}

// healthYear is year y's months for the rozliczenie roczne, from the business
// start on: Own are those aga computes with a ZUS status in force, Before
// those before the books, which the earlier bookkeeping declared
type healthYear struct {
	Own    []Month
	Before int
}

// Months is how many months of the year owed the contribution
func (h healthYear) Months() int { return len(h.Own) + h.Before }

// healthYearMonths counts year y's months from the statuses, the business
// start and the month before the books alone (no params, no revenue), so the
// settlement and the checks of the declared figures count the same months;
// none for a business known to start after y
func (l *Ledger) healthYearMonths(y int) healthYear {
	var h healthYear
	if l.startedAfter(NewDate(y, time.December, 31)) != nil {
		return h
	}
	pre, _ := l.PreStartMonth()
	start := l.businessStartIn(y)
	for m := NewMonth(y, time.January); m.Year() == y; m = m.Next() {
		_, inForce := l.ZUSStatusFor(m)
		switch {
		case start != nil && m.Before(start.Month()):
			// before the business
		case !l.computesHealth(m) || (m == pre && !inForce):
			h.Before++ // filed by the earlier bookkeeping
		case inForce:
			h.Own = append(h.Own, m)
		}
	}
	return h
}

// annualHealthBase is the annual ryczałt health base of the rozliczenie
// roczne: the months × the bracket fraction × the Q4 average wage, rounded to
// grosze once, not summed from rounded monthly bases (ZUS's 2025 bases are
// 61 554,10, 102 590,16 and 184 662,29)
func annualHealthBase(months int, fraction Fraction, wage decimal.Decimal) decimal.Decimal {
	return RoundGrosze(decimal.NewFromInt(int64(months)).Mul(fraction.Decimal).Mul(wage))
}

// computesHealth reports whether aga computes month m's DRA: a books month,
// or the month right before the books start
func (l *Ledger) computesHealth(m Month) bool {
	if l.Opening == nil {
		return true
	}
	pre, _ := l.PreStartMonth()
	return !m.Before(pre)
}

// declaredBefore returns the health contributions the earlier bookkeeping
// declared for the start year's months before aga's (the year before the
// start has its record, yearDeclared)
func (l *Ledger) declaredBefore(y int) (decimal.Decimal, bool) {
	o := l.Opening
	switch {
	case o == nil:
		return decimal.Zero, false
	case o.Start.Year() == y && o.YTDHealthDeclared != nil:
		return o.YTDHealthDeclared.Decimal, true
	}
	return decimal.Zero, false
}

// knowsYear reports whether the books hold anything of year y: a month they
// compute, or the opening's figures of the year before a January start
func (l *Ledger) knowsYear(y int) bool {
	if o := l.Opening; o != nil && o.Start.Year() == y+1 {
		_, recorded := l.HealthDeclared[y]
		return recorded || o.PrevYearRevenueAfterSocial != nil || o.PrevYearRevenue != nil
	}
	for m := NewMonth(y, time.January); m.Year() == y; m = m.Next() {
		if _, ok := l.ZUSStatusFor(m); ok && l.computesHealth(m) && l.inBooksOrPreStart(m) {
			return true
		}
	}
	return false
}

func (l *Ledger) inBooksOrPreStart(m Month) bool {
	if l.Opening == nil {
		return len(l.Open) > 0 && !m.Before(l.Open[0]) || len(l.Closed) > 0 && !m.Before(l.Closed[0].Month)
	}
	pre, _ := l.PreStartMonth()
	return !m.Before(pre)
}

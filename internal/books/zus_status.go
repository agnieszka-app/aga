package books

import (
	"slices"
	"sort"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// ZUSState is one stretch of the ZUS status: a zus-status record, or a legacy
// settings period for months no record covers. It lasts from From until the
// next state.
type ZUSState struct {
	From          Month
	Type          string
	Sickness      bool
	BusinessStart *Date
	Since         *Month
	SmallPlus     *SmallPlusData
	// Legacy marks a state taken from the settings rather than a record
	Legacy bool
}

// StateOf turns a record into the state it starts
func StateOf(z ZUSStatus) ZUSState {
	return ZUSState{From: z.From, Type: z.Type, Sickness: z.SicknessInsurance,
		BusinessStart: z.BusinessStart, Since: z.Since, SmallPlus: z.SmallPlus}
}

// zusStates returns the ZUS timeline: the legacy settings periods with a ZUS
// status before the first record (all of them without records), then the
// records
func (l *Ledger) zusStates() []ZUSState {
	var states []ZUSState
	if l.Settings != nil {
		for _, sp := range l.Settings.Periods {
			if !sp.HasZUS() || (len(l.ZUSStatuses) > 0 && !sp.From.Before(l.ZUSStatuses[0].From)) {
				continue
			}
			states = append(states, ZUSState{From: sp.From, Type: sp.ZUSType, Sickness: sp.Sickness(), Legacy: true})
		}
		sort.SliceStable(states, func(i, j int) bool { return states[i].From.Before(states[j].From) })
	}
	for _, z := range l.ZUSStatuses {
		states = append(states, StateOf(z))
	}
	return states
}

// stateIndex returns the index of the state in force in m, or -1
func stateIndex(states []ZUSState, m Month) int {
	found := -1
	for i, s := range states {
		if !m.Before(s.From) {
			found = i
		}
	}
	return found
}

// ZUSStatusFor returns the ZUS state in force in month m
func (l *Ledger) ZUSStatusFor(m Month) (ZUSState, bool) {
	states := l.zusStates()
	i := stateIndex(states, m)
	if i < 0 {
		return ZUSState{}, false
	}
	return states[i], true
}

// ReliefEnd is the last day of ulga na start: the end of the 6th full calendar
// month after the business started (a start on the 1st makes that month the
// first full one)
func ReliefEnd(businessStart Date) Date {
	first := businessStart.Month()
	if businessStart.Time().Day() != 1 {
		first = first.Next()
	}
	return addMonths(first, 5).LastDay()
}

func addMonths(m Month, n int) Month { return m.FirstDay().AddMonths(n).Month() }

// monthsBetween counts the months from a to b, b excluded
func monthsBetween(a, b Month) int {
	return (b.Year()-a.Year())*12 + int(b.month) - int(a.month)
}

// runFirst returns the index of the first record of the preferential run
// state i belongs to
func runFirst(states []ZUSState, i int) int {
	k := i
	for k > 0 && states[k-1].Type == ZUSPreferential && !states[k-1].Legacy {
		k--
	}
	return k
}

// runStart returns the first counted month of the preferential run state i
// belongs to when the records show it: a business that started on
// preferential ZUS counts from its first full month (a partial first month
// does not count), a run right after ulga na start from its first month. A
// since in such a run is refused.
func runStart(states []ZUSState, i int) (Month, bool) {
	k := runFirst(states, i)
	first := states[k]
	switch {
	case first.Legacy:
		return Month{}, false
	case first.BusinessStart != nil:
		if _, partial := partialMonth(first, first.From); partial {
			return first.From.Next(), true
		}
		return first.From, true
	case k > 0 && states[k-1].Type == ZUSStartRelief:
		return first.From, true
	}
	return Month{}, false
}

// sinceRefused reports a since on state i where the records show when its
// preferential run began; a since on the record with the business start is
// refused by Validate
func sinceRefused(states []ZUSState, i int) bool {
	s := states[i]
	if s.Type != ZUSPreferential || s.Since == nil || s.Legacy || s.BusinessStart != nil {
		return false
	}
	_, known := runStart(states, i)
	return known
}

var errSinceRefused = i18n.NewError("since is not used here: the records show when preferencyjny ZUS began")

// preferentialStart returns the first counted month of the preferential run
// state i belongs to: what the records show, else the earliest since in the
// run, else the from of its first record. A run that began in the legacy
// settings without a since has no known start.
func preferentialStart(states []ZUSState, i int) (Month, bool) {
	if start, ok := runStart(states, i); ok {
		return start, true
	}
	k := runFirst(states, i)
	for j := k; j <= i; j++ {
		if states[j].Since != nil {
			return *states[j].Since, true
		}
	}
	if states[k].Legacy || (k > 0 && states[k-1].Type == ZUSPreferential) {
		return Month{}, false
	}
	return states[k].From, true
}

// preferentialMonths is how long preferential ZUS lasts
const preferentialMonths = 24

// CheckTransition reports why next cannot follow prev (nil prev: no earlier
// status), or nil when it can
func CheckTransition(prev *ZUSState, next ZUSState) error {
	if prev == nil {
		return nil
	}
	if next.Type == ZUSStartRelief {
		return i18n.NewError("ulga na start can only be the first ZUS status, not follow %s", ZUSTypeName(prev.Type))
	}
	if next.BusinessStart != nil {
		return i18n.NewError("business_start belongs to the first ZUS status")
	}
	switch prev.Type {
	case ZUSStartRelief:
		if prev.BusinessStart == nil {
			return nil // an invalid record, reported on its own
		}
		end := ReliefEnd(*prev.BusinessStart)
		if want := end.Month().Next(); next.From != want {
			return i18n.NewError("ulga na start runs until %s, so the next status starts in %s", end, want)
		}
	case ZUSPreferential:
		if next.Type == ZUSPreferential && next.Sickness == prev.Sickness {
			return i18n.NewError("preferencyjny ZUS is already in force with the same sickness insurance")
		}
	case ZUSSmallPlus:
		switch next.Type {
		case ZUSPreferential:
			return i18n.NewError("preferencyjny ZUS cannot follow Mały ZUS Plus")
		case ZUSSmallPlus:
			if want := NewMonth(prev.From.Year()+1, time.January); next.From != want {
				return i18n.NewError("Mały ZUS Plus is set for a year: the next record starts in %s", want)
			}
		}
	case ZUSFull:
		switch next.Type {
		case ZUSPreferential:
			return i18n.NewError("preferencyjny ZUS cannot follow pełny ZUS")
		case ZUSSmallPlus:
			if next.From.month != time.January {
				return i18n.NewError("Mały ZUS Plus can follow pełny ZUS only from January")
			}
		case ZUSFull:
			if next.Sickness == prev.Sickness {
				return i18n.NewError("pełny ZUS is already in force with the same sickness insurance")
			}
		}
	}
	return nil
}

// checkZUSStatuses reports records that break the transition rules and open
// months whose status has run out
func (l *Ledger) checkZUSStatuses() {
	states := l.zusStates()
	for i, s := range states {
		if s.Legacy || i == 0 {
			continue
		}
		if err := CheckTransition(&states[i-1], s); err != nil {
			l.problem(KindInvalidZUSTransition, i18n.M("ZUS status %s", s.From), s.From.String(), i18n.M("%v", err))
		}
		if sinceRefused(states, i) {
			l.problem(KindInvalidZUSTransition, i18n.M("ZUS status %s", s.From), s.From.String(), i18n.M("%v", errSinceRefused))
		}
	}
	l.checkSmallPlusMonths(states)
	l.checkSmallPlusData(states)

	for _, m := range l.Open {
		i := stateIndex(states, m)
		if i < 0 {
			continue // ExpectedZUS reports the month without a status
		}
		if p, out := runOutProblem(states, i, m); out {
			l.Problems = append(l.Problems, p)
		}
	}
}

// runOutProblem is the problem of month m when state i, in force in it by the
// records, ran out before
func runOutProblem(states []ZUSState, i int, m Month) (Problem, bool) {
	msg := statusRunOut(states, i, m)
	if msg.IsZero() {
		return Problem{}, false
	}
	return newProblem(KindMissingZUSStatus, i18n.M("ZUS %s", m), m.String(), i18n.M("%v; record the next ZUS status", msg)), true
}

// firstRunOut is the first month of those up to m that the status in force
// in m no longer covers: the next status starts there, however late aga is
// asked
func (l *Ledger) firstRunOut(m Month) Month {
	states := l.zusStates()
	for prev := m.Prev(); !l.IsClosed(prev) && !l.hasZUSRecord(prev); prev = prev.Prev() {
		i := stateIndex(states, prev)
		if i < 0 || statusRunOut(states, i, prev).IsZero() {
			break
		}
		m = prev
	}
	return m
}

// hasZUSRecord reports a ZUS status record starting in m
func (l *Ledger) hasZUSRecord(m Month) bool {
	return slices.ContainsFunc(l.ZUSStatuses, func(z ZUSStatus) bool { return z.From == m })
}

// statusRunOut explains why state i no longer applies in month m; zero when
// it still does
func statusRunOut(states []ZUSState, i int, m Month) i18n.Msg {
	s := states[i]
	switch s.Type {
	case ZUSStartRelief:
		if s.BusinessStart != nil {
			if end := ReliefEnd(*s.BusinessStart); end.Month().Before(m) {
				return i18n.M("ulga na start ended on %s", end)
			}
		}
	case ZUSPreferential:
		if start, ok := preferentialStart(states, i); ok && monthsBetween(start, m) >= preferentialMonths {
			return i18n.M("preferencyjny ZUS from %s ended after %d months in %s", start, preferentialMonths, addMonths(start, preferentialMonths-1))
		}
	case ZUSSmallPlus:
		if m.Year() > s.From.Year() {
			return i18n.M("Mały ZUS Plus %d does not cover %d", s.From.Year(), m.Year())
		}
	}
	return i18n.Msg{}
}

// small_plus limits: at most 36 months in any 60
const (
	smallPlusMaxMonths = 36
	smallPlusWindow    = 60
)

// checkSmallPlusMonths reports a small_plus record whose last month has more
// than 36 Mały ZUS Plus months in the 60 months ending there. Only records
// count: aga does not know Mały ZUS Plus used before the books.
func (l *Ledger) checkSmallPlusMonths(states []ZUSState) {
	used, spans := smallPlusSpans(states)
	for _, sp := range spans {
		if count := smallPlusCount(used, sp.last); count > smallPlusMaxMonths {
			l.problem(KindZUSStatus, i18n.M("ZUS status %s", sp.from), sp.from.String(),
				i18n.M("Mały ZUS Plus for %d months in the %d months up to %s; at most %d are allowed", count, smallPlusWindow, sp.last, smallPlusMaxMonths))
		}
	}
}

// smallPlusSpan is the months a small_plus record covers
type smallPlusSpan struct{ from, last Month }

// smallPlusSpans returns the months of Mały ZUS Plus the records cover, and
// the span of each record: to december, or to the next record
func smallPlusSpans(states []ZUSState) (used map[Month]bool, spans []smallPlusSpan) {
	used = map[Month]bool{}
	for i, s := range states {
		if s.Type != ZUSSmallPlus || s.Legacy {
			continue
		}
		last := NewMonth(s.From.Year(), time.December)
		if i+1 < len(states) && states[i+1].From.Before(last.Next()) {
			last = states[i+1].From.Prev()
		}
		for m := s.From; !last.Before(m); m = m.Next() {
			used[m] = true
		}
		spans = append(spans, smallPlusSpan{s.From, last})
	}
	return used, spans
}

// smallPlusCount counts the used months of the 60 ending with last
func smallPlusCount(used map[Month]bool, last Month) int {
	count := 0
	for m := addMonths(last, -(smallPlusWindow - 1)); !last.Before(m); m = m.Next() {
		if used[m] {
			count++
		}
	}
	return count
}

// smallPlusYearLeft reports whether a whole year of Mały ZUS Plus from
// january stays within 36 months in 60, by the records
func (l *Ledger) smallPlusYearLeft(january Month) bool {
	used, _ := smallPlusSpans(append(l.zusStates(), ZUSState{From: january, Type: ZUSSmallPlus}))
	return smallPlusCount(used, NewMonth(january.Year(), time.December)) <= smallPlusMaxMonths
}

// smallPlusMinDays is the shortest business in the income year that still
// allows Mały ZUS Plus
const smallPlusMinDays = 60

// zusIssue is a problem found with a record, before it gets its subject
type zusIssue struct {
	kind string
	msg  i18n.Msg
}

// businessStartIn returns the business start recorded on the first ZUS
// status when it is in year
func (l *Ledger) businessStartIn(year int) *Date {
	for _, z := range l.ZUSStatuses {
		if z.BusinessStart != nil && z.BusinessStart.Time().Year() == year {
			return z.BusinessStart
		}
	}
	return nil
}

// incomeYearCovered reports whether the books hold all revenue of year: with
// an opening, it starts in or before year (the opening YTD revenue covers a
// mid-year start); without, the earliest books month is not after January of
// year, or after the business start when the business began that year
func (l *Ledger) incomeYearCovered(year int) bool {
	if l.Opening != nil {
		return l.Opening.Start.Year() <= year
	}
	var first Month
	if len(l.Closed) > 0 {
		first = l.Closed[0].Month
	}
	if len(l.Open) > 0 && (first.IsZero() || l.Open[0].Before(first)) {
		first = l.Open[0]
	}
	if first.IsZero() {
		return false
	}
	need := NewMonth(year, time.January)
	if start := l.businessStartIn(year); start != nil {
		need = start.Month()
	}
	return !need.Before(first)
}

// openingRevenueUnknown reports books begun during year whose opening has no
// revenue for the months before, though the business ran then: books init
// writes 0 when the figure is not given, so it may be missing, not nil
func (l *Ledger) openingRevenueUnknown(year int) bool {
	if l.Opening == nil || l.Opening.Start.Year() != year || !l.Opening.YTDRevenue.IsZero() {
		return false
	}
	first := NewMonth(year, time.January)
	if start := l.businessStartIn(year); start != nil {
		first = start.Month()
	}
	return first.Before(l.Opening.Start)
}

// smallPlusRevenue is the yearly revenue a Mały ZUS Plus base is computed
// from when the books hold the year: the register revenue of the year
// (register adjustments included) plus the opening year-to-date revenue in
// the year the books start. The income is half of it (smallPlusIncomeOf).
func (l *Ledger) smallPlusRevenue(year int) decimal.Decimal {
	total := decimal.Zero
	if l.Opening != nil && l.Opening.Start.Year() == year {
		total = l.Opening.YTDRevenue.Decimal
	}
	for _, e := range l.Register[year] {
		total = total.Add(e.Amount.Decimal)
	}
	return total
}

// businessDays counts the days of year from 1 January, or from the business
// start in that year, to 31 December
func (l *Ledger) businessDays(year int) int {
	from := NewDate(year, time.January, 1)
	if start := l.businessStartIn(year); start != nil {
		from = *start
	}
	to := NewDate(year, time.December, 31)
	return int(to.Time().Sub(from.Time()).Hours()/24) + 1
}

// smallPlusFigures works out the income and business days of a small_plus
// state: from the books when they hold the income year, else from the record.
// Issues explain what is missing or does not add up; the figures are usable
// when both sources are set.
func (l *Ledger) smallPlusFigures(s ZUSState) (SmallPlusBase, []zusIssue) {
	var issues []zusIssue
	if s.SmallPlus == nil {
		return SmallPlusBase{}, []zusIssue{{KindMissingZUSStatus, i18n.M("small_plus figures are missing")}}
	}
	data := *s.SmallPlus
	sp := SmallPlusBase{IncomeYear: data.IncomeYear}
	ambiguous := false
	setRevenue := func(revenue decimal.Decimal, source string) {
		r := NewMoney(revenue)
		sp.AnnualRevenue, sp.AnnualIncome, sp.IncomeSource = &r, NewMoney(smallPlusIncomeOf(revenue)), source
	}

	switch {
	case l.incomeYearCovered(data.IncomeYear):
		setRevenue(l.smallPlusRevenue(data.IncomeYear), "books")
		revenue, income := *sp.AnnualRevenue, sp.AnnualIncome
		switch {
		case data.AnnualRevenue != nil && !data.AnnualRevenue.Equal(revenue.Decimal):
			issues = append(issues, zusIssue{KindZUSStatus, i18n.M("annual_revenue %s differs from %s, the %d revenue in the books",
				data.AnnualRevenue.StringFixed(2), revenue.StringFixed(2), data.IncomeYear)})
		case data.AnnualRevenue == nil && data.AnnualIncome != nil &&
			!data.AnnualIncome.Equal(revenue.Decimal) && !data.AnnualIncome.Equal(income.Decimal):
			// a record written before annual_revenue gave the revenue or the
			// income here; either agrees with the books
			issues = append(issues, zusIssue{KindZUSStatus, i18n.M("annual_income %s is neither %s, the %d revenue in the books, nor %s, the income from it",
				data.AnnualIncome.StringFixed(2), revenue.StringFixed(2), data.IncomeYear, income.StringFixed(2))})
		}
		sp.BusinessDays, sp.DaysSource = l.businessDays(data.IncomeYear), "books"
	case data.AnnualRevenue != nil:
		setRevenue(data.AnnualRevenue.Decimal, "record")
	case data.AnnualIncome != nil:
		// written before annual_revenue: the number may be the revenue or
		// the income, and aga must not guess which
		ambiguous = true
		issues = append(issues, zusIssue{KindZUSStatus, i18n.M(
			"%s gives annual_income %s for %d, which the books do not hold, and aga cannot tell whether it is the revenue or the income: add \"annual_revenue\" with the year's revenue (aga computes the income, half of it under ryczałt) and run aga books replay",
			ZUSStatusPath(s.From), data.AnnualIncome.StringFixed(2), data.IncomeYear)})
	}
	if data.BusinessDays != nil {
		sp.BusinessDays, sp.DaysSource = *data.BusinessDays, "record"
	}

	if sp.IncomeSource == "" || sp.DaysSource == "" {
		if !ambiguous || sp.DaysSource == "" {
			issues = append(issues, zusIssue{KindMissingZUSStatus, i18n.M(
				"the books do not hold %d: small_plus needs annual_revenue and business_days", data.IncomeYear)})
		}
		return sp, issues
	}
	if sp.BusinessDays < smallPlusMinDays {
		issues = append(issues, zusIssue{KindZUSStatus, i18n.M(
			"Mały ZUS Plus needs at least %d days of business in %d, not %d", smallPlusMinDays, data.IncomeYear, sp.BusinessDays)})
	}
	sp.ComputedBase = NewMoney(smallPlusComputedBase(sp.AnnualIncome.Decimal, sp.BusinessDays))
	return sp, issues
}

// checkSmallPlusData reports small_plus records whose figures are missing or
// do not add up, and revenue above the limit, prorated by the days of
// business, when the revenue is known
func (l *Ledger) checkSmallPlusData(states []ZUSState) {
	for _, s := range states {
		if s.Type != ZUSSmallPlus || s.Legacy {
			continue
		}
		subject, period := i18n.M("ZUS status %s", s.From), s.From.String()
		sp, issues := l.smallPlusFigures(s)
		for _, is := range issues {
			l.problem(is.kind, subject, period, is.msg)
		}
		if sp.AnnualRevenue == nil || sp.DaysSource == "" {
			continue // the revenue limit cannot be checked
		}
		params, ok := l.Params[s.From.Year()]
		switch {
		case !ok:
			// ExpectedZUS reports the missing parameters of every month
		case params.SmallPlusRevenueLimit == nil:
			l.problem(KindMissingParams, subject, period, i18n.M("params %d need small_plus_revenue_limit to check the %d revenue", s.From.Year(), sp.IncomeYear))
		default:
			if msg := smallPlusOverLimit(sp.IncomeYear, sp.AnnualRevenue.Decimal, sp.BusinessDays, params.SmallPlusRevenueLimit.Decimal); !msg.IsZero() {
				l.problem(KindZUSStatus, subject, period, msg)
			}
		}
	}
}

// smallPlusOverLimit says why the revenue of year is above the Mały ZUS Plus
// limit for its days of business, or nothing
func smallPlusOverLimit(year int, revenue decimal.Decimal, days int, limit decimal.Decimal) i18n.Msg {
	allowed := smallPlusLimit(limit, year, days)
	if !revenue.GreaterThan(allowed) {
		return i18n.Msg{}
	}
	if allowed.Equal(limit) {
		return i18n.M("the %d revenue %s is above the Mały ZUS Plus limit %s",
			year, NewMoney(revenue).StringFixed(2), NewMoney(limit).StringFixed(2))
	}
	return i18n.M("the %d revenue %s is above the Mały ZUS Plus limit %s for %d days of business (%s for a full year)",
		year, NewMoney(revenue).StringFixed(2), NewMoney(allowed).StringFixed(2), days, NewMoney(limit).StringFixed(2))
}

// closedZUSChanged reports whether the inputs now give closed month c a DRA
// that needs a korekta (zusKorektaNeeded)
func (l *Ledger) closedZUSChanged(c Closed) bool {
	if c.ZUS == nil {
		return false
	}
	fresh, _ := l.ExpectedZUS(c.Month)
	return zusKorektaNeeded(*c.ZUS, fresh)
}

// zusKorektaNeeded reports whether fresh figures differ from the DRA filed
// (frozen in a snapshot) in a way ZUS wants corrected. Revenue found late
// does not count in a month settled on the current year's revenue: it is
// counted in the next DRA of the year and in the rozliczenie roczne (ZUS,
// "Zasady korygowania składki zdrowotnej wykazanej w dokumentach
// miesięcznych i w rocznym rozliczeniu"), so the health that moved with the
// bracket basis alone keeps its filed amount. Everything else counts: the
// status, the social contributions and Fundusz Pracy (a holiday included),
// the health mode, a health change at the same bracket (a rate or a
// parameter), a threshold that moves the bracket at the same basis, the
// previous year's revenue in the previous-year mode even at the same
// bracket, and the April settlement of a snapshot that carries its annual
// base.
func zusKorektaNeeded(filed, fresh ZUSMonth) bool {
	if fresh.ZUSType != filed.ZUSType || !sameSocial(fresh.Expected, filed.Expected) {
		return true
	}
	fb, nb := filed.HealthBracket, fresh.HealthBracket
	switch {
	case fb.BasisYear != nb.BasisYear:
		return true // the health mode changed
	case fb.BasisYear != 0:
		// previous-year mode: the declared revenue itself is what counts
		if !fb.Basis.Equal(nb.Basis.Decimal) || !fresh.Expected.Health.Equal(filed.Expected.Health.Decimal) {
			return true
		}
	case !fresh.Expected.Health.Equal(filed.Expected.Health.Decimal):
		// current-year mode: only a bracket moved by the revenue is left to
		// the next DRA and the settlement
		if fb.BaseFraction.Equal(nb.BaseFraction.Decimal) || fb.Basis.Equal(nb.Basis.Decimal) {
			return true
		}
	}
	return settlementChanged(filed.HealthReconciliation, fresh.HealthReconciliation)
}

// settlementChanged compares the rozliczenie roczne of an April DRA; a
// snapshot frozen before the annual base was stored is not compared
func settlementChanged(filed, fresh *HealthReconciliation) bool {
	if filed == nil || filed.AnnualBase == nil {
		return false
	}
	if fresh == nil {
		return true
	}
	return filed.Year != fresh.Year || !filed.Basis.Equal(fresh.Basis.Decimal) || !filed.Annual.Equal(fresh.Annual.Decimal) ||
		!filed.Declared.Equal(fresh.Declared.Decimal) || !filed.Difference.Equal(fresh.Difference.Decimal)
}

// keepFiledZUS is closed month c's ZUS block after an amend that corrects
// nothing in its DRA: the figures filed, with the payments recorded now
func keepFiledZUS(filed, fresh ZUSMonth) ZUSMonth {
	z := filed
	z.Paid = fresh.Paid
	z.Difference = ZUSPaid{
		Social:     NewMoney(z.Paid.Social.Sub(z.Expected.SocialTotal.Decimal)),
		LabourFund: NewMoney(z.Paid.LabourFund.Sub(z.Expected.LabourFund.Decimal)),
		Health:     NewMoney(z.Paid.Health.Sub(z.Expected.Health.Decimal)),
	}
	return z
}

// sameSocial compares the social contributions and Fundusz Pracy, not the
// health contribution
func sameSocial(a, b ZUSAmounts) bool {
	pairs := [][2]Money{{a.Pension, b.Pension}, {a.Disability, b.Disability}, {a.Sickness, b.Sickness},
		{a.Accident, b.Accident}, {a.SocialTotal, b.SocialTotal}, {a.LabourFund, b.LabourFund}}
	for _, p := range pairs {
		if !p[0].Equal(p[1].Decimal) {
			return false
		}
	}
	return true
}

// checkClosedZUS reports closed months whose expected ZUS DRA changed: a ZUS
// status record or a register change behind a filed DRA. It affects every
// month, so nothing closes until the input is reverted or the month amended.
func (l *Ledger) checkClosedZUS() {
	for _, c := range l.Closed {
		if !l.closedZUSChanged(c) {
			continue
		}
		fresh, _ := l.ExpectedZUS(c.Month)
		l.problem(KindClosedZUSChanged, i18n.M("ZUS %s", c.Month), "",
			i18n.M("closed with %s (social %s, Fundusz Pracy %s, health %s), the inputs now give %s (social %s, Fundusz Pracy %s, health %s); revert the change or file a DRA korekta and run: aga books period amend %s",
				c.ZUS.ZUSType, c.ZUS.Expected.SocialTotal.StringFixed(2), c.ZUS.Expected.LabourFund.StringFixed(2), c.ZUS.Expected.Health.StringFixed(2),
				fresh.ZUSType, fresh.Expected.SocialTotal.StringFixed(2), fresh.Expected.LabourFund.StringFixed(2), fresh.Expected.Health.StringFixed(2), c.Month))
	}
}

func withoutKind(list []Problem, kind string) []Problem {
	var out []Problem
	for _, p := range list {
		if p.Kind != kind {
			out = append(out, p)
		}
	}
	return out
}

// CheckNewZUSStatus reports why z cannot be added to the books: a record for
// its month exists, its month is closed, it is invalid on its own, or the
// transition into it or out of it to the next record is not allowed
func (l *Ledger) CheckNewZUSStatus(z ZUSStatus) error {
	if probs := z.Validate(); len(probs) > 0 {
		return i18n.NewError("%v", probs[0].msg)
	}
	for _, existing := range l.ZUSStatuses {
		if existing.From == z.From {
			return i18n.NewError("a ZUS status from %s is already recorded (edit %s and run books replay)", z.From, ZUSStatusPath(z.From))
		}
	}
	if n := len(l.Closed); n > 0 && !l.Closed[n-1].Month.Before(z.From) {
		return i18n.NewError("%s is closed: a ZUS status can start only after the last closed month %s", z.From, l.Closed[n-1].Month)
	}

	with := *l
	with.ZUSStatuses = sortedZUSStatuses(append(append([]ZUSStatus(nil), l.ZUSStatuses...), z))
	states := with.zusStates()
	i := stateIndex(states, z.From)
	// a record that continues a run cannot start after the run ended
	if msg := statusRunOut(states, i, z.From); !msg.IsZero() {
		return i18n.NewError("%v", msg)
	}
	if i > 0 {
		if err := CheckTransition(&states[i-1], states[i]); err != nil {
			return i18n.Wrap(err, "after %s from %s: %v", ZUSTypeName(states[i-1].Type), states[i-1].From, err)
		}
	}
	if i+1 < len(states) {
		if err := CheckTransition(&states[i], states[i+1]); err != nil {
			return i18n.Wrap(err, "the next status %s from %s could not follow: %v", ZUSTypeName(states[i+1].Type), states[i+1].From, err)
		}
	}
	// z can make the records show when a later preferential run began
	for j := i; j < len(states) && (j == i || states[j].Type == ZUSPreferential); j++ {
		switch {
		case !sinceRefused(states, j):
		case j == i:
			return errSinceRefused
		default:
			return i18n.Wrap(errSinceRefused, "the status %s from %s: %v", ZUSTypeName(states[j].Type), states[j].From, errSinceRefused)
		}
	}
	return nil
}

// ZUSOption says whether a ZUS type can be recorded from a month and, when
// not, why and from when it can
type ZUSOption struct {
	Type     string `json:"type"`
	Allowed  bool   `json:"allowed"`
	Reason   string `json:"reason,omitempty"`
	Earliest *Month `json:"earliest,omitempty"`
	// Note qualifies an allowed type, such as the type already in force,
	// which can only change the sickness insurance
	Note string `json:"note,omitempty"`

	// reason and note show Reason and Note translated
	reason error
	note   i18n.Msg
}

// ReasonText is the reason in the current language
func (o ZUSOption) ReasonText() string {
	if o.reason == nil {
		return o.Reason
	}
	return i18n.Localize(o.reason)
}

// NoteText is the note in the current language
func (o ZUSOption) NoteText() string {
	if o.note.IsZero() {
		return o.Note
	}
	return o.note.String()
}

// zusOptionHorizon is how far ZUSOptions looks ahead for the earliest month
const zusOptionHorizon = 24

// ZUSTypes lists the ZUS types in the order they are shown
var ZUSTypes = []string{ZUSFull, ZUSPreferential, ZUSSmallPlus, ZUSStartRelief}

// ZUSOptions tells, for each ZUS type, whether a record of it from month m
// would be accepted, using the same checks as books zus-status
func (l *Ledger) ZUSOptions(m Month) []ZUSOption {
	var out []ZUSOption
	for _, t := range ZUSTypes {
		opt := ZUSOption{Type: t}
		if err := l.zusTypeAllowed(t, m); err != nil {
			opt.Reason, opt.reason = err.Error(), err
			for next := m.Next(); monthsBetween(m, next) <= zusOptionHorizon; next = next.Next() {
				if l.zusTypeAllowed(t, next) == nil {
					opt.Earliest = &next
					break
				}
			}
		} else {
			opt.Allowed = true
			if cur, ok := l.ZUSStatusFor(m); ok && cur.Type == t {
				opt.note = sicknessChangeNote(cur.Sickness)
				if t == ZUSSmallPlus && cur.From.Year() < m.Year() {
					opt.note = i18n.M("the renewal for %d: Mały ZUS Plus is recorded year by year", m.Year())
				}
				opt.Note = opt.note.English()
			}
		}
		out = append(out, opt)
	}
	return out
}

// zusTypeAllowed reports why a record of type t from m would be refused, with
// either sickness setting (a same-type record must change it)
func (l *Ledger) zusTypeAllowed(t string, m Month) error {
	z := ZUSStatus{Schema: SchemaZUSStatus, From: m, Type: t}
	switch t {
	case ZUSStartRelief:
		start := m.FirstDay()
		z.BusinessStart = &start
	case ZUSSmallPlus:
		z.SmallPlus = &SmallPlusData{IncomeYear: m.Year() - 1}
		if err := l.smallPlusAllowed(m.Year() - 1); err != nil {
			return err
		}
	}
	err := l.CheckNewZUSStatus(z)
	if err != nil && t != ZUSStartRelief {
		z.SicknessInsurance = true
		if l.CheckNewZUSStatus(z) == nil {
			return nil
		}
	}
	return err
}

// smallPlusAllowed checks what aga knows about the income year of a Mały
// ZUS Plus record: a business started later, too few days, revenue above the
// limit. Unknown figures do not block.
func (l *Ledger) smallPlusAllowed(year int) error {
	for _, z := range l.ZUSStatuses {
		if z.BusinessStart != nil && z.BusinessStart.Time().Year() > year {
			return i18n.NewError("needs a year of business before: the business started %s", z.BusinessStart)
		}
	}
	if !l.incomeYearCovered(year) {
		return nil
	}
	days := l.businessDays(year)
	if days < smallPlusMinDays {
		return i18n.NewError("needs at least %d days of business in %d, the books show %d", smallPlusMinDays, year, days)
	}
	if limit := l.smallPlusLimitOf(year + 1); limit != nil {
		if msg := smallPlusOverLimit(year, l.smallPlusRevenue(year), days, limit.Decimal); !msg.IsZero() {
			return i18n.NewError("%v", msg)
		}
	}
	return nil
}

// smallPlusLimitOf is the revenue limit of a Mały ZUS Plus year: its params',
// or the one set by law while the year has none, as in January before its
// figures are out; nil when neither tells
func (l *Ledger) smallPlusLimitOf(year int) *Money {
	if params, ok := l.Params[year]; ok {
		return params.SmallPlusRevenueLimit
	}
	if law, ok := statutoryFor(year, statutory); ok {
		return &law.smallPlusLimit
	}
	return nil
}

// sicknessChangeNote explains what recording the type in force again does
func sicknessChangeNote(insured bool) i18n.Msg {
	if insured {
		return i18n.M("sickness change only: ends sickness insurance")
	}
	return i18n.M("sickness change only: adds sickness insurance")
}

// ZUSTypeName is a ZUS type as aga shows it: the Polish name of the scheme,
// the same in every language (see docs/i18n-glossary.md)
func ZUSTypeName(t string) string {
	switch t {
	case ZUSFull:
		return "pełny ZUS"
	case ZUSPreferential:
		return "preferencyjny ZUS"
	case ZUSStartRelief:
		return "ulga na start"
	case ZUSSmallPlus:
		return "Mały ZUS Plus"
	}
	return t
}

// VATTreatmentName is a VAT treatment as aga shows it
func VATTreatmentName(t string) string {
	switch t {
	case VATReverseCharge:
		return "odwrotne obciążenie"
	case VATDomestic:
		return "VAT krajowy"
	case VATExempt:
		return "zwolnienie z VAT, art. 113"
	}
	return t
}

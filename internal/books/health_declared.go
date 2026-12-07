package books

import (
	"fmt"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaHealthDeclared is the schema of a record of the health contributions
// declared for a year before the books
const SchemaHealthDeclared = "health-declared/v1"

// HealthDeclared is health-declared/v1: the health contributions the monthly
// DRAs declared for the whole of a year before the books, as the April DRA's
// rozliczenie roczne sums them (block XII pole 25: "suma miesięcznych
// należnych składek wynikająca ze złożonych dokumentów"); every month of the
// year is in it, the month aga computes before the books included
type HealthDeclared struct {
	Schema     string `json:"schema"`
	Year       int    `json:"year"`
	Amount     Money  `json:"amount"`
	RecordedOn Date   `json:"recorded_on"`
	Reason     string `json:"reason,omitempty"`
}

func (HealthDeclared) schemaName() string { return SchemaHealthDeclared }

// HealthDeclaredPath returns the path of year's declared health record
func HealthDeclaredPath(year int) string {
	return fmt.Sprintf("inputs/health-declared/%d.json", year)
}

// Validate checks the record on its own; whether the books settle its year
// is checked in replay
func (h HealthDeclared) Validate() []Problem {
	p := problems{subject: i18n.M("health contributions declared for %d", h.Year)}
	if h.Year < 2000 || h.RecordedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("year and recorded_on are required"))
	}
	if h.Amount.IsNegative() {
		p.add(KindInvalidInput, i18n.M("amount cannot be negative"))
	}
	return p.list
}

// settlesYear reports whether aga writes the April DRA of y + 1, which
// settles year y: an April of the books, or the month right before them with
// a ZUS status in force (a May start with --prev-month-zus)
func (l *Ledger) settlesYear(y int) bool {
	april := NewMonth(y+1, time.April)
	if !l.computesHealth(april) {
		return false
	}
	if pre, ok := l.PreStartMonth(); ok && april == pre {
		_, inForce := l.ZUSStatusFor(april)
		return inForce
	}
	return true
}

// needsYearDeclared reports whether the settlement of y, the year before the
// books start, needs the health contributions declared for it: aga settles y
// and y has months before the books
func (l *Ledger) needsYearDeclared(y int) bool {
	return l.Opening != nil && l.Opening.Start.Year() == y+1 && l.settlesYear(y) && l.healthYearMonths(y).Before > 0
}

// healthDeclaredCheck reports a declared health record the books cannot use:
// one for a year other than the year before the books, a year whose April
// DRA aga does not write, or a year before the business; and an amount that
// is exactly one month short of the year, the months the earlier bookkeeping
// filed without the month aga computes. The problem has the period of the
// April DRA it feeds.
func (l *Ledger) healthDeclaredCheck() {
	for y, h := range l.HealthDeclared {
		subject := i18n.M("health contributions declared for %d", y)
		period := NewMonth(y+1, time.April).String()
		if why, misplaced := l.HealthDeclaredMisplaced(y); misplaced {
			if l.Opening != nil {
				why = i18n.M("%s: remove this record", why)
			}
			l.problem(KindHealthDeclared, subject, period, why)
			continue
		}
		if why, short := l.HealthDeclaredShort(y, h.Amount.Decimal); short {
			l.problem(KindHealthDeclared, subject, period, why)
		}
	}
}

// HealthDeclaredMisplaced says why the books take no health-declared record
// for year y: they have no start, y is not the year before it, aga does not
// write the April DRA settling it, or the business started after it
func (l *Ledger) HealthDeclaredMisplaced(y int) (i18n.Msg, bool) {
	switch {
	case l.Opening == nil:
		return i18n.M("the books have no start (%s): the figure is for the year before it", OpeningFile), true
	case l.Opening.Start.Year() != y+1:
		return i18n.M("only the year before the books start takes it, %d", l.Opening.Start.Year()-1), true
	case !l.settlesYear(y):
		return i18n.M("the rozliczenie roczne of %d is in the April DRA of %d, which aga does not write", y, y+1), true
	}
	if start := l.startedAfter(NewDate(y, time.December, 31)); start != nil {
		return i18n.M("the business started on %s, after %d", *start, y), true
	}
	return i18n.Msg{}, false
}

// HealthDeclaredShort says why amount, declared for year y, is the health
// contributions of one month fewer than the year has; nothing without the
// year's parameters, which the settlement asks for
func (l *Ledger) HealthDeclaredShort(y int, amount decimal.Decimal) (i18n.Msg, bool) {
	params, ok := l.Params[y]
	if !ok {
		return i18n.Msg{}, false
	}
	n := l.healthYearMonths(y).Months()
	if !monthsShort(params, n, amount) {
		return i18n.Msg{}, false
	}
	return i18n.M("%s is the health contributions of %d months of %d, and the year has %d: give the whole year, the April DRA's block XII field 25 or the sum of all the year's DRAs",
		NewMoney(amount).StringFixed(2), n-1, y, n), true
}

// monthsShort reports whether amount is the health contributions of exactly
// months − 1 months of the year of p, in any mix of its brackets, and not of
// months: a year's total that leaves one month out
func monthsShort(p Params, months int, amount decimal.Decimal) bool {
	if months < 2 {
		return false
	}
	amounts := monthlyHealthAmounts(p)
	return sumOf(amounts, months-1, amount) && !sumOf(amounts, months, amount)
}

// monthlyHealthAmounts are a month's ryczałt health contribution in each
// bracket of the year of p
func monthlyHealthAmounts(p Params) []decimal.Decimal {
	out := make([]decimal.Decimal, 0, len(p.Health.Brackets))
	for _, b := range p.Health.Brackets {
		out = append(out, RoundGrosze(p.Health.Rate.Mul(HealthBase(p, b.BaseFraction))))
	}
	return out
}

// sumOf reports whether total is a sum of exactly n of amounts, each taken
// any number of times
func sumOf(amounts []decimal.Decimal, n int, total decimal.Decimal) bool {
	if len(amounts) == 0 {
		return false
	}
	var from func(i, left int, sum decimal.Decimal) bool
	from = func(i, left int, sum decimal.Decimal) bool {
		if i == len(amounts)-1 {
			return sum.Add(amounts[i].Mul(decimal.NewFromInt(int64(left)))).Equal(total)
		}
		for k := 0; k <= left; k++ {
			if from(i+1, left-k, sum.Add(amounts[i].Mul(decimal.NewFromInt(int64(k))))) {
				return true
			}
		}
		return false
	}
	return from(0, n, decimal.Zero)
}

package books

import (
	"fmt"
	"slices"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaZUSHoliday is the schema of a wakacje składkowe record
const SchemaZUSHoliday = "zus-holiday/v1"

// zusHolidayFirst is the first month wakacje składkowe can cover: RWS
// applications opened on 1 November 2024, for the month after
var zusHolidayFirst = NewMonth(2024, time.December)

// ZUSHoliday is zus-holiday/v1: the month of its year for wakacje składkowe,
// free of the business's own social contributions (art. 17a, 17b ustawy o
// systemie ubezpieczeń społecznych). It has three shapes:
//   - pending: AppliedOn without GrantedOn, an RWS filed and not yet answered;
//     the month stays ordinary until ZUS grants it
//   - granted: GrantedOn and Sickness record ZUS's decision on the RWS, the day
//     it was recorded as granted and whether it exempts chorobowe or leaves it
//     due; AppliedOn when the RWS was recorded first
//   - undated: neither date, a record older aga wrote before the decision (it
//     asked for the RWS after recording the month); it counts as a holiday but
//     needs the decision once before aga writes a DRA from it
type ZUSHoliday struct {
	Schema     string `json:"schema"`
	Month      Month  `json:"month"`
	RecordedOn Date   `json:"recorded_on"`
	AppliedOn  *Date  `json:"applied_on,omitempty"`
	GrantedOn  *Date  `json:"granted_on,omitempty"`
	Sickness   string `json:"sickness,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// what a ZUS decision says of chorobowe in the holiday month
const (
	HolidaySicknessExempt = "exempt"
	HolidaySicknessDue    = "due"
)

// Confirmed reports whether the record holds ZUS's decision
func (h ZUSHoliday) Confirmed() bool { return h.GrantedOn != nil }

// Pending reports whether the record is an RWS filed and not yet answered:
// no holiday until ZUS grants it
func (h ZUSHoliday) Pending() bool { return h.AppliedOn != nil && h.GrantedOn == nil }

func (ZUSHoliday) schemaName() string { return SchemaZUSHoliday }

// ZUSHolidayPath returns the path of year's wakacje składkowe record; one
// file per year keeps art. 17b's one month a year
func ZUSHolidayPath(year int) string { return fmt.Sprintf("inputs/zus-holiday/%d.json", year) }

// Validate checks the record on its own
func (h ZUSHoliday) Validate() []Problem {
	p := problems{subject: i18n.M("wakacje składkowe %s", h.Month)}
	if h.Month.IsZero() || h.RecordedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("month and recorded_on are required"))
		return p.list
	}
	if h.Month.Before(zusHolidayFirst) {
		p.add(KindInvalidInput, i18n.M("wakacje składkowe began with %s", zusHolidayFirst))
	}
	switch {
	case h.Sickness != "" && h.Sickness != HolidaySicknessExempt && h.Sickness != HolidaySicknessDue:
		p.add(KindInvalidInput, i18n.M("sickness must be exempt or due"))
	case (h.GrantedOn == nil) != (h.Sickness == ""):
		p.add(KindInvalidInput, i18n.M("granted_on and sickness go together: they record ZUS's decision"))
	case h.AppliedOn != nil && h.GrantedOn != nil && h.GrantedOn.Before(*h.AppliedOn):
		p.add(KindInvalidInput, i18n.M("granted_on %s is before applied_on %s", *h.GrantedOn, *h.AppliedOn))
	}
	return p.list
}

// ZUSHolidayConfirmed reports whether the year's holiday is in m and its
// record holds ZUS's decision, so a DRA can be written from it
func (l *Ledger) ZUSHolidayConfirmed(m Month) bool {
	h, ok := l.ZUSHolidays[m.Year()]
	return ok && h.Month == m && h.Confirmed()
}

// ZUSHolidaySicknessInferred reports whether the books alone make chorobowe
// exempt in holiday month m, whatever a decision says
func (l *Ledger) ZUSHolidaySicknessInferred(m Month) bool { return l.sicknessInsuredBefore(m) }

// ZUSHolidayMonth holds what wakacje składkowe took off a month's DRA: the
// social contributions the state budget finances (art. 16 ust. 4a) and the
// Fundusz Pracy that is waived (art. 32 ust. 2); health is never among them
type ZUSHolidayMonth struct {
	Exempt ZUSAmounts `json:"exempt"`
}

// stateAt returns the ZUS state in force in m; a month before the first state
// takes the first one, since the books cannot know what came before it
func stateAt(states []ZUSState, m Month) (ZUSState, bool) {
	if len(states) == 0 {
		return ZUSState{}, false
	}
	if i := stateIndex(states, m); i >= 0 {
		return states[i], true
	}
	return states[0], true
}

// holidayInsured reports whether the books show social insurance in the
// month the eligibility of a holiday in m rests on, which it returns: the RWS
// is filed in the month before the holiday, and the business must be insured
// in emerytalne, rentowe and wypadkowe for a day of the month before that.
// This also rules out a holiday under ulga na start, which pays no social
// contributions.
func (l *Ledger) holidayInsured(m Month) (Month, bool) {
	insured := addMonths(m, -2)
	states := l.zusStates()
	s, ok := stateAt(states, insured)
	if !ok || s.Type == ZUSStartRelief {
		return insured, false
	}
	// before the first status the business ran unless that status started it
	return insured, stateIndex(states, insured) >= 0 || s.BusinessStart == nil
}

// holidaySicknessExempt reports whether sickness insurance is exempt in
// holiday month m: as ZUS's decision says, else as the books show it
func (l *Ledger) holidaySicknessExempt(m Month) bool {
	if h, ok := l.ZUSHolidays[m.Year()]; ok && h.Month == m && h.Sickness != "" {
		return h.Sickness == HolidaySicknessExempt
	}
	return l.sicknessInsuredBefore(m)
}

// sicknessInsuredBefore reports whether sickness insurance was in force in
// the month the RWS for holiday month m is filed and the month before it
// (whole months, as aga has no sickness start inside one): what makes
// chorobowe exempt
func (l *Ledger) sicknessInsuredBefore(m Month) bool {
	states := l.zusStates()
	for _, x := range []Month{addMonths(m, -2), addMonths(m, -1)} {
		if s, ok := stateAt(states, x); !ok || !s.Sickness {
			return false
		}
	}
	return true
}

// holidayApplies reports whether wakacje składkowe take social contributions
// off month m: the year's record names m, is not a pending RWS, and the books
// show nothing against it
func (l *Ledger) holidayApplies(m Month) bool {
	h, ok := l.ZUSHolidays[m.Year()]
	if !ok || h.Month != m || h.Pending() {
		return false
	}
	_, insured := l.holidayInsured(m)
	return insured
}

// exemptHoliday moves what wakacje składkowe waive out of expected: pension,
// disability, accident, Fundusz Pracy and, when exempt, sickness. Sickness not
// exempt stays due; health is left as it is.
func exemptHoliday(expected ZUSAmounts, sicknessExempt bool) (*ZUSHolidayMonth, ZUSAmounts) {
	zero := NewMoney(decimal.Zero)
	exempt := ZUSAmounts{Pension: expected.Pension, Disability: expected.Disability, Sickness: zero,
		Accident: expected.Accident, LabourFund: expected.LabourFund, Health: zero}
	left := expected
	left.Pension, left.Disability, left.Accident, left.LabourFund = zero, zero, zero, zero
	if sicknessExempt {
		exempt.Sickness, left.Sickness = expected.Sickness, zero
	}
	exempt.SocialTotal = NewMoney(exempt.Pension.Add(exempt.Disability.Decimal).Add(exempt.Sickness.Decimal).Add(exempt.Accident.Decimal))
	left.SocialTotal = left.Sickness
	return &ZUSHolidayMonth{Exempt: exempt}, left
}

// checkZUSHolidays reports records for months the books show are not eligible;
// the problem blocks closing that month, whose DRA stays in full. A pending
// RWS is left to PendingHolidayDoubts: its month is ordinary anyway.
func (l *Ledger) checkZUSHolidays() {
	for _, y := range l.holidayYears() {
		h := l.ZUSHolidays[y]
		if h.Pending() {
			continue
		}
		if insured, ok := l.holidayInsured(h.Month); !ok {
			l.problem(KindZUSHolidayNotAllowed, i18n.M("wakacje składkowe %d", y), h.Month.String(),
				i18n.M("wakacje składkowe in %s need social insurance in %s, the month before the RWS is filed; cancel the record: aga books zus-holiday %s --cancel --reason ...",
					h.Month, insured, h.Month))
		}
	}
}

// holidayYears returns the years with a wakacje składkowe record, sorted
func (l *Ledger) holidayYears() []int {
	years := make([]int, 0, len(l.ZUSHolidays))
	for y := range l.ZUSHolidays {
		years = append(years, y)
	}
	slices.Sort(years)
	return years
}

// HolidayDoubt is a pending RWS whose month the books no longer show as
// eligible: Insured is the month social insurance was missing
type HolidayDoubt struct {
	Month   Month
	Insured Month
}

// PendingHolidayDoubts returns the pending RWS whose month the books rule out.
// They are advice, not problems: the month's DRA is ordinary until ZUS grants
// it, and ZUS's decision settles it.
func (l *Ledger) PendingHolidayDoubts() []HolidayDoubt {
	var out []HolidayDoubt
	for _, y := range l.holidayYears() {
		h := l.ZUSHolidays[y]
		if !h.Pending() {
			continue
		}
		if insured, ok := l.holidayInsured(h.Month); !ok {
			out = append(out, HolidayDoubt{Month: h.Month, Insured: insured})
		}
	}
	return out
}

// CheckNewZUSHoliday reports why h cannot be recorded: it is invalid on its
// own, aga computes no DRA for its month, the books show it is not eligible,
// or the year holds a record for another month, pending or granted, which is
// cancelled first (one RWS is followed at a time)
func (l *Ledger) CheckNewZUSHoliday(h ZUSHoliday) error {
	if probs := h.Validate(); len(probs) > 0 {
		return i18n.NewError("%v", probs[0].msg)
	}
	if !l.computesDRA(h.Month) {
		return i18n.NewError("%s is outside the books: aga computes no DRA for it", h.Month)
	}
	if insured, ok := l.holidayInsured(h.Month); !ok {
		return i18n.NewError("wakacje składkowe in %s need social insurance in %s, the month before the RWS is filed", h.Month, insured)
	}
	if old, ok := l.ZUSHolidays[h.Month.Year()]; ok && old.Month != h.Month {
		if old.Pending() {
			return i18n.NewError("an RWS for %s is recorded as pending; cancel that record first: aga books zus-holiday %s --cancel --reason ...",
				old.Month, old.Month)
		}
		return i18n.NewError("wakacje składkowe of %d are recorded for %s; cancel that record first: aga books zus-holiday %s --cancel --reason ...",
			h.Month.Year(), old.Month, old.Month)
	}
	return nil
}

// ZUSHolidayUnseen returns the months a holiday in m rests on (the two before
// it) that come before the first ZUS status, and the month that status starts
// in: aga counts them as insured, with that status's sickness insurance
func (l *Ledger) ZUSHolidayUnseen(m Month) ([]Month, Month) {
	states := l.zusStates()
	if len(states) == 0 {
		return nil, Month{}
	}
	var unseen []Month
	for _, x := range []Month{addMonths(m, -2), addMonths(m, -1)} {
		if stateIndex(states, x) < 0 {
			unseen = append(unseen, x)
		}
	}
	return unseen, states[0].From
}

// computesDRA reports whether aga computes a DRA for m: a ZUS status is in
// force, and m is not before the month before the books start
func (l *Ledger) computesDRA(m Month) bool {
	if _, ok := l.ZUSStatusFor(m); !ok {
		return false
	}
	pre, ok := l.PreStartMonth()
	return !ok || !m.Before(pre)
}

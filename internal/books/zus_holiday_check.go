package books

import "github.com/agnieszka-app/aga/internal/i18n"

// where the RWS for a month stands on a day: it is filed in eZUS during the
// month before the holiday, and ZUS considers no other month
const (
	WindowNotYet = "not-yet"
	WindowOpen   = "open"
	WindowPassed = "passed"
)

// the verdicts of a holiday check
const (
	// VerdictCanApply: the books allow it; the user's own checks remain
	VerdictCanApply = "can-apply"
	// VerdictToConfirm: the books cannot settle it: months before the first
	// status, another month's RWS still pending, or a record made before
	// ZUS's decision
	VerdictToConfirm = "to-confirm"
	// VerdictRuledOut: the books rule it out, or the year's holiday is granted
	// for another month
	VerdictRuledOut = "ruled-out"
	// VerdictPassed: the month the RWS goes in has ended without one recorded
	VerdictPassed = "passed"
	// VerdictPending: the RWS is recorded and ZUS has not answered
	VerdictPending = "pending"
	// VerdictGranted: ZUS's grant is recorded
	VerdictGranted = "granted"
)

// HolidayCheck is what the books say about wakacje składkowe in Month on a
// day, before or after the RWS: a report, never a problem
type HolidayCheck struct {
	Month Month
	// Opens and Closes bound the month the RWS goes in; Window is where today
	// stands in it
	Opens, Closes Date
	Window        string
	// Record is the year's record when it names Month; Other the year's
	// record for another month
	Record, Other *ZUSHoliday
	// Outside: aga computes no DRA for Month (no ZUS status, or before the
	// month before the books)
	Outside bool
	// Insured is the month social insurance must be in force; InsuredOK
	// whether the books show it, and if not, Relief (ulga na start, which
	// pays no social contributions) or no ZUS status covering it
	Insured   Month
	InsuredOK bool
	Relief    bool
	// Unseen are the months the holiday rests on that come before the first
	// ZUS status, FirstStatus the month that status starts in
	Unseen      []Month
	FirstStatus Month
	// SicknessExempt: chorobowe exempt, as ZUS's decision or the books say;
	// SicknessDue the chorobowe that stays due when it is not
	SicknessExempt bool
	SicknessDue    Money
	// Exempt is what the holiday takes off the month (social and Fundusz
	// Pracy): the grant's for a granted month, else an estimate; nil with
	// EstimateGap or ParamsYear saying why
	Exempt      *ZUSAmounts
	EstimateGap i18n.Msg
	// ParamsYear is the year whose ZUS figures the estimate lacks, with the
	// lines and commands that add them, as aga next words them
	ParamsYear     int
	ParamsWhy      []string
	ParamsCommands []string
	// Granted are the holidays the books record in the three years before
	// Month's: each comes with ZUS's de minimis certificate
	Granted []ZUSHoliday
	Verdict string
}

// HolidayCheck reports on wakacje składkowe in m as of today
func (l *Ledger) HolidayCheck(m Month, today Date) HolidayCheck {
	c := HolidayCheck{Month: m, Opens: m.Prev().FirstDay(), Closes: m.Prev().LastDay()}
	switch {
	case today.Before(c.Opens):
		c.Window = WindowNotYet
	case today.After(c.Closes):
		c.Window = WindowPassed
	default:
		c.Window = WindowOpen
	}
	if h, ok := l.ZUSHolidays[m.Year()]; ok {
		if h.Month == m {
			c.Record = &h
		} else {
			c.Other = &h
		}
	}
	c.Outside = !l.computesDRA(m)
	c.Insured, c.InsuredOK = l.holidayInsured(m)
	if !c.InsuredOK {
		s, ok := stateAt(l.zusStates(), c.Insured)
		c.Relief = ok && s.Type == ZUSStartRelief
	}
	c.Unseen, c.FirstStatus = l.ZUSHolidayUnseen(m)
	c.SicknessExempt = l.holidaySicknessExempt(m)
	l.holidayEstimate(&c)
	for y := m.Year() - 3; y < m.Year(); y++ {
		if h, ok := l.ZUSHolidays[y]; ok && !h.Pending() {
			c.Granted = append(c.Granted, h)
		}
	}
	c.Verdict = c.verdict()
	return c
}

// holidayEstimate fills what the holiday takes off c.Month, or why aga cannot
// say: the month's status, the year's figures and a Mały ZUS Plus base are
// needed, the health contribution never is
func (l *Ledger) holidayEstimate(c *HolidayCheck) {
	m := c.Month
	state, ok := l.ZUSStatusFor(m)
	if !ok {
		c.EstimateGap = i18n.M("no ZUS status in force in %s", m)
		return
	}
	if _, ok := l.Params[m.Year()]; !ok {
		c.ParamsYear = m.Year()
		c.ParamsWhy, c.ParamsCommands = paramsCommand(m.Year(), nil, false)
		return
	}
	z, _ := l.ExpectedZUS(m)
	switch {
	case z.Holiday != nil:
		exempt := z.Holiday.Exempt
		c.Exempt, c.SicknessDue = &exempt, z.Expected.Sickness
	case state.Type == ZUSSmallPlus && z.SmallPlus == nil:
		c.EstimateGap = i18n.M("the estimate needs the Mały ZUS Plus base of the status from %s, which the books cannot compute yet (aga next says what it lacks)", state.From)
	default:
		h, left := exemptHoliday(z.Expected, c.SicknessExempt)
		c.Exempt, c.SicknessDue = &h.Exempt, left.Sickness
	}
}

func (c HolidayCheck) verdict() string {
	switch {
	case c.Record != nil && c.Record.Pending():
		return VerdictPending
	case c.Record != nil && c.Record.Confirmed():
		return VerdictGranted
	case c.Record != nil:
		return VerdictToConfirm // made before ZUS's decision
	case c.Outside || !c.InsuredOK || (c.Other != nil && !c.Other.Pending()):
		return VerdictRuledOut
	case c.Window == WindowPassed:
		return VerdictPassed
	case c.Other != nil || len(c.Unseen) > 0:
		return VerdictToConfirm
	}
	return VerdictCanApply
}

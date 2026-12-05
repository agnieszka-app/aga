package cmd

import (
	"fmt"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// writeHolidayCheck paints a holiday check: the window, the record, what the
// books show, the estimate, the checks only the user can make with where to
// find them, the next command when one fits, and the verdict. named is false
// for the month --check picked itself.
func writeHolidayCheck(s ioStreams, c books.HolidayCheck, named bool) {
	m := c.Month
	if named {
		i18n.Fprintf(s.out, "wakacje składkowe %s\n", m)
	} else {
		i18n.Fprintf(s.out, "wakacje składkowe %s, the month you can apply for now\n", m)
	}
	switch c.Window {
	case books.WindowOpen:
		i18n.Fprintf(s.out, "RWS for %s: in eZUS, %s–%s: open now\n", m, c.Opens, c.Closes)
	case books.WindowNotYet:
		i18n.Fprintf(s.out, "RWS for %s: in eZUS, %s–%s: opens on %s\n", m, c.Opens, c.Closes, c.Opens)
	default:
		i18n.Fprintf(s.out, "RWS for %s: in eZUS, %s–%s: passed; a new RWS is too late, one filed then can be recorded with its date\n", m, c.Opens, c.Closes)
	}
	writeHolidayRecord(s, c)

	i18n.Fprintf(s.out, "\nWhat the books show:\n")
	switch {
	case c.Outside:
		i18n.Fprintf(s.out, "  ✗ %s is outside the books: aga computes no DRA for it\n", m)
	case c.InsuredOK:
		i18n.Fprintf(s.out, "  ✓ social insurance in %s, the month before the RWS goes in\n", c.Insured)
	case c.Relief:
		i18n.Fprintf(s.out, "  ✗ %s is under ulga na start, which pays no social contributions: wakacje składkowe need social insurance in it\n", c.Insured)
	default:
		i18n.Fprintf(s.out, "  ✗ no social insurance in %s: no ZUS status in the books covers it\n", c.Insured)
	}
	if c.InsuredOK && !c.Outside {
		for _, u := range c.Unseen {
			i18n.Fprintf(s.out, "  ! aga cannot see %s, before the first ZUS status: it counts it as insured, with the sickness insurance of the status from %s\n", u, c.FirstStatus)
		}
	}
	if c.Verdict != books.VerdictRuledOut {
		writeHolidayEstimate(s, c)
	}
	writeHolidayUserChecks(s, c)

	fits := c.Record == nil && c.Other == nil && c.Verdict != books.VerdictRuledOut
	switch {
	case fits && c.Window == books.WindowOpen:
		i18n.Fprintf(s.out, "\nOnce you have filed the RWS in eZUS: aga books zus-holiday %s --applied YYYY-MM-DD\n", m)
	case fits && c.Window == books.WindowPassed:
		i18n.Fprintf(s.out, "\nIf you filed the RWS during %s: aga books zus-holiday %s --applied YYYY-MM-DD\n", c.Opens.Month(), m)
	}

	fmt.Fprintln(s.out)
	switch c.Verdict {
	case books.VerdictCanApply:
		i18n.Fprintf(s.out, "Verdict: you can apply, as far as the books show; the checks above are yours\n")
	case books.VerdictToConfirm:
		i18n.Fprintf(s.out, "Verdict: to confirm, as the lines above say\n")
	case books.VerdictRuledOut:
		i18n.Fprintf(s.out, "Verdict: ruled out by the books\n")
	case books.VerdictPassed:
		i18n.Fprintf(s.out, "Verdict: the month for the RWS has passed\n")
	case books.VerdictPending:
		i18n.Fprintf(s.out, "Verdict: pending, until ZUS answers in eZUS\n")
	case books.VerdictGranted:
		i18n.Fprintf(s.out, "Verdict: granted\n")
	}
}

// writeHolidayRecord says what the year's record holds and its next action
func writeHolidayRecord(s ioStreams, c books.HolidayCheck) {
	m := c.Month
	switch r := c.Record; {
	case r != nil && r.Pending():
		i18n.Fprintf(s.out, "the RWS for %s is pending since %s; once ZUS has answered: aga books zus-holiday %s --sickness exempt or --sickness due when granted, --cancel --reason ... when refused\n",
			m, *r.AppliedOn, m)
	case r != nil && r.Confirmed() && r.Sickness == books.HolidaySicknessExempt:
		i18n.Fprintf(s.out, "granted on %s, chorobowe exempt\n", *r.GrantedOn)
	case r != nil && r.Confirmed():
		i18n.Fprintf(s.out, "granted on %s, chorobowe due\n", *r.GrantedOn)
	case r != nil:
		i18n.Fprintf(s.out, "%s\n", i18n.Sprintf("wakacje składkowe %s were recorded before ZUS's decision; once ZUS has granted them, confirm them with the decision on chorobowe: aga books zus-holiday %s --sickness exempt or --sickness due", m, m))
	}
	switch o := c.Other; {
	case o != nil && o.Pending():
		i18n.Fprintf(s.out, "an RWS for %s is pending since %s: one month a year, so %s depends on ZUS's answer to it\n", o.Month, *o.AppliedOn, m)
	case o != nil:
		i18n.Fprintf(s.out, "wakacje składkowe of %d are recorded for %s: one month a year\n", m.Year(), o.Month)
	}
}

// writeHolidayEstimate shows what the holiday takes off the month, or why aga
// cannot say yet
func writeHolidayEstimate(s ioStreams, c books.HolidayCheck) {
	m := c.Month
	switch {
	case c.ParamsYear != 0:
		i18n.Fprintf(s.out, "\nZUS's figures for %d are not in aga yet: the estimate shows once they are\n", c.ParamsYear)
		for _, w := range c.ParamsWhy {
			fmt.Fprintf(s.out, "  %s\n", w)
		}
		for _, cmd := range c.ParamsCommands {
			fmt.Fprintf(s.out, "  %s\n", cmd)
		}
		return
	case c.Exempt == nil:
		fmt.Fprintf(s.out, "\n%s\n", c.EstimateGap)
		return
	}
	e := c.Exempt
	if c.Record != nil && c.Record.Confirmed() {
		i18n.Fprintf(s.out, "\nWhat the holiday takes off %s (the state budget pays the social contributions):\n", m)
	} else {
		i18n.Fprintf(s.out, "\nEstimate of what the holiday takes off %s (the state budget pays the social contributions):\n", m)
	}
	i18n.Fprintf(s.out, "  emerytalne %s, rentowe %s, wypadkowe %s\n", e.Pension.StringFixed(2), e.Disability.StringFixed(2), e.Accident.StringFixed(2))
	switch {
	case e.Sickness.IsPositive():
		i18n.Fprintf(s.out, "  chorobowe %s, exempt\n", e.Sickness.StringFixed(2))
	case c.SicknessDue.IsPositive():
		i18n.Fprintf(s.out, "  chorobowe %s stays due: its exemption needs sickness insurance in %s and %s\n", c.SicknessDue.StringFixed(2), c.Insured, m.Prev())
	}
	if e.LabourFund.IsPositive() {
		i18n.Fprintf(s.out, "  Fundusz Pracy %s, waived: money you keep\n", e.LabourFund.StringFixed(2))
	}
	i18n.Fprintf(s.out, "  %s in all; the health contribution stays due\n", e.SocialTotal.Add(e.LabourFund.Decimal).StringFixed(2))
}

// writeHolidayUserChecks lists the conditions aga cannot see, each with where
// to find it
func writeHolidayUserChecks(s ioStreams, c books.HolidayCheck) {
	filing := c.Opens.Time().Year()
	i18n.Fprintf(s.out, "\nOnly you can check (the RWS asks you to declare them):\n")
	i18n.Fprintf(s.out, "  - at most 10 people registered for insurance in %s, you included (eZUS: the insured persons of your payer account)\n", c.Insured)
	i18n.Fprintf(s.out, "  - revenue of at most 2 mln EUR in %d or in %d, or none in both, at NBP's euro rate of the last working day of %d (your revenue registers of those years)\n",
		filing-2, filing-1, filing-1)
	i18n.Fprintf(s.out, "  - in %d and %d up to the RWS, no business for a former employer whose work you did as their employee in the year you started or the year before\n",
		filing-1, filing)
	i18n.Fprintf(s.out, "  - de minimis aid of the last three years leaves room for this month's social contributions: count it from the certificates (zaświadczenia) the granting bodies gave you, not from a SUDOP printout\n")
	if len(c.Granted) > 0 {
		var months []string
		for _, h := range c.Granted {
			months = append(months, h.Month.String())
		}
		i18n.Fprintf(s.out, "    wakacje składkowe in the books, each with ZUS's certificate: %s\n", strings.Join(months, ", "))
	}
	i18n.Fprintf(s.out, "  - the main PKD and any linked enterprises go on the form (CEIDG shows your PKD): PKD 2025 codes, PKD 2007 only on an RWS filed by 31 December 2026\n")
	i18n.Fprintf(s.out, "  - the size of your enterprise is your choice on the form\n")
}

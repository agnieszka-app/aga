package books

import "github.com/agnieszka-app/aga/internal/i18n"

// a closed month's PPE holds the ZUS deducted in it and the deductions
// carried into it; ZUS recorded late, changed or taken out, and an earlier
// month amended, move those figures after the PPE was filed: a korekta of
// that PPE, recorded with period amend, is what puts them right

// closedPPEDeductionsChanged reports whether the ZUS paid in closed month c
// now gives other deductions than its PPE was filed with, and the PPE the
// month has now
func (l *Ledger) closedPPEDeductionsChanged(c Closed) (PITMonth, bool) {
	if c.PIT == nil {
		return PITMonth{}, false
	}
	fresh := l.PIT(c.Month)
	if !fresh.SocialPaid.Equal(c.PIT.SocialPaid.Decimal) {
		return fresh, true
	}
	// a snapshot closed before the whole health was stored has its half
	if c.PIT.HealthPaid == nil {
		return fresh, !fresh.HealthPaidHalf.Equal(c.PIT.HealthPaidHalf.Decimal)
	}
	return fresh, !fresh.HealthPaid.Equal(c.PIT.HealthPaid.Decimal)
}

// checkClosedPPE reports closed months whose ZUS deductions differ from the
// PPE filed. It affects every month, so nothing closes until the change is
// taken back or the month amended.
func (l *Ledger) checkClosedPPE() {
	for _, c := range l.Closed {
		fresh, changed := l.closedPPEDeductionsChanged(c)
		if !changed {
			continue
		}
		filed := *c.PIT
		var msg i18n.Msg
		if filed.HealthPaid == nil {
			msg = i18n.M("ZUS paid in %s changed since it was closed: social %s -> %s PLN, half of health %s -> %s PLN; the PPE's base %s -> %s, tax %s -> %s, carry %s -> %s: take the change back (a payment recorded by mistake: aga books unpay --zus), or file the korekta of PPE for %s and record it (aga books period amend %s --reason …)",
				c.Month, filed.SocialPaid.StringFixed(2), fresh.SocialPaid.StringFixed(2), filed.HealthPaidHalf.StringFixed(2), fresh.HealthPaidHalf.StringFixed(2),
				filed.Base.StringFixed(0), fresh.Base.StringFixed(0), filed.Tax.StringFixed(0), fresh.Tax.StringFixed(0), filed.CarryOut.StringFixed(2), fresh.CarryOut.StringFixed(2), c.Month, c.Month)
		} else {
			msg = i18n.M("ZUS paid in %s changed since it was closed: social %s -> %s PLN, health %s -> %s PLN; the PPE's base %s -> %s, tax %s -> %s, carry %s -> %s: take the change back (a payment recorded by mistake: aga books unpay --zus), or file the korekta of PPE for %s and record it (aga books period amend %s --reason …)",
				c.Month, filed.SocialPaid.StringFixed(2), fresh.SocialPaid.StringFixed(2), filed.HealthPaid.StringFixed(2), fresh.HealthPaid.StringFixed(2),
				filed.Base.StringFixed(0), fresh.Base.StringFixed(0), filed.Tax.StringFixed(0), fresh.Tax.StringFixed(0), filed.CarryOut.StringFixed(2), fresh.CarryOut.StringFixed(2), c.Month, c.Month)
		}
		l.korektaProblem(KindClosedPPEDeductions, i18n.M("PPE %s", c.Month), c.Month, msg)
	}
	for _, c := range l.Closed {
		fresh, changed := l.closedPPECarryChanged(c)
		if !changed {
			continue
		}
		filed := c.PIT.CarryIn.StringFixed(2)
		var msg i18n.Msg
		if l.Opening != nil && c.Month == l.Opening.Start {
			msg = i18n.M("the deductions carried into the books (opening.pit_carry) changed since %s was closed: %s -> %s PLN: file the korekta of PPE for %s and record it (aga books period amend %s --reason …)",
				c.Month, filed, fresh.StringFixed(2), c.Month, c.Month)
		} else {
			msg = i18n.M("the deductions carried into %s changed since it was closed: %s -> %s PLN: file the korekta of PPE for %s and record it (aga books period amend %s --reason …)",
				c.Month, filed, fresh.StringFixed(2), c.Month, c.Month)
		}
		l.korektaProblem(KindClosedPPECarry, i18n.M("PPE %s", c.Month), c.Month, msg)
	}
}

// closedPPECarryChanged reports whether the deductions carried into closed
// month c now differ from its PPE's: the month before was amended with
// another carry, or the opening's pit_carry changed. PIT gives the carry
// by its rules: none into January, the opening's into the books' first
// month, the filed carry of the month before otherwise.
func (l *Ledger) closedPPECarryChanged(c Closed) (Money, bool) {
	if c.PIT == nil {
		return Money{}, false
	}
	fresh := l.PIT(c.Month).CarryIn
	return fresh, !fresh.Equal(c.PIT.CarryIn.Decimal)
}

// unresolvedPPEBefore is the earliest closed month of m's year before m whose
// PPE still waits for its amend: a change of its ZUS deductions or of the
// carry into it, or an invoice difference in it not yet amended, decided
// (target original) or not. The deductions carry from month to month, so
// m's amend waits for it.
func (l *Ledger) unresolvedPPEBefore(m Month) (Month, bool) {
	var first Month
	earlier := func(e Month) bool {
		return e.Before(m) && e.Year() == m.Year() && (first.IsZero() || e.Before(first))
	}
	for _, c := range l.Closed {
		if !earlier(c.Month) {
			continue
		}
		_, deductions := l.closedPPEDeductionsChanged(c)
		_, carry := l.closedPPECarryChanged(c)
		if deductions || carry {
			first = c.Month
		}
	}
	for _, d := range l.diffs {
		if earlier(d.Period) && !d.npVATOnly && (d.Decision == nil || d.Decision.Target == CorrectOriginal) {
			first = d.Period
		}
	}
	return first, !first.IsZero()
}

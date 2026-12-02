package books

import (
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// vat9MDifference is a closed month, exempt all month as closed and now,
// whose VAT-9M as its snapshot stored it (none, or at zero after a korekta to
// zero) no longer matches the inputs: a late import, one removed or re-dated.
// VAT-9M carries nothing to the next month, so the month is amended alone.
type vat9MDifference struct {
	Period       Month
	Filed, Fresh VAT9MFigures
	// FiledAny says the snapshot has a VAT-9M, so its next file is a korekta
	FiledAny bool
}

// sideDifference is a closed month on the other side of the exemption now:
// closed exempt all month and now with a day of Polish VAT (ToActive), whose
// first JPK_V7M is due, or closed with a JPK_V7M and now exempt all month
type sideDifference struct {
	Period   Month
	ToActive bool
	// VAT9M says the snapshot has a VAT-9M, which then needs its korekta to
	// zero
	VAT9M bool
}

// vat9MIncomplete reports an import taxed in month m still without its rate
func (l *Ledger) vat9MIncomplete(m Month) bool {
	for _, p := range l.Purchases {
		for _, pt := range p.Portions {
			if pt.Period == m && pt.VAT == nil {
				return true
			}
		}
	}
	return false
}

// findVAT9MDifferences compares each closed month exempt all month, as
// closed and now, with its VAT-9M from the inputs, and reports each change
// as closed_vat_changed; a month that changed sides is findSideDifferences'
func (l *Ledger) findVAT9MDifferences() []vat9MDifference {
	var diffs []vat9MDifference
	for _, c := range l.Closed {
		// a missing rate is already a problem; comparing would invent a change
		if !c.Exempt || !l.AllExempt(c.Month) || l.vat9MIncomplete(c.Month) {
			continue
		}
		var fresh *VAT9MMonth
		if v, ok := l.VAT9M(c.Month); ok {
			fresh = &v
		}
		d := vat9MDifference{Period: c.Month, Filed: VAT9MFiguresOf(c.VAT9M), Fresh: VAT9MFiguresOf(fresh), FiledAny: c.VAT9M != nil}
		if d.Filed.Equal(d.Fresh) {
			continue
		}
		diffs = append(diffs, d)
		m, f, n := c.Month, d.Filed, d.Fresh
		subject := i18n.M("VAT-9M of %s", m)
		switch {
		case m.Before(VAT9MStart):
			l.korektaProblem(KindClosedVATChanged, subject, m,
				i18n.M("closed with VAT-9M P_18 %s PLN, the inputs now give P_10 %s, P_11 %s, P_12 %s, P_13 %s and P_18 %s PLN; file its VAT-9M(10) korekta by hand, which aga does not write, and run: aga books period amend %s",
					f.P18.StringFixed(0), n.P10.StringFixed(0), n.P11.StringFixed(0), n.P12.StringFixed(0), n.P13.StringFixed(0), n.P18.StringFixed(0), m))
		case d.FiledAny:
			l.korektaProblem(KindClosedVATChanged, subject, m,
				i18n.M("closed with VAT-9M P_10 %s, P_11 %s, P_12 %s, P_13 %s and P_18 %s PLN, the inputs now give P_10 %s, P_11 %s, P_12 %s, P_13 %s and P_18 %s PLN; revert the change, or file its korekta (aga books vat-9m %s) and run: aga books period amend %s",
					f.P10.StringFixed(0), f.P11.StringFixed(0), f.P12.StringFixed(0), f.P13.StringFixed(0), f.P18.StringFixed(0),
					n.P10.StringFixed(0), n.P11.StringFixed(0), n.P12.StringFixed(0), n.P13.StringFixed(0), n.P18.StringFixed(0), m, m))
		default:
			l.korektaProblem(KindClosedVATChanged, subject, m,
				i18n.M("closed with no import of services, the inputs now give a VAT-9M of P_10 %s, P_11 %s, P_12 %s, P_13 %s and P_18 %s PLN; revert the change, or file it (aga books vat-9m %s) and run: aga books period amend %s",
					n.P10.StringFixed(0), n.P11.StringFixed(0), n.P12.StringFixed(0), n.P13.StringFixed(0), n.P18.StringFixed(0), m, m))
		}
	}
	return diffs
}

// findSideDifferences compares each closed month's side of the exemption,
// its snapshot's vat.exempt, with the VAT status now, never its figures, so
// that a month closed exempt with nothing in it that now owes a JPK_V7M of
// nothing is seen. Exempt to active is a korekta aga files: the month's first
// JPK_V7M and, when the snapshot has a VAT-9M, its korekta to zero. Active
// to exempt is vat_status_side, filed by hand (Not in phase 1).
func (l *Ledger) findSideDifferences() []sideDifference {
	var diffs []sideDifference
	for _, c := range l.Closed {
		exempt := l.AllExempt(c.Month)
		if c.Exempt == exempt {
			continue
		}
		m := c.Month
		d := sideDifference{Period: m, ToActive: c.Exempt, VAT9M: c.VAT9M != nil}
		diffs = append(diffs, d)
		structure := l.JPKStructure(m)
		form, command := JPKForm(structure), JPKCommand(structure)
		subject := i18n.M("VAT status of %s", m)
		switch {
		case d.ToActive && d.VAT9M:
			l.korektaProblem(KindClosedVATChanged, subject, m,
				i18n.M("closed exempt from VAT (art. 113) all month, the VAT status now gives it days with Polish VAT: file its first %s (aga books %s %s) and the korekta to zero of its VAT-9M (aga books vat-9m %s), and run: aga books period amend %s",
					form, command, m, m, m))
		case d.ToActive:
			l.korektaProblem(KindClosedVATChanged, subject, m,
				i18n.M("closed exempt from VAT (art. 113) all month, the VAT status now gives it days with Polish VAT: file its first %s (aga books %s %s), with no rows if it has none, and run: aga books period amend %s",
					form, command, m, m))
		default:
			msg := i18n.M("closed with a %s, the VAT status now makes it exempt from VAT (art. 113) all month, which aga does not correct (Not in phase 1): file by hand the korekta of its %s to zero, then run: aga books period amend %s; if the VAT status is wrong, correct its records instead (aga books vat-status)",
				form, form, m)
			if v, ok := l.VAT9M(m); ok {
				msg = i18n.M("closed with a %s, the VAT status now makes it exempt from VAT (art. 113) all month, which aga does not correct (Not in phase 1): file by hand the korekta of its %s to zero and its first VAT-9M (P_18 %s PLN), then run: aga books period amend %s; if the VAT status is wrong, correct its records instead (aga books vat-status)",
					form, form, v.P18.StringFixed(0), m)
			}
			l.korektaProblem(KindVATStatusSide, subject, m, msg)
		}
	}
	return diffs
}

// DocumentVAT9M marks a korekta of a month's VAT-9M; DocumentVATSide one of
// a month that changed sides of the exemption
const (
	DocumentVAT9M   = "vat_9m"
	DocumentVATSide = "vat_status"
)

// vat9MKorekta is the VAT-9M korekta an amend of closed month m records:
// its VAT to pay (P_18) as filed and now
func (l *Ledger) vat9MKorekta(m Month, reason string) (Korekta, bool) {
	for _, d := range l.vat9MDiffs {
		if d.Period == m {
			return Korekta{
				Period: m, Invoice: "VAT-9M " + m.String(), Document: DocumentVAT9M, Target: CorrectOriginal,
				Declarations: []string{DeclVAT9M},
				OldPLN:       NewMoney(d.Filed.P18.Decimal), NewPLN: NewMoney(d.Fresh.P18.Decimal), Reason: reason,
			}, true
		}
	}
	return Korekta{}, false
}

// sideKorekta is what an amend of closed month m records when it changed
// sides of the exemption: its first JPK_V7M, or the korekta to zero filed by
// hand, and the VAT-9M's korekta to zero; old_pln and new_pln are the VAT to
// pay of the JPK_V7M (P_51) before and after, v the amended month's
func (l *Ledger) sideKorekta(m Month, v VATMonth, reason string) (Korekta, bool) {
	for _, d := range l.sideDiffs {
		if d.Period != m {
			continue
		}
		decls := []string{DeclJPK}
		if d.VAT9M || !d.ToActive {
			decls = append(decls, DeclVAT9M)
		}
		k := Korekta{Period: m, Invoice: "VAT status " + m.String(), Document: DocumentVATSide, Target: CorrectOriginal,
			Declarations: decls, OldPLN: NewMoney(decimal.Zero), NewPLN: NewMoney(v.VATDue.Decimal), Reason: reason}
		if !d.ToActive {
			for _, c := range l.Closed {
				if c.Month == m {
					k.OldPLN = NewMoney(c.VATDue.Decimal)
				}
			}
			k.NewPLN = NewMoney(decimal.Zero)
			if _, ok := l.VAT9M(m); !ok {
				k.Declarations = []string{DeclJPK}
			}
		}
		return k, true
	}
	return Korekta{}, false
}

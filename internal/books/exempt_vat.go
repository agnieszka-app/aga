package books

import (
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// deductionLost reports a Polish purchase whose VAT is not deducted: bought
// on a day of the exemption (its sale date), or deducted on one (day: the
// later of the sale date and the receipt, or the payment under the cash
// method); deduct_in never moves the day
func (l *Ledger) deductionLost(inv DomesticPurchase, day Date) bool {
	return l.StatusOn(inv.Sale()).Exempt || l.StatusOn(day).Exempt
}

// checkExemptVAT reports what the VAT status takes from the declarations:
// a deduction lost on a day of the exemption; at a return to the
// exemption, a VAT surplus that would carry into it and VAT of a sale still
// pending under the cash method
func (l *Ledger) checkExemptVAT() {
	if len(l.VATStatuses) == 0 {
		return
	}
	last := l.lastOpen()
	due := func(m Month) bool { return l.inBooks(m) && !last.Before(m) }

	for _, p := range l.Purchases {
		inv := p.Invoice
		for _, pt := range p.Portions {
			if pt.VAT == nil || !due(pt.Period) {
				continue
			}
			// a month exempt all month declares its imports on VAT-9M
			// (VAT9M), with no right to deduct them
			if !l.AllExempt(pt.Period) && inv.IsDeductible() && l.StatusOn(pt.TaxPoint).Exempt {
				l.problem(KindVATDeductionLost, i18n.M("purchase %s", p.ID), pt.Period.String(),
					i18n.M("an import of services taxed on %s, a day of the exemption: its VAT of %s PLN is due in the JPK_V7M of %s and not deducted", pt.TaxPoint, pt.VAT.StringFixed(2), pt.Period))
			}
		}
	}
	for _, d := range l.DomesticPurchases {
		for _, pt := range d.Portions {
			if !due(pt.Period) || (!l.AllExempt(pt.Period) && !l.deductionLost(d.Invoice, pt.Date)) {
				continue
			}
			vat := pt.K41.Add(pt.K43.Decimal)
			if vat.IsZero() {
				continue
			}
			l.problem(KindVATDeductionLost, i18n.M("purchase %s", d.ID), pt.Period.String(),
				i18n.M("its VAT of %s PLN is not deducted: bought or deducted on a day of the exemption (sale %s, deduction %s), when the purchase serves exempt sales", vat.StringFixed(2), d.Invoice.Sale(), pt.Date))
		}
	}

	if o := l.Opening; o != nil && o.VATCarryIn.IsPositive() && l.AllExempt(o.Start) {
		l.problem(KindVATStatusCarry, i18n.M("VAT carried into %s", o.Start), o.Start.String(),
			i18n.M("the earlier bookkeeping carried a VAT surplus of %s PLN into %s, a month of the exemption, which has no declaration to take it: ask for its refund in the last declaration before the exemption, and remove vat_carry_in from inputs/opening.json", o.VATCarryIn.StringFixed(0), o.Start))
	}
	for _, m := range l.chainMonths() {
		prev := m.Prev()
		if !l.AllExempt(m) || l.AllExempt(prev) {
			continue
		}
		link, ok := l.chain[prev]
		if !ok || !link.P62.IsPositive() {
			continue
		}
		amount := link.P62.Add(link.P54).StringFixed(0)
		msg := i18n.M("%s carries a VAT surplus of %s PLN into %s, a month of the exemption, which has no declaration to take it: refund the whole surplus with %s's declaration: aga books vat-refund %s --amount %s",
			prev, link.P62.StringFixed(0), m, prev, prev, amount)
		if l.IsClosed(prev) {
			msg = i18n.M("%s carries a VAT surplus of %s PLN into %s, a month of the exemption, which has no declaration to take it: refund the whole surplus with %s's declaration: aga books vat-refund %s --amount %s --reason ..., then file its korekta and run aga books period amend %s",
				prev, link.P62.StringFixed(0), m, prev, prev, amount, prev)
		}
		l.problem(KindVATStatusCarry, i18n.M("VAT carried into %s", m), m.String(), msg)
	}

	for _, r := range l.VATStatuses {
		if r.Cause != VATCauseReturn {
			continue
		}
		for _, s := range l.Sales {
			if !s.Invoice.PolishVAT() || !s.Invoice.ServicePeriod.To.Before(r.From) {
				continue
			}
			taxed := decimal.Zero
			for _, p := range s.VAT {
				if p.TaxPoint.Before(r.From) {
					taxed = taxed.Add(domesticOf(p.Rates).VAT())
				}
			}
			figures, _ := l.bookingFigures(s)
			if left := figures.VAT().Sub(taxed); left.IsPositive() {
				l.problem(KindVATStatusPending, i18n.M("VAT status %s", r.From), r.From.Month().String(),
					i18n.M("invoice %s still has %s PLN of VAT taxed only when paid (the cash method) on %s, the day of the return to the exemption, and no declaration would take it: aga refuses the return while VAT of a sale is pending (Not in phase 1); record it from a day after the last payment",
						s.Invoice.Number, left.StringFixed(2), r.From))
			}
		}
	}
}

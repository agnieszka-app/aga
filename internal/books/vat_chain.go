package books

import (
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// vatChain is one month's link in the chain of carried VAT surplus
type vatChain struct {
	P39, P53, P54, P62 decimal.Decimal
	RefundDays         int
}

// chainMonths returns the months the surplus chain runs over: from the
// books start (or the first closed or open month) to the last open month
func (l *Ledger) chainMonths() []Month {
	var first Month
	switch {
	case l.Opening != nil:
		first = l.Opening.Start
	case len(l.Closed) > 0:
		first = l.Closed[0].Month
	case len(l.Open) > 0:
		first = l.Open[0]
	default:
		return nil
	}
	last := l.lastOpen()
	if n := len(l.Closed); last.IsZero() && n > 0 {
		last = l.Closed[n-1].Month
	}
	var out []Month
	for m := first; !last.Before(m); m = m.Next() {
		out = append(out, m)
	}
	return out
}

// buildChain computes P_39 to P_62 of every month once per replay. A month
// after a closed one starts from the P_62 filed in its snapshot, so what was
// filed is what carries on; the books start from the opening carry-in. A
// quarterly month 1 or 2 has no declaration: it passes the carry on
// unchanged, and as it filed none, a closed one is no point to restart from.
func (l *Ledger) buildChain() { l.chain = l.computeChain(true) }

// computeChain computes the chain; filed takes a closed month's P_62 from its
// snapshot, otherwise every month is recomputed from the inputs (and no
// problems are reported)
func (l *Ledger) computeChain(filed bool) map[Month]vatChain {
	chain := map[Month]vatChain{}
	carry := decimal.Zero
	for _, m := range l.chainMonths() {
		p39 := carry
		if l.Opening != nil && m == l.Opening.Start {
			p39 = l.Opening.VATCarryIn.Decimal
		}
		if c, ok := l.closed(m.Prev()); ok && filed && !c.LedgerOnly {
			p39 = c.CarriedOut.Decimal
		}
		if l.AllExempt(m) {
			// no declaration, so nothing carried in or out; a surplus that
			// would reach it is vat_status_carry
			chain[m] = vatChain{}
			carry = decimal.Zero
			continue
		}
		if l.ledgerOnly(m) {
			if _, ok := l.VATRefunds[m]; ok && filed {
				l.problem(KindInvalidInput, i18n.M("VAT refund %s", m), m.String(),
					i18n.M("%s is a month of a quarter filed quarterly, which has no declaration of its own: the quarter's refund goes with its third month, %s; remove %s and record it there: aga books vat-refund %s --amount ...",
						m, m.QuarterEnd(), VATRefundPath(m), m.QuarterEnd()))
			}
			chain[m] = vatChain{P39: p39}
			carry = p39
			continue
		}
		due, deducted := l.purchaseBalance(m)
		deducted = deducted.Add(p39)
		link := vatChain{P39: p39}
		if surplus := deducted.Sub(due); surplus.IsPositive() {
			link.P53 = surplus
		}
		if r, ok := l.VATRefunds[m]; ok {
			link.P54, link.RefundDays = decimal.Min(r.Amount.Decimal, link.P53), r.Days
			if r.Amount.GreaterThan(link.P53) && filed {
				l.problem(KindVATRefundExceeds, i18n.M("VAT refund %s", m), m.String(),
					i18n.M("refund %s PLN is more than the surplus %s PLN; file a korekta of the refund and run: aga books vat-refund %s --amount ... --reason ...",
						r.Amount.StringFixed(0), link.P53.StringFixed(0), m))
			}
			// a closed month keeps the term it was filed with
			if filed && !IsRefundTerm(m, r.Days) && !l.IsClosed(m) {
				terms := RefundTerms(m)
				l.problem(KindVATRefundTerm, i18n.M("VAT refund %s", m), m.String(),
					i18n.M("recorded with a term of %d days, but %s has %d or %d days; record it again: aga books vat-refund %s --amount %s --days %d --reason ...",
						r.Days, m, terms[0], terms[1], m, r.Amount.StringFixed(0), terms[0]))
			}
		}
		link.P62 = link.P53.Sub(link.P54)
		chain[m] = link
		carry = link.P62
	}
	return chain
}

// ledgerOnly reports a quarterly month 1 or 2, whose file is the ledger only
func (l *Ledger) ledgerOnly(m Month) bool {
	return l.Settings != nil && l.Settings.Quarterly(m) && !m.IsQuarterEnd()
}

// purchaseBalance returns the output VAT (P_16 + P_18 + P_20 + P_28 + P_30)
// and input VAT without the carried surplus (P_41 + P_43) of month m's
// declaration, in whole PLN:
// in a quarterly month 3, the quarter's
func (l *Ledger) purchaseBalance(m Month) (due, deducted decimal.Decimal) {
	s := l.declarationSums(m)
	if !s.declares() {
		return decimal.Zero, decimal.Zero
	}
	return s.output(), NewWholePLN(s.k41).Add(NewWholePLN(s.k43).Decimal)
}

// closed returns the closed month m
func (l *Ledger) closed(m Month) (Closed, bool) {
	for _, c := range l.Closed {
		if c.Month == m {
			return c, true
		}
	}
	return Closed{}, false
}

// applyChain fills a month's declaration totals from its purchase totals and
// the chain; a declaration with no purchases behind it (purchases), carry or
// refund keeps only vat_due
func (l *Ledger) applyChain(m Month, vat *VATMonth, purchases bool) {
	link, inChain := l.chain[m]
	if !purchases && link.P39.IsZero() && link.P54.IsZero() {
		return
	}
	due := vat.P16.Add(vat.P18.Decimal).Add(vat.P20.Decimal).Add(vat.P28.Decimal).Add(vat.P30.Decimal)
	deducted := vat.P41.Add(vat.P43.Decimal).Add(link.P39)
	vat.P38, vat.P39, vat.P48 = NewWholePLN(due), NewWholePLN(link.P39), NewWholePLN(deducted)
	if balance := due.Sub(deducted); balance.IsPositive() {
		vat.P51 = NewWholePLN(balance)
	} else {
		vat.P53 = NewWholePLN(balance.Neg())
	}
	vat.VATDue = vat.P51
	if inChain {
		vat.P54, vat.RefundDays = NewWholePLN(link.P54), link.RefundDays
		if vat.P54.IsZero() {
			vat.RefundDays = 0
		}
	}
	vat.P62 = NewWholePLN(vat.P53.Sub(vat.P54.Decimal))
}

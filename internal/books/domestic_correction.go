package books

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// what of a domestic sale's VAT is booked on the day a correction is issued
const (
	BookedNone = "none" // no portion yet: the correction changes the figures
	BookedAll  = "all"  // completion reached on accrual: booked by its class
	BookedPart = "part" // partly, or under the cash method anything: refused
)

// gross is the net plus the VAT of every rate
func (d DomesticVAT) gross() decimal.Decimal { return d.Net().Add(d.VAT()) }

// validateDomestic checks a domestic correction's figures on their own;
// against its sale they are checked in replay
func (c SaleCorrection) validateDomestic(p *problems) {
	c.validateForeignCurrency(p)
	if len(c.VATBefore) == 0 || len(c.VATAfter) == 0 {
		p.add(KindInvalidInput, i18n.M("a domestic correction gives both vat_before and vat_after"))
	}
	for name, list := range map[string][]RateVAT{"vat_before": c.VATBefore, "vat_after": c.VATAfter} {
		seen := map[string]bool{}
		for _, r := range list {
			if _, ok := saleVATRates[r.Rate]; !ok || seen[r.Rate] {
				p.add(KindInvalidInput, i18n.M("%s: rate %q is not 23, 8 or 5, or is listed twice", name, r.Rate))
			}
			seen[r.Rate] = true
		}
	}
}

// validateForeignCurrency checks what a correction of a Polish invoice in
// another currency adds: the corrected invoice's rate, and the VAT in PLN of
// every rate before and after it, the after's following from the rate as aga
// writes it. A correction that changes the VAT in PLN alone, at another rate,
// is refused (Not in phase 1)
func (c SaleCorrection) validateForeignCurrency(p *problems) {
	if c.Currency == "PLN" {
		if c.ExchangeRate != nil {
			p.add(KindInvalidInput, i18n.M("exchange_rate is only on a correction of an invoice in another currency than PLN"))
		}
		for _, list := range [][]RateVAT{c.VATBefore, c.VATAfter} {
			for _, r := range list {
				if r.VATPLN != nil {
					p.add(KindInvalidInput, i18n.M("vat at %s%%: vat_pln is for an invoice in another currency than PLN", r.Rate))
				}
			}
		}
		return
	}
	if c.Currency == "XDR" {
		p.add(KindInvalidInput, i18n.M("currency XDR: NBP's special drawing rights are not a currency an invoice is paid in"))
	}
	if c.ExchangeRate == nil || !c.ExchangeRate.IsPositive() {
		p.add(KindInvalidInput, i18n.M("a correction of an invoice in %s gives the rate of the invoice it corrects (exchange_rate, art. 31b ust. 1)", c.Currency))
		return
	}
	for name, list := range map[string][]RateVAT{"vat_before": c.VATBefore, "vat_after": c.VATAfter} {
		for _, r := range list {
			if r.VATPLN == nil {
				p.add(KindInvalidInput, i18n.M("%s at %s%%: vat_pln, the VAT in PLN, is required on a correction in %s", name, r.Rate, c.Currency))
			}
		}
	}
	for _, r := range c.VATAfter {
		if r.VATPLN != nil && !vatPLNFits(r, c.ExchangeRate.Decimal, 1) {
			p.add(KindInvalidInput, i18n.M("vat_after at %s%%: vat_pln %s does not follow from the rate %s", r.Rate, r.VATPLN.StringFixed(2), c.ExchangeRate.Text()))
		}
	}
	if domesticOf(c.VATBefore).Equal(domesticOf(c.VATAfter)) && !vatPLNOf(c.VATBefore).Equal(vatPLNOf(c.VATAfter)) {
		p.add(KindInvalidInput, i18n.M("the correction changes the VAT in PLN alone, as at another rate: aga does not correct the rate of an invoice (Not in phase 1)"))
	}
}

// vatPLNOf is the VAT in PLN of each rate of rates, in DomesticVAT's VAT
// fields
func vatPLNOf(rates []RateVAT) DomesticVAT {
	var d DomesticVAT
	for _, r := range rates {
		if i, ok := domesticIndex[r.Rate]; ok && r.VATPLN != nil {
			d[i+1] = d[i+1].Add(r.VATPLN.Decimal)
		}
	}
	return d
}

// vatString names d's VAT fields that are not zero, "K_20 979.04"; "0.00"
// when none is
func (d DomesticVAT) vatString() string {
	var parts []string
	for i := 1; i < len(d); i += 2 {
		if !d[i].IsZero() {
			parts = append(parts, domesticFieldNames[i]+" "+NewMoney(d[i]).StringFixed(2))
		}
	}
	if len(parts) == 0 {
		return "0.00"
	}
	return strings.Join(parts, ", ")
}

// currentVATPLN is the VAT in PLN per rate of a Polish sale in another
// currency after its last correction of amounts
func (s Sale) currentVATPLN() DomesticVAT {
	rates := s.Invoice.VAT
	for _, b := range s.Corrections {
		if len(b.Correction.VATAfter) > 0 {
			rates = b.Correction.VATAfter
		}
	}
	return vatPLNOf(rates)
}

// correctedRates is the rate of each item of a domestic sale after the
// corrections booked on it
func (s Sale) correctedRates() []string {
	rates := make([]string, len(s.Invoice.Items))
	for i, item := range s.Invoice.Items {
		rates[i] = item.VATRate
	}
	for _, b := range s.Corrections {
		for _, it := range b.Correction.Items {
			if it.Item >= 1 && it.Item <= len(rates) && it.VATRateAfter != "" {
				rates[it.Item-1] = it.VATRateAfter
			}
		}
	}
	return rates
}

// currentFigures are a domestic sale's net and VAT per rate after its last
// correction of amounts
func (s Sale) currentFigures() DomesticVAT {
	figures := domesticOf(s.Invoice.VAT)
	for _, b := range s.Corrections {
		if len(b.Correction.VATAfter) > 0 {
			figures = domesticOf(b.Correction.VATAfter)
		}
	}
	return figures
}

// bookingFigures are the booking state of a domestic sale, the invoice's
// figures as each correction issued before any VAT of it was booked leaves
// them: in PLN, which its portions share, and its gross in the invoice's
// currency, which its payments are shared over. currentFigures, by
// contrast, stay in the currency
func (l *Ledger) bookingFigures(s Sale) (DomesticVAT, decimal.Decimal) {
	rates := s.Invoice.VAT
	for _, b := range s.Corrections {
		if len(b.Correction.VATAfter) > 0 && l.correctionState(s, b.Correction) == BookedNone {
			rates = b.Correction.VATAfter
		}
	}
	return s.Invoice.plnFigures(rates), domesticOf(rates).gross()
}

// correctionState is what of domestic sale s's VAT is booked when c is
// issued. On accrual: all once the service has ended; part when a payment
// in a month before completion was taxed on or before it; none otherwise.
// Under the cash method: part once any payment arrived or day 180 passed;
// none before
func (l *Ledger) correctionState(s Sale, c SaleCorrection) string {
	day := c.IssueDate
	end := s.Invoice.ServicePeriod.To
	if l.domesticCash(s) {
		for _, p := range s.allPayments() {
			if !p.Date.After(day) {
				return BookedPart
			}
		}
		if deadline, capped := l.cashDeadline(s); capped && !day.Before(deadline) {
			return BookedPart
		}
		return BookedNone
	}
	if !day.Before(end) {
		return BookedAll
	}
	for _, p := range s.allPayments() {
		if !p.Date.After(day) && p.Date.Month().Before(end.Month()) {
			return BookedPart
		}
	}
	return BookedNone
}

// CorrectionBooking is what of domestic sale number's VAT is booked on day,
// as a correction issued then finds it: BookedNone, BookedAll or BookedPart;
// empty for an np sale or one the books do not hold
func (l *Ledger) CorrectionBooking(number string, day Date) string {
	for _, s := range l.Sales {
		if s.Invoice.Number == number && s.Invoice.PolishVAT() {
			return l.correctionState(s, SaleCorrection{IssueDate: day})
		}
	}
	return ""
}

// checkDomesticCorrection reports what in correction c contradicts the
// domestic sale s it corrects, as the corrections before it leave s
func checkDomesticCorrection(s Sale, c SaleCorrection, bad func(i18n.Msg)) {
	inv := s.Invoice
	if !inv.PolishVAT() {
		if len(c.VATBefore) > 0 || len(c.VATAfter) > 0 {
			bad(i18n.M("corrects %s, which is not a domestic sale, with Polish VAT", inv.Number))
		}
		return
	}
	if len(c.Items) > 0 && (len(c.VATBefore) == 0 || len(c.VATAfter) == 0) {
		bad(i18n.M("corrects the amounts of domestic sale %s without vat_before and vat_after", inv.Number))
		return
	}
	if len(c.Items) == 0 {
		return
	}
	rates := s.correctedRates()
	nets := s.correctedNets()
	for _, it := range c.Items {
		if it.Item < 1 || it.Item > len(rates) {
			continue
		}
		if it.VATRateBefore != rates[it.Item-1] {
			bad(i18n.M("item %d was at %s%% before the correction; the books have %s%%", it.Item, it.VATRateBefore, rates[it.Item-1]))
		}
		rates[it.Item-1], nets[it.Item-1] = it.VATRateAfter, it.NetAfter.Decimal
	}
	if before := domesticOf(c.VATBefore); !before.Equal(s.currentFigures()) {
		bad(i18n.M("vat_before is %s; the books have %s", before, s.currentFigures()))
	}
	if inv.ForeignCurrency() {
		switch {
		case inv.ExchangeRate == nil:
			bad(i18n.M("corrects %s, which prints no exchange rate: aga does not correct such an invoice (Not in phase 1)", inv.Number))
		case c.ExchangeRate != nil && !c.ExchangeRate.Equal(inv.ExchangeRate.Decimal):
			bad(i18n.M("converts at %s, and the invoice it corrects at %s: a correction takes the corrected invoice's rate (art. 31b ust. 1)", c.ExchangeRate.Text(), inv.ExchangeRate.Text()))
		}
		if before := vatPLNOf(c.VATBefore); !before.Equal(s.currentVATPLN()) {
			bad(i18n.M("vat_before's VAT in PLN is %s; the books have %s", before.vatString(), s.currentVATPLN().vatString()))
		}
	}
	afterNets, lines := map[string]decimal.Decimal{}, map[string]int{}
	for i, rate := range rates {
		afterNets[rate] = afterNets[rate].Add(nets[i])
		lines[rate]++
	}
	listed := map[string]bool{}
	for _, r := range c.VATAfter {
		listed[r.Rate] = true
		if !r.Net.Equal(afterNets[r.Rate]) {
			bad(i18n.M("vat_after at %s%%: net %s does not match the items after the correction (%s)", r.Rate, r.Net.StringFixed(2), NewMoney(afterNets[r.Rate]).StringFixed(2)))
		}
		expected := RoundGrosze(r.Net.Mul(saleVATRates[r.Rate]).Div(decimal.NewFromInt(100)))
		if bound := decimal.New(int64(max(lines[r.Rate], 1)), -2); r.VAT.Sub(expected).Abs().GreaterThan(bound) {
			bad(i18n.M("vat_after at %s%%: %s is not %s%% of %s (%s, within a grosz per line)", r.Rate, r.VAT.StringFixed(2), r.Rate, r.Net.StringFixed(2), expected.StringFixed(2)))
		}
	}
	for rate, n := range lines {
		if n > 0 && !listed[rate] {
			bad(i18n.M("vat_after has no entry for rate %s, which items have after the correction", rate))
		}
	}
}

// convertDomesticCorrections places each correction of amounts of the
// domestic sale s by the state of its VAT (correctionState): before any is
// booked it makes no row and changes the figures (bookingFigures); after
// completion on accrual it is booked by its class as a whole: base and VAT
// both down or unchanged a decrease, in the correction's month (art. 29a ust.
// 13, 14); both up or unchanged an increase, by its cause (ust. 17); opposite
// signs refused. Partly booked, or anything booked under the cash method, it
// is refused. PIT keeps the rule of every correction
func (l *Ledger) convertDomesticCorrections(s *Sale) {
	for i := range s.Corrections {
		b := &s.Corrections[i]
		c := b.Correction
		if len(c.Items) == 0 {
			continue
		}
		subject := c.subject()
		switch l.correctionState(*s, c) {
		case BookedNone:
			b.VAT = nil
			continue
		case BookedPart:
			b.PIT, b.VAT = nil, nil
			l.problem(KindInvalidInput, subject, "", i18n.M("corrects the amounts of %s after part of its VAT was taxed (a payment, or day 180): aga does not book that yet (Not in phase 1)", s.Invoice.Number))
			continue
		}
		// in PLN: on an invoice in another currency the VAT in PLN as
		// printed and the base at the invoice's rate, before and after
		delta := s.Invoice.plnFigures(c.VATAfter).sub(s.Invoice.plnFigures(c.VATBefore))
		base, vat := delta.Net(), delta.VAT()
		p := &CorrectionPortion{Date: c.IssueDate, Period: c.IssueDate.Month(), Amount: NewMoney(base), Rates: delta.rates()}
		switch {
		case !base.IsPositive() && !vat.IsPositive():
			// a decrease: the correction's month, whatever the cause
		case !base.IsNegative() && !vat.IsNegative():
			if c.Cause == CauseMistake {
				completion := s.RevenueDate()
				p.Date, p.Period = completion, completion.Month()
			}
		default:
			b.PIT, b.VAT = nil, nil
			l.problem(KindInvalidInput, subject, "", i18n.M("raises the base and lowers the VAT, or the reverse (%s): issue two corrections, one raising and one lowering", delta))
			continue
		}
		rate := FXRate{Table: "PLN", EffectiveDate: p.Date, Rate: NewRate(decimal.NewFromInt(1))}
		pln := NewMoney(base)
		p.Rate, p.PLN = &rate, &pln
		b.VAT = p
	}
}

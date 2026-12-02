package books

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// VATRateDate is the reference date of the rate that converts an invoice's
// VAT to PLN (art. 31a ust. 1 and 2): its issue date when that is strictly
// before the first tax point, else the tax point; the rate is NBP's latest
// table before it. On accrual, and for a service taxed abroad, the first
// tax point is the end of the services (a payment before it comes after the
// issue date, so the issue date is the earlier). Under the cash method
// (cash) it is a payment, which is never before the issue date, so the
// issue date always
func (inv SaleInvoice) VATRateDate(cash bool) Date {
	if cash || inv.IssueDate.Before(inv.ServicePeriod.To) {
		return inv.IssueDate
	}
	return inv.ServicePeriod.To
}

// rateLines counts the invoice's lines per Polish rate
func (inv SaleInvoice) rateLines() map[string]int {
	lines := map[string]int{}
	for _, item := range inv.Items {
		lines[item.VATRate]++
	}
	return lines
}

// rateGives reports whether the invoice's printed rate gives r's VAT in PLN
// by one of the two formulas invoices use
func (inv SaleInvoice) rateGives(r RateVAT, lines map[string]int) bool {
	return inv.ExchangeRate != nil && vatPLNFits(r, inv.ExchangeRate.Decimal, lines[r.Rate])
}

// basePLN is r's net in PLN: converted at the printed rate when that rate
// gives r's VAT in PLN, else following from the VAT in PLN, which is what
// the invoice must carry (the rate is auxiliary)
func (inv SaleInvoice) basePLN(r RateVAT, lines map[string]int) decimal.Decimal {
	switch {
	case inv.rateGives(r, lines):
		return RoundGrosze(r.Net.Mul(inv.ExchangeRate.Decimal))
	case !r.VAT.IsZero() && r.VATPLN != nil:
		return RoundGrosze(r.Net.Mul(r.VATPLN.Decimal).Div(r.VAT.Decimal))
	case inv.ExchangeRate != nil:
		return RoundGrosze(r.Net.Mul(inv.ExchangeRate.Decimal))
	}
	return decimal.Zero // a zero VAT without a rate is refused by validation
}

// plnFigures are rates' net and VAT per rate in PLN, as the JPK takes them:
// as they are on a PLN invoice; on one in another currency the VAT in PLN as
// printed (P_14_xW) and the base in PLN (basePLN)
func (inv SaleInvoice) plnFigures(rates []RateVAT) DomesticVAT {
	if !inv.ForeignCurrency() {
		return domesticOf(rates)
	}
	lines := inv.rateLines()
	var d DomesticVAT
	for _, r := range rates {
		i, ok := domesticIndex[r.Rate]
		if !ok || r.VATPLN == nil {
			continue
		}
		d[i], d[i+1] = d[i].Add(inv.basePLN(r, lines)), d[i+1].Add(r.VATPLN.Decimal)
	}
	return d
}

// derivedRates are the rates of an invoice in another currency whose base in
// PLN follows from the VAT in PLN, as its printed rate does not give that
// VAT or it prints none
func (inv SaleInvoice) derivedRates() []string {
	lines := inv.rateLines()
	var out []string
	for _, r := range inv.VAT {
		if !inv.rateGives(r, lines) {
			out = append(out, r.Rate+"%")
		}
	}
	return out
}

// checkExchangeRate notes a Polish sale in another currency whose printed
// rate the books cannot take as it stands: none printed, one that does not
// give the printed VAT in PLN (the base follows from that VAT then), or one
// that is not NBP's for the date the rule gives, judged by the invoice's own
// "metoda kasowa" (P_16). The sale is booked as printed and the note never
// blocks; it is raised while the month the services end is open, and for a
// closed one only beside a VAT difference of the sale, as checkCashMarker
// does. The NBP rate is asked only when the books reach that month
func (l *Ledger) checkExchangeRate(fx []FXRates) {
	differs := map[string]bool{}
	for _, d := range l.diffs {
		if !d.FiledDomestic.Equal(d.CurrentDomestic) {
			differs[d.Invoice] = true
		}
	}
	for _, s := range l.Sales {
		inv := s.Invoice
		m := inv.ServicePeriod.To.Month()
		if !inv.ForeignCurrency() || !l.inBooks(m) || l.lastOpen().Before(m) || (l.IsClosed(m) && !differs[inv.Number]) {
			continue
		}
		subject := i18n.M("invoice %s", inv.Number)
		if inv.ExchangeRate == nil {
			l.problem(KindExchangeRateNote, subject, m.String(),
				i18n.M("the invoice prints no exchange rate (KursWaluty): the books take its VAT in PLN as printed and its base in PLN from it, at the VAT in PLN ÷ the VAT in %s of each rate", inv.Currency))
			continue
		}
		if derived := inv.derivedRates(); len(derived) > 0 {
			l.problem(KindExchangeRateNote, subject, m.String(),
				i18n.M("the invoice's rate %s does not give its VAT in PLN at %s: the books take the VAT in PLN as printed, the figure the invoice must carry, and its base in PLN from it", inv.ExchangeRate.Text(), strings.Join(derived, ", ")))
			continue
		}
		ref := inv.VATRateDate(inv.CashMethod)
		nbp, prob := l.rate(fx, inv.Currency, ref, m)
		if prob != nil || nbp.Rate.Equal(inv.ExchangeRate.Decimal) {
			continue
		}
		l.problem(KindExchangeRateNote, subject, m.String(),
			i18n.M("the invoice's rate %s is not NBP's %s of %s (table %s), the last before %s; the books take the invoice as printed. If it is wrong, its VAT in PLN is too: correct it in the program that issued it", inv.ExchangeRate.Text(), nbp.Rate.Text(), nbp.EffectiveDate, nbp.Table, ref))
	}
}

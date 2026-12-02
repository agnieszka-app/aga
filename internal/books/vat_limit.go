package books

import (
	"sort"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// LimitEntry is one amount the art. 113 limit counts: a sale to a Polish
// business, exempt or taxed, with its net in PLN on the day its services
// end; a correction's change of that net on its day; or the domestic sales
// of the start year before the books
type LimitEntry struct {
	Day Date `json:"day"`
	// Invoice is the sale; Correction the correction invoice that changes
	// it, when the entry is a correction's; both empty for the opening
	// figure
	Invoice    string `json:"invoice,omitempty"`
	Correction string `json:"correction,omitempty"`
	// Exempt marks a sale invoiced exempt; its net includes the corrections
	// of a mistake, which count on its day
	Exempt bool  `json:"exempt,omitempty"`
	Net    Money `json:"net"`
}

// LimitEntries are the amounts the limit counts in year, by day; a sale
// whose rate is missing is left out (its rate is a problem of its own)
func (l *Ledger) LimitEntries(year int) []LimitEntry {
	var out []LimitEntry
	if o := l.Opening; o != nil && o.Start.Year() == year && o.DomesticSalesYTD != nil {
		out = append(out, LimitEntry{Day: o.Start.FirstDay().AddDays(-1), Net: *o.DomesticSalesYTD})
	}
	for _, s := range l.Sales {
		inv := s.Invoice
		day := inv.ServicePeriod.To
		if !inv.PolishBuyer() || !l.inBooks(day.Month()) {
			continue
		}
		var net decimal.Decimal
		var rate *decimal.Decimal
		switch {
		case inv.Exempt() && s.LimitNet == nil:
			continue
		case inv.Exempt():
			net = s.LimitNet.PLN.Decimal
			r := s.LimitNet.Rate.Rate.Decimal
			rate = &r
		default:
			figures, _ := l.bookingFigures(s)
			net = figures.Net()
		}
		for _, b := range s.Corrections {
			c := b.Correction
			if c.Cause == "" {
				continue
			}
			var delta decimal.Decimal
			switch {
			case rate != nil:
				delta = RoundGrosze(c.Delta().Mul(*rate))
			case b.VAT != nil:
				for _, r := range b.VAT.Rates {
					delta = delta.Add(r.Net.Decimal)
				}
			default:
				// replaced the figures before any VAT was booked:
				// bookingFigures holds it
				continue
			}
			if c.Cause == CauseMistake {
				net = net.Add(delta)
				continue
			}
			if c.IssueDate.Time().Year() == year {
				out = append(out, LimitEntry{Day: c.IssueDate, Invoice: inv.Number, Correction: c.Number, Net: NewMoney(delta)})
			}
		}
		if day.Time().Year() == year {
			out = append(out, LimitEntry{Day: day, Invoice: inv.Number, Exempt: inv.Exempt(), Net: NewMoney(net)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Day.Before(out[j].Day) })
	return out
}

// LimitCount is the year's count: every entry of LimitEntries
func (l *Ledger) LimitCount(year int) decimal.Decimal {
	sum := decimal.Zero
	for _, e := range l.LimitEntries(year) {
		sum = sum.Add(e.Net.Decimal)
	}
	return sum
}

// holdsYear reports whether the books hold every domestic sale of year:
// from its 1 January, or from a later start with the sales before it given
// as domestic_sales_ytd
func (l *Ledger) holdsYear(year int) bool {
	first := l.booksFirstDay()
	if !first.IsZero() && !first.After(NewDate(year, time.January, 1)) {
		return true
	}
	o := l.Opening
	return o != nil && o.Start.Year() == year && o.DomesticSalesYTD != nil
}

// checkVATLimit checks every sale to a Polish business against its day's
// status, every day with exempt sales against the year's limit, and the
// previous year of every exempt run that starts
func (l *Ledger) checkVATLimit() {
	l.checkVATTreatments()
	years := map[int]bool{}
	for _, s := range l.Sales {
		if s.Invoice.Exempt() {
			years[s.Invoice.ServicePeriod.To.Time().Year()] = true
		}
	}
	var sorted []int
	for y := range years {
		sorted = append(sorted, y)
	}
	sort.Ints(sorted)
	for _, y := range sorted {
		l.checkYearLimit(y)
	}
	for _, r := range l.VATStatuses {
		if !r.Exempt() || (r.Cause != "" && r.Cause != VATCauseReturn) {
			continue
		}
		y := r.From.Time().Year()
		if !l.holdsYear(y - 1) {
			continue
		}
		if count := l.LimitCount(y - 1); count.GreaterThan(ExemptionLimit(y)) {
			l.problem(KindVATStatusInvalid, i18n.M("VAT status %s", r.From), r.From.Month().String(),
				i18n.M("the books hold %d with domestic sales of %s PLN, above %s PLN: art. 113 ust. 1 exempts in %d only when the sales of the year before did not pass it (\"w poprzednim ani bieżącym roku\")",
					y-1, count.StringFixed(2), ExemptionLimit(y).StringFixed(2), y))
		}
	}
}

// statusText says what the VAT status of day is, for a problem
func statusText(d VATDay) i18n.Msg {
	switch {
	case d.Record == nil:
		return i18n.M("active: no VAT status is recorded")
	case d.Exempt:
		return i18n.M("exempt from %s", d.Record.From)
	}
	return i18n.M("active from %s (%s)", d.Record.From, d.Record.Cause)
}

// checkVATTreatments reports each sale to a Polish business whose
// treatment its completion day does not allow: an exempt one on an active
// day, a taxed one on an exempt day; a sale corrected to zero is left alone,
// which is the way out of either
func (l *Ledger) checkVATTreatments() {
	for _, s := range l.Sales {
		inv := s.Invoice
		end := inv.ServicePeriod.To
		if !inv.PolishBuyer() || !l.inBooks(end.Month()) || (len(s.Corrections) > 0 && s.CorrectedTotal().IsZero()) {
			continue
		}
		day := l.StatusOn(end)
		subject, period := i18n.M("invoice %s", inv.Number), end.Month().String()
		switch {
		case inv.Exempt() && !day.ExemptAllowed():
			l.problem(KindVATStatusMismatch, subject, period,
				i18n.M("exempt under art. 113, but %s, the day its services end, is not a day of the exemption (%v): either the VAT status is missing a record (aga books vat-status), or the invoice needed VAT: correct it to zero (for an invoice aga issued: aga invoice correct %s --zero --reason ...) and issue it again (aga invoice new)",
					end, statusText(day), inv.Number))
		case inv.PolishVAT() && !day.TaxedAllowed():
			l.problem(KindVATStatusMismatch, subject, period,
				i18n.M("carries Polish VAT, but %s, the day its services end, is a day of the exemption (%v): either the exemption had ended by then and needs its record (aga books vat-status --from <day> --active --cause limit|resigned|excluded), or the invoice should have been exempt: correct it to zero (for an invoice aga issued: aga invoice correct %s --zero --reason ...) and issue it again (aga invoice new)",
					end, statusText(day), inv.Number))
		}
	}
}

// checkYearLimit reports the first day of year with exempt sales on which
// every domestic sale completed before it, plus that day's exempt sales,
// passes the year's limit: the exemption ends with the sale that passes it
// (art. 113 ust. 5), and any of the day's sales that fits could have been
// first, so nothing is ordered inside a day
func (l *Ledger) checkYearLimit(year int) {
	limit := l.YearLimit(year)
	entries := l.LimitEntries(year)
	before := decimal.Zero
	for i := 0; i < len(entries); {
		day := entries[i].Day
		j := i
		dayTotal, exempt := decimal.Zero, decimal.Zero
		var invoices []string
		for ; j < len(entries) && sameDay(entries[j].Day, day); j++ {
			e := entries[j]
			dayTotal = dayTotal.Add(e.Net.Decimal)
			if e.Exempt && e.Net.IsPositive() {
				exempt = exempt.Add(e.Net.Decimal)
				invoices = append(invoices, e.Invoice)
			}
		}
		if len(invoices) > 0 && l.StatusOn(day).ExemptAllowed() && before.Add(exempt).GreaterThan(limit) {
			provision := i18n.M("ust. 1")
			if l.BusinessStartIn(year) != nil {
				provision = i18n.M("ust. 9, prorated")
			}
			l.problem(KindVATLimitExceeded, i18n.M("VAT limit %d", year), day.Month().String(),
				i18n.M("the exempt sales completed on %s (%s) take the year's domestic sales from %s to %s PLN, above the limit of %s PLN for %d (art. 113 %v): the exemption ends with the sale that passes it (ust. 5). Record that from the day: aga books vat-status --from %s --active --cause limit; then correct each exempt sale of the day that no longer fits to zero (for an invoice aga issued: aga invoice correct <number> --zero --reason ...) and issue it again with VAT (aga invoice new)",
					day, strings.Join(invoices, ", "), before.StringFixed(2), before.Add(exempt).StringFixed(2), limit.StringFixed(2), year, provision, day))
			return
		}
		before = before.Add(dayTotal)
		i = j
	}
}

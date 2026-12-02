package books

import (
	"sort"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// VATPayment is a payment of a Polish sale in another currency's VAT, made
// in PLN (payment/v1 with part "vat", books pay --vat-pln). It is a type of
// its own, kept apart from the sale's payments in its currency, so no walk
// of those can add PLN to them
type VATPayment struct {
	Date      Date  `json:"date"`
	Seq       int   `json:"seq"`
	AmountPLN Money `json:"amount_pln"`
}

// paymentEvent is one payment of a sale as its VAT shares see it: in the
// invoice's currency (Amount), or of its VAT in PLN (VATPLN set)
type paymentEvent struct {
	Date   Date
	Seq    int
	Amount decimal.Decimal
	VATPLN *decimal.Decimal
}

// allPayments are the sale's payments in its currency and of its VAT in
// PLN, in the order they came: by date, then by their number of the day
func (s Sale) allPayments() []paymentEvent {
	out := make([]paymentEvent, 0, len(s.Payments)+len(s.VATPayments))
	for _, p := range s.Payments {
		out = append(out, paymentEvent{Date: p.Date, Seq: p.Seq, Amount: p.Amount.Decimal})
	}
	for _, p := range s.VATPayments {
		pln := p.AmountPLN.Decimal
		out = append(out, paymentEvent{Date: p.Date, Seq: p.Seq, VATPLN: &pln})
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Date != out[b].Date {
			return out[a].Date.Before(out[b].Date)
		}
		return out[a].Seq < out[b].Seq
	})
	return out
}

// grossPayment is a payment as the share of the gross, in the invoice's
// currency, it pays
type grossPayment struct {
	Date   Date
	Amount decimal.Decimal
}

// grossPayments are the sale's payments as shares of its gross in its
// currency, in the order they came: a payment in the currency its amount,
// one of the VAT in PLN its share (vatEquivalents). Each payment taxes its
// share of the gross whatever it pays, so the VAT rows never depend on the
// VAT being payable in PLN
func (s Sale) grossPayments() []grossPayment {
	equivalents := s.vatEquivalents()
	out := make([]grossPayment, 0, len(s.Payments)+len(s.VATPayments))
	i := 0
	for _, e := range s.allPayments() {
		amount := e.Amount
		if e.VATPLN != nil {
			amount = equivalents[i]
			i++
		}
		out = append(out, grossPayment{Date: e.Date, Amount: amount})
	}
	return out
}

// vatCash reports a domestic invoice whose service-end month is under the
// cash method, as domesticCash does for a sale in the books
func (l *Ledger) vatCash(inv SaleInvoice) bool {
	sp, ok := l.settingsFor(inv.ServicePeriod.To.Month())
	return ok && sp.VATMethod == VATCash
}

// beforeInvoice tells why a payment of domestic sale inv on paid is refused
// for coming before the invoice and making a VAT tax point of its own: a
// real advance (Advance); for an invoice in another currency also, under
// the cash method, any payment before its issue date, as the invoice's one
// rate in PLN cannot hold a part converted at another
func (l *Ledger) beforeInvoice(inv SaleInvoice, paid Date) (i18n.Msg, bool) {
	switch {
	case inv.Exempt() && paid.Month().Before(inv.ServicePeriod.To.Month()):
		// the limit counts an exempt sale on the day its services end; a
		// payment in an earlier month may count when received, which aga
		// does not model
		return i18n.M("the payment of %s is in a month before the services of exempt invoice %s end on %s: aga counts an exempt sale toward the limit when its services end and does not book a payment that comes a month or more before (Not in phase 1), so the books keep the sale unpaid for this amount", paid, inv.Number, inv.ServicePeriod.To), true
	case Advance(inv, paid):
		return advanceMessage(paid, inv.IssueDate, inv.ServicePeriod.To), true
	case inv.ForeignCurrency() && l.vatCash(inv) && paid.Before(inv.IssueDate):
		return i18n.M("the payment of %s is before the invoice was issued on %s: under the cash method it is a VAT tax point of its own, converted at another rate than the one the invoice prints for its VAT in PLN; aga does not book it (Not in phase 1), so the books keep the sale unpaid for this amount", paid, inv.IssueDate), true
	}
	return i18n.Msg{}, false
}

// PaymentBeforeInvoice refuses a payment of sale inv on paid that the books
// would refuse for coming before the invoice, as books pay does
func (l *Ledger) PaymentBeforeInvoice(inv SaleInvoice, paid Date) error {
	if msg, ok := l.beforeInvoice(inv, paid); ok {
		return i18n.ErrorOf(msg)
	}
	return nil
}

// figuresOn are a domestic sale's net, VAT and VAT in PLN (N, V and W) as
// the corrections issued by day leave them; a zero day takes every
// correction. On a PLN invoice W is V
func (s Sale) figuresOn(day Date) (n, v, w decimal.Decimal) {
	rates := s.Invoice.VAT
	for _, b := range s.Corrections {
		if len(b.Correction.VATAfter) > 0 && (day.IsZero() || !b.Correction.IssueDate.After(day)) {
			rates = b.Correction.VATAfter
		}
	}
	for _, r := range rates {
		n, v = n.Add(r.Net.Decimal), v.Add(r.VAT.Decimal)
		if r.VATPLN != nil {
			w = w.Add(r.VATPLN.Decimal)
		} else {
			w = w.Add(r.VAT.Decimal)
		}
	}
	return n, v, w
}

// vatEquivalents are the shares of the gross, in the invoice's currency,
// that the sale's payments of VAT in PLN pay, one per payment in order: the
// PLN paid so far over W times V, as they stood on each payment's day,
// rounded to the currency's grosze, each payment the difference, so the
// parts never pass what the whole paid. With W or V zero (a correction to
// zero) a payment pays no share
func (s Sale) vatEquivalents() []decimal.Decimal {
	out := make([]decimal.Decimal, 0, len(s.VATPayments))
	paid, done := decimal.Zero, decimal.Zero
	for _, p := range s.VATPayments {
		paid = paid.Add(p.AmountPLN.Decimal)
		_, v, w := s.figuresOn(p.Date)
		upTo := decimal.Zero
		if w.IsPositive() && v.IsPositive() {
			upTo = RoundGrosze(paid.Div(w).Mul(v))
		}
		part := upTo.Sub(done)
		if part.IsNegative() {
			part = decimal.Zero
		}
		out = append(out, part)
		done = done.Add(part)
	}
	return out
}

// netFirst settles each of the sale's payments in its currency against the
// net as the corrections issued by its day left it: the part of each that is
// net, in their order, and what they paid beyond the net, on a Polish
// invoice in another currency the VAT paid in the currency. A later decrease
// of the net never turns an earlier payment into VAT paid: it makes an
// overpayment. fxDifferences settles np sales the same way
func (s Sale) netFirst() ([]decimal.Decimal, decimal.Decimal) {
	parts := make([]decimal.Decimal, len(s.Payments))
	settled, beyond := decimal.Zero, decimal.Zero
	for i, p := range s.Payments {
		net := s.totalOn(p.Date).Decimal
		parts[i] = decimal.Min(p.Amount.Decimal, decimal.Max(net.Sub(settled), decimal.Zero))
		settled = settled.Add(parts[i])
		beyond = beyond.Add(p.Amount.Sub(parts[i]))
	}
	return parts, beyond
}

// vatPaidInCurrency is what the sale's payments in its currency paid beyond
// its net (netFirst), with its VAT payable in PLN or without
func (s Sale) vatPaidInCurrency() decimal.Decimal {
	_, beyond := s.netFirst()
	return beyond
}

// paymentNets is the net, the revenue, of each of a Polish sale in another
// currency's payments in its currency, in their order. With its VAT payable
// in PLN a payment is net first (netFirst), and what it pays beyond the net
// is VAT paid in the currency. Without it each payment's net is its share:
// the net times the currency paid so far over what is payable in the
// currency, N + V × (1 − f), f the part of the VAT paid in PLN over every
// payment in the books, so a later payment of the VAT in PLN re-splits the
// earlier ones; cumulative, never past the net. With f zero it is today's
// net share of the gross, as the gross is the net and the VAT (validated)
func (s Sale) paymentNets() []decimal.Decimal {
	if s.Invoice.VATPayableInPLN() {
		parts, _ := s.netFirst()
		return parts
	}
	n, v, w := s.figuresOn(Date{})
	f := decimal.Zero
	if w.IsPositive() {
		f = decimal.Min(s.PaidVATPLN.Div(w), decimal.NewFromInt(1))
	}
	payable := n.Add(v.Mul(decimal.NewFromInt(1).Sub(f)))
	out := make([]decimal.Decimal, len(s.Payments))
	paid, done := decimal.Zero, decimal.Zero
	for i, p := range s.Payments {
		paid = paid.Add(p.Amount.Decimal)
		upTo := n
		if payable.IsPositive() && paid.LessThan(payable) {
			upTo = decimal.Min(n, RoundGrosze(n.Mul(paid).Div(payable)))
		}
		out[i] = decimal.Max(upTo.Sub(done), decimal.Zero)
		done = done.Add(out[i])
	}
	return out
}

// settledNets is the net each of the sale's payments in its currency
// settles, in their order: net first against the total as the corrections
// issued by its day left it (netFirst), as np sales always were; on a
// Polish invoice in another currency its net (paymentNets)
func (s Sale) settledNets() []decimal.Decimal {
	if s.Invoice.ForeignCurrency() {
		return s.paymentNets()
	}
	parts, _ := s.netFirst()
	return parts
}

// cashPaid is what each of the sale's payments in its currency pays against
// what remains of it under kasowy PIT: its amount, or on a Polish invoice in
// another currency its net (paymentNets), as what remains there is the net
func (s Sale) cashPaid() []decimal.Decimal {
	if s.Invoice.ForeignCurrency() {
		return s.paymentNets()
	}
	out := make([]decimal.Decimal, len(s.Payments))
	for i, p := range s.Payments {
		out[i] = p.Amount.Decimal
	}
	return out
}

// NewPaymentNet is the net a payment of amount in the currency on date would
// have on Polish sale number in another currency, as the books would book it
// beside the payments they hold; false for any other sale
func (l *Ledger) NewPaymentNet(number string, date Date, amount decimal.Decimal) (decimal.Decimal, bool) {
	for _, s := range l.Sales {
		if s.Invoice.Number != number || !s.Invoice.ForeignCurrency() {
			continue
		}
		at := len(s.Payments)
		for i, p := range s.Payments {
			if date.Before(p.Date) {
				at = i
				break
			}
		}
		payments := append(append(append([]Payment(nil), s.Payments[:at]...), Payment{Date: date, Amount: NewMoney(amount)}), s.Payments[at:]...)
		s.Payments = payments
		return s.paymentNets()[at], true
	}
	return decimal.Zero, false
}

// resplitBy is the first payment of the VAT in PLN after month m that made
// the payments of Polish sale number, whose VAT is not payable in PLN,
// re-split: an earlier payment's net grew with it
func (l *Ledger) resplitBy(number string, m Month) (Date, bool) {
	for _, s := range l.Sales {
		if s.Invoice.Number != number || !s.Invoice.ForeignCurrency() || s.Invoice.VATPayableInPLN() {
			continue
		}
		for _, p := range s.VATPayments {
			if m.Before(p.Date.Month()) {
				return p.Date, true
			}
		}
	}
	return Date{}, false
}

// checkVATInCurrency notes a Polish sale in another currency whose VAT is
// payable in PLN, of which payments in the currency paid beyond the net:
// the books count that as its VAT paid in the currency, so its VAT is taxed
// as paid. The note never blocks; it stands while the month of the payment
// that went beyond the net is open
func (l *Ledger) checkVATInCurrency() {
	for _, s := range l.Sales {
		if !s.Invoice.VATPayableInPLN() {
			continue
		}
		parts, beyond := s.netFirst()
		if !beyond.IsPositive() {
			continue
		}
		var m Month
		for i, p := range s.Payments {
			if parts[i].LessThan(p.Amount.Decimal) {
				m = p.Date.Month()
				break
			}
		}
		if !l.inBooks(m) || l.IsClosed(m) {
			continue
		}
		l.problem(KindVATInCurrencyNote, i18n.M("invoice %s", s.Invoice.Number), m.String(),
			i18n.M("its payments in %s are %s beyond its net, though its VAT is payable in PLN: the books count them as its VAT paid in %s; the VAT in PLN still unpaid is %s PLN", s.Invoice.Currency, NewMoney(beyond).StringFixed(2), s.Invoice.Currency, NewMoney(s.vatPLNCap()).StringFixed(2)))
	}
}

// Owed is what the buyer of a sale still owes: in the invoice's currency,
// and, on a Polish invoice in another currency, the VAT in PLN still unpaid.
// With its VAT payable in PLN the currency part is the net unpaid; without
// it the gross unpaid, and the VAT in PLN is what the buyer may still pay
// in PLN instead
type Owed struct {
	Currency Money
	VATPLN   Money
}

// Owed is what the buyer of the sale still owes (Owed)
func (s Sale) Owed() Owed {
	gross := s.CorrectedGross().Decimal
	if !s.Invoice.ForeignCurrency() {
		return Owed{Currency: NewMoney(decimal.Max(gross.Sub(s.Paid.Decimal), decimal.Zero))}
	}
	n, _, _ := s.figuresOn(Date{})
	owed := Owed{VATPLN: NewMoney(s.vatPLNCap())}
	if s.Invoice.VATPayableInPLN() {
		paidNet := s.Paid.Sub(s.vatPaidInCurrency())
		owed.Currency = NewMoney(decimal.Max(n.Sub(paidNet), decimal.Zero))
		return owed
	}
	paid := s.Paid.Decimal
	for _, e := range s.vatEquivalents() {
		paid = paid.Add(e)
	}
	owed.Currency = NewMoney(decimal.Max(gross.Sub(paid), decimal.Zero))
	return owed
}

// vatPLNCap is the VAT in PLN still unpaid on a Polish sale in another
// currency, the most books pay --vat-pln takes: W less the PLN paid and
// less the part the payments in the currency paid of the VAT, never below
// zero; zero when the VAT is (a correction to zero). The same with the
// VAT payable in PLN or without
func (s Sale) vatPLNCap() decimal.Decimal {
	_, v, w := s.figuresOn(Date{})
	if !w.IsPositive() || !v.IsPositive() {
		return decimal.Zero
	}
	unpaid := w.Sub(s.PaidVATPLN.Decimal).Sub(RoundGrosze(w.Mul(s.vatPaidInCurrency()).Div(v)))
	return decimal.Max(unpaid, decimal.Zero)
}

// overpaidVAT reports a Polish sale in another currency paid more than its
// gross: its payments in the currency and the shares its VAT in PLN pays
// pass limit, or more VAT in PLN came than the VAT in PLN is
func (s Sale) overpaidVAT(limit decimal.Decimal) bool {
	paid := s.Paid.Decimal
	for _, e := range s.vatEquivalents() {
		paid = paid.Add(e)
	}
	_, _, w := s.figuresOn(Date{})
	return paid.GreaterThan(limit) || s.PaidVATPLN.GreaterThan(w)
}

// VATPLNCap is the VAT in PLN still unpaid on sale number, the most books
// pay --vat-pln takes, and whether the books hold such a sale
func (l *Ledger) VATPLNCap(number string) (Money, bool) {
	for _, s := range l.Sales {
		if s.Invoice.Number == number && s.Invoice.ForeignCurrency() {
			return NewMoney(s.vatPLNCap()), true
		}
	}
	return Money{}, false
}

// Balance is what the displays of a sale read of its payments, in its
// currency: what the buyer owes in all and has paid of it, with the VAT in
// PLN still owed beside when its VAT is payable in PLN (Total and Paid are
// then its net and the net paid), and whether it is overpaid. On a Polish
// invoice in another currency whose VAT is not payable in PLN, the VAT paid
// in PLN counts for the share of the gross it pays
type Balance struct {
	Total, Paid, OwedVATPLN Money
	Overpaid                bool
}

// Balance is what the displays of the sale read of its payments (Balance)
func (s Sale) Balance() Balance {
	gross := s.CorrectedGross()
	if !s.Invoice.ForeignCurrency() {
		return Balance{Total: gross, Paid: s.Paid, Overpaid: s.Paid.GreaterThan(gross.Decimal)}
	}
	limit := decimal.Max(s.Invoice.Gross().Decimal, gross.Decimal)
	overpaid := s.overpaidVAT(limit)
	if s.Invoice.VATPayableInPLN() {
		n, _, _ := s.figuresOn(Date{})
		return Balance{Total: NewMoney(n), Paid: NewMoney(s.Paid.Sub(s.vatPaidInCurrency())), OwedVATPLN: NewMoney(s.vatPLNCap()), Overpaid: overpaid}
	}
	paid := s.Paid.Decimal
	for _, e := range s.vatEquivalents() {
		paid = paid.Add(e)
	}
	return Balance{Total: gross, Paid: NewMoney(paid), Overpaid: overpaid}
}

// PaidInFull reports a sale its buyer owes nothing more of, in its currency
// or, its VAT payable in PLN, in PLN
func (s Sale) PaidInFull() bool {
	o := s.Owed()
	return !o.Currency.IsPositive() && !o.VATPLN.IsPositive()
}

// ShownPayment is a payment of a sale as lists show it: in its currency, or
// of the VAT in PLN
type ShownPayment struct {
	Date     Date
	Amount   Money
	Currency string
	VAT      bool
}

// PaymentsShown are the sale's payments in its currency and of its VAT in
// PLN, in the order they came
func (s Sale) PaymentsShown() []ShownPayment {
	var out []ShownPayment
	for _, e := range s.allPayments() {
		if e.VATPLN != nil {
			out = append(out, ShownPayment{Date: e.Date, Amount: NewMoney(*e.VATPLN), Currency: "PLN", VAT: true})
			continue
		}
		out = append(out, ShownPayment{Date: e.Date, Amount: NewMoney(e.Amount), Currency: s.Invoice.Currency})
	}
	return out
}

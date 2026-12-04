package books

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// domesticIndex places a rate's net and VAT in DomesticVAT: K_15/K_16 at
// 5%, K_17/K_18 at 8%, K_19/K_20 at 23%
var domesticIndex = map[string]int{"5": 0, "8": 2, "23": 4}

// domesticFieldNames are the JPK_V7M fields of DomesticVAT, in its order
var domesticFieldNames = [6]string{"K_15", "K_16", "K_17", "K_18", "K_19", "K_20"}

// DomesticVAT is a domestic sale's net and VAT per rate in PLN, in the order
// of the JPK_V7M fields: K_15, K_16 (5%), K_17, K_18 (8%), K_19, K_20 (23%)
type DomesticVAT [6]decimal.Decimal

// domesticOf places each rate's net and VAT
func domesticOf(rates []RateVAT) DomesticVAT {
	var d DomesticVAT
	for _, r := range rates {
		if i, ok := domesticIndex[r.Rate]; ok {
			d[i], d[i+1] = d[i].Add(r.Net.Decimal), d[i+1].Add(r.VAT.Decimal)
		}
	}
	return d
}

func (d DomesticVAT) add(o DomesticVAT) DomesticVAT {
	for i := range d {
		d[i] = d[i].Add(o[i])
	}
	return d
}

func (d DomesticVAT) sub(o DomesticVAT) DomesticVAT {
	for i := range d {
		d[i] = d[i].Sub(o[i])
	}
	return d
}

// IsZero reports a vector without any amount
func (d DomesticVAT) IsZero() bool {
	for _, x := range d {
		if !x.IsZero() {
			return false
		}
	}
	return true
}

// Equal reports the same amount in every field
func (d DomesticVAT) Equal(o DomesticVAT) bool { return d.sub(o).IsZero() }

// Net is the base of every rate: K_15 + K_17 + K_19
func (d DomesticVAT) Net() decimal.Decimal { return d[0].Add(d[2]).Add(d[4]) }

// VAT is the tax of every rate: K_16 + K_18 + K_20
func (d DomesticVAT) VAT() decimal.Decimal { return d[1].Add(d[3]).Add(d[5]) }

// String names the fields that are not zero, "K_19 1000.00, K_20 230.00";
// "0.00" when every field is
func (d DomesticVAT) String() string {
	var parts []string
	for i, x := range d {
		if !x.IsZero() {
			parts = append(parts, fmt.Sprintf("%s %s", domesticFieldNames[i], NewMoney(x).StringFixed(2)))
		}
	}
	if len(parts) == 0 {
		return "0.00"
	}
	return strings.Join(parts, ", ")
}

// declarationString names the declaration's fields that are not zero, in
// whole PLN: "P_19 1000, P_20 230"
func (d DomesticVAT) declarationString() string {
	var parts []string
	for i, x := range d {
		if !x.IsZero() {
			parts = append(parts, fmt.Sprintf("P_%d %s", 15+i, x.StringFixed(0)))
		}
	}
	return strings.Join(parts, ", ")
}

// share is d's part for paid of gross, each field rounded to grosze; the
// whole of d once paid reaches gross
func (d DomesticVAT) share(paid, gross decimal.Decimal) DomesticVAT {
	if !paid.LessThan(gross) {
		return d
	}
	var out DomesticVAT
	for i, x := range d {
		out[i] = RoundGrosze(x.Mul(paid).Div(gross))
	}
	return out
}

// rates lists the rates of d that carry a net or a VAT, highest first
func (d DomesticVAT) rates() []RateVAT {
	var out []RateVAT
	for _, rate := range SaleVATRates {
		i := domesticIndex[rate]
		if !d[i].IsZero() || !d[i+1].IsZero() {
			out = append(out, RateVAT{Rate: rate, Net: NewMoney(d[i]), VAT: NewMoney(d[i+1])})
		}
	}
	return out
}

// domesticShares turns a domestic sale's payments into portions, each for
// its share of the gross; shares are cumulative, so the portions add up to
// the printed figures exactly
type domesticShares struct {
	figures DomesticVAT
	gross   decimal.Decimal
	paid    decimal.Decimal
	done    DomesticVAT
}

// newDomesticShares shares figures, in PLN, over gross, in the invoice's
// currency, which its payments are in
func newDomesticShares(figures DomesticVAT, gross decimal.Decimal) *domesticShares {
	return &domesticShares{figures: figures, gross: gross}
}

// full reports a sale paid in full
func (d *domesticShares) full() bool { return !d.paid.LessThan(d.gross) }

// pay books a payment of amount on date as a portion of cause
func (d *domesticShares) pay(date Date, amount decimal.Decimal, cause string) VATPortion {
	d.paid = decimal.Min(d.paid.Add(amount), d.gross)
	upTo := d.figures.share(d.paid, d.gross)
	part := upTo.sub(d.done)
	d.done = upTo
	return VATPortion{TaxPoint: date, Period: date.Month(), Cause: cause, Amount: NewMoney(part.Net()), Rates: part.rates()}
}

// rest is the portion of what no payment took, on date for cause
func (d *domesticShares) rest(date Date, cause string) VATPortion {
	rest := d.figures.sub(d.done)
	d.done = d.figures
	return VATPortion{TaxPoint: date, Period: date.Month(), Cause: cause, Amount: NewMoney(rest.Net()), Rates: rest.rates()}
}

// domesticPortions are the VAT portions of a domestic sale. On accrual each
// payment before the month of completion is taxed on receipt for its share
// of the gross (art. 19a ust. 8), the rest at completion; a payment in the
// month of completion or after it is part of the rest. Under the cash
// method (the settings of the service-end month) each payment is taxed on
// receipt (art. 21 ust. 1 pkt 1); for a buyer not registered as a czynny VAT
// payer what is unpaid on day 180 is taxed then, and later payments add
// nothing (pkt 2)
func (l *Ledger) domesticPortions(s Sale) []VATPortion {
	end := s.RevenueDate()
	shares := newDomesticShares(l.bookingFigures(s))
	var out []VATPortion
	if !l.domesticCash(s) {
		for _, p := range s.grossPayments() {
			if p.Date.Month() == end.Month() || !p.Date.Before(end) || shares.full() {
				break
			}
			out = append(out, shares.pay(p.Date, p.Amount, VATCausePayment))
		}
		if rest := shares.rest(end, "completion"); !rest.Amount.IsZero() || len(rest.Rates) > 0 || len(out) == 0 {
			out = append(out, rest)
		}
		return out
	}
	deadline, capped := l.cashDeadline(s)
	late := false
	for _, p := range s.grossPayments() {
		if shares.full() {
			break
		}
		if capped && p.Date.After(deadline) {
			late = late || l.inBooks(p.Date.Month())
			continue
		}
		out = append(out, shares.pay(p.Date, p.Amount, VATCausePayment))
	}
	// day 180 never opens a month: it waits until the books reach it, or a
	// payment in the books comes after it
	dm := deadline.Month()
	if capped && !shares.full() && (late || (l.inBooks(dm) && !l.lastOpen().Before(dm))) {
		out = append(out, shares.rest(deadline, VATCauseCap))
	}
	return out
}

// VATCash reports whether the books settle VAT by the cash method in month
// m: by its settings, or before the books by vat_cash_since
func (l *Ledger) VATCash(m Month) bool {
	method, _ := l.vatMethodFor(m)
	return method == VATCash
}

// domesticCash reports a domestic sale whose service ends in a month of the
// cash method: the VAT method of that month decides for the whole invoice,
// also after a resignation later
func (l *Ledger) domesticCash(s Sale) bool {
	return l.VATCash(s.Invoice.ServicePeriod.To.Month())
}

// cashDeadline is day 180 of a cash-method domestic sale (art. 21 ust. 1
// pkt 2), counting the day the service ends as day 1, and whether it
// applies: for a buyer the white list does not show as a czynny VAT payer
// for that day, or of whom no status is recorded (cashUnchecked)
func (l *Ledger) cashDeadline(s Sale) (Date, bool) {
	deadline := s.Invoice.ServicePeriod.To.AddDays(179)
	return deadline, s.BuyerStatus == nil || !s.BuyerStatus.Active()
}

// checkCashMarker notes a domestic invoice whose "metoda kasowa" (P_16)
// disagrees with the VAT method of its service-end month: its settings, or
// vat_cash_since before the books. The VAT follows the method; a month whose
// method aga does not know gets no note; the note never blocks. It is raised while that month is open, and
// for a closed one only while the sale has a VAT difference in a closed month
// (a settings edit moved filed VAT), so it stands beside that difference and
// goes with its korekta; a closed month carries no standing note
func (l *Ledger) checkCashMarker() {
	differs := map[string]bool{}
	for _, d := range l.diffs {
		if !d.FiledDomestic.Equal(d.CurrentDomestic) {
			differs[d.Invoice] = true
		}
	}
	for _, s := range l.Sales {
		if !s.Invoice.PolishVAT() {
			continue
		}
		m := s.Invoice.ServicePeriod.To.Month()
		method, ok := l.vatMethodFor(m)
		if !ok || (l.IsClosed(m) && !differs[s.Invoice.Number]) {
			continue
		}
		subject := i18n.M("invoice %s", s.Invoice.Number)
		_, inSettings := l.settingsFor(m)
		switch cash := method == VATCash; {
		case cash && !s.Invoice.CashMethod && !inSettings:
			l.problem(KindCashMarker, subject, m.String(),
				i18n.M("vat_cash_since %s in settings.json puts %s on the cash method, but the invoice is not marked \"metoda kasowa\" (P_16); the books tax its VAT as it is paid. If vat_cash_since is wrong, fix it in settings.json: the VAT months change. If the invoice is wrong, its buyer may deduct the VAT at the wrong time: correct it in the program that issued it", l.Settings.VATCashSince, m))
		case cash && !s.Invoice.CashMethod:
			l.problem(KindCashMarker, subject, m.String(),
				i18n.M("the settings of %s say vat_method cash, but the invoice is not marked \"metoda kasowa\" (P_16); the books tax its VAT as it is paid. If the settings are wrong, fix vat_method in settings.json: the VAT months change. If the invoice is wrong, its buyer may deduct the VAT at the wrong time: correct it in the program that issued it", m))
		case !cash && s.Invoice.CashMethod:
			l.problem(KindCashMarker, subject, m.String(),
				i18n.M("the invoice is marked \"metoda kasowa\" (P_16), but the settings of %s say vat_method %s; the books tax its VAT when the services end. If the settings are wrong, fix vat_method in settings.json: the VAT months change. If the invoice is wrong, its buyer may deduct the VAT at the wrong time: correct it in the program that issued it", m, method))
		}
	}
}

// pendingIn lists the portions of domestic sales issued by the end of m that
// become taxable after m
func (l *Ledger) pendingIn(m Month) []PendingVAT {
	out := []PendingVAT{}
	for _, s := range l.Sales {
		if !s.Invoice.PolishVAT() || m.LastDay().Before(s.Invoice.IssueDate) {
			continue
		}
		for _, p := range s.VAT {
			if m.Before(p.Period) {
				// the portion's amount is PLN, also on an invoice in another
				// currency
				out = append(out, PendingVAT{Invoice: s.Invoice.Number, Amount: p.Amount, Currency: "PLN", TaxPoint: p.TaxPoint, Cause: p.Cause})
			}
		}
	}
	return out
}

// domestic is a row's net and VAT per rate
func (r JPKRow) domestic() DomesticVAT {
	return DomesticVAT{r.K15.Decimal, r.K16.Decimal, r.K17.Decimal, r.K18.Decimal, r.K19.Decimal, r.K20.Decimal}
}

// setDomestic puts d into the row's fields
func (r *JPKRow) setDomestic(d DomesticVAT) {
	r.K15, r.K16, r.K17, r.K18, r.K19, r.K20 = NewMoney(d[0]), NewMoney(d[1]), NewMoney(d[2]), NewMoney(d[3]), NewMoney(d[4]), NewMoney(d[5])
}

// Domestic reports a row of a domestic sale, with K_15 to K_20 and no K_11
func (r JPKRow) Domestic() bool { return r.VATTreatment == VATDomestic }

// npRow is the JSON of a row of a service taxed abroad, exactly as every row
// was written before domestic sales existed
type npRow struct {
	Invoice      string `json:"invoice"`
	Corrects     string `json:"corrects,omitempty"`
	KSeFNumber   string `json:"ksef_number,omitempty"`
	Marker       string `json:"marker,omitempty"`
	BuyerCountry string `json:"buyer_country"`
	BuyerVATID   string `json:"buyer_vat_id"`
	BuyerName    string `json:"buyer_name"`
	IssueDate    Date   `json:"issue_date"`
	SaleDate     Date   `json:"sale_date"`
	TaxPoint     Date   `json:"tax_point"`
	Cause        string `json:"cause"`
	K11          Money  `json:"k_11"`
	K12          Money  `json:"k_12"`
	NP           string `json:"np,omitempty"`
}

// domesticRow is the JSON of a domestic sale's row: its treatment and K_15
// to K_20, without K_11 and K_12
type domesticRow struct {
	Invoice      string `json:"invoice"`
	Corrects     string `json:"corrects,omitempty"`
	KSeFNumber   string `json:"ksef_number,omitempty"`
	Marker       string `json:"marker,omitempty"`
	BuyerCountry string `json:"buyer_country"`
	BuyerVATID   string `json:"buyer_vat_id"`
	BuyerName    string `json:"buyer_name"`
	IssueDate    Date   `json:"issue_date"`
	SaleDate     Date   `json:"sale_date"`
	TaxPoint     Date   `json:"tax_point"`
	Cause        string `json:"cause"`
	VATTreatment string `json:"vat_treatment"`
	K15          Money  `json:"k_15,omitzero"`
	K16          Money  `json:"k_16,omitzero"`
	K17          Money  `json:"k_17,omitzero"`
	K18          Money  `json:"k_18,omitzero"`
	K19          Money  `json:"k_19,omitzero"`
	K20          Money  `json:"k_20,omitzero"`
}

// MarshalJSON writes an np row exactly as rows were always written, and a
// domestic row with its own fields
func (r JPKRow) MarshalJSON() ([]byte, error) {
	if !r.Domestic() {
		return json.Marshal(npRow{Invoice: r.Invoice, Corrects: r.Corrects, KSeFNumber: r.KSeFNumber, Marker: r.Marker,
			BuyerCountry: r.BuyerCountry, BuyerVATID: r.BuyerVATID, BuyerName: r.BuyerName, IssueDate: r.IssueDate,
			SaleDate: r.SaleDate, TaxPoint: r.TaxPoint, Cause: r.Cause, K11: r.K11, K12: r.K12, NP: r.NP})
	}
	return json.Marshal(domesticRow{Invoice: r.Invoice, Corrects: r.Corrects, KSeFNumber: r.KSeFNumber, Marker: r.Marker,
		BuyerCountry: r.BuyerCountry, BuyerVATID: r.BuyerVATID, BuyerName: r.BuyerName, IssueDate: r.IssueDate,
		SaleDate: r.SaleDate, TaxPoint: r.TaxPoint, Cause: r.Cause, VATTreatment: r.VATTreatment,
		K15: r.K15, K16: r.K16, K17: r.K17, K18: r.K18, K19: r.K19, K20: r.K20})
}

// domesticIn is the net and VAT per rate of the sale's portions, and of
// its corrections', in month m
func (s Sale) domesticIn(m Month) DomesticVAT {
	var d DomesticVAT
	for _, p := range s.VAT {
		if p.Period == m && len(p.Rates) > 0 {
			d = d.add(domesticOf(p.Rates))
		}
	}
	for _, b := range s.Corrections {
		if b.VAT != nil && b.VAT.Period == m && len(b.VAT.Rates) > 0 {
			d = d.add(domesticOf(b.VAT.Rates))
		}
	}
	return d
}

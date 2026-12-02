package books

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
	"golang.org/x/text/unicode/norm"
)

// SchemaPurchaseInvoice is the schema of a purchase invoice input
const SchemaPurchaseInvoice = "purchase-invoice/v1"

// VAT rates a purchase can be self-assessed at; the default is 23
var purchaseVATRates = map[string]decimal.Decimal{
	"23": decimal.RequireFromString("0.23"),
	"8":  decimal.RequireFromString("0.08"),
	"5":  decimal.RequireFromString("0.05"),
	"0":  decimal.Zero,
}

// DefaultPurchaseVATRate is the rate of a purchase that names none
const DefaultPurchaseVATRate = "23"

// euCountries are the EU member states by ISO country code, with the prefix of
// their VAT IDs (Greece uses EL)
var euCountries = map[string]string{
	"AT": "AT", "BE": "BE", "BG": "BG", "CY": "CY", "CZ": "CZ", "DE": "DE", "DK": "DK",
	"EE": "EE", "GR": "EL", "ES": "ES", "FI": "FI", "FR": "FR", "HR": "HR", "HU": "HU",
	"IE": "IE", "IT": "IT", "LT": "LT", "LU": "LU", "LV": "LV", "MT": "MT", "NL": "NL",
	"PL": "PL", "PT": "PT", "RO": "RO", "SE": "SE", "SI": "SI", "SK": "SK",
}

// IsEUCountry reports whether an ISO country code is an EU member state
func IsEUCountry(country string) bool {
	_, ok := euCountries[country]
	return ok
}

// Supplier is the seller on a purchase invoice
type Supplier struct {
	Name    string `json:"name"`
	Country string `json:"country"`
	// VATID is the supplier's VAT ID as printed, with its country prefix;
	// required for an EU supplier
	VATID   string `json:"vat_id"`
	Address string `json:"address,omitempty"`
}

// DocumentPayment is a payment printed on a purchase document, such as a
// receipt that says it was paid by card
type DocumentPayment struct {
	Date   Date  `json:"date"`
	Amount Money `json:"amount"`
}

// PurchaseInvoice is purchase-invoice/v1: the facts printed on an invoice
// for a service bought from abroad, as produced by an external parser, plus
// whether its VAT is deductible and at which rate it is self-assessed
type PurchaseInvoice struct {
	Schema    string `json:"schema"`
	Number    string `json:"number"`
	IssueDate Date   `json:"issue_date"`
	// ReceivedDate is when the invoice reached the buyer; absent means the
	// issue date
	ReceivedDate  *Date             `json:"received_date,omitempty"`
	ServicePeriod Period            `json:"service_period"`
	Currency      string            `json:"currency"`
	Supplier      Supplier          `json:"supplier"`
	Items         []InvoiceItem     `json:"items"`
	NetTotal      Money             `json:"net_total"`
	VATTreatment  string            `json:"vat_treatment"`
	Payments      []DocumentPayment `json:"payments,omitempty"`
	// Deductible is whether the self-assessed VAT is deducted; absent means
	// yes
	Deductible *bool `json:"deductible,omitempty"`
	// VATRate is the Polish rate the VAT is self-assessed at: 23, 8, 5 or 0;
	// absent means 23
	VATRate string `json:"vat_rate,omitempty"`
	Source  Source `json:"source"`
}

func (PurchaseInvoice) schemaName() string { return SchemaPurchaseInvoice }

// Received returns the date the invoice reached the buyer
func (p PurchaseInvoice) Received() Date {
	if p.ReceivedDate != nil {
		return *p.ReceivedDate
	}
	return p.IssueDate
}

// IsDeductible reports whether the self-assessed VAT is deducted
func (p PurchaseInvoice) IsDeductible() bool { return p.Deductible == nil || *p.Deductible }

// Rate returns the self-assessed VAT rate, "23" when none is given
func (p PurchaseInvoice) Rate() string {
	if p.VATRate == "" {
		return DefaultPurchaseVATRate
	}
	return p.VATRate
}

// VATFraction returns the self-assessed VAT rate as a fraction
func (p PurchaseInvoice) VATFraction() decimal.Decimal { return purchaseVATRates[p.Rate()] }

// FromEU reports whether the supplier is in another EU member state
func (p PurchaseInvoice) FromEU() bool { return IsEUCountry(p.Supplier.Country) }

// ID identifies a purchase: two suppliers can use the same invoice number
func (p PurchaseInvoice) ID() string { return PurchaseID(p.Supplier.Name, p.Number) }

// PurchaseID returns the id of supplier's invoice number, also the stem of its
// input file names
func PurchaseID(supplier, number string) string {
	return Slug(supplier) + "--" + FileStem(number)
}

var slugUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

// Slug maps a name to lowercase ASCII letters, digits and dashes, dropping
// diacritics: "Łódź Soft sp. z o.o." becomes "lodz-soft-sp-z-o-o"
func Slug(name string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(name) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue // a combining mark left by NFD
		case r == 'ł' || r == 'Ł':
			r = 'l' // ł has no decomposition
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Trim(slugUnsafe.ReplaceAllString(b.String(), "-"), "-")
}

// subject names the purchase in problems
func (p PurchaseInvoice) subject() i18n.Msg {
	return i18n.M("purchase %s from %s", p.Number, p.Supplier.Name)
}

// Validate checks the purchase on its own; checks against payments and the
// books happen in replay
func (inv PurchaseInvoice) Validate() []Problem {
	p := problems{subject: inv.subject()}
	if inv.Number == "" {
		p.subject = "purchase"
		p.add(KindInvalidInput, i18n.M("number is required"))
	}
	if inv.IssueDate.IsZero() {
		p.add(KindInvalidInput, i18n.M("issue_date is required"))
	} else if inv.ReceivedDate != nil && inv.ReceivedDate.Before(inv.IssueDate) {
		p.add(KindInvalidInput, i18n.M("received_date %s is before issue_date %s", *inv.ReceivedDate, inv.IssueDate))
	}
	if inv.ServicePeriod.From.IsZero() || inv.ServicePeriod.To.IsZero() {
		p.add(KindInvalidInput, i18n.M("service_period.from and service_period.to are required"))
	} else if inv.ServicePeriod.To.Before(inv.ServicePeriod.From) {
		p.add(KindInvalidInput, i18n.M("service_period ends (%s) before it starts (%s)", inv.ServicePeriod.To, inv.ServicePeriod.From))
	}
	if !currencyPattern.MatchString(inv.Currency) {
		p.add(KindInvalidInput, i18n.M("currency %q is not a 3-letter code", inv.Currency))
	}
	inv.validateSupplier(&p)
	inv.validateTotals(&p)
	if inv.VATTreatment != VATReverseCharge {
		p.add(KindInvalidInput, i18n.M("vat_treatment %q is not supported, expected %q", inv.VATTreatment, VATReverseCharge))
	}
	if _, ok := purchaseVATRates[inv.Rate()]; !ok {
		p.add(KindInvalidInput, i18n.M("vat_rate %q is not one of 23, 8, 5, 0", inv.VATRate))
	}
	paid := decimal.Zero
	for i, pay := range inv.Payments {
		if pay.Date.IsZero() {
			p.add(KindInvalidInput, i18n.M("payments[%d].date is required", i))
		}
		if !pay.Amount.IsPositive() {
			p.add(KindInvalidInput, i18n.M("payments[%d].amount must be positive", i))
		}
		paid = paid.Add(pay.Amount.Decimal)
	}
	if paid.GreaterThan(inv.NetTotal.Decimal) && inv.NetTotal.IsPositive() {
		p.add(KindOverpayment, i18n.M("payments total %s, more than net_total %s", paid.StringFixed(2), inv.NetTotal.StringFixed(2)))
	}
	if inv.Source.File == "" || !sha256Pattern.MatchString(inv.Source.SHA256) {
		p.add(KindInvalidInput, i18n.M("source.file and a lowercase hex source.sha256 are required"))
	}
	return p.list
}

func (inv PurchaseInvoice) validateSupplier(p *problems) {
	s := inv.Supplier
	if s.Name == "" {
		p.add(KindInvalidInput, i18n.M("supplier.name is required"))
	} else if Slug(s.Name) == "" {
		p.add(KindInvalidInput, i18n.M("supplier.name %q has no letters or digits for a file name", s.Name))
	}
	if !countryPattern.MatchString(s.Country) {
		p.add(KindInvalidInput, i18n.M("supplier.country %q is not a 2-letter code", s.Country))
		return
	}
	if s.Country == "PL" {
		p.add(KindInvalidInput, i18n.M("a Polish supplier's invoice is a %s document", SchemaDomesticPurchase))
		return
	}
	if prefix, eu := euCountries[s.Country]; eu {
		if !strings.HasPrefix(s.VATID, prefix) || len(s.VATID) <= len(prefix) {
			p.add(KindInvalidInput, i18n.M("supplier.vat_id %q must start with %s: an EU supplier needs its VAT ID", s.VATID, prefix))
		}
	}
}

// validateTotals is the sale rule, except that a line may be negative (a
// discount); the total must still be positive
func (inv PurchaseInvoice) validateTotals(p *problems) {
	if len(inv.Items) == 0 {
		p.add(KindInvalidInput, i18n.M("at least one item is required"))
		return
	}
	sum := decimal.Zero
	for i, item := range inv.Items {
		if item.Name == "" {
			p.add(KindInvalidInput, i18n.M("items[%d].name is required", i))
		}
		if !item.Quantity.IsPositive() {
			p.add(KindInvalidInput, i18n.M("items[%d].quantity must be positive", i))
		}
		if item.NetPrice.IsZero() {
			p.add(KindInvalidInput, i18n.M("items[%d].net_price must not be zero", i))
		}
		sum = sum.Add(RoundGrosze(item.Quantity.Mul(item.NetPrice.Decimal)))
	}
	if !sum.Equal(inv.NetTotal.Decimal) {
		p.add(KindInvalidInput, i18n.M("net_total %s does not match the items (%s)", inv.NetTotal.StringFixed(2), sum.StringFixed(2)))
	}
	if !inv.NetTotal.IsPositive() {
		p.add(KindInvalidInput, i18n.M("net_total must be positive"))
	}
}

// StoredPurchase is an imported purchase with the metadata aga wrote next to
// it
type StoredPurchase struct {
	Invoice PurchaseInvoice
	Meta    ImportMeta
	Path    string
}

// PurchasePath returns the purchase document path for id, stored under the
// year of its issue date
func PurchasePath(year int, id string) string {
	return fmt.Sprintf("inputs/purchases/%d/%s.json", year, id)
}

// PurchaseMetaPath returns the import metadata path for id
func PurchaseMetaPath(year int, id string) string {
	return fmt.Sprintf("inputs/purchases/%d/%s.meta.json", year, id)
}

// Purchase is a purchase as replay sees it: the stored facts joined with
// everything recorded about it
type Purchase struct {
	Invoice PurchaseInvoice
	Meta    ImportMeta
	ID      string
	// Payments are the document's payments or, when it lists none, the ones
	// recorded with books pay, in date order
	Payments []DocumentPayment
	Paid     Money
	// Portions are the amounts taxable on each tax point
	Portions []PurchasePortion
}

// causes of a purchase tax point
const (
	CausePayment    = "payment"
	CauseCompletion = "completion"
)

// PurchasePortion is the part of a purchase taxable on one tax point: a
// payment made before the service is completed (art. 19a ust. 8), or the
// unpaid rest when it is completed (art. 19a ust. 1, 3)
type PurchasePortion struct {
	TaxPoint Date   `json:"tax_point"`
	Period   Month  `json:"period"`
	Cause    string `json:"cause"`
	Amount   Money  `json:"amount"` // in the purchase currency
	// Rate, NetPLN and VAT are set once a rate is available for the tax point
	Rate   *FXRate `json:"rate,omitempty"`
	NetPLN *Money  `json:"net_pln,omitempty"`
	VAT    *Money  `json:"vat,omitempty"`
}

// purchasePortions splits a purchase by tax point: each payment up to the
// service end is taxable on its date, as far as it covers the unpaid amount;
// the rest is taxable at the service end; later payments change nothing
func purchasePortions(p Purchase) []PurchasePortion {
	end := p.Invoice.ServicePeriod.To
	unpaid := p.Invoice.NetTotal.Decimal
	var out []PurchasePortion
	for _, pay := range p.Payments {
		if !unpaid.IsPositive() || pay.Date.After(end) {
			break
		}
		amount := decimal.Min(pay.Amount.Decimal, unpaid)
		out = append(out, PurchasePortion{TaxPoint: pay.Date, Period: pay.Date.Month(), Cause: CausePayment, Amount: NewMoney(amount)})
		unpaid = unpaid.Sub(amount)
	}
	if unpaid.IsPositive() {
		out = append(out, PurchasePortion{TaxPoint: end, Period: end.Month(), Cause: CauseCompletion, Amount: NewMoney(unpaid)})
	}
	return out
}

// TaxPoints returns the portions the document's own payments give, as shown
// before importing it; payments recorded later with books pay can move the
// unpaid rest
func (p PurchaseInvoice) TaxPoints() []PurchasePortion {
	pays := append([]DocumentPayment(nil), p.Payments...)
	sort.SliceStable(pays, func(a, b int) bool { return pays[a].Date.Before(pays[b].Date) })
	return purchasePortions(Purchase{Invoice: p, Payments: pays})
}

// longerThanYear reports whether a service period runs longer than a year
// (2026-09-03..2027-09-02 is a year), where art. 19a ust. 3 would split an
// unpaid rest by tax year
func longerThanYear(p Period) bool {
	return p.To.After(Date{p.From.Time().AddDate(1, 0, -1)})
}

// splitPurchases computes every purchase's portions; an unpaid rest of a
// service longer than a year is not supported
func (l *Ledger) splitPurchases() {
	for i := range l.Purchases {
		p := &l.Purchases[i]
		p.Portions = purchasePortions(*p)
		if n := len(p.Portions); n > 0 && p.Portions[n-1].Cause == CauseCompletion && longerThanYear(p.Invoice.ServicePeriod) {
			l.problem(KindInvalidInput, p.Invoice.subject(), "", i18n.M("unpaid services longer than a year are not supported yet"))
			p.Portions = p.Portions[:n-1]
		}
	}
}

// convertPurchase converts the portions in open months to PLN and computes
// their VAT
func (l *Ledger) convertPurchase(p *Purchase, fx []FXRates) {
	for i := range p.Portions {
		pt := &p.Portions[i]
		// as for sales: beyond the open months not due yet, before the
		// books start settled by the bookkeeping kept before
		if l.lastOpen().Before(pt.Period) || !l.inBooks(pt.Period) {
			continue
		}
		rate, prob := l.rate(fx, p.Invoice.Currency, pt.TaxPoint, pt.Period)
		if prob != nil {
			continue
		}
		net := toPLN(pt.Amount, rate)
		vat := NewMoney(RoundGrosze(net.Mul(p.Invoice.VATFraction())))
		pt.Rate, pt.NetPLN, pt.VAT = &rate, &net, &vat
	}
}

// joinPurchases builds the ledger's foreign purchases from the stored ones
func (l *Ledger) joinPurchases(in Inputs) {
	seen := map[string]bool{}
	for _, stored := range in.Purchases {
		inv := stored.Invoice
		id := inv.ID()
		if seen[id] {
			l.problem(KindDuplicateInvoice, inv.subject(), "", i18n.M("imported more than once"))
			continue
		}
		seen[id] = true
		l.Purchases = append(l.Purchases, Purchase{
			Invoice:  inv,
			Meta:     stored.Meta,
			ID:       id,
			Payments: append([]DocumentPayment(nil), inv.Payments...),
		})
	}
	sort.Slice(l.Purchases, func(a, b int) bool { return l.Purchases[a].ID < l.Purchases[b].ID })
}

// payable is what joining recorded payments needs of either kind of purchase
type payable struct {
	subject    i18n.Msg
	currency   string
	onDocument bool            // the document lists its payments
	total      decimal.Decimal // the amount payments are checked against
	payments   *[]DocumentPayment
	paid       *Money
}

// payables indexes both kinds of purchase by id; call it after the slices
// are sorted, since it points into them
func (l *Ledger) payables() map[string]payable {
	out := map[string]payable{}
	for i := range l.Purchases {
		p := &l.Purchases[i]
		out[p.ID] = payable{p.Invoice.subject(), p.Invoice.Currency, len(p.Invoice.Payments) > 0, p.Invoice.NetTotal.Decimal, &p.Payments, &p.Paid}
	}
	for i := range l.DomesticPurchases {
		p := &l.DomesticPurchases[i]
		out[p.ID] = payable{p.Invoice.subject(), p.Invoice.Currency, len(p.Invoice.Payments) > 0, p.Invoice.GrossTotal.Decimal, &p.Payments, &p.Paid}
	}
	return out
}

// joinPurchasePayments adds the payments recorded with books pay to either
// kind of purchase, in date order after the document's own
func (l *Ledger) joinPurchasePayments(in Inputs) {
	byID := l.payables()
	recorded := map[string][]Payment{}
	for _, p := range in.Payments {
		if !p.ForPurchase() {
			continue
		}
		id := PurchaseID(p.Supplier, p.Invoice)
		pur, ok := byID[id]
		if !ok {
			l.problem(KindUnknownInvoice, i18n.M("payment %s", p.Date), "", i18n.M("refers to unknown purchase %s from %s", p.Invoice, p.Supplier))
			continue
		}
		if p.Currency != pur.currency {
			l.problem(KindPaymentCurrency, pur.subject, "", i18n.M("payment of %s is in %s, the invoice in %s", p.Date, p.Currency, pur.currency))
			continue
		}
		if pur.onDocument {
			l.problem(KindInvalidInput, pur.subject, "",
				i18n.M("payment of %s recorded with books pay, but the document already lists its payments; re-import the document with --replace to change them", p.Date))
			continue
		}
		recorded[id] = append(recorded[id], p)
	}

	for id, pur := range byID {
		list := recorded[id]
		sort.Slice(list, func(a, b int) bool {
			if list[a].Date != list[b].Date {
				return list[a].Date.Before(list[b].Date)
			}
			return list[a].Seq < list[b].Seq
		})
		for _, p := range list {
			*pur.payments = append(*pur.payments, DocumentPayment{Date: p.Date, Amount: p.Amount})
		}
		sort.SliceStable(*pur.payments, func(a, b int) bool { return (*pur.payments)[a].Date.Before((*pur.payments)[b].Date) })
		paid := decimal.Zero
		for _, p := range *pur.payments {
			paid = paid.Add(p.Amount.Decimal)
		}
		*pur.paid = NewMoney(paid)
		// overpaid documents are reported by Validate
		if len(list) > 0 && paid.GreaterThan(pur.total) {
			l.problem(KindOverpayment, pur.subject, "", i18n.M("paid %s, invoice total %s", paid.StringFixed(2), pur.total.StringFixed(2)))
		}
	}
}

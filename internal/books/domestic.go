package books

import (
	"encoding/json"
	"regexp"
	"sort"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"

	"github.com/shopspring/decimal"
)

// SchemaDomesticPurchase is the schema of a Polish purchase invoice input
const SchemaDomesticPurchase = "domestic-purchase/v1"

// VAT rates a domestic purchase line can carry; zw (exempt) and np (not
// taxable in Poland) carry no VAT
var domesticVATRates = map[string]decimal.Decimal{
	"23": decimal.RequireFromString("0.23"),
	"8":  decimal.RequireFromString("0.08"),
	"5":  decimal.RequireFromString("0.05"),
	"0":  decimal.Zero,
	"zw": decimal.Zero,
	"np": decimal.Zero,
}

// rates a deduction can come from
var deductibleRates = map[string]bool{"23": true, "8": true, "5": true}

// rates a KSeF invoice can carry that aga does not support
var unsupportedRates = map[string]bool{"oo": true, "np I": true, "np II": true}

// how much of a line's VAT is deducted
const (
	DeductFull = "full"
	DeductHalf = "half" // mixed-use vehicle costs, art. 86a
	DeductNone = "none"
)

// DomesticSupplier is the seller on a Polish purchase invoice
type DomesticSupplier struct {
	Name    string `json:"name"`
	NIP     string `json:"nip"`
	Address string `json:"address,omitempty"`
}

// CorrectedDoc names the invoice a correction invoice corrects
type CorrectedDoc struct {
	Number    string `json:"number"`
	IssueDate Date   `json:"issue_date"`
}

// PrintedPLN are the PLN figures printed on a foreign-currency invoice
// (art. 106e ust. 11)
type PrintedPLN struct {
	Rate     Fraction `json:"rate"`
	VATTotal Money    `json:"vat_total"`
}

// PurchaseLine is a line of a domestic purchase invoice. Quantity, unit and
// net price are informational: invoices priced gross often have no exact
// unit net price.
type PurchaseLine struct {
	Name     string    `json:"name"`
	Quantity *Fraction `json:"quantity,omitempty"`
	Unit     string    `json:"unit,omitempty"`
	NetPrice *Money    `json:"net_price,omitempty"`
	Net      Money     `json:"net"`
	VATRate  string    `json:"vat_rate"`
	VAT      Money     `json:"vat"`
	// Deduction is full (absent), half or none
	Deduction string `json:"deduction,omitempty"`
	// FixedAsset puts the line in K_40/K_41
	FixedAsset bool `json:"fixed_asset,omitempty"`
}

// Deduct returns the line's deduction, full when none is given
func (l PurchaseLine) Deduct() string {
	if l.Deduction == "" {
		return DeductFull
	}
	return l.Deduction
}

// Deductible reports whether the line carries VAT that can be deducted (a
// 23, 8 or 5 line), so that its deduction and fixed-asset mark matter
func (l PurchaseLine) Deductible() bool {
	return deductibleRates[l.VATRate]
}

// DomesticPurchase is domestic-purchase/v1: the facts printed on an
// invoice from a Polish supplier, plus how much of each line is deducted
type DomesticPurchase struct {
	Schema    string `json:"schema"`
	Number    string `json:"number"`
	IssueDate Date   `json:"issue_date"`
	// SaleDate is the delivery date (the supplier's tax point); absent means
	// the issue date
	SaleDate *Date `json:"sale_date,omitempty"`
	// ReceivedDate is when the invoice reached the buyer; for a KSeF invoice
	// the date of its KSeF number. Absent means that date, else the issue date.
	ReceivedDate *Date            `json:"received_date,omitempty"`
	KSeFNumber   string           `json:"ksef_number,omitempty"`
	Currency     string           `json:"currency"`
	Supplier     DomesticSupplier `json:"supplier"`
	// CashMethod is the supplier's "metoda kasowa" marker
	CashMethod bool              `json:"cash_method,omitempty"`
	Corrects   *CorrectedDoc     `json:"corrects,omitempty"`
	Lines      []PurchaseLine    `json:"lines"`
	NetTotal   Money             `json:"net_total"`
	VATTotal   Money             `json:"vat_total"`
	GrossTotal Money             `json:"gross_total"`
	Payments   []DocumentPayment `json:"payments,omitempty"`
	// DeductIn moves the deduction up to 3 months after the earliest month
	DeductIn *Month      `json:"deduct_in,omitempty"`
	PLN      *PrintedPLN `json:"pln,omitempty"`
	Source   Source      `json:"source"`
}

func (DomesticPurchase) schemaName() string { return SchemaDomesticPurchase }

// ID identifies the purchase, the same way as a foreign one
func (p DomesticPurchase) ID() string { return PurchaseID(p.Supplier.Name, p.Number) }

// Sale returns the delivery date
func (p DomesticPurchase) Sale() Date {
	if p.SaleDate != nil {
		return *p.SaleDate
	}
	return p.IssueDate
}

// Received returns the date the invoice reached the buyer
func (p DomesticPurchase) Received() Date {
	if p.ReceivedDate != nil {
		return *p.ReceivedDate
	}
	if d, ok := ksefDate(p.KSeFNumber); ok {
		return d
	}
	return p.IssueDate
}

// IsCorrection reports whether the document is a correction invoice
func (p DomesticPurchase) IsCorrection() bool { return p.Corrects != nil }

func (p DomesticPurchase) subject() i18n.Msg {
	return i18n.M("purchase %s from %s", p.Number, p.Supplier.Name)
}

// ksefPattern is a KSeF number: the issuer's NIP, the date it was assigned,
// a hex id and a checksum
var ksefPattern = regexp.MustCompile(`^(\d{10})-(\d{8})-([0-9A-F]{12})-([0-9A-F]{2})$`)

// IsKSeFNumber reports whether s is written as a KSeF number
func IsKSeFNumber(s string) bool { return ksefPattern.MatchString(s) }

// ksefDate returns the date embedded in a KSeF number
func ksefDate(number string) (Date, bool) {
	m := ksefPattern.FindStringSubmatch(number)
	if m == nil {
		return Date{}, false
	}
	d, err := ParseDate(m[2][:4] + "-" + m[2][4:6] + "-" + m[2][6:])
	return d, err == nil
}

// Validate checks the purchase on its own; the taxpayer NIP, the deduction
// month and payments recorded with books pay are checked in replay
func (inv DomesticPurchase) Validate() []Problem {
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
	if !currencyPattern.MatchString(inv.Currency) {
		p.add(KindInvalidInput, i18n.M("currency %q is not a 3-letter code", inv.Currency))
	}
	inv.validateSupplier(&p)
	inv.validateKSeF(&p)
	inv.validateLines(&p)
	switch {
	case inv.Currency == "PLN" && inv.PLN != nil:
		p.add(KindInvalidInput, i18n.M("pln is only for a foreign-currency invoice"))
	case inv.Currency != "PLN" && (inv.PLN == nil || !inv.PLN.Rate.IsPositive()):
		p.add(KindInvalidInput, i18n.M("a %s invoice needs pln.rate and pln.vat_total as printed on it", inv.Currency))
	}
	if inv.Corrects != nil {
		if inv.Corrects.Number == "" || inv.Corrects.IssueDate.IsZero() {
			p.add(KindInvalidInput, i18n.M("corrects.number and corrects.issue_date are required"))
		}
		if len(inv.Payments) > 0 {
			p.add(KindInvalidInput, i18n.M("a correction invoice cannot list payments"))
		}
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
	if inv.GrossTotal.IsPositive() && paid.GreaterThan(inv.GrossTotal.Decimal) {
		p.add(KindOverpayment, i18n.M("payments total %s, more than gross_total %s", paid.StringFixed(2), inv.GrossTotal.StringFixed(2)))
	}
	if inv.Source.File == "" || !sha256Pattern.MatchString(inv.Source.SHA256) {
		p.add(KindInvalidInput, i18n.M("source.file and a lowercase hex source.sha256 are required"))
	}
	return p.list
}

func (inv DomesticPurchase) validateSupplier(p *problems) {
	s := inv.Supplier
	if s.Name == "" {
		p.add(KindInvalidInput, i18n.M("supplier.name is required"))
	} else if Slug(s.Name) == "" {
		p.add(KindInvalidInput, i18n.M("supplier.name %q has no letters or digits for a file name", s.Name))
	}
	if _, err := nip.Validate(s.NIP); err != nil {
		p.add(KindInvalidInput, i18n.M("supplier.nip: %v", err))
	}
}

func (inv DomesticPurchase) validateKSeF(p *problems) {
	if inv.KSeFNumber == "" {
		return
	}
	m := ksefPattern.FindStringSubmatch(inv.KSeFNumber)
	if m == nil {
		p.add(KindInvalidInput, i18n.M("ksef_number %q is not a KSeF number (NIP-YYYYMMDD-XXXXXXXXXXXX-XX)", inv.KSeFNumber))
		return
	}
	if supplier, err := nip.Validate(inv.Supplier.NIP); err == nil && m[1] != supplier {
		p.add(KindInvalidInput, i18n.M("ksef_number %s was not issued by the supplier NIP %s", inv.KSeFNumber, supplier))
	}
	d, ok := ksefDate(inv.KSeFNumber)
	if !ok {
		p.add(KindInvalidInput, i18n.M("ksef_number %q has no valid date", inv.KSeFNumber))
		return
	}
	if inv.ReceivedDate != nil && *inv.ReceivedDate != d {
		p.add(KindInvalidInput, i18n.M("received_date %s differs from the date of the KSeF number %s: a KSeF invoice is received when its number is assigned (art. 106na ust. 3)", *inv.ReceivedDate, d))
	}
}

func (inv DomesticPurchase) validateLines(p *problems) {
	if len(inv.Lines) == 0 {
		p.add(KindInvalidInput, i18n.M("at least one line is required"))
		return
	}
	net, vat := decimal.Zero, decimal.Zero
	netByRate, vatByRate := map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	for i, l := range inv.Lines {
		if l.Name == "" {
			p.add(KindInvalidInput, i18n.M("lines[%d].name is required", i))
		}
		rate, ok := domesticVATRates[l.VATRate]
		switch {
		case unsupportedRates[l.VATRate]:
			p.add(KindInvalidInput, i18n.M("lines[%d].vat_rate %q is not supported: domestic reverse charge and services taxed abroad are out of scope", i, l.VATRate))
			continue
		case !ok:
			p.add(KindInvalidInput, i18n.M("lines[%d].vat_rate %q is not one of 23, 8, 5, 0, zw, np", i, l.VATRate))
			continue
		}
		if rate.IsZero() && !l.VAT.IsZero() {
			p.add(KindInvalidInput, i18n.M("lines[%d] at %s carries VAT %s", i, l.VATRate, l.VAT.StringFixed(2)))
		}
		switch l.Deduct() {
		case DeductFull, DeductHalf, DeductNone:
		default:
			p.add(KindInvalidInput, i18n.M("lines[%d].deduction %q is not one of full, half, none", i, l.Deduction))
		}
		if !deductibleRates[l.VATRate] && (l.Deduct() == DeductHalf || l.FixedAsset) {
			p.add(KindInvalidInput, i18n.M("lines[%d] at %s has no VAT to deduct: half and fixed_asset need a 23, 8 or 5 line", i, l.VATRate))
		}
		if !inv.IsCorrection() && l.Net.IsNegative() && l.VAT.IsPositive() {
			p.add(KindInvalidInput, i18n.M("lines[%d] has a negative net and a positive VAT", i))
		}
		net, vat = net.Add(l.Net.Decimal), vat.Add(l.VAT.Decimal)
		netByRate[l.VATRate] = netByRate[l.VATRate].Add(l.Net.Decimal)
		vatByRate[l.VATRate] = vatByRate[l.VATRate].Add(l.VAT.Decimal)
	}
	var rates []string
	for r := range netByRate {
		rates = append(rates, r)
	}
	sort.Strings(rates)
	for _, r := range rates {
		want := RoundGrosze(netByRate[r].Mul(domesticVATRates[r]))
		if vatByRate[r].Sub(want).Abs().GreaterThan(decimal.RequireFromString("0.01")) {
			p.add(KindInvalidInput, i18n.M("VAT at %s%% is %s, but the net %s gives %s", r, vatByRate[r].StringFixed(2), netByRate[r].StringFixed(2), want.StringFixed(2)))
		}
	}
	if !net.Equal(inv.NetTotal.Decimal) {
		p.add(KindInvalidInput, i18n.M("net_total %s does not match the lines (%s)", inv.NetTotal.StringFixed(2), net.StringFixed(2)))
	}
	if !vat.Equal(inv.VATTotal.Decimal) {
		p.add(KindInvalidInput, i18n.M("vat_total %s does not match the lines (%s)", inv.VATTotal.StringFixed(2), vat.StringFixed(2)))
	}
	if !inv.NetTotal.Add(inv.VATTotal.Decimal).Equal(inv.GrossTotal.Decimal) {
		p.add(KindInvalidInput, i18n.M("gross_total %s is not net_total plus vat_total", inv.GrossTotal.StringFixed(2)))
	}
	if !inv.IsCorrection() && !inv.GrossTotal.IsPositive() {
		p.add(KindInvalidInput, i18n.M("gross_total must be positive"))
	}
}

// StoredDomesticPurchase is an imported domestic purchase with the metadata
// aga wrote next to it
type StoredDomesticPurchase struct {
	Invoice DomesticPurchase
	Meta    ImportMeta
	Path    string
}

// DomesticBuy is a domestic purchase as replay sees it
type DomesticBuy struct {
	Invoice DomesticPurchase
	Meta    ImportMeta
	ID      string
	// Payments are the document's payments or, when it lists none, the ones
	// recorded with books pay, in date order; gross amounts
	Payments []DocumentPayment
	Paid     Money
	// Corrects is the id of the purchase a correction invoice corrects, when
	// it is in the books
	Corrects string
	// Portions are the months the VAT is deducted in, within the books
	Portions []DeductionPortion
}

// purchaseSchema returns the schema a purchase document declares
func purchaseSchema(data []byte) string {
	var header struct {
		Schema string `json:"schema"`
	}
	_ = json.Unmarshal(data, &header)
	return header.Schema
}

// joinDomestic builds the ledger's domestic purchases; ids are unique across
// both kinds of purchase
func (l *Ledger) joinDomestic(in Inputs, taken map[string]bool) {
	var taxpayer string
	if l.Settings != nil {
		taxpayer, _ = nip.Validate(l.Settings.TaxpayerNIP)
	}
	for _, stored := range in.DomesticPurchases {
		inv := stored.Invoice
		id := inv.ID()
		if taken[id] {
			l.problem(KindDuplicateInvoice, inv.subject(), "", i18n.M("imported more than once"))
			continue
		}
		taken[id] = true
		if supplier, err := nip.Validate(inv.Supplier.NIP); err == nil && supplier == taxpayer {
			l.problem(KindInvalidInput, inv.subject(), "", i18n.M("the supplier NIP %s is your own NIP", supplier))
		}
		l.DomesticPurchases = append(l.DomesticPurchases, DomesticBuy{
			Invoice:  inv,
			Meta:     stored.Meta,
			ID:       id,
			Payments: append([]DocumentPayment(nil), inv.Payments...),
		})
	}
	sort.Slice(l.DomesticPurchases, func(a, b int) bool { return l.DomesticPurchases[a].ID < l.DomesticPurchases[b].ID })
}

// linkCorrections finds the original of each correction invoice. An
// original issued before the books start is not in them, and that is fine.
func (l *Ledger) linkCorrections() {
	ids := map[string]bool{}
	for _, d := range l.DomesticPurchases {
		ids[d.ID] = true
	}
	for i := range l.DomesticPurchases {
		d := &l.DomesticPurchases[i]
		c := d.Invoice.Corrects
		if c == nil {
			continue
		}
		original := PurchaseID(d.Invoice.Supplier.Name, c.Number)
		switch {
		case ids[original] && original != d.ID:
			d.Corrects = original
		case !c.IssueDate.IsZero() && !l.inBooks(c.IssueDate.Month()):
			// corrects an invoice from before the books start
		default:
			l.problem(KindUnknownInvoice, d.Invoice.subject(), "", i18n.M("corrects %s, which is not in the books", c.Number))
		}
	}
}

// causes of a deduction portion
const (
	DeductOnInvoice    = "invoice"
	DeductOnPayment    = "payment"
	DeductOnCorrection = "correction"
)

// DeductionPortion is the part of a domestic purchase deducted in one month:
// K_40/K_41 for fixed assets, K_42/K_43 for the rest
type DeductionPortion struct {
	Period Month  `json:"period"`
	Date   Date   `json:"date"` // the payment date, or the date the right arose
	Cause  string `json:"cause"`
	K40    Money  `json:"k_40"`
	K41    Money  `json:"k_41"`
	K42    Money  `json:"k_42"`
	K43    Money  `json:"k_43"`
}

// deductible holds a document's deductible amounts in PLN
type deductible struct{ k40, k41, k42, k43 decimal.Decimal }

func (d deductible) scale(f decimal.Decimal) deductible {
	return deductible{RoundGrosze(d.k40.Mul(f)), RoundGrosze(d.k41.Mul(f)), RoundGrosze(d.k42.Mul(f)), RoundGrosze(d.k43.Mul(f))}
}

func (d deductible) sub(o deductible) deductible {
	return deductible{d.k40.Sub(o.k40), d.k41.Sub(o.k41), d.k42.Sub(o.k42), d.k43.Sub(o.k43)}
}

func (d deductible) add(o deductible) deductible {
	return deductible{d.k40.Add(o.k40), d.k41.Add(o.k41), d.k42.Add(o.k42), d.k43.Add(o.k43)}
}

func (d deductible) isZero() bool {
	return d.k40.IsZero() && d.k41.IsZero() && d.k42.IsZero() && d.k43.IsZero()
}

func (d deductible) portion(m Month, date Date, cause string) DeductionPortion {
	return DeductionPortion{Period: m, Date: date, Cause: cause,
		K40: NewMoney(d.k40), K41: NewMoney(d.k41), K42: NewMoney(d.k42), K43: NewMoney(d.k43)}
}

// linesPLN returns each line's net and VAT in PLN: as printed on a PLN
// invoice; on a foreign-currency one the net at the printed rate and the
// printed PLN VAT split across the lines in proportion to their VAT, the last
// VAT-bearing line taking the remainder
func (p DomesticPurchase) linesPLN() (net, vat []decimal.Decimal) {
	net, vat = make([]decimal.Decimal, len(p.Lines)), make([]decimal.Decimal, len(p.Lines))
	if p.Currency == "PLN" || p.PLN == nil {
		for i, l := range p.Lines {
			net[i], vat[i] = l.Net.Decimal, l.VAT.Decimal
		}
		return net, vat
	}
	last := -1
	for i, l := range p.Lines {
		net[i] = RoundGrosze(l.Net.Mul(p.PLN.Rate.Decimal))
		if !l.VAT.IsZero() {
			last = i
		}
	}
	if last < 0 || p.VATTotal.IsZero() {
		return net, vat
	}
	left := p.PLN.VATTotal.Decimal
	for i, l := range p.Lines {
		switch {
		case l.VAT.IsZero():
		case i == last:
			vat[i] = left
		default:
			vat[i] = RoundGrosze(p.PLN.VATTotal.Mul(l.VAT.Decimal).Div(p.VATTotal.Decimal))
			left = left.Sub(vat[i])
		}
	}
	return net, vat
}

// deductible returns the document's deductible amounts in PLN
func (p DomesticPurchase) deductible() deductible {
	half := decimal.RequireFromString("0.5")
	net, vat := p.linesPLN()
	var d deductible
	for i, l := range p.Lines {
		if !deductibleRates[l.VATRate] {
			continue
		}
		n, v := net[i], vat[i]
		switch l.Deduct() {
		case DeductNone:
			continue
		case DeductHalf:
			n, v = RoundGrosze(n.Mul(half)), RoundGrosze(v.Mul(half))
		}
		if l.FixedAsset {
			d.k40, d.k41 = d.k40.Add(n), d.k41.Add(v)
		} else {
			d.k42, d.k43 = d.k42.Add(n), d.k43.Add(v)
		}
	}
	return d
}

// earliestMonth is the first month the VAT may be deducted: the month of the
// later of the delivery and the receipt (art. 86 ust. 10, 10b pkt 1)
func (p DomesticPurchase) earliestMonth() Month {
	d := p.Sale()
	if r := p.Received(); r.After(d) {
		d = r
	}
	return d.Month()
}

// cashMethod reports whether the deduction waits for payment: the taxpayer
// settles VAT by the cash method, or the supplier does (art. 86 ust. 10e)
func (l *Ledger) cashMethod(p DomesticPurchase) bool {
	if p.CashMethod {
		return true
	}
	sp, ok := l.settingsFor(p.earliestMonth())
	return ok && sp.VATMethod == VATCash
}

// DeductInProblem is what is wrong with a purchase's deduct_in: not
// available for a correction lowering the deduction nor under the cash
// method, and otherwise the earliest month or one of the three after it. It
// is zero when the purchase has no deduct_in, deducts nothing, or the month
// is allowed.
func (l *Ledger) DeductInProblem(p DomesticPurchase) i18n.Msg {
	total := p.deductible()
	if p.DeductIn == nil || total.isZero() {
		return i18n.Msg{}
	}
	if p.IsCorrection() && total.k41.Add(total.k43).IsNegative() {
		return i18n.M("deduct_in is not available for a correction lowering the deduction")
	}
	if l.cashMethod(p) {
		return i18n.M("deduct_in is not available under the cash method: the VAT is deducted when paid")
	}
	e := p.earliestMonth()
	switch last := e.FirstDay().AddMonths(3).Month(); {
	case p.DeductIn.Before(e):
		return i18n.M("deduct_in %s is before %s, the first month the VAT may be deducted", *p.DeductIn, e)
	case last.Before(*p.DeductIn):
		return i18n.M("deduct_in %s is after %s: a later deduction needs a korekta of a month from %s to %s, which aga does not support", *p.DeductIn, last, e, last)
	}
	return i18n.Msg{}
}

// OpenDeductionMonth is the first month deduct_in could move a purchase to
// when the month it is deducted in now is closed: a later month that is not
// closed, at most three months after its earliest one. ok is false when the
// deduction month is open, the purchase deducts nothing, lowers the
// deduction, waits for payment (cash method), or every allowed month is
// closed.
func (l *Ledger) OpenDeductionMonth(p DomesticPurchase) (m Month, ok bool) {
	total := p.deductible()
	if total.isZero() || (p.IsCorrection() && total.k41.Add(total.k43).IsNegative()) || l.cashMethod(p) {
		return Month{}, false
	}
	e := p.earliestMonth()
	now := e
	if p.DeductIn != nil {
		now = *p.DeductIn
	}
	if !l.IsClosed(now) {
		return Month{}, false
	}
	for i := 1; i <= 3; i++ {
		if m := e.FirstDay().AddMonths(i).Month(); now.Before(m) && !l.IsClosed(m) {
			return m, true
		}
	}
	return Month{}, false
}

// deductionPortions splits a domestic purchase into the months its VAT is
// deducted in, reporting a deduct_in outside the allowed months
func (l *Ledger) deductionPortions(b DomesticBuy) []DeductionPortion {
	inv := b.Invoice
	total := inv.deductible()
	if total.isZero() {
		return nil
	}
	e := inv.earliestMonth()
	received := inv.Received()
	bad := l.DeductInProblem(inv)
	if !bad.IsZero() {
		l.problem(KindInvalidInput, inv.subject(), "", bad)
	}

	// a correction lowering the deduction lowers it when received (art. 86
	// ust. 19a)
	if inv.IsCorrection() && total.k41.Add(total.k43).IsNegative() {
		return []DeductionPortion{total.portion(received.Month(), received, DeductOnCorrection)}
	}

	if l.cashMethod(inv) {
		return cashPortions(inv, b.Payments, total, received)
	}

	m := e
	if inv.DeductIn != nil && bad.IsZero() {
		m = *inv.DeductIn
	}
	date := received
	if inv.Sale().After(date) {
		date = inv.Sale()
	}
	cause := DeductOnInvoice
	if inv.IsCorrection() {
		cause = DeductOnCorrection
	}
	return []DeductionPortion{total.portion(m, date, cause)}
}

// cashPortions deducts each payment's share of the gross total in the month
// of the payment, never before the invoice is received; an unpaid rest is
// not deducted
func cashPortions(inv DomesticPurchase, payments []DocumentPayment, total deductible, received Date) []DeductionPortion {
	gross := inv.GrossTotal.Decimal
	if !gross.IsPositive() {
		return nil
	}
	var out []DeductionPortion
	share, done := decimal.Zero, deductible{}
	for _, pay := range payments {
		if share.GreaterThanOrEqual(decimal.NewFromInt(1)) {
			break
		}
		next := decimal.Min(decimal.NewFromInt(1), share.Add(pay.Amount.Div(gross)))
		// amounts so far follow the cumulative share, so rounding never adds up
		upTo := total.scale(next)
		if next.Equal(decimal.NewFromInt(1)) {
			upTo = total
		}
		part := upTo.sub(done)
		done, share = done.add(part), next
		date := pay.Date
		if received.After(date) {
			date = received
		}
		out = append(out, part.portion(date.Month(), date, DeductOnPayment))
	}
	return out
}

// splitDomestic computes every domestic purchase's deduction portions,
// leaving out those before the books start
func (l *Ledger) splitDomestic() {
	for i := range l.DomesticPurchases {
		b := &l.DomesticPurchases[i]
		for _, p := range l.deductionPortions(*b) {
			if l.inBooks(p.Period) {
				b.Portions = append(b.Portions, p)
			}
		}
	}
}

// PurchaseSchema returns the schema a purchase document declares, so a
// command can decode it as the right kind
func PurchaseSchema(data []byte) string { return purchaseSchema(data) }

// DeductionPlan says how a domestic purchase would be deducted in these
// books: in month (deduct_in or the earliest month), or when paid under the
// cash method, not before notBefore; lowers is set for a correction lowering
// the deduction, which applies in month
func (l *Ledger) DeductionPlan(p DomesticPurchase) (month Month, cash bool, notBefore Date, lowers bool) {
	total := p.deductible()
	if p.IsCorrection() && total.k41.Add(total.k43).IsNegative() {
		return p.Received().Month(), false, p.Received(), true
	}
	month = p.earliestMonth()
	if p.DeductIn != nil {
		month = *p.DeductIn
	}
	return month, l.cashMethod(p), p.Received(), false
}

// DeductedVAT returns the VAT the document deducts in total, K_41 + K_43
func (p DomesticPurchase) DeductedVAT() Money {
	d := p.deductible()
	return NewMoney(d.k41.Add(d.k43))
}

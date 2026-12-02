package fa3

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaDraft is the schema name of an invoice draft
const SchemaDraft = "invoice-draft/v1"

// CurrencyEUR is the currency of a client outside Poland that names none
const CurrencyEUR = "EUR"

// Address is a postal address as FA(3) writes it: up to two lines
type Address struct {
	Line1 string `json:"line1"`
	Line2 string `json:"line2,omitempty"`
}

// String joins the lines the way the books store an address
func (a Address) String() string {
	if a.Line2 == "" {
		return a.Line1
	}
	return a.Line1 + ", " + a.Line2
}

// Seller is the Polish taxpayer issuing the invoice
type Seller struct {
	Name    string   `json:"name"`
	NIP     string   `json:"nip"`
	Address Address  `json:"address"`
	Contact *Contact `json:"contact,omitempty"`
}

// Contact is how the buyer reaches the seller, written as FA(3)
// DaneKontaktowe; either part may be empty, not both
type Contact struct {
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// limits of DaneKontaktowe: TAdresEmail and TNumerTelefonu
const (
	minEmailLen = 3
	maxEmailLen = 255
	maxPhoneLen = 16
)

// emailPattern is TAdresEmail's pattern, (.)+@(.)+
var emailPattern = regexp.MustCompile(`^.+@.+$`)

// Check reports what FA(3) cannot carry in the contact; field is its name in
// the messages, such as seller.contact
func (c Contact) Check(field string) []i18n.Msg {
	var msgs []i18n.Msg
	email, phone := token(c.Email), token(c.Phone)
	if email == "" && phone == "" {
		msgs = append(msgs, i18n.M("%s needs an email or a phone", field))
	}
	if n := utf8.RuneCountInString(email); email != "" && (n < minEmailLen || n > maxEmailLen || !emailPattern.MatchString(email)) {
		msgs = append(msgs, i18n.M("%s.email %q is not an e-mail address of up to %d characters", field, email, maxEmailLen))
	}
	if utf8.RuneCountInString(phone) > maxPhoneLen {
		msgs = append(msgs, i18n.M("%s.phone is longer than %d characters", field, maxPhoneLen))
	}
	return msgs
}

// Buyer is a business in another EU country, identified by its VAT ID
// (np II), one outside the EU by its own tax ID or none (np I), or a Polish
// one (country PL), identified by its NIP
type Buyer struct {
	Name    string `json:"name"`
	Country string `json:"country"`
	VATID   string `json:"vat_id,omitempty"`
	NIP     string `json:"nip,omitempty"`
	// TaxID is the number of a buyer outside the EU (FA(3) NrID), optional
	TaxID   string  `json:"tax_id,omitempty"`
	Address Address `json:"address"`
}

// Identifier is the buyer's number as aga shows it: its NIP, its EU VAT ID,
// the tax ID of a buyer outside the EU, or empty without one
func (b Buyer) Identifier() string { return b.books().Identifier() }

// Ref is the buyer as matching sees it (books.SameBuyer)
func (b Buyer) Ref() books.BuyerRef { return b.books().Ref() }

// books is the buyer as the books keep it
func (b Buyer) books() books.Buyer {
	return books.Buyer{Name: b.Name, Country: b.Country, VATID: b.VATID, NIP: b.NIP, TaxID: b.TaxID, Address: b.Address.String()}
}

// Payment is when and where the buyer pays, by bank transfer
type Payment struct {
	DueDate     books.Date `json:"due_date"`
	BankAccount string     `json:"bank_account"`
	SWIFT       string     `json:"swift,omitempty"`
	BankName    string     `json:"bank_name,omitempty"`
	// VATAccount is the PLN account a Polish invoice in another currency
	// prints for its VAT, when its VAT is payable in PLN or it is marked
	// split payment
	VATAccount *Account `json:"vat_account,omitempty"`
}

// Account is a bank account an invoice prints
type Account struct {
	BankAccount string `json:"bank_account"`
	SWIFT       string `json:"swift,omitempty"`
	BankName    string `json:"bank_name,omitempty"`
}

// Draft is invoice-draft/v1: the facts of an invoice before aga writes
// it as FA(3). It has no net total: the XML gets the sum of the items
type Draft struct {
	Schema        string              `json:"schema"`
	Number        string              `json:"number"`
	IssueDate     books.Date          `json:"issue_date"`
	ServicePeriod books.Period        `json:"service_period"`
	Currency      string              `json:"currency"`
	Seller        Seller              `json:"seller"`
	Buyer         Buyer               `json:"buyer"`
	Items         []books.InvoiceItem `json:"items"`
	VATTreatment  string              `json:"vat_treatment"`
	// VAT, GrossTotal and SplitPayment are a domestic draft's VAT per rate,
	// gross and "mechanizm podzielonej płatności" (P_18A), as
	// ComputeDomestic gives them; an np draft has none
	VAT          []books.RateVAT `json:"vat,omitempty"`
	GrossTotal   *books.Money    `json:"gross_total,omitempty"`
	SplitPayment bool            `json:"split_payment,omitempty"`
	// ExchangeRate is the rate a domestic draft in another currency than PLN
	// converts its VAT at (FA(3) KursWaluty), as the rule gives it for its
	// dates (books.SaleInvoice.VATRateDate); VATInPLN marks its VAT payable
	// in PLN when split payment does not imply it
	ExchangeRate *books.Rate `json:"exchange_rate,omitempty"`
	VATInPLN     bool        `json:"vat_in_pln,omitempty"`
	// ExemptionBasis is the provision an invoice exempt under art. 113
	// cites (FA(3) P_19A): ust. 1, or ust. 9 in the year a business starts;
	// empty on an exempt draft is ust. 1
	ExemptionBasis string `json:"exemption_basis,omitempty"`
	// CashAccounting marks the invoice "metoda kasowa" (FA(3) P_16): the
	// seller settles VAT by the cash method. Required, so a hand-written draft
	// cannot drop the annotation by omission
	CashAccounting *bool   `json:"cash_accounting"`
	Payment        Payment `json:"payment"`
	// Correction makes the draft a correction invoice (faktura korygująca)
	// of an invoice in KSeF; the rest of the draft is the state after it
	Correction *Correction `json:"correction,omitempty"`
}

// Correction is what a correction invoice says of the invoice it corrects:
// why, which invoice, and its items and buyer before the correction
type Correction struct {
	// Cause is books.CauseMistake or books.CauseLater when amounts change,
	// empty when only text does
	Cause    string    `json:"cause,omitempty"`
	Reason   string    `json:"reason"`
	Corrects Corrected `json:"corrects"`
	// ItemsBefore are the items before the correction, as many as the
	// draft's items and in their order
	ItemsBefore []books.InvoiceItem `json:"items_before"`
	// BuyerBefore is the buyer before a correction of its name or address
	BuyerBefore *Buyer `json:"buyer_before,omitempty"`
	// VATBefore is a domestic invoice's net and VAT per rate before the
	// correction; the draft's VAT and gross_total are the state after it
	VATBefore []books.RateVAT `json:"vat_before,omitempty"`
	// BeforeBooking marks a domestic correction made before any VAT of the
	// invoice is booked (no payment yet under the cash method, or before
	// completion on accrual): it makes no row of its own and carries no
	// TypKorekty
	BeforeBooking bool `json:"before_booking,omitempty"`
}

// Corrected names the invoice a correction corrects
type Corrected struct {
	Number     string     `json:"number"`
	IssueDate  books.Date `json:"issue_date"`
	KSeFNumber string     `json:"ksef_number"`
}

// IsCorrection reports whether the draft is a correction invoice
func (d Draft) IsCorrection() bool { return d.Correction != nil }

// ChangedItems are the numbers, from 1, of the items a correction changes,
// in order
func (d Draft) ChangedItems() []int {
	if d.Correction == nil {
		return nil
	}
	var out []int
	for i, after := range d.Items {
		if i >= len(d.Correction.ItemsBefore) || !sameItem(d.Correction.ItemsBefore[i], after) {
			out = append(out, i+1)
		}
	}
	return out
}

func sameItem(a, b books.InvoiceItem) bool {
	return token(a.Name) == token(b.Name) && token(a.Unit) == token(b.Unit) &&
		a.Quantity.Equal(b.Quantity.Decimal) && a.NetPrice.Equal(b.NetPrice.Decimal) &&
		a.VATRate == b.VATRate && a.Annex15 == b.Annex15
}

// Difference is what a correction changes the net total by: the items after
// it less the items before
func (d Draft) Difference() books.Money {
	if d.Correction == nil {
		return books.NewMoney(decimal.Zero)
	}
	sum := decimal.Zero
	for _, n := range d.ChangedItems() {
		if n-1 < len(d.Correction.ItemsBefore) {
			sum = sum.Sub(LineAmount(d.Correction.ItemsBefore[n-1]))
		}
		sum = sum.Add(LineAmount(d.Items[n-1]))
	}
	return books.NewMoney(sum)
}

// changesAmounts reports whether a correction changes an item's net amount,
// or a domestic item's rate
func (d Draft) changesAmounts() bool {
	for _, i := range d.ChangedItems() {
		if i-1 >= len(d.Correction.ItemsBefore) {
			continue
		}
		before, after := d.Correction.ItemsBefore[i-1], d.Items[i-1]
		if !LineAmount(before).Equal(LineAmount(after)) || before.VATRate != after.VATRate {
			return true
		}
	}
	return false
}

// VATDelta is a domestic correction's change of net and VAT per rate, for
// every rate before or after it, as its XML prints it (P_13_x, P_14_x)
func (d Draft) VATDelta() []books.RateVAT {
	if d.Correction == nil || !d.PolishVAT() {
		return nil
	}
	// on an invoice in another currency the VAT in PLN too: the after's at
	// the rate less the before's as printed, so a correction to zero leaves
	// nothing
	pln := func(r books.RateVAT) decimal.Decimal {
		if r.VATPLN == nil {
			return decimal.Zero
		}
		return r.VATPLN.Decimal
	}
	foreign := d.vatRate() != nil
	byRate := map[string]books.RateVAT{}
	for _, r := range d.Correction.VATBefore {
		x := books.RateVAT{Rate: r.Rate, Net: books.NewMoney(r.Net.Neg()), VAT: books.NewMoney(r.VAT.Neg())}
		if foreign {
			v := books.NewMoney(pln(r).Neg())
			x.VATPLN = &v
		}
		byRate[r.Rate] = x
	}
	for _, r := range d.VAT {
		x := byRate[r.Rate]
		y := books.RateVAT{Rate: r.Rate, Net: books.NewMoney(x.Net.Add(r.Net.Decimal)), VAT: books.NewMoney(x.VAT.Add(r.VAT.Decimal))}
		if foreign {
			v := books.NewMoney(pln(x).Add(pln(r)))
			y.VATPLN = &v
		}
		byRate[r.Rate] = y
	}
	var out []books.RateVAT
	for _, rate := range books.SaleVATRates {
		if r, ok := byRate[rate]; ok {
			out = append(out, r)
		}
	}
	return out
}

// GrossDifference is what a correction changes the amount due by: the net
// difference of an np correction, the gross difference of a domestic one
func (d Draft) GrossDifference() books.Money {
	if d.Correction == nil || !d.PolishVAT() {
		return d.Difference()
	}
	sum := decimal.Zero
	for _, r := range d.VATDelta() {
		sum = sum.Add(r.Net.Decimal).Add(r.VAT.Decimal)
	}
	return books.NewMoney(sum)
}

// CorrectionTypKorekty is the TypKorekty a correction carries: by its cause
// on an np invoice (a mistake 1, a later cause 2); on a domestic one by its
// class as a whole, a decrease 2 whatever the cause, an increase by its
// cause; none before any VAT of the invoice is booked
func (d Draft) CorrectionTypKorekty() int {
	c := d.Correction
	if c == nil || c.Cause == "" {
		return 0
	}
	if !d.PolishVAT() {
		return typKorekty[c.Cause]
	}
	if c.BeforeBooking {
		return 0
	}
	base, vat := decimal.Zero, decimal.Zero
	for _, r := range d.VATDelta() {
		base, vat = base.Add(r.Net.Decimal), vat.Add(r.VAT.Decimal)
	}
	if !base.IsPositive() && !vat.IsPositive() {
		return typKorekty[books.CauseLater]
	}
	return typKorekty[c.Cause]
}

// SaleCorrection is the correction as the books take it, from its sent XML
// (source), its KSeF number and the day it is booked; followed_by is left to
// the caller, which knows the record
func (d Draft) SaleCorrection(ksefNumber string, bookedOn books.Date, source books.Source) books.SaleCorrection {
	c := d.Correction
	out := books.SaleCorrection{
		Schema:     books.SchemaSaleCorrection,
		Number:     d.Number,
		IssueDate:  d.IssueDate,
		BookedOn:   bookedOn,
		KSeFNumber: ksefNumber,
		Corrects: books.CorrectedSale{Number: c.Corrects.Number, IssueDate: c.Corrects.IssueDate,
			KSeFNumber: c.Corrects.KSeFNumber, Period: d.ServicePeriod.To.Month()},
		Cause:    c.Cause,
		Reason:   token(c.Reason),
		Currency: d.Currency,
		Source:   source,
	}
	for _, n := range d.ChangedItems() {
		itemBefore, itemAfter := c.ItemsBefore[n-1], d.Items[n-1]
		before, after := LineAmount(itemBefore), LineAmount(itemAfter)
		if before.Equal(after) && itemBefore.VATRate == itemAfter.VATRate {
			out.Renamed = append(out.Renamed, n)
			continue
		}
		out.Items = append(out.Items, books.CorrectionItem{Item: n, NetBefore: books.NewMoney(before), NetAfter: books.NewMoney(after),
			VATRateBefore: itemBefore.VATRate, VATRateAfter: itemAfter.VATRate})
	}
	if d.PolishVAT() && len(out.Items) > 0 {
		out.VATBefore, out.VATAfter = c.VATBefore, d.VAT
		// in another currency the corrected invoice's rate, with the VAT in
		// PLN before and after (art. 31b ust. 1)
		out.ExchangeRate = d.vatRate()
	}
	if c.BuyerBefore != nil {
		out.Buyer = &books.CorrectionBuyer{Name: token(d.Buyer.Name), Address: token(d.Buyer.Address.String())}
	}
	return out
}

// DecodeDraft strictly decodes a draft: unknown fields, trailing data and a
// schema other than invoice-draft/v1 are errors
func DecodeDraft(data []byte) (Draft, error) {
	var d Draft
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, i18n.Wrap(err, "decode %s: %v", SchemaDraft, err)
	}
	if dec.More() {
		return d, i18n.NewError("decode %s: trailing data after the document", SchemaDraft)
	}
	if d.Schema != SchemaDraft {
		return d, i18n.NewError("unsupported schema %q, expected %q", d.Schema, SchemaDraft)
	}
	return d, nil
}

// NetTotal is the sum of the items' net amounts, each rounded to grosze
func (d Draft) NetTotal() books.Money {
	sum := decimal.Zero
	for _, item := range d.Items {
		sum = sum.Add(LineAmount(item))
	}
	return books.NewMoney(sum)
}

// LineAmount is an item's net amount, round(quantity * net price, 2)
func LineAmount(item books.InvoiceItem) decimal.Decimal {
	return books.RoundGrosze(item.Quantity.Mul(item.NetPrice.Decimal))
}

// SaleInvoice is the draft as the books see an invoice, without a source
func (d Draft) SaleInvoice() books.SaleInvoice {
	inv := books.SaleInvoice{
		Schema:        books.SchemaSaleInvoice,
		Number:        d.Number,
		IssueDate:     d.IssueDate,
		ServicePeriod: d.ServicePeriod,
		Currency:      d.Currency,
		Seller:        books.Party{Name: d.Seller.Name, NIP: d.Seller.NIP, Address: d.Seller.Address.String()},
		Buyer:         d.Buyer.books(),
		Items:         d.Items,
		NetTotal:      d.NetTotal(),
		VATTreatment:  d.VATTreatment,
		Payment:       &books.PaymentTerms{DueDate: d.Payment.DueDate, BankAccount: d.Payment.BankAccount},
	}
	if d.PolishVAT() {
		inv.VAT, inv.GrossTotal, inv.SplitPayment = d.VAT, d.GrossTotal, d.SplitPayment
		inv.CashMethod = d.CashAccounting != nil && *d.CashAccounting
		inv.ExchangeRate = d.ExchangeRate
		inv.SetVATPayableInPLN(d.VATInPLN)
	}
	return inv
}

// VATPayableInPLN reports a domestic draft in another currency whose VAT is
// payable in PLN: marked so, or marked split payment
func (d Draft) VATPayableInPLN() bool {
	return d.PolishVAT() && d.Currency != "PLN" && (d.VATInPLN || d.SplitPayment)
}

// PolishBuyer reports a draft of an invoice to a Polish business (a NIP):
// taxed in Poland at Polish rates, or exempt under art. 113
func (d Draft) PolishBuyer() bool {
	return d.VATTreatment == books.VATDomestic || d.VATTreatment == books.VATExempt
}

// Exempt reports a draft of an invoice exempt under art. 113
func (d Draft) Exempt() bool { return d.VATTreatment == books.VATExempt }

// DefaultExemptionBasis is the provision an exempt invoice cites when its
// draft names none: the exemption of a business older than the year
const DefaultExemptionBasis = "art. 113 ust. 1 ustawy o VAT"

// exemptionBasis is the P_19A text of an exempt draft
func (d Draft) exemptionBasis() string {
	if b := strings.TrimSpace(d.ExemptionBasis); b != "" {
		return b
	}
	return DefaultExemptionBasis
}

// PolishVAT reports a draft of an invoice with Polish VAT: taxed in Poland
// at Polish rates (P_13_x, P_14_x)
func (d Draft) PolishVAT() bool { return d.VATTreatment == books.VATDomestic }

// SplitPaymentThreshold is the gross above which an invoice with a service
// of annex 15 is marked "mechanizm podzielonej płatności" (art. 106e ust. 1
// pkt 18a: "przekracza 15 000 zł")
var SplitPaymentThreshold = decimal.NewFromInt(15000)

// domesticFigures are the VAT per rate of the items (the sum of each rate's
// line nets times the rate, rounded once), their gross, and whether they
// make the invoice "mechanizm podzielonej płatności": a gross above the
// threshold with an annex 15 item, whatever that item's own value
func domesticFigures(items []books.InvoiceItem, rate *books.Rate) ([]books.RateVAT, books.Money, bool) {
	nets := map[string]decimal.Decimal{}
	annex := false
	for _, item := range items {
		nets[item.VATRate] = nets[item.VATRate].Add(LineAmount(item))
		annex = annex || item.Annex15
	}
	var vat []books.RateVAT
	gross := decimal.Zero
	for _, r := range books.SaleVATRates {
		net, ok := nets[r]
		if !ok {
			continue
		}
		tax := books.RoundGrosze(net.Mul(decimal.RequireFromString(r)).Div(decimal.NewFromInt(100)))
		entry := books.RateVAT{Rate: r, Net: books.NewMoney(net), VAT: books.NewMoney(tax)}
		if rate != nil {
			// the VAT in the currency converted (art. 106e ust. 11)
			pln := books.NewMoney(books.RoundGrosze(tax.Mul(rate.Decimal)))
			entry.VATPLN = &pln
		}
		vat = append(vat, entry)
		gross = gross.Add(net).Add(tax)
	}
	// split payment above 15,000 PLN: the gross of an invoice in another
	// currency converted at its VAT's rate (art. 108a ust. 1a)
	inPLN := gross
	if rate != nil {
		inPLN = books.RoundGrosze(gross.Mul(rate.Decimal))
	}
	return vat, books.NewMoney(gross), annex && inPLN.GreaterThan(SplitPaymentThreshold)
}

// vatRate is the rate a domestic draft converts its VAT at: its exchange
// rate on a draft in another currency than PLN, none on a PLN one
func (d Draft) vatRate() *books.Rate {
	if d.Currency == "PLN" {
		return nil
	}
	return d.ExchangeRate
}

// ComputeDomestic fills a domestic draft's VAT per rate, gross and split
// payment mark from its items; on a draft in another currency also the VAT
// in PLN per rate at its exchange rate, which the caller sets first
func (d *Draft) ComputeDomestic() {
	vat, gross, split := domesticFigures(d.Items, d.vatRate())
	d.VAT, d.GrossTotal, d.SplitPayment = vat, &gross, split
}

// greek reports Greece, as its country (GR) or its VAT prefix (EL): aga
// does not invoice a buyer there yet, as np I or np II
func greek(country string) bool { return country == "GR" || country == "EL" }

// euBuyerCountry reports the member states aga invoices np II: the EU
// without Poland (the seller's own country) and Greece
func euBuyerCountry(country string) bool { return books.EUBuyerCountry(country) && !greek(country) }

// NPKind is the np kind of a draft to a buyer outside Poland: np II in
// another EU member state, np I elsewhere; aga's drafts never write another
func (d Draft) NPKind() string { return d.SaleInvoice().NPKind() }

var (
	// nrVatUEPattern is TNrVatUE: the VAT ID after the country prefix
	nrVatUEPattern = regexp.MustCompile(`^(\d|[A-Z]|\+|\*){1,12}$`)
	// bankAccountPattern is an account number as TNrRB takes it, without spaces
	bankAccountPattern = regexp.MustCompile(`^[A-Z0-9]{10,34}$`)
	// swiftPattern is SWIFT_Type: a BIC of 8 or 11 characters
	swiftPattern = regexp.MustCompile(`^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
)

// AccountProblems are what is wrong with a bank account as FA(3) takes it,
// field naming where it is: the number (TNrRB) and the SWIFT/BIC
func AccountProblems(field, account, swift, bank string) []i18n.Msg {
	var out []i18n.Msg
	if !bankAccountPattern.MatchString(account) {
		out = append(out, i18n.M("%s.bank_account must be 10 to 34 digits or capital letters, without spaces", field))
	}
	if swift != "" && !swiftPattern.MatchString(swift) {
		out = append(out, i18n.M("%s.swift %s is not a SWIFT/BIC code of 8 or 11 characters", field, swift))
	}
	if len([]rune(bank)) > maxTextLen {
		out = append(out, i18n.M("%s.bank_name is longer than %d characters", field, maxTextLen))
	}
	return out
}

// checkDomestic checks what aga computes on a domestic draft: the VAT per
// rate, the gross and the split payment mark, exactly as ComputeDomestic
// gives them, so a hand edit cannot leave them behind the items
func (d Draft) checkDomestic(add func(i18n.Msg)) {
	if d.Correction != nil {
		return
	}
	vat, gross, split := domesticFigures(d.Items, d.vatRate())
	if len(vat) != len(d.VAT) || d.GrossTotal == nil || !d.GrossTotal.Equal(gross.Decimal) {
		add(i18n.M("vat and gross_total do not follow from the items (gross %s): make the draft again with aga invoice new --replace", gross.StringFixed(2)))
		return
	}
	for i := range vat {
		if !sameRate(vat[i], d.VAT[i]) {
			add(i18n.M("vat at %s%% does not follow from the items: make the draft again with aga invoice new --replace", vat[i].Rate))
			return
		}
	}
	switch {
	case split && !d.SplitPayment:
		add(i18n.M("split_payment is missing: an annex 15 item and a gross above 15000.00 make the invoice \"mechanizm podzielonej płatności\""))
	case !split && d.SplitPayment:
		add(i18n.M("split_payment is set, but only an annex 15 item and a gross above 15000.00 make the invoice \"mechanizm podzielonej płatności\""))
	}
}

// checkForeignCurrency checks what a domestic draft in another currency than
// PLN adds: a currency FA(3) knows, the rate its VAT is converted at, which
// FA(3)'s KursWaluty holds with 6 decimals at most, and the PLN account for
// its VAT, printed exactly when its VAT is payable in PLN. On any other
// draft none of them
func (d Draft) checkForeignCurrency(add func(i18n.Msg)) {
	if !d.PolishVAT() || d.Currency == "PLN" {
		if d.ExchangeRate != nil || d.VATInPLN || d.Payment.VATAccount != nil {
			add(i18n.M("exchange_rate, vat_in_pln and payment.vat_account are only on a draft to a Polish buyer in another currency than PLN"))
		}
		return
	}
	if msg, bad := CurrencyProblem(d.Currency); bad {
		add(msg)
	}
	r := d.ExchangeRate
	switch {
	case r == nil || !r.IsPositive():
		add(i18n.M("exchange_rate is required on a draft in %s: make the draft again with aga invoice new --replace", d.Currency))
	case !r.Equal(r.Round(maxRateDecs)):
		add(i18n.M("exchange_rate %s has more decimals than the %d FA(3) KursWaluty holds: aga does not issue a Polish invoice in %s (Not in phase 1)", r.Text(), maxRateDecs, d.Currency))
	}
	a := d.Payment.VATAccount
	switch {
	case d.VATPayableInPLN() && a == nil:
		add(i18n.M("payment.vat_account, the PLN account for the VAT, is required when the VAT is payable in PLN: set it with aga invoice profile set --currency PLN, then make the draft again"))
	case !d.VATPayableInPLN() && a != nil:
		add(i18n.M("payment.vat_account is printed only when the VAT is payable in PLN (vat_in_pln, or split payment)"))
	case a != nil:
		for _, msg := range AccountProblems("payment.vat_account", a.BankAccount, a.SWIFT, "") {
			add(msg)
		}
	}
}

// checkDomesticCorrection checks a domestic correction's figures: before it
// those of its items before, after it those of its items, both as
// ComputeDomestic gives them; and that it lowers both the base and the VAT,
// or raises both, since its VAT month follows its class as a whole
func (d Draft) checkDomesticCorrection(add func(i18n.Msg)) {
	c := d.Correction
	before, _, _ := domesticFigures(c.ItemsBefore, d.vatRate())
	if !sameRates(before, c.VATBefore) {
		add(i18n.M("correction.vat_before does not follow from correction.items_before: make the correction again"))
	}
	after, afterGross, _ := domesticFigures(d.Items, d.vatRate())
	if !sameRates(after, d.VAT) || d.GrossTotal == nil || !d.GrossTotal.Equal(afterGross.Decimal) {
		add(i18n.M("vat and gross_total do not follow from the items after the correction: make the correction again"))
		return
	}
	base, vat := decimal.Zero, decimal.Zero
	for _, r := range d.VATDelta() {
		base, vat = base.Add(r.Net.Decimal), vat.Add(r.VAT.Decimal)
	}
	if (base.IsPositive() && vat.IsNegative()) || (base.IsNegative() && vat.IsPositive()) {
		add(i18n.M("the correction raises the base and lowers the VAT, or the reverse (base %s, VAT %s): issue two corrections, one raising and one lowering", books.NewMoney(base).StringFixed(2), books.NewMoney(vat).StringFixed(2)))
	}
}

// sameRates reports two lists of net and VAT per rate equal, in order
func sameRates(a, b []books.RateVAT) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameRate(a[i], b[i]) {
			return false
		}
	}
	return true
}

// sameRate reports two rates' net, VAT and VAT in PLN equal
func sameRate(a, b books.RateVAT) bool {
	samePLN := (a.VATPLN == nil) == (b.VATPLN == nil) && (a.VATPLN == nil || a.VATPLN.Equal(b.VATPLN.Decimal))
	return a.Rate == b.Rate && a.Net.Equal(b.Net.Decimal) && a.VAT.Equal(b.VAT.Decimal) && samePLN
}

// text limits of the FA(3) elements the draft fills
const (
	maxNameLen = 512 // TZnakowy512: Nazwa, AdresL1, AdresL2, P_7
	maxTextLen = 256 // TZnakowy: P_2, P_8A, NazwaBanku
	maxQtyDecs = 6   // TIlosci: P_8B
	// maxRateDecs is TIlosci's too: KursWaluty
	maxRateDecs = 6
)

// Validate checks the draft: everything the books check on an invoice, and
// what FA(3) needs on top of it
func (d Draft) Validate() []books.Problem {
	facts := d.SaleInvoice()
	if d.Correction != nil {
		// the items before carry every rule of an invoice's items; the items
		// after may go down to zero (checkCorrection)
		facts.Items = d.Correction.ItemsBefore
		facts.NetTotal = Draft{Items: d.Correction.ItemsBefore}.NetTotal()
		if d.PolishVAT() {
			_, gross, _ := domesticFigures(d.Correction.ItemsBefore, d.vatRate())
			facts.VAT, facts.GrossTotal = d.Correction.VATBefore, &gross
		}
	}
	probs := facts.ValidateFacts()
	subject := any("invoice")
	if d.Number != "" {
		subject = i18n.M("invoice %s", d.Number)
	}
	add := func(msg i18n.Msg) { probs = append(probs, books.InputProblem(subject, msg)) }

	if d.PolishVAT() {
		d.checkDomestic(add)
	} else if msg, bad := CurrencyProblem(d.Currency); bad {
		add(msg)
	}
	if d.Exempt() {
		// no VAT of any kind: no rates (the books' checks), no figures, no
		// split payment, no metoda kasowa
		if len(d.VAT) > 0 || d.GrossTotal != nil || d.SplitPayment {
			add(i18n.M("vat, gross_total and split_payment are only on a draft taxed at Polish rates; an exempt one has none"))
		}
		if d.CashAccounting != nil && *d.CashAccounting {
			add(i18n.M("cash_accounting (metoda kasowa) is not on an invoice exempt from VAT"))
		}
		if !strings.Contains(d.exemptionBasis(), "113") {
			add(i18n.M("exemption_basis %q: an exempt invoice of aga cites art. 113", d.ExemptionBasis))
		}
	} else if d.ExemptionBasis != "" {
		add(i18n.M("exemption_basis is only on a draft exempt under art. 113"))
	}
	d.checkForeignCurrency(add)
	b := d.Buyer
	switch {
	case d.PolishBuyer() || b.Country == "PL":
		// a Polish buyer: the books' checks of its NIP are all
	case b.Country == "GR":
		add(i18n.M("buyer.country GR is not supported: Greek VAT IDs start with EL"))
	case greek(b.Country):
		add(i18n.M("buyer.country %s: aga does not invoice a buyer in Greece yet", b.Country))
	case !Countries[b.Country]:
		add(i18n.M("buyer.country %q is not a country code FA(3) knows", b.Country))
	case euBuyerCountry(b.Country):
		if suffix := strings.TrimPrefix(b.VATID, b.Country); suffix != b.VATID && !nrVatUEPattern.MatchString(suffix) {
			add(i18n.M("buyer.vat_id %s: after the country code expected up to 12 digits or capital letters", b.VATID))
		}
	case b.VATID != "":
		// np I: aga writes a buyer's own number as NrID
		add(i18n.M("buyer.vat_id is for a buyer in another EU member state; a buyer outside the EU has buyer.tax_id"))
	}

	from, to := d.ServicePeriod.From, d.ServicePeriod.To
	if !from.IsZero() && !to.IsZero() && from.Month() != to.Month() {
		add(i18n.M("service_period %s..%s must lie within one month", from, to))
	}
	// a correction asks for payment only when it raises the amount due
	if d.Correction == nil || d.GrossDifference().IsPositive() {
		if d.Payment.DueDate.IsZero() {
			add(i18n.M("payment.due_date is required"))
		} else if !d.IssueDate.IsZero() && d.Payment.DueDate.Before(d.IssueDate) {
			add(i18n.M("payment.due_date %s is before issue_date %s", d.Payment.DueDate, d.IssueDate))
		}
		for _, msg := range AccountProblems("payment", d.Payment.BankAccount, d.Payment.SWIFT, "") {
			add(msg)
		}
	}
	if d.Correction != nil {
		d.checkCorrection(add)
	}
	if d.CashAccounting == nil {
		add(i18n.M("cash_accounting is required: true when you settle VAT by the cash method (metoda kasowa)"))
	}

	checkText := func(field, value string, required bool, limit int) {
		switch {
		case value == "" && required:
			add(i18n.M("%s is required", field))
		case utf8.RuneCountInString(value) > limit:
			add(i18n.M("%s is longer than %d characters", field, limit))
		}
	}
	checkText("number", d.Number, false, maxTextLen)
	checkText("seller.name", d.Seller.Name, false, maxNameLen)
	checkText("seller.address.line1", d.Seller.Address.Line1, true, maxNameLen)
	checkText("seller.address.line2", d.Seller.Address.Line2, false, maxNameLen)
	checkText("buyer.name", d.Buyer.Name, false, maxNameLen)
	checkText("buyer.address.line1", d.Buyer.Address.Line1, true, maxNameLen)
	checkText("buyer.address.line2", d.Buyer.Address.Line2, false, maxNameLen)
	checkText("payment.bank_name", d.Payment.BankName, false, maxTextLen)
	if d.Seller.Contact != nil {
		for _, msg := range d.Seller.Contact.Check("seller.contact") {
			add(msg)
		}
	}
	for i, item := range d.Items {
		if utf8.RuneCountInString(item.Name) > maxNameLen {
			add(i18n.M("items[%d].name is longer than %d characters", i, maxNameLen))
		}
		if utf8.RuneCountInString(item.Unit) > maxTextLen {
			add(i18n.M("items[%d].unit is longer than %d characters", i, maxTextLen))
		}
		if -item.Quantity.Exponent() > maxQtyDecs && !item.Quantity.Equal(item.Quantity.Round(maxQtyDecs)) {
			add(i18n.M("items[%d].quantity has more than %d decimal places", i, maxQtyDecs))
		}
	}
	return probs
}

// checkCorrection reports what FA(3) and aga cannot take in a correction
func (d Draft) checkCorrection(add func(i18n.Msg)) {
	c := d.Correction
	reason := token(c.Reason)
	switch {
	case reason == "":
		add(i18n.M("correction.reason is required"))
	case utf8.RuneCountInString(reason) > maxTextLen:
		add(i18n.M("correction.reason is longer than %d characters", maxTextLen))
	}
	k := c.Corrects
	if k.Number == "" || k.IssueDate.IsZero() {
		add(i18n.M("correction.corrects.number and correction.corrects.issue_date are required"))
	} else if !d.IssueDate.IsZero() && d.IssueDate.Before(k.IssueDate) {
		add(i18n.M("issue_date %s is before the corrected invoice's issue date %s", d.IssueDate, k.IssueDate))
	}
	if !books.IsKSeFNumber(k.KSeFNumber) {
		add(i18n.M("correction.corrects.ksef_number %q is not a KSeF number", k.KSeFNumber))
	}
	if len(c.ItemsBefore) != len(d.Items) {
		add(i18n.M("correction.items_before has %d items, items %d: a correction never adds or removes an item", len(c.ItemsBefore), len(d.Items)))
		return
	}
	for i, item := range d.Items {
		if item.Name == "" {
			add(i18n.M("items[%d].name is required", i))
		}
		if item.Quantity.IsNegative() {
			add(i18n.M("items[%d].quantity cannot be negative", i))
		}
		if !item.NetPrice.IsPositive() {
			add(i18n.M("items[%d].net_price must be positive", i))
		}
	}
	amounts := d.changesAmounts()
	switch {
	case c.Cause != "" && c.Cause != books.CauseMistake && c.Cause != books.CauseLater:
		add(i18n.M("correction.cause %q must be mistake or later", c.Cause))
	case amounts && c.Cause == "":
		add(i18n.M("a change of amounts needs correction.cause: mistake (an error on the invoice) or later (agreed after the sale)"))
	case !amounts && c.Cause != "":
		add(i18n.M("correction.cause is only for a change of amounts"))
	}
	if len(d.ChangedItems()) == 0 && c.BuyerBefore == nil {
		add(i18n.M("the correction changes nothing"))
	}
	if d.PolishVAT() {
		d.checkDomesticCorrection(add)
	}
	if b := c.BuyerBefore; b != nil {
		switch {
		case b.Country != d.Buyer.Country || b.VATID != d.Buyer.VATID || b.NIP != d.Buyer.NIP || b.TaxID != d.Buyer.TaxID:
			add(i18n.M("correction.buyer_before: a correction cannot change the buyer's VAT ID, NIP, tax ID or country; correct the invoice to zero and issue a new one"))
		case token(b.Name) == token(d.Buyer.Name) && token(b.Address.String()) == token(d.Buyer.Address.String()):
			add(i18n.M("correction.buyer_before is the buyer as it is"))
		}
	}
}

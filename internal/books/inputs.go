package books

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
	"github.com/agnieszka-app/aga/internal/textfile"
	"github.com/agnieszka-app/aga/internal/zusid"
	jpkewp4schema "github.com/agnieszka-app/aga/schemas/jpk_ewp4"

	"github.com/shopspring/decimal"
)

// schema names of the input documents
const (
	SchemaSaleInvoice = "sale-invoice/v1"
	SchemaImportMeta  = "import-meta/v1"
	SchemaKSeFNumber  = "ksef-number/v1"
	SchemaPayment     = "payment/v1"
	SchemaZUSPayment  = "zus-payment/v1"
	SchemaFXRates     = "fx-rates/v1"
	SchemaParams      = "params/v1"
	SchemaSettings    = "settings/v1"
	SchemaCorrection  = "correction/v1"
	SchemaOpening     = "opening/v1"
	SchemaAdjustment  = "register-adjustment/v1"
	SchemaZUSStatus   = "zus-status/v1"
)

// Problem is one thing wrong with the books. Validation and replay collect
// problems rather than stopping at the first one.
type Problem struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Message string `json:"message"`
	// Period is the month the problem belongs to; empty means it affects every
	// month (for example broken settings)
	Period string `json:"period,omitempty"`
	// KorektaOf is the closed month whose korekta (period amend) clears the
	// problem; its period is empty, as it blocks closing every month
	KorektaOf string `json:"korekta_of,omitempty"`

	// subject (a string or an i18n.Msg) and msg show the problem translated;
	// zero for problems read back from a snapshot
	subject any
	msg     i18n.Msg
}

func (p Problem) String() string { return fmt.Sprintf("%s: %s", p.Subject, p.Message) }

// problems accumulates Problems for one subject (a string or an i18n.Msg)
type problems struct {
	subject any
	list    []Problem
}

func (p *problems) add(kind string, msg i18n.Msg) {
	p.list = append(p.list, newProblem(kind, p.subject, "", msg))
}

// InputProblem is an invalid_input problem of subject (a string or an
// i18n.Msg), for checks of input documents made outside this package
func InputProblem(subject any, msg i18n.Msg) Problem {
	return newProblem(KindInvalidInput, subject, "", msg)
}

// WithSubject is p about another subject (a string or an i18n.Msg), such as a
// problem of a draft reported for the record it was made from
func (p Problem) WithSubject(subject any) Problem {
	p.Subject, p.subject = englishOf(subject), subject
	return p
}

// document is implemented by every input document type
type document interface {
	schemaName() string
}

// Decode strictly decodes an input document: unknown fields and a schema value
// other than the type's own are errors
func Decode[T document](data []byte) (T, error) {
	var doc T
	// a document edited on Windows may start with a UTF-8 byte order mark
	data, err := textfile.UTF8(data)
	if err != nil {
		return doc, i18n.Wrap(err, "decode %s: %v", doc.schemaName(), err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return doc, i18n.Wrap(err, "decode %s: %v", doc.schemaName(), err)
	}
	if dec.More() {
		return doc, i18n.NewError("decode %s: trailing data after the document", doc.schemaName())
	}

	var header struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return doc, err
	}
	if header.Schema != doc.schemaName() {
		return doc, i18n.NewError("unsupported schema %q, expected %q", header.Schema, doc.schemaName())
	}
	return doc, nil
}

// Period is an inclusive date range
type Period struct {
	From Date `json:"from"`
	To   Date `json:"to"`
}

// Party is the seller on a sale invoice
type Party struct {
	Name    string `json:"name"`
	NIP     string `json:"nip"`
	Address string `json:"address,omitempty"`
}

// Buyer is the business an invoice is for: one in another EU member state
// identified by its EU VAT ID, one outside the EU by its own tax ID or
// none, or a Polish one (country PL) by its NIP
type Buyer struct {
	Name    string `json:"name"`
	Country string `json:"country"`
	VATID   string `json:"vat_id,omitempty"`
	NIP     string `json:"nip,omitempty"`
	// TaxID is the number of a buyer outside the EU (FA(3) NrID), optional
	TaxID   string `json:"tax_id,omitempty"`
	Address string `json:"address,omitempty"`
}

// InvoiceItem is a line on a sale invoice. VATRate and Annex15 are only on
// a domestic invoice's lines; a reverse-charge line has neither
type InvoiceItem struct {
	Name     string   `json:"name"`
	Quantity Fraction `json:"quantity"`
	Unit     string   `json:"unit"`
	NetPrice Money    `json:"net_price"`
	// VATRate is the line's Polish VAT rate: 23, 8 or 5
	VATRate string `json:"vat_rate,omitempty"`
	// Annex15 marks a service listed in annex 15 to the VAT act (FA(3)
	// P_12_Zal_15); with a gross above 15,000 PLN it makes the invoice
	// "mechanizm podzielonej płatności"
	Annex15 bool `json:"annex_15,omitempty"`
}

// PaymentTerms are the payment details printed on an invoice
type PaymentTerms struct {
	DueDate     Date   `json:"due_date"`
	BankAccount string `json:"bank_account,omitempty"`
}

// Source identifies the document an input was parsed from
type Source struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// VAT treatments a sale invoice can declare: services taxed in the buyer's
// country (np), in Poland at a Polish rate, or exempt under art. 113 (a
// Polish buyer of a seller exempt on the day the services end)
const (
	VATReverseCharge = "reverse_charge"
	VATDomestic      = "domestic"
	VATExempt        = "exempt"
)

// the rates a domestic sale line can carry
var saleVATRates = map[string]decimal.Decimal{"23": decimal.NewFromInt(23), "8": decimal.NewFromInt(8), "5": decimal.NewFromInt(5)}

// SaleVATRates are the rates a domestic sale line can carry, highest first,
// as FA(3) numbers them (P_13_1 23%, P_13_2 8%, P_13_3 5%)
var SaleVATRates = []string{"23", "8", "5"}

// RateVAT is one rate's net and VAT on a domestic invoice, as printed
// (FA(3) P_13_x and P_14_x)
type RateVAT struct {
	Rate string `json:"rate"`
	Net  Money  `json:"net"`
	VAT  Money  `json:"vat"`
	// VATPLN is the rate's VAT in PLN as an invoice in another currency
	// prints it (P_14_xW, art. 106e ust. 11); absent on a PLN invoice and on
	// a portion's rates, which are PLN already
	VATPLN *Money `json:"vat_pln,omitempty"`
}

// SaleInvoice is sale-invoice/v1: the facts printed on a sale invoice, as
// produced by an external parser
type SaleInvoice struct {
	Schema        string        `json:"schema"`
	Number        string        `json:"number"`
	IssueDate     Date          `json:"issue_date"`
	ServicePeriod Period        `json:"service_period"`
	Currency      string        `json:"currency"`
	Seller        Party         `json:"seller"`
	Buyer         Buyer         `json:"buyer"`
	Items         []InvoiceItem `json:"items"`
	NetTotal      Money         `json:"net_total"`
	// VAT and GrossTotal are a domestic invoice's VAT per rate and gross, as
	// printed; an np invoice has neither
	VAT          []RateVAT `json:"vat,omitempty"`
	GrossTotal   *Money    `json:"gross_total,omitempty"`
	VATTreatment string    `json:"vat_treatment"`
	// NP is a reverse-charge invoice's np kind, "I" or "II" as P_12 prints
	// it, when it differs from the one its buyer's country gives (NPKind)
	NP string `json:"np,omitempty"`
	// SplitPayment is a domestic invoice marked "mechanizm podzielonej
	// płatności" (P_18A); CashMethod one marked "metoda kasowa" (P_16)
	SplitPayment bool `json:"split_payment,omitempty"`
	CashMethod   bool `json:"cash_method,omitempty"`
	// ExchangeRate is the rate a domestic invoice in another currency than
	// PLN prints for its VAT (FA(3) KursWaluty); absent when it prints none
	ExchangeRate *Rate `json:"exchange_rate,omitempty"`
	// VATInPLN marks a domestic invoice in another currency whose VAT is
	// payable in PLN, when it is not marked split payment, which implies it
	// (VATPayableInPLN)
	VATInPLN bool          `json:"vat_in_pln,omitempty"`
	Payment  *PaymentTerms `json:"payment,omitempty"`
	Source   Source        `json:"source"`
}

func (SaleInvoice) schemaName() string { return SchemaSaleInvoice }

// PolishBuyer reports an invoice to a Polish business (a NIP): taxed in
// Poland at Polish rates, or exempt under art. 113; an np invoice is not
func (inv SaleInvoice) PolishBuyer() bool {
	return inv.VATTreatment == VATDomestic || inv.VATTreatment == VATExempt
}

// Exempt reports an invoice exempt under art. 113: a Polish buyer, no VAT
func (inv SaleInvoice) Exempt() bool { return inv.VATTreatment == VATExempt }

// PolishVAT reports an invoice with Polish VAT rows: taxed in Poland at
// Polish rates (K_15..K_20, P_13_x and P_14_x)
func (inv SaleInvoice) PolishVAT() bool { return inv.VATTreatment == VATDomestic }

// ForeignCurrency reports a domestic invoice in another currency than PLN:
// its VAT is printed in PLN beside the currency's (P_14_xW)
func (inv SaleInvoice) ForeignCurrency() bool { return inv.PolishVAT() && inv.Currency != "PLN" }

// VATPayableInPLN reports a domestic invoice in another currency whose VAT
// is payable in PLN: marked so, or marked split payment, whose VAT goes in
// PLN by its nature
func (inv SaleInvoice) VATPayableInPLN() bool {
	return inv.ForeignCurrency() && (inv.VATInPLN || inv.SplitPayment)
}

// SetVATPayableInPLN records the term as every aga writer does: vat_in_pln
// is written only when split payment does not imply it, so one sale reads
// the same from every route
func (inv *SaleInvoice) SetVATPayableInPLN(on bool) {
	inv.VATInPLN = on && !inv.SplitPayment
}

// Gross is what the buyer owes: the printed gross of a domestic invoice, the
// net of an np one
func (inv SaleInvoice) Gross() Money {
	if inv.GrossTotal != nil {
		return *inv.GrossTotal
	}
	return inv.NetTotal
}

var (
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	countryPattern  = regexp.MustCompile(`^[A-Z]{2}$`)
	sha256Pattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Validate checks the invoice on its own; checks against other documents (the
// taxpayer NIP in settings) happen in replay
func (inv SaleInvoice) Validate() []Problem {
	probs := inv.ValidateFacts()
	if inv.Source.File == "" || !sha256Pattern.MatchString(inv.Source.SHA256) {
		probs = append(probs, InputProblem(inv.subject(), i18n.M("source.file and a lowercase hex source.sha256 are required")))
	}
	return probs
}

// ValidateFacts checks what the invoice says, without its source: for an
// invoice that is still being written, such as an FA(3) draft
func (inv SaleInvoice) ValidateFacts() []Problem {
	p := problems{subject: inv.subject()}
	if inv.Number == "" {
		p.add(KindInvalidInput, i18n.M("number is required"))
	}
	if inv.IssueDate.IsZero() {
		p.add(KindInvalidInput, i18n.M("issue_date is required"))
	}
	if inv.ServicePeriod.From.IsZero() || inv.ServicePeriod.To.IsZero() {
		p.add(KindInvalidInput, i18n.M("service_period.from and service_period.to are required"))
	} else if inv.ServicePeriod.To.Before(inv.ServicePeriod.From) {
		p.add(KindInvalidInput, i18n.M("service_period ends (%s) before it starts (%s)", inv.ServicePeriod.To, inv.ServicePeriod.From))
	}
	if !currencyPattern.MatchString(inv.Currency) {
		p.add(KindInvalidInput, i18n.M("currency %q is not a 3-letter code", inv.Currency))
	}
	if inv.Seller.Name == "" {
		p.add(KindInvalidInput, i18n.M("seller.name is required"))
	}
	if _, err := nip.Validate(inv.Seller.NIP); err != nil {
		p.add(KindInvalidInput, i18n.M("seller.nip: %v", err))
	}
	switch inv.VATTreatment {
	case VATReverseCharge:
		inv.validateBuyer(&p)
		inv.validateTotals(&p)
		inv.validateReverseCharge(&p)
	case VATDomestic:
		inv.validateDomesticBuyer(&p)
		inv.validateTotals(&p)
		inv.validateDomestic(&p)
		if inv.NP != "" {
			p.add(KindInvalidInput, i18n.M("np is for a reverse-charge invoice; a domestic one has its Polish rates"))
		}
	case VATExempt:
		inv.validateDomesticBuyer(&p)
		inv.validateTotals(&p)
		inv.validateExempt(&p)
	default:
		inv.validateTotals(&p)
		p.add(KindInvalidInput, i18n.M("vat_treatment %q is not supported, expected %q, %q or %q", inv.VATTreatment, VATReverseCharge, VATDomestic, VATExempt))
	}
	return p.list
}

// subject names the invoice in its problems
func (inv SaleInvoice) subject() any {
	if inv.Number == "" {
		return "invoice"
	}
	return i18n.M("invoice %s", inv.Number)
}

func (inv SaleInvoice) validateBuyer(p *problems) {
	b := inv.Buyer
	if b.Name == "" {
		p.add(KindInvalidInput, i18n.M("buyer.name is required"))
	}
	if !countryPattern.MatchString(b.Country) {
		p.add(KindInvalidInput, i18n.M("buyer.country %q is not a 2-letter code", b.Country))
		return
	}
	if b.NIP != "" {
		p.add(KindInvalidInput, i18n.M("buyer.nip is for a Polish buyer, whose invoice is vat_treatment %q or %q", VATDomestic, VATExempt))
	}
	if b.TaxID != "" && !validTaxID(b.TaxID) {
		p.add(KindInvalidInput, i18n.M("buyer.tax_id %q: expected 1 to 50 characters, single-spaced, without tabs, line breaks or spaces around it", b.TaxID))
	}
	if inv.NP != "" && inv.NP != NPI && inv.NP != NPII {
		p.add(KindInvalidInput, i18n.M("np %q is not supported, expected %q or %q", inv.NP, NPI, NPII))
		return
	}
	if b.Country == "PL" {
		p.add(KindInvalidInput, i18n.M("buyer.country PL is not supported for reverse charge services"))
		return
	}
	prefixed := strings.HasPrefix(b.VATID, b.Country) && len(b.VATID) > len(b.Country)
	if inv.NPKind() == NPII {
		if !EUBuyerCountry(b.Country) {
			p.add(KindInvalidInput, i18n.M("np II is for a buyer in another EU member state, not %s; a buyer outside the EU is np I", b.Country))
		}
		if !prefixed {
			p.add(KindInvalidInput, i18n.M("buyer.vat_id %q must start with the country code %s", b.VATID, b.Country))
		}
		if b.TaxID != "" {
			p.add(KindInvalidInput, i18n.M("buyer.tax_id is for a buyer outside the EU; an np II buyer has buyer.vat_id"))
		}
		return
	}
	// np I: a buyer outside the EU with its tax ID or none, or, as an invoice
	// prints it, one in the EU written np I; a vat_id outside the EU, as
	// inputs may hold it, is read as the buyer's tax number
	switch {
	case b.Country == "GR" || b.Country == "EL":
		p.add(KindInvalidInput, i18n.M("np I to a buyer in Greece is not supported: aga books a Greek buyer as np II"))
	case b.VATID != "" && b.TaxID != "":
		p.add(KindInvalidInput, i18n.M("buyer.vat_id and buyer.tax_id: a buyer has one number"))
	case b.VATID != "" && !prefixed:
		p.add(KindInvalidInput, i18n.M("buyer.vat_id %q must start with the country code %s; a number without it is buyer.tax_id", b.VATID, b.Country))
	}
}

// validateDomesticBuyer checks a Polish buyer: country PL and a NIP, no EU
// VAT ID
func (inv SaleInvoice) validateDomesticBuyer(p *problems) {
	b := inv.Buyer
	if b.Name == "" {
		p.add(KindInvalidInput, i18n.M("buyer.name is required"))
	}
	if b.Country != "PL" {
		p.add(KindInvalidInput, i18n.M("buyer.country %q: a domestic invoice is for a buyer seated in Poland (PL)", b.Country))
	}
	if n, err := nip.Validate(b.NIP); err != nil {
		p.add(KindInvalidInput, i18n.M("buyer.nip: %v", err))
	} else if n != b.NIP {
		p.add(KindInvalidInput, i18n.M("buyer.nip %q must be written as its 10 digits, %s", b.NIP, n))
	}
	if b.VATID != "" {
		p.add(KindInvalidInput, i18n.M("buyer.vat_id is for a buyer outside Poland; a Polish buyer has buyer.nip"))
	}
	if b.TaxID != "" {
		p.add(KindInvalidInput, i18n.M("buyer.tax_id is for a buyer outside the EU; a Polish buyer has buyer.nip"))
	}
}

// validateReverseCharge checks that an np invoice carries nothing of a
// domestic one
func (inv SaleInvoice) validateReverseCharge(p *problems) {
	for i, item := range inv.Items {
		if item.VATRate != "" {
			p.add(KindInvalidInput, i18n.M("items[%d].vat_rate: a reverse-charge line carries no Polish rate", i))
		}
		if item.Annex15 {
			p.add(KindInvalidInput, i18n.M("items[%d].annex_15 is only on a domestic invoice", i))
		}
	}
	if len(inv.VAT) > 0 || inv.GrossTotal != nil || inv.SplitPayment || inv.CashMethod {
		p.add(KindInvalidInput, i18n.M("vat, gross_total, split_payment and cash_method are only on a domestic invoice"))
	}
	if inv.ExchangeRate != nil || inv.VATInPLN {
		p.add(KindInvalidInput, i18n.M("exchange_rate and vat_in_pln are only on a domestic invoice in another currency than PLN"))
	}
}

// validateExempt checks that an invoice exempt under art. 113 carries no VAT
// of any kind: no rate on its lines, no VAT, gross (the gross is the net),
// split payment, metoda kasowa, rate or VAT payable in PLN, and no np kind;
// any NBP currency, the VAT having nothing to convert
func (inv SaleInvoice) validateExempt(p *problems) {
	for i, item := range inv.Items {
		if item.VATRate != "" {
			p.add(KindInvalidInput, i18n.M("items[%d].vat_rate: an exempt line carries no rate (P_12 \"zw\")", i))
		}
		if item.Annex15 {
			p.add(KindInvalidInput, i18n.M("items[%d].annex_15 is only on a domestic invoice", i))
		}
	}
	if len(inv.VAT) > 0 || inv.GrossTotal != nil || inv.SplitPayment || inv.CashMethod {
		p.add(KindInvalidInput, i18n.M("vat, gross_total, split_payment and cash_method are only on a domestic invoice"))
	}
	if inv.ExchangeRate != nil || inv.VATInPLN {
		p.add(KindInvalidInput, i18n.M("exchange_rate and vat_in_pln are only on a domestic invoice in another currency than PLN"))
	}
	if inv.NP != "" {
		p.add(KindInvalidInput, i18n.M("np is for a reverse-charge invoice; an exempt one has none"))
	}
	if inv.Currency == "XDR" {
		p.add(KindInvalidInput, i18n.M("currency XDR: NBP's special drawing rights are not a currency an invoice is paid in"))
	}
}

// vatPLNFits reports whether the printed VAT in PLN of rate r follows from
// rate by one of the two formulas invoices use, within a grosz per line:
// the VAT in the currency converted, as aga writes it (art. 106e ust. 11),
// or the converted net taxed
func vatPLNFits(r RateVAT, rate decimal.Decimal, lines int) bool {
	if r.VATPLN == nil {
		return false
	}
	bound := decimal.New(int64(max(lines, 1)), -2)
	percent, _ := decimal.NewFromString(r.Rate)
	byVAT := RoundGrosze(r.VAT.Mul(rate))
	byBase := RoundGrosze(r.Net.Mul(rate).Mul(percent).Div(decimal.NewFromInt(100)))
	return !r.VATPLN.Sub(byVAT).Abs().GreaterThan(bound) || !r.VATPLN.Sub(byBase).Abs().GreaterThan(bound)
}

// validateForeignCurrency checks what a domestic invoice in another
// currency adds: the VAT in PLN of every rate and the printed rate. A rate
// that does not give the printed VAT in PLN is not refused: the PLN VAT is
// what the invoice must carry, and the base follows from it then; only a
// rate whose VAT is zero cannot give one
func (inv SaleInvoice) validateForeignCurrency(p *problems, lines map[string]int) {
	if !inv.ForeignCurrency() {
		for _, r := range inv.VAT {
			if r.VATPLN != nil {
				p.add(KindInvalidInput, i18n.M("vat at %s%%: vat_pln is for an invoice in another currency than PLN", r.Rate))
			}
		}
		if inv.ExchangeRate != nil || inv.VATInPLN {
			p.add(KindInvalidInput, i18n.M("exchange_rate and vat_in_pln are only on a domestic invoice in another currency than PLN"))
		}
		return
	}
	if inv.Currency == "XDR" {
		p.add(KindInvalidInput, i18n.M("currency XDR: NBP's special drawing rights are not a currency an invoice is paid in"))
	}
	if inv.ExchangeRate != nil && !inv.ExchangeRate.IsPositive() {
		p.add(KindInvalidInput, i18n.M("exchange_rate %s must be positive", inv.ExchangeRate.Text()))
	}
	for _, r := range inv.VAT {
		switch {
		case r.VATPLN == nil:
			p.add(KindInvalidInput, i18n.M("vat at %s%%: vat_pln, the VAT in PLN as printed (P_14_xW), is required on an invoice in %s", r.Rate, inv.Currency))
		case r.VATPLN.IsNegative():
			p.add(KindInvalidInput, i18n.M("vat at %s%%: vat_pln %s must not be negative", r.Rate, r.VATPLN.StringFixed(2)))
		case r.VAT.IsZero() && !r.Net.IsZero() && (inv.ExchangeRate == nil || !vatPLNFits(r, inv.ExchangeRate.Decimal, lines[r.Rate])):
			// the base is derived from the VAT in PLN, which a zero VAT
			// cannot give
			p.add(KindInvalidInput, i18n.M("vat at %s%%: the VAT is 0.00 on a net of %s, so its base in PLN cannot follow from the VAT in PLN; the invoice needs its exchange_rate", r.Rate, r.Net.StringFixed(2)))
		}
	}
}

// validateDomestic checks a domestic invoice's rates, VAT per rate and
// gross: the sums exactly, each rate's VAT within a grosz per line of net ×
// rate, since a program may round the VAT per line
func (inv SaleInvoice) validateDomestic(p *problems) {
	nets, lines := map[string]decimal.Decimal{}, map[string]int{}
	for i, item := range inv.Items {
		if _, ok := saleVATRates[item.VATRate]; !ok {
			p.add(KindInvalidInput, i18n.M("items[%d].vat_rate %q: a domestic line carries 23, 8 or 5", i, item.VATRate))
			continue
		}
		nets[item.VATRate] = nets[item.VATRate].Add(RoundGrosze(item.Quantity.Mul(item.NetPrice.Decimal)))
		lines[item.VATRate]++
	}
	vat, seen := decimal.Zero, map[string]bool{}
	for _, r := range inv.VAT {
		rate, ok := saleVATRates[r.Rate]
		switch {
		case !ok:
			p.add(KindInvalidInput, i18n.M("vat rate %q: a domestic invoice carries 23, 8 or 5", r.Rate))
			continue
		case seen[r.Rate]:
			p.add(KindInvalidInput, i18n.M("vat lists rate %s twice", r.Rate))
			continue
		case lines[r.Rate] == 0:
			p.add(KindInvalidInput, i18n.M("vat lists rate %s, which no item has", r.Rate))
			continue
		}
		seen[r.Rate] = true
		vat = vat.Add(r.VAT.Decimal)
		if !r.Net.Equal(nets[r.Rate]) {
			p.add(KindInvalidInput, i18n.M("vat at %s%%: net %s does not match the items (%s)", r.Rate, r.Net.StringFixed(2), nets[r.Rate].StringFixed(2)))
		}
		expected := RoundGrosze(r.Net.Mul(rate).Div(decimal.NewFromInt(100)))
		if bound := decimal.New(int64(lines[r.Rate]), -2); r.VAT.Sub(expected).Abs().GreaterThan(bound) {
			p.add(KindInvalidInput, i18n.M("vat at %s%%: %s is not %s%% of %s (%s, within a grosz per line)", r.Rate, r.VAT.StringFixed(2), r.Rate, r.Net.StringFixed(2), expected.StringFixed(2)))
		}
	}
	for _, rate := range SaleVATRates {
		if lines[rate] > 0 && !seen[rate] {
			p.add(KindInvalidInput, i18n.M("vat has no entry for rate %s, which items have", rate))
		}
	}
	if inv.GrossTotal == nil {
		p.add(KindInvalidInput, i18n.M("gross_total is required on a domestic invoice"))
	} else if want := inv.NetTotal.Add(vat); !inv.GrossTotal.Equal(want) {
		p.add(KindInvalidInput, i18n.M("gross_total %s is not net_total plus the VAT (%s)", inv.GrossTotal.StringFixed(2), want.StringFixed(2)))
	}
	inv.validateForeignCurrency(p, lines)
}

func (inv SaleInvoice) validateTotals(p *problems) {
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
		if !item.NetPrice.IsPositive() {
			p.add(KindInvalidInput, i18n.M("items[%d].net_price must be positive", i))
		}
		sum = sum.Add(RoundGrosze(item.Quantity.Mul(item.NetPrice.Decimal)))
	}
	if !sum.Equal(inv.NetTotal.Decimal) {
		p.add(KindInvalidInput, i18n.M("net_total %s does not match the items (%s)", inv.NetTotal.StringFixed(2), sum.StringFixed(2)))
	}
}

// ImportMeta is import-meta/v1, written by aga next to an imported invoice
type ImportMeta struct {
	Schema     string `json:"schema"`
	Invoice    string `json:"invoice"`
	ImportedOn Date   `json:"imported_on"`
	// EnteredOn is when the invoice entered the revenue register, when that
	// was before aga imported it (a register kept elsewhere first)
	EnteredOn  *Date  `json:"entered_on,omitempty"`
	SourceFile string `json:"source_file"`
	Replaces   string `json:"replaces,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func (ImportMeta) schemaName() string { return SchemaImportMeta }

// Validate checks the metadata on its own
func (m ImportMeta) Validate() []Problem {
	p := problems{subject: i18n.M("import of %s", m.Invoice)}
	if m.Invoice == "" || m.ImportedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("invoice and imported_on are required"))
	}
	if m.Replaces != "" && m.Reason == "" {
		p.add(KindInvalidInput, i18n.M("a replacement needs a reason"))
	}
	if m.EnteredOn != nil && m.EnteredOn.After(m.ImportedOn) {
		p.add(KindInvalidInput, i18n.M("entered_on %s is after imported_on %s", m.EnteredOn, m.ImportedOn))
	}
	return p.list
}

// EntryDate is when the invoice entered the revenue register: entered_on when
// recorded, else the import date
func (m ImportMeta) EntryDate() Date {
	if m.EnteredOn != nil {
		return *m.EnteredOn
	}
	return m.ImportedOn
}

// EntryDeadline is the last day a line with revenue on revenue may enter the
// register: the 20th of the next month (§ 6 of the ewidencja przychodów
// regulation, Dz.U. 2025 poz. 1294)
func EntryDeadline(revenue Date) Date {
	return revenue.Month().Next().Day(20)
}

// CheckEnteredOn reports why d cannot be the register entry date of inv
// imported on importedOn: an entry is made from the invoice, so not before it
// was issued, and not after aga booked it
func CheckEnteredOn(inv SaleInvoice, importedOn, d Date) error {
	switch {
	case d.Before(inv.IssueDate):
		return i18n.NewError("%s entered the register on %s, before it was issued on %s", inv.Number, d, inv.IssueDate)
	case d.After(importedOn):
		return i18n.NewError("%s entered the register on %s, after aga imported it on %s", inv.Number, d, importedOn)
	}
	return nil
}

// KSeFNumber is ksef-number/v1: the number KSeF assigned to an invoice
type KSeFNumber struct {
	Schema     string `json:"schema"`
	Invoice    string `json:"invoice"`
	KSeFNumber string `json:"ksef_number"`
	RecordedOn Date   `json:"recorded_on"`
}

func (KSeFNumber) schemaName() string { return SchemaKSeFNumber }

// Validate checks the record on its own
func (k KSeFNumber) Validate() []Problem {
	p := problems{subject: i18n.M("KSeF number of %s", k.Invoice)}
	if k.Invoice == "" || k.KSeFNumber == "" || k.RecordedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("invoice, ksef_number and recorded_on are required"))
	}
	return p.list
}

// documents a payment can be for
const DocumentPurchase = "purchase"

// Payment is payment/v1: money received for a sale invoice, or paid for
// a purchase
type Payment struct {
	Schema   string `json:"schema"`
	Invoice  string `json:"invoice"`
	Date     Date   `json:"date"`
	Amount   Money  `json:"amount"`
	Currency string `json:"currency"`
	Seq      int    `json:"seq"`
	// Document is "purchase" for a purchase payment; absent for a sale
	Document string `json:"document,omitempty"`
	// Supplier is the purchase's supplier slug, which together with Invoice
	// identifies the purchase
	Supplier string `json:"supplier,omitempty"`
	// FXDifference is the stored exchange difference of a sale payment in a
	// foreign currency: computed by aga, or set by the user
	FXDifference *PaymentFXDifference `json:"fx_difference,omitempty"`
	// Part is "vat" for a payment of the VAT in PLN of a Polish sale in
	// another currency (books pay --vat-pln); absent for any other payment
	Part string `json:"part,omitempty"`
}

// PaymentPartVAT marks a payment of a Polish sale's VAT in PLN
const PaymentPartVAT = "vat"

// who set a stored exchange difference
const (
	SetByApp  = "app"
	SetByUser = "user"
)

// PaymentFXDifference is a payment's stored exchange difference (różnice
// kursowe). aga's carries the rate and the PLN value it used; the user's
// carries a reason instead, and a zero difference books nothing.
type PaymentFXDifference struct {
	Rate       *FXRate `json:"rate,omitempty"`
	PLN        *Money  `json:"pln,omitempty"`
	Difference Money   `json:"difference"`
	SetBy      string  `json:"set_by"`
	Reason     string  `json:"reason,omitempty"`
}

// Same reports whether b holds the same difference, rate and PLN value as o
func (b PaymentFXDifference) Same(o PaymentFXDifference) bool {
	sameRate := (b.Rate == nil && o.Rate == nil) || (b.Rate != nil && o.Rate != nil && b.Rate.Table == o.Rate.Table &&
		b.Rate.EffectiveDate == o.Rate.EffectiveDate && b.Rate.Rate.Equal(o.Rate.Rate.Decimal))
	samePLN := (b.PLN == nil && o.PLN == nil) || (b.PLN != nil && o.PLN != nil && b.PLN.Equal(o.PLN.Decimal))
	return b.SetBy == o.SetBy && b.Difference.Equal(o.Difference.Decimal) && sameRate && samePLN
}

// ForPurchase reports whether the payment is for a purchase
func (pay Payment) ForPurchase() bool { return pay.Document == DocumentPurchase }

func (Payment) schemaName() string { return SchemaPayment }

// Validate checks the payment on its own
func (pay Payment) Validate() []Problem {
	p := problems{subject: i18n.M("payment %s for %s", pay.Date, pay.Invoice)}
	if pay.Invoice == "" || pay.Date.IsZero() {
		p.add(KindInvalidInput, i18n.M("invoice and date are required"))
	}
	if !pay.Amount.IsPositive() {
		p.add(KindInvalidInput, i18n.M("amount must be positive"))
	}
	if !currencyPattern.MatchString(pay.Currency) {
		p.add(KindInvalidInput, i18n.M("currency %q is not a 3-letter code", pay.Currency))
	}
	if pay.Seq < 1 {
		p.add(KindInvalidInput, i18n.M("seq must be 1 or more"))
	}
	switch {
	case pay.Document != "" && !pay.ForPurchase():
		p.add(KindInvalidInput, i18n.M("document %q is not supported, expected %q or none", pay.Document, DocumentPurchase))
	case pay.ForPurchase() && (pay.Supplier == "" || Slug(pay.Supplier) != pay.Supplier):
		p.add(KindInvalidInput, i18n.M("a purchase payment needs the supplier slug, got %q", pay.Supplier))
	case !pay.ForPurchase() && pay.Supplier != "":
		p.add(KindInvalidInput, i18n.M("supplier is only for a purchase payment"))
	}
	switch {
	case pay.Part != "" && pay.Part != PaymentPartVAT:
		p.add(KindInvalidInput, i18n.M("part %q is not supported, expected %q or none", pay.Part, PaymentPartVAT))
	case pay.Part == PaymentPartVAT && (pay.ForPurchase() || pay.Currency != "PLN" || pay.FXDifference != nil):
		p.add(KindInvalidInput, i18n.M("part vat is a sale's VAT paid in PLN: currency PLN, no purchase, no fx_difference"))
	}
	if d := pay.FXDifference; d != nil {
		switch {
		case pay.ForPurchase() || pay.Currency == "PLN":
			p.add(KindInvalidInput, i18n.M("fx_difference is only for a sale payment in a foreign currency"))
		case d.SetBy == SetByApp && (d.Rate == nil || d.PLN == nil):
			p.add(KindInvalidInput, i18n.M("fx_difference set by aga needs its rate and pln"))
		case d.SetBy == SetByUser && strings.TrimSpace(d.Reason) == "":
			p.add(KindInvalidInput, i18n.M("fx_difference set by you needs a reason"))
		case d.SetBy != SetByApp && d.SetBy != SetByUser:
			p.add(KindInvalidInput, i18n.M("fx_difference set_by %q is not supported, expected %q or %q", d.SetBy, SetByApp, SetByUser))
		}
	}
	return p.list
}

// ZUSPayment is zus-payment/v1: contributions actually paid to ZUS.
// Social excludes the Labour Fund, which is not deductible from ryczałt revenue.
// Credit marks a part of the month's dues ZUS settled from an overpayment
// (dated the day ZUS applied it): it counts towards the month's dues, and
// neither in the PPE nor in the revenue the health bracket follows, as no
// money was paid.
type ZUSPayment struct {
	Schema     string `json:"schema"`
	Date       Date   `json:"date"`
	ForMonth   Month  `json:"for_month"`
	Social     Money  `json:"social"`
	LabourFund Money  `json:"labour_fund"`
	Health     Money  `json:"health"`
	Credit     bool   `json:"credit,omitempty"`
	// Path is the file the record was loaded from, so a command can take
	// that file out; never written
	Path string `json:"-"`
}

func (ZUSPayment) schemaName() string { return SchemaZUSPayment }

// Validate checks the payment on its own
func (z ZUSPayment) Validate() []Problem {
	p := problems{subject: i18n.M("ZUS payment %s", z.Date)}
	if z.Date.IsZero() || z.ForMonth.IsZero() {
		p.add(KindInvalidInput, i18n.M("date and for_month are required"))
	}
	if z.Social.IsNegative() || z.LabourFund.IsNegative() || z.Health.IsNegative() {
		p.add(KindInvalidInput, i18n.M("social, labour_fund and health cannot be negative"))
	}
	return p.list
}

// FXRate is one published exchange rate
type FXRate struct {
	Table         string `json:"table"`
	EffectiveDate Date   `json:"effective_date"`
	Rate          Rate   `json:"rate"`
}

// FXRates is fx-rates/v1: the rates one fetch returned and the date range
// it covered, so a day without a rate is known to have none
type FXRates struct {
	Schema   string   `json:"schema"`
	Source   string   `json:"source"`
	Currency string   `json:"currency"`
	Covered  Period   `json:"covered"`
	Rates    []FXRate `json:"rates"`
}

func (FXRates) schemaName() string { return SchemaFXRates }

// Validate checks the fetch record on its own
func (f FXRates) Validate() []Problem {
	p := problems{subject: i18n.M("%s rates %s..%s", f.Currency, f.Covered.From, f.Covered.To)}
	if f.Source != "nbp" {
		p.add(KindInvalidInput, i18n.M("source %q is not supported, expected \"nbp\"", f.Source))
	}
	if !currencyPattern.MatchString(f.Currency) {
		p.add(KindInvalidInput, i18n.M("currency %q is not a 3-letter code", f.Currency))
	}
	if f.Covered.From.IsZero() || f.Covered.To.IsZero() || f.Covered.To.Before(f.Covered.From) {
		p.add(KindInvalidInput, i18n.M("covered.from and covered.to must form a range"))
	}
	for _, r := range f.Rates {
		if r.EffectiveDate.Before(f.Covered.From) || r.EffectiveDate.After(f.Covered.To) {
			p.add(KindInvalidInput, i18n.M("rate of %s lies outside the covered range", r.EffectiveDate))
		}
		if r.Table == "" {
			p.add(KindInvalidInput, i18n.M("rate of %s has no table number", r.EffectiveDate))
		}
	}
	return p.list
}

// SocialRates are the social contribution rates
type SocialRates struct {
	Pension    Fraction `json:"pension"`
	Disability Fraction `json:"disability"`
	Sickness   Fraction `json:"sickness"`
	Accident   Fraction `json:"accident"`
	LabourFund Fraction `json:"labour_fund"`
}

// SocialBases are the contribution bases as fractions of the yearly wages: full
// of the forecast average wage, preferential of the minimum wage
type SocialBases struct {
	Full         Fraction `json:"full"`
	Preferential Fraction `json:"preferential"`
}

// HealthBracket is one ryczałt health contribution bracket; a nil UpTo is the
// open-ended top bracket
type HealthBracket struct {
	UpTo         *Money   `json:"up_to,omitempty"`
	BaseFraction Fraction `json:"base_fraction"`
}

// HealthParams are the ryczałt health contribution parameters
type HealthParams struct {
	Rate     Fraction        `json:"rate"`
	Brackets []HealthBracket `json:"brackets"`
}

// Params is params/v1: the yearly figures contributions depend on
type Params struct {
	Schema                string       `json:"schema"`
	Year                  int          `json:"year"`
	MinimumWage           Money        `json:"minimum_wage"`
	ForecastAverageWage   Money        `json:"forecast_average_wage"`
	Q4AverageWagePrevYear Money        `json:"q4_average_wage_prev_year"`
	SocialRates           SocialRates  `json:"social_rates"`
	SocialBases           SocialBases  `json:"social_bases"`
	Health                HealthParams `json:"health"`
	// SmallPlusRevenueLimit is the highest revenue of the previous year that
	// still allows Mały ZUS Plus in this year; needed only with a small_plus
	// record whose income year the books hold
	SmallPlusRevenueLimit *Money `json:"small_plus_revenue_limit,omitempty"`
}

func (Params) schemaName() string { return SchemaParams }

// Validate checks the parameters on their own
func (pr Params) Validate() []Problem {
	p := problems{subject: i18n.M("params %d", pr.Year)}
	if pr.Year < 2000 {
		p.add(KindInvalidInput, i18n.M("year is required"))
	}
	if !pr.MinimumWage.IsPositive() || !pr.ForecastAverageWage.IsPositive() || !pr.Q4AverageWagePrevYear.IsPositive() {
		p.add(KindInvalidInput, i18n.M("minimum_wage, forecast_average_wage and q4_average_wage_prev_year must be positive"))
	}
	if pr.SmallPlusRevenueLimit != nil && !pr.SmallPlusRevenueLimit.IsPositive() {
		p.add(KindInvalidInput, i18n.M("small_plus_revenue_limit must be positive"))
	}
	if !pr.Health.Rate.IsPositive() {
		p.add(KindInvalidInput, i18n.M("health.rate must be positive"))
	}
	if len(pr.Health.Brackets) == 0 {
		p.add(KindInvalidInput, i18n.M("health.brackets must not be empty"))
		return p.list
	}
	prev := decimal.Zero
	for i, b := range pr.Health.Brackets {
		last := i == len(pr.Health.Brackets)-1
		switch {
		case b.UpTo == nil && !last:
			p.add(KindInvalidInput, i18n.M("only the last health bracket may have no up_to"))
		case b.UpTo != nil && last:
			p.add(KindInvalidInput, i18n.M("the last health bracket must have no up_to"))
		case b.UpTo != nil && !b.UpTo.GreaterThan(prev):
			p.add(KindInvalidInput, i18n.M("health brackets must have increasing up_to"))
		}
		if b.UpTo != nil {
			prev = b.UpTo.Decimal
		}
	}
	return p.list
}

// ZUS types: full and preferential are also the legacy settings values;
// start_relief (ulga na start) and small_plus (Mały ZUS Plus) exist only in
// zus-status records
const (
	ZUSFull         = "full"
	ZUSPreferential = "preferential"
	ZUSStartRelief  = "start_relief"
	ZUSSmallPlus    = "small_plus"
)

// VAT methods
const (
	VATCash    = "cash"
	VATAccrual = "accrual"
)

// VAT filing forms: a declaration every month (JPK_V7M), or a ledger file
// every month and the declaration for the quarter (JPK_V7K, art. 99 ust. 2
// and 3 ustawy o VAT)
const (
	VATFilingMonthly   = "monthly"
	VATFilingQuarterly = "quarterly"
)

// tax points for EU services under the cash method
const (
	TaxPointCompletion = "completion"
)

// SettingsPeriod holds the settings in force from a month on
type SettingsPeriod struct {
	From Month `json:"from"`
	// ZUSType and SicknessInsurance are the legacy ZUS status, used for months
	// no zus-status record covers; new books leave them out
	ZUSType               string `json:"zus_type,omitempty"`
	SicknessInsurance     *bool  `json:"sickness_insurance,omitempty"`
	VATMethod             string `json:"vat_method"`
	EUServicesVATTaxPoint string `json:"eu_services_vat_tax_point"`
	// JPKGTU is the GTU decision for the period's own sales in JPK_V7M: [] when
	// no code applies, else the codes; absent leaves it open, and no JPK_V7M is
	// written then. Checked only when a file is written, like the jpk block.
	JPKGTU *[]string `json:"jpk_gtu,omitempty"`
	// VATFiling is the form of the VAT filing: monthly or quarterly; absent
	// is monthly, so books from before it read as they did
	VATFiling string `json:"vat_filing,omitempty"`
}

// Filing returns the period's VAT filing form, monthly when absent
func (sp SettingsPeriod) Filing() string {
	if sp.VATFiling == "" {
		return VATFilingMonthly
	}
	return sp.VATFiling
}

// HasZUS reports whether the period carries a legacy ZUS status
func (sp SettingsPeriod) HasZUS() bool { return sp.ZUSType != "" }

// Sickness reports whether the legacy status includes sickness insurance
func (sp SettingsPeriod) Sickness() bool { return sp.SicknessInsurance != nil && *sp.SicknessInsurance }

// Settings is settings/v1
type Settings struct {
	Schema      string `json:"schema"`
	TaxpayerNIP string `json:"taxpayer_nip"`
	// TaxpayerName and TaxpayerAddress head the printed register
	TaxpayerName    string   `json:"taxpayer_name,omitempty"`
	TaxpayerAddress string   `json:"taxpayer_address,omitempty"`
	RyczaltRate     Fraction `json:"ryczalt_rate"`
	// RateRules give items matching by name another rate at import
	RateRules []RateRule       `json:"rate_rules,omitempty"`
	Periods   []SettingsPeriod `json:"periods"`
	// JPK identifies the taxpayer in JPK files; checked when a file is
	// written, never in replay, so a typo does not block closing a month
	JPK *JPKTaxpayer `json:"jpk,omitempty"`
	// ZUS identifies the payer in ZUS documents, with the NIP and the jpk
	// block's name and birth date; checked when a DRA is written, never in
	// replay
	ZUS *ZUSPayer `json:"zus,omitempty"`
	// VATRegistration is the month of the registration as a czynny VAT
	// payer, from which aga knows the 12 months of art. 99 ust. 3a pkt 1;
	// optional
	VATRegistration Month `json:"vat_registration,omitzero"`
	// VATCashSince is the month the VAT cash method began, when that was
	// before the books: invoices from before the books paid in them follow
	// the cash method from then on; a settings period covering a month
	// decides it instead. Optional
	VATCashSince Month `json:"vat_cash_since,omitzero"`
}

// ZUSPayer is what a ZUS DRA identifies a sole trader paying only for
// themselves by, beyond the NIP: "należy podawać numery NIP, REGON i PESEL"
// (ZUS, "Ogólne zasady wypełniania i korygowania dokumentów
// ubezpieczeniowych"), and the nazwa skrócona given in the registration, at
// most 31 characters
type ZUSPayer struct {
	PESEL     string `json:"pesel,omitempty"`
	REGON     string `json:"regon,omitempty"`
	ShortName string `json:"short_name,omitempty"`
	// IDDocument is the identity document the registration names, if it
	// names one
	IDDocument *ZUSIDDocument `json:"id_document,omitempty"`
}

// ZUSIDDocument is the identity document of the ZUS registration (a
// foreigner's passport, say), block II 04 and 05 of every ZUS document.
// ePłatnik compares block II with the registration as it stands on the day of
// the import and drafts a ZUS ZIPA when they differ, so it is the current
// document, for a korekta of an earlier month too
type ZUSIDDocument struct {
	// Type is id_card (dowód osobisty) or passport
	Type string `json:"type,omitempty"`
	// Number is the series and number
	Number string `json:"number,omitempty"`
}

// the kinds of identity document a ZUS document names
const (
	ZUSIDCard   = "id_card"
	ZUSPassport = "passport"
)

// Code is the kind as block II 04 writes it: 1 a dowód osobisty, 2 a
// passport, "" another
func (d ZUSIDDocument) Code() string {
	switch strings.TrimSpace(d.Type) {
	case ZUSIDCard:
		return "1"
	case ZUSPassport:
		return "2"
	}
	return ""
}

// Written is the series and number as block II 05 writes it: upper case,
// without spaces
func (d ZUSIDDocument) Written() string {
	return strings.ToUpper(strings.Join(strings.Fields(d.Number), ""))
}

// CheckZUSDRA reports what the settings lack for a ZUS DRA: a complete zus
// block (a PESEL whose date of birth is the jpk block's, a REGON, the short
// name, an identity document ePłatnik would take) and the jpk block's first
// name, surname and birth date within the DRA's limits; nothing else of the
// jpk block is needed
func (s Settings) CheckZUSDRA() error {
	return s.ZUSDRAGaps().Err()
}

// ZUSDRAGaps are what the settings lack for a ZUS DRA, block by block: the
// file kept in the books refuses them (Err), a preview lists them (Warnings)
type ZUSDRAGaps struct {
	NoZUS    bool       // the settings have no zus block
	ZUS, JPK []i18n.Msg // the zus block's gaps and the jpk block's
}

// Err is CheckZUSDRA's error: nil when nothing is missing
func (g ZUSDRAGaps) Err() error {
	switch {
	case g.NoZUS:
		return i18n.Errorf(`settings.json has no zus block: add "zus": {"pesel": "…", "regon": "…", "short_name": "…"} and run aga books replay`)
	case len(g.ZUS) > 0 && len(g.JPK) > 0:
		return i18n.NewError("the zus block of settings.json: %s; the jpk block: %s", joinMsgs(g.ZUS), joinMsgs(g.JPK))
	case len(g.ZUS) > 0:
		return i18n.NewError("the zus block of settings.json: %s", joinMsgs(g.ZUS))
	case len(g.JPK) > 0:
		return i18n.NewError("for a ZUS DRA, the jpk block of settings.json: %s", joinMsgs(g.JPK))
	}
	return nil
}

// Warnings are the gaps one by one, each naming its block, as a preview
// prints them
func (g ZUSDRAGaps) Warnings() []i18n.Msg {
	var out []i18n.Msg
	if g.NoZUS {
		out = append(out, i18n.M("settings.json has no zus block, so the DRA names no PESEL, REGON or short name"))
	}
	for _, m := range g.ZUS {
		out = append(out, i18n.M("the zus block of settings.json: %s", m))
	}
	for _, m := range g.JPK {
		out = append(out, i18n.M("for a ZUS DRA, the jpk block of settings.json: %s", m))
	}
	return out
}

// ZUSDRAGaps reports, block by block, what CheckZUSDRA refuses; without a
// zus block the jpk block's gaps are still listed
func (s Settings) ZUSDRAGaps() ZUSDRAGaps {
	g := ZUSDRAGaps{NoZUS: s.ZUS == nil}
	j := s.JPK
	if j == nil {
		j = &JPKTaxpayer{}
	}
	if !g.NoZUS {
		g.ZUS = s.ZUS.gaps(j)
	}
	g.JPK = j.zusDRAGaps()
	return g
}

// gaps are what z lacks for a DRA, its PESEL checked against j's birth date
func (z ZUSPayer) gaps(j *JPKTaxpayer) []i18n.Msg {
	var issues []i18n.Msg
	switch p := strings.TrimSpace(z.PESEL); {
	case p == "":
		issues = append(issues, i18n.M("%s is missing", "pesel"))
	case !zusid.ValidPESEL(p):
		issues = append(issues, i18n.M("pesel %s is not a PESEL", p))
	case j.BirthDate != nil:
		born, _ := zusid.PESELBirthDate(p)
		if d := NewDate(born.Year(), born.Month(), born.Day()); d.String() != j.BirthDate.String() {
			issues = append(issues, i18n.M("pesel %s gives the birth date %s, not jpk.birth_date %s", p, d, *j.BirthDate))
		}
	}
	switch r := strings.TrimSpace(z.REGON); {
	case r == "":
		issues = append(issues, i18n.M("%s is missing", "regon"))
	case !zusid.ValidREGON(r):
		issues = append(issues, i18n.M("regon %s is not a REGON", r))
	}
	switch n := utf8.RuneCountInString(strings.TrimSpace(z.ShortName)); {
	case n == 0:
		issues = append(issues, i18n.M("%s is missing", "short_name"))
	case n > 31:
		issues = append(issues, i18n.M("%s is longer than %d characters", "short_name", 31))
	}
	if d := z.IDDocument; d != nil {
		issues = append(issues, checkZUSIDDocument(*d)...)
	}
	return issues
}

// zusDRAGaps are what j lacks for a DRA: the first name, surname and birth
// date, within the DRA's limits
func (j JPKTaxpayer) zusDRAGaps() []i18n.Msg {
	var jpk []i18n.Msg
	first, surname := strings.TrimSpace(j.FirstName), strings.TrimSpace(j.Surname)
	for _, f := range []struct {
		field, v string
		max      int
		allowed  string // the characters besides letters
		chars    i18n.Msg
	}{
		{"first_name", first, 22, " '", i18n.M("first_name %s may hold only letters, spaces and apostrophes", first)},
		{"surname", surname, 31, " '-", i18n.M("surname %s may hold only letters, hyphens, spaces and apostrophes", surname)},
	} {
		switch n := utf8.RuneCountInString(f.v); {
		case n == 0:
			jpk = append(jpk, i18n.M("%s is missing", f.field))
		case n > f.max:
			jpk = append(jpk, i18n.M("%s is longer than %d characters, the most a ZUS DRA takes", f.field, f.max))
		case !zusName(f.v, f.allowed):
			jpk = append(jpk, f.chars)
		}
	}
	if j.BirthDate == nil {
		jpk = append(jpk, i18n.M("%s is missing", "birth_date"))
	}
	return jpk
}

// checkZUSIDDocument reports what is wrong with the zus block's identity
// document: its kind, and a series and number of at most 9 letters and digits
func checkZUSIDDocument(d ZUSIDDocument) []i18n.Msg {
	var issues []i18n.Msg
	switch t := strings.TrimSpace(d.Type); {
	case t == "":
		issues = append(issues, i18n.M("%s is missing", "id_document.type"))
	case d.Code() == "":
		issues = append(issues, i18n.M("id_document.type %s is neither id_card nor passport", t))
	}
	switch n := d.Written(); {
	case n == "":
		issues = append(issues, i18n.M("%s is missing", "id_document.number"))
	case strings.IndexFunc(n, func(r rune) bool { return (r < 'A' || r > 'Z') && (r < '0' || r > '9') }) >= 0:
		issues = append(issues, i18n.M("id_document.number %s may hold only letters and digits", n))
	case len(n) > 9:
		issues = append(issues, i18n.M("%s is longer than %d characters", "id_document.number", 9))
	case strings.TrimSpace(d.Type) == ZUSIDCard && !zusid.ValidIDCard(n):
		issues = append(issues, i18n.M("id_document.number %s is not the series and number of an ID card", n))
	}
	return issues
}

// zusName reports whether name holds only letters, with their combining
// marks, and the characters of allowed: what ePłatnik takes in a name
// (rules WD0006_1 and WD0010_1)
func zusName(name, allowed string) bool {
	return strings.IndexFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r) && !strings.ContainsRune(allowed, r)
	}) < 0
}

// joinMsgs joins messages with "; "
func joinMsgs(list []i18n.Msg) i18n.Msg {
	out := list[0]
	for _, m := range list[1:] {
		out = i18n.M("%s; %s", out, m)
	}
	return out
}

func (Settings) schemaName() string { return SchemaSettings }

// JPKTaxpayer is the taxpayer as JPK files name them (OsobaFizyczna)
type JPKTaxpayer struct {
	FirstName     string `json:"first_name,omitempty"`
	Surname       string `json:"surname,omitempty"`
	BirthDate     *Date  `json:"birth_date,omitempty"`
	TaxOfficeCode string `json:"tax_office_code,omitempty"`
	Email         string `json:"email,omitempty"`
	Phone         string `json:"phone,omitempty"`
}

// Check reports the fields of the jpk block that a JPK file cannot carry:
// values beyond the schema's limits and, when complete, missing required
// fields
func (j *JPKTaxpayer) Check(complete bool) error { return j.check(complete, false) }

// CheckV7M reports what the jpk block lacks for JPK_V7M: what JPK_EWP needs,
// and the email, which JPK_V7M requires
func (j *JPKTaxpayer) CheckV7M() error { return j.check(true, true) }

func (j *JPKTaxpayer) check(complete, email bool) error {
	if j == nil {
		j = &JPKTaxpayer{}
	}
	var issues i18n.Msg
	add := func(m i18n.Msg) {
		if issues.IsZero() {
			issues = m
		} else {
			issues = i18n.M("%s; %s", issues, m)
		}
	}
	text := func(field, v string, max int) {
		switch n := utf8.RuneCountInString(strings.TrimSpace(v)); {
		case n == 0 && complete:
			add(i18n.M("%s is missing", field))
		case n > max:
			add(i18n.M("%s is longer than %d characters", field, max))
		}
	}
	text("first_name", j.FirstName, 30)
	text("surname", j.Surname, 81)
	if j.BirthDate == nil && complete {
		add(i18n.M("%s is missing", "birth_date"))
	}
	switch {
	case j.TaxOfficeCode == "" && complete:
		add(i18n.M("%s is missing", "tax_office_code"))
	case j.TaxOfficeCode != "" && !jpkewp4schema.TaxOfficeCodes()[j.TaxOfficeCode]:
		add(i18n.M("tax_office_code %s is not a tax office code (kod urzędu skarbowego)", j.TaxOfficeCode))
	}
	switch e := strings.TrimSpace(j.Email); {
	case e == "" && email:
		add(i18n.M("%s is missing", "email"))
	case e != "" && (utf8.RuneCountInString(e) < 3 || utf8.RuneCountInString(e) > 255 || !strings.Contains(e, "@")):
		add(i18n.M("email %s is not an email address", e))
	}
	if utf8.RuneCountInString(j.Phone) > 16 {
		add(i18n.M("%s is longer than %d characters", "phone", 16))
	}
	if issues.IsZero() {
		return nil
	}
	return i18n.NewError("the jpk block of settings.json: %s", issues)
}

// For returns the settings in force in month m: the entry with the latest From
// not after m
func (s Settings) For(m Month) (SettingsPeriod, bool) {
	var found SettingsPeriod
	ok := false
	for _, sp := range s.Periods {
		if sp.From.Compare(m) <= 0 && (!ok || found.From.Before(sp.From)) {
			found, ok = sp, true
		}
	}
	return found, ok
}

// VATFiling returns the form of month m's VAT filing: the settings period's,
// monthly when it says none or no period covers m
func (s Settings) VATFiling(m Month) string {
	sp, ok := s.For(m)
	if !ok {
		return VATFilingMonthly
	}
	return sp.Filing()
}

// Quarterly reports whether month m is filed quarterly (JPK_V7K)
func (s Settings) Quarterly(m Month) bool { return s.VATFiling(m) == VATFilingQuarterly }

// ust3aEnd returns the last of the 12 months from the VAT registration in
// which art. 99 ust. 3a pkt 1 keeps the filing monthly, and whether the
// settings name the registration
func (s Settings) ust3aEnd() (Month, bool) {
	if s.VATRegistration.IsZero() {
		return Month{}, false
	}
	return s.VATRegistration.FirstDay().AddMonths(11).Month(), true
}

// VATFilingWarnings says where month m's VAT method and filing form may not
// match the law: aga cannot verify every case of art. 99 ust. 3a, so these
// are warnings, never problems. The wording names when the 12 months of
// ust. 3a pkt 1 end, never which quarter quarterly filing starts with
func (s Settings) VATFilingWarnings(m Month) []string {
	sp, ok := s.For(m)
	if !ok {
		return nil
	}
	end, known := s.ust3aEnd()
	inside := known && !end.Before(m)
	var out []string
	switch {
	case sp.Filing() == VATFilingQuarterly && inside:
		out = append(out, i18n.Sprintf("vat_filing is quarterly for %s, within the 12 months from the VAT registration in %s (to %s), when art. 99 ust. 3a pkt 1 ustawy o VAT keeps the filing monthly; check which form you must file", m, s.VATRegistration, end))
	case sp.VATMethod == VATCash && sp.Filing() == VATFilingMonthly && known && !inside:
		out = append(out, i18n.Sprintf("vat_method is cash and vat_filing is monthly for %s: the 12 months of art. 99 ust. 3a pkt 1 from the VAT registration in %s ended with %s, and a small taxpayer on the cash method then files VAT for quarters, as JPK_V7K (art. 99 ust. 2), unless another case of ust. 3a applies (annex 15 supplies above 50,000 zł net, an import under art. 33a, a breach of the payment-terminal duty); check which form you must file, and set \"vat_filing\": \"quarterly\" in settings.json from the quarter it starts with", m, s.VATRegistration, end))
	case sp.VATMethod == VATCash && sp.Filing() == VATFilingMonthly && !known:
		out = append(out, i18n.Sprintf("vat_method is cash and vat_filing is monthly for %s: a small taxpayer on the cash method files VAT for quarters, as JPK_V7K (art. 99 ust. 2 ustawy o VAT), and monthly only in the cases of art. 99 ust. 3a, such as the 12 months from the month of VAT registration; check which form you must file, and give the month of your VAT registration as \"vat_registration\" in settings.json", m))
	}
	return out
}

// ust3aReminder reminds, in the last two of the 12 months from the VAT
// registration under the cash method, that they end: from then the cash
// method means quarterly filing. It names when they end, never the quarter
// quarterly filing starts with
func (s Settings) ust3aReminder(m Month) []string {
	sp, ok := s.For(m)
	end, known := s.ust3aEnd()
	if !ok || !known || sp.VATMethod != VATCash || sp.Filing() != VATFilingMonthly || end.Before(m) || m.Before(end.Prev()) {
		return nil
	}
	return []string{i18n.Sprintf("the 12 months of art. 99 ust. 3a pkt 1 from your VAT registration in %s end with %s: after them a small taxpayer on the cash method files VAT for quarters (JPK_V7K); ask your accountant from which quarter, and set \"vat_filing\": \"quarterly\" in settings.json from it", s.VATRegistration, end)}
}

// gtuCodes are the GTU codes of a JPK_V7M sales row (GTU_01 to GTU_13)
var gtuCodes = regexp.MustCompile(`^GTU_(0[1-9]|1[0-3])$`)

// JPKV7MGTU returns the GTU codes of month m's own sales rows in JPK_V7M, in
// order and none for "jpk_gtu": [], or why they are not known: a settings
// period without jpk_gtu leaves the decision open
func (s Settings) JPKV7MGTU(m Month) ([]string, error) {
	sp, ok := s.For(m)
	if !ok {
		return nil, i18n.Errorf("settings.json has no period for %s", m)
	}
	if sp.JPKGTU == nil {
		return nil, i18n.Errorf("settings.json: the period from %s has no jpk_gtu; add \"jpk_gtu\": [] when no GTU code applies to your sales, or the codes that do (GTU_01 to GTU_13), and run aga books replay", sp.From)
	}
	seen := map[string]bool{}
	codes := []string{}
	for _, c := range *sp.JPKGTU {
		if !gtuCodes.MatchString(c) {
			return nil, i18n.Errorf("settings.json: jpk_gtu of the period from %s: %s is not a GTU code (GTU_01 to GTU_13)", sp.From, c)
		}
		if !seen[c] {
			seen[c] = true
			codes = append(codes, c)
		}
	}
	slices.Sort(codes)
	return codes, nil
}

// Validate checks the settings on their own
func (s Settings) Validate() []Problem {
	p := problems{subject: i18n.M("settings")}
	if _, err := nip.Validate(s.TaxpayerNIP); err != nil {
		p.add(KindInvalidInput, i18n.M("taxpayer_nip: %v", err))
	}
	if !validRate(s.RyczaltRate) {
		p.add(KindInvalidInput, i18n.M("ryczalt_rate must be a supported rate as a fraction such as 0.12 (%s percent)", supportedRatesText()))
	}
	validateRules(s.RateRules, &p)
	if len(s.Periods) == 0 {
		p.add(KindInvalidInput, i18n.M("at least one settings period is required"))
	}
	seen := map[string]bool{}
	for _, sp := range s.Periods {
		if seen[sp.From.String()] {
			p.add(KindInvalidInput, i18n.M("two settings periods start in %s", sp.From))
		}
		seen[sp.From.String()] = true
		switch {
		case sp.HasZUS() && sp.ZUSType != ZUSFull && sp.ZUSType != ZUSPreferential:
			p.add(KindInvalidInput, i18n.M("zus_type %q is not supported, expected full or preferential (other types are zus-status records)", sp.ZUSType))
		case !sp.HasZUS() && sp.SicknessInsurance != nil:
			p.add(KindInvalidInput, i18n.M("sickness_insurance in the settings period from %s needs zus_type", sp.From))
		}
		if sp.VATMethod != VATCash && sp.VATMethod != VATAccrual {
			p.add(KindInvalidInput, i18n.M("vat_method %q must be cash or accrual", sp.VATMethod))
		}
		// services to businesses abroad (art. 28b, reverse charge, np I and np
		// II) are taxed in the buyer's country: they go into JPK_V7M (and np
		// II into VAT-UE) in the month the service is completed, also for a
		// taxpayer on the cash method, as art. 109 ust. 3a applies art. 19a,
		// not art. 21
		if sp.EUServicesVATTaxPoint != TaxPointCompletion {
			p.add(KindInvalidInput, i18n.M("eu_services_vat_tax_point %q is not allowed: services to businesses abroad, in the EU or outside it (art. 28b, reverse charge), are reported in the month the service is completed, also under the cash method; set it to completion", sp.EUServicesVATTaxPoint))
		}
		if sp.VATFiling != "" && sp.VATFiling != VATFilingMonthly && sp.VATFiling != VATFilingQuarterly {
			p.add(KindInvalidInput, i18n.M("vat_filing %q of the settings period from %s must be monthly or quarterly", sp.VATFiling, sp.From))
		}
	}
	validateFilingChanges(s.Periods, &p)
	return p.list
}

// validateFilingChanges refuses a change of the VAT filing form inside a
// quarter: a quarter's declaration covers its three months, so quarterly
// filing starts, and ends, with a quarter's first month. The first period's
// form is no change: it may start before the books, in the month whose ZUS
// DRA the books compute and whose VAT the earlier bookkeeping files, so
// whether the books' first month may file quarterly is checkStart's (and
// books init's)
func validateFilingChanges(periods []SettingsPeriod, p *problems) {
	sorted := slices.Clone(periods)
	slices.SortFunc(sorted, func(a, b SettingsPeriod) int { return a.From.Compare(b.From) })
	if len(sorted) == 0 {
		return
	}
	prev := sorted[0].Filing()
	for _, sp := range sorted[1:] {
		form := sp.Filing()
		if form != prev && !sp.From.IsQuarterStart() {
			if form == VATFilingQuarterly {
				p.add(KindInvalidInput, i18n.M("the settings period from %s starts quarterly VAT filing inside a quarter: a quarter is filed whole, so quarterly filing starts with January, April, July or October", sp.From))
			} else {
				p.add(KindInvalidInput, i18n.M("the settings period from %s returns to monthly VAT filing inside a quarter: a quarter is filed whole, so monthly filing starts again with January, April, July or October", sp.From))
			}
		}
		prev = form
	}
}

// correction targets
const (
	CorrectOriginal = "original"
	CorrectCurrent  = "current"
)

// Correction is correction/v1: how to carry a change to an invoice in a
// closed month
type Correction struct {
	Schema    string `json:"schema"`
	Invoice   string `json:"invoice"`
	Period    Month  `json:"period"`
	Target    string `json:"target"`
	DecidedOn Date   `json:"decided_on"`
	Reason    string `json:"reason"`
}

func (Correction) schemaName() string { return SchemaCorrection }

// Validate checks the decision on its own
func (c Correction) Validate() []Problem {
	p := problems{subject: i18n.M("correction of %s in %s", c.Invoice, c.Period)}
	if c.Invoice == "" || c.Period.IsZero() || c.DecidedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("invoice, period and decided_on are required"))
	}
	if c.Target != CorrectOriginal && c.Target != CorrectCurrent {
		p.add(KindInvalidInput, i18n.M("target %q must be original or current", c.Target))
	}
	if strings.TrimSpace(c.Reason) == "" {
		p.add(KindInvalidInput, i18n.M("reason is required"))
	}
	return p.list
}

// Opening is opening/v1: the month the books start and, for a start in
// the middle of a year, the balances carried in from bookkeeping kept before
type Opening struct {
	Schema         string `json:"schema"`
	Start          Month  `json:"start"`
	RegisterLastLP int    `json:"register_last_lp"`
	YTDRevenue     Money  `json:"ytd_revenue"`
	PITCarry       Money  `json:"pit_carry"`
	// VATCarryIn is the VAT surplus the earlier bookkeeping carried into the
	// start month (its P_39); it may carry into January too
	VATCarryIn WholePLN `json:"vat_carry_in,omitzero"`
	// YTDSocialPaid is the social contributions paid in the start year before
	// the start, which reduce the revenue the health contribution follows
	YTDSocialPaid Money `json:"ytd_social_paid,omitzero"`
	// PrevYearRevenueAfterSocial is the revenue of the year before the start
	// year less the social contributions paid in it, as the earlier
	// bookkeeping's DRAs show it (April's block XII 22, December's XI 13): the
	// health contribution of a year in the previous_year mode, of the
	// December before a January start, and the April rozliczenie roczne
	// follow it. Books made before it hold PrevYearRevenue and
	// PrevYearSocialPaid instead, read as their difference; never both forms
	PrevYearRevenueAfterSocial *Money `json:"prev_year_revenue_after_social,omitempty"`
	PrevYearRevenue            *Money `json:"prev_year_revenue,omitempty"`
	PrevYearSocialPaid         *Money `json:"prev_year_social_paid,omitempty"`
	// YTDHealthDeclared is the health contributions the earlier bookkeeping
	// declared in the start year for the months aga does not compute: the
	// April rozliczenie roczne of that year needs them. The year before the
	// start has a health-declared record of its own, the whole year
	YTDHealthDeclared *Money `json:"ytd_health_declared,omitempty"`
	// DomesticSalesYTD is the start year's sales to Polish businesses, net,
	// before the start: the art. 113 limit counts them
	DomesticSalesYTD *Money `json:"domestic_sales_ytd,omitempty"`
}

func (Opening) schemaName() string { return SchemaOpening }

// Validate checks the opening on its own
func (o Opening) Validate() []Problem {
	p := problems{subject: i18n.M("opening")}
	if o.Start.IsZero() {
		p.add(KindInvalidInput, i18n.M("start is required"))
		return p.list
	}
	if o.VATCarryIn.IsNegative() {
		p.add(KindInvalidInput, i18n.M("vat_carry_in cannot be negative"))
	}
	for _, m := range []*Money{o.PrevYearRevenueAfterSocial, o.PrevYearRevenue, o.PrevYearSocialPaid, o.YTDHealthDeclared, &o.YTDSocialPaid, o.DomesticSalesYTD} {
		if m != nil && m.IsNegative() {
			p.add(KindInvalidInput, i18n.M("prev_year_revenue_after_social, prev_year_revenue, prev_year_social_paid, ytd_social_paid, ytd_health_declared and domestic_sales_ytd cannot be negative"))
			break
		}
	}
	if o.PrevYearRevenueAfterSocial != nil && (o.PrevYearRevenue != nil || o.PrevYearSocialPaid != nil) {
		p.add(KindInvalidInput, i18n.M("prev_year_revenue_after_social takes the place of prev_year_revenue and prev_year_social_paid: remove them"))
	}
	if o.RegisterLastLP < 0 || o.YTDRevenue.IsNegative() || o.PITCarry.IsNegative() {
		p.add(KindInvalidInput, i18n.M("register_last_lp, ytd_revenue and pit_carry cannot be negative"))
	}
	if o.Start == NewMonth(o.Start.Year(), 1) && (o.RegisterLastLP != 0 || !o.YTDRevenue.IsZero() || !o.PITCarry.IsZero() || !o.YTDSocialPaid.IsZero() ||
		(o.YTDHealthDeclared != nil && !o.YTDHealthDeclared.IsZero())) {
		p.add(KindInvalidInput, i18n.M("a January start carries nothing over: register_last_lp, ytd_revenue, ytd_social_paid, ytd_health_declared and pit_carry must be 0 (unused deductions of the previous year go to PIT-28)"))
	}
	return p.list
}

// SmallPlusData is what a Mały ZUS Plus base is computed from. The revenue
// and the days are needed only when the books do not hold the income year;
// business_days also overrides the count aga makes (it cannot see a
// suspension). AnnualRevenue is the year's przychód, from which aga computes
// the income (art. 18c ust. 12: half the revenue under ryczałt).
// AnnualIncome comes from records written before annual_revenue: it may hold
// the income or the revenue, so a year the books do not hold needs
// annual_revenue.
type SmallPlusData struct {
	IncomeYear    int    `json:"income_year"`
	AnnualRevenue *Money `json:"annual_revenue,omitempty"`
	AnnualIncome  *Money `json:"annual_income,omitempty"`
	BusinessDays  *int   `json:"business_days,omitempty"`
}

// ZUSStatus is zus-status/v1: the ZUS status from a month on, until the
// next record
type ZUSStatus struct {
	Schema            string         `json:"schema"`
	From              Month          `json:"from"`
	Type              string         `json:"type"`
	SicknessInsurance bool           `json:"sickness_insurance,omitempty"`
	BusinessStart     *Date          `json:"business_start,omitempty"`
	Since             *Month         `json:"since,omitempty"`
	SmallPlus         *SmallPlusData `json:"small_plus,omitempty"`
}

func (ZUSStatus) schemaName() string { return SchemaZUSStatus }

// Validate checks the record on its own; transitions and limits need the
// other records and are checked in replay
func (z ZUSStatus) Validate() []Problem {
	p := problems{subject: i18n.M("ZUS status %s", z.From)}
	if z.From.IsZero() {
		p.add(KindInvalidInput, i18n.M("from is required"))
		return p.list
	}
	forbid := func(set bool, field string) {
		if set {
			p.add(KindInvalidInput, i18n.M("%s is not used with type %s", field, z.Type))
		}
	}
	// the business starts with its first ZUS status
	if z.BusinessStart != nil && z.BusinessStart.Month() != z.From {
		p.add(KindInvalidInput, i18n.M("from must be the month of business_start %s", z.BusinessStart))
	}
	switch z.Type {
	case ZUSFull:
		forbid(z.Since != nil, "since")
		forbid(z.SmallPlus != nil, "small_plus")
	case ZUSPreferential:
		forbid(z.SmallPlus != nil, "small_plus")
		if z.Since != nil && z.BusinessStart != nil {
			p.add(KindInvalidInput, i18n.M("since is not used here: the records show when preferencyjny ZUS began"))
		}
		if z.Since != nil && z.From.Before(*z.Since) {
			p.add(KindInvalidInput, i18n.M("since %s is after from %s", z.Since, z.From))
		}
	case ZUSStartRelief:
		forbid(z.Since != nil, "since")
		forbid(z.SmallPlus != nil, "small_plus")
		if z.SicknessInsurance {
			p.add(KindInvalidInput, i18n.M("ulga na start has no social insurance, so no sickness insurance"))
		}
		if z.BusinessStart == nil {
			p.add(KindInvalidInput, i18n.M("business_start is required for start_relief"))
		}
	case ZUSSmallPlus:
		forbid(z.BusinessStart != nil, "business_start")
		forbid(z.Since != nil, "since")
		if z.SmallPlus == nil {
			p.add(KindInvalidInput, i18n.M("small_plus is required for type small_plus"))
			break
		}
		if z.SmallPlus.IncomeYear != z.From.Year()-1 {
			p.add(KindInvalidInput, i18n.M("small_plus.income_year must be %d, the year before from", z.From.Year()-1))
		}
		if z.SmallPlus.AnnualIncome != nil && z.SmallPlus.AnnualIncome.IsNegative() {
			p.add(KindInvalidInput, i18n.M("small_plus.annual_income cannot be negative"))
		}
		if z.SmallPlus.AnnualRevenue != nil && z.SmallPlus.AnnualRevenue.IsNegative() {
			p.add(KindInvalidInput, i18n.M("small_plus.annual_revenue cannot be negative"))
		}
		if d := z.SmallPlus.BusinessDays; d != nil && (*d < 1 || *d > 366) {
			p.add(KindInvalidInput, i18n.M("small_plus.business_days must be 1 to 366"))
		}
	default:
		p.add(KindInvalidInput, i18n.M("type %q must be full, preferential, start_relief or small_plus", z.Type))
	}
	return p.list
}

// RegisterAdjustment is register-adjustment/v1: a register line aga
// cannot derive, such as a correction of a month kept before the books
type RegisterAdjustment struct {
	Schema   string `json:"schema"`
	Date     Date   `json:"date"`
	Document string `json:"document"`
	Amount   Money  `json:"amount"`
	// Rate is the line's ryczałt rate; files written before rates were
	// recorded have none and follow the settings
	Rate   Fraction `json:"rate,omitzero"`
	Reason string   `json:"reason"`
}

// rate returns the adjustment's ryczałt rate: its own, else the settings
// default of a file written before rates were recorded
func (a RegisterAdjustment) rate(settings *Settings) Fraction {
	if !a.Rate.IsZero() || settings == nil {
		return a.Rate
	}
	return settings.RyczaltRate
}

func (RegisterAdjustment) schemaName() string { return SchemaAdjustment }

// Validate checks the adjustment on its own
func (a RegisterAdjustment) Validate() []Problem {
	p := problems{subject: i18n.M("adjustment %s %s", a.Date, a.Document)}
	if a.Date.IsZero() || strings.TrimSpace(a.Document) == "" {
		p.add(KindInvalidInput, i18n.M("date and document are required"))
	}
	if a.Amount.IsZero() {
		p.add(KindInvalidInput, i18n.M("amount must not be zero"))
	}
	if strings.TrimSpace(a.Reason) == "" {
		p.add(KindInvalidInput, i18n.M("reason is required"))
	}
	if !a.Rate.IsZero() && !validRate(a.Rate) {
		p.add(KindInvalidInput, i18n.M("rate %s is not a supported ryczałt rate", a.Rate))
	}
	return p.list
}

var unsafeFileChars = regexp.MustCompile(`[^A-Za-z0-9.-]`)

// FileStem maps an invoice number to the stem of its input file names
func FileStem(number string) string {
	return unsafeFileChars.ReplaceAllString(number, "-")
}

// ErrStemCollision means two invoice numbers would share input file names
var ErrStemCollision = i18n.NewError("invoice numbers map to the same file name")

// CheckStemCollision returns ErrStemCollision when number maps to the same file
// stem as one of existing but is a different number
func CheckStemCollision(number string, existing []string) error {
	stem := FileStem(number)
	for _, other := range existing {
		if other != number && FileStem(other) == stem {
			return i18n.Wrap(ErrStemCollision, "%v: %q and %q", ErrStemCollision, number, other)
		}
	}
	return nil
}

// MarshalDocument renders an input document canonically: indented, with a
// trailing newline, so files aga writes diff cleanly
func MarshalDocument(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

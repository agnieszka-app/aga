package fa3

import (
	"fmt"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/shopspring/decimal"
)

// SchemaView is the schema name of the client copy contract
const SchemaView = "invoice-view/v1"

// ViewStatus is the KSeF state a client copy shows
type ViewStatus string

const (
	// ViewAccepted: the invoice has a KSeF number
	ViewAccepted ViewStatus = "accepted"
	// ViewPending: KSeF has the invoice and has not assigned a number yet;
	// the QR code carries the label OFFLINE
	ViewPending ViewStatus = "pending"
	// ViewDraft: the invoice is not in KSeF; no QR code, the copy is a draft
	ViewDraft ViewStatus = "draft"
)

// ViewMode is what a caller accepts besides an accepted invoice
type ViewMode int

const (
	// ViewOnlyAccepted refuses anything but an accepted invoice
	ViewOnlyAccepted ViewMode = iota
	// ViewAllowPending also shows an invoice KSeF is still checking
	ViewAllowPending
	// ViewAllowDraft shows any invoice; one not accepted is a draft
	ViewAllowDraft
)

// pendingLabel is the text KSeF prescribes under the QR code of an invoice
// without a KSeF number yet
const pendingLabel = "OFFLINE"

// InvoiceView is invoice-view/v1: everything a renderer needs to lay out
// the client copy of an FA(3) invoice, with the legal content precomputed
type InvoiceView struct {
	Schema        string       `json:"schema"`
	Number        string       `json:"number"`
	IssueDate     books.Date   `json:"issue_date"`
	ServicePeriod books.Period `json:"service_period"`
	Currency      string       `json:"currency"`
	Seller        ViewParty    `json:"seller"`
	Buyer         ViewParty    `json:"buyer"`
	Items         []ViewItem   `json:"items"`
	NetTotal      books.Money  `json:"net_total"`
	AmountDue     books.Money  `json:"amount_due"`
	VATTreatment  string       `json:"vat_treatment"`
	Notes         []string     `json:"notes"`
	Payment       ViewPayment  `json:"payment"`
	KSeF          ViewKSeF     `json:"ksef"`
	Source        books.Source `json:"source"`
	// RateSummary is the "W tym" table: the totals per VAT rate
	RateSummary []ViewRateTotal `json:"rate_summary,omitempty"`
	// AmountDueWords is the amount due in words, Polish and English
	AmountDueWords *AmountWords `json:"amount_due_words,omitempty"`
	// ExchangeRate and VATPLN are a Polish invoice in another currency's
	// rate and its VAT in PLN (art. 106e ust. 11); VATPayableInPLN says its
	// VAT is payable in PLN, to Payment.VATAccount
	ExchangeRate    *books.Rate  `json:"exchange_rate,omitempty"`
	VATPLN          *books.Money `json:"vat_pln,omitempty"`
	VATPayableInPLN bool         `json:"vat_payable_in_pln,omitempty"`
	// Issuer, Paid and Outstanding come from the books, not the XML: the name
	// under the issuer's signature and what was paid so far (WithBooks);
	// with the VAT payable in PLN, Paid and Outstanding are the net's, and
	// OutstandingVATPLN the VAT in PLN still unpaid
	Issuer            string       `json:"issuer,omitempty"`
	Paid              *books.Money `json:"paid,omitempty"`
	Outstanding       *books.Money `json:"outstanding,omitempty"`
	OutstandingVATPLN *books.Money `json:"outstanding_vat_pln,omitempty"`
	// Correction is set on a correction invoice: Items are its changed items
	// after the correction, NetTotal and AmountDue the difference
	Correction *ViewCorrection `json:"correction,omitempty"`
}

// ViewCorrection is what the copy of a correction invoice shows besides the
// state after it: the invoice it corrects, why, and each changed item before
// and after
type ViewCorrection struct {
	Corrects          string     `json:"corrects"`
	CorrectsIssueDate books.Date `json:"corrects_issue_date"`
	CorrectsKSeF      string     `json:"corrects_ksef_number"`
	Reason            string     `json:"reason"`
	Before            []ViewItem `json:"before"`
	After             []ViewItem `json:"after"`
	// BuyerBefore is the buyer before a correction of its name or address
	BuyerBefore *ViewParty  `json:"buyer_before,omitempty"`
	Difference  books.Money `json:"difference"`
	// DifferenceWords is the difference without its sign, in words: to pay
	// when it is positive, to be refunded when it is negative
	DifferenceWords AmountWords `json:"difference_words"`
}

// ViewRateTotal is one line of the totals per VAT rate
type ViewRateTotal struct {
	VATRate string      `json:"vat_rate"`
	Net     books.Money `json:"net"`
	VAT     books.Money `json:"vat"`
	Gross   books.Money `json:"gross"`
	// VATPLN is the rate's VAT in PLN on an invoice in another currency
	VATPLN *books.Money `json:"vat_pln,omitempty"`
}

// WithBooks adds what the books know to the view: the issuer's name and the
// amount paid so far, with what is left to pay; owedVATPLN, set when the
// VAT is payable in PLN, is the VAT in PLN still unpaid, and paid is then
// the net paid, what is left of the net
func (v InvoiceView) WithBooks(issuer string, paid books.Money, owedVATPLN *books.Money) InvoiceView {
	v.Issuer = issuer
	due := v.AmountDue
	if owedVATPLN != nil {
		due = v.NetTotal
		v.OutstandingVATPLN = owedVATPLN
	}
	left := books.NewMoney(due.Sub(paid.Decimal))
	if left.IsNegative() {
		left = books.NewMoney(decimal.Zero)
	}
	v.Paid, v.Outstanding = &paid, &left
	return v
}

// ViewParty is the seller or the buyer as printed
type ViewParty struct {
	Name string `json:"name"`
	// VATID is the EU VAT number with its prefix (PL… for the seller)
	VATID string `json:"vat_id"`
	NIP   string `json:"nip,omitempty"`
	// TaxID is the tax number of a buyer outside the EU (np I), when it has one
	TaxID   string   `json:"tax_id,omitempty"`
	Country string   `json:"country"`
	Address []string `json:"address"`
	// Contact is the seller's e-mail and phone (FA(3) DaneKontaktowe)
	Contact *Contact `json:"contact,omitempty"`
}

// ViewItem is an invoice line as printed
type ViewItem struct {
	Number    int         `json:"number"`
	Name      string      `json:"name"`
	Quantity  string      `json:"quantity"`
	Unit      string      `json:"unit,omitempty"`
	NetPrice  books.Money `json:"net_price"`
	NetAmount books.Money `json:"net_amount"`
	// VATRate is the printed rate: "np" (not taxed in Poland)
	VATRate string `json:"vat_rate"`
	// VATAmount and GrossAmount are 0 and the net amount: np has no Polish VAT
	VATAmount   books.Money `json:"vat_amount"`
	GrossAmount books.Money `json:"gross_amount"`
}

// ViewPayment is the printed payment block
type ViewPayment struct {
	Method      string     `json:"method"`
	DueDate     books.Date `json:"due_date"`
	BankAccount string     `json:"bank_account"`
	SWIFT       string     `json:"swift,omitempty"`
	BankName    string     `json:"bank_name,omitempty"`
	// VATAccount is the PLN account for the VAT of a Polish invoice in
	// another currency whose VAT is payable in PLN
	VATAccount *Account `json:"vat_account,omitempty"`
}

// ViewKSeF is the KSeF block: status, number and the verification QR code
type ViewKSeF struct {
	Status      ViewStatus  `json:"status"`
	Number      string      `json:"number,omitempty"`
	Environment string      `json:"environment,omitempty"`
	AcceptedAt  *time.Time  `json:"accepted_at,omitempty"`
	QR          *ViewQRCode `json:"qr,omitempty"`
}

// ViewQRCode is KOD I: the verification link, the text printed under the code,
// and the code as SVG and as a module matrix for renderers without SVG
type ViewQRCode struct {
	URL     string  `json:"url"`
	Label   string  `json:"label"`
	SVG     string  `json:"svg"`
	Modules [][]int `json:"modules"`
}

// printed annotations, in Polish and English
var (
	noteReverseCharge = "Odwrotne obciążenie / Reverse charge"
	noteNotTaxed      = "np – usługi, o których mowa w art. 100 ust. 1 pkt 4 ustawy o VAT / not subject to Polish VAT: services under art. 100(1)(4) of the Polish VAT Act"
	// noteNotTaxedNPI is np I's: services to a business outside the EU,
	// supplied where the buyer is (art. 28b)
	noteNotTaxedNPI = "np – usługi, do których stosuje się art. 28b ustawy o VAT, świadczone poza terytorium kraju / not subject to Polish VAT: services under art. 28b of the Polish VAT Act, supplied outside Poland"
	noteCash        = "Metoda kasowa / Cash accounting"
	// noteExempt is an exempt invoice's annotation, with the provision it
	// cites (art. 106e ust. 1 pkt 19)
	noteExempt = "Zwolnienie z VAT: %s / Exempt from VAT under art. 113 of the Polish VAT Act"
	// noteSplitPayment is the statutory wording of art. 106e ust. 1 pkt 18a,
	// printed in Polish whatever else the copy says
	noteSplitPayment = "mechanizm podzielonej płatności / split payment"
)

// View builds the client copy of an FA(3) invoice aga wrote. sub is its
// KSeF record, or nil when it was not sent; mode says whether a pending or
// unsent invoice may be shown
func View(xml []byte, file string, sub *ksef.Submission, mode ViewMode) (InvoiceView, error) {
	if IsCorrectionXML(xml) {
		return correctionView(xml, file, sub, mode)
	}
	inv, err := Parse(xml, file)
	if err != nil {
		return InvoiceView{}, err
	}
	d, _, err := ToDraft(xml)
	if err != nil {
		return InvoiceView{}, err
	}
	if sub != nil {
		if err := sub.Check(xml, inv.Seller.NIP); err != nil {
			return InvoiceView{}, err
		}
	}

	v := InvoiceView{
		Schema: SchemaView, Number: inv.Number, IssueDate: inv.IssueDate, ServicePeriod: inv.ServicePeriod,
		Currency: inv.Currency, NetTotal: inv.NetTotal, AmountDue: inv.Gross(), VATTreatment: inv.VATTreatment,
		Seller: ViewParty{Name: d.Seller.Name, NIP: d.Seller.NIP, VATID: "PL" + d.Seller.NIP, Country: "PL", Address: lines(d.Seller.Address),
			Contact: d.Seller.Contact},
		Buyer: buyerParty(d.Buyer),
		Notes: notesOf(inv.NPKind(), inv.SplitPayment),
		Payment: ViewPayment{Method: "transfer", DueDate: d.Payment.DueDate, BankAccount: d.Payment.BankAccount,
			SWIFT: d.Payment.SWIFT, BankName: d.Payment.BankName, VATAccount: d.Payment.VATAccount},
		Source: inv.Source,
	}
	if inv.ForeignCurrency() {
		v.ExchangeRate, v.VATPLN, v.VATPayableInPLN = inv.ExchangeRate, vatPLNTotal(inv.VAT), inv.VATPayableInPLN()
	}
	if d.CashAccounting != nil && *d.CashAccounting {
		v.Notes = append(v.Notes, noteCash)
	}
	zero := books.NewMoney(decimal.Zero)
	for i, item := range inv.Items {
		v.Items = append(v.Items, viewItem(i+1, item))
	}
	v.RateSummary = []ViewRateTotal{{VATRate: "np", Net: inv.NetTotal, VAT: zero, Gross: inv.NetTotal}}
	switch {
	case inv.PolishVAT():
		v.RateSummary = rateSummary(inv.VAT)
	case inv.Exempt():
		v.RateSummary[0].VATRate = rateExempt
		v.Notes = append(v.Notes, fmt.Sprintf(noteExempt, d.exemptionBasis()))
		for i := range v.Items {
			v.Items[i].VATRate = rateExempt
		}
	}
	words, err := InWords(v.AmountDue, inv.Currency)
	if err != nil {
		return InvoiceView{}, err
	}
	v.AmountDueWords = &words
	return withKSeF(v, xml, sub, mode, inv.Seller.NIP)
}

// viewItem is item as row n prints it: a domestic line with its rate and
// the VAT of its own net (the invoice's VAT is per rate, in the summary)
func viewItem(n int, item books.InvoiceItem) ViewItem {
	net := books.NewMoney(LineAmount(item))
	v := ViewItem{Number: n, Name: item.Name, Quantity: item.Quantity.String(), Unit: item.Unit,
		NetPrice: item.NetPrice, NetAmount: net, VATRate: "np", VATAmount: books.NewMoney(decimal.Zero), GrossAmount: net}
	if item.VATRate != "" {
		vat := books.RoundGrosze(net.Mul(decimal.RequireFromString(item.VATRate)).Div(decimal.NewFromInt(100)))
		v.VATRate, v.VATAmount, v.GrossAmount = item.VATRate, books.NewMoney(vat), books.NewMoney(net.Add(vat))
	}
	return v
}

// buyerParty is the buyer as printed
func buyerParty(b Buyer) ViewParty {
	return ViewParty{Name: b.Name, NIP: b.NIP, VATID: b.VATID, TaxID: b.TaxID, Country: b.Country, Address: lines(b.Address)}
}

// notesOf are the annotations a copy prints: reverse charge and np, with
// its article, on an invoice taxed abroad (np, "I" or "II"); split payment
// on a domestic one that carries it (np empty)
func notesOf(np string, split bool) []string {
	switch {
	case np == books.NPI:
		return []string{noteReverseCharge, noteNotTaxedNPI}
	case np != "":
		return []string{noteReverseCharge, noteNotTaxed}
	case split:
		return []string{noteSplitPayment}
	}
	return []string{}
}

// rateSummary is the "W tym" table of a domestic invoice: its net, VAT and
// gross per rate, as printed
func rateSummary(rates []books.RateVAT) []ViewRateTotal {
	var out []ViewRateTotal
	for _, r := range rates {
		out = append(out, ViewRateTotal{VATRate: r.Rate, Net: r.Net, VAT: r.VAT, Gross: books.NewMoney(r.Net.Add(r.VAT.Decimal)), VATPLN: r.VATPLN})
	}
	return out
}

// vatPLNTotal is the VAT in PLN of every rate, nil when none carries it
func vatPLNTotal(rates []books.RateVAT) *books.Money {
	var total *books.Money
	for _, r := range rates {
		if r.VATPLN == nil {
			continue
		}
		sum := r.VATPLN.Decimal
		if total != nil {
			sum = sum.Add(total.Decimal)
		}
		m := books.NewMoney(sum)
		total = &m
	}
	return total
}

// correctionView builds the client copy of a correction invoice aga wrote
func correctionView(xml []byte, file string, sub *ksef.Submission, mode ViewMode) (InvoiceView, error) {
	p, err := ParseCorrection(xml, file)
	if err != nil {
		return InvoiceView{}, err
	}
	if sub != nil {
		if err := sub.Check(xml, p.Seller.NIP); err != nil {
			return InvoiceView{}, err
		}
	}
	domestic := p.Buyer.NIP != ""
	treatment, np := books.VATReverseCharge, books.NPII
	switch {
	case domestic:
		treatment, np = books.VATDomestic, ""
	case p.Buyer.VATID == "":
		np = books.NPI
	}
	v := InvoiceView{
		Schema: SchemaView, Number: p.Number, IssueDate: p.IssueDate, ServicePeriod: p.ServicePeriod,
		Currency: p.Currency, NetTotal: p.Difference, AmountDue: p.GrossDifference, VATTreatment: treatment,
		Seller: ViewParty{Name: p.Seller.Name, NIP: p.Seller.NIP, VATID: "PL" + p.Seller.NIP, Country: "PL", Address: lines(p.Seller.Address),
			Contact: p.Seller.Contact},
		Buyer:  buyerParty(p.Buyer),
		Notes:  notesOf(np, false),
		Source: p.Source,
	}
	if p.CashAccounting != nil && *p.CashAccounting {
		v.Notes = append(v.Notes, noteCash)
	}
	if p.Payment != nil {
		v.Payment = ViewPayment{Method: "transfer", DueDate: p.Payment.DueDate, BankAccount: p.Payment.BankAccount,
			SWIFT: p.Payment.SWIFT, BankName: p.Payment.BankName, VATAccount: p.Payment.VATAccount}
	}
	if p.ExchangeRate != nil {
		v.ExchangeRate, v.VATPLN, v.VATPayableInPLN = p.ExchangeRate, vatPLNTotal(p.VATDelta), p.Payment != nil && p.Payment.VATAccount != nil
	}
	c := &ViewCorrection{Corrects: p.Corrects.Number, CorrectsIssueDate: p.Corrects.IssueDate, CorrectsKSeF: p.Corrects.KSeFNumber,
		Reason: p.Reason, Difference: p.Difference}
	for i, row := range p.Rows {
		c.Before = append(c.Before, viewItem(i+1, row.Before))
		c.After = append(c.After, viewItem(i+1, row.After))
	}
	if p.BuyerBefore != nil {
		before := buyerParty(*p.BuyerBefore)
		c.BuyerBefore = &before
	}
	if c.DifferenceWords, err = InWords(books.NewMoney(p.GrossDifference.Abs()), p.Currency); err != nil {
		return InvoiceView{}, err
	}
	v.Items = c.After
	zero := books.NewMoney(decimal.Zero)
	v.RateSummary = []ViewRateTotal{{VATRate: "np", Net: p.Difference, VAT: zero, Gross: p.Difference}}
	if domestic {
		v.RateSummary = rateSummary(p.VATDelta)
	}
	v.Correction = c
	return withKSeF(v, xml, sub, mode, p.Seller.NIP)
}

// withKSeF adds the KSeF block to v: its status, number and verification
// code, refusing what mode does not allow
func withKSeF(v InvoiceView, xml []byte, sub *ksef.Submission, mode ViewMode, sellerNIP string) (InvoiceView, error) {
	status := ViewDraft
	switch {
	case sub == nil:
	case sub.Status == ksef.StatusAccepted:
		status = ViewAccepted
	case sub.Status == ksef.StatusPending:
		status = ViewPending
	}
	switch {
	case status == ViewPending && mode == ViewOnlyAccepted:
		return InvoiceView{}, i18n.NewError("invoice %s has no KSeF number yet; finish it with aga ksef send, or show it with the OFFLINE label (--pending)", v.Number)
	case status == ViewDraft && mode != ViewAllowDraft && sub == nil:
		return InvoiceView{}, i18n.NewError("invoice %s was not sent to KSeF; send it with aga ksef send, or show it as a draft (--draft)", v.Number)
	case status == ViewDraft && mode != ViewAllowDraft:
		return InvoiceView{}, i18n.NewError("invoice %s is %s in KSeF, without a KSeF number; show it as a draft (--draft)", v.Number, sub.Status)
	}

	v.KSeF.Status = status
	if status == ViewDraft {
		return v, nil
	}
	v.KSeF.Environment = string(sub.Environment)
	url := VerificationURL(sub.Environment, sellerNIP, v.IssueDate.Time(), xml)
	label := pendingLabel
	if status == ViewAccepted {
		v.KSeF.Number, v.KSeF.AcceptedAt, label = sub.KSeFNumber, sub.AcceptedAt, sub.KSeFNumber
	}
	code, err := EncodeQR(url)
	if err != nil {
		return InvoiceView{}, err
	}
	v.KSeF.QR = &ViewQRCode{URL: url, Label: label, SVG: code.SVG, Modules: code.Modules}
	return v, nil
}

func lines(a Address) []string {
	if a.Line2 == "" {
		return []string{a.Line1}
	}
	return []string{a.Line1, a.Line2}
}

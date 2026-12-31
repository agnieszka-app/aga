package invoices

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// CorrectionOptions are the choices of one correction invoice
type CorrectionOptions struct {
	// Today is the default issue date
	Today     books.Date
	Number    string
	IssueDate books.Date
	// Cause is books.CauseMistake or books.CauseLater; a change of amounts
	// needs one
	Cause  string
	Reason string
	// Item is the item, from 1, that Price, Qty and Name change; 0 means the
	// only one
	Item  int
	Price *books.Money
	Qty   *books.Fraction
	Name  string
	// Rate is the item's new VAT rate, on an invoice to a Polish buyer
	Rate string
	// BeforeBooking says that no VAT of a domestic invoice is booked yet on
	// the correction's issue date, so the correction makes no row of its own
	BeforeBooking bool
	// CashMethod is the books' VAT method of a month, for the invoice that
	// follows a correction to zero
	CashMethod func(books.Month) bool
	// FXRate is NBP's rate source of the invoice that follows a correction
	// to zero (SaleOptions.Rate); the correction itself takes the corrected
	// invoice's rate (art. 31b ust. 1)
	FXRate func(currency string, ref books.Date) (books.Rate, error)
	// VATStatus and ExemptionBasis are the books' VAT status of a day and
	// the provision an exempt invoice cites, for the invoice that follows a
	// correction to zero (SaleOptions)
	VATStatus      func(books.Date) (exempt, mixed bool)
	ExemptionBasis func(books.Date) string
	// Zero corrects every item to zero
	Zero bool
	// Buyer takes the buyer from today's client record: a new name or
	// address is corrected in place, a new VAT ID or country by a correction
	// to zero and a new invoice
	Buyer bool
	// Period is the right month of the services: a correction to zero and a
	// new invoice for that month
	Period *books.Month
	// NextNumber is the number of the new invoice following a correction to
	// zero; empty takes the next of its pattern
	NextNumber string
}

// Correction is the draft of a correction invoice and, after a correction to
// zero for a wrong month or VAT ID, the draft of the invoice that follows it
type Correction struct {
	Record SaleRecord
	Next   *SaleRecord
}

// NewCorrection makes the draft of a correction of original, an invoice
// aga issued that KSeF accepted with ksefNumber. issued are the
// corrections of it already in KSeF, in the order they were issued: the
// correction starts from the invoice as the latest of them left it. c is the
// client of original, nil for a one-off draft; existing are the sales of the
// records and the books
func NewCorrection(original SaleRecord, ksefNumber string, issued []SaleRecord, p Profile, c *Client, nip string, existing []Existing, o CorrectionOptions) (Correction, error) {
	if original.IsCorrection() {
		return Correction{}, i18n.NewError("%s is a correction; correct its invoice %s instead", original.Number(), original.Draft.Correction.Corrects.Number)
	}
	if strings.TrimSpace(o.Reason) == "" {
		return Correction{}, i18n.NewError("--reason is required: it is printed on the correction (PrzyczynaKorekty)")
	}
	if o.Rate != "" && !original.Draft.PolishVAT() {
		return Correction{}, i18n.NewError("--vat-rate is for an invoice to a Polish buyer; %s is taxed in the buyer's country", original.Number())
	}
	switch strings.TrimSuffix(o.Rate, "%") {
	case "", "23", "8", "5":
		o.Rate = strings.TrimSuffix(o.Rate, "%")
	default:
		return Correction{}, i18n.NewError("--vat-rate %q: a Polish invoice's item is at 23, 8 or 5", o.Rate)
	}
	amounts := o.Price != nil || o.Qty != nil || o.Rate != ""
	changesItem := amounts || o.Name != ""
	zeroNew := o.Period != nil
	var buyer *fa3.Buyer
	if o.Buyer {
		if c == nil {
			return Correction{}, i18n.NewError("invoice %s was made without a client; --buyer takes the buyer from a client record", original.Number())
		}
		b := buyerOf(*c)
		buyer = &b
	}

	state := original.Draft
	if n := len(issued); n > 0 {
		state = issued[n-1].Draft
	}
	if buyer != nil && (buyer.VATID != state.Buyer.VATID || buyer.NIP != state.Buyer.NIP || buyer.TaxID != state.Buyer.TaxID || buyer.Country != state.Buyer.Country) {
		zeroNew = true
	}
	switch {
	case (o.Zero || o.Period != nil) && (changesItem || o.Buyer):
		return Correction{}, i18n.NewError("--zero and --period correct the whole invoice; they take no other change")
	case zeroNew && changesItem:
		return Correction{}, i18n.NewError("a new VAT ID, NIP or country makes a correction to zero and a new invoice; it takes no other change")
	case o.Zero && o.Period != nil:
		return Correction{}, i18n.NewError("--period makes a correction to zero and a new invoice; --zero is not needed")
	case (o.Zero || zeroNew) && o.Cause == books.CauseLater:
		return Correction{}, i18n.NewError("--cause later is not for --zero, --period or a new VAT ID: those correct a mistake")
	case amounts && o.Cause == "":
		return Correction{}, i18n.NewError("an amount change needs --cause mistake (an error on the invoice) or --cause later (agreed after the sale)")
	case o.Cause != "" && o.Cause != books.CauseMistake && o.Cause != books.CauseLater:
		return Correction{}, i18n.NewError("--cause %q must be mistake or later", o.Cause)
	}

	issue := o.IssueDate
	if issue.IsZero() {
		issue = o.Today
	}
	d := state
	d.Correction = nil
	d.IssueDate = issue
	d.ServicePeriod = original.Draft.ServicePeriod
	d.Items = append([]books.InvoiceItem(nil), state.Items...)
	account := p.payment(d.Currency)
	d.Payment.BankAccount, d.Payment.SWIFT, d.Payment.BankName = account.BankAccount, account.SWIFT, account.BankName
	if d.Payment.VATAccount != nil {
		// the corrected invoice's term, today's PLN account
		if a, ok := p.Payment.AccountFor("PLN"); ok {
			d.Payment.VATAccount = &fa3.Account{BankAccount: a.BankAccount, SWIFT: a.SWIFT, BankName: a.BankName}
		}
	}
	d.Payment.DueDate = issue.AddDays(termDaysOf(p, c))
	cause := o.Cause
	switch {
	case o.Zero || zeroNew:
		cause = books.CauseMistake
		for i := range d.Items {
			d.Items[i].Quantity = books.NewFraction(decimal.Zero)
		}
	case changesItem:
		if err := applyItem(&d, SaleOptions{Item: o.Item, Price: o.Price, Qty: o.Qty}); err != nil {
			return Correction{}, err
		}
		i := o.Item - 1
		if o.Item == 0 {
			i = 0
		}
		if o.Name != "" {
			d.Items[i].Name = strings.TrimSpace(o.Name)
		}
		if o.Rate != "" {
			d.Items[i].VATRate = o.Rate
		}
	}
	var buyerBefore *fa3.Buyer
	if buyer != nil && !zeroNew && (buyer.Name != state.Buyer.Name || buyer.Address != state.Buyer.Address) {
		before := state.Buyer
		buyerBefore, d.Buyer = &before, *buyer
	}
	if !amountsChange(state.Items, d.Items) {
		if o.Cause != "" && !o.Zero && !zeroNew {
			return Correction{}, i18n.NewError("--cause is only for a change of amounts")
		}
		if !o.Zero && !zeroNew {
			cause = ""
		}
	}
	d.Correction = &fa3.Correction{
		Cause:       cause,
		Reason:      strings.TrimSpace(o.Reason),
		Corrects:    fa3.Corrected{Number: original.Number(), IssueDate: original.Draft.IssueDate, KSeFNumber: ksefNumber},
		ItemsBefore: state.Items,
		BuyerBefore: buyerBefore,
	}
	if d.PolishVAT() {
		// the figures before are the state's, after them the items', at the
		// corrected invoice's rate (state's), never NBP's of today
		d.ComputeDomestic()
		d.Correction.VATBefore, d.Correction.BeforeBooking = state.VAT, o.BeforeBooking && cause != ""
	}

	pattern, err := ParsePattern(CorrectionNumberingOf(p, c))
	if err != nil {
		return Correction{}, err
	}
	numbers := numbersOf(existing)
	d.Number = strings.TrimSpace(o.Number)
	if d.Number == "" {
		d.Number = pattern.Next(issue, d.ServicePeriod.To.Month(), numbers)
	}
	if err := checkNumber(d.Number, numbers); err != nil {
		return Correction{}, err
	}
	kor := SaleRecord{Schema: SchemaSale, Client: original.Client, Draft: d}
	if len(d.ChangedItems()) == 0 && buyerBefore == nil {
		return Correction{}, i18n.NewError("the correction changes nothing")
	}
	if err := validated(kor); err != nil {
		return Correction{}, err
	}
	if !zeroNew {
		return Correction{Record: kor}, nil
	}

	// the new invoice: the items and buyer the invoice should have had, for
	// the right month, numbered by the client's pattern
	next := state
	next.Correction = nil
	next.Items = append([]books.InvoiceItem(nil), state.Items...)
	if buyer != nil {
		next.Buyer = *buyer
	}
	month := original.Draft.ServicePeriod.To.Month()
	if o.Period != nil {
		month = *o.Period
	}
	client := Client{}
	if c != nil {
		client = *c
	}
	rec, err := NewSale(p, client, nip, append(existing, Existing{Number: kor.Number(), Correction: true}), SaleOptions{
		Today: issue, IssueDate: issue, Period: &month, Number: o.NextNumber, From: &next, Booking: original.Booking, Again: true,
		CashMethod: o.CashMethod, Rate: o.FXRate, VATStatus: o.VATStatus, ExemptionBasis: o.ExemptionBasis,
	})
	if err != nil {
		return Correction{}, err
	}
	rec.Client = original.Client
	kor.FollowedBy = rec.Number()
	return Correction{Record: kor, Next: &rec}, nil
}

// amountsChange reports whether any item's net amount, or its VAT rate,
// differs between before and after
func amountsChange(before, after []books.InvoiceItem) bool {
	for i := range after {
		if i < len(before) && (!fa3.LineAmount(before[i]).Equal(fa3.LineAmount(after[i])) || before[i].VATRate != after[i].VATRate) {
			return true
		}
	}
	return false
}

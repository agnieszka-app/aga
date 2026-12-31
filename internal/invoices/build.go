package invoices

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// Existing is a sale the books or the records already hold, for the next
// number, the next service period and the double-invoicing guard
type Existing struct {
	Number string
	// Client is the client id of a record; empty for a books sale, which is
	// matched by its Buyer (books.SameBuyer); a record of a sale issued
	// elsewhere fetched before the books kept its buyer's country has
	// BuyerTaxID only, KSeF's identifier of the buyer, compared with the
	// client's Identifier as before
	Client        string
	Buyer         books.BuyerRef
	BuyerTaxID    string
	ServicePeriod books.Period
	// IssueDate is set for a sale issued elsewhere that KSeF has, which has no
	// service period, unless it is skipped
	IssueDate books.Date
	// Correction marks a correction invoice, Zeroed an invoice corrected to
	// zero: neither invoices its client for a month
	Correction bool
	Zeroed     bool
}

// invoices reports whether e invoices its client for its service period
func (e Existing) invoices() bool { return !e.Correction && !e.Zeroed }

// ItemChange is the quantity and net price of one item of a draft
type ItemChange struct {
	Qty   books.Fraction
	Price books.Money
}

// SaleOptions are the choices of one invoice; zero values take the defaults
type SaleOptions struct {
	// Today is the default issue date
	Today     books.Date
	Number    string
	IssueDate books.Date
	Period    *books.Month
	DueDate   books.Date
	// Item is the item, from 1, that Price and Qty change; 0 means the only one
	Item  int
	Price *books.Money
	Qty   *books.Fraction
	// Items set the quantity and net price of the template's items by
	// position, as an invoice issued elsewhere has them: items past the
	// template's are left out, the template's past them stay as they are
	Items []ItemChange
	// Booking overrides the record's booking choices that are set
	Booking Booking
	// Again allows a second invoice for the same client and service period
	Again bool
	// TakenNumberOK lets the draft take a number another sale holds, for a
	// comparison that reports it rather than an invoice that is made
	TakenNumberOK bool
	// From is a one-off draft, taken as it is except for the number and dates
	// the options give
	From *fa3.Draft
	// CashMethod reports whether the books settle VAT by the cash method in
	// a month: a domestic draft's "metoda kasowa" follows its service-end
	// month; nil is accrual
	CashMethod func(books.Month) bool
	// Rate is NBP's rate of currency for reference date ref, the latest
	// table before it (art. 31a), which a domestic draft in another
	// currency than PLN converts its VAT at
	Rate func(currency string, ref books.Date) (books.Rate, error)
	// VATStatus reports the books' VAT status of a day: exempt under art.
	// 113, or mixed, the first day of a loss by the limit, which may still
	// have exempt sales; nil is active
	VATStatus func(books.Date) (exempt, mixed bool)
	// Exempt asks for an exempt invoice on a mixed day
	Exempt bool
	// ExemptionBasis is the provision an exempt invoice completed on a day
	// cites (FA(3) P_19A); nil is ust. 1
	ExemptionBasis func(books.Date) string
}

// setTreatment makes a Polish buyer's draft exempt or taxed by the VAT
// status of the day its services end, as the books will check it: exempt
// on a day of the exemption, and on the day the limit is passed when asked
// (o.Exempt); an exempt draft carries no rate, VAT, split payment, rate of
// exchange, PLN account or metoda kasowa, and the provision it cites
func setTreatment(d *fa3.Draft, o SaleOptions) error {
	if !d.PolishBuyer() {
		if o.Exempt {
			return i18n.Errorf("--exempt is for an invoice to a Polish business; services taxed abroad are np whatever the VAT status")
		}
		return nil
	}
	end := d.ServicePeriod.To
	exempt, mixed := false, false
	if o.VATStatus != nil {
		exempt, mixed = o.VATStatus(end)
	}
	if o.Exempt && !exempt && !mixed {
		return i18n.Errorf("the services end on %s, a day of Polish VAT: an exempt invoice is only for a day of the exemption, or the day its limit is passed", end)
	}
	if !exempt && !(mixed && o.Exempt) {
		if d.Exempt() {
			for _, item := range d.Items {
				if item.VATRate == "" {
					return i18n.Errorf("the services end on %s, a day of Polish VAT, and the draft is exempt, its items without a rate: make it again from the client (aga invoice new --client)", end)
				}
			}
			d.VATTreatment, d.ExemptionBasis = books.VATDomestic, ""
		}
		return nil
	}
	d.VATTreatment = books.VATExempt
	for i := range d.Items {
		d.Items[i].VATRate, d.Items[i].Annex15 = "", false
	}
	no := false
	d.VAT, d.GrossTotal, d.SplitPayment, d.ExchangeRate, d.VATInPLN, d.CashAccounting = nil, nil, false, nil, false, &no
	d.Payment.VATAccount = nil
	d.ExemptionBasis = fa3.DefaultExemptionBasis
	if o.ExemptionBasis != nil {
		d.ExemptionBasis = o.ExemptionBasis(end)
	}
	return nil
}

// setDomestic makes a domestic draft's "metoda kasowa" what the books say
// for its service-end month, and computes its VAT; the profile's flag is for
// np invoices only. In another currency than PLN the VAT is converted at
// NBP's rate for the date the rule gives (o.Rate), and with the VAT payable
// in PLN (vatInPLN, or split payment) the profile's PLN account is printed
// for it
func setDomestic(d *fa3.Draft, o SaleOptions, p Profile, vatInPLN bool) error {
	if !d.PolishVAT() {
		return nil
	}
	cash := o.CashMethod != nil && o.CashMethod(d.ServicePeriod.To.Month())
	d.CashAccounting = &cash
	foreign := d.Currency != "PLN"
	if foreign {
		if o.Rate == nil {
			return i18n.Errorf("a draft in %s needs NBP's rate for its VAT, which this command does not ask", d.Currency)
		}
		rate, err := o.Rate(d.Currency, d.SaleInvoice().VATRateDate(cash))
		if err != nil {
			return err
		}
		d.ExchangeRate = &rate
	}
	d.ComputeDomestic()
	if !foreign {
		return nil
	}
	d.VATInPLN, d.Payment.VATAccount = vatInPLN && !d.SplitPayment, nil
	if d.VATPayableInPLN() {
		a, ok := p.Payment.AccountFor("PLN")
		if !ok {
			return i18n.Errorf("the VAT of this invoice is payable in PLN, and the profile has no account for PLN invoices: add it with aga invoice profile set --currency PLN --bank-account …")
		}
		d.Payment.VATAccount = &fa3.Account{BankAccount: a.BankAccount, SWIFT: a.SWIFT, BankName: a.BankName}
	}
	return nil
}

// draftVATInPLN reports a draft whose VAT is payable in PLN by its own term:
// marked so, or printing the PLN account for it
func draftVATInPLN(d fa3.Draft) bool { return d.VATInPLN || d.Payment.VATAccount != nil }

// accountOf refuses a draft in a currency the profile has no account for
func accountOf(p Profile, currency string) error {
	if _, ok := p.Payment.AccountFor(currency); ok {
		return nil
	}
	if currency == fa3.CurrencyEUR {
		return i18n.Errorf("the profile has no account for EUR invoices: add it with aga invoice profile set --bank-account …")
	}
	return i18n.Errorf("the profile has no account for %s invoices: add it with aga invoice profile set --currency %s --bank-account …", currency, currency)
}

// serviceMonth is the month of c's next invoice issued on issue: period when
// given, else the month after its latest invoice, when that is the issue
// month or the one before (invoiced early in the next month); after a pause,
// or when the issue month is invoiced already, the issue month
func serviceMonth(c Client, existing []Existing, issue books.Date, period *books.Month) books.Month {
	if period != nil {
		return *period
	}
	month := issue.Month()
	if latest, ok := latestPeriod(c, existing); ok {
		if next := latest.Month().Next(); next == month || next.Next() == month {
			return next
		}
	}
	return month
}

// NewSale makes the draft of a new invoice for client c from the profile p
// and c's template. nip is the books' NIP; existing are the sales the records
// and the books hold
func NewSale(p Profile, c Client, nip string, existing []Existing, o SaleOptions) (SaleRecord, error) {
	pattern, err := ParsePattern(numberingOf(p, &c))
	if err != nil {
		return SaleRecord{}, err
	}
	issue := o.IssueDate
	if issue.IsZero() {
		issue = o.Today
	}
	month := serviceMonth(c, existing, issue, o.Period)

	d := fromTemplate(p, c, nip)
	if o.From != nil {
		d = *o.From
	}
	d.IssueDate = issue
	d.ServicePeriod = books.Period{From: month.FirstDay(), To: month.LastDay()}
	d.Payment.DueDate = o.DueDate
	if o.DueDate.IsZero() {
		d.Payment.DueDate = issue.AddDays(termDays(p, c))
	}
	if err := applyItem(&d, o); err != nil {
		return SaleRecord{}, err
	}
	if o.From == nil {
		if err := accountOf(p, d.Currency); err != nil {
			return SaleRecord{}, err
		}
	}
	vatInPLN := c.VATPayableInPLN()
	if o.From != nil {
		vatInPLN = draftVATInPLN(*o.From)
	}
	if err := setTreatment(&d, o); err != nil {
		return SaleRecord{}, err
	}
	if err := setDomestic(&d, o, p, vatInPLN); err != nil {
		return SaleRecord{}, err
	}

	numbers := numbersOf(existing)
	d.Number = strings.TrimSpace(o.Number)
	if d.Number == "" {
		d.Number = pattern.Next(issue, month, numbers)
	}
	// a second invoice for the client and month is the first question, the
	// number the second
	rec := SaleRecord{Schema: SchemaSale, Client: c.ID, Draft: d, Booking: o.Booking}
	if err := checkAgain(rec, c, existing, o.Again); err != nil {
		return SaleRecord{}, err
	}
	if !o.TakenNumberOK {
		if err := checkNumber(d.Number, numbers); err != nil {
			return SaleRecord{}, err
		}
	}
	return rec, validated(rec)
}

// ReplaceSale makes old's draft again: seller, bank and buyer from today's
// profile and client c, the items, number and dates of old unless the options
// change them. A new issue date without a due date moves the due date by the
// payment term. existing must not hold old itself
func ReplaceSale(old SaleRecord, p Profile, c *Client, nip string, existing []Existing, o SaleOptions) (SaleRecord, error) {
	d := old.Draft
	if o.From != nil {
		d = *o.From
	} else {
		fresh := fromTemplate(p, Client{}, nip)
		account := p.payment(d.Currency)
		d.Seller, d.Payment.BankAccount, d.Payment.SWIFT, d.Payment.BankName = fresh.Seller, account.BankAccount, account.SWIFT, account.BankName
		d.CashAccounting = fresh.CashAccounting
		if c != nil {
			d.Buyer = buyerOf(*c)
		}
	}
	d.IssueDate, d.ServicePeriod, d.Payment.DueDate = old.Draft.IssueDate, old.Draft.ServicePeriod, old.Draft.Payment.DueDate
	if !o.IssueDate.IsZero() {
		d.IssueDate = o.IssueDate
		d.Payment.DueDate = d.IssueDate.AddDays(termDaysOf(p, c))
	}
	if o.Period != nil {
		d.ServicePeriod = books.Period{From: o.Period.FirstDay(), To: o.Period.LastDay()}
	}
	if !o.DueDate.IsZero() {
		d.Payment.DueDate = o.DueDate
	}
	if err := applyItem(&d, o); err != nil {
		return SaleRecord{}, err
	}
	if o.From == nil {
		if err := accountOf(p, d.Currency); err != nil {
			return SaleRecord{}, err
		}
	}
	vatInPLN := draftVATInPLN(old.Draft)
	switch {
	case o.From != nil:
		vatInPLN = draftVATInPLN(*o.From)
	case c != nil:
		vatInPLN = c.VATPayableInPLN()
	}
	if c != nil && d.Exempt() && c.Polish() {
		// the client's items carry their rates, which a taxed day needs
		d.Items = append([]books.InvoiceItem(nil), c.Items...)
		if err := applyItem(&d, o); err != nil {
			return SaleRecord{}, err
		}
	}
	if err := setTreatment(&d, o); err != nil {
		return SaleRecord{}, err
	}
	if err := setDomestic(&d, o, p, vatInPLN); err != nil {
		return SaleRecord{}, err
	}

	numbers := numbersOf(existing)
	d.Number = old.Draft.Number
	if n := strings.TrimSpace(o.Number); n != "" {
		d.Number = n
	} else if d.IssueDate != old.Draft.IssueDate || d.ServicePeriod != old.Draft.ServicePeriod {
		number, err := renumber(numberingOf(p, c), old.Draft, d, numbers)
		if err != nil {
			return SaleRecord{}, err
		}
		d.Number = number
	}
	if err := checkNumber(d.Number, numbers); err != nil {
		return SaleRecord{}, err
	}

	rec := SaleRecord{Schema: SchemaSale, Client: old.Client, Draft: d, Booking: old.Booking}
	if c != nil {
		rec.Client = c.ID
	}
	if o.Booking.Rate != "" {
		rec.Booking.Rate = o.Booking.Rate
	}
	if o.Booking.ItemRates != nil {
		rec.Booking.ItemRates = o.Booking.ItemRates
	}
	if o.Booking.PIT != "" {
		rec.Booking.PIT = o.Booking.PIT
	}
	if c != nil {
		if err := checkAgain(rec, *c, existing, o.Again); err != nil {
			return SaleRecord{}, err
		}
	}
	return rec, validated(rec)
}

// fromTemplate is the draft p and c make, without its number and dates
func fromTemplate(p Profile, c Client, nip string) fa3.Draft {
	cash := p.CashAccounting
	items := make([]books.InvoiceItem, len(c.Items))
	copy(items, c.Items)
	treatment := books.VATReverseCharge
	if c.Polish() {
		treatment = books.VATDomestic
	}
	return fa3.Draft{
		Schema:         fa3.SchemaDraft,
		Currency:       c.CurrencyOf(),
		Seller:         fa3.Seller{Name: p.Seller.Name, NIP: nip, Address: p.Seller.Address, Contact: p.Seller.Contact},
		Buyer:          buyerOf(c),
		Items:          items,
		VATTreatment:   treatment,
		CashAccounting: &cash,
		Payment:        p.payment(c.CurrencyOf()),
	}
}

func buyerOf(c Client) fa3.Buyer {
	return fa3.Buyer{Name: c.Name, Country: c.Country, VATID: c.VATID, NIP: c.NIP, TaxID: c.TaxID, Address: c.Address}
}

// termDays is c's payment term, else p's
func termDays(p Profile, c Client) int {
	if c.TermDays != nil {
		return *c.TermDays
	}
	return p.Payment.TermDays
}

// renumber is the number of draft d made again from old with other dates: a
// number the pattern made for old's dates follows the new dates when the
// dates it shows changed; any other number stays
func renumber(numbering string, old, d fa3.Draft, numbers []string) (string, error) {
	pattern, err := ParsePattern(numbering)
	if err != nil {
		return "", err
	}
	service := d.ServicePeriod.To.Month()
	n, ok := pattern.Made(old.Number, old.IssueDate, old.ServicePeriod.To.Month())
	if !ok || pattern.Format(d.IssueDate, service, n) == old.Number {
		return old.Number, nil
	}
	return pattern.Next(d.IssueDate, service, numbers), nil
}

// numberingOf is the pattern of client c's invoice numbers: c's own, else the
// profile's; a nil c (a one-off draft made again) takes the profile's
func numberingOf(p Profile, c *Client) string {
	if c != nil && c.Numbering != "" {
		return c.Numbering
	}
	return p.Numbering
}

// CorrectionNumberingOf is the pattern of the numbers of client c's
// correction invoices: c's own, else the profile's
func CorrectionNumberingOf(p Profile, c *Client) string {
	if c != nil && c.CorrectionNumbering != "" {
		return c.CorrectionNumbering
	}
	return p.CorrectionPattern()
}

func termDaysOf(p Profile, c *Client) int {
	if c == nil {
		return p.Payment.TermDays
	}
	return termDays(p, *c)
}

// applyItem sets the items' quantities and prices o.Items gives, then
// changes the price or quantity of the item o names
func applyItem(d *fa3.Draft, o SaleOptions) error {
	for i, ch := range o.Items {
		if i == len(d.Items) {
			break
		}
		d.Items[i].Quantity, d.Items[i].NetPrice = ch.Qty, ch.Price
	}
	if o.Price == nil && o.Qty == nil {
		return nil
	}
	i := o.Item - 1
	switch {
	case o.Item == 0 && len(d.Items) != 1:
		return i18n.NewError("the invoice has %d items; say which one with --item", len(d.Items))
	case o.Item == 0:
		i = 0
	case o.Item < 0 || o.Item > len(d.Items):
		return i18n.NewError("the invoice has no item %d; it has %d", o.Item, len(d.Items))
	}
	if o.Price != nil {
		d.Items[i].NetPrice = *o.Price
	}
	if o.Qty != nil {
		d.Items[i].Quantity = *o.Qty
	}
	return nil
}

// latestPeriod is the service period of c's latest invoice
func latestPeriod(c Client, existing []Existing) (books.Date, bool) {
	var latest books.Date
	for _, e := range existing {
		if forClient(e, c) && e.invoices() && e.ServicePeriod.To.After(latest) {
			latest = e.ServicePeriod.To
		}
	}
	return latest, !latest.IsZero()
}

func forClient(e Existing, c Client) bool {
	switch {
	case e.Client != "" && e.Client == c.ID:
		return true
	case e.Buyer.Country != "":
		return books.SameBuyer(e.Buyer, c.Ref())
	}
	return e.BuyerTaxID != "" && e.BuyerTaxID == c.Identifier()
}

func numbersOf(existing []Existing) []string {
	numbers := make([]string, len(existing))
	for i, e := range existing {
		numbers[i] = e.Number
	}
	return numbers
}

// checkNumber refuses a number already used, or one sharing its file names
// with another
func checkNumber(number string, numbers []string) error {
	for _, n := range numbers {
		if n == number {
			return i18n.NewError("invoice number %s is already used; give another with --number", number)
		}
	}
	return books.CheckStemCollision(number, numbers)
}

// checkAgain refuses a second invoice for c and the same service period
// unless again
func checkAgain(rec SaleRecord, c Client, existing []Existing, again bool) error {
	if again {
		return nil
	}
	for _, e := range existing {
		if forClient(e, c) && e.invoices() && e.ServicePeriod == rec.Draft.ServicePeriod {
			return i18n.NewError("%s already has invoice %s for %s; add --again for a second one", c.Name, e.Number, rec.Draft.ServicePeriod.From.Month())
		}
	}
	return nil
}

// validated returns rec's problems as one error
func validated(rec SaleRecord) error {
	probs := rec.Validate()
	if len(probs) == 0 {
		return nil
	}
	var msgs []string
	for _, p := range probs {
		msgs = append(msgs, books.ProblemText(p))
	}
	return i18n.Errorf("the invoice would not be valid:\n  %s", strings.Join(msgs, "\n  "))
}

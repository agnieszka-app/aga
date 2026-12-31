package invoices

import (
	"errors"
	"io/fs"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaProfile is the schema of ProfilePath
const SchemaProfile = "invoice-profile/v1"

// DefaultNumbering is the numbering pattern of a new profile
const DefaultNumbering = "FV/{yyyy}/{mm}/{nnn}"

// DefaultCorrectionNumbering is the numbering pattern of correction invoices
// when the profile names none
const DefaultCorrectionNumbering = "KOR/{yyyy}/{mm}/{nnn}"

// ProfileSeller is the seller as every invoice names it; the NIP is the
// books' own, from the settings
type ProfileSeller struct {
	Name    string       `json:"name"`
	Address fa3.Address  `json:"address"`
	Contact *fa3.Contact `json:"contact,omitempty"`
}

// ProfilePayment is where buyers pay and how many days after the issue date
// they have, unless their client record says otherwise. BankAccount, SWIFT
// and BankName are the account for EUR invoices; Accounts holds the account
// of each other currency, so an invoice takes the account of its own
// currency and never another's
type ProfilePayment struct {
	BankAccount string `json:"bank_account,omitempty"`
	SWIFT       string `json:"swift,omitempty"`
	BankName    string `json:"bank_name,omitempty"`
	TermDays    int    `json:"term_days"`
	// Accounts are the accounts of currencies other than EUR, by currency
	Accounts map[string]ProfileAccount `json:"accounts,omitempty"`
}

// ProfileAccount is a bank account buyers pay to, and its bank
type ProfileAccount struct {
	BankAccount string `json:"bank_account"`
	SWIFT       string `json:"swift,omitempty"`
	BankName    string `json:"bank_name,omitempty"`
}

// AccountFor is the account of invoices in currency: the top-level one for
// EUR, Accounts' for any other; ok is false without one, and no other
// currency's account stands in for it
func (p ProfilePayment) AccountFor(currency string) (ProfileAccount, bool) {
	if currency == fa3.CurrencyEUR {
		return ProfileAccount{BankAccount: p.BankAccount, SWIFT: p.SWIFT, BankName: p.BankName}, p.BankAccount != ""
	}
	a, ok := p.Accounts[currency]
	return a, ok
}

// payment is the draft's payment of an invoice in currency, without its due
// date; empty without an account for currency
func (p Profile) payment(currency string) fa3.Payment {
	a, _ := p.Payment.AccountFor(currency)
	return fa3.Payment{BankAccount: a.BankAccount, SWIFT: a.SWIFT, BankName: a.BankName}
}

// Profile is invoice-profile/v1: the seller's side of every invoice
// aga issues
type Profile struct {
	Schema string        `json:"schema"`
	Seller ProfileSeller `json:"seller"`
	// Issuer is the name under the issuer's signature on the printed copy;
	// empty means the name from the jpk block of the settings, else the seller
	Issuer    string         `json:"issuer,omitempty"`
	Payment   ProfilePayment `json:"payment"`
	Numbering string         `json:"numbering"`
	// CorrectionNumbering is the pattern of correction invoice numbers;
	// empty means DefaultCorrectionNumbering
	CorrectionNumbering string `json:"correction_numbering,omitempty"`
	// CashAccounting marks new invoices "metoda kasowa"; false unless your
	// accountant says otherwise (see fa draft)
	CashAccounting bool `json:"cash_accounting"`
}

func (Profile) schemaName() string { return SchemaProfile }

// Validate checks the profile on its own and as the seller of a draft, so a
// valid profile makes valid invoices
func (p Profile) Validate() []books.Problem {
	var probs []books.Problem
	add := func(msg i18n.Msg) { probs = append(probs, books.InputProblem(ProfilePath, msg)) }
	if p.Numbering == "" {
		add(i18n.M("numbering is required, such as %s", DefaultNumbering))
	} else if _, err := ParsePattern(p.Numbering); err != nil {
		add(errorMsg(err))
	}
	if p.CorrectionNumbering != "" {
		if _, err := ParsePattern(p.CorrectionNumbering); err != nil {
			add(i18n.M("correction_numbering: %v", errorMsg(err)))
		}
	}
	if p.Payment.TermDays < 0 {
		add(i18n.M("payment.term_days %d is negative", p.Payment.TermDays))
	}
	for currency, a := range p.Payment.Accounts {
		field := "payment.accounts." + currency
		switch {
		case currency == fa3.CurrencyEUR:
			add(i18n.M("%s: the account for EUR invoices is payment.bank_account", field))
		case !currencyPattern.MatchString(currency):
			add(i18n.M("%s: %s is not a 3-letter currency code", field, currency))
		}
		for _, msg := range fa3.AccountProblems(field, a.BankAccount, a.SWIFT, a.BankName) {
			add(msg)
		}
	}
	if p.Payment.BankAccount == "" && len(p.Payment.Accounts) == 0 {
		add(i18n.M("the profile has no bank account: set one with aga invoice profile set --bank-account (for EUR invoices), or with --currency PLN for PLN ones"))
	}
	for _, prob := range sampleDraft(p, sampleClient).Validate() {
		probs = append(probs, prob.WithSubject(ProfilePath))
	}
	return probs
}

// LoadProfile reads the profile from the books in fsys, decoded but not
// validated; without one it says how to create it
func LoadProfile(fsys fs.FS) (Profile, error) {
	data, err := fs.ReadFile(fsys, ProfilePath)
	if errors.Is(err, fs.ErrNotExist) {
		return Profile{}, i18n.Wrap(err, "the books have no invoice profile (%s); create it with aga invoice setup", ProfilePath)
	}
	if err != nil {
		return Profile{}, err
	}
	p, err := decode[Profile](data)
	if err != nil {
		return Profile{}, i18n.Wrap(err, "%s: %v", ProfilePath, err)
	}
	return p, nil
}

// sampleNIP, sampleClient and the sample draft's number and dates stand in
// for what a profile or a client does not hold, so each can be checked as the
// draft it makes
const sampleNIP = "5555555555"

var sampleClient = Client{Schema: SchemaClient, ID: "sample", Name: "Sample UAB", Country: "LT", VATID: "LT123456789",
	Address: fa3.Address{Line1: "Gedimino pr. 1"}, Items: []books.InvoiceItem{{Name: "Services",
		Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: books.NewMoney(decimal.NewFromInt(1))}}}

var sampleProfile = Profile{Schema: SchemaProfile, Seller: ProfileSeller{Name: "Sample", Address: fa3.Address{Line1: "ul. Prosta 1"}},
	Payment: ProfilePayment{BankAccount: "PL61109010140000071219812874"}, Numbering: DefaultNumbering}

// sampleDraft is the draft p and c make, with a placeholder NIP, number and
// dates; a profile with no account for EUR invoices takes a placeholder for
// it, so its other fields are checked all the same
func sampleDraft(p Profile, c Client) fa3.Draft {
	issue := books.NewDate(2026, 1, 31)
	cash := p.CashAccounting
	payment := fa3.Payment{DueDate: issue, BankAccount: p.Payment.BankAccount, SWIFT: p.Payment.SWIFT, BankName: p.Payment.BankName}
	if payment.BankAccount == "" || c.Polish() {
		payment.BankAccount = sampleProfile.Payment.BankAccount
	}
	d := fa3.Draft{
		Schema:         fa3.SchemaDraft,
		Number:         "FV/1",
		IssueDate:      issue,
		ServicePeriod:  books.Period{From: books.NewDate(2026, 1, 1), To: issue},
		Currency:       c.CurrencyOf(),
		Seller:         fa3.Seller{Name: p.Seller.Name, NIP: sampleNIP, Address: p.Seller.Address, Contact: p.Seller.Contact},
		Buyer:          buyerOf(c),
		Items:          c.Items,
		VATTreatment:   books.VATReverseCharge,
		CashAccounting: &cash,
		Payment:        payment,
	}
	if c.Polish() {
		d.VATTreatment = books.VATDomestic
		if d.Currency != "PLN" {
			// a stand-in rate, never written: the client and its accounts
			// validate as a draft of theirs would
			one := books.NewRate(decimal.NewFromInt(1))
			d.ExchangeRate = &one
		}
		d.ComputeDomestic()
		if d.Currency != "PLN" {
			d.VATInPLN = c.VATPayableInPLN() && !d.SplitPayment
			if d.VATPayableInPLN() {
				d.Payment.VATAccount = &fa3.Account{BankAccount: sampleProfile.Payment.BankAccount}
			}
		}
	}
	return d
}

// CorrectionPattern is the pattern of p's correction invoice numbers
func (p Profile) CorrectionPattern() string {
	if p.CorrectionNumbering != "" {
		return p.CorrectionNumbering
	}
	return DefaultCorrectionNumbering
}

// CorrectionsFollow reports whether p's corrections have no numbering chosen
// apart from its invoices': none is set, or the one that goes with them
func (p Profile) CorrectionsFollow() bool {
	return followsNumbering(p.CorrectionNumbering, p.Numbering)
}

func followsNumbering(corrections, numbering string) bool {
	return corrections == "" || corrections == correctionsLike(numbering)
}

// correctionsLike is Pattern.ForCorrections of a numbering, empty for one
// that is no pattern
func correctionsLike(numbering string) string {
	p, err := ParsePattern(numbering)
	if err != nil {
		return ""
	}
	return p.ForCorrections()
}

// CorrectionsAfter is the correction numbering once the numbering of invoices
// changed from was to now, empty for none: the one that goes with now, or
// corrections as they are when they were chosen apart from the invoices' or
// now has none to go with it
func CorrectionsAfter(corrections, was, now string) string {
	if !followsNumbering(corrections, was) {
		return corrections
	}
	if now == "" {
		return ""
	}
	if like := correctionsLike(now); like != "" {
		return like
	}
	return corrections
}

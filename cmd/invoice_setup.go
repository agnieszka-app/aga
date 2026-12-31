package cmd

import (
	"context"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// defaultTermDays is the payment term of a profile whose source has no due
// date
const defaultTermDays = 14

// --- invoice setup ---

// invoiceSetupOptions holds the flags of invoice setup
type invoiceSetupOptions struct {
	from      string
	clientID  string
	numbering string
	termDays  int
	// vatInPLN and noVATInPLN are a Polish client in another currency's
	// choice of where its VAT is paid, when its invoice does not say it
	vatInPLN, noVATInPLN bool
	// itemVATRate is the rate of the client's items when the invoice is
	// exempt from VAT (art. 113) and its items carry none
	itemVATRate string
	// table is NBP's table A, asked for a currency other than EUR and PLN
	table tableA
}

func newInvoiceSetupCmd() *cobra.Command {
	o := &invoiceSetupOptions{table: nbpTableA}
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Create the invoice profile and the first client from an earlier invoice",
		Long: `Read an earlier invoice, an FA(3) XML (also one inFakt issued) or an
invoice-draft/v1, and write the seller profile (invoices/profile.json) and
its buyer as a client (invoices/clients/<id>.json), whose items become the
template of its invoices. The seller's NIP must be the books' NIP.

The payment term is the source's gap between issue and due date (--term-days
to change it). New invoices are not marked "metoda kasowa", even when the
source was (see fa draft). Change the profile with invoice profile set.

When the source is numbered another way than --numbering, setup shows the
pattern that goes on with its numbering and the command that sets it.`,
		Example: `  aga invoice setup --from fv-2026-09.xml
  aga invoice setup --from fv-2026-09.xml --client-id northwind --numbering "FV/{yyyy}/{mm}/{nnn}"`,
		Args: cobra.NoArgs,
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if err := o.parse(c); err != nil {
			return err
		}
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoiceSetupCmd())
}

// vatInPLNOf is the client's choice of where the VAT of a Polish invoice in
// another currency is paid: the flag given, else what the invoice says when
// aga issued it with the term; a split payment invoice says nothing of the
// others, so the flag is needed then, as for one from another program
func (o *invoiceSetupOptions) vatInPLNOf(src fa3.Draft) (bool, error) {
	switch {
	case o.vatInPLN && o.noVATInPLN:
		return false, i18n.NewError("--vat-in-pln and --no-vat-in-pln: give one")
	case o.vatInPLN || o.noVATInPLN:
		return o.vatInPLN, nil
	case src.VATInPLN:
		return true, nil
	}
	return false, i18n.Errorf("the buyer of %s is a Polish business invoiced in %s: give --vat-in-pln (its VAT payable in PLN, to your PLN account) or --no-vat-in-pln (all of it in %s)", o.from, src.Currency, src.Currency)
}

func (o *invoiceSetupOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.from, "from", "", "FA(3) XML or draft JSON of an earlier invoice (required)")
	cmd.Flags().StringVar(&o.clientID, "client-id", "", "Id of the buyer's client record (default: the slug of its name)")
	cmd.Flags().StringVar(&o.numbering, "numbering", invoices.DefaultNumbering, "Numbering pattern of new invoices: placeholders for the issue date ({yyyy} {mm} {d}…) and the service month ({mm:service}…), and an optional counter {n…}; aga invoice numbering lists them")
	cmd.Flags().IntVar(&o.termDays, "term-days", 0, "Payment term in days (default: the source's, else 14)")
	cmd.Flags().BoolVar(&o.vatInPLN, "vat-in-pln", false, "A Polish client in another currency than PLN pays the VAT of its invoices in PLN (default: what the invoice says, when aga issued it)")
	cmd.Flags().BoolVar(&o.noVATInPLN, "no-vat-in-pln", false, "A Polish client in another currency than PLN pays its invoices, VAT included, in that currency")
	cmd.Flags().StringVar(&o.itemVATRate, "item-vat-rate", "", "With an invoice exempt from VAT (art. 113): the VAT rate of the client's items, 23, 8 or 5, for a day of Polish VAT")
}

// parse checks the flags; without --term-days the term comes from the source
func (o *invoiceSetupOptions) parse(cmd *cobra.Command) error {
	if strings.TrimSpace(o.from) == "" {
		return i18n.NewError("%s is required", "--from")
	}
	if !cmd.Flags().Changed("term-days") {
		o.termDays = -1
	} else if o.termDays < 0 {
		return i18n.NewError("--term-days %d is negative", o.termDays)
	}
	return nil
}

func (o *invoiceSetupOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if r.Exists(invoices.ProfilePath) {
		return i18n.Errorf("the books have an invoice profile already (%s); change it with aga invoice profile set", invoices.ProfilePath)
	}
	if err := inputOutsideBooks(ctx, r, o.from); err != nil {
		return err
	}
	data, err := os.ReadFile(o.from)
	if err != nil {
		return i18n.Errorf("read %s: %w", o.from, err)
	}
	src, _, err := readDraftSource(data)
	if err != nil {
		return err
	}
	nip, err := booksNIP(r)
	if err != nil {
		return err
	}
	if !sameNIP(src.Seller.NIP, nip) {
		return i18n.Errorf("the seller of %s has NIP %s, the books are for %s", o.from, src.Seller.NIP, nip)
	}

	term := o.termDays
	if term < 0 {
		term = defaultTermDays
		if !src.Payment.DueDate.IsZero() && !src.IssueDate.IsZero() {
			term = int(src.Payment.DueDate.Time().Sub(src.IssueDate.Time()).Hours() / 24)
		}
	}
	profile := invoices.Profile{
		Schema: invoices.SchemaProfile,
		Seller: invoices.ProfileSeller{Name: src.Seller.Name, Address: src.Seller.Address, Contact: src.Seller.Contact},
		Payment: invoices.ProfilePayment{BankAccount: src.Payment.BankAccount, SWIFT: src.Payment.SWIFT,
			BankName: src.Payment.BankName, TermDays: term},
		Numbering: strings.TrimSpace(o.numbering),
	}
	profile.CorrectionNumbering = profileCorrectionsAfter(r, "", "", profile.Numbering)
	// an exempt invoice's buyer is a Polish client, whose items carry the
	// rate a day of Polish VAT needs; the books' status decides each day
	if src.Exempt() != (o.itemVATRate != "") {
		if src.Exempt() {
			return i18n.Errorf("%s is exempt from VAT (art. 113), its items without a rate, and a Polish client's items carry the rate a day of Polish VAT needs: give it with --item-vat-rate 23 (or 8, 5)", o.from)
		}
		return i18n.Errorf("--item-vat-rate is for an invoice exempt from VAT; the client's items take the rates %s prints", o.from)
	}
	if src.Exempt() {
		items := append([]books.InvoiceItem(nil), src.Items...)
		for i := range items {
			items[i].VATRate = strings.TrimSpace(o.itemVATRate)
		}
		src.Items, src.VATTreatment, src.ExemptionBasis = items, books.VATDomestic, ""
	}
	domestic := src.VATTreatment == books.VATDomestic
	if src.Currency != fa3.CurrencyEUR {
		// the account of a PLN or USD invoice is that currency's, not the one
		// for EUR invoices
		profile.Payment = invoices.ProfilePayment{TermDays: term, Accounts: map[string]invoices.ProfileAccount{
			src.Currency: {BankAccount: src.Payment.BankAccount, SWIFT: src.Payment.SWIFT, BankName: src.Payment.BankName}}}
	}
	if a := src.Payment.VATAccount; a != nil {
		// the PLN account a Polish invoice in another currency printed for
		// its VAT is the account for PLN invoices
		if profile.Payment.Accounts == nil {
			profile.Payment.Accounts = map[string]invoices.ProfileAccount{}
		}
		profile.Payment.Accounts["PLN"] = invoices.ProfileAccount{BankAccount: a.BankAccount, SWIFT: a.SWIFT, BankName: a.BankName}
	}
	if src.CashAccounting != nil && *src.CashAccounting && !domestic {
		cli.FprintWarning(s.errOut, i18n.Sprintf("%s is marked \"metoda kasowa\" (P_16); new invoices are not: the cash method does not cover services taxed in the buyer's country (art. 28b). Set it with aga invoice profile set --cash-accounting if your accountant says otherwise", o.from))
	}

	id := strings.TrimSpace(o.clientID)
	if id == "" {
		id = invoices.ClientID(src.Buyer.Name)
	}
	if r.Exists(invoices.ClientPath(id)) {
		return i18n.Errorf("client %s exists already (%s)", id, invoices.ClientPath(id))
	}
	client := invoices.Client{Schema: invoices.SchemaClient, ID: id, Name: src.Buyer.Name, Country: src.Buyer.Country,
		VATID: src.Buyer.VATID, NIP: src.Buyer.NIP, TaxID: src.Buyer.TaxID, Address: src.Buyer.Address, Items: src.Items}
	if domestic || src.Currency != fa3.CurrencyEUR {
		client.Currency = src.Currency
	}
	if domestic && src.Currency != "PLN" {
		inPLN, err := o.vatInPLNOf(src)
		if err != nil {
			return err
		}
		client.VATInPLN = &inPLN
	}

	if probs := append(profile.Validate(), client.Validate()...); len(probs) > 0 {
		return problemsError(probs)
	}
	if err := checkClientCurrency(ctx, s, client, o.table); err != nil {
		return err
	}
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: "setup", write: func() error {
		if err := writeRecord(r, invoices.ProfilePath, profile); err != nil {
			return err
		}
		return writeRecord(r, invoices.ClientPath(id), client)
	}})
	if err != nil {
		return err
	}
	printProfile(s.out, profile, nip)
	fprintLabeled(s.out, cli.PainterFor(s.out), i18n.Sprintf("\nClient %s: %s, %s\n", client.ID, client.Name, client.Identifier()))
	if profile.Seller.Contact == nil {
		fprintProse(s.out, i18n.Sprintf("\nAdd a phone number or an e-mail address for the printed copy:\n  aga invoice profile set --phone … --email …\n"))
	}
	// the rest is advice after the work is done: books it cannot read get
	// none, as recording the change has said what is wrong with them
	held, err := readHeldNumbers(r)
	if err != nil {
		return nil
	}
	patterns, hinted := numberingHint(s, held, numberedSource(data, src), profile.Numbering, profileNumbering(), clientNumbering(client.ID))
	if len(held.corrections) > 0 {
		correctionHint(s, held, nil, profile.CorrectionPattern(), profile.Numbering, profileCorrections(), clientCorrections(client.ID))
	} else if hinted && len(patterns) > 0 && patterns[0].ForCorrections() != "" {
		fprintProse(s.out, "\n"+i18n.Sprintf("Corrections follow the numbering you set, as %s.", patterns[0].ForCorrections())+"\n")
	}
	if !hinted {
		fprintProse(s.out, "\n"+i18n.T("Your next number, and the placeholders to number another way:")+"\n  aga invoice numbering\n")
	}
	return nil
}

// printProfile shows the profile; nip is the books' NIP
func printProfile(w io.Writer, p invoices.Profile, nip string) {
	var f cli.Fields
	f.Add(i18n.T("Seller"), p.Seller.Name)
	f.Add(i18n.T("Address"), p.Seller.Address.String())
	f.Add("NIP", nip)
	if c := p.Seller.Contact; c != nil {
		if c.Phone != "" {
			f.Add(i18n.T("Phone"), c.Phone)
		}
		if c.Email != "" {
			f.Add(i18n.T("E-mail"), c.Email)
		}
	}
	if p.Issuer != "" {
		f.Add(i18n.T("Issuer"), p.Issuer)
	}
	f.Add(i18n.T("Bank account"), p.Payment.BankAccount)
	if p.Payment.SWIFT != "" {
		f.Add("SWIFT", p.Payment.SWIFT)
	}
	if p.Payment.BankName != "" {
		f.Add(i18n.T("Bank"), p.Payment.BankName)
	}
	currencies := make([]string, 0, len(p.Payment.Accounts))
	for c := range p.Payment.Accounts {
		currencies = append(currencies, c)
	}
	sort.Strings(currencies)
	for _, c := range currencies {
		a := p.Payment.Accounts[c]
		f.Add(i18n.Sprintf("Bank account (%s)", c), strings.TrimSpace(a.BankAccount+" "+a.SWIFT+" "+a.BankName))
	}
	f.Add(i18n.T("Payment term"), i18n.N("%d day(s)", p.Payment.TermDays, p.Payment.TermDays))
	f.Add(i18n.T("Numbering"), p.Numbering)
	f.Add(i18n.T("Corrections"), p.CorrectionPattern())
	cash := i18n.T("no")
	if p.CashAccounting {
		cash = i18n.T("yes")
	}
	f.Add(i18n.T("Metoda kasowa"), cash)
	f.Fprint(w, "")
}

// --- invoice profile, invoice profile set ---

// setAccount applies --bank-account, --swift and --bank-name to the account
// of --currency, the account for EUR invoices without it; an empty
// --bank-account removes another currency's account. It returns the
// currency whose account changed
func (o *invoiceProfileSetOptions) setAccount(p *invoices.Profile) (string, error) {
	currency := strings.ToUpper(strings.TrimSpace(o.currency))
	touched := o.set["bank-account"] || o.set["swift"] || o.set["bank-name"]
	switch {
	case o.set["currency"] && !touched:
		return "", i18n.Errorf("--currency names the account that --bank-account, --swift and --bank-name set; give one of them")
	case currency == fa3.CurrencyEUR:
		return "", i18n.Errorf("the account for EUR invoices is set without --currency")
	case currency == "":
		if o.set["bank-account"] {
			p.Payment.BankAccount = normalizeAccount(o.account)
		}
		if o.set["swift"] {
			p.Payment.SWIFT = strings.ToUpper(strings.TrimSpace(o.swift))
		}
		if o.set["bank-name"] {
			p.Payment.BankName = strings.TrimSpace(o.bank)
		}
		return fa3.CurrencyEUR, nil
	}
	a, ok := p.Payment.Accounts[currency]
	if o.set["bank-account"] {
		a.BankAccount = normalizeAccount(o.account)
	}
	if o.set["swift"] {
		a.SWIFT = strings.ToUpper(strings.TrimSpace(o.swift))
	}
	if o.set["bank-name"] {
		a.BankName = strings.TrimSpace(o.bank)
	}
	if !ok && a.BankAccount == "" {
		return "", i18n.Errorf("the profile has no %s account yet: give its --bank-account", currency)
	}
	if p.Payment.Accounts == nil {
		p.Payment.Accounts = map[string]invoices.ProfileAccount{}
	}
	p.Payment.Accounts[currency] = a
	if a.BankAccount == "" {
		delete(p.Payment.Accounts, currency)
		if len(p.Payment.Accounts) == 0 {
			p.Payment.Accounts = nil
		}
	}
	return currency, nil
}

func newInvoiceProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Show the invoice profile",
		Long:  `Show the seller profile of the invoices aga issues (invoices/profile.json).`,
		Args:  cobra.NoArgs,
		RunE: runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			p, err := invoices.LoadProfile(r.FS())
			if err != nil {
				return err
			}
			nip, err := booksNIP(r)
			if err != nil {
				return err
			}
			printProfile(s.out, p, nip)
			return nil
		}),
	}
	cmd.AddCommand(newInvoiceProfileSetCmd())
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoiceProfileCmd())
}

// invoiceProfileSetOptions holds the flags of invoice profile set; set names
// the flags given
type invoiceProfileSetOptions struct {
	name, line1, line2, phone, email, issuer string
	account, swift, bank, numbering          string
	currency                                 string
	correctionNumbering                      string
	termDays                                 int
	cash                                     bool
	set                                      map[string]bool
}

func newInvoiceProfileSetCmd() *cobra.Command {
	o := &invoiceProfileSetOptions{}
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Change the invoice profile",
		Long: `Change fields of the seller profile; the others stay. An empty value removes an
optional field (--phone "", say). A change reaches the drafts made from then on,
and a draft made again with invoice new --replace; issued invoices never change.

With --numbering, corrections are numbered like the invoices, with KOR, unless
you gave them a pattern of their own (--correction-numbering).`,
		Example: `  aga invoice profile set --phone 123456789 --email jan@example.com
  aga invoice profile set --bank-account "PL61 1090 1014 0000 0712 1981 2874" --term-days 30
  aga invoice profile set --currency PLN --bank-account "PL27 1140 2004 0000 3002 0135 5387"`,
		Args: cobra.NoArgs,
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if err := o.parse(c); err != nil {
			return err
		}
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

// parse notes which flags were given: only those fields change
func (o *invoiceProfileSetOptions) parse(cmd *cobra.Command) error {
	o.set = map[string]bool{}
	cmd.Flags().Visit(func(f *pflag.Flag) { o.set[f.Name] = true })
	if len(o.set) == 0 {
		return i18n.NewError("nothing to change; give the fields to change as flags (see --help)")
	}
	return nil
}

func (o *invoiceProfileSetOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.name, "name", "", "Seller name")
	cmd.Flags().StringVar(&o.line1, "address-line1", "", "First line of the seller's address")
	cmd.Flags().StringVar(&o.line2, "address-line2", "", "Second line of the seller's address")
	cmd.Flags().StringVar(&o.phone, "phone", "", "Phone number on the invoice")
	cmd.Flags().StringVar(&o.email, "email", "", "E-mail address on the invoice")
	cmd.Flags().StringVar(&o.issuer, "issuer", "", "Name under the issuer's signature on the printed copy")
	cmd.Flags().StringVar(&o.currency, "currency", "", "The currency of the invoices whose account --bank-account, --swift and --bank-name set; without it, the account for EUR invoices")
	cmd.Flags().StringVar(&o.account, "bank-account", "", "Bank account (IBAN or NRB; spaces are dropped)")
	cmd.Flags().StringVar(&o.swift, "swift", "", "SWIFT/BIC of the bank")
	cmd.Flags().StringVar(&o.bank, "bank-name", "", "Name of the bank")
	cmd.Flags().IntVar(&o.termDays, "term-days", 0, "Payment term in days")
	cmd.Flags().StringVar(&o.numbering, "numbering", "", "Numbering pattern of new invoices")
	cmd.Flags().StringVar(&o.correctionNumbering, "correction-numbering", "", "Numbering pattern of correction invoices (default: the invoices' with KOR when --numbering changes, else KOR/{yyyy}/{mm}/{nnn}; \"\" goes back to the latter)")
	cmd.Flags().BoolVar(&o.cash, "cash-accounting", false, "Mark new invoices to businesses abroad \"metoda kasowa\" (only if your accountant says so); an invoice to a Polish business follows the books' VAT method")
}

func (o *invoiceProfileSetOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	p, err := invoices.LoadProfile(r.FS())
	if err != nil {
		return err
	}
	text := func(flag string, value string, field *string) {
		if o.set[flag] {
			*field = strings.TrimSpace(value)
		}
	}
	text("name", o.name, &p.Seller.Name)
	text("address-line1", o.line1, &p.Seller.Address.Line1)
	text("address-line2", o.line2, &p.Seller.Address.Line2)
	text("issuer", o.issuer, &p.Issuer)
	was := p.Numbering
	text("numbering", o.numbering, &p.Numbering)
	text("correction-numbering", o.correctionNumbering, &p.CorrectionNumbering)
	if o.set["numbering"] && !o.set["correction-numbering"] {
		p.CorrectionNumbering = profileCorrectionsAfter(r, p.CorrectionNumbering, was, p.Numbering)
	}
	currency, err := o.setAccount(&p)
	if err != nil {
		return err
	}
	if o.set["term-days"] {
		p.Payment.TermDays = o.termDays
	}
	if o.set["cash-accounting"] {
		p.CashAccounting = o.cash
	}
	if o.set["phone"] || o.set["email"] {
		c := fa3.Contact{}
		if p.Seller.Contact != nil {
			c = *p.Seller.Contact
		}
		text("phone", o.phone, &c.Phone)
		text("email", o.email, &c.Email)
		p.Seller.Contact = &c
		if c.Phone == "" && c.Email == "" {
			p.Seller.Contact = nil
		}
	}
	if probs := p.Validate(); len(probs) > 0 {
		return problemsError(probs)
	}
	nip, err := booksNIP(r)
	if err != nil {
		return err
	}
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: "profile", repeatable: true, write: func() error {
		return writeRecord(r, invoices.ProfilePath, p)
	}})
	if err != nil {
		return err
	}
	printProfile(s.out, p, nip)
	if a, ok := p.Payment.AccountFor(currency); ok && currency == "PLN" && o.set["bank-account"] {
		checkOwnAccount(ctx, s.errOut, nip, a.BankAccount, booksToday())
	}
	if o.set["numbering"] || o.set["correction-numbering"] {
		showNextNumbers(r, s, func(n invoices.NextNumber) bool {
			return n.Profile && (o.set["numbering"] || n.Correction)
		})
	}
	if o.set["numbering"] && !o.set["correction-numbering"] {
		changedNumberingHint(r, s, nil)
	}
	return nil
}

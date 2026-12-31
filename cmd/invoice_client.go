package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/nip"
	"github.com/agnieszka-app/aga/internal/whitelist"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var invoiceClientCmd = &cobra.Command{
	Use:   "client",
	Short: "Add, change and list the clients of your invoices",
	Long: `A client is a buyer aga invoices: its name, its EU VAT ID, for a business
outside the EU its own tax ID or none, or for a business in Poland its NIP; its
address, its currency, its payment term, and the items a new invoice for it
starts from (invoices/clients/<id>.json).
A template with several items is changed in the file; run aga books replay
after editing it.`,
}

func init() {
	invoiceCmd.AddCommand(invoiceClientCmd)
	invoiceClientCmd.AddCommand(newInvoiceClientAddCmd(), newInvoiceClientSetCmd(), newInvoiceClientListCmd())
}

// clientFlags are the fields of a client as flags, shared by add and set;
// set names the flags given
type clientFlags struct {
	name, country, vatID, line1, line2 string
	nip, taxID, currency               string
	termDays                           int
	itemName, itemUnit, itemPrice      string
	itemQty, itemRate                  string
	itemAnnex15                        bool
	numbering, correctionNumbering     string
	// vatInPLN and noVATInPLN are a Polish client in another currency's
	// choice of where the VAT of its invoices is paid
	vatInPLN, noVATInPLN bool
	set                  map[string]bool
}

func (f *clientFlags) bind(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.name, "name", "", "Name of the buyer")
	cmd.Flags().StringVar(&f.vatID, "vat-id", "", "EU VAT ID with its country code, such as LT123456789")
	cmd.Flags().StringVar(&f.taxID, "tax-id", "", "Tax number of a buyer outside the EU, as its invoices print it (optional; without one the invoice says the buyer has none)")
	cmd.Flags().StringVar(&f.country, "country", "", "Country of the buyer (default: the VAT ID's code); a buyer outside the EU gives it, such as US")
	cmd.Flags().StringVar(&f.currency, "currency", "", "Currency of the client's invoices, one NBP publishes in table A, such as USD (default: EUR; a Polish client: PLN, or another with --vat-in-pln or --no-vat-in-pln)")
	cmd.Flags().StringVar(&f.line1, "address-line1", "", "First line of the buyer's address")
	cmd.Flags().StringVar(&f.line2, "address-line2", "", "Second line of the buyer's address")
	cmd.Flags().IntVar(&f.termDays, "term-days", 0, "Payment term in days (default: the profile's)")
	cmd.Flags().StringVar(&f.itemName, "item-name", "", "Name of the one item of the template")
	cmd.Flags().StringVar(&f.itemUnit, "item-unit", "", "Unit of the one item of the template")
	cmd.Flags().StringVar(&f.itemPrice, "item-price", "", "Net price of the one item of the template, in the client's currency")
	cmd.Flags().StringVar(&f.itemQty, "item-qty", "", "Quantity of the one item of the template (default: 1)")
	cmd.Flags().StringVar(&f.itemRate, "item-vat-rate", "", "VAT rate of the one item of a Polish client's template: 23, 8 or 5")
	cmd.Flags().BoolVar(&f.itemAnnex15, "item-annex-15", false, "The one item of a Polish client's template is a service listed in annex 15 to the VAT act (construction works, mostly); with a gross above 15,000 PLN its invoice is \"mechanizm podzielonej płatności\"")
	cmd.Flags().StringVar(&f.numbering, "numbering", "", `Numbering pattern of the client's invoices, such as "123/{mm:service}{yyyy:service}/{d}" (default: the profile's; "" goes back to it)`)
	cmd.Flags().StringVar(&f.correctionNumbering, "correction-numbering", "", `Numbering pattern of the client's correction invoices, such as "KOR/123/{mm}{yyyy}/{n}" (default: the invoices' with KOR when --numbering is given, else the profile's; "" goes back to the latter)`)
	cmd.Flags().BoolVar(&f.vatInPLN, "vat-in-pln", false, "A Polish client in another currency than PLN pays the VAT of its invoices in PLN, to your PLN account, which the invoice prints for it")
	cmd.Flags().BoolVar(&f.noVATInPLN, "no-vat-in-pln", false, "A Polish client in another currency than PLN pays its invoices, VAT included, in that currency")
}

// applyVATInPLN records a Polish client in another currency's choice of
// where its VAT is paid; on a Polish client in PLN there is none, and back
// to PLN drops it
func (f *clientFlags) applyVATInPLN(c *invoices.Client) error {
	yes, no := f.set["vat-in-pln"] && f.vatInPLN, f.set["no-vat-in-pln"] && f.noVATInPLN
	switch {
	case yes && no:
		return i18n.NewError("--vat-in-pln and --no-vat-in-pln: give one")
	case (yes || no) && (!c.Polish() || c.Currency == "PLN"):
		return i18n.NewError("--vat-in-pln and --no-vat-in-pln are for a Polish client in another currency than PLN")
	case c.Polish() && c.Currency == "PLN":
		c.VATInPLN = nil
	case yes || no:
		c.VATInPLN = &yes
	}
	return nil
}

// askVATInPLN asks a Polish client in another currency without the choice
// where its VAT is paid, refused with yes, as --yes asks nothing
func askVATInPLN(s ioStreams, c *invoices.Client, yes bool) error {
	if !c.Polish() || c.Currency == "PLN" || c.VATInPLN != nil {
		return nil
	}
	if yes {
		return i18n.Errorf("a Polish client in %s needs --vat-in-pln (its VAT payable in PLN, to your PLN account) or --no-vat-in-pln (all of it in %s)", c.Currency, c.Currency)
	}
	inPLN := confirm(s, i18n.Sprintf("Is the VAT of its invoices in %s payable in PLN, to your PLN account? [y/N] ", c.Currency))
	c.VATInPLN = &inPLN
	return nil
}

// visit notes which flags were given
func (f *clientFlags) visit(cmd *cobra.Command) {
	f.set = map[string]bool{}
	cmd.Flags().Visit(func(fl *pflag.Flag) { f.set[fl.Name] = true })
}

// apply changes the fields of c whose flags were given
func (f *clientFlags) apply(c *invoices.Client) error {
	text := func(flag, value string, field *string) {
		if f.set[flag] {
			*field = strings.TrimSpace(value)
		}
	}
	text("name", f.name, &c.Name)
	text("address-line1", f.line1, &c.Address.Line1)
	text("address-line2", f.line2, &c.Address.Line2)
	text("numbering", f.numbering, &c.Numbering)
	text("correction-numbering", f.correctionNumbering, &c.CorrectionNumbering)
	if f.set["vat-id"] && c.NIP != "" {
		return i18n.NewError("client %s is a Polish business, known by its NIP; a buyer seated in another country is another client, added with --vat-id", c.ID)
	}
	if f.set["tax-id"] && c.NIP != "" {
		return i18n.NewError("client %s is a Polish business, known by its NIP; a buyer outside the EU is another client, added with --country and --tax-id", c.ID)
	}
	if f.set["vat-id"] {
		c.VATID = normalizeAccount(f.vatID)
		if !f.set["country"] && len(c.VATID) >= 2 {
			c.Country = c.VATID[:2]
		}
	}
	if f.set["tax-id"] {
		c.TaxID = strings.Join(strings.Fields(f.taxID), " ")
	}
	if c.VATID != "" && c.TaxID != "" {
		return i18n.NewError("a buyer has one number: --vat-id for a buyer in another EU member state, --tax-id for one outside the EU")
	}
	if f.set["country"] {
		c.Country = strings.ToUpper(strings.TrimSpace(f.country))
	}
	if f.set["currency"] {
		c.Currency = strings.ToUpper(strings.TrimSpace(f.currency))
		if c.Currency == "EUR" && !c.Polish() {
			// EUR is the default, written as none
			c.Currency = ""
		}
	}
	if err := f.applyVATInPLN(c); err != nil {
		return err
	}
	if f.set["term-days"] {
		if f.termDays < 0 {
			return i18n.NewError("--term-days %d is negative", f.termDays)
		}
		days := f.termDays
		c.TermDays = &days
	}

	if !f.set["item-name"] && !f.set["item-unit"] && !f.set["item-price"] && !f.set["item-qty"] && !f.set["item-vat-rate"] && !f.set["item-annex-15"] {
		return nil
	}
	switch len(c.Items) {
	case 0:
		c.Items = []books.InvoiceItem{{Quantity: books.NewFraction(decimal.NewFromInt(1))}}
	case 1:
	default:
		return i18n.NewError("client %s has %d items in its template; edit %s and run aga books replay", c.ID, len(c.Items), invoices.ClientPath(c.ID))
	}
	item := &c.Items[0]
	text("item-name", f.itemName, &item.Name)
	text("item-unit", f.itemUnit, &item.Unit)
	if f.set["item-price"] {
		price, err := decimal.NewFromString(strings.TrimSpace(f.itemPrice))
		if err != nil {
			return i18n.NewError("--item-price %q is not an amount", f.itemPrice)
		}
		item.NetPrice = books.NewMoney(price)
	}
	if f.set["item-qty"] {
		qty, err := decimal.NewFromString(strings.TrimSpace(f.itemQty))
		if err != nil {
			return i18n.NewError("--item-qty %q is not a number", f.itemQty)
		}
		item.Quantity = books.NewFraction(qty)
	}
	if f.set["item-vat-rate"] {
		switch rate := strings.TrimSuffix(strings.TrimSpace(f.itemRate), "%"); rate {
		case "23", "8", "5":
			item.VATRate = rate
		default:
			return i18n.NewError("--item-vat-rate %q: a Polish client's item is at 23, 8 or 5", f.itemRate)
		}
	}
	if f.set["item-annex-15"] {
		item.Annex15 = f.itemAnnex15
	}
	return nil
}

// --- invoice client add ---

// invoiceClientAddOptions holds the flags of invoice client add
type invoiceClientAddOptions struct {
	clientFlags
	id   string
	from string
	seat string
	yes  bool
	// table is NBP's table A, asked for a currency other than EUR and PLN
	table tableA
}

func newInvoiceClientAddCmd() *cobra.Command {
	o := &invoiceClientAddOptions{table: nbpTableA}
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a client",
		Long: `Add a client, from flags or from an earlier invoice to it (--from, an FA(3) XML
or a draft JSON: its buyer and items); flags change what the invoice says. The
id names the client in invoice new; by default it is the slug of the name.

When the invoice of --from is numbered another way than aga would number it,
the pattern that goes on with its numbering is shown, with the command that
sets it.`,
		Example: `  aga invoice client add --from fv-acme.xml --id acme
  aga invoice client add --name "UAB Example" --vat-id LT123456789 \
    --address-line1 "Gedimino pr. 1" --address-line2 "01103 Vilnius" \
    --item-name "Software development services" --item-price 8000 --term-days 30
  aga invoice client add --name "Example Inc." --country US --tax-id 12-3456789 \
    --currency USD --address-line1 "1 Market Street" --address-line2 "San Francisco, CA 94105" \
    --item-name "Software development services" --item-price 9000
  aga invoice client add --nip 5260250274 \
    --item-name "Usługi programistyczne" --item-price 12000 --item-vat-rate 23`,
		Args: cobra.NoArgs,
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.visit(c)
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func (o *invoiceClientAddOptions) bindFlags(cmd *cobra.Command) {
	o.bind(cmd)
	cmd.Flags().StringVar(&o.id, "id", "", "Id of the client (default: the slug of its name)")
	cmd.Flags().StringVar(&o.from, "from", "", "FA(3) XML or draft JSON of an earlier invoice to the client")
	cmd.Flags().StringVar(&o.nip, "nip", "", "NIP of a business in Poland: aga fills its name, address and VAT status from the MF white list")
	cmd.Flags().StringVar(&o.seat, "seat", "", "PL: the buyer is seated in Poland, or the service is for its fixed establishment here, when the white list's address does not show a Polish postcode")
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "Add a Polish client without asking for confirmation")
}

func (o *invoiceClientAddOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	c := invoices.Client{Schema: invoices.SchemaClient}
	var source invoices.Numbered
	if o.from != "" {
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
		source = numberedSource(data, src)
		c.Name, c.Country, c.VATID, c.NIP, c.TaxID, c.Address, c.Items = src.Buyer.Name, src.Buyer.Country, src.Buyer.VATID, src.Buyer.NIP, src.Buyer.TaxID, src.Buyer.Address, src.Items
		if c.NIP != "" || src.Currency != "EUR" {
			c.Currency = src.Currency
		}
	}
	if o.set["nip"] {
		n, err := nip.Validate(o.nip)
		switch {
		case err != nil:
			return err
		case o.set["vat-id"]:
			return i18n.NewError("--nip is for a business seated in Poland, --vat-id for one seated in another EU country; give one")
		case c.NIP != "" && c.NIP != n:
			return i18n.NewError("%s is for NIP %s, not %s", o.from, c.NIP, n)
		}
		c.NIP, c.Country, c.Currency, c.VATID = n, "PL", "PLN", ""
	}
	if err := o.apply(&c); err != nil {
		return err
	}
	if c.Polish() {
		if err := o.lookUp(ctx, s, &c); err != nil {
			return err
		}
	}
	c.ID = strings.TrimSpace(o.id)
	if c.ID == "" {
		c.ID = invoices.ClientID(c.Name)
	}
	if r.Exists(invoices.ClientPath(c.ID)) {
		return i18n.Errorf("client %s exists already (%s)", c.ID, invoices.ClientPath(c.ID))
	}
	if o.set["numbering"] && !o.set["correction-numbering"] {
		c.CorrectionNumbering = clientCorrectionsAfter(r, c, "")
	}
	if err := checkClientCurrency(ctx, s, c, o.table); err != nil {
		return err
	}
	if c.Polish() {
		if err := askVATInPLN(s, &c, o.yes); err != nil {
			return err
		}
		if probs := c.Validate(); len(probs) > 0 {
			return problemsError(probs)
		}
		printClient(s.out, c)
		if !o.yes && !confirm(s, i18n.T("Add this client? [y/N] ")) {
			return i18n.NewError("nothing added")
		}
	}
	if err := saveClient(ctx, r, s, c); err != nil {
		return err
	}
	clientNumberingHint(r, s, source, c)
	return nil
}

// clientNumberingHint is numberingHint for a client added from an earlier
// invoice. The numbering to change is the client's own, or the profile's when
// no invoice another program issued follows it and aga has issued none: the
// profile then still has a numbering the seller never used
func clientNumberingHint(r *repo.Repo, s ioStreams, inv invoices.Numbered, c invoices.Client) {
	if inv.Number == "" {
		return
	}
	current := c.Numbering
	if current == "" {
		p, err := invoices.LoadProfile(r.FS())
		if err != nil {
			return // no profile yet, so no numbering to differ from
		}
		current = p.Numbering
	}
	held, err := readHeldNumbers(r)
	if err != nil {
		return // recording the client has said what is wrong with the books
	}
	command := clientNumbering(c.ID)
	pattern, err := invoices.ParsePattern(current)
	others := slices.DeleteFunc(slices.Clone(held.elsewhere), func(o invoices.Numbered) bool { return o.Number == inv.Number })
	if err == nil && c.Numbering == "" && !held.byAga && len(others) > 0 && !slices.ContainsFunc(others, pattern.Wrote) {
		command = profileNumbering()
	}
	numberingHint(s, held, inv, current, command)
}

// polishPostcode is a Polish postcode, not a part of a longer number such as
// Portugal's 1000-205
var polishPostcode = regexp.MustCompile(`(^|[^0-9-])[0-9]{2}-[0-9]{3}($|[^0-9-])`)

// lookUp asks the MF white list about a Polish client for today: it fills
// the name and the address the flags and --from did not give, records the
// state, and refuses an address without a Polish postcode unless --seat PL
// says the service is taxed in Poland. A failed lookup never blocks: the
// client then takes what is given
func (o *invoiceClientAddOptions) lookUp(ctx context.Context, s ioStreams, c *invoices.Client) error {
	day := booksToday()
	res, err := whitelist.NewClient().Search(ctx, c.NIP, day)
	address := c.Address.String()
	switch {
	case errors.Is(err, whitelist.ErrLookup):
		cli.FprintWarning(s.errOut, i18n.Localize(err))
		if c.Name == "" || c.Address.Line1 == "" {
			return i18n.NewError("the MF white list did not answer about NIP %s; add the client without it with --name and --address-line1", c.NIP)
		}
		c.WhiteList = &invoices.ClientWhiteList{Status: invoices.WhiteListNotChecked, ForDate: day}
	case err != nil:
		return err
	case res.State == whitelist.StateNotFound:
		if c.Name == "" || c.Address.Line1 == "" {
			return i18n.NewError("NIP %s is not on the MF white list (wykaz podatników VAT) for %s, where a business never registered for VAT is not; add it by hand with --name and --address-line1", c.NIP, day)
		}
		c.WhiteList = &invoices.ClientWhiteList{Status: string(res.State), ForDate: day, AskedOn: res.AskedOn, RequestID: res.RequestID}
	default:
		if c.Name == "" {
			c.Name = res.Name
		}
		if c.Address.Line1 == "" && res.Address != "" {
			c.Address.Line1, c.Address.Line2 = splitAddress(res.Address)
		}
		address = res.Address
		c.WhiteList = &invoices.ClientWhiteList{Status: string(res.State), ForDate: day, AskedOn: res.AskedOn, RequestID: res.RequestID}
	}
	switch seat := strings.ToUpper(strings.TrimSpace(o.seat)); {
	case o.set["seat"] && seat != "PL":
		return i18n.NewError("--seat takes PL; a buyer seated in another country is added by its EU VAT ID (--vat-id), its services taxed there")
	case seat != "PL" && !polishPostcode.MatchString(address):
		return i18n.NewError("the address of NIP %s, %q, shows no Polish postcode: if the buyer is seated in Poland, or the service is for its fixed establishment here, add --seat PL; a foreign company with a Polish NIP is added by its EU VAT ID (--vat-id), its services taxed in its own country", c.NIP, address)
	}
	return nil
}

// splitAddress splits the white list's one-line address at the comma before
// its postcode: "UL. PROSTA 1, 00-001 WARSZAWA"
func splitAddress(s string) (line1, line2 string) {
	i := strings.LastIndex(s, ", ")
	if i < 0 || !polishPostcode.MatchString(" "+s[i+2:]) {
		return s, ""
	}
	return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+2:])
}

// checkClientCurrency checks the currency of a client, Polish or not, in
// another currency than EUR and PLN against FA(3)'s list and NBP's table A,
// which EUR always is in
func checkClientCurrency(ctx context.Context, s ioStreams, c invoices.Client, table tableA) error {
	currency := c.CurrencyOf()
	if currency == "EUR" || currency == "PLN" {
		return nil
	}
	if table == nil {
		table = nbpTableA
	}
	warning, err := checkCurrency(ctx, currency, table)
	if warning != "" {
		cli.FprintWarning(s.errOut, warning)
	}
	return err
}

// saveClient validates and commits c
func saveClient(ctx context.Context, r *repo.Repo, s ioStreams, c invoices.Client) error {
	if probs := c.Validate(); len(probs) > 0 {
		return problemsError(probs)
	}
	err := recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: "client " + c.ID, repeatable: true, write: func() error {
		return writeRecord(r, invoices.ClientPath(c.ID), c)
	}})
	if err != nil {
		return err
	}
	printClient(s.out, c)
	return nil
}

// printClient shows a client and its template
func printClient(w io.Writer, c invoices.Client) {
	var f cli.Fields
	f.Add(i18n.T("Client"), c.ID)
	f.Add(i18n.T("Name"), c.Name)
	if c.Polish() {
		f.Add("NIP", c.NIP)
		f.Add(i18n.T("Currency"), c.CurrencyOf())
		if w := c.WhiteList; w != nil {
			f.Add(i18n.T("White list"), whiteListText(*w))
		}
	} else {
		switch {
		case c.VATID != "":
			f.Add(i18n.T("VAT ID"), c.VATID)
		case c.TaxID != "":
			f.Add(i18n.T("Tax ID"), c.TaxID)
		default:
			f.Add(i18n.T("Tax ID"), i18n.T("none (the invoice says so)"))
		}
		if c.Currency != "" {
			f.Add(i18n.T("Currency"), c.Currency)
		}
	}
	f.Add(i18n.T("Address"), c.Address.String())
	if c.TermDays != nil {
		f.Add(i18n.T("Payment term"), i18n.N("%d day(s)", *c.TermDays, *c.TermDays))
	} else {
		f.Add(i18n.T("Payment term"), i18n.T("the profile's"))
	}
	for i, item := range c.Items {
		f.Add(i18n.Sprintf("Item %d", i+1), itemText(item, c.CurrencyOf()))
	}
	if c.Numbering != "" {
		f.Add(i18n.T("Numbering"), c.Numbering)
	}
	if c.CorrectionNumbering != "" {
		f.Add(i18n.T("Corrections"), c.CorrectionNumbering)
	}
	f.Fprint(w, "")
}

// itemText is an item of a template as one line, in currency
func itemText(item books.InvoiceItem, currency string) string {
	qty := item.Quantity.String()
	if item.Unit != "" {
		qty += " " + item.Unit
	}
	text := item.Name + ": " + qty + " × " + item.NetPrice.StringFixed(2) + " " + currency
	if item.VATRate != "" {
		text += " + " + item.VATRate + "% VAT"
	}
	if item.Annex15 {
		text += i18n.T(", annex 15")
	}
	return text
}

// whiteListText is a client's white-list lookup as one line
func whiteListText(w invoices.ClientWhiteList) string {
	if w.Status == invoices.WhiteListNotChecked {
		return i18n.Sprintf("not checked on %s: the register did not answer", w.ForDate)
	}
	return i18n.Sprintf("%s on %s (request %s)", w.Status, w.ForDate, w.RequestID)
}

// --- invoice client set ---

// invoiceClientSetOptions holds the arguments and flags of invoice client set
type invoiceClientSetOptions struct {
	clientFlags
	id    string
	table tableA
}

func newInvoiceClientSetCmd() *cobra.Command {
	o := &invoiceClientSetOptions{table: nbpTableA}
	cmd := &cobra.Command{
		Use:   "set <id>",
		Short: "Change a client",
		Long: `Change fields of a client; the others stay. The item flags change a template
with one item. A change reaches the drafts made from then on, and a draft made
again with invoice new --replace; issued invoices never change.

With --numbering, its corrections are numbered like its invoices, with KOR,
unless you gave corrections a pattern of their own (--correction-numbering,
here or in the profile).`,
		Example: `  aga invoice client set northwind --item-price 7480
  aga invoice client set northwind --address-line2 "LT-01103 Vilnius, Lithuania" --term-days 14
  aga invoice client set northwind --numbering "123/{mm:service}{yyyy:service}/{d}"
  aga invoice client set northwind --correction-numbering "KOR/123/{mm}{yyyy}/{n}"`,
		Args: cobra.ExactArgs(1),
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.id = args[0]
		o.visit(c)
		if len(o.set) == 0 {
			return i18n.NewError("nothing to change; give the fields to change as flags (see --help)")
		}
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func (o *invoiceClientSetOptions) bindFlags(cmd *cobra.Command) {
	o.bind(cmd)
	cmd.Flags().StringVar(&o.nip, "nip", "", "Refused: a buyer with another NIP is another client")
	_ = cmd.Flags().MarkHidden("nip")
}

func (o *invoiceClientSetOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	c, err := invoices.LoadClient(r.FS(), o.id)
	if err != nil {
		return err
	}
	if o.set["nip"] {
		return i18n.NewError("the NIP of a client does not change: a buyer with another NIP is another client (aga invoice client add --nip)")
	}
	was := c.Numbering
	if err := o.apply(&c); err != nil {
		return err
	}
	if o.set["numbering"] && !o.set["correction-numbering"] {
		c.CorrectionNumbering = clientCorrectionsAfter(r, c, was)
	}
	if o.set["currency"] {
		if err := checkClientCurrency(ctx, s, c, o.table); err != nil {
			return err
		}
	}
	if err := askVATInPLN(s, &c, true); err != nil {
		return err
	}
	if err := saveClient(ctx, r, s, c); err != nil {
		return err
	}
	if o.set["numbering"] || o.set["correction-numbering"] {
		showNextNumbers(r, s, func(n invoices.NextNumber) bool {
			return slices.Contains(n.Clients, c.ID) && (o.set["numbering"] || n.Correction)
		})
	}
	if o.set["numbering"] && !o.set["correction-numbering"] {
		changedNumberingHint(r, s, &c)
	}
	return nil
}

// --- invoice client list ---

// invoiceClientListOptions holds the flags of invoice client list
type invoiceClientListOptions struct {
	format string
}

func newInvoiceClientListCmd() *cobra.Command {
	o := &invoiceClientListOptions{}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the clients",
		Args:  cobra.NoArgs,
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		format, err := parseOutputFormat(o.format)
		if err != nil {
			return err
		}
		o.format = format
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func (o *invoiceClientListOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.format, "format", formatTable, "Output format: table, json or csv")
}

func (o *invoiceClientListOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	clients, err := invoices.LoadClients(r.FS())
	if err != nil {
		return err
	}
	if o.format == formatJSON {
		return cli.FprintJSON(s.out, nonNil(clients))
	}
	headers := []string{i18n.T("ID"), i18n.T("Name"), i18n.T("VAT ID"), i18n.T("Payment term"), i18n.T("Numbering"), i18n.T("Items")}
	var rows [][]string
	for _, c := range clients {
		term := ""
		if c.TermDays != nil {
			term = strconv.Itoa(*c.TermDays)
		}
		var items []string
		for _, item := range c.Items {
			items = append(items, itemText(item, c.CurrencyOf()))
		}
		rows = append(rows, []string{c.ID, c.Name, c.Identifier(), term, c.Numbering, strings.Join(items, "; ")})
	}
	if o.format == formatCSV {
		return cli.FprintCSV(s.out, headers, rows)
	}
	if len(rows) == 0 {
		i18n.Fprintf(s.out, "No clients yet; add one with aga invoice client add.\n")
		return nil
	}
	fprintTable(s.out, headers, rows)
	return nil
}

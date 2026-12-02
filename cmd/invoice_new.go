package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// --- invoice new ---

// invoiceNewOptions holds the flags of invoice new
type invoiceNewOptions struct {
	client, replace, from              string
	number, issueDate, period, dueDate string
	price, qty                         string
	item                               int
	rate, pit                          string
	itemRates                          []string
	again                              bool
	opts                               invoices.SaleOptions
	fromDraft                          *fa3.Draft
	// table is NBP's table A, asked for a currency other than EUR and PLN
	table tableA
}

func newInvoiceNewCmd() *cobra.Command {
	o := &invoiceNewOptions{}
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Make the draft of an invoice for a client",
		Long: `Make the draft of a new invoice (invoices/sales/<year>/<number>.json) from the
invoice profile and the client's template: the next number of the client's
numbering pattern (invoice client set --numbering), else the profile's, issued
today, for the month after the client's latest invoice (when that is this month
or the last), due after the payment term. Flags change the price or quantity of
an item and the dates. A number already used is refused: give another with
--number.

--replace makes a draft, or an invoice KSeF rejected, again: the seller, bank
and buyer from today's profile and client, its items, number and dates unless
the flags change them. A second invoice for the same client and month needs
--again. --from takes a one-off draft JSON as it is, apart from its number and
dates. The draft is sent with invoice issue.

An invoice to a Polish business in another currency than PLN prints its VAT in
PLN too, at the rate of NBP's last table A before the earlier of its issue date
and the end of its services (under the cash method, before its issue date),
which aga asks NBP for: when that table is not published yet, or NBP does not
answer, no draft is made.

While you are exempt from VAT under art. 113 (aga books vat-status), an invoice
to a Polish business whose services end on a day of the exemption is exempt:
"zw" on every line, no VAT. On the day the limit is passed it is taxed unless
--exempt says this sale still fits the limit.`,
		Example: `  aga invoice new --client northwind --price 5000
  aga invoice new --client northwind --qty 160 --period 2026-10 --issue-date 2026-11-02
  aga invoice new --replace FV/2026/10/001 --price 7480
  aga invoice new --from workshop.json --client northwind --again`,
		Args: cobra.NoArgs,
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if err := o.parse(); err != nil {
			return err
		}
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoiceNewCmd(), newInvoiceDeleteCmd())
}

func (o *invoiceNewOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.client, "client", "", "Id of the client (see invoice client list)")
	cmd.Flags().StringVar(&o.replace, "replace", "", "Number of a draft, or of an invoice KSeF rejected, to make again")
	cmd.Flags().StringVar(&o.from, "from", "", "A one-off draft JSON (invoice-draft/v1), taken as it is apart from the number and dates")
	cmd.Flags().StringVar(&o.price, "price", "", "Net price of the item, in the invoice's currency")
	cmd.Flags().StringVar(&o.qty, "qty", "", "Quantity of the item")
	cmd.Flags().IntVar(&o.item, "item", 0, "Item, from 1, that --price and --qty change (needed with several items)")
	cmd.Flags().StringVar(&o.number, "number", "", "Invoice number (default: the next of the profile's pattern)")
	cmd.Flags().StringVar(&o.issueDate, "issue-date", "", "Issue date, YYYY-MM-DD (default: today)")
	cmd.Flags().StringVar(&o.period, "period", "", "Month of the services, YYYY-MM (default: the month after the client's latest invoice)")
	cmd.Flags().StringVar(&o.dueDate, "due-date", "", "Payment due date, YYYY-MM-DD (default: after the payment term)")
	cmd.Flags().StringVar(&o.rate, "rate", "", "Ryczałt rate of every item when booked, in percent")
	cmd.Flags().StringArrayVar(&o.itemRates, "item-rate", nil, "Ryczałt rate of one item when booked, N=RATE (repeatable)")
	cmd.Flags().StringVar(&o.pit, "pit", "", "PIT method of this invoice when it differs from its year: accrual or cash")
	cmd.Flags().BoolVar(&o.again, "again", false, "Allow a second invoice for the same client and month")
	cmd.Flags().BoolVar(&o.opts.Exempt, "exempt", false, "An invoice exempt from VAT on the day the art. 113 limit is passed, when this sale still fits it")
}

// parse checks the flags and turns them into sale options
func (o *invoiceNewOptions) parse() error {
	switch {
	case o.replace == "" && o.client == "" && o.from == "":
		return i18n.NewError("give --client, or --replace a draft")
	case o.replace != "" && o.from != "" && o.client != "":
		return i18n.NewError("--replace with --from takes the buyer from the file; leave out --client")
	}
	date := func(flag, value string) (books.Date, error) {
		if value == "" {
			return books.Date{}, nil
		}
		d, err := books.ParseDate(value)
		if err != nil {
			return d, i18n.Wrap(err, "%s: %v", flag, err)
		}
		return d, nil
	}
	var err error
	if o.opts.IssueDate, err = date("--issue-date", o.issueDate); err != nil {
		return err
	}
	if o.opts.DueDate, err = date("--due-date", o.dueDate); err != nil {
		return err
	}
	if o.period != "" {
		m, err := books.ParseMonth(o.period)
		if err != nil {
			return i18n.Wrap(err, "--period: %v", err)
		}
		o.opts.Period = &m
	}
	if o.price != "" {
		d, err := decimal.NewFromString(strings.TrimSpace(o.price))
		if err != nil {
			return i18n.NewError("--price %q is not an amount", o.price)
		}
		m := books.NewMoney(d)
		o.opts.Price = &m
	}
	if o.qty != "" {
		d, err := decimal.NewFromString(strings.TrimSpace(o.qty))
		if err != nil {
			return i18n.NewError("--qty %q is not a number", o.qty)
		}
		f := books.NewFraction(d)
		o.opts.Qty = &f
	}
	o.opts.Item, o.opts.Number, o.opts.Again = o.item, o.number, o.again

	if o.rate != "" {
		if _, err := books.ParseRatePercent(o.rate); err != nil {
			return err
		}
		o.opts.Booking.Rate = strings.TrimSpace(o.rate)
	}
	for _, spec := range o.itemRates {
		if _, _, err := books.ParseItemRate(spec); err != nil {
			return err
		}
		n, rate, _ := strings.Cut(spec, "=")
		if o.opts.Booking.ItemRates == nil {
			o.opts.Booking.ItemRates = map[string]string{}
		}
		if _, dup := o.opts.Booking.ItemRates[strings.TrimSpace(n)]; dup {
			return i18n.Errorf("--item-rate gives item %s twice", strings.TrimSpace(n))
		}
		o.opts.Booking.ItemRates[strings.TrimSpace(n)] = strings.TrimSpace(rate)
	}
	if o.pit != "" && o.pit != books.PITAccrual && o.pit != books.PITCash {
		return i18n.NewError("--pit %q: use accrual or cash", o.pit)
	}
	o.opts.Booking.PIT = o.pit
	return nil
}

// readFrom reads the one-off draft of --from, which must lie outside the books
func (o *invoiceNewOptions) readFrom(ctx context.Context, r *repo.Repo) error {
	if o.from == "" {
		return nil
	}
	if err := inputOutsideBooks(ctx, r, o.from); err != nil {
		return err
	}
	data, err := os.ReadFile(o.from)
	if err != nil {
		return i18n.Errorf("read %s: %w", o.from, err)
	}
	d, err := fa3.DecodeDraft(data)
	if err != nil {
		return err
	}
	o.fromDraft = &d
	o.opts.From = &d
	return nil
}

func (o *invoiceNewOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if err := o.readFrom(ctx, r); err != nil {
		return err
	}
	if err := refuseReadOnly(r); err != nil {
		return err
	}
	profile, err := invoices.LoadProfile(r.FS())
	if err != nil {
		return err
	}
	nip, err := booksNIP(r)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	o.opts.Today = booksToday()
	o.opts.CashMethod = state.ledger.VATCash
	o.opts.Rate = vatRateSource(ctx, o.opts.Today)
	setVATStatus(&o.opts, state.ledger)

	if o.replace != "" {
		return o.runReplace(ctx, r, s, profile, nip, state, recs)
	}
	client, err := o.loadClient(r)
	if err != nil {
		return err
	}
	rec, err := invoices.NewSale(profile, client, nip, existingSales(recs, state.ledger, ""), o.opts)
	if err != nil {
		return err
	}
	warning, err := o.checkCurrency(ctx, rec.Draft)
	if err != nil {
		return err
	}
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: "draft " + rec.Number(), write: func() error {
		return writeRecord(r, rec.Path(), rec)
	}})
	if err != nil {
		return err
	}
	printDraft(s.out, cli.PainterFor(s.out), rec)
	if warning != "" {
		cli.FprintWarning(s.errOut, warning)
	}
	warnEarlyInvoice(s.errOut, rec.Draft)
	return nil
}

// checkCurrency asks NBP's table A about the currency of a draft to a buyer
// outside Poland, unless it is EUR or PLN: a currency NBP stopped publishing
// since the client was added is refused, NBP not answering is a warning
func (o *invoiceNewOptions) checkCurrency(ctx context.Context, d fa3.Draft) (string, error) {
	if d.PolishVAT() || d.Currency == fa3.CurrencyEUR || d.Currency == "PLN" {
		return "", nil
	}
	table := o.table
	if table == nil {
		table = nbpTableA
	}
	return checkCurrency(ctx, d.Currency, table)
}

// warnEarlyInvoice warns of an invoice issued more than 60 days before its
// services end: art. 106i ust. 7 allows it at the earliest 60 days before
func warnEarlyInvoice(w io.Writer, d fa3.Draft) {
	if end := d.ServicePeriod.To; !d.IssueDate.IsZero() && d.IssueDate.Before(end.AddDays(-60)) {
		cli.FprintWarning(w, i18n.Sprintf("invoice %s is issued on %s, more than 60 days before its services end on %s: an invoice may be issued at the earliest 60 days before (art. 106i ust. 7 ustawy o VAT)", d.Number, d.IssueDate, end))
	}
}

// loadClient is the client of --client, or for a one-off draft without one,
// its buyer
func (o *invoiceNewOptions) loadClient(r *repo.Repo) (invoices.Client, error) {
	if o.client != "" {
		return invoices.LoadClient(r.FS(), o.client)
	}
	b := o.fromDraft.Buyer
	return invoices.Client{Schema: invoices.SchemaClient, Name: b.Name, Country: b.Country, VATID: b.VATID, NIP: b.NIP, TaxID: b.TaxID, Address: b.Address}, nil
}

func (o *invoiceNewOptions) runReplace(ctx context.Context, r *repo.Repo, s ioStreams, profile invoices.Profile, nip string,
	state *booksState, recs invoices.Records) error {
	old, ok := recs.Sale(o.replace)
	if !ok {
		return i18n.Errorf("there is no draft %s; see invoice list", o.replace)
	}
	if old.IsCorrection() {
		return i18n.Errorf("%s is a correction; make it again with aga invoice correct %s --replace %s", old.Number(), old.Draft.Correction.Corrects.Number, old.Number())
	}
	if err := requireUnsent(r, old, state); err != nil {
		return err
	}
	var client *invoices.Client
	switch id := o.client; {
	case o.fromDraft != nil:
	case id != "" || old.Client != "":
		if id == "" {
			id = old.Client
		}
		c, err := invoices.LoadClient(r.FS(), id)
		if err != nil {
			return err
		}
		client = &c
	}
	rec, err := invoices.ReplaceSale(old, profile, client, nip, existingSales(recs, state.ledger, old.Number()), o.opts)
	if err != nil {
		return err
	}
	warning, err := o.checkCurrency(ctx, rec.Draft)
	if err != nil {
		return err
	}
	if warning != "" {
		defer cli.FprintWarning(s.errOut, warning)
	}
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: "replace " + old.Number(), write: func() error {
		if err := removeSale(r, old); err != nil {
			return err
		}
		return writeRecord(r, rec.Path(), rec)
	}})
	if err != nil {
		return err
	}
	printDraft(s.out, cli.PainterFor(s.out), rec)
	if rec.Number() != old.Number() {
		i18n.Fprintf(s.out, "Renumbered from %s: its dates changed\n", old.Number())
	}
	return nil
}

// requireUnsent refuses a record that may no longer change: one KSeF has, may
// have or accepted, and one in the books
func requireUnsent(r *repo.Repo, rec invoices.SaleRecord, state *booksState) error {
	journal, err := saleJournal(r, rec)
	if err != nil {
		return err
	}
	st := invoices.SaleStatus(rec, journal, invoiceBooks{state.ledger}, booksToday())
	switch st.State {
	case invoices.StateDraft, invoices.StateRejected:
		return nil
	case invoices.StateSending, invoices.StatePending, invoices.StateUnresolved:
		return i18n.Errorf("invoice %s was sent to KSeF and is %s there; finish it with aga invoice issue %s", rec.Number(), st.State, rec.Number())
	}
	if rec.IsCorrection() {
		return i18n.Errorf("correction %s is issued (%s); correct its invoice again with aga invoice correct %s", rec.Number(), st.State, rec.Draft.Correction.Corrects.Number)
	}
	return i18n.Errorf("invoice %s is issued (%s); correct it with aga invoice correct %s", rec.Number(), st.State, rec.Number())
}

// removeSale deletes a record with what a rejected send left of it
func removeSale(r *repo.Repo, rec invoices.SaleRecord) error {
	for _, p := range append(saleDocuments(rec), rec.Path()) {
		if r.Exists(p) {
			if err := r.RemoveFile(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// printDraft shows a draft, painted by p
func printDraft(w io.Writer, p cli.Painter, rec invoices.SaleRecord) {
	d := rec.Draft
	buyer := d.Buyer.Name
	if rec.Client != "" {
		buyer += " (" + rec.Client + ")"
	}
	fmt.Fprint(w, p.Heading(i18n.Sprintf("Draft %s for %s\n", d.Number, buyer)))
	var f cli.Fields
	f.Add(i18n.T("Issue date"), d.IssueDate.String())
	f.Add(i18n.T("Service period"), d.ServicePeriod.From.String()+" – "+d.ServicePeriod.To.String())
	f.Add(i18n.T("Due date"), d.Payment.DueDate.String())
	for i, item := range d.Items {
		f.Add(i18n.Sprintf("Item %d", i+1), itemText(item, d.Currency)+" = "+books.NewMoney(fa3.LineAmount(item)).StringFixed(2)+" "+d.Currency)
	}
	f.Add(i18n.T("Net total"), d.NetTotal().StringFixed(2)+" "+d.Currency)
	if d.PolishVAT() {
		addDomesticFields(&f, d.VAT, d.GrossTotal, d.Currency, d.SplitPayment, d.CashAccounting)
	}
	if !d.PolishBuyer() && d.NPKind() == books.NPI {
		f.Add(i18n.T("VAT"), i18n.T("np I: services to a buyer outside the EU, reverse charge; in JPK K_11, not in VAT-UE"))
	}
	if b := bookingText(rec.Booking); b != "" {
		f.Add(i18n.T("Booking"), b)
	}
	f.FprintWith(w, p, "  ")
	fmt.Fprint(w, paintProse(p, i18n.Sprintf("Next: aga invoice issue %s\n", d.Number)))
}

// addDomesticFields adds a domestic draft's VAT per rate, gross and
// annotations to a preview
func addDomesticFields(f *cli.Fields, vat []books.RateVAT, gross *books.Money, currency string, split bool, cash *bool) {
	for _, r := range vat {
		f.Add(i18n.Sprintf("VAT %s%%", r.Rate), r.VAT.StringFixed(2)+" "+currency+i18n.Sprintf(" (net %s)", r.Net.StringFixed(2)))
	}
	if gross != nil {
		f.Add(i18n.T("Gross total"), gross.StringFixed(2)+" "+currency)
	}
	if split {
		f.Add(i18n.T("Annotations"), "mechanizm podzielonej płatności")
	}
	if cash != nil && *cash {
		f.Add(i18n.T("Annotations"), "metoda kasowa")
	}
}

// totalText is a sale's total as a preview says it: its net, and on a
// domestic invoice its VAT per rate and gross
func totalText(inv books.SaleInvoice) string {
	text := inv.NetTotal.StringFixed(2) + " " + inv.Currency
	switch {
	case inv.NPKind() == books.NPI:
		return text + i18n.T(", np I: in JPK K_11, not in VAT-UE")
	case !inv.PolishVAT():
		return text
	}
	for _, r := range inv.VAT {
		text += i18n.Sprintf(", VAT %s%% %s", r.Rate, r.VAT.StringFixed(2))
	}
	return text + i18n.Sprintf(", gross %s %s", inv.Gross().StringFixed(2), inv.Currency)
}

// buyerIDText is how a preview names a buyer's number: its Identifier, or
// its country when it has none
func buyerIDText(b books.Buyer) string {
	if id := b.Identifier(); id != "" {
		return id
	}
	return i18n.Sprintf("%s, no tax ID", b.Country)
}

// bookingText is the booking choices of a record as one line
func bookingText(b invoices.Booking) string {
	var parts []string
	if b.Rate != "" {
		parts = append(parts, i18n.Sprintf("rate %s%%", b.Rate))
	}
	for item, rate := range b.ItemRates {
		parts = append(parts, i18n.Sprintf("item %s at %s%%", item, rate))
	}
	if b.PIT != "" {
		parts = append(parts, i18n.Sprintf("PIT %s", b.PIT))
	}
	return strings.Join(parts, ", ")
}

// --- invoice delete ---

func newInvoiceDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <number>",
		Short: "Delete a draft",
		Long: `Delete a draft, or an invoice KSeF rejected with what its send left; its number
is free again. An invoice KSeF accepted cannot be deleted.`,
		Example: `  aga invoice delete FV/2026/10/001`,
		Args:    cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
				return deleteDraft(ctx, r, s, args[0])
			})(c, args)
		},
	}
}

func deleteDraft(ctx context.Context, r *repo.Repo, s ioStreams, number string) error {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	rec, ok := recs.Sale(number)
	if !ok {
		return i18n.Errorf("there is no draft %s; see invoice list", number)
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if err := requireUnsent(r, rec, state); err != nil {
		return err
	}
	if kor, ok := followedCorrection(recs, number); ok {
		journal, err := saleJournal(r, kor)
		if err != nil {
			return err
		}
		if journal == nil {
			return i18n.Errorf("invoice %s follows the correction draft %s; delete the correction, which deletes it too: aga invoice delete %s", number, kor.Number(), kor.Number())
		}
	}
	return recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: "delete " + number, write: func() error {
		return removeLinked(r, recs, rec)
	}})
}

// followedCorrection finds the correction to zero that number follows
func followedCorrection(recs invoices.Records, number string) (invoices.SaleRecord, bool) {
	for _, rec := range recs.Sales {
		if rec.FollowedBy == number {
			return rec, true
		}
	}
	return invoices.SaleRecord{}, false
}

// setVATStatus gives the draft builder the books' VAT status of a day and
// the provision an exempt invoice of that day cites
func setVATStatus(o *invoices.SaleOptions, l *books.Ledger) {
	o.VATStatus = func(day books.Date) (bool, bool) {
		s := l.StatusOn(day)
		return s.Exempt, s.Mixed
	}
	o.ExemptionBasis = l.ExemptionProvision
}

package cmd

import (
	"context"
	"fmt"
	"io"
	"sort"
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

// --- invoice correct ---

// invoiceCorrectOptions holds the flags of invoice correct
type invoiceCorrectOptions struct {
	cause, reason, price, qty, name    string
	rate                               string
	period, number, issueDate, replace string
	item                               int
	zero, buyer                        bool
	opts                               invoices.CorrectionOptions
}

func newInvoiceCorrectCmd() *cobra.Command {
	o := &invoiceCorrectOptions{}
	cmd := &cobra.Command{
		Use:   "correct <number>",
		Short: "Make the draft of a correction invoice",
		Long: `Make the draft of a correction invoice (faktura korygująca, FA(3) KOR) of an
invoice aga issued, KSeF accepted and the books hold. It starts from the
invoice as its latest correction left it and is numbered by the
correction pattern of the client, else of the profile (--correction-numbering of
invoice client set and invoice profile set, by default KOR/{yyyy}/{mm}/{nnn}).
--reason is printed on it.

An amount (--price, --qty, --item) needs --cause: mistake for an error on the
invoice, booked in the invoice's month (a korekta when it is closed), or later
for a change agreed after the sale, such as a discount, booked in the month of
the correction. --zero corrects the invoice to zero. --name changes an item's
name and --buyer takes the buyer's name and address from today's client record.
A wrong month (--period) or a new VAT ID or NIP of the client makes a
correction to zero and a new invoice, both drafts, which invoice issue sends
one after the other.

A correction of an invoice to a Polish business corrects its VAT rate by rate
(--vat-rate for a wrong rate). Once its VAT is booked, a correction that lowers
the base and the VAT is booked in its own month whatever its cause, and one
that raises them follows its cause; one that raises the one and lowers the
other is two corrections. A correction issued before any of its VAT is booked
changes the invoice's figures. After part of its VAT was taxed (a payment
before the service ended, or under the cash method any payment or day 180),
aga does not correct its amounts yet. In another currency than PLN its VAT in
PLN takes the rate the invoice it corrects prints.

--replace makes a correction draft, or one KSeF rejected, again. The draft is
sent with invoice issue.`,
		Example: `  aga invoice correct FV/2026/10/001 --cause mistake --qty 150 --reason "150 h, not 160"
  aga invoice correct FV/2026/10/001 --cause later --price 45 --reason "discount for the delay"
  aga invoice correct FV/2026/10/001 --zero --reason "issued twice"
  aga invoice correct FV/2026/10/001 --buyer --reason "the client's new name"
  aga invoice correct FV/2026/10/001 --period 2026-11 --reason "wrong month"`,
		Args: cobra.ExactArgs(1),
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if err := o.parse(); err != nil {
			return err
		}
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			return o.run(ctx, r, args[0], s)
		})(c, args)
	}
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoiceCorrectCmd())
}

func (o *invoiceCorrectOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.cause, "cause", "", "Why an amount changes: mistake (an error on the invoice) or later (agreed after the sale)")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Reason printed on the correction (required)")
	cmd.Flags().StringVar(&o.price, "price", "", "New net price of the item, in the invoice's currency")
	cmd.Flags().StringVar(&o.rate, "vat-rate", "", "New VAT rate of the item of an invoice to a Polish buyer: 23, 8 or 5")
	cmd.Flags().StringVar(&o.qty, "qty", "", "New quantity of the item")
	cmd.Flags().IntVar(&o.item, "item", 0, "Item, from 1, that --price, --qty, --vat-rate and --name change (needed with several items)")
	cmd.Flags().StringVar(&o.name, "name", "", "New name of the item")
	cmd.Flags().BoolVar(&o.zero, "zero", false, "Correct the invoice to zero")
	cmd.Flags().BoolVar(&o.buyer, "buyer", false, "Take the buyer from today's client record")
	cmd.Flags().StringVar(&o.period, "period", "", "The right month of the services, YYYY-MM: a correction to zero and a new invoice")
	cmd.Flags().StringVar(&o.number, "number", "", "Correction number (default: the next of the correction pattern)")
	cmd.Flags().StringVar(&o.issueDate, "issue-date", "", "Issue date, YYYY-MM-DD (default: today)")
	cmd.Flags().StringVar(&o.replace, "replace", "", "Number of a correction draft, or of a correction KSeF rejected, to make again")
}

// parse checks the flags and turns them into correction options
func (o *invoiceCorrectOptions) parse() error {
	if strings.TrimSpace(o.reason) == "" {
		return i18n.NewError("--reason is required: it is printed on the correction (PrzyczynaKorekty)")
	}
	if o.cause != "" && o.cause != books.CauseMistake && o.cause != books.CauseLater {
		return i18n.NewError("--cause %q must be mistake or later", o.cause)
	}
	o.opts = invoices.CorrectionOptions{Cause: o.cause, Reason: o.reason, Item: o.item, Name: o.name, Rate: strings.TrimSpace(o.rate), Zero: o.zero, Buyer: o.buyer, Number: o.number}
	if o.issueDate != "" {
		d, err := books.ParseDate(o.issueDate)
		if err != nil {
			return i18n.Wrap(err, "%s: %v", "--issue-date", err)
		}
		o.opts.IssueDate = d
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
	return nil
}

func (o *invoiceCorrectOptions) run(ctx context.Context, r *repo.Repo, number string, s ioStreams) error {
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
	original, ok := recs.Sale(number)
	if !ok {
		if _, booked := state.findSale(number); booked {
			return i18n.Errorf("invoice %s was issued elsewhere; aga corrects only the invoices it issued", number)
		}
		return i18n.Errorf("there is no invoice %s; see invoice list", number)
	}
	ksefNumber, err := correctable(r, original, state)
	if err != nil {
		return err
	}

	issued, old, err := o.correctionsOf(r, recs, state, original)
	if err != nil {
		return err
	}
	var client *invoices.Client
	if original.Client != "" {
		c, err := invoices.LoadClient(r.FS(), original.Client)
		if err != nil {
			return err
		}
		client = &c
	}
	except := map[string]bool{}
	if old != nil {
		except[old.Number()], except[old.FollowedBy] = true, old.FollowedBy != ""
		if o.opts.Number == "" {
			o.opts.Number = old.Number()
		}
		o.opts.NextNumber = old.FollowedBy
	}
	var existing []invoices.Existing
	for _, e := range existingSales(recs, state.ledger, "") {
		if !except[e.Number] {
			existing = append(existing, e)
		}
	}
	o.opts.Today = booksToday()
	o.opts.CashMethod = state.ledger.VATCash
	o.opts.FXRate = vatRateSource(ctx, o.opts.Today)
	o.opts.VATStatus = func(day books.Date) (bool, bool) {
		s := state.ledger.StatusOn(day)
		return s.Exempt, s.Mixed
	}
	o.opts.ExemptionBasis = state.ledger.ExemptionProvision
	if err := o.domesticBooking(state, original); err != nil {
		return err
	}
	kor, err := invoices.NewCorrection(original, ksefNumber, issued, profile, client, nip, existing, o.opts)
	if err != nil {
		return err
	}

	subject := commitf("correct %s (draft %s)", number, kor.Record.Number())
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: subject, write: func() error {
		if old != nil {
			if err := removeLinked(r, recs, *old); err != nil {
				return err
			}
		}
		if err := writeRecord(r, kor.Record.Path(), kor.Record); err != nil {
			return err
		}
		if kor.Next != nil {
			return writeRecord(r, kor.Next.Path(), *kor.Next)
		}
		return nil
	}})
	if err != nil {
		return err
	}
	printCorrectionDraft(s.out, kor.Record)
	if kor.Next != nil {
		i18n.Fprintf(s.out, "followed by a new invoice, sent after the correction:\n")
		printDraftFields(s.out, *kor.Next)
	}
	fprintProse(s.out, i18n.Sprintf("Next: aga invoice issue %s\n", kor.Record.Number()))
	return nil
}

// domesticBooking asks the books what of a domestic invoice's VAT is booked
// on the correction's issue date: before any of it the correction makes no
// row of its own; after part of it (a payment before completion, or any
// payment or day 180 under the cash method) a change of amounts is refused,
// as the books would refuse it
func (o *invoiceCorrectOptions) domesticBooking(state *booksState, original invoices.SaleRecord) error {
	if !original.Draft.PolishVAT() {
		return nil
	}
	day := o.opts.IssueDate
	if day.IsZero() {
		day = booksToday()
	}
	switch state.ledger.CorrectionBooking(original.Number(), day) {
	case books.BookedNone:
		o.opts.BeforeBooking = true
	case books.BookedPart:
		if o.opts.Price != nil || o.opts.Qty != nil || o.opts.Rate != "" || o.opts.Zero || o.opts.Period != nil {
			return i18n.Errorf("part of the VAT of %s is taxed already (a payment, or day 180): aga does not correct its amounts yet (Not in phase 1); a correction of its text works", original.Number())
		}
	}
	return nil
}

// correctable checks that original may get a correction: KSeF accepted it
// and the books hold it under accrual PIT; it returns its KSeF number
func correctable(r *repo.Repo, original invoices.SaleRecord, state *booksState) (string, error) {
	number := original.Number()
	journal, err := saleJournal(r, original)
	if err != nil {
		return "", err
	}
	st := invoices.SaleStatus(original, journal, invoiceBooks{state.ledger}, booksToday())
	switch st.State {
	case invoices.StateDraft, invoices.StateRejected:
		return "", i18n.Errorf("invoice %s is not in KSeF yet (%s): change the draft with aga invoice new --replace %s", number, st.State, number)
	case invoices.StateSending, invoices.StatePending, invoices.StateUnresolved:
		return "", i18n.Errorf("invoice %s is still with KSeF (%s): finish it with aga invoice issue %s", number, st.State, number)
	case invoices.StateAccepted:
		return "", i18n.Errorf("invoice %s is in KSeF but not in the books; book it first with aga invoice book %s", number, number)
	}
	if state.isCash(number) {
		return "", i18n.Errorf("invoice %s is booked under kasowy PIT; aga does not correct those yet", number)
	}
	return journal.KSeFNumber, nil
}

// correctionsOf sorts the correction records of original: those KSeF
// accepted, in the order they were issued, and the draft --replace makes
// again. Any other draft, or one still with KSeF, stops a new correction
func (o *invoiceCorrectOptions) correctionsOf(r *repo.Repo, recs invoices.Records, state *booksState, original invoices.SaleRecord) ([]invoices.SaleRecord, *invoices.SaleRecord, error) {
	var issued []invoices.SaleRecord
	var old *invoices.SaleRecord
	for i, rec := range recs.Sales {
		if !rec.IsCorrection() || rec.Draft.Correction.Corrects.Number != original.Number() {
			continue
		}
		journal, err := saleJournal(r, rec)
		if err != nil {
			return nil, nil, err
		}
		switch st := invoices.SaleStatus(rec, journal, invoiceBooks{state.ledger}, booksToday()); st.State {
		case invoices.StateDraft, invoices.StateRejected:
			if rec.Number() == o.replace {
				old = &recs.Sales[i]
				continue
			}
			return nil, nil, i18n.Errorf("invoice %s has a correction draft %s: make it again with --replace %s, or delete it", original.Number(), rec.Number(), rec.Number())
		case invoices.StateSending, invoices.StatePending, invoices.StateUnresolved:
			return nil, nil, i18n.Errorf("correction %s of invoice %s is still with KSeF (%s): finish it with aga invoice issue %s", rec.Number(), original.Number(), st.State, rec.Number())
		default:
			issued = append(issued, rec)
		}
	}
	if o.replace != "" && old == nil {
		return nil, nil, i18n.Errorf("%s is not a correction draft of invoice %s; see invoice list", o.replace, original.Number())
	}
	sort.SliceStable(issued, func(a, b int) bool {
		x, y := issued[a].Draft, issued[b].Draft
		if x.IssueDate != y.IssueDate {
			return x.IssueDate.Before(y.IssueDate)
		}
		return x.Number < y.Number
	})
	return issued, old, nil
}

// removeLinked deletes a correction draft with what a rejected send left of
// it, and the new invoice draft that follows it
func removeLinked(r *repo.Repo, recs invoices.Records, rec invoices.SaleRecord) error {
	if err := removeSale(r, rec); err != nil {
		return err
	}
	if next, ok := recs.Sale(rec.FollowedBy); ok && rec.FollowedBy != "" {
		return removeSale(r, next)
	}
	return nil
}

// printCorrectionDraft shows a correction draft: what it corrects, why, and
// each changed item before and after
func printCorrectionDraft(w io.Writer, rec invoices.SaleRecord) {
	d := rec.Draft
	c := d.Correction
	fmt.Fprint(w, cli.PainterFor(w).Heading(i18n.Sprintf("Correction %s of %s (KSeF %s)\n", d.Number, c.Corrects.Number, c.Corrects.KSeFNumber)))
	var f cli.Fields
	f.Add(i18n.T("Issue date"), d.IssueDate.String())
	f.Add(i18n.T("Reason"), c.Reason)
	if c.Cause != "" {
		f.Add(i18n.T("Cause"), causeText(c.Cause))
	}
	for _, n := range d.ChangedItems() {
		before, after := c.ItemsBefore[n-1], d.Items[n-1]
		f.Add(i18n.Sprintf("Item %d", n), itemText(before, d.Currency)+" → "+itemText(after, d.Currency))
	}
	if c.BuyerBefore != nil {
		f.Add(i18n.T("Buyer"), c.BuyerBefore.Name+" → "+d.Buyer.Name)
	}
	f.Add(i18n.T("Difference"), d.Difference().StringFixed(2)+" "+d.Currency)
	if d.PolishVAT() {
		for _, r := range d.VATDelta() {
			f.Add(i18n.Sprintf("VAT %s%%", r.Rate), r.VAT.StringFixed(2)+" "+d.Currency+i18n.Sprintf(" (net %s)", r.Net.StringFixed(2)))
		}
		f.Add(i18n.T("Gross difference"), d.GrossDifference().StringFixed(2)+" "+d.Currency)
	}
	if d.Exempt() && c.Cause != "" {
		// the art. 113 limit counts a mistake on the sale's day, a later
		// cause on the correction's
		if c.Cause == books.CauseMistake {
			f.Add(i18n.T("Limit"), i18n.Sprintf("counted on the day the corrected services end (a mistake), in %d", d.ServicePeriod.To.Time().Year()))
		} else {
			f.Add(i18n.T("Limit"), i18n.Sprintf("counted on %s, the correction's day (a later cause), in %d", d.IssueDate, d.IssueDate.Time().Year()))
		}
	}
	f.Fprint(w, "  ")
}

// causeText says where a correction of each cause is booked
func causeText(cause string) string {
	if cause == books.CauseLater {
		return i18n.T("later: agreed after the sale, booked in the month of the correction")
	}
	return i18n.T("mistake: an error on the invoice, booked in its month")
}

// printDraftFields shows a draft's fields as printDraft does, without its
// heading and next step
func printDraftFields(w io.Writer, rec invoices.SaleRecord) {
	d := rec.Draft
	fmt.Fprint(w, cli.PainterFor(w).Heading(i18n.Sprintf("Draft %s for %s\n", d.Number, d.Buyer.Name)))
	var f cli.Fields
	f.Add(i18n.T("Service period"), d.ServicePeriod.From.String()+" – "+d.ServicePeriod.To.String())
	for i, item := range d.Items {
		f.Add(i18n.Sprintf("Item %d", i+1), itemText(item, d.Currency)+" = "+books.NewMoney(fa3.LineAmount(item)).StringFixed(2)+" "+d.Currency)
	}
	f.Add(i18n.T("Net total"), d.NetTotal().StringFixed(2)+" "+d.Currency)
	f.Fprint(w, "  ")
}

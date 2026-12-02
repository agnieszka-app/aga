package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/spf13/cobra"
)

// --- invoice book ---

// invoiceBookOptions holds the flags of invoice book
type invoiceBookOptions struct {
	yes         bool
	lines       []string
	fixedAssets []int
	deductIn    string
	// the choices of books import, for a sale issued elsewhere
	rate      string
	itemRates []string
	enteredOn string
	pit       string
	// vatInPLN marks a Polish sale in another currency issued elsewhere as
	// having its VAT payable in PLN, which its XML cannot say
	vatInPLN bool

	// replace books a purchase in the books again, for reason
	replace bool
	reason  string

	// changes are --line, --fixed-asset and --deduct-in, read by parse
	changes lineChanges
}

func newInvoiceBookCmd() *cobra.Command {
	o := &invoiceBookOptions{}
	cmd := &cobra.Command{
		Use:   "book [<number|id>]",
		Short: "Book an invoice fetched from KSeF, or an issued invoice left unbooked",
		Long: `Book an invoice fetch brought from KSeF, from its XML.

Without a number, invoice book walks through the purchases fetch brought that
wait, oldest first, and asks about each: every one you book or skip is a
commit of its own, and the books' problems are listed once, at the end.

A purchase is booked as a purchase from a Polish supplier (books
import-purchase). The preview numbers its lines and shows for each the
deduction (full, half or none) and whether it is a fixed asset (K_40/K_41),
and where each came from: a line named like a line of the supplier's last
invoice in the books takes that line's choices, a correction its invoice's
when they agree, and any other line is deducted in full. A hint under a line
says when it may be deducted in half or not at all (fuel, a car, a hotel, a
restaurant) or may be a fixed asset; aga never applies a hint. The preview
also names the closed months the booking would change. The answers:
  y            book it as shown
  s            skip it: it stays out of the books, for the reason aga asks
  N            not now (an empty line too): it waits
  q            stop the walk
  1=half 2=none 3=asset 4=noasset in=2026-12
               change lines' deductions, fixed-asset marks and the month to
               deduct in (in=earliest for the first possible one); the
               purchase is shown again
The same changes can be given as --line, --fixed-asset and --deduct-in, and
--yes books one purchase as shown. A purchase in the books is booked again
with --replace and --reason, from its XML, starting from the choices it was
booked with.

A sale issued elsewhere (in inFakt, say) is booked as books import books an
invoice, with the same --rate, --item-rate, --entered-on and --pit; the preview
shows what the books take differently from the XML; a sale to a Polish business
also its VAT per rate, its annotations and a metoda kasowa that disagrees with
the books' settings. A sale aga cannot book from its XML says why, and is booked
from its PDF: books import --ksef-number; one the books cannot hold at all is
left out with invoice skip.

A sale aga sent to KSeF that is not in the books yet (invoice issue --no-book,
or a booking that failed after KSeF accepted it) is booked the way issue books
it.

A sale aga wrote whose draft and record of sending the books do not have
(fetch holds it) is taken over: its draft is made again from KSeF's XML, with
the client of its buyer's NIP or VAT ID and --rate, --item-rate and --pit for an
invoice, shown and asked, then booked as a send is. A correction takes the
state its invoice had before it, so its invoice and earlier corrections come
first. If you sent it with ksef send and still have its XML and record, book
it with books import <its XML> instead.`,
		Example: `  aga invoice book
  aga invoice book biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026
  aga invoice book orlen-sa--FV-123 --line 1=half --deduct-in 2026-11
  aga invoice book orlen-sa--FV-123 --replace --line 2=none --reason "line 2 was private"
  aga invoice book 001/092026/1 --item-rate 2=8.5
  aga invoice book FV/2026/10/001`,
		Args: cobra.MaximumNArgs(1),
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if err := o.parse(); err != nil {
			return err
		}
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			if len(args) == 0 {
				return o.walk(ctx, r, s)
			}
			return o.run(ctx, r, args[0], s)
		})(c, args)
	}
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoiceBookCmd(), newInvoiceSkipCmd())
}

func (o *invoiceBookOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "Book without asking for confirmation")
	cmd.Flags().StringArrayVar(&o.lines, "line", nil, "A line's deduction, N=full|half|none, or fixed-asset mark (K_40/K_41), N=asset|noasset, lines numbered from 1 (repeatable)")
	cmd.Flags().IntSliceVar(&o.fixedAssets, "fixed-asset", nil, "A line that is a fixed asset (K_40/K_41), by number, as --line N=asset (repeatable)")
	cmd.Flags().StringVar(&o.deductIn, "deduct-in", "", "Month to deduct in, up to 3 months after the earliest one (YYYY-MM), or earliest")
	cmd.Flags().StringVar(&o.rate, "rate", "", "Sale issued elsewhere: ryczałt rate in percent for every item of the invoice")
	cmd.Flags().StringArrayVar(&o.itemRates, "item-rate", nil, "Sale issued elsewhere: ryczałt rate of one item as N=RATE, items numbered from 1 (repeatable)")
	cmd.Flags().StringVar(&o.enteredOn, "entered-on", "", "Sale issued elsewhere: date it entered your revenue register, when you kept it before aga (YYYY-MM-DD); default: today")
	cmd.Flags().StringVar(&o.pit, "pit", "", "Sale issued elsewhere: PIT method of this invoice when it differs from its year: accrual or cash (see books set-pit)")
	cmd.Flags().BoolVar(&o.vatInPLN, "vat-in-pln", false, "Sale issued elsewhere to a Polish business in another currency than PLN: its VAT is payable in PLN, so its payments in that currency are net first")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Book a purchase that is in the books again, from its XML, with other choices (needs --reason)")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the purchase is booked again (with --replace)")
}

// purchaseFlags reports whether a flag of a purchase is given
func (o *invoiceBookOptions) purchaseFlags() bool {
	return !o.changes.empty()
}

// saleFlags reports whether a booking choice of a sale issued elsewhere is given
func (o *invoiceBookOptions) saleFlags() bool {
	return o.rate != "" || len(o.itemRates) > 0 || o.enteredOn != "" || o.pit != ""
}

func (o *invoiceBookOptions) parse() error {
	switch {
	case o.replace && strings.TrimSpace(o.reason) == "":
		return i18n.Errorf("--replace needs --reason")
	case !o.replace && o.reason != "":
		return i18n.Errorf("--reason goes with --replace")
	}
	o.changes = lineChanges{}
	for _, spec := range o.lines {
		if err := o.changes.addLine(spec); err != nil {
			return i18n.Wrap(err, "--line: %v", err)
		}
	}
	for _, n := range o.fixedAssets {
		if err := o.changes.addLine(strconv.Itoa(n) + "=asset"); err != nil {
			return i18n.Wrap(err, "--fixed-asset: %v", err)
		}
	}
	if o.deductIn != "" {
		if err := o.changes.addMonth(o.deductIn); err != nil {
			return i18n.Wrap(err, "--deduct-in: %v", err)
		}
	}
	return nil
}

func (o *invoiceBookOptions) run(ctx context.Context, r *repo.Repo, arg string, s ioStreams) error {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	if rec, ok := recs.Sale(arg); ok {
		if o.replace {
			return i18n.NewError("--replace is for a purchase in the books; %s is a sale", rec.Number())
		}
		return o.bookSale(ctx, r, rec, s)
	}
	if k, ok := findKSeFSale(recs, arg); ok {
		if o.replace {
			return i18n.NewError("--replace is for a purchase in the books; %s is a sale", k.Number)
		}
		return o.bookFetchedSale(ctx, r, k, s)
	}
	rec, err := findPurchaseRecord(recs, arg)
	if err != nil {
		state, lerr := loadBooks(r)
		if lerr != nil {
			return err
		}
		if found := state.findPurchases(arg, ""); len(found) == 1 {
			return i18n.NewError("purchase %s was imported, not fetched from KSeF; to change it, import its document again: aga books import-purchase <file> --replace %s --reason …", found[0].id, found[0].id)
		}
		return err
	}
	if o.saleFlags() {
		return i18n.NewError("--rate, --item-rate, --entered-on and --pit are for a sale issued elsewhere; %s is a purchase", rec.ID())
	}
	return o.bookPurchase(ctx, r, rec, s)
}

// bookSale books an invoice aga sent that KSeF accepted and the books lack
func (o *invoiceBookOptions) bookSale(ctx context.Context, r *repo.Repo, rec invoices.SaleRecord, s ioStreams) error {
	if o.purchaseFlags() {
		return i18n.NewError("--line, --fixed-asset and --deduct-in are for purchases; %s is a sale", rec.Number())
	}
	if o.saleFlags() {
		return i18n.NewError("invoice %s is one aga issues: its booking choices are in its record (aga invoice new --replace changes a draft's)", rec.Number())
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	journal, err := saleJournal(r, rec)
	if err != nil {
		return err
	}
	switch st := invoices.SaleStatus(rec, journal, invoiceBooks{state.ledger}, booksToday()); st.State {
	case invoices.StateAccepted:
	case invoices.StatePaid, invoices.StateOutstanding, invoices.StateOverdue, invoices.StateBooked:
		return i18n.Errorf("invoice %s is in the books already", rec.Number())
	case invoices.StateDraft:
		return i18n.Errorf("invoice %s was not sent; send and book it with aga invoice issue %s", rec.Number(), rec.Number())
	default:
		return i18n.Errorf("invoice %s is %s in KSeF, not accepted; finish it with aga invoice issue %s", rec.Number(), st.State, rec.Number())
	}
	if !journal.Finished() {
		return i18n.Errorf("the send of invoice %s is not finished (session or UPO); finish it with aga invoice issue %s", rec.Number(), rec.Number())
	}
	return bookSale(ctx, r, s, rec, commitf("book %s (KSeF %s)", rec.Number(), journal.KSeFNumber), nil)
}

// bookFetchedSale books a sale issued elsewhere from the XML invoice fetch
// stored, with the choices books import takes
func (o *invoiceBookOptions) bookFetchedSale(ctx context.Context, r *repo.Repo, k invoices.KSeFSaleRecord, s ioStreams) error {
	if o.purchaseFlags() {
		return i18n.NewError("--line, --fixed-asset and --deduct-in are for purchases; %s is a sale", k.Number)
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if _, booked := (invoiceBooks{state.ledger}).Sale(k.Number, k.KSeFNumber); booked {
		return i18n.Errorf("invoice %s is in the books already", k.Number)
	}
	if k.Skip != nil {
		return i18n.Errorf("invoice %s is skipped (%s); undo it with aga invoice skip %s --undo", k.Number, k.Skip.Reason, k.Number)
	}
	if k.Environment != string(ksef.EnvProd) {
		trial, err := trialBooks(r)
		if err != nil {
			return err
		}
		if !trial {
			return notTrialBooksError(i18n.Sprintf("invoice %s came from the KSeF %s environment", k.Number, k.Environment), k.Environment)
		}
	}
	f, err := readFetchedSale(r, k)
	if err != nil {
		return err
	}
	if f.peek.ByAga {
		return o.takeOverHeld(ctx, r, state, k, f, s)
	}
	if f.refusal != nil {
		return saleRefusalError(k, f.refusal)
	}
	inv := f.read.Invoice
	if inv.Number != k.Number {
		return i18n.Errorf("the XML of invoice %s gives the number %s (Fa/P_2)", k.Number, inv.Number)
	}
	if err := applyVATInPLN(&inv, o.vatInPLN); err != nil {
		return err
	}
	f.read.Invoice = inv
	data, err := json.MarshalIndent(inv, "", "  ")
	if err != nil {
		return err
	}
	imp := &booksImportOptions{yes: o.yes, ksefNumber: k.KSeFNumber, rate: o.rate, itemRates: o.itemRates,
		enteredOn: o.enteredOn, pit: o.pit, fromRecord: true, prefix: invoicePrefix,
		subject: commitf("book %s (KSeF %s)", k.Number, k.KSeFNumber)}
	if err := imp.parse(); err != nil {
		return err
	}
	cash := profileCashAccounting(r)
	settingsCash := state.ledger.VATCash(inv.ServicePeriod.To.Month())
	imp.preview = func(out io.Writer) { printFetchedSale(out, cli.PainterFor(out), f, cash, settingsCash) }
	return imp.book(ctx, r, inv, data, k.XMLPath(), nil, s)
}

// bookPurchase books a fetched purchase from its XML with the choices given
func (o *invoiceBookOptions) bookPurchase(ctx context.Context, r *repo.Repo, rec invoices.PurchaseRecord, s ioStreams) error {
	outcome, err := o.decidePurchase(ctx, r, rec, s, false)
	switch {
	case err != nil || (outcome != outcomeDeferred && outcome != outcomeEnded):
		return err
	case o.replace:
		return i18n.Errorf("purchase %s stays as it is booked", rec.ID())
	}
	return i18n.Errorf("purchase %s is not booked", rec.ID())
}

// purchaseOutcome is how deciding one purchase ended
type purchaseOutcome int

const (
	// outcomeFailed: an error stopped it, and what it wrote is to be rolled
	// back
	outcomeFailed purchaseOutcome = iota
	outcomeBooked
	outcomeSkipped
	// outcomeDeferred: not now
	outcomeDeferred
	// outcomeEnded: the end of input left it, and ends a walk
	outcomeEnded
	// outcomeStopped: the walk is to stop
	outcomeStopped
	// outcomeUnsupported: aga cannot book it here; the error says what to
	// do with it, and a walk goes on
	outcomeUnsupported
)

// decidePurchase shows a fetched purchase as it would be booked and books it
// with --yes; otherwise it asks, taking changes to the lines' choices until
// the purchase is booked, skipped or left. walk adds the answer that stops a
// walk. An error comes with outcomeFailed, or with outcomeUnsupported when
// aga cannot book the purchase here.
func (o *invoiceBookOptions) decidePurchase(ctx context.Context, r *repo.Repo, rec invoices.PurchaseRecord, s ioStreams, walk bool) (purchaseOutcome, error) {
	if rec.Skip != nil {
		return 0, i18n.Errorf("purchase %s is skipped (%s); undo it with aga invoice skip %s --undo", rec.ID(), rec.Skip.Reason, rec.ID())
	}
	if rec.Environment != string(ksef.EnvProd) {
		trial, err := trialBooks(r)
		if err != nil {
			return 0, err
		}
		if !trial {
			return outcomeUnsupported, notTrialBooksError(i18n.Sprintf("purchase %s came from the KSeF %s environment", rec.ID(), rec.Environment), rec.Environment)
		}
	}
	// the booking is found before anything is built, so a purchase booked
	// from another document is never booked a second time from its XML
	state, err := loadBooks(r)
	if err != nil {
		return 0, err
	}
	booking, booked := purchaseBooking(state, rec)
	switch {
	case booked && !o.replace:
		return 0, i18n.NewError("purchase %s is in the books already; to book it with other choices: aga invoice book %s --replace --reason \"…\"", rec.ID(), rec.ID())
	case !booked && o.replace:
		return 0, i18n.NewError("purchase %s is not in the books; book it without --replace", rec.ID())
	case booked && booking.Invoice.Source.SHA256 != rec.XMLSHA256:
		id := booking.Invoice.ID()
		return 0, i18n.NewError("purchase %s is booked as %s from another document, not from its XML; change it with aga books import-purchase <file> --replace %s --reason …", rec.ID(), id, id)
	}
	xmlPath := books.PurchaseDocumentPath(rec.IssueDate.Time().Year(), rec.ID())
	xml, err := r.ReadFile(xmlPath)
	if err != nil {
		return 0, i18n.Errorf("read %s: %w", xmlPath, err)
	}
	if booked && ksef.SHA256Hex(xml) != rec.XMLSHA256 {
		return 0, i18n.NewError("%s does not match the hash of purchase %s in its record; check the books with aga books verify", xmlPath, rec.ID())
	}
	read, err := fa3.ReadPurchase(xml, rec.KSeFNumber, filepath.Base(xmlPath))
	if err != nil {
		return outcomeUnsupported, i18n.Errorf("aga cannot book purchase %s: %v; leave it out with aga invoice skip %s --reason …", rec.ID(), i18n.Localize(err), rec.ID())
	}

	var choices purchaseChoices
	imp := &booksImportPurchaseOptions{yes: o.yes, prefix: invoicePrefix, subject: "book " + rec.ID()}
	if booked {
		choices = documentChoices(booking.Invoice, sourceBooked)
		imp.replace, imp.reason, imp.subject = booking.Invoice.ID(), o.reason, "book "+rec.ID()+" again"
	} else {
		recs, err := invoices.LoadRecords(r.FS())
		if err != nil {
			return 0, err
		}
		choices = rememberedChoices(books.RememberPurchase(read, state.inputs.DomesticPurchases, skippedPurchases(r, recs)))
	}
	if rows, err := fa3.PurchaseRows(xml, read.Lines); err == nil {
		choices.rows = append([]books.InvoiceRow{}, rows...)
	}
	if err := o.changes.apply(rec.ID(), read.Lines, &choices); err != nil {
		return 0, err
	}

	for {
		p := choices.applied(read)
		data, err := books.MarshalDocument(p)
		if err != nil {
			return 0, err
		}
		imp.choices = &choices
		prep, err := imp.prepare(ctx, r, data, filepath.Base(xmlPath))
		if err != nil {
			if errors.Is(err, errAlreadyImported) {
				i18n.Fprintf(s.out, "%s\n", i18n.Localize(err))
				return outcomeBooked, nil
			}
			return 0, err
		}
		prep.doc.preview(s.out, prep.state)
		prep.printImpact(s.out)
		if booked {
			printCorrectionsOf(s.out, r, prep.state, booking.Invoice.ID())
		}
		if o.yes {
			if m := choices.missing(); len(m) > 0 {
				return 0, i18n.NewError("the books cannot tell some lines of purchase %s; give them with --line: %s", rec.ID(), strings.Join(m, "; "))
			}
			return finished(outcomeBooked, imp.record(ctx, r, s, prep))
		}

		a, err := askPurchaseChanges(s, walk, rec.ID(), read, prep.state, &choices)
		if err != nil {
			return 0, err
		}
		switch a.kind {
		case answerBook:
			return finished(outcomeBooked, imp.record(ctx, r, s, prep))
		case answerSkip:
			reason, ok, err := askSkipReason(s)
			if err != nil {
				return 0, err
			}
			if !ok {
				return outcomeEnded, nil
			}
			return finished(outcomeSkipped, (&invoiceSkipOptions{reason: reason}).run(ctx, r, rec.ID(), s))
		case answerLater:
			return outcomeDeferred, nil
		case answerEnd:
			return outcomeEnded, nil
		case answerStop:
			return outcomeStopped, nil
		}
		// changes were applied: show the purchase again
	}
}

// finished is outcome, or outcomeFailed when err says writing it failed
func finished(outcome purchaseOutcome, err error) (purchaseOutcome, error) {
	if err != nil {
		return outcomeFailed, err
	}
	return outcome, nil
}

// purchaseBooking finds the booking of a fetched purchase by its id or its
// KSeF number, as invoice list finds it
func purchaseBooking(state *booksState, rec invoices.PurchaseRecord) (books.StoredDomesticPurchase, bool) {
	for _, p := range state.inputs.DomesticPurchases {
		if p.Invoice.ID() == rec.ID() || (rec.KSeFNumber != "" && p.Invoice.KSeFNumber == rec.KSeFNumber) {
			return p, true
		}
	}
	return books.StoredDomesticPurchase{}, false
}

// printCorrectionsOf names the booked corrections of purchase id: booking it
// again leaves their choices as they are
func printCorrectionsOf(out io.Writer, r *repo.Repo, state *booksState, id string) {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return
	}
	for _, d := range state.ledger.DomesticPurchases {
		if d.Corrects != id {
			continue
		}
		if _, err := findPurchaseRecord(recs, d.ID); err == nil {
			i18n.Fprintf(out, "Correction %s of this purchase keeps its own choices; if they should change, book it again too: aga invoice book %s --replace --reason …\n", d.Invoice.Number, d.ID)
		} else {
			i18n.Fprintf(out, "Correction %s of this purchase keeps its own choices; if they should change, import it again too: aga books import-purchase <file> --replace %s --reason …\n", d.Invoice.Number, d.ID)
		}
	}
}

// askPurchaseChanges asks the purchase question; changes are applied to
// choices when they are valid for the purchase read, and asked again when
// they are not
func askPurchaseChanges(s ioStreams, walk bool, id string, read books.DomesticPurchase, state *booksState, choices *purchaseChoices) (purchaseAnswer, error) {
	for {
		a, err := askPurchase(s, walk)
		if err == nil && a.kind == answerBook {
			if m := choices.missing(); len(m) > 0 {
				i18n.Fprintf(s.out, "The books cannot tell some lines; choose first: %s\n", strings.Join(m, "; "))
				continue
			}
		}
		if err != nil || a.kind != answerChange {
			return a, err
		}
		next := choices.clone()
		if err := a.changes.apply(id, read.Lines, &next); err != nil {
			i18n.Fprintf(s.out, "%s\n", i18n.Localize(err))
			continue
		}
		if msg := state.ledger.DeductInProblem(next.applied(read)); !msg.IsZero() {
			i18n.Fprintf(s.out, "%s\n", msg.String())
			continue
		}
		*choices = next
		return a, nil
	}
}

// skippedPurchases are the fetched purchases left out of the books, as the
// memory reads them
func skippedPurchases(r *repo.Repo, recs invoices.Records) []books.SkippedPurchase {
	var out []books.SkippedPurchase
	for _, p := range recs.Purchases {
		if p.Skip == nil {
			continue
		}
		xml, _ := r.ReadFile(books.PurchaseDocumentPath(p.IssueDate.Time().Year(), p.ID()))
		out = append(out, books.SkippedPurchase{ID: p.ID(), NIP: p.Supplier.NIP, Number: p.Number, Reason: p.Skip.Reason,
			Received: receivedOn(p), Correction: xml != nil && fa3.IsCorrectionXML(xml)})
	}
	return out
}

// findPurchaseRecord finds a fetched purchase by its id, number or KSeF number
func findPurchaseRecord(recs invoices.Records, arg string) (invoices.PurchaseRecord, error) {
	var matches []invoices.PurchaseRecord
	for _, p := range recs.Purchases {
		if p.ID() == arg || p.KSeFNumber == arg {
			return p, nil
		}
		if p.Number == arg {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return invoices.PurchaseRecord{}, i18n.Errorf("there is no invoice %s to book; see invoice list", arg)
	case 1:
		return matches[0], nil
	}
	var ids []string
	for _, p := range matches {
		ids = append(ids, p.ID())
	}
	return invoices.PurchaseRecord{}, i18n.Errorf("several suppliers' purchases have number %s; give the id: %s", arg, strings.Join(ids, ", "))
}

// --- invoice skip ---

// invoiceSkipOptions holds the flags of invoice skip
type invoiceSkipOptions struct {
	reason  string
	undo    bool
	replace bool
	yes     bool
}

func newInvoiceSkipCmd() *cobra.Command {
	o := &invoiceSkipOptions{}
	cmd := &cobra.Command{
		Use:   "skip <number|id>",
		Short: "Leave a fetched invoice out of the books",
		Long: `Leave out of the books an invoice fetch found in KSeF: a purchase that is not for
the business, one aga cannot book, or a sale issued elsewhere that does not
belong in these books. The reason is kept in its record; it no longer waits for
you in invoice list and aga next. --undo takes it back.

A purchase already in the books is taken out with --replace: its booking and
the payments recorded for it with books pay are listed, and removed in one
commit with the skip. Its XML and its record stay. --undo afterwards only
takes the skip back, so the purchase waits to be booked again; aga revert
<change> brings the booking and the payments back.`,
		Example: `  aga invoice skip allegro--FV-777 --reason "private purchase"
  aga invoice skip allegro--FV-777 --undo
  aga invoice skip allegro--FV-777 --replace --reason "booked by mistake: private"`,
		Args: cobra.ExactArgs(1),
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if !o.undo && strings.TrimSpace(o.reason) == "" {
			return i18n.NewError("give the --reason it stays out of the books")
		}
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			return o.run(ctx, r, args[0], s)
		})(c, args)
	}
	return cmd
}

func (o *invoiceSkipOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the invoice stays out of the books (required)")
	cmd.Flags().BoolVar(&o.undo, "undo", false, "Take a skipped invoice back")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Take a purchase in the books out of them, with the payments recorded for it (needs --reason)")
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "With --replace, take it out without asking for confirmation")
}

func (o *invoiceSkipOptions) run(ctx context.Context, r *repo.Repo, arg string, s ioStreams) error {
	switch {
	case o.replace && o.undo:
		return i18n.NewError("--replace and --undo do not go together")
	case o.replace && strings.TrimSpace(o.reason) == "":
		return i18n.Errorf("--replace needs --reason")
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	b := invoiceBooks{state.ledger}
	skip := &invoices.Skip{Reason: strings.TrimSpace(o.reason)}
	if o.undo {
		skip = nil
	}
	var path, id, replacing string
	var doc any
	if k, ok := findKSeFSale(recs, arg); ok {
		if o.replace {
			return i18n.NewError("--replace is for a purchase in the books; %s is a sale", k.Number)
		}
		if _, booked := b.Sale(k.Number, k.KSeFNumber); booked {
			return i18n.Errorf("invoice %s is in the books; a booked invoice is not skipped", k.Number)
		}
		k.Skip = skip
		path, id, doc = k.Path(), k.Number, k
	} else {
		p, err := findPurchaseRecord(recs, arg)
		if err != nil {
			return err
		}
		booking, booked := purchaseBooking(state, p)
		switch {
		case booked && o.replace:
			return o.skipBooked(ctx, r, s, state, p, booking)
		case booked:
			return i18n.Errorf("purchase %s is in the books; to take it out of them: aga invoice skip %s --replace --reason \"…\"", p.ID(), p.ID())
		case o.replace:
			return i18n.NewError("purchase %s is not in the books; skip it without --replace", p.ID())
		}
		p.Skip = skip
		path, id, doc = p.Path(), p.ID(), p
		if o.undo {
			replacing, _ = skipReplacingBooking(ctx, r, id)
		}
	}
	subject := "skip " + id
	if o.undo {
		subject = "unskip " + id
	}
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: subject, reason: o.reason,
		write: func() error { return writeRecord(r, path, doc) }})
	if err == nil && replacing != "" {
		i18n.Fprintf(s.out, "The booking and the payments the skip took out (change %s) do not come back; book it again with aga invoice book %s, or bring them back with aga revert %s.\n", replacing, id, replacing)
	}
	return err
}

// skipReplacingBooking is the change that skipped purchase id taking its
// booking out, when that skip is the one in force
func skipReplacingBooking(ctx context.Context, r *repo.Repo, id string) (string, bool) {
	entries, err := r.History(ctx)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		switch e.Subject {
		case invoicePrefix + commitf("skip %s replacing its booking", id):
			return e.Short, true
		case invoicePrefix + "skip " + id, invoicePrefix + "unskip " + id:
			return "", false
		}
	}
	return "", false
}

// skipBooked takes a booked purchase out of the books: its booking and the
// payments recorded for it are removed and its record gets the skip, in one
// commit, after they are listed and confirmed
func (o *invoiceSkipOptions) skipBooked(ctx context.Context, r *repo.Repo, s ioStreams, state *booksState, rec invoices.PurchaseRecord, booking books.StoredDomesticPurchase) error {
	id := booking.Invoice.ID()
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	for _, d := range state.ledger.DomesticPurchases {
		if d.Corrects != id {
			continue
		}
		if c, err := findPurchaseRecord(recs, d.ID); err == nil {
			return i18n.NewError("purchase %s is corrected by %s in the books, which would then correct nothing; take the correction out first: aga invoice skip %s --replace --reason …", rec.ID(), d.Invoice.Number, c.ID())
		}
		return i18n.NewError("purchase %s is corrected by %s in the books, which would then correct nothing; take the correction out first (aga revert of its import)", rec.ID(), d.Invoice.Number)
	}
	files := []string{booking.Path}
	if meta := strings.TrimSuffix(booking.Path, ".json") + ".meta.json"; r.Exists(meta) {
		files = append(files, meta)
	}
	p := cli.PainterFor(s.out)
	fprintLabeled(s.out, p, i18n.Sprintf("Purchase:  %s from %s, deducting %s PLN\n", booking.Invoice.Number, booking.Invoice.Supplier.Name, booking.Invoice.DeductedVAT().StringFixed(2)))
	var payments []books.Payment
	for _, pay := range state.inputs.Payments {
		if pay.Document == books.DocumentPurchase && pay.Supplier == books.Slug(booking.Invoice.Supplier.Name) && pay.Invoice == booking.Invoice.Number {
			payments = append(payments, pay)
			files = append(files, books.PurchasePaymentPath(pay.Date, id, pay.Seq))
			fprintLabeled(s.out, p, i18n.Sprintf("Payment:   %s %s on %s, removed with it\n", pay.Amount.StringFixed(2), pay.Currency, pay.Date))
		}
	}
	printPurchaseImpact(s.out, p, state, closedVATImpact(state, func(in *books.Inputs) {
		in.DomesticPurchases = slices.DeleteFunc(in.DomesticPurchases, func(d books.StoredDomesticPurchase) bool { return d.Path == booking.Path })
		in.Payments = slices.DeleteFunc(in.Payments, func(pay books.Payment) bool { return slices.Contains(payments, pay) })
	}), nil)
	i18n.Fprintf(s.out, "Its XML and record stay. invoice skip --undo later takes only the skip back, and the purchase waits to be booked again; aga revert <change> brings the booking and the payments back.\n")
	if !o.yes && !confirm(s, i18n.T("Take this purchase out of the books? [y/N] ")) {
		return i18n.Errorf("purchase %s stays in the books", rec.ID())
	}

	if err := r.RequireClean(ctx); err != nil {
		return err
	}
	rec.Skip = &invoices.Skip{Reason: strings.TrimSpace(o.reason)}
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: commitf("skip %s replacing its booking", rec.ID()), reason: o.reason,
		write: func() error {
			for _, f := range files {
				if err := r.RemoveFile(f); err != nil {
					return err
				}
			}
			return writeRecord(r, rec.Path(), rec)
		}})
	if err != nil {
		if rerr := r.Rollback(ctx); rerr != nil {
			return errors.Join(err, rerr)
		}
	}
	return err
}

// findKSeFSale finds a sale issued elsewhere by its number or KSeF number
func findKSeFSale(recs invoices.Records, arg string) (invoices.KSeFSaleRecord, bool) {
	for _, k := range recs.KSeFSales {
		if k.Number == arg || k.KSeFNumber == arg {
			return k, true
		}
	}
	return invoices.KSeFSaleRecord{}, false
}

// takeOverHeld takes over k, an invoice aga wrote that the books hold with
// neither its draft nor the record of its send: its draft record is made
// again from KSeF's XML, shown with its booking and asked, then written with
// a rebuilt record of the send in place of k and booked as a send is, in one
// commit. Nothing is written when the draft cannot be made again or the
// books would not take it now
func (o *invoiceBookOptions) takeOverHeld(ctx context.Context, r *repo.Repo, state *booksState, k invoices.KSeFSaleRecord, f fetchedSale, s ioStreams) error {
	correction := fa3.IsCorrectionXML(f.xml)
	switch {
	case o.enteredOn != "":
		return i18n.Errorf("--entered-on is for a sale issued elsewhere; invoice %s is one aga wrote", k.Number)
	case correction && (o.rate != "" || len(o.itemRates) > 0 || o.pit != ""):
		return i18n.Errorf("--rate, --item-rate and --pit are for an invoice; correction %s is booked as the invoice it corrects", k.Number)
	case k.AcceptedAt == nil:
		return i18n.Errorf("aga has not recorded when KSeF accepted invoice %s; run aga invoice fetch, then aga invoice book %s again", k.Number, k.Number)
	}
	env, err := ksef.ParseEnvironment(k.Environment)
	if err != nil {
		return err
	}
	nip, err := booksNIP(r)
	if err != nil {
		return err
	}
	rec, err := o.recreateHeld(r, k, f, nip)
	if errors.Is(err, invoices.ErrCannotRecreate) {
		ways := i18n.Sprintf("book it from its PDF with aga books import <invoice.json> --ksef-number %s, or leave it out with aga invoice skip %s --reason …", k.KSeFNumber, k.Number)
		if correction {
			ways = i18n.Sprintf("leave it out with aga invoice skip %s --reason …", k.Number)
		}
		return i18n.Errorf("%w; %s", err, ways)
	}
	if err != nil {
		return err
	}

	p := cli.PainterFor(s.out)
	cli.FprintInfo(s.out, paintProse(p, i18n.Sprintf("Invoice %s is in KSeF (KSeF %s), written by aga; the books have neither its draft nor the record of its send. aga takes it over: it makes its draft again from KSeF's XML, then books it.", k.Number, k.KSeFNumber)))
	if correction {
		if err := checkCorrectionBooking(state, rec); err != nil {
			return err
		}
		printCorrectionDraft(s.out, rec)
	} else {
		inv, err := fa3.Parse(f.xml, path.Base(k.XMLPath()))
		if err != nil {
			return err
		}
		rates, err := checkSaleBooking(state, rec, inv)
		if err != nil {
			return err
		}
		printInvoiceToImport(s.out, p, inv, rates, nil)
	}
	if !o.yes && !confirm(s, i18n.T("Take it over and book it? [y/N] ")) {
		return errCancelled
	}

	sub := ksef.TakenOver(env, nip, rec.Number(), f.xml, k.KSeFNumber, *k.AcceptedAt, time.Now())
	xmlRel := books.DocumentPath(rec.Year(), rec.Number(), ".xml")
	write := func() error {
		if err := writeRecord(r, rec.Path(), rec); err != nil {
			return err
		}
		if err := takeOver(r, rec.Year(), rec.Number(), f.xml, sub); err != nil {
			return err
		}
		if old := k.XMLPath(); old != xmlRel {
			if err := r.RemoveFile(old); err != nil {
				return err
			}
		}
		return r.RemoveFile(k.Path())
	}
	err = write()
	if err == nil {
		held := func(p string) bool { return p == rec.Path() || p == k.Path() || p == k.XMLPath() }
		err = bookSale(ctx, r, s, rec, commitf("book %s (KSeF %s), taken over from KSeF", rec.Number(), k.KSeFNumber), held)
	}
	if err != nil {
		if rerr := r.Rollback(ctx); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	return nil
}

// recreateHeld makes again the draft record of k, the invoice aga wrote in
// f, from the books' records, profile and clients and the booking flags
func (o *invoiceBookOptions) recreateHeld(r *repo.Repo, k invoices.KSeFSaleRecord, f fetchedSale, nip string) (invoices.SaleRecord, error) {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return invoices.SaleRecord{}, err
	}
	clients, err := invoices.LoadClients(r.FS())
	if err != nil {
		return invoices.SaleRecord{}, err
	}
	// a correction without a payment takes the bank from the profile; an
	// invoice needs none
	profile, _ := invoices.LoadProfile(r.FS())
	booking := invoices.Booking{Rate: o.rate, PIT: o.pit}
	for _, spec := range o.itemRates {
		n, rate, _ := strings.Cut(spec, "=")
		if _, _, err := books.ParseItemRate(spec); err != nil {
			return invoices.SaleRecord{}, i18n.Wrap(err, "--item-rate: %v", err)
		}
		if booking.ItemRates == nil {
			booking.ItemRates = map[string]string{}
		}
		booking.ItemRates[strings.TrimSpace(n)] = strings.TrimSpace(rate)
	}
	opts := invoices.RecreateOptions{AcceptedAt: *k.AcceptedAt, Booking: booking, Profile: profile, Clients: clients, NIP: nip}
	for _, rec := range recs.Sales {
		if !rec.IsCorrection() {
			continue
		}
		journal, err := saleJournal(r, rec)
		if err != nil {
			return invoices.SaleRecord{}, err
		}
		standing := invoices.CorrectionStanding{Record: rec}
		if journal != nil && journal.Status == ksef.StatusAccepted {
			standing.AcceptedAt = journal.AcceptedAt
		}
		opts.Corrections = append(opts.Corrections, standing)
	}
	for _, other := range recs.KSeFSales {
		if other.Number == k.Number || !other.HasXML() {
			continue
		}
		if h, err := readFetchedSale(r, other); err == nil && h.peek.ByAga {
			opts.Held = append(opts.Held, invoices.HeldSale{Record: other, XML: h.xml})
		}
	}
	return invoices.Recreate(k.Number, f.xml, recs, opts)
}

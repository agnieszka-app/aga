package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/textfile"

	"github.com/spf13/cobra"
)

// booksImportOptions holds the flags of books import
type booksImportOptions struct {
	yes        bool
	replace    string
	reason     string
	ksefNumber string
	rate       string
	itemRates  []string
	choice     books.RateChoice
	// enteredOn is when the invoice entered a register kept before aga
	enteredOn string
	entered   *books.Date
	// pit overrides the year's PIT method for this invoice
	pit string
	// vatInPLN and noVATInPLN say whether the VAT of a Polish invoice in
	// another currency, read from an XML, is payable in PLN; fromXML marks
	// an invoice read from one, whose JSON aga writes
	vatInPLN, noVATInPLN, fromXML bool

	// set by invoice issue and invoice book, which book an invoice aga
	// issued from its documents in the books
	fromRecord bool              // the invoice has an aga record: no record guard
	follows    bool              // the invoice follows a correction to zero about to be booked
	quiet      bool              // no preview: it was shown before the send
	prefix     string            // commit subject prefix, empty: books:
	subject    string            // commit subject, empty: import <number>
	allowDirty func(string) bool // uncommitted paths the booking commits along
	// buyerStatus is the buyer's VAT status for the service end, from the
	// white list's answer stored when invoice issue sent the invoice; it is
	// written with the sale
	buyerStatus *books.BuyerStatus
	// preview, set by invoice book for a sale issued elsewhere, adds lines to
	// the preview after the invoice
	preview func(io.Writer)
}

// issuedInvoice is an FA(3) invoice aga issued and sent to KSeF, with the
// documents stored next to the sale
type issuedInvoice struct {
	xml    []byte
	record []byte
	upo    []byte
	sub    *ksef.Submission
}

func newBooksImportCmd() *cobra.Command {
	o := &booksImportOptions{}
	cmd := &cobra.Command{
		Use:   "import <file|->",
		Short: "Import a sale invoice from parser JSON",
		Long: `Import a sale invoice in the sale-invoice/v1 format (schemas/sale-invoice.v1.json),
as produced by your invoice parser. Use - to read it from stdin.

The invoice is validated and shown for confirmation, then stored as is under
inputs/sales/ with an import record, and the books are replayed and committed.

Each item gets a ryczałt rate: --item-rate for that item (items are numbered
from 1), else --rate for the whole invoice, else a rate_rules entry of the
settings matching the item name, else the settings ryczalt_rate. The rates are
stored next to the invoice; books set-rate changes them later.

Importing the same document again (same source.sha256) does nothing. To fix an
imported invoice, import the corrected JSON with --replace and --reason; items
that did not change keep the rates you chose for them.

From the date of the books' first invoice in KSeF every sale needs its KSeF
number (--ksef-number, or books set-ksef later) before its month closes; the
import says so when it has none.`,
		Example: `  parse-invoice FV_2026_09_001.pdf > fv.json
  aga books import fv.json --ksef-number 5555555555-20261006-0A1B2C3D4E5F-01

  parse-invoice FV_2026_09_001.pdf | aga books import - --yes

  aga books import fv.json --item-rate 2=8.5

  aga books import fixed.json --replace FV/2026/09/001 --reason "amount misread"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.parse(); err != nil {
				return err
			}
			r, err := openBooks()
			if err != nil {
				return err
			}
			if err := inputOutsideBooks(cmd.Context(), r, args[0]); err != nil {
				return err
			}
			return o.run(cmd.Context(), r, args[0], stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksImportCmd())
}

func (o *booksImportOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "Import without asking for confirmation")
	cmd.Flags().StringVar(&o.replace, "replace", "", "Number of an imported invoice this one replaces")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the invoice is replaced (required with --replace)")
	cmd.Flags().StringVar(&o.ksefNumber, "ksef-number", "", "KSeF number of the invoice, if already issued")
	cmd.Flags().StringVar(&o.rate, "rate", "", "Ryczałt rate in percent for every item of the invoice")
	cmd.Flags().StringArrayVar(&o.itemRates, "item-rate", nil, "Ryczałt rate of one item as N=RATE, items numbered from 1 (repeatable)")
	cmd.Flags().StringVar(&o.enteredOn, "entered-on", "", "Date the invoice entered your revenue register, when you kept it before aga (YYYY-MM-DD); default: today")
	cmd.Flags().StringVar(&o.pit, "pit", "", "PIT method of this invoice when it differs from its year: accrual or cash (see books set-pit)")
	cmd.Flags().BoolVar(&o.vatInPLN, "vat-in-pln", false, "The VAT of a Polish invoice in another currency than PLN, read from its XML, is payable in PLN: its payments in that currency are net first")
	cmd.Flags().BoolVar(&o.noVATInPLN, "no-vat-in-pln", false, "With --replace: the VAT of the invoice is not payable in PLN, whatever the replaced one said")
}

func (o *booksImportOptions) parse() error {
	if o.replace != "" && strings.TrimSpace(o.reason) == "" {
		return i18n.Errorf("--replace needs --reason")
	}
	choice, err := parseRateChoice(o.rate, o.itemRates)
	if err != nil {
		return err
	}
	o.choice = choice
	if o.enteredOn != "" {
		d, err := books.ParseDate(o.enteredOn)
		if err != nil {
			return err
		}
		o.entered = &d
	}
	return nil
}

// parseRateChoice parses --rate and --item-rate
func parseRateChoice(rate string, itemRates []string) (books.RateChoice, error) {
	var c books.RateChoice
	if rate != "" {
		r, err := books.ParseRatePercent(rate)
		if err != nil {
			return c, err
		}
		c.Invoice = &r
	}
	for _, spec := range itemRates {
		n, r, err := books.ParseItemRate(spec)
		if err != nil {
			return c, err
		}
		if c.Items == nil {
			c.Items = map[int]books.Fraction{}
		}
		if _, dup := c.Items[n]; dup {
			return c, i18n.Errorf("--item-rate gives item %d twice", n)
		}
		c.Items[n] = r
	}
	return c, nil
}

func (o *booksImportOptions) run(ctx context.Context, r *repo.Repo, source string, s ioStreams) error {
	if source == "-" && !o.yes {
		return i18n.Errorf("reading the invoice from stdin leaves no input for the confirmation; add --yes")
	}
	data, err := readImportSource(source, s.in)
	if err != nil {
		return err
	}
	var inv books.SaleInvoice
	var issued *issuedInvoice
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		if source == "-" {
			return i18n.Errorf("an FA(3) invoice is imported from its file, next to which aga finds its KSeF record")
		}
		if fa3.IsCorrectionXML(data) {
			return o.importCorrection(ctx, r, source, data, s)
		}
		trial, err := trialBooks(r)
		if err != nil {
			return err
		}
		if inv, issued, err = o.readIssued(source, data, trial); err != nil {
			if hint := elsewhereXMLHint(r, source, data); hint != nil {
				return hint
			}
			return err
		}
		o.fromXML = true
		if err := applyVATInPLN(&inv, o.vatInPLN); err != nil {
			return err
		}
		// the books store the invoice's facts as JSON; the XML goes to documents/
		if data, err = json.MarshalIndent(inv, "", "  "); err != nil {
			return err
		}
	} else if inv, err = books.Decode[books.SaleInvoice](data); err != nil {
		return err
	} else if o.vatInPLN || o.noVATInPLN {
		return i18n.Errorf("--vat-in-pln and --no-vat-in-pln are for an invoice read from its XML: a sale-invoice/v1 JSON says it itself (vat_in_pln)")
	}
	return o.book(ctx, r, inv, data, source, issued, s)
}

// applyVATInPLN marks inv's VAT payable in PLN when on: only a Polish invoice
// in another currency than PLN takes it, and on one marked split payment,
// which implies it, nothing is written
func applyVATInPLN(inv *books.SaleInvoice, on bool) error {
	if !on {
		return nil
	}
	if !inv.ForeignCurrency() {
		return i18n.Errorf("--vat-in-pln is for a Polish invoice in another currency than PLN; %s is not one", inv.Number)
	}
	inv.SetVATPayableInPLN(true)
	return nil
}

// book books inv, whose bytes as the books store them are data, read from
// source; issued are the KSeF documents of an invoice aga sent
func (o *booksImportOptions) book(ctx context.Context, r *repo.Repo, inv books.SaleInvoice, data []byte, source string, issued *issuedInvoice, s ioStreams) error {
	if probs := inv.Validate(); len(probs) > 0 {
		return problemsError(probs)
	}

	if _, err := r.RequireCleanExcept(ctx, o.allowDirty); err != nil {
		return err
	}
	if err := o.checkRecords(r, inv); err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if err := o.checkAgainstBooks(state, inv); err != nil {
		if errors.Is(err, errAlreadyImported) {
			if !o.choice.IsZero() {
				return i18n.Errorf("%v; to change its rates use books set-rate", err)
			}
			fmt.Fprintln(s.out, err)
			return nil
		}
		return err
	}

	var previous *books.SaleRates
	var oldRates []books.ItemRate
	if o.replace != "" {
		old, _ := state.findSale(o.replace)
		if o.fromXML && !o.noVATInPLN && old.Invoice.VATInPLN && inv.ForeignCurrency() && !inv.VATPayableInPLN() {
			// the replaced invoice's term stays, as its XML cannot say it
			inv.SetVATPayableInPLN(true)
			if data, err = json.MarshalIndent(inv, "", "  "); err != nil {
				return err
			}
		}
		if bookedFromXML(old.Invoice) {
			recs, err := invoices.LoadRecords(r.FS())
			if err != nil {
				return err
			}
			if _, fetched := fetchedRecordOf(r, recs, old.Invoice, state.ksefNumberOf(o.replace)); fetched {
				return i18n.Errorf("invoice %s was issued elsewhere and booked from its KSeF XML: it cannot be replaced, and aga books no corrections of invoices issued elsewhere; change its booking choices with aga books set-rate, set-pit or set-entered", o.replace)
			}
			return i18n.Errorf("invoice %s was issued through KSeF: it cannot be replaced; correct it with aga invoice correct %s", o.replace, o.replace)
		}
		previous = old.Rates
		oldRates, _ = state.ledger.ItemRates(o.replace)
	}
	rates, err := o.resolveRates(state, inv, previous)
	if err != nil {
		return err
	}

	cash := state.ledger.PITMethodOfInvoice(inv, &rates) == books.PITCash
	if !o.quiet {
		p := cli.PainterFor(s.out)
		printInvoiceToImport(s.out, p, inv, rates, oldRates)
		if line, ok := saleLimitLine(state, inv); ok && o.replace == "" {
			fprintLabeled(s.out, p, line)
		}
		if issued != nil {
			fprintLabeled(s.out, p, i18n.Sprintf("KSeF:      %s\n", issued.sub.KSeFNumber))
			if issued.sub.Environment != ksef.EnvProd {
				cli.FprintWarning(s.out, i18n.Sprintf("sent to the KSeF %s environment, not production", issued.sub.Environment))
			}
		}
		if o.preview != nil {
			o.preview(s.out)
		}
		switch op := state.inputs.Opening; {
		case cash:
			fprintLabeled(s.out, p, i18n.Sprintf("Note: kasowy PIT: the invoice is revenue when it is paid, each payment on its own date (aga books pay).\n"))
		case state.beforeTheBooks(inv):
			fprintLabeled(s.out, p, i18n.Sprintf("Note: revenue date %s is before the books start (%s): no register entry; payments from %s on give exchange differences.\n",
				inv.ServicePeriod.To, op.Start, op.Start))
		}
	}
	// once the books hold a KSeF invoice, every sale issued from its date
	// needs a KSeF number before its month closes: say it now, not at close
	if from, ok := state.ledger.KSeFFrom(); ok && o.ksefNumber == "" && issued == nil &&
		!inv.IssueDate.Before(from) && state.ksefNumberOf(inv.Number) == "" {
		cli.FprintWarning(s.errOut, i18n.Sprintf("invoice %s is issued on or after %s, the date of the books' first invoice in KSeF: its month will not close until its KSeF number is recorded (aga books set-ksef %s <KSeF number>); an invoice issued outside KSeF from that date cannot be booked yet", inv.Number, from, inv.Number))
	}
	if !o.yes && !confirm(s, i18n.T("Import this invoice? [y/N] ")) {
		return i18n.Errorf("import cancelled")
	}

	subject := "import " + inv.Number
	if o.replace != "" {
		subject = commitf("import %s replacing %s", inv.Number, o.replace)
	}
	if o.subject != "" {
		subject = o.subject
	}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject:    subject,
		reason:     o.reason,
		prefix:     o.prefix,
		allowDirty: o.allowDirty,
		write: func() error {
			if err := o.write(r, state, inv, rates, data, source, issued); err != nil {
				return err
			}
			if o.replace == "" {
				return nil
			}
			// the replaced invoice's amount or dates move its payments' differences
			_, err := refreshFXDifferences(r)
			return err
		},
	})
	if err != nil {
		return err
	}
	if !cash && state.getsInvoiceLine(inv) {
		entered := booksToday()
		if o.entered != nil {
			entered = *o.entered
		}
		writeLateEntryWarning(s.out, inv, entered, o.entered == nil)
	}
	return nil
}

// resolveRates gives inv's items their rates as books import does, with the
// PIT method override; previous are the rates of the invoice it replaces
func (o *booksImportOptions) resolveRates(state *booksState, inv books.SaleInvoice, previous *books.SaleRates) (books.SaleRates, error) {
	rates, err := books.ResolveRates(inv, *state.inputs.Settings, o.choice, previous)
	if err != nil {
		return rates, err
	}
	if o.pit != "" {
		if err := state.ledger.CheckPITOverride(inv, o.pit); err != nil {
			return rates, err
		}
		rates.PITMethod = o.pit
	}
	return rates, nil
}

// checkSale runs the checks of booking inv without writing anything, for an
// invoice about to be sent: the seller, its number, its rates and PIT method,
// and its service month still open
func (o *booksImportOptions) checkSale(state *booksState, inv books.SaleInvoice) (books.SaleRates, error) {
	if err := o.checkAgainstBooks(state, inv); err != nil {
		return books.SaleRates{}, err
	}
	if m := inv.ServicePeriod.To.Month(); state.ledger.IsClosed(m) && !o.follows && !followsZero(state, inv.Number) {
		return books.SaleRates{}, i18n.Errorf("%s is closed: invoice %s for it would change what was filed", m, inv.Number)
	}
	return o.resolveRates(state, inv, nil)
}

// checkRecords refuses to import, outside invoice issue and invoice book, an
// invoice whose number has an aga record: its documents are aga's
func (o *booksImportOptions) checkRecords(r *repo.Repo, inv books.SaleInvoice) error {
	if o.fromRecord {
		return nil
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	for _, n := range []string{inv.Number, o.replace} {
		if _, ok := recs.Sale(n); ok && n != "" {
			return i18n.Errorf("invoice %s is one aga issues; send and book it with aga invoice issue %s", n, n)
		}
	}
	return nil
}

// isCash reports an invoice in the books under kasowy PIT
func (st *booksState) isCash(number string) bool {
	for _, s := range st.ledger.Sales {
		if s.Invoice.Number == number {
			return s.PITMethod == books.PITCash
		}
	}
	return false
}

// beforeTheBooks reports an invoice whose revenue falls before the books start:
// it gets no register line
func (st *booksState) beforeTheBooks(inv books.SaleInvoice) bool {
	op := st.inputs.Opening
	return op != nil && inv.ServicePeriod.To.Month().Before(op.Start)
}

// getsInvoiceLine reports whether inv has its own line in the register: its
// revenue month is in the books and was not closed before (a change to a
// closed month reaches the register as a correction line)
func (st *booksState) getsInvoiceLine(inv books.SaleInvoice) bool {
	return !st.beforeTheBooks(inv) && !st.ledger.IsClosed(inv.ServicePeriod.To.Month())
}

// hasInvoiceLine reports whether the register holds inv's own line, open or
// frozen in a closed month, which its recorded entry date reaches
func (st *booksState) hasInvoiceLine(inv books.SaleInvoice) bool {
	for _, e := range st.ledger.Register[inv.ServicePeriod.To.Time().Year()] {
		if e.Document == inv.Number && e.CorrectsPeriod == nil && e.Invoice == "" {
			return true
		}
	}
	return false
}

// writeLateEntryWarning warns when inv entered the register after the 20th of
// the month after its revenue (§ 6 of the ewidencja przychodów regulation);
// with hint, it points to books set-entered for an entry made on time in an
// earlier register, which is possible only when the invoice was issued by then
func writeLateEntryWarning(w io.Writer, inv books.SaleInvoice, entered books.Date, hint bool) {
	deadline := books.EntryDeadline(inv.ServicePeriod.To)
	if !entered.After(deadline) {
		return
	}
	cli.FprintWarning(w, i18n.Sprintf("%s entered the register on %s, after %s, the deadline for %s (§ 6)",
		inv.Number, entered, deadline, inv.ServicePeriod.To.Month()))
	if hint && !inv.IssueDate.After(deadline) {
		i18n.Fprintf(w, "  if you entered it on time in an earlier register, record that date: aga books set-entered %s YYYY-MM-DD\n", inv.Number)
	}
}

// errAlreadyImported means the very same document is in the books already
var errAlreadyImported = i18n.NewError("already imported")

// checkAgainstBooks applies the import rules in order: an explicit
// replacement, then a re-import of the same document, then a duplicate number
func (o *booksImportOptions) checkAgainstBooks(state *booksState, inv books.SaleInvoice) error {
	settings := state.inputs.Settings
	if settings == nil {
		return i18n.Errorf("books have no settings (inputs/settings.json)")
	}
	if !sameNIP(inv.Seller.NIP, settings.TaxpayerNIP) {
		return i18n.Errorf("invoice seller NIP %s is not your NIP %s", inv.Seller.NIP, settings.TaxpayerNIP)
	}

	var numbers []string
	for _, existing := range state.inputs.Sales {
		if existing.Invoice.Number != o.replace {
			numbers = append(numbers, existing.Invoice.Number)
		}
	}

	if o.replace != "" {
		if _, ok := state.findSale(o.replace); !ok {
			return i18n.Errorf("--replace %s: no such invoice in the books", o.replace)
		}
		if _, ok := state.findSale(inv.Number); ok && inv.Number != o.replace {
			return i18n.Errorf("invoice %s is already imported", inv.Number)
		}
	} else {
		for _, existing := range state.inputs.Sales {
			if existing.Invoice.Source.SHA256 == inv.Source.SHA256 {
				return i18n.Errorf("%w: this document is invoice %s in the books", errAlreadyImported, existing.Invoice.Number)
			}
		}
		if _, ok := state.findSale(inv.Number); ok {
			return i18n.Errorf("invoice %s is already imported; to fix it use --replace %s --reason ...", inv.Number, inv.Number)
		}
	}
	return books.CheckStemCollision(inv.Number, numbers)
}

// write stores the invoice exactly as the parser produced it, with aga's
// import record next to it
func (o *booksImportOptions) write(r *repo.Repo, state *booksState, inv books.SaleInvoice, rates books.SaleRates, data []byte, source string, issued *issuedInvoice) error {
	if o.replace != "" {
		old, _ := state.findSale(o.replace)
		stem := strings.TrimSuffix(old.Path, ".json")
		for _, rel := range []string{old.Path, stem + ".meta.json"} {
			if err := r.RemoveFile(rel); err != nil {
				return err
			}
		}
		if r.Exists(stem + ".rates.json") {
			if err := r.RemoveFile(stem + ".rates.json"); err != nil {
				return err
			}
		}
		// a KSeF number belongs to the invoice number it was issued for
		if o.replace != inv.Number && r.Exists(books.KSeFPath(o.replace)) {
			if err := r.RemoveFile(books.KSeFPath(o.replace)); err != nil {
				return err
			}
		}
	}

	if o.entered != nil {
		if err := books.CheckEnteredOn(inv, booksToday(), *o.entered); err != nil {
			return err
		}
	}
	year := inv.ServicePeriod.To.Time().Year()
	if !bytes.HasSuffix(data, []byte("\n")) {
		data = append(data, '\n')
	}
	if err := r.WriteFile(books.SalePath(year, inv.Number), data); err != nil {
		return err
	}

	meta := books.ImportMeta{
		Schema:     books.SchemaImportMeta,
		Invoice:    inv.Number,
		ImportedOn: booksToday(),
		EnteredOn:  o.entered,
		SourceFile: importSourceName(source, inv),
		Replaces:   o.replace,
		Reason:     o.reason,
	}
	if err := writeDocument(r, books.SaleMetaPath(year, inv.Number), meta, meta.Validate()); err != nil {
		return err
	}
	if err := writeDocument(r, books.SaleRatesPath(year, inv.Number), rates, rates.Validate()); err != nil {
		return err
	}
	if b := o.buyerStatus; b != nil && !r.Exists(books.BuyerStatusPath(year, inv.Number)) {
		if err := writeDocument(r, books.BuyerStatusPath(year, inv.Number), *b, b.Validate()); err != nil {
			return err
		}
	}
	if issued != nil {
		if err := r.EnsureAttribute(repo.DocumentsAttribute); err != nil {
			return err
		}
		docs := map[string][]byte{".xml": issued.xml, ".ksef.json": issued.record}
		if issued.upo != nil {
			docs[".upo.xml"] = issued.upo
		}
		for ext, content := range docs {
			if err := r.WriteFile(books.DocumentPath(year, inv.Number, ext), content); err != nil {
				return err
			}
		}
	}

	if o.ksefNumber != "" {
		k := books.KSeFNumber{Schema: books.SchemaKSeFNumber, Invoice: inv.Number, KSeFNumber: o.ksefNumber, RecordedOn: booksToday()}
		return writeDocument(r, books.KSeFPath(inv.Number), k, k.Validate())
	}
	return nil
}

// readIssued reads an FA(3) invoice aga issued, and the record of sending
// it to KSeF next to it: the invoice must be accepted, for these XML bytes and
// this seller, in production unless the books are trial books
func (o *booksImportOptions) readIssued(source string, xml []byte, trial bool) (books.SaleInvoice, *issuedInvoice, error) {
	inv, err := fa3.Parse(xml, "")
	if err != nil {
		return inv, nil, err
	}
	inv.Source.File = books.FileStem(inv.Number) + ".xml"

	recordPath := ksef.SubmissionPath(source)
	sub, err := ksef.LoadSubmission(recordPath)
	if err != nil {
		return inv, nil, err
	}
	if sub == nil && inv.PolishBuyer() {
		return inv, nil, i18n.Errorf("invoice %s has no KSeF record (%s); issue it with aga invoice issue %s", inv.Number, recordPath, inv.Number)
	}
	if sub == nil {
		return inv, nil, i18n.Errorf("invoice %s has no KSeF record (%s); send it first with aga ksef send", inv.Number, recordPath)
	}
	if err := sub.Check(xml, inv.Seller.NIP); err != nil {
		return inv, nil, err
	}
	if sub.Status != ksef.StatusAccepted && inv.PolishBuyer() {
		return inv, nil, i18n.Errorf("invoice %s is %s in KSeF, not accepted; finish it with aga invoice issue %s --resend", inv.Number, sub.Status, inv.Number)
	}
	if sub.Status != ksef.StatusAccepted {
		return inv, nil, i18n.Errorf("invoice %s is %s in KSeF, not accepted; finish it with aga ksef send", inv.Number, sub.Status)
	}
	if sub.Environment != ksef.EnvProd && !trial {
		return inv, nil, notTrialBooksError(i18n.Sprintf("invoice %s was sent to the KSeF %s environment", inv.Number, sub.Environment), string(sub.Environment))
	}
	if o.ksefNumber != "" && o.ksefNumber != sub.KSeFNumber {
		return inv, nil, i18n.Errorf("--ksef-number %s differs from the KSeF number %s in %s", o.ksefNumber, sub.KSeFNumber, recordPath)
	}
	o.ksefNumber = sub.KSeFNumber

	issued := &issuedInvoice{xml: xml, sub: sub}
	if issued.record, err = os.ReadFile(recordPath); err != nil {
		return inv, nil, i18n.Errorf("read %s: %w", recordPath, err)
	}
	if sub.UPOFile != "" {
		upoPath := filepath.Join(filepath.Dir(source), sub.UPOFile)
		if issued.upo, err = os.ReadFile(upoPath); err != nil {
			return inv, nil, i18n.Errorf("read %s: %w", upoPath, err)
		}
	}
	return inv, issued, nil
}

func readImportSource(source string, stdin io.Reader) ([]byte, error) {
	if source == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, i18n.Errorf("read invoice from stdin: %w", err)
		}
		if data, err = jsonText(data); err != nil {
			return nil, i18n.Errorf("read invoice from stdin: %w", err)
		}
		return data, nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, i18n.Errorf("read invoice: %w", err)
	}
	if data, err = jsonText(data); err != nil {
		return nil, i18n.Errorf("read %s: %w", source, err)
	}
	return data, nil
}

// jsonText drops a UTF-8 byte order mark from a JSON document and refuses
// UTF-16; an FA(3) XML keeps its exact bytes, which its KSeF record hashes
func jsonText(data []byte) ([]byte, error) {
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		return data, nil
	}
	return textfile.UTF8(data)
}

func importSourceName(source string, inv books.SaleInvoice) string {
	if source == "-" {
		return inv.Source.File
	}
	return filepath.Base(source)
}

func sameNIP(a, b string) bool {
	norm := func(s string) string {
		return strings.TrimPrefix(strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(s)), "PL")
	}
	return norm(a) == norm(b)
}

func printInvoiceToImport(out io.Writer, p cli.Painter, inv books.SaleInvoice, rates books.SaleRates, old []books.ItemRate) {
	fprintLabeled(out, p, i18n.Sprintf("Invoice:   %s, issued %s\n", inv.Number, inv.IssueDate))
	fprintLabeled(out, p, i18n.Sprintf("Service:   %s .. %s\n", inv.ServicePeriod.From, inv.ServicePeriod.To))
	fprintLabeled(out, p, i18n.Sprintf("Buyer:     %s (%s)\n", inv.Buyer.Name, buyerIDText(inv.Buyer)))
	for i, item := range inv.Items {
		r := rates.Items[i]
		line := fmt.Sprintf("  %d. %s: %s × %s %s", i+1, item.Name, item.Quantity.String(), item.NetPrice.StringFixed(2), inv.Currency)
		was := ""
		for _, o := range old {
			if o.Name == item.Name && !o.Rate.Equal(r.Rate.Decimal) {
				was = i18n.Sprintf(", was %s%%", o.Rate.Shift(2).String())
				break
			}
		}
		i18n.Fprintf(out, "%s, ryczałt %s%% (%s%s)\n", line, r.Rate.Shift(2).String(), books.RateSourceName(r.Source), was)
	}
	fprintLabeled(out, p, i18n.Sprintf("Net total: %s (%s)\n", totalText(inv), books.VATTreatmentName(inv.VATTreatment)))
}

// confirm asks a yes/no question on the streams; anything but y/yes is no
func confirm(s ioStreams, question string) bool {
	return confirmWith(s, cli.PainterFor(s.out), question)
}

// confirmWith is confirm with the question painted by p
func confirmWith(s ioStreams, p cli.Painter, question string) bool {
	answer, ok := s.prompts().line(p.Strong(question))
	if !ok {
		return false
	}
	switch strings.ToLower(answer) {
	case "y", "yes", "t", "tak": // yes in every output language
		return true
	}
	return false
}

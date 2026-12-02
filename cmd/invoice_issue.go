package cmd

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/xsd"

	"github.com/spf13/cobra"
)

// bookIssuedSale books an accepted invoice after its send; tests replace it
var bookIssuedSale = bookSale

// invoiceIssueOptions holds the flags of invoice issue
type invoiceIssueOptions struct {
	wait   time.Duration
	yes    bool
	resend bool
	noBook bool
}

func newInvoiceIssueCmd() *cobra.Command {
	o := &invoiceIssueOptions{}
	cmd := &cobra.Command{
		Use:   "issue <number>",
		Short: "Send a draft to KSeF and book it",
		Long: `Issue a draft: check that KSeF and the books will take it, show it and ask, write
its FA(3) XML (documents/sales/<year>/<number>.xml), send it to KSeF, wait for
its KSeF number, fetch the UPO and book it as books import does, in one commit.

Every check runs before KSeF sees the invoice: the books' KSeF credentials are
stored, the number is free, the rates resolve and the service month is open.
The invoice goes to the books' KSeF environment: production, or test or demo
for trial books (aga ksef config --env).

An invoice to a Polish business is checked to say "metoda kasowa" exactly when
the books' settings of the month its services end are the cash method. Before
the send aga asks the MF white list (wykaz podatników VAT) about its buyer, for
the day the services end (for today when they end later), and whether its
account is on your entry; the answers are shown, stored with the invoice's
record and warned of when the buyer is not an active VAT payer or the account
is not listed. A lookup the register does not answer is stored as not checked
and never stops the send. An invoice to a Polish business in another currency
than PLN is refused when sending it today would give its VAT another rate than
the draft's (KSeF takes it as issued on the day it is sent): make it again with
the --issue-date of today.

The send is recorded beside the XML before every step that changes KSeF's
state, so running the command again never sends twice: it continues where it
stopped. An invoice still pending, or whose outcome aga cannot tell
(unresolved), is committed as it is; run the command again later, or with
--resend for an unresolved one. An invoice KSeF rejected is fixed with
invoice new --replace, a correction with invoice correct --replace. A
correction to zero made with a new invoice (invoice correct --period) sends
the new invoice once the correction is in KSeF and the books. --no-book stops
after the send; invoice book books it.

When KSeF has the invoice though the books have no record of its send (the
issue commit reverted with git, the documents lost), it is taken over instead
of sent again: KSeF's XML and a rebuilt record of the send, then the booking.
An invoice of that number that aga wrote otherwise, or another program wrote,
is not sent; the error says how to go on.`,
		Example: `  aga invoice issue FV/2026/10/001
  aga invoice issue FV/2026/10/001 --yes --wait 5m
  aga invoice issue FV/2026/10/001 --resend`,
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
	invoiceCmd.AddCommand(newInvoiceIssueCmd())
}

func (o *invoiceIssueOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().DurationVar(&o.wait, "wait", 2*time.Minute, "How long to wait for KSeF to check the invoice")
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "Issue without asking for confirmation")
	cmd.Flags().BoolVar(&o.resend, "resend", false, "Send again an invoice whose outcome is unresolved")
	cmd.Flags().BoolVar(&o.noBook, "no-book", false, "Send without booking; book later with invoice book")
}

func (o *invoiceIssueOptions) parse() error {
	if o.wait <= 0 {
		return i18n.NewError("--wait must be positive")
	}
	return nil
}

func (o *invoiceIssueOptions) run(ctx context.Context, r *repo.Repo, number string, s ioStreams) error {
	if err := refuseReadOnly(r); err != nil {
		return err
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	rec, ok := recs.Sale(number)
	if !ok {
		return i18n.Errorf("there is no draft %s; see invoice list", number)
	}
	creds, err := booksKSeF(r)
	if err != nil {
		return err
	}
	env, err := ksef.ParseEnvironment(creds.Environment)
	if err != nil {
		return err
	}
	own := issueDocuments(rec)
	if _, err := r.RequireCleanExcept(ctx, own); err != nil {
		return err
	}
	auth, err := ksefAuthenticator(s.errOut, creds, time.Now(), ksefReadOnly(r))
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	journal, err := saleJournal(r, rec)
	if err != nil {
		return err
	}
	if kor, ok := followedCorrection(recs, number); ok && journal == nil {
		if err := requireBookedCorrection(r, kor, state, number); err != nil {
			return err
		}
	}
	st := invoices.SaleStatus(rec, journal, invoiceBooks{state.ledger}, booksToday())
	switch st.State {
	case invoices.StatePaid, invoices.StateOutstanding, invoices.StateOverdue, invoices.StateBooked:
		cli.FprintInfo(s.errOut, i18n.Sprintf("Invoice %s is in KSeF and in the books already", number))
		return o.issueNext(ctx, r, rec, s)
	case invoices.StateRejected:
		// a duplicate may be this very invoice, sent before: KSeF is asked below
		if journal.StatusCode != ksef.CodeDuplicate {
			return issueRejectedError(rec, st.Detail)
		}
	}

	api := newKSeFAPI(env, auth)
	if journal == nil || journal.Status == ksef.StatusRejected {
		switch {
		case o.resend && journal == nil:
			return i18n.NewError("invoice %s was not sent yet; send it without --resend", number)
		case o.resend:
			return i18n.NewError("invoice %s is %s in KSeF; only an unresolved send can be sent again", number, journal.Status)
		}
		// an invalid draft never reaches KSeF, not even as a question
		if _, err := fa3.Build(rec.Draft, faNow(), fa3.SystemInfoPrefix+" "+version); err != nil {
			return err
		}
		if err := checkDraftCash(state, rec); err != nil {
			return err
		}
		if err := checkDraftVATStatus(state, rec); err != nil {
			return err
		}
		cash := rec.Draft.CashAccounting != nil && *rec.Draft.CashAccounting
		if err := checkSendDay(rec.Draft, booksToday(), cash, vatRateSource(ctx, booksToday())); err != nil {
			return err
		}
		// the books may have lost the record of a send KSeF accepted: then
		// KSeF's invoice is taken over, and nothing is sent again
		c, err := lookUpInKSeF(ctx, api, rec, creds.NIP)
		if err != nil {
			return err
		}
		switch c.kind {
		case counterpartSame:
			return o.takeOverIssued(ctx, r, s, api, state, rec, env, creds.NIP, c, own, journal)
		case counterpartDiffers:
			return differsError(rec, c)
		case counterpartElsewhere:
			return elsewhereError(rec, c)
		}
		if journal != nil {
			return issueRejectedError(rec, st.Detail)
		}
	}

	xmlRel := books.DocumentPath(rec.Year(), number, ".xml")
	xmlPath := filepath.Join(r.Dir(), xmlRel)
	var xml []byte
	sub := journal
	var restore func() error
	if sub == nil {
		var checks *invoices.SaleWhiteList
		if xml, checks, err = o.prepare(ctx, s, state, recs, rec, env); err != nil {
			return err
		}
		if checks != nil {
			// the lookups go with the send: kept when it reaches KSeF,
			// undone when it does not
			if restore, err = storeChecks(r, &rec, checks); err != nil {
				return err
			}
		}
		// no journal: this XML was never sent, so it may be written again
		if err := r.WriteFile(xmlRel, xml); err != nil {
			return err
		}
		sub = ksef.NewSubmission(env, creds.NIP, number, xml)
	} else {
		if xml, err = r.ReadFile(xmlRel); err != nil {
			return i18n.Errorf("read %s: %w", xmlRel, err)
		}
		if err := sub.Check(xml, rec.Draft.Seller.NIP); err != nil {
			return err
		}
		if err := sub.CheckConfigured(creds.NIP, env); err != nil {
			return err
		}
		if o.resend && sub.Status != ksef.StatusUnresolved {
			return i18n.NewError("invoice %s is %s in KSeF; only an unresolved send can be sent again", number, sub.Status)
		}
		if o.resend {
			inv := rec.Draft.SaleInvoice()
			if !(&ksefSendOptions{yes: o.yes}).confirmSend(s, number, inv.Buyer.Name, buyerIDText(inv.Buyer), totalText(inv), env) {
				return errCancelled
			}
		} else {
			cli.FprintInfo(s.errOut, i18n.Sprintf("Continuing the send of invoice %s (%s)", number, sub.Status))
		}
	}

	fj := ksef.FileJournal{XMLPath: xmlPath}
	var sendErr error
	switch {
	case sub.Finished():
		// sent and finished; only the booking is left
	case o.resend:
		sendErr = api.Resend(ctx, xml, sub, fj, o.wait)
	default:
		sendErr = api.Send(ctx, xml, sub, fj, o.wait)
	}
	var dup *ksef.DuplicateError
	if errors.As(sendErr, &dup) {
		sendErr = o.afterDuplicate(ctx, r, api, rec, creds.NIP, sub, fj, dup)
	}
	err = o.finish(ctx, r, s, rec, sub, own, sendErr)
	if restore != nil {
		if saved, jerr := saleJournal(r, rec); jerr == nil && saved == nil {
			// nothing reached KSeF: the record is as it was
			if rerr := restore(); rerr != nil {
				return rerr
			}
		}
	}
	return err
}

// issueDocuments accepts the paths invoice issue of rec writes: its send's
// documents and, for a domestic invoice, its record, which keeps the white
// list's answers
func issueDocuments(rec invoices.SaleRecord) func(string) bool {
	own := ownDocuments(rec)
	if !rec.Draft.PolishBuyer() || rec.IsCorrection() {
		return own
	}
	path := rec.Path()
	return func(p string) bool { return own(p) || filepath.ToSlash(p) == path }
}

// storeChecks writes the white list's answers into rec's record and returns
// how to put the record back as it was
func storeChecks(r *repo.Repo, rec *invoices.SaleRecord, checks *invoices.SaleWhiteList) (func() error, error) {
	before, err := r.ReadFile(rec.Path())
	if err != nil {
		return nil, err
	}
	rec.WhiteList = checks
	if probs := rec.Validate(); len(probs) > 0 {
		return nil, problemsError(probs)
	}
	if err := writeRecord(r, rec.Path(), *rec); err != nil {
		return nil, err
	}
	return func() error { return r.WriteFile(rec.Path(), before) }, nil
}

// checkDraftVATStatus refuses a draft to a Polish buyer that the books would
// refuse once booked: an exempt one that passes the art. 113 limit, or a
// treatment the VAT status of the day its services end does not allow. The
// books check it again on every replay; this is the early warning
func checkDraftVATStatus(state *booksState, rec invoices.SaleRecord) error {
	d := rec.Draft
	if !d.PolishBuyer() || d.IsCorrection() {
		return nil
	}
	after := replayWithDraft(state, d)
	before := map[string]bool{}
	for _, p := range state.ledger.Problems {
		before[p.String()] = true
	}
	var refused []string
	for _, p := range after.Problems {
		if (p.Kind == books.KindVATLimitExceeded || p.Kind == books.KindVATStatusMismatch) && !before[p.String()] {
			refused = append(refused, books.ProblemText(p))
		}
	}
	if len(refused) > 0 {
		return i18n.Errorf("invoice %s is not sent:\n  %s", d.Number, strings.Join(refused, "\n  "))
	}
	return nil
}

// replayWithDraft replays the books with draft d booked as a sale
func replayWithDraft(state *booksState, d fa3.Draft) *books.Ledger {
	return replayWithSale(state, d.SaleInvoice())
}

// replayWithSale replays the books with inv booked as a sale
func replayWithSale(state *booksState, inv books.SaleInvoice) *books.Ledger {
	in := state.inputs
	in.Sales = append(append([]books.StoredSale(nil), in.Sales...), books.StoredSale{Invoice: inv,
		Meta: books.ImportMeta{Schema: books.SchemaImportMeta, Invoice: inv.Number, ImportedOn: booksToday(), SourceFile: "draft"}})
	return books.Replay(in, nil, books.ClosedFrom(state.latest))
}

// exemptLimitLine is the preview's line of an exempt draft: what the art.
// 113 limit leaves in its year once it is booked
func exemptLimitLine(state *booksState, d fa3.Draft) (string, bool) {
	if d.IsCorrection() {
		return "", false
	}
	return saleLimitLine(state, d.SaleInvoice())
}

// saleLimitLine is the preview's line of an exempt sale: what the art. 113
// limit leaves in its year once it is booked
func saleLimitLine(state *booksState, inv books.SaleInvoice) (string, bool) {
	if !inv.Exempt() {
		return "", false
	}
	l := replayWithSale(state, inv)
	y := inv.ServicePeriod.To.Time().Year()
	left := l.YearLimit(y).Sub(l.LimitCount(y))
	return i18n.Sprintf("Limit:     %s PLN left in %d once it is booked (art. 113; aga books vat-limit)\n", left.StringFixed(2), y), true
}

// checkDraftCash refuses a domestic draft whose "metoda kasowa" no longer
// follows the books' settings of the month its services end, as after an
// edit of the settings since the draft was made
func checkDraftCash(state *booksState, rec invoices.SaleRecord) error {
	d := rec.Draft
	if !d.PolishVAT() || d.IsCorrection() {
		return nil
	}
	month := d.ServicePeriod.To.Month()
	marked := d.CashAccounting != nil && *d.CashAccounting
	switch want := state.ledger.VATCash(month); {
	case want && !marked:
		return i18n.Errorf("the books' settings put %s under the cash method, and draft %s does not say metoda kasowa; make it again with aga invoice new --replace %s", month, d.Number, d.Number)
	case !want && marked:
		return i18n.Errorf("the books' settings of %s are not the cash method, and draft %s says metoda kasowa; make it again with aga invoice new --replace %s", month, d.Number, d.Number)
	}
	return nil
}

// issueRejectedError says how to go on with an invoice KSeF rejected
func issueRejectedError(rec invoices.SaleRecord, detail string) error {
	number := rec.Number()
	if rec.IsCorrection() {
		return i18n.Errorf("KSeF rejected correction %s (%s); make it again with aga invoice correct %s --replace %s", number, detail, rec.Draft.Correction.Corrects.Number, number)
	}
	return i18n.Errorf("KSeF rejected invoice %s (%s); fix the draft with aga invoice new --replace %s", number, detail, number)
}

// takeOverIssued takes over c, rec's invoice that KSeF has though the books
// lost the record of its send: it shows the invoice and asks, then writes
// KSeF's XML and a rebuilt record of the send and books it as a send is
// booked. journal is a send KSeF refused as a duplicate of it, nil when
// there is none; its attempt is kept. A booking the books refuse now, such
// as one into a closed month, leaves the invoice taken over and not booked
func (o *invoiceIssueOptions) takeOverIssued(ctx context.Context, r *repo.Repo, s ioStreams, api *ksef.API, state *booksState,
	rec invoices.SaleRecord, env ksef.Environment, nip string, c ksefCounterpart, own func(string) bool, journal *ksef.Submission) error {
	number := rec.Number()
	p := cli.PainterFor(s.out)
	cli.FprintInfo(s.out, paintProse(p, i18n.Sprintf("Invoice %s is in KSeF already (KSeF %s, accepted %s): aga sent it before, and the books lost the record of that send. aga takes it over from KSeF; nothing is sent.",
		number, c.meta.KSeFNumber, c.meta.AcquisitionDate.Format(time.DateOnly))))
	bookErr := o.previewTakeOver(s, state, rec, c)
	question := i18n.T("Take it over and book it? [y/N] ")
	if bookErr != nil {
		cli.FprintWarning(s.out, i18n.Sprintf("the books do not take it now: %v", i18n.Localize(bookErr)))
	}
	if o.noBook || bookErr != nil {
		question = i18n.T("Take it over? [y/N] ")
	}
	if !o.yes && !confirm(s, question) {
		return errCancelled
	}

	sub := ksef.TakenOver(env, nip, number, c.xml, c.meta.KSeFNumber, c.meta.AcquisitionDate, time.Now())
	if journal != nil {
		// keep the refused send's attempt and close its session
		api.TakeOverDuplicate(ctx, journal, &ksef.DuplicateError{InvoiceNumber: number, KSeFNumber: c.meta.KSeFNumber, Original: c.meta}, c.xml, time.Now())
		sub = journal
	}
	if err := takeOver(r, rec.Year(), number, c.xml, sub); err != nil {
		return err
	}
	return o.finish(ctx, r, s, rec, sub, own, nil)
}

// previewTakeOver shows KSeF's invoice as prepare shows a draft, and returns
// why the books would not take it now; nil when they would
func (o *invoiceIssueOptions) previewTakeOver(s ioStreams, state *booksState, rec invoices.SaleRecord, c ksefCounterpart) error {
	if rec.IsCorrection() {
		printCorrectionDraft(s.out, rec)
		return checkCorrectionBooking(state, rec)
	}
	p := cli.PainterFor(s.out)
	inv, err := fa3.Parse(c.xml, books.FileStem(rec.Number())+".xml")
	if err != nil {
		printDraftFields(s.out, rec)
		return err
	}
	rates, err := checkSaleBooking(state, rec, inv)
	if err != nil {
		printDraftFields(s.out, rec)
		return err
	}
	printInvoiceToImport(s.out, p, inv, rates, nil)
	fprintLabeled(s.out, p, i18n.Sprintf("Due date:  %s\n", rec.Draft.Payment.DueDate))
	return nil
}

// afterDuplicate tells whether the original of a send KSeF refused as a
// duplicate is rec's invoice, and takes it over then: KSeF's bytes replace
// the XML sent, the record of the send becomes the original's, and the UPO
// comes from its session. Otherwise the refused send stays rejected and the
// error says what to do; an error asking KSeF leaves it to a later run
func (o *invoiceIssueOptions) afterDuplicate(ctx context.Context, r *repo.Repo, api *ksef.API, rec invoices.SaleRecord, nip string,
	sub *ksef.Submission, fj ksef.FileJournal, dup *ksef.DuplicateError) error {
	c, err := classifyOriginal(ctx, api, rec, dup.Original, nip)
	if err != nil {
		return err
	}
	switch c.kind {
	case counterpartSame:
		api.TakeOverDuplicate(ctx, sub, dup, c.xml, time.Now())
		if err := takeOver(r, rec.Year(), rec.Number(), c.xml, sub); err != nil {
			return err
		}
		return api.Send(ctx, c.xml, sub, fj, o.wait)
	case counterpartDiffers:
		return differsError(rec, c)
	}
	return elsewhereError(rec, c)
}

// prepare builds and checks the invoice before KSeF sees it, shows it and
// asks; it returns the XML to send
func (o *invoiceIssueOptions) prepare(ctx context.Context, s ioStreams, state *booksState, recs invoices.Records, rec invoices.SaleRecord, env ksef.Environment) ([]byte, *invoices.SaleWhiteList, error) {
	xml, err := fa3.Build(rec.Draft, faNow(), fa3.SystemInfoPrefix+" "+version)
	if err != nil {
		return nil, nil, err
	}
	var v *xsd.ValidationError
	if err := fa3.Validate(ctx, xml); errors.As(err, &v) && v.Failure == xsd.XmllintMissing {
		cli.FprintWarning(s.errOut, i18n.T("xmllint is not installed: the XML is not checked against the FA(3) schema before the send"))
	} else if err != nil {
		return nil, nil, err
	}
	if rec.IsCorrection() {
		xml, err := o.prepareCorrection(s, state, recs, rec, env, xml)
		return xml, nil, err
	}
	inv, err := fa3.Parse(xml, books.FileStem(rec.Number())+".xml")
	if err != nil {
		return nil, nil, err
	}
	rates, err := checkSaleBooking(state, rec, inv)
	if err != nil {
		return nil, nil, err
	}
	warnEarlyInvoice(s.errOut, rec.Draft)
	var checks *invoices.SaleWhiteList
	if inv.PolishBuyer() {
		checks = whiteListAtIssue(ctx, s.errOut, rec.Draft, booksToday())
	}

	p := cli.PainterFor(s.out)
	printInvoiceToImport(s.out, p, inv, rates, nil)
	if line, ok := exemptLimitLine(state, rec.Draft); ok {
		fprintLabeled(s.out, p, line)
	}
	fprintLabeled(s.out, p, i18n.Sprintf("Due date:  %s\n", rec.Draft.Payment.DueDate))
	if inv.PolishBuyer() {
		printDomesticIssue(s.out, p, inv, checks)
	}
	fprintLabeled(s.out, p, i18n.Sprintf("KSeF:      %s environment\n", env))
	if env == ksef.EnvProd {
		cli.FprintWarning(s.out, i18n.T("This issues a legal invoice in KSeF production; it cannot be withdrawn, only corrected"))
	}
	if !o.yes && !confirm(s, i18n.T("Send it to KSeF and book it? [y/N] ")) {
		return nil, nil, errCancelled
	}
	return xml, checks, nil
}

// printDomesticIssue shows what a domestic invoice's preview adds: its
// annotations, as printed, and what the white list said
func printDomesticIssue(w io.Writer, p cli.Painter, inv books.SaleInvoice, checks *invoices.SaleWhiteList) {
	var notes []string
	if inv.SplitPayment {
		notes = append(notes, "mechanizm podzielonej płatności")
	}
	if inv.CashMethod {
		notes = append(notes, "metoda kasowa")
	}
	if len(notes) > 0 {
		fprintLabeled(w, p, i18n.Sprintf("Notes:     %s\n", strings.Join(notes, ", ")))
	}
	if checks == nil {
		return
	}
	fprintLabeled(w, p, i18n.Sprintf("Buyer VAT: %s\n", buyerCheckText(checks.Buyer, inv.ServicePeriod.To)))
	if checks.Account != nil {
		fprintLabeled(w, p, i18n.Sprintf("Account:   %s\n", accountCheckText(*checks.Account)))
	}
	if checks.VATAccount != nil {
		fprintLabeled(w, p, i18n.Sprintf("VAT in PLN: %s\n", accountCheckText(*checks.VATAccount)))
	}
}

// finish commits what the send left: the booking of an accepted invoice, or
// its documents as they are, so the books are clean whatever KSeF said
func (o *invoiceIssueOptions) finish(ctx context.Context, r *repo.Repo, s ioStreams, rec invoices.SaleRecord,
	sub *ksef.Submission, own func(string) bool, sendErr error) error {
	number := rec.Number()
	saved, err := saleJournal(r, rec)
	if err != nil {
		return err
	}
	if saved == nil {
		// nothing reached KSeF: the XML goes, the draft stays
		xmlRel := books.DocumentPath(rec.Year(), number, ".xml")
		if r.Exists(xmlRel) {
			if err := r.RemoveFile(xmlRel); err != nil {
				return err
			}
		}
		return sendErr
	}

	if sub.Status == ksef.StatusAccepted && sendErr == nil && !o.noBook {
		cli.FprintSuccess(s.errOut, i18n.Sprintf("Invoice %s is in KSeF", number))
		if err := bookIssuedSale(ctx, r, s, rec, issueSubject(number, sub, false), own); err != nil {
			if cerr := commitDocuments(ctx, r, s, issueSubject(number, sub, true), "", own); cerr != nil {
				return cerr
			}
			return i18n.Errorf("invoice %s is in KSeF (%s), but booking it failed: %v; when that is fixed, book it with aga invoice book %s", number, sub.KSeFNumber, i18n.Localize(err), number)
		}
		printIssued(s, rec, sub)
		return o.issueNext(ctx, r, rec, s)
	}

	subject := commitf("issue %s: %s in KSeF", number, sub.Status)
	if sub.Status == ksef.StatusAccepted {
		subject = issueSubject(number, sub, true)
	}
	if err := commitDocuments(ctx, r, s, subject, "", own); err != nil {
		return err
	}
	switch {
	case sub.Status == ksef.StatusRejected && sub.StatusCode == ksef.CodeDuplicate:
		// KSeF has another invoice of this number: sendErr says what to do
		return sendErr
	case sub.Status == ksef.StatusRejected && rec.IsCorrection():
		return i18n.Errorf("%w; make it again with aga invoice correct %s --replace %s", sendErr, rec.Draft.Correction.Corrects.Number, number)
	case sub.Status == ksef.StatusRejected:
		return i18n.Errorf("%w; fix the draft with aga invoice new --replace %s", sendErr, number)
	case sendErr != nil && sub.Status == ksef.StatusAccepted:
		// accepted, but the session or the UPO is not finished
		return i18n.Errorf("%w; run aga invoice issue %s again to finish", sendErr, number)
	case sendErr != nil:
		return sendErr
	case o.noBook:
		cli.FprintSuccess(s.errOut, i18n.Sprintf("Invoice %s is in KSeF", number))
		printIssued(s, rec, sub)
		fprintProse(s.out, i18n.Sprintf("Book it with: aga invoice book %s\n", number))
	}
	return nil
}

// issueSubject is the subject of the commit of rec's send, booked or not,
// and says when aga took the invoice over from KSeF
func issueSubject(number string, sub *ksef.Submission, notBooked bool) string {
	switch {
	case sub.TakenOverAt != nil && notBooked:
		return commitf("issue %s (KSeF %s), taken over from KSeF, not booked", number, sub.KSeFNumber)
	case sub.TakenOverAt != nil:
		return commitf("issue %s (KSeF %s), taken over from KSeF", number, sub.KSeFNumber)
	case notBooked:
		return commitf("issue %s (KSeF %s), not booked", number, sub.KSeFNumber)
	}
	return commitf("issue %s (KSeF %s)", number, sub.KSeFNumber)
}

// commitDocuments commits the uncommitted documents of a send without
// booking anything; .gitattributes keeps their bytes as they are
func commitDocuments(ctx context.Context, r *repo.Repo, s ioStreams, subject, reason string, own func(string) bool) error {
	return recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: subject, reason: reason,
		allowDirty: own, write: func() error { return r.EnsureAttribute(repo.DocumentsAttribute) }})
}

// printIssued shows the KSeF number and the documents of an issued invoice
func printIssued(s ioStreams, rec invoices.SaleRecord, sub *ksef.Submission) {
	var f cli.Fields
	f.Add(i18n.T("KSeF number"), sub.KSeFNumber)
	if sub.AcceptedAt != nil {
		f.Add(i18n.T("Accepted"), sub.AcceptedAt.Format(time.RFC3339))
	}
	f.Add("XML", books.DocumentPath(rec.Year(), rec.Number(), ".xml"))
	if sub.UPOFile != "" {
		f.Add("UPO", books.DocumentPath(rec.Year(), rec.Number(), ".upo.xml"))
	}
	f.Fprint(s.out, "")
}

// prepareCorrection checks a correction before KSeF sees it: its XML reads
// back as its draft, the books will take it, and the new invoice following a
// correction to zero will be taken too; it shows both and asks
func (o *invoiceIssueOptions) prepareCorrection(s ioStreams, state *booksState, recs invoices.Records, rec invoices.SaleRecord, env ksef.Environment, xml []byte) ([]byte, error) {
	p, err := fa3.ParseCorrection(xml, books.FileStem(rec.Number())+".xml")
	if err != nil {
		return nil, err
	}
	if err := rec.Draft.MatchesCorrection(p); err != nil {
		return nil, err
	}
	if err := checkCorrectionBooking(state, rec); err != nil {
		return nil, err
	}
	var next *invoices.SaleRecord
	if rec.FollowedBy != "" {
		n, ok := recs.Sale(rec.FollowedBy)
		if !ok {
			return nil, i18n.Errorf("correction %s is followed by invoice %s, which has no draft; make the correction again with aga invoice correct %s --replace %s",
				rec.Number(), rec.FollowedBy, rec.Draft.Correction.Corrects.Number, rec.Number())
		}
		if _, err := checkFollowingSale(state, n); err != nil {
			return nil, err
		}
		next = &n
	}

	printCorrectionDraft(s.out, rec)
	if next != nil {
		i18n.Fprintf(s.out, "followed by a new invoice, sent after the correction:\n")
		printDraftFields(s.out, *next)
	}
	fprintLabeled(s.out, cli.PainterFor(s.out), i18n.Sprintf("KSeF:      %s environment\n", env))
	if env == ksef.EnvProd {
		cli.FprintWarning(s.out, i18n.T("This issues a legal correction invoice in KSeF production; it cannot be withdrawn, only corrected again"))
	}
	if !o.yes && !confirm(s, i18n.T("Send the correction to KSeF and book it? [y/N] ")) {
		return nil, errCancelled
	}
	return xml, nil
}

// issueNext issues the new invoice that follows rec, a correction to zero in
// the books; nothing for any other invoice
func (o *invoiceIssueOptions) issueNext(ctx context.Context, r *repo.Repo, rec invoices.SaleRecord, s ioStreams) error {
	if rec.FollowedBy == "" || o.noBook {
		return nil
	}
	next := *o
	next.resend = false
	i18n.Fprintf(s.out, "Next, invoice %s, which follows the correction:\n", rec.FollowedBy)
	return next.run(ctx, r, rec.FollowedBy, s)
}

// requireBookedCorrection refuses to send invoice number before the
// correction to zero it follows is in KSeF and the books
func requireBookedCorrection(r *repo.Repo, kor invoices.SaleRecord, state *booksState, number string) error {
	journal, err := saleJournal(r, kor)
	if err != nil {
		return err
	}
	if invoices.SaleStatus(kor, journal, invoiceBooks{state.ledger}, booksToday()).State != invoices.StateBooked {
		return i18n.Errorf("invoice %s follows correction %s, which is not in KSeF and the books yet; issue the correction first: aga invoice issue %s", number, kor.Number(), kor.Number())
	}
	return nil
}

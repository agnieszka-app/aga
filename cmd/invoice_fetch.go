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

	"github.com/spf13/cobra"
)

// invoiceFetchOptions holds the flags of invoice fetch
type invoiceFetchOptions struct {
	from, to string
	fromDate books.Date
	toDate   books.Date
}

func newInvoiceFetchCmd() *cobra.Command {
	o := &invoiceFetchOptions{}
	cmd := &cobra.Command{
		Use:   "fetch",
		Short: "Fetch new invoices from KSeF: purchases, and sales issued elsewhere",
		Long: `Ask KSeF for the invoices of your NIP that it accepted from the first open month
of the books to today, by the date it assigned their number: for a purchase also
the date you received it.

A new purchase is downloaded (its XML checked against the hash KSeF gives) into
documents/purchases/ with a record; book it with invoice book, or leave it out
with invoice skip. A sale KSeF has that aga did not issue (one issued in
inFakt, say) is downloaded the same way into documents/sales/; book it with
invoice book, or, when aga cannot book it from its XML, from its PDF with books
import --ksef-number; a sale the books cannot hold at all (aga says which) is
left out with invoice skip, and aga's figures of its month then miss it. A sale
to a Polish business is booked from its XML too, with its VAT per rate. A sale
recorded by an earlier fetch without its XML gets it
on the next run. Invoices the books or the records know already are skipped, so
fetch can run again any time; when KSeF asks to slow down, what came in is
committed and the next run fetches the rest.

A sale whose draft is in the books but whose record of sending is not (the
issue commit reverted with git) is taken over from KSeF: its XML and a rebuilt
record, in a commit of their own; book it with invoice book. A booked invoice
whose documents are missing gets them back the same way. A sale aga wrote with
neither its draft nor that record in the books is stored like one issued
elsewhere, until invoice book takes it over.`,
		Example: `  aga invoice fetch
  aga invoice fetch --from 2026-09-01 --to 2026-10-31`,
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
	invoiceCmd.AddCommand(newInvoiceFetchCmd())
}

func (o *invoiceFetchOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.from, "from", "", "First day, YYYY-MM-DD (default: the first day of the first open month)")
	cmd.Flags().StringVar(&o.to, "to", "", "Last day, YYYY-MM-DD (default: today)")
}

func (o *invoiceFetchOptions) parse() error {
	var err error
	if o.from != "" {
		if o.fromDate, err = books.ParseDate(o.from); err != nil {
			return i18n.Wrap(err, "--from: %v", err)
		}
	}
	if o.to != "" {
		if o.toDate, err = books.ParseDate(o.to); err != nil {
			return i18n.Wrap(err, "--to: %v", err)
		}
	}
	return nil
}

// fetched is what came in: the files to write, the invoices taken over
// from KSeF, each committed on its own, and what to tell
type fetched struct {
	files     map[string][]byte
	takeovers []fetchedTakeover
	lines     []string
	count     int
	// bookable counts the purchases fetched that aga can book
	bookable int
}

// fetchedTakeover is an invoice whose documents the books had lost, taken
// over from KSeF: its XML and the rebuilt record of its send, filed in year
type fetchedTakeover struct {
	number string
	year   int
	xml    []byte
	sub    *ksef.Submission
}

func (f *fetched) add(path string, data []byte) { f.files[path] = data }

func (o *invoiceFetchOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	creds, err := booksKSeF(r)
	if err != nil {
		return err
	}
	env, err := ksef.ParseEnvironment(creds.Environment)
	if err != nil {
		return err
	}
	if err := r.RequireClean(ctx); err != nil {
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
	from, to := o.fromDate, o.toDate
	if to.IsZero() {
		to = booksToday()
	}
	if from.IsZero() {
		from = to.Month().FirstDay()
		if open := state.ledger.Open; len(open) > 0 {
			from = open[0].FirstDay()
		}
	}

	auth, err := ksefAuthenticator(s.errOut, creds, time.Now(), ksefReadOnly(r))
	if err != nil {
		return err
	}
	api := newKSeFAPI(env, auth)
	got := &fetched{files: map[string][]byte{}}
	stopErr := o.fetchPurchases(ctx, api, env, state, recs, from, to, got, s.errOut)
	if stopErr == nil {
		stopErr = o.fetchSales(ctx, api, env, creds.NIP, r, state, recs, from, to, got, s.errOut)
	}
	// a takeover is kept by aga revert as a send is: its own commit, so the
	// rest of the fetch stays undoable
	for _, tk := range got.takeovers {
		if err := takeOver(r, tk.year, tk.number, tk.xml, tk.sub); err != nil {
			return err
		}
		if err := commitDocuments(ctx, r, s, commitf("fetch %s (KSeF %s), taken over from KSeF", tk.number, tk.sub.KSeFNumber), "", sendDocuments(tk.year, tk.number)); err != nil {
			return err
		}
	}

	if got.count == 0 {
		for _, l := range got.lines {
			cli.FprintInfo(s.out, paintProse(cli.PainterFor(s.out), l))
		}
		if stopErr != nil {
			return stopErr
		}
		if len(got.takeovers) == 0 {
			i18n.Fprintf(s.out, "Nothing new in KSeF from %s to %s.\n", from, to)
		}
		return nil
	}
	subject := commitf("fetch %d invoices", got.count)
	if got.count == 1 {
		subject = "fetch 1 invoice"
	}
	err = recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: subject,
		write: func() error {
			if err := r.EnsureAttribute(repo.DocumentsAttribute); err != nil {
				return err
			}
			for p, data := range got.files {
				if err := r.WriteFile(p, data); err != nil {
					return err
				}
			}
			return nil
		}})
	if err != nil {
		return err
	}
	if got.bookable >= 2 {
		got.lines = append(got.lines, i18n.T("book them one by one: aga invoice book"))
	}
	for _, l := range got.lines {
		cli.FprintInfo(s.out, paintProse(cli.PainterFor(s.out), l))
	}
	if ksef.TooManyRequests(stopErr) {
		return i18n.Errorf("KSeF asks to slow down (HTTP 429): the %d invoices that came in are committed; run aga invoice fetch again in a minute for the rest", got.count+len(got.takeovers))
	}
	return stopErr
}

// fetchPurchases downloads the purchases the books and the records do not
// know; it stops at the first error but a hash mismatch, which only leaves
// that invoice out
func (o *invoiceFetchOptions) fetchPurchases(ctx context.Context, api *ksef.API, env ksef.Environment, state *booksState,
	recs invoices.Records, from, to books.Date, got *fetched, warn io.Writer) error {
	found, err := api.Invoices(ctx, ksef.SubjectBuyer, from.Time(), to.Time())
	if err != nil {
		return err
	}
	b := invoiceBooks{state.ledger}
	known := map[string]bool{}
	for _, p := range recs.Purchases {
		known[p.KSeFNumber], known[p.ID()] = true, true
	}
	for _, m := range found {
		id := books.PurchaseID(m.Seller.Name, m.InvoiceNumber)
		if known[m.KSeFNumber] || known[id] || b.Purchase(id, m.KSeFNumber) {
			continue
		}
		known[m.KSeFNumber], known[id] = true, true
		issued, err := books.ParseDate(m.IssueDate)
		if err != nil {
			return i18n.Errorf("KSeF gave invoice %s the issue date %q: %w", m.KSeFNumber, m.IssueDate, err)
		}
		xml, err := api.DownloadInvoice(ctx, m.KSeFNumber, m.InvoiceHash)
		if err != nil {
			if !errors.Is(err, ksef.ErrHashMismatch) {
				return err
			}
			cli.FprintWarning(warn, i18n.Sprintf("purchase %s (%s) is not stored: %v", m.InvoiceNumber, m.KSeFNumber, i18n.Localize(err)))
			continue
		}
		rec := invoices.PurchaseRecord{Schema: invoices.SchemaPurchase, KSeFNumber: m.KSeFNumber, Environment: string(env),
			XMLSHA256: ksef.SHA256Hex(xml), Supplier: invoices.RecordParty{Name: m.Seller.Name, NIP: m.Seller.NIP},
			Number: m.InvoiceNumber, IssueDate: issued, Gross: books.NewMoney(m.GrossAmount), Currency: m.Currency}
		data, err := books.MarshalDocument(rec)
		if err != nil {
			return err
		}
		xmlPath := books.PurchaseDocumentPath(issued.Time().Year(), rec.ID())
		got.add(xmlPath, xml)
		got.add(rec.Path(), data)
		got.count++

		line := i18n.Sprintf("purchase %s from %s, %s %s: book it with aga invoice book %s", rec.Number, rec.Supplier.Name,
			rec.Gross.StringFixed(2), rec.Currency, rec.ID())
		if _, err := fa3.ReadPurchase(xml, rec.KSeFNumber, filepath.Base(xmlPath)); err != nil {
			line = i18n.Sprintf("purchase %s from %s cannot be booked by aga: %v; leave it out with aga invoice skip %s --reason …",
				rec.Number, rec.Supplier.Name, i18n.Localize(err), rec.ID())
		} else {
			got.bookable++
		}
		got.lines = append(got.lines, line)
	}
	return nil
}

// fetchSales records the sales KSeF has that the books do not, each with
// its XML: one issued elsewhere, or one aga wrote with neither its draft nor
// the record of its send in the books, held until invoice book takes it
// over. A draft's invoice whose send the books lost is taken over, as are
// the documents of a booked invoice that lacks them. Then it downloads the
// XML of the records an earlier fetch kept without it
func (o *invoiceFetchOptions) fetchSales(ctx context.Context, api *ksef.API, env ksef.Environment, nip string, r *repo.Repo, state *booksState,
	recs invoices.Records, from, to books.Date, got *fetched, warn io.Writer) error {
	found, err := api.Invoices(ctx, ksef.SubjectSeller, from.Time(), to.Time())
	if err != nil {
		return err
	}
	b := invoiceBooks{state.ledger}
	known := map[string]bool{}
	for _, k := range recs.KSeFSales {
		known[k.KSeFNumber] = true
	}
	for _, m := range found {
		if known[m.KSeFNumber] {
			continue
		}
		known[m.KSeFNumber] = true
		if doc, ok := bookedDocumentsOf(state, m.InvoiceNumber, m.KSeFNumber); ok {
			if err := o.putBackDocuments(ctx, api, env, nip, r, doc, m, got); err != nil {
				return err
			}
			continue
		}
		if rec, ok := recs.Sale(m.InvoiceNumber); ok {
			if err := o.fetchDraftSale(ctx, api, env, nip, r, rec, m, got); err != nil {
				return err
			}
			continue
		}
		if _, ok := b.Sale(m.InvoiceNumber, m.KSeFNumber); ok {
			continue
		}
		issued, err := books.ParseDate(m.IssueDate)
		if err != nil {
			return i18n.Errorf("KSeF gave invoice %s the issue date %q: %w", m.KSeFNumber, m.IssueDate, err)
		}
		accepted := m.AcquisitionDate
		rec := invoices.KSeFSaleRecord{Schema: invoices.SchemaKSeFSale, KSeFNumber: m.KSeFNumber, Environment: string(env),
			Number: m.InvoiceNumber, IssueDate: issued, Buyer: invoices.KSeFSaleBuyer{Name: m.Buyer.Name, Identifier: m.Buyer.Identifier.Value},
			Net: books.NewMoney(m.NetAmount), Currency: m.Currency, AcceptedAt: &accepted}
		xml, peek, err := downloadSale(ctx, api, rec, m.InvoiceHash, warn)
		if err != nil {
			return err
		}
		if err := o.storeSale(rec, xml, peek, got); err != nil {
			return err
		}
	}

	for _, k := range recs.KSeFSales {
		if k.HasXML() || k.Skip != nil {
			continue
		}
		if _, booked := b.Sale(k.Number, k.KSeFNumber); booked {
			continue
		}
		m, ok, err := api.FindSale(ctx, k.KSeFNumber)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if k.AcceptedAt == nil {
			accepted := m.AcquisitionDate
			k.AcceptedAt = &accepted
		}
		xml, peek, err := downloadSale(ctx, api, k, m.InvoiceHash, warn)
		if err != nil {
			return err
		}
		if xml == nil {
			continue // it stays as it is; the next fetch tries again
		}
		if err := o.storeSale(k, xml, peek, got); err != nil {
			return err
		}
	}

	// a held invoice aga wrote needs when KSeF accepted it to be taken over;
	// a record made before fetch kept that learns it now
	for _, k := range recs.KSeFSales {
		if !k.HasXML() || k.AcceptedAt != nil || k.Skip != nil {
			continue
		}
		if _, booked := b.Sale(k.Number, k.KSeFNumber); booked {
			continue
		}
		if f, err := readFetchedSale(r, k); err != nil || !f.peek.ByAga {
			continue
		}
		m, ok, err := api.FindSale(ctx, k.KSeFNumber)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		accepted := m.AcquisitionDate
		k.AcceptedAt = &accepted
		data, err := books.MarshalDocument(k)
		if err != nil {
			return err
		}
		got.add(k.Path(), data)
		got.count++
		got.lines = append(got.lines, i18n.Sprintf("invoice %s: aga recorded when KSeF accepted it; take it over with aga invoice book %s", k.Number, k.Number))
	}

	// a record made before the books kept its buyer's country and number
	// learns them from its XML, so its client is found by them
	for _, k := range recs.KSeFSales {
		if _, written := got.files[k.Path()]; written || !k.HasXML() || k.Buyer.Country != "" {
			continue
		}
		f, err := readFetchedSale(r, k)
		if err != nil || f.peek.BuyerCountry == "" {
			continue
		}
		k.Buyer.Country, k.Buyer.Number = f.peek.BuyerCountry, f.peek.BuyerNumber
		data, err := books.MarshalDocument(k)
		if err != nil {
			return err
		}
		got.add(k.Path(), data)
		got.count++
		got.lines = append(got.lines, i18n.Sprintf("invoice %s: aga recorded its buyer's country and number from its XML", k.Number))
	}
	return nil
}

// fetchDraftSale handles KSeF's invoice m whose number a draft rec has: a
// send still waiting learns its number; when the books have no record of a
// send that KSeF accepted (or only a rejected one), KSeF's invoice is taken
// over if it is rec's, and otherwise the line says how to go on
func (o *invoiceFetchOptions) fetchDraftSale(ctx context.Context, api *ksef.API, env ksef.Environment, nip string, r *repo.Repo,
	rec invoices.SaleRecord, m ksef.InvoiceMetadata, got *fetched) error {
	number := rec.Number()
	journal, err := saleJournal(r, rec)
	if err != nil || (journal != nil && journal.KSeFNumber != "") {
		return nil
	}
	if journal != nil && journal.Status != ksef.StatusRejected {
		got.lines = append(got.lines, i18n.Sprintf("invoice %s is in KSeF now (%s); finish its send with aga invoice issue %s", number, m.KSeFNumber, number))
		return nil
	}
	c, err := classifyOriginal(ctx, api, rec, m, nip)
	if err != nil {
		return err
	}
	switch c.kind {
	case counterpartSame:
		sub := ksef.TakenOver(env, nip, number, c.xml, m.KSeFNumber, m.AcquisitionDate, time.Now())
		if journal != nil && journal.StatusCode == ksef.CodeDuplicate {
			// keep the refused send's attempt and close its session
			api.TakeOverDuplicate(ctx, journal, &ksef.DuplicateError{InvoiceNumber: number, KSeFNumber: m.KSeFNumber, Original: m}, c.xml, time.Now())
			sub = journal
		}
		got.takeovers = append(got.takeovers, fetchedTakeover{number: number, year: rec.Year(), xml: c.xml, sub: sub})
		got.lines = append(got.lines, i18n.Sprintf("invoice %s is in KSeF (KSeF %s); the books had lost the record of its send, and aga took it over from KSeF: book it with aga invoice book %s", number, m.KSeFNumber, number))
	case counterpartDiffers:
		got.lines = append(got.lines, i18n.Localize(differsError(rec, c)))
	default:
		way := "aga invoice new --replace " + number + " --number <new>"
		if rec.IsCorrection() {
			way = "aga invoice correct " + rec.Draft.Correction.Corrects.Number + " --replace " + number + " --number <new>"
		}
		got.lines = append(got.lines, i18n.Sprintf("invoice %s, issued elsewhere, is in KSeF (KSeF %s) and your draft %s has the same number: give the draft another number with %s; the next aga invoice fetch stores the other invoice", number, m.KSeFNumber, number, way))
	}
	return nil
}

// bookedDocuments is an invoice or a correction the books took from its
// FA(3) XML: where its documents are filed, the XML it was booked from and
// the KSeF number the books keep
type bookedDocuments struct {
	number, ksefNumber, sha256 string
	year                       int
}

// bookedDocumentsOf finds the invoice or correction numbered number that
// the books took from its XML; one whose KSeF number is not ksefNumber is
// another invoice
func bookedDocumentsOf(state *booksState, number, ksefNumber string) (bookedDocuments, bool) {
	var d bookedDocuments
	if s, ok := state.findSale(number); ok && bookedFromXML(s.Invoice) {
		d = bookedDocuments{number: number, ksefNumber: state.ksefNumberOf(number), sha256: s.Invoice.Source.SHA256,
			year: s.Invoice.ServicePeriod.To.Time().Year()}
	}
	for _, c := range state.inputs.SaleCorrections {
		if c.Number == number && strings.HasSuffix(c.Source.File, ".xml") {
			d = bookedDocuments{number: number, ksefNumber: c.KSeFNumber, sha256: c.Source.SHA256, year: c.Corrects.Period.Year()}
		}
	}
	if d.number == "" || (d.ksefNumber != "" && d.ksefNumber != ksefNumber) {
		return d, false
	}
	return d, true
}

// putBackDocuments takes over from KSeF the documents of doc, a booked
// invoice, when its XML or the record of its send is missing (a copy of the
// books without documents/): KSeF's XML, if it is the one the books were
// booked from, and a rebuilt record of the send. The booking stays as it is
func (o *invoiceFetchOptions) putBackDocuments(ctx context.Context, api *ksef.API, env ksef.Environment, nip string, r *repo.Repo,
	doc bookedDocuments, m ksef.InvoiceMetadata, got *fetched) error {
	if r.Exists(books.DocumentPath(doc.year, doc.number, ".xml")) && r.Exists(books.DocumentPath(doc.year, doc.number, ksef.SubmissionSuffix)) {
		return nil
	}
	xml, err := api.DownloadInvoice(ctx, m.KSeFNumber, m.InvoiceHash)
	if err != nil {
		return err
	}
	if ksef.SHA256Hex(xml) != doc.sha256 {
		got.lines = append(got.lines, i18n.Sprintf("invoice %s is in the books from other XML bytes than KSeF has (KSeF %s): see aga books verify", doc.number, m.KSeFNumber))
		return nil
	}
	sub := ksef.TakenOver(env, nip, doc.number, xml, m.KSeFNumber, m.AcquisitionDate, time.Now())
	got.takeovers = append(got.takeovers, fetchedTakeover{number: doc.number, year: doc.year, xml: xml, sub: sub})
	got.lines = append(got.lines, i18n.Sprintf("invoice %s is in the books, and its documents were missing: aga took its XML and KSeF number over from KSeF", doc.number))
	return nil
}

// downloadSale downloads the XML of the sale rec and reads where it is
// filed. An XML that does not match the hash KSeF gives, or that aga cannot
// file, comes back nil, with a warning: the record is kept without it
func downloadSale(ctx context.Context, api *ksef.API, rec invoices.KSeFSaleRecord, hash string, warn io.Writer) ([]byte, fa3.SalePeek, error) {
	xml, err := api.DownloadInvoice(ctx, rec.KSeFNumber, hash)
	if err != nil {
		if !errors.Is(err, ksef.ErrHashMismatch) {
			return nil, fa3.SalePeek{}, err
		}
		cli.FprintWarning(warn, i18n.Sprintf("the XML of sale %s (%s) is not stored: %v; the next aga invoice fetch tries again", rec.Number, rec.KSeFNumber, i18n.Localize(err)))
		return nil, fa3.SalePeek{}, nil
	}
	peek, err := fa3.PeekSale(xml)
	if err != nil {
		cli.FprintWarning(warn, i18n.Sprintf("the XML of sale %s (%s) is not stored: %v", rec.Number, rec.KSeFNumber, i18n.Localize(err)))
		return nil, fa3.SalePeek{}, nil
	}
	return xml, peek, nil
}

// storeSale adds the record of a sale issued elsewhere, with its XML when it
// came, and says what takes the sale further
func (o *invoiceFetchOptions) storeSale(rec invoices.KSeFSaleRecord, xml []byte, peek fa3.SalePeek, got *fetched) error {
	line := i18n.Sprintf("sale %s to %s, %s %s, issued elsewhere: its XML is not stored yet; the next aga invoice fetch downloads it",
		rec.Number, rec.Buyer.Name, rec.Net.StringFixed(2), rec.Currency)
	if xml != nil {
		end := peek.ServiceEnd
		rec.XMLSHA256, rec.ServiceEnd = ksef.SHA256Hex(xml), &end
		rec.Buyer.Country, rec.Buyer.Number = peek.BuyerCountry, peek.BuyerNumber
		got.add(rec.XMLPath(), xml)
		read, refusal := fa3.ReadSale(xml, filepath.Base(rec.XMLPath()))
		switch {
		case peek.ByAga:
			line = i18n.Sprintf("invoice %s is in KSeF (KSeF %s), written by aga, and the books have neither its draft nor the record of its send: if you sent it with aga ksef send and still have its XML and record, book it with aga books import <its XML>; otherwise take it over with aga invoice book %s", rec.Number, rec.KSeFNumber, rec.Number)
		case refusal != nil && read.Domestic:
			// KSeF's metadata gives the record its net; the gross is the XML's,
			// which does not read
			line = i18n.Sprintf("sale %s to %s (NIP %s), net %s %s, issued elsewhere, cannot be booked by aga from its XML: %s; %s",
				rec.Number, rec.Buyer.Name, rec.Buyer.Identifier, rec.Net.StringFixed(2), rec.Currency, firstRefusal(refusal), saleRefusalWays(rec, refusal))
		case refusal != nil:
			line = i18n.Sprintf("sale %s to %s, %s %s, issued elsewhere, cannot be booked by aga from its XML: %s; %s",
				rec.Number, rec.Buyer.Name, rec.Net.StringFixed(2), rec.Currency, firstRefusal(refusal), saleRefusalWays(rec, refusal))
		case read.Domestic:
			line = i18n.Sprintf("sale %s to %s (NIP %s), %s %s gross, issued elsewhere: book it with aga invoice book %s",
				rec.Number, rec.Buyer.Name, read.Invoice.Buyer.NIP, read.Invoice.Gross().StringFixed(2), rec.Currency, rec.Number)
		case read.Invoice.NPKind() == books.NPI:
			line = i18n.Sprintf("sale %s to %s (%s), %s %s, np I, issued elsewhere: book it with aga invoice book %s",
				rec.Number, rec.Buyer.Name, buyerIDText(read.Invoice.Buyer), read.Invoice.NetTotal.StringFixed(2), rec.Currency, rec.Number)
		default:
			line = i18n.Sprintf("sale %s to %s, %s %s, issued elsewhere: book it with aga invoice book %s",
				rec.Number, rec.Buyer.Name, read.Invoice.NetTotal.StringFixed(2), rec.Currency, rec.Number)
		}
	}
	data, err := books.MarshalDocument(rec)
	if err != nil {
		return err
	}
	got.add(rec.Path(), data)
	got.count++
	got.lines = append(got.lines, line)
	return nil
}

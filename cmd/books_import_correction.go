package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
)

// importCorrection books a correction invoice aga issued, from its FA(3)
// XML at source and the KSeF record next to it: the XML must say what the
// correction's record says, KSeF must have accepted it, and the invoice it
// corrects must be in the books
func (o *booksImportOptions) importCorrection(ctx context.Context, r *repo.Repo, source string, xml []byte, s ioStreams) error {
	p, err := fa3.ParseCorrection(xml, "")
	if err != nil {
		return err
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	rec, ok := recs.Sale(p.Number)
	if !ok || !rec.Draft.IsCorrection() {
		return i18n.Errorf("correction %s has no aga record: aga books only the corrections it issues (aga invoice correct, aga invoice issue)", p.Number)
	}
	if err := rec.Draft.MatchesCorrection(p); err != nil {
		return err
	}
	trial, err := trialBooks(r)
	if err != nil {
		return err
	}
	issued, err := readSentCorrection(source, xml, p, trial)
	if err != nil {
		return err
	}

	if _, err := r.RequireCleanExcept(ctx, o.allowDirty); err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if settings := state.inputs.Settings; settings == nil || !sameNIP(p.Seller.NIP, settings.TaxpayerNIP) {
		return i18n.Errorf("correction %s is issued by NIP %s, not by the books' taxpayer", p.Number, p.Seller.NIP)
	}
	if err := checkCorrectionBooking(state, rec); err != nil {
		return err
	}
	c := rec.Draft.SaleCorrection(issued.sub.KSeFNumber, booksToday(), books.Source{File: books.FileStem(p.Number) + ".xml", SHA256: ksef.SHA256Hex(xml)})
	c.FollowedBy = rec.FollowedBy
	if probs := c.Validate(); len(probs) > 0 {
		return problemsError(probs)
	}
	for _, booked := range state.inputs.SaleCorrections {
		if booked.Number != c.Number {
			continue
		}
		if booked.Source.SHA256 == c.Source.SHA256 {
			i18n.Fprintf(s.out, "correction %s is in the books already\n", c.Number)
			return nil
		}
		return i18n.Errorf("correction %s is in the books already, from another XML", c.Number)
	}

	if !o.quiet {
		printCorrectionToImport(s.out, rec, issued.sub)
	}
	if !o.yes && !confirm(s, i18n.T("Book this correction? [y/N] ")) {
		return i18n.Errorf("import cancelled")
	}
	subject := "import " + c.Number
	if o.subject != "" {
		subject = o.subject
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject:    subject,
		prefix:     o.prefix,
		allowDirty: o.allowDirty,
		write: func() error {
			if err := writeDocument(r, c.Path(), c, c.Validate()); err != nil {
				return err
			}
			if err := r.EnsureAttribute(repo.DocumentsAttribute); err != nil {
				return err
			}
			docs := map[string][]byte{".xml": issued.xml, ".ksef.json": issued.record}
			if issued.upo != nil {
				docs[".upo.xml"] = issued.upo
			}
			for ext, content := range docs {
				if err := r.WriteFile(books.DocumentPath(rec.Year(), c.Number, ext), content); err != nil {
					return err
				}
			}
			return nil
		},
	})
}

// readSentCorrection reads the record of sending correction p to KSeF, next to
// its XML at source: accepted, for these bytes and this seller, in production
// unless the books are trial books
func readSentCorrection(source string, xml []byte, p fa3.ParsedCorrection, trial bool) (*issuedInvoice, error) {
	recordPath := ksef.SubmissionPath(source)
	sub, err := ksef.LoadSubmission(recordPath)
	if err != nil {
		return nil, err
	}
	if sub == nil {
		return nil, i18n.Errorf("correction %s has no KSeF record (%s); send it with aga invoice issue %s", p.Number, recordPath, p.Number)
	}
	if err := sub.Check(xml, p.Seller.NIP); err != nil {
		return nil, err
	}
	if sub.Status != ksef.StatusAccepted {
		return nil, i18n.Errorf("correction %s is %s in KSeF, not accepted; finish it with aga invoice issue %s", p.Number, sub.Status, p.Number)
	}
	if sub.Environment != ksef.EnvProd && !trial {
		return nil, notTrialBooksError(i18n.Sprintf("correction %s was sent to the KSeF %s environment", p.Number, sub.Environment), string(sub.Environment))
	}
	issued := &issuedInvoice{xml: xml, sub: sub}
	if issued.record, err = os.ReadFile(recordPath); err != nil {
		return nil, i18n.Errorf("read %s: %w", recordPath, err)
	}
	if sub.UPOFile != "" {
		upoPath := filepath.Join(filepath.Dir(source), sub.UPOFile)
		if issued.upo, err = os.ReadFile(upoPath); err != nil {
			return nil, i18n.Errorf("read %s: %w", upoPath, err)
		}
	}
	return issued, nil
}

// checkCorrectionBooking runs the checks of booking correction rec without
// writing, also before it is sent: the invoice it corrects is in the books
// with that KSeF number and under accrual PIT, and a correction agreed later
// is dated in an open month
func checkCorrectionBooking(state *booksState, rec invoices.SaleRecord) error {
	c := rec.Draft.Correction
	orig := c.Corrects.Number
	sale, ok := state.findSale(orig)
	if !ok {
		return i18n.Errorf("invoice %s, which %s corrects, is not in the books; book it first with aga invoice book %s", orig, rec.Number(), orig)
	}
	for _, k := range state.inputs.KSeF {
		if k.Invoice == orig && k.KSeFNumber != c.Corrects.KSeFNumber {
			return i18n.Errorf("%s corrects %s with KSeF number %s; the books have %s", rec.Number(), orig, c.Corrects.KSeFNumber, k.KSeFNumber)
		}
	}
	if state.isCash(sale.Invoice.Number) {
		return i18n.Errorf("invoice %s is booked under kasowy PIT; aga does not correct those yet", orig)
	}
	if m := rec.Draft.IssueDate.Month(); c.Cause == books.CauseLater && state.ledger.IsClosed(m) {
		return i18n.Errorf("%s is closed: a correction agreed later counts in the month it is issued; issue it with a date in an open month", m)
	}
	return nil
}

// followsZero reports a new invoice that a booked correction to zero names
// as the one following it: it may be booked into a closed month, where the
// correction is
func followsZero(state *booksState, number string) bool {
	for _, c := range state.inputs.SaleCorrections {
		if c.FollowedBy == number {
			return true
		}
	}
	return false
}

func printCorrectionToImport(out io.Writer, rec invoices.SaleRecord, sub *ksef.Submission) {
	d := rec.Draft
	c := d.Correction
	i18n.Fprintf(out, "Correction: %s, issued %s, of %s (KSeF %s)\n", d.Number, d.IssueDate, c.Corrects.Number, c.Corrects.KSeFNumber)
	i18n.Fprintf(out, "Reason:     %s\n", c.Reason)
	for _, n := range d.ChangedItems() {
		before, after := c.ItemsBefore[n-1], d.Items[n-1]
		i18n.Fprintf(out, "  %d. %s: %s × %s -> %s × %s %s\n", n, after.Name, before.Quantity.String(), before.NetPrice.StringFixed(2),
			after.Quantity.String(), after.NetPrice.StringFixed(2), d.Currency)
	}
	if c.BuyerBefore != nil {
		i18n.Fprintf(out, "  buyer: %s -> %s\n", c.BuyerBefore.Name, d.Buyer.Name)
	}
	i18n.Fprintf(out, "Difference: %s %s\n", d.Difference().StringFixed(2), d.Currency)
	i18n.Fprintf(out, "KSeF:       %s\n", sub.KSeFNumber)
	if sub.Environment != ksef.EnvProd {
		cli.FprintWarning(out, i18n.Sprintf("sent to the KSeF %s environment, not production", sub.Environment))
	}
}

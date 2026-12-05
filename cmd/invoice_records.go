package cmd

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
)

// isInvoicePath reports whether path, relative to the books, is an invoice
// record, the profile or a client
func isInvoicePath(path string) bool { return strings.HasPrefix(path, invoices.Dir+"/") }

// checkInvoiceFiles validates the profile, the clients and the records in
// fsys, as they are after a hand edit
func checkInvoiceFiles(fsys fs.FS) error {
	var probs []books.Problem
	if p, err := invoices.LoadProfile(fsys); err == nil {
		probs = append(probs, p.Validate()...)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	clients, err := invoices.LoadClients(fsys)
	if err != nil {
		return err
	}
	for _, c := range clients {
		probs = append(probs, c.Validate()...)
	}
	recs, err := invoices.LoadRecords(fsys)
	if err != nil {
		return err
	}
	for _, r := range recs.Sales {
		probs = append(probs, r.Validate()...)
	}
	for _, r := range recs.Purchases {
		probs = append(probs, r.Validate()...)
	}
	for _, r := range recs.KSeFSales {
		probs = append(probs, r.Validate()...)
	}
	if len(probs) > 0 {
		return problemsError(probs)
	}
	return nil
}

// saleDocuments are the paths of the documents of a sale aga issues: its
// XML, KSeF journal and UPO
func saleDocuments(rec invoices.SaleRecord) []string {
	return []string{
		books.DocumentPath(rec.Year(), rec.Number(), ".xml"),
		books.DocumentPath(rec.Year(), rec.Number(), ksef.SubmissionSuffix),
		books.DocumentPath(rec.Year(), rec.Number(), ".upo.xml"),
	}
}

// saleJournal is the KSeF journal of a sale aga issues, nil before a send
func saleJournal(r *repo.Repo, rec invoices.SaleRecord) (*ksef.Submission, error) {
	return ksef.LoadSubmission(filepath.Join(r.Dir(), books.DocumentPath(rec.Year(), rec.Number(), ksef.SubmissionSuffix)))
}

// existingSales are the sales of the records and the books, for numbering
// and the double-invoicing guard; except leaves out the sales being replaced
// or compared, by number
func existingSales(recs invoices.Records, l *books.Ledger, except ...string) []invoices.Existing {
	var list []invoices.Existing
	seen := map[string]bool{}
	for _, n := range except {
		seen[n] = true
	}
	// an invoice corrected to zero invoices no month
	zeroed := map[string]bool{}
	for _, s := range l.Sales {
		zeroed[s.Invoice.Number] = len(s.Corrections) > 0 && s.CorrectedTotal().IsZero()
	}
	for _, r := range recs.Sales {
		if !seen[r.Number()] {
			seen[r.Number()] = true
			list = append(list, invoices.Existing{Number: r.Number(), Client: r.Client, Buyer: r.Draft.Buyer.Ref(), ServicePeriod: r.Draft.ServicePeriod,
				Correction: r.IsCorrection(), Zeroed: zeroed[r.Number()]})
		}
	}
	for _, s := range l.Sales {
		if !seen[s.Invoice.Number] {
			seen[s.Invoice.Number] = true
			list = append(list, invoices.Existing{Number: s.Invoice.Number, Buyer: s.Invoice.Buyer.Ref(), ServicePeriod: s.Invoice.ServicePeriod,
				Zeroed: zeroed[s.Invoice.Number]})
		}
	}
	// sales issued elsewhere hold numbers too, without a known service period;
	// their issue date tells aga next the client's month, unless skipped
	for _, k := range recs.KSeFSales {
		if !seen[k.Number] {
			seen[k.Number] = true
			e := invoices.Existing{Number: k.Number, Buyer: k.Buyer.Ref(), BuyerTaxID: k.Buyer.Identifier}
			if k.Skip == nil {
				e.IssueDate = k.IssueDate
			}
			list = append(list, e)
		}
	}
	return list
}

// laterSales are the numbers an invoice for k's sale is numbered without:
// k's own and those of every sale issued after it, in the records or the
// books. On k's issue date a sale KSeF accepted after k is later; one
// without an acceptance time, or of a k without one, counts as earlier
func laterSales(recs invoices.Records, l *books.Ledger, k invoices.KSeFSaleRecord) []string {
	accepted := map[string]*time.Time{}
	for _, r := range recs.KSeFSales {
		accepted[r.Number] = r.AcceptedAt
	}
	later := func(number string, issue books.Date) bool {
		if number == k.Number || issue.After(k.IssueDate) {
			return true
		}
		if issue != k.IssueDate || k.AcceptedAt == nil {
			return false
		}
		at := accepted[number]
		return at != nil && at.After(*k.AcceptedAt)
	}
	out := []string{k.Number}
	seen := map[string]bool{k.Number: true}
	add := func(number string, issue books.Date) {
		if !seen[number] && later(number, issue) {
			seen[number] = true
			out = append(out, number)
		}
	}
	for _, r := range recs.Sales {
		add(r.Number(), r.Draft.IssueDate)
	}
	for _, s := range l.Sales {
		add(s.Invoice.Number, s.Invoice.IssueDate)
	}
	for _, r := range recs.KSeFSales {
		add(r.Number, r.IssueDate)
	}
	return out
}

// invoiceBooks answers what the invoice states ask of the replayed books
type invoiceBooks struct{ l *books.Ledger }

func (b invoiceBooks) Sale(number, ksefNumber string) (invoices.BookedSale, bool) {
	for _, s := range b.l.Sales {
		if s.Invoice.Number != number && (ksefNumber == "" || s.KSeFNumber != ksefNumber) {
			continue
		}
		bal := s.Balance()
		sale := invoices.BookedSale{Number: s.Invoice.Number, Total: bal.Total, Paid: bal.Paid, OwedVATPLN: bal.OwedVATPLN, Overpaid: bal.Overpaid}
		if s.Invoice.Payment != nil {
			sale.Due = s.Invoice.Payment.DueDate
		}
		return sale, true
	}
	return invoices.BookedSale{}, false
}

func (b invoiceBooks) Correction(number, ksefNumber string) bool {
	for _, s := range b.l.Sales {
		for _, c := range s.Corrections {
			if c.Correction.Number == number || (ksefNumber != "" && c.Correction.KSeFNumber == ksefNumber) {
				return true
			}
		}
	}
	return false
}

func (b invoiceBooks) Purchase(id, ksefNumber string) bool {
	for _, p := range b.l.DomesticPurchases {
		if p.Invoice.ID() == id || (ksefNumber != "" && p.Invoice.KSeFNumber == ksefNumber) {
			return true
		}
	}
	for _, p := range b.l.Purchases {
		if p.ID == id {
			return true
		}
	}
	return false
}

// unfinishedSend finds the KSeF journal among the uncommitted paths of the
// books in dir: the send of an invoice that stopped before its commit. ok is
// false when there is none
func unfinishedSend(dir string, paths []string) (number string, ok bool) {
	for _, p := range paths {
		if !strings.HasPrefix(p, books.DocumentsDir+"/") || !strings.HasSuffix(p, ksef.SubmissionSuffix) {
			continue
		}
		sub, err := ksef.LoadSubmission(filepath.Join(dir, p))
		if err == nil && sub != nil && sub.InvoiceNumber != "" {
			return sub.InvoiceNumber, true
		}
	}
	return "", false
}

// sendHint tells how to finish an unfinished send that dirties the books
func sendHint(err error) string {
	var dirty *repo.DirtyError
	if !errors.As(err, &dirty) {
		return ""
	}
	number, ok := unfinishedSend(dirty.Dir, dirty.Paths)
	if !ok {
		return ""
	}
	return i18n.Sprintf("The send of invoice %s stopped before it was committed; finish it with: aga invoice issue %s", number, number)
}

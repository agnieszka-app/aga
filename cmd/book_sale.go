package cmd

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
)

// saleBookingOptions are the books import options of an invoice aga
// issues: its record's booking choices, without a preview or a question
func saleBookingOptions(rec invoices.SaleRecord) (*booksImportOptions, error) {
	choice, err := rec.Booking.RateChoice()
	if err != nil {
		return nil, err
	}
	return &booksImportOptions{yes: true, quiet: true, fromRecord: true, choice: choice, pit: rec.Booking.PIT}, nil
}

// checkSaleBooking runs every check of booking rec's invoice without writing,
// before it is sent; inv is the invoice as its XML will say. It returns the
// rates the booking will give its items
func checkSaleBooking(state *booksState, rec invoices.SaleRecord, inv books.SaleInvoice) (books.SaleRates, error) {
	o, err := saleBookingOptions(rec)
	if err != nil {
		return books.SaleRates{}, err
	}
	return o.checkSale(state, inv)
}

// checkFollowingSale runs the checks of booking rec, the new invoice
// following a correction to zero, which may go into a closed month
func checkFollowingSale(state *booksState, rec invoices.SaleRecord) (books.SaleRates, error) {
	o, err := saleBookingOptions(rec)
	if err != nil {
		return books.SaleRates{}, err
	}
	o.follows = true
	return o.checkSale(state, rec.Draft.SaleInvoice())
}

// bookSale books rec's invoice from its documents in the books, where its
// send left the XML, the KSeF journal and the UPO, as books import of the XML
// would; the uncommitted documents and what allowDirty accepts are committed
// with it under subject
func bookSale(ctx context.Context, r *repo.Repo, s ioStreams, rec invoices.SaleRecord, subject string, allowDirty func(string) bool) error {
	o, err := saleBookingOptions(rec)
	if err != nil {
		return err
	}
	own := ownDocuments(rec)
	o.prefix, o.subject = invoicePrefix, subject
	o.buyerStatus = storedBuyerStatus(rec)
	o.allowDirty = func(p string) bool { return own(p) || (allowDirty != nil && allowDirty(p)) }
	return o.run(ctx, r, filepath.Join(r.Dir(), books.DocumentPath(rec.Year(), rec.Number(), ".xml")), s)
}

// storedBuyerStatus is the buyer status the books take from rec's record:
// the white list's answer stored at issue, when it was for the day the
// services end; nil when the register did not answer, when it was asked
// about an earlier day (the services ended after the issue), or when the
// record stores none (an invoice taken over from KSeF, or not domestic)
func storedBuyerStatus(rec invoices.SaleRecord) *books.BuyerStatus {
	w := rec.WhiteList
	// the buyer status is the cash method's 180-day evidence, for an invoice
	// with Polish VAT only: an exempt one keeps its answer in the record
	if w == nil || w.Buyer.Status == invoices.WhiteListNotChecked || w.Buyer.ForDate != rec.Draft.ServicePeriod.To || !rec.Draft.PolishVAT() {
		return nil
	}
	return &books.BuyerStatus{Schema: books.SchemaBuyerStatus, Invoice: rec.Number(), NIP: w.Buyer.NIP,
		ForDate: w.Buyer.ForDate, AskedOn: w.Buyer.AskedOn, Status: w.Buyer.Status, RequestID: w.Buyer.RequestID}
}

// ownDocuments accepts the paths a send of rec writes: its XML, journal and
// UPO, the temporary files they are written through, and .gitattributes,
// which keeps their bytes
func ownDocuments(rec invoices.SaleRecord) func(string) bool {
	return sendDocuments(rec.Year(), rec.Number())
}

// sendDocuments accepts the paths of the send of invoice number filed in
// year, as ownDocuments does for a record
func sendDocuments(year int, number string) func(string) bool {
	dir := filepath.ToSlash(filepath.Dir(books.DocumentPath(year, number, ".xml")))
	stem := books.FileStem(number)
	return func(p string) bool {
		if p == ".gitattributes" {
			return true
		}
		if filepath.ToSlash(filepath.Dir(p)) != dir {
			return false
		}
		name := filepath.Base(p)
		return strings.HasPrefix(name, stem+".") || strings.HasPrefix(name, "."+stem+".")
	}
}

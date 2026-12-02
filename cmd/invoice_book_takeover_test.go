package cmd

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// draftJSON is a draft as its record stores it, for comparing drafts by
// what they say rather than by how a decimal is held
func draftJSON(t *testing.T, d fa3.Draft) string {
	t.Helper()
	data, err := json.Marshal(d)
	require.NoError(t, err)
	return string(data)
}

// heldInvoice are books whose invoice new and invoice issue of
// FV/2026/10/001 were reverted with git, then fetched: KSeF's invoice held
// for invoice book. It returns the draft the books had
func heldInvoice(t *testing.T) (*repo.Repo, *fake.Server, invoices.SaleRecord) {
	t.Helper()
	r, f := issuedSale(t, "prod")
	orig := loadSale(t, r, issued)
	gitRevert(t, r, "HEAD", commitAdding(t, r, orig.Path()))
	_, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.KSeFSales, 1, "held for invoice book")
	return r, f, orig
}

func TestInvoiceBook_TakesOverAHeldInvoice(t *testing.T) {
	r, f, orig := heldInvoice(t)
	ksefNumber := f.Invoices()[0].KSeFNumber

	out, err := runBook(t, r, issued, "y\n", "--rate", "12")
	require.NoError(t, err)
	assert.Contains(t, out, "Invoice FV/2026/10/001 is in KSeF (KSeF "+ksefNumber+"), written by aga; the books have neither its draft nor the record of its send.")
	assert.Contains(t, out, "Invoice:   FV/2026/10/001, issued 2026-10-06")
	assert.Contains(t, out, "Take it over and book it? [y/N] ")
	assert.Equal(t, "invoice: book FV/2026/10/001 (KSeF "+ksefNumber+"), taken over from KSeF", lastCommitMessage(t, r))

	rec := loadSale(t, r, issued)
	assert.Equal(t, draftJSON(t, orig.Draft), draftJSON(t, rec.Draft), "the draft, made again from KSeF's XML")
	assert.Equal(t, "uab-example", rec.Client, "the client of the buyer's VAT ID")
	assert.Equal(t, "12", rec.Booking.Rate)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	assert.Empty(t, recs.KSeFSales, "the held record goes: the invoice is listed once")
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	assert.NotNil(t, issuedJournal(t, r, issued).TakenOverAt)
	requireClean(t, r)
	requireVerified(t, r)

	// an ordinary invoice of aga's again
	_, _, err = runPrint(t, r, issued, "-o", filepath.Join(t.TempDir(), "fv.html"))
	require.NoError(t, err)
	_, err = runCorrect(t, r, issued, "--cause", "later", "--qty", "0.5", "--reason", "half the month")
	require.NoError(t, err)
}

func TestInvoiceBook_HeldInvoiceRefusals(t *testing.T) {
	r, _, _ := heldInvoice(t)
	before := head(t, r)
	nothingWritten := func(t *testing.T) {
		t.Helper()
		assert.Equal(t, before, head(t, r))
		requireClean(t, r)
		recs, err := invoices.LoadRecords(r.FS())
		require.NoError(t, err)
		assert.Len(t, recs.KSeFSales, 1)
		_, ok := recs.Sale(issued)
		assert.False(t, ok)
	}

	_, err := runBook(t, r, issued, "", "--yes", "--entered-on", "2026-10-06")
	assert.ErrorContains(t, err, "--entered-on is for a sale issued elsewhere; invoice FV/2026/10/001 is one aga wrote")
	nothingWritten(t)

	_, err = runBook(t, r, issued, "n\n")
	require.ErrorIs(t, err, errCancelled)
	nothingWritten(t)

	// the books refuse the booking now
	_, err = runBook(t, r, issued, "", "--yes", "--item-rate", "1=7")
	require.Error(t, err)
	nothingWritten(t)
}

// a held record made before fetch kept when KSeF accepted it: fetch learns
// it, then invoice book takes it over
func TestInvoiceBook_HeldInvoiceWithoutAcceptance(t *testing.T) {
	r, _, _ := heldInvoice(t)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	k := recs.KSeFSales[0]
	k.AcceptedAt = nil
	require.NoError(t, writeRecord(r, k.Path(), k))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "an older record", ""))

	_, err = runBook(t, r, issued, "", "--yes")
	assert.EqualError(t, err, "aga has not recorded when KSeF accepted invoice FV/2026/10/001; run aga invoice fetch, then aga invoice book FV/2026/10/001 again")

	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice FV/2026/10/001: aga recorded when KSeF accepted it; take it over with aga invoice book FV/2026/10/001")
	_, err = runBook(t, r, issued, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
}

// an XML aga wrote that no draft comes of: the PDF route or a skip is left
func TestInvoiceBook_HeldInvoiceNotReadBack(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	k := storeFetchedSale(t, r, "001/092026/1", strings.Replace(infaktSale(t), "<tns:SystemInfo>inFakt</tns:SystemInfo>", "<tns:SystemInfo>Agnieszka (aga) 1.0.0</tns:SystemInfo>", 1))
	accepted := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	k.AcceptedAt = &accepted
	require.NoError(t, writeRecord(r, k.Path(), k))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "accepted", ""))

	_, err := runBook(t, r, "001/092026/1", "", "--yes")
	assert.ErrorContains(t, err, "aga cannot re-create the draft of 001/092026/1 from KSeF's XML")
	assert.ErrorContains(t, err, "book it from its PDF with aga books import <invoice.json> --ksef-number "+infaktKSeF)
}

func TestInvoiceBook_TakesOverAHeldCorrection(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--cause", "later", "--qty", "0.5", "--reason", "half the month, as agreed")
	require.NoError(t, err)
	kor := loadSale(t, r, corrected)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	gitRevert(t, r, "HEAD", commitAdding(t, r, kor.Path()))
	_, _, err = runFetch(t, r, octoberWindow...)
	require.NoError(t, err)

	_, err = runBook(t, r, corrected, "", "--yes", "--rate", "12")
	assert.ErrorContains(t, err, "--rate, --item-rate and --pit are for an invoice; correction KOR/2026/10/001 is booked as the invoice it corrects")

	out, err := runBook(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Correction KOR/2026/10/001 of FV/2026/10/001")
	assert.Contains(t, lastCommitMessage(t, r), "invoice: book KOR/2026/10/001 (KSeF ")
	again := loadSale(t, r, corrected)
	assert.Equal(t, draftJSON(t, kor.Draft), draftJSON(t, again.Draft), "the correction draft, made again")
	assert.Equal(t, kor.Client, again.Client)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	requireClean(t, r)
	requireVerified(t, r)
}

// an invoice and its correction, both held: the invoice is taken over first
func TestInvoiceBook_HeldCorrectionWaitsForItsInvoice(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	orig := loadSale(t, r, issued)
	issueCommit := commitAdding(t, r, books.DocumentPath(2026, issued, ".ksef.json"))
	_, err := runCorrect(t, r, issued, "--cause", "later", "--qty", "0.5", "--reason", "half the month, as agreed")
	require.NoError(t, err)
	kor := loadSale(t, r, corrected)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	gitRevert(t, r, "HEAD", commitAdding(t, r, kor.Path()), issueCommit, commitAdding(t, r, orig.Path()))
	_, _, err = runFetch(t, r, octoberWindow...)
	require.NoError(t, err)

	_, err = runBook(t, r, corrected, "", "--yes")
	assert.ErrorContains(t, err, "correction KOR/2026/10/001 corrects invoice FV/2026/10/001, of which the books have no draft; take over invoice FV/2026/10/001 first: aga invoice book FV/2026/10/001")

	_, err = runBook(t, r, issued, "", "--yes")
	require.NoError(t, err)
	_, err = runBook(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	requireVerified(t, r)
}

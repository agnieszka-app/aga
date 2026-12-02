package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	corrected = "KOR/2026/10/001"
	// the KSeF number sentSale gives an accepted invoice, and one for its
	// correction
	sentKSeF      = "5555555555-20261006-0A1B2C3D4E5F-01"
	correctedKSeF = "5555555555-20261006-0A1B2C3D4E60-02"
)

// bookedSale are draft books with FV/2026/10/001 sent, accepted and booked
func bookedSale(t *testing.T) (*repo.Repo, invoices.SaleRecord) {
	t.Helper()
	r, rec := draftBooks(t)
	sentSale(t, r, rec, ksef.StatusAccepted, ksef.EnvProd)
	s, _, _ := testStreams("")
	require.NoError(t, bookSale(context.Background(), r, s, rec, "issue "+rec.Number(), nil))
	return r, rec
}

// correctionRecord writes and commits a correction of orig that changes its
// first item's price by delta, for cause
func correctionRecord(t *testing.T, r *repo.Repo, orig invoices.SaleRecord, cause, delta string) invoices.SaleRecord {
	t.Helper()
	d := orig.Draft
	d.Number = corrected
	d.Items = append([]books.InvoiceItem(nil), orig.Draft.Items...)
	d.Items[0].NetPrice = books.NewMoney(d.Items[0].NetPrice.Add(decimal.RequireFromString(delta)))
	d.Correction = &fa3.Correction{Cause: cause, Reason: "hours misread",
		Corrects:    fa3.Corrected{Number: orig.Number(), IssueDate: orig.Draft.IssueDate, KSeFNumber: sentKSeF},
		ItemsBefore: orig.Draft.Items}
	rec := invoices.SaleRecord{Schema: invoices.SchemaSale, Client: orig.Client, Draft: d}
	require.Empty(t, rec.Validate())
	require.NoError(t, writeRecord(r, rec.Path(), rec))
	s, _, _ := testStreams("")
	require.NoError(t, commitWith(context.Background(), r, s, invoicePrefix, "correct "+orig.Number(), ""))
	return rec
}

// sentCorrection leaves the documents of the correction rec's send in the
// books, uncommitted, as KSeF answered with status
func sentCorrection(t *testing.T, r *repo.Repo, rec invoices.SaleRecord, status ksef.SubmissionStatus) []byte {
	t.Helper()
	xml, err := fa3.Build(rec.Draft, time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC), "Agnieszka (aga) test")
	require.NoError(t, err)
	sub := ksef.Submission{Schema: ksef.SchemaSubmission, Environment: ksef.EnvProd, SellerNIP: rec.Draft.Seller.NIP,
		InvoiceNumber: rec.Number(), XMLSHA256: ksef.SHA256Hex(xml), Status: status}
	if status == ksef.StatusAccepted {
		at := time.Date(2026, 10, 6, 10, 1, 0, 0, time.UTC)
		sub.KSeFNumber, sub.AcceptedAt = correctedKSeF, &at
	}
	journal, err := json.MarshalIndent(sub, "", "  ")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.DocumentPath(rec.Year(), rec.Number(), ".xml"), xml))
	require.NoError(t, r.WriteFile(books.DocumentPath(rec.Year(), rec.Number(), ksef.SubmissionSuffix), journal))
	return xml
}

func TestBookCorrection(t *testing.T) {
	r, orig := bookedSale(t)
	kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
	sentCorrection(t, r, kor, ksef.StatusAccepted)

	s, _, _ := testStreams("")
	require.NoError(t, bookSale(context.Background(), r, s, kor, "issue "+corrected, nil))
	assert.Equal(t, "invoice: issue KOR/2026/10/001", lastCommitMessage(t, r))
	requireClean(t, r)

	state, err := loadBooks(r)
	require.NoError(t, err)
	require.Len(t, state.inputs.SaleCorrections, 1)
	c := state.inputs.SaleCorrections[0]
	assert.Equal(t, "KOR/2026/10/001 "+correctedKSeF+" 2026-10-06 mistake FV/2026/10/001 2026-10 -100.00",
		c.Number+" "+c.KSeFNumber+" "+c.BookedOn.String()+" "+c.Cause+" "+c.Corrects.Number+" "+c.Corrects.Period.String()+" "+c.Delta().StringFixed(2))
	assert.True(t, r.Exists("inputs/sale-corrections/2026/KOR-2026-10-001.json"))
	for _, p := range state.ledger.Problems {
		assert.NotContains(t, p.Subject, corrected, "the books take the correction")
	}

	journal, err := saleJournal(r, kor)
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, invoices.SaleStatus(kor, journal, invoiceBooks{state.ledger}, booksToday()).State)
	sale, ok := invoiceBooks{state.ledger}.Sale(orig.Number(), "")
	require.True(t, ok)
	assert.Equal(t, orig.Draft.NetTotal().Sub(decimal.NewFromInt(100)).StringFixed(2), sale.Total.StringFixed(2), "the corrected total")
	requireVerified(t, r)

	// the same XML again does nothing
	_, err = runImport(t, r, "", filepath.Join(r.Dir(), books.DocumentPath(kor.Year(), corrected, ".xml")), "--yes")
	require.NoError(t, err)
}

func TestBookCorrection_Refusals(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")

	t.Run("no record", func(t *testing.T) {
		r := newTestBooks(t)
		dir := t.TempDir()
		data, err := os.ReadFile("../internal/fa3/testdata/correction-decrease.xml")
		require.NoError(t, err)
		path := filepath.Join(dir, "kor.xml")
		require.NoError(t, os.WriteFile(path, data, 0o600))
		_, err = runImport(t, r, "", path, "--yes")
		assert.ErrorContains(t, err, "correction KOR/2026/11/001 has no aga record: aga books only the corrections it issues")
	})

	t.Run("not accepted", func(t *testing.T) {
		r, orig := bookedSale(t)
		kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
		sentCorrection(t, r, kor, ksef.StatusPending)
		err := bookSale(ctx, r, s, kor, "issue "+corrected, nil)
		assert.ErrorContains(t, err, "correction KOR/2026/10/001 is pending in KSeF, not accepted; finish it with aga invoice issue KOR/2026/10/001")
	})

	t.Run("the XML says something else", func(t *testing.T) {
		r, orig := bookedSale(t)
		kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
		sentCorrection(t, r, kor, ksef.StatusAccepted)
		kor.Draft.Correction.Reason = "another reason"
		require.NoError(t, writeRecord(r, kor.Path(), kor))
		err := bookSale(ctx, r, s, kor, "issue "+corrected, func(p string) bool { return p == kor.Path() })
		assert.ErrorContains(t, err, "the XML of correction KOR/2026/10/001 does not match its draft: reason")
	})

	t.Run("the original is not booked", func(t *testing.T) {
		r, orig := draftBooks(t)
		kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
		state, err := loadBooks(r)
		require.NoError(t, err)
		assert.ErrorContains(t, checkCorrectionBooking(state, kor),
			"invoice FV/2026/10/001, which KOR/2026/10/001 corrects, is not in the books; book it first with aga invoice book FV/2026/10/001")
	})

	t.Run("another KSeF number", func(t *testing.T) {
		r, orig := bookedSale(t)
		kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
		kor.Draft.Correction.Corrects.KSeFNumber = correctedKSeF
		state, err := loadBooks(r)
		require.NoError(t, err)
		assert.ErrorContains(t, checkCorrectionBooking(state, kor),
			"KOR/2026/10/001 corrects FV/2026/10/001 with KSeF number "+correctedKSeF+"; the books have "+sentKSeF)
	})

	t.Run("a later correction dated in a closed month", func(t *testing.T) {
		r := septemberBooks(t)
		require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
		state, err := loadBooks(r)
		require.NoError(t, err)
		kor := invoices.SaleRecord{Draft: fa3.Draft{Number: corrected, IssueDate: books.NewDate(2026, 9, 30),
			Correction: &fa3.Correction{Cause: books.CauseLater, Corrects: fa3.Corrected{Number: "FV/2026/09/001", KSeFNumber: "K-1"}}}}
		assert.ErrorContains(t, checkCorrectionBooking(state, kor),
			"2026-09 is closed: a correction agreed later counts in the month it is issued; issue it with a date in an open month")
	})
}

func TestCheckSale_FollowsACorrectionToZero(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	state, err := loadBooks(r)
	require.NoError(t, err)
	inv := books.SaleInvoice{Number: "FV/2026/09/002", ServicePeriod: books.Period{From: books.NewDate(2026, 9, 1), To: books.NewDate(2026, 9, 30)},
		Seller: books.Party{NIP: "5555555555"}}

	_, err = (&booksImportOptions{}).checkSale(state, inv)
	assert.ErrorContains(t, err, "2026-09 is closed: invoice FV/2026/09/002 for it would change what was filed")
	_, err = (&booksImportOptions{follows: true}).checkSale(state, inv)
	assert.NotContains(t, errString(err), "is closed", "it follows a correction to zero of that month")
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestVerifyCorrections(t *testing.T) {
	r, orig := bookedSale(t)
	kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
	sentCorrection(t, r, kor, ksef.StatusAccepted)
	s, _, _ := testStreams("")
	require.NoError(t, bookSale(context.Background(), r, s, kor, "issue "+corrected, nil))

	state, err := loadBooks(r)
	require.NoError(t, err)
	issues, err := verifyDocuments(r, state)
	require.NoError(t, err)
	assert.Empty(t, issues)

	state.inputs.SaleCorrections[0].Corrects.KSeFNumber = correctedKSeF
	issues, err = verifyDocuments(r, state)
	require.NoError(t, err)
	assert.Contains(t, issues, "correction KOR/2026/10/001: it corrects FV/2026/10/001 with KSeF number "+correctedKSeF+", which the books do not record")

	xmlPath := books.DocumentPath(kor.Year(), corrected, ".xml")
	data, err := r.ReadFile(xmlPath)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(xmlPath, append(data, '\n')))
	state, err = loadBooks(r)
	require.NoError(t, err)
	issues, err = verifyDocuments(r, state)
	require.NoError(t, err)
	assert.Contains(t, issues, "correction KOR/2026/10/001: documents/sales/2026/KOR-2026-10-001.xml is not the XML it was booked from (SHA-256 differs)")
}

func TestBooksImport_CorrectionXML(t *testing.T) {
	r, orig := bookedSale(t)
	kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
	sentCorrection(t, r, kor, ksef.StatusAccepted)
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "sent", ""))

	out, err := runImport(t, r, "y\n", filepath.Join(r.Dir(), books.DocumentPath(kor.Year(), corrected, ".xml")))
	require.NoError(t, err)
	assert.Contains(t, out, "Correction: KOR/2026/10/001, issued 2026-10-06, of FV/2026/10/001 (KSeF "+sentKSeF+")")
	assert.Contains(t, out, "Reason:     hours misread")
	assert.Contains(t, out, "Difference: -100.00 EUR")
	assert.Equal(t, "books: import KOR/2026/10/001", lastCommitMessage(t, r))
}

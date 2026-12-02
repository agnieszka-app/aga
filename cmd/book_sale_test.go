package cmd

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentSale leaves the documents of rec's send in the books, uncommitted, as a
// send that KSeF answered with status in env does
func sentSale(t *testing.T, r *repo.Repo, rec invoices.SaleRecord, status ksef.SubmissionStatus, env ksef.Environment) []byte {
	t.Helper()
	xml, err := fa3.Build(rec.Draft, time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC), "Agnieszka (aga) test")
	require.NoError(t, err)
	sub := ksef.Submission{Schema: ksef.SchemaSubmission, Environment: env, SellerNIP: rec.Draft.Seller.NIP,
		InvoiceNumber: rec.Number(), XMLSHA256: ksef.SHA256Hex(xml), Status: status}
	if status == ksef.StatusAccepted {
		at := time.Date(2026, 10, 6, 9, 1, 0, 0, time.UTC)
		sub.KSeFNumber, sub.AcceptedAt, sub.UPOFile = "5555555555-20261006-0A1B2C3D4E5F-01", &at, books.FileStem(rec.Number())+".upo.xml"
		require.NoError(t, r.WriteFile(books.DocumentPath(rec.Year(), rec.Number(), ".upo.xml"), []byte("<UPO/>\n")))
	}
	journal, err := json.MarshalIndent(sub, "", "  ")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.DocumentPath(rec.Year(), rec.Number(), ".xml"), xml))
	require.NoError(t, r.WriteFile(books.DocumentPath(rec.Year(), rec.Number(), ksef.SubmissionSuffix), journal))
	return xml
}

// draftBooks are setup books with the draft FV/2026/10/001
func draftBooks(t *testing.T, args ...string) (*repo.Repo, invoices.SaleRecord) {
	t.Helper()
	r := setupBooks(t)
	_, err := runNew(t, r, append([]string{"--client", "uab-example"}, args...)...)
	require.NoError(t, err)
	return r, loadSale(t, r, "FV/2026/10/001")
}

func TestBookSale(t *testing.T) {
	r, rec := draftBooks(t, "--item-rate", "1=8.5")
	ctx := context.Background()
	sentSale(t, r, rec, ksef.StatusAccepted, ksef.EnvProd)

	s, _, _ := testStreams("")
	require.NoError(t, bookSale(ctx, r, s, rec, "issue FV/2026/10/001", nil))
	assert.Equal(t, "invoice: issue FV/2026/10/001", lastCommitMessage(t, r))
	status, err := r.Status(ctx)
	require.NoError(t, err)
	assert.Empty(t, status, "the documents are committed with the booking")

	state, err := loadBooks(r)
	require.NoError(t, err)
	sale, ok := state.findSale("FV/2026/10/001")
	require.True(t, ok)
	assert.Equal(t, "FV-2026-10-001.xml", sale.Meta.SourceFile)
	require.NotNil(t, sale.Rates)
	assert.Equal(t, "0.085", sale.Rates.Items[0].Rate.String(), "the record's booking choice")
	ksefNumber := ""
	for _, k := range state.inputs.KSeF {
		if k.Invoice == "FV/2026/10/001" {
			ksefNumber = k.KSeFNumber
		}
	}
	assert.Equal(t, "5555555555-20261006-0A1B2C3D4E5F-01", ksefNumber)
	assert.True(t, r.Exists("documents/sales/2026/FV-2026-10-001.upo.xml"))
}

func TestCheckSaleBooking(t *testing.T) {
	r, rec := draftBooks(t, "--item-rate", "1=8.5")
	state, err := loadBooks(r)
	require.NoError(t, err)
	inv := rec.Draft.SaleInvoice()

	rates, err := checkSaleBooking(state, rec, inv)
	require.NoError(t, err)
	assert.Equal(t, "0.085", rates.Items[0].Rate.String())
	status, err := r.Status(context.Background())
	require.NoError(t, err)
	assert.Empty(t, status, "nothing is written")

	rec.Booking.ItemRates = map[string]string{"1": "13"}
	_, err = checkSaleBooking(state, rec, inv)
	assert.Error(t, err, "an unsupported rate")

	// a number the books have already
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/10/001", "2026-10-31", "100.00")), "--yes")
	require.Error(t, err, "books import refuses a number with a record")
	assert.Contains(t, err.Error(), "invoice FV/2026/10/001 is one aga issues; send and book it with aga invoice issue FV/2026/10/001")
}

func TestCheckSaleBooking_ClosedMonth(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	_, err = runNew(t, r, "--client", "uab-example", "--period", "2026-09", "--again")
	require.NoError(t, err)
	rec := loadSale(t, r, "FV/2026/10/001")

	state, err := loadBooks(r)
	require.NoError(t, err)
	_, err = checkSaleBooking(state, rec, rec.Draft.SaleInvoice())
	assert.ErrorContains(t, err, "2026-09 is closed: invoice FV/2026/10/001 for it would change what was filed")
}

func TestBookSale_Refusals(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")

	r, rec := draftBooks(t)
	sentSale(t, r, rec, ksef.StatusPending, ksef.EnvProd)
	assert.ErrorContains(t, bookSale(ctx, r, s, rec, "issue", nil), "is pending in KSeF, not accepted")

	r, rec = draftBooks(t)
	sentSale(t, r, rec, ksef.StatusAccepted, ksef.EnvTest)
	assert.ErrorContains(t, bookSale(ctx, r, s, rec, "issue", nil),
		"invoice FV/2026/10/001 was sent to the KSeF test environment, but these books use KSeF prod: an invoice from the KSeF test environment is no legal invoice (if these are trial books: aga ksef config --env test)")

	r, rec = draftBooks(t)
	storeKSeF(t, r, "test", &types.KSeFCredentials{Token: sendToken})
	sentSale(t, r, rec, ksef.StatusAccepted, ksef.EnvTest)
	require.NoError(t, bookSale(ctx, r, s, rec, "issue", nil), "trial books take it")

	r, rec = draftBooks(t)
	sentSale(t, r, rec, ksef.StatusAccepted, ksef.EnvProd)
	require.NoError(t, r.WriteFile(books.DocumentPath(rec.Year(), rec.Number(), ".xml"), []byte("<Faktura/>\n")))
	assert.Error(t, bookSale(ctx, r, s, rec, "issue", nil), "the XML changed after the send")

	r, rec = draftBooks(t)
	sentSale(t, r, rec, ksef.StatusAccepted, ksef.EnvProd)
	require.NoError(t, r.WriteFile("notes.txt", []byte("x")))
	var dirty *repo.DirtyError
	require.ErrorAs(t, bookSale(ctx, r, s, rec, "issue", nil), &dirty)
	assert.Equal(t, []string{"notes.txt"}, dirty.Paths, "only the invoice's own documents may be uncommitted")
}

func TestOwnDocuments(t *testing.T) {
	_, rec := draftBooks(t)
	own := ownDocuments(rec)
	for _, p := range []string{
		"documents/sales/2026/FV-2026-10-001.xml", "documents/sales/2026/FV-2026-10-001.ksef.json",
		"documents/sales/2026/FV-2026-10-001.upo.xml", "documents/sales/2026/.FV-2026-10-001.ksef.json.12345",
		".gitattributes",
	} {
		assert.True(t, own(p), p)
	}
	for _, p := range []string{
		"documents/sales/2026/FV-2026-10-0010.xml", "documents/sales/2025/FV-2026-10-001.xml",
		"inputs/sales/2026/FV-2026-10-001.json", "notes.txt",
	} {
		assert.False(t, own(p), p)
	}
}

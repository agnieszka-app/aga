package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	purchaseKSeF  = "1234563218-20261003-0A1B2C3D4E5F-01"
	purchaseID    = "biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026"
	elsewhereKSeF = "5555555555-20261005-5FDCC580000A-A4"
)

func purchaseFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../internal/fa3/testdata/purchase-two-rates.xml")
	require.NoError(t, err)
	return data
}

// seedPurchase puts a purchase with xml into the fake, accepted on the 3rd
func seedPurchase(f *fake.Server, ksefNumber, number string, xml []byte) {
	f.AddPurchase(fake.Purchase{KSeFNumber: ksefNumber, InvoiceNumber: number, SellerNIP: "1234563218",
		SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN", IssueDate: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC),
		Invoicing: time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC), Net: "816.66", VAT: "161.33", Gross: "977.99", XML: xml})
}

// elsewhereSaleXML is the inFakt invoice of the fa3 tests as 123/092026/5
// for 5000 EUR to LT123456789: the sale seedElsewhereSale puts in KSeF
func elsewhereSaleXML(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(infaktXML)
	require.NoError(t, err)
	xml := strings.Replace(string(data), "<tns:P_2>001/092026/1</tns:P_2>", "<tns:P_2>123/092026/5</tns:P_2>", 1)
	xml = strings.Replace(xml, "<tns:NrVatUE>123456789012</tns:NrVatUE>", "<tns:NrVatUE>123456789</tns:NrVatUE>", 1)
	return []byte(strings.ReplaceAll(xml, ">8000<", ">5000<"))
}

func seedElsewhereSale(t *testing.T, f *fake.Server) {
	f.AddSale(fake.Sale{KSeFNumber: elsewhereKSeF, InvoiceNumber: "123/092026/5", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "5000.00", Gross: "5000.00", XML: elsewhereSaleXML(t)})
}

func runFetch(t *testing.T, r *repo.Repo, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceFetchOptions{}
	parseOpts(t, o, args...)
	require.NoError(t, o.parse())
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), errOut.String(), err
}

func TestInvoiceFetch(t *testing.T) {
	r, f := issueBooks(t, "prod")
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))
	seedElsewhereSale(t, f)

	out, _, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Equal(t, "invoice: fetch 2 invoices", lastCommitMessage(t, r))
	assert.Contains(t, out, "purchase FV/0412/09/2026 from Biuro Rachunkowe Sp. z o.o., 977.99 PLN: book it with aga invoice book "+purchaseID)
	assert.Contains(t, out, "sale 123/092026/5 to UAB Example, 5000.00 EUR, issued elsewhere: book it with aga invoice book 123/092026/5")
	assert.NotContains(t, out, "one by one", "one purchase has its own command")
	requireClean(t, r)

	xml, err := r.ReadFile("documents/purchases/2026/" + purchaseID + ".xml")
	require.NoError(t, err)
	assert.Equal(t, purchaseFixture(t), xml, "byte for byte")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.Purchases, 1)
	p := recs.Purchases[0]
	assert.Equal(t, invoices.PurchaseRecord{Schema: invoices.SchemaPurchase, KSeFNumber: purchaseKSeF, Environment: "prod",
		XMLSHA256: ksef.SHA256Hex(xml), Supplier: invoices.RecordParty{Name: "Biuro Rachunkowe Sp. z o.o.", NIP: "1234563218"},
		Number: "FV/0412/09/2026", IssueDate: books.NewDate(2026, 10, 2), Gross: p.Gross, Currency: "PLN"}, p)
	assert.Equal(t, "977.99", p.Gross.StringFixed(2))
	require.Len(t, recs.KSeFSales, 1)
	k := recs.KSeFSales[0]
	assert.Equal(t, "LT123456789", k.Buyer.Identifier)
	assert.Equal(t, books.NewDate(2026, 10, 5), k.IssueDate)
	sale, err := r.ReadFile("documents/sales/2026/123-092026-5.xml")
	require.NoError(t, err)
	assert.Equal(t, elsewhereSaleXML(t), sale, "byte for byte")
	assert.Equal(t, ksef.SHA256Hex(sale), k.XMLSHA256)
	require.NotNil(t, k.ServiceEnd)
	assert.Equal(t, "2026-09-30", k.ServiceEnd.String())
	requireVerified(t, r)

	// a second fetch finds nothing new
	before := head(t, r)
	out, _, err = runFetch(t, r)
	require.NoError(t, err)
	assert.Equal(t, "Nothing new in KSeF from 2026-10-01 to 2026-10-06.\n", out, "books with no open month yet: this month")
	assert.Equal(t, before, head(t, r))
	assert.Equal(t, 2, f.Downloads(), "the purchase and the sale, once each")
}

func TestInvoiceFetch_CannotBook(t *testing.T) {
	r, f := issueBooks(t, "prod")
	zal := strings.Replace(string(purchaseFixture(t)), "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>ZAL</RodzajFaktury>", 1)
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", []byte(zal))
	out, _, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "purchase FV/0412/09/2026 from Biuro Rachunkowe Sp. z o.o. cannot be booked by aga: it is a ZAL invoice")
	assert.Contains(t, out, "aga invoice skip "+purchaseID+" --reason")
	assert.Equal(t, "invoice: fetch 1 invoice", lastCommitMessage(t, r))
}

func TestInvoiceFetch_ReceivedLaterThanIssued(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.AddPurchase(fake.Purchase{KSeFNumber: purchaseKSeF, InvoiceNumber: "FV/0412/09/2026", SellerNIP: "1234563218",
		SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN", IssueDate: time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC),
		Invoicing: time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC), Gross: "977.99", XML: purchaseFixture(t)})
	out, _, err := runFetch(t, r, "--from", "2026-10-01")
	require.NoError(t, err)
	assert.Contains(t, out, "purchase FV/0412/09/2026", "found by the date KSeF accepted it, not its issue date")
}

func TestInvoiceFetch_KnownPurchases(t *testing.T) {
	r, f := issueBooks(t, "prod")
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))

	// imported before from its own JSON, with the KSeF number
	p, err := fa3.ReadPurchase(purchaseFixture(t), purchaseKSeF, "biuro.xml")
	require.NoError(t, err)
	data, err := books.MarshalDocument(p)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "biuro.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	_, err = runImportPurchase(t, r, "", path, "--yes")
	require.NoError(t, err)

	out, _, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing new in KSeF")
	assert.Zero(t, f.Downloads())
}

func TestInvoiceFetch_PendingSendOnTheSellerSide(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.InvoicePolls = 1000
	_, _, err := runIssue(t, r, "", "--yes", "--wait", "5s")
	require.ErrorIs(t, err, ksef.ErrPending)
	f.FinishProcessing()

	// the fake accepts on its own clock, the end of October
	out, _, err := runFetch(t, r, "--from", "2026-10-01", "--to", "2026-11-30")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing new in KSeF", "aga's own invoice gets no record of a sale issued elsewhere")
	assert.Contains(t, out, "invoice FV/2026/10/001 is in KSeF now (")
	assert.Contains(t, out, "finish its send with aga invoice issue FV/2026/10/001")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	assert.Empty(t, recs.KSeFSales)
}

func TestInvoiceFetch_Failures(t *testing.T) {
	r, f := issueBooks(t, "prod")
	fixture := purchaseFixture(t)
	for i := 1; i <= 3; i++ {
		number := "FV/0412/09/202" + string(rune('0'+i))
		xml := strings.Replace(string(fixture), "<P_2>FV/0412/09/2026</P_2>", "<P_2>"+number+"</P_2>", 1)
		seedPurchase(f, "1234563218-20261003-0A1B2C3D4E5F-0"+string(rune('0'+i)), number, []byte(xml))
	}
	f.DownloadsBefore429 = 2
	_, _, err := runFetch(t, r)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "KSeF asks to slow down (HTTP 429): the 2 invoices that came in are committed")
	assert.Equal(t, "invoice: fetch 2 invoices", lastCommitMessage(t, r))
	requireClean(t, r)
	requireVerified(t, r)

	f.DownloadsBefore429 = 0
	_, _, err = runFetch(t, r)
	require.NoError(t, err)
	assert.Equal(t, "invoice: fetch 1 invoice", lastCommitMessage(t, r), "the rest")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	assert.Len(t, recs.Purchases, 3)
}

func TestInvoiceFetch_Refusals(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.AddPurchase(fake.Purchase{KSeFNumber: purchaseKSeF, InvoiceNumber: "FV/0412/09/2026", SellerNIP: "1234563218",
		SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN", IssueDate: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC),
		XML: purchaseFixture(t), Hash: "bm90IHRoZSBoYXNo"})
	out, errOut, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, errOut, "purchase FV/0412/09/2026 ("+purchaseKSeF+") is not stored")
	assert.Contains(t, out, "Nothing new in KSeF")

	setKSeFCredentials(t, "test")
	_, _, err = runFetch(t, r)
	assert.NoError(t, err, "trial books fetch from the test environment")
	setKSeFCredentials(t, "prod")
	require.NoError(t, r.WriteFile("notes.txt", []byte("x")))
	_, _, err = runFetch(t, r)
	var dirty *repo.DirtyError
	assert.ErrorAs(t, err, &dirty)
}

// a sale's XML that does not match KSeF's hash is not stored: the record
// keeps the sale, and the next fetch downloads the XML
func TestInvoiceFetch_SaleHashMismatch(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.AddSale(fake.Sale{KSeFNumber: elsewhereKSeF, InvoiceNumber: "123/092026/5", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "5000.00", Gross: "5000.00",
		XML: elsewhereSaleXML(t), Hash: "AAAA"})
	out, errOut, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, errOut, "the XML of sale 123/092026/5 ("+elsewhereKSeF+") is not stored")
	assert.Contains(t, out, "sale 123/092026/5 to UAB Example, 5000.00 EUR, issued elsewhere: its XML is not stored yet; the next aga invoice fetch downloads it")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.KSeFSales, 1)
	assert.False(t, recs.KSeFSales[0].HasXML())
	requireVerified(t, r)
}

// a record from before fetch downloaded sales gets its XML on the next fetch,
// also when its sale is outside the window fetch lists
func TestInvoiceFetch_BackfillsSaleXML(t *testing.T) {
	r, f := issueBooks(t, "prod")
	addKSeFSale(t, r, "123/092026/5", "2026-10-05") // an older fetch kept it without XML
	f.AddSale(fake.Sale{KSeFNumber: elsewhereKSeF, InvoiceNumber: "123/092026/5", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "5000.00", Gross: "5000.00", XML: elsewhereSaleXML(t)})

	out, _, err := runFetch(t, r, "--from", "2026-10-06", "--to", "2026-10-06")
	require.NoError(t, err)
	assert.Contains(t, out, "sale 123/092026/5 to UAB Example, 5000.00 EUR, issued elsewhere: book it with aga invoice book 123/092026/5")
	assert.Equal(t, "invoice: fetch 1 invoice", lastCommitMessage(t, r))
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.KSeFSales, 1)
	assert.True(t, recs.KSeFSales[0].HasXML())
	assert.True(t, r.Exists("documents/sales/2026/123-092026-5.xml"))
	requireVerified(t, r)

	before := head(t, r)
	out, _, err = runFetch(t, r, "--from", "2026-10-06", "--to", "2026-10-06")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing new in KSeF")
	assert.Equal(t, before, head(t, r))

	// a skipped or booked record is not downloaded
	r, f = issueBooks(t, "prod")
	addKSeFSale(t, r, "123/092026/5", "2026-10-05")
	require.NoError(t, runSkip(t, r, "123/092026/5", "--reason", "a test invoice"))
	f.AddSale(fake.Sale{KSeFNumber: elsewhereKSeF, InvoiceNumber: "123/092026/5", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "5000.00", Gross: "5000.00", XML: elsewhereSaleXML(t)})
	_, _, err = runFetch(t, r, "--from", "2026-10-06", "--to", "2026-10-06")
	require.NoError(t, err)
	assert.Equal(t, 0, f.Downloads())
}

func TestInvoiceFetch_SaleCannotBook(t *testing.T) {
	r, f := issueBooks(t, "prod")
	tests := []struct{ old, new, want string }{
		{"<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>",
			"cannot be booked by aga from its XML: Fa/FaWiersz/GTU: it carries a JPK_V7M marker"},
		{"<tns:RodzajFaktury>VAT</tns:RodzajFaktury>", "<tns:RodzajFaktury>KOR</tns:RodzajFaktury>",
			"leave it out with aga invoice skip 123/092026/5"},
	}
	xml := strings.Replace(string(elsewhereSaleXML(t)), tests[0].old, tests[0].new, 1)
	f.AddSale(fake.Sale{KSeFNumber: elsewhereKSeF, InvoiceNumber: "123/092026/5", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "5000.00", Gross: "5000.00", XML: []byte(xml)})
	out, _, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, tests[0].want)
	assert.Contains(t, out, "file the JPK_V7M of its month from another program")
	assert.True(t, r.Exists("documents/sales/2026/123-092026-5.xml"), "the legal XML is kept anyway")

	r, f = issueBooks(t, "prod")
	xml = strings.Replace(string(elsewhereSaleXML(t)), tests[1].old, tests[1].new, 1)
	f.AddSale(fake.Sale{KSeFNumber: elsewhereKSeF, InvoiceNumber: "123/092026/5", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "5000.00", Gross: "5000.00", XML: []byte(xml)})
	out, _, err = runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "corrections of invoices issued elsewhere are not in phase 1")
	assert.Contains(t, out, tests[1].want)
}

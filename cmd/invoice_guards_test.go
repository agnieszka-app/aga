package cmd

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addKSeFSale writes the record of a sale issued elsewhere on issued
func addKSeFSale(t *testing.T, r *repo.Repo, number, issued string) {
	t.Helper()
	data, err := os.ReadFile("../schemas/examples/ksef-sale.json")
	require.NoError(t, err)
	doc := strings.Replace(string(data), `"123/092026/5"`, `"`+number+`"`, 1)
	doc = strings.Replace(doc, `"2026-10-05"`, `"`+issued+`"`, 1)
	d, err := books.ParseDate(issued)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(invoices.KSeFSalePath(d.Time().Year(), number), []byte(doc)))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "fetched "+number, ""))
}

func TestPeriodClose_SalesIssuedElsewhere(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	addKSeFSale(t, r, "123/092026/5", "2026-10-05")
	addKSeFSale(t, r, "123/102026/1", "2026-10-20") // after September's invoicing deadline

	err := closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "invoice 123/092026/5, issued elsewhere on 2026-10-05, is in KSeF and not in the books: download its XML with aga invoice fetch and book it with aga invoice book 123/092026/5")
	assert.Contains(t, err.Error(), "aga invoice skip 123/092026/5")
	assert.NotContains(t, err.Error(), "123/102026/1")

	require.NoError(t, runSkip(t, r, "123/092026/5", "--reason", "issued for another business"))
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
}

// the close names the way the sale's XML leaves: invoice book, or the PDF
func TestPeriodClose_FetchedSalesIssuedElsewhere(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")
	r := septemberBooks(t)
	storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
	err := closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "invoice 001/092026/1, issued elsewhere on 2026-10-05, is in KSeF and not in the books: book it with aga invoice book 001/092026/1, or skip it")

	r = septemberBooks(t)
	storeFetchedSale(t, r, "001/092026/1", strings.Replace(infaktSale(t), "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>", 1))
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose, "a refused sale still waits for the books")
	assert.Contains(t, err.Error(), "aga cannot book it from its XML: Fa/FaWiersz/GTU: it carries a JPK_V7M marker")
	assert.Contains(t, err.Error(), "file the JPK_V7M of its month from another program")
}

// a sale aga cannot book from its XML waits among the sales issued
// elsewhere, not among the purchases
func TestNext_RefusedSaleIssuedElsewhere(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	storeFetchedSale(t, r, "001/092026/1", strings.Replace(infaktSale(t), "<tns:KodUE>LT</tns:KodUE>", "<tns:KodUE>XI</tns:KodUE>", 1))
	out := runNext(t)
	assert.Contains(t, out, "Book the sales issued elsewhere\n   001/092026/1 UAB Example: cannot be booked, 8000.00 EUR (")
	assert.Contains(t, out, "$ aga books import <invoice.json> --ksef-number "+infaktKSeF)
	assert.NotContains(t, out, "Book or skip the purchases fetched from KSeF")
}

func TestPeriodClose_PurchasesDoNotBlock(t *testing.T) {
	r := septemberBooks(t)
	data, err := os.ReadFile("../schemas/examples/invoice-purchase.json")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(invoices.PurchasePath(2026, purchaseID), data))
	require.NoError(t, r.WriteFile("documents/purchases/2026/"+purchaseID+".xml", []byte("<Faktura/>\n")))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "fetched", ""))
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(context.Background(), r, "2026-09", s), "a deduction may come later")
}

func TestPeriodClose_SendsOfTheMonth(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.InvoicePolls = 1000
	_, _, err := runIssue(t, r, "", "--yes", "--wait", "5s")
	require.ErrorIs(t, err, ksef.ErrPending)

	old := booksToday
	booksToday = func() books.Date { return books.NewDate(2026, 11, 5) }
	t.Cleanup(func() { booksToday = old })
	s, _, _ := testStreams("")
	err = closeBooksPeriod(context.Background(), r, "2026-10", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "invoice FV/2026/10/001 for 2026-10 is pending in KSeF and not in the books: aga invoice issue FV/2026/10/001")

	f.FinishProcessing()
	_, _, err = runIssue(t, r, "")
	require.NoError(t, err)
	err = closeBooksPeriod(context.Background(), r, "2026-10", s)
	if err != nil {
		assert.NotContains(t, err.Error(), "not in the books", "booked: only the books' own checks are left")
	}
}

func TestNext_InvoiceSteps(t *testing.T) {
	listBooks(t) // aga next finds them through AGA_BOOKS_DIR
	out := runNext(t)
	assert.Contains(t, out, "Issue the drafts\n")
	assert.Contains(t, out, "$ aga invoice issue FV/2026/10/002\n   Arguments:\n     <number>  number of the invoice to send, as invoice new printed it")
	assert.Contains(t, out, "Book or skip the purchases fetched from KSeF\n")
	assert.Contains(t, out, "$ aga invoice book "+purchaseID+"\n   Arguments:\n     <number|id>  the invoice: a sale's number, or a purchase's id")
	assert.Contains(t, out, "Book the sales issued elsewhere\n")
	assert.Contains(t, out, "123/092026/5 UAB Example: in KSeF, issued elsewhere, 5000.00 EUR\n   $ aga invoice book 123/092026/5\n")
	assert.NotContains(t, out, "Finish the sends to KSeF")
}

func TestNext_SendToFinish(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.InvoicePolls = 1000
	_, _, err := runIssue(t, r, "", "--yes", "--wait", "5s")
	require.ErrorIs(t, err, ksef.ErrPending)
	out := runNext(t)
	assert.Contains(t, out, "Finish the sends to KSeF\n")
	assert.Contains(t, out, "FV/2026/10/001 UAB Example: pending in KSeF")
	assert.NotContains(t, out, "Issue the drafts")
}

// nextAt runs aga next on day
func nextAt(t *testing.T, y int, m time.Month, d int) string {
	t.Helper()
	booksToday = func() books.Date { return books.NewDate(y, m, d) }
	return runNext(t)
}

func TestNext_ClientInvoices(t *testing.T) {
	r := setupBooks(t)
	setKSeFCredentials(t, "prod")
	c, err := invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)

	out := nextAt(t, 2026, 10, 6)
	assert.Contains(t, out, "\n1. Issue your clients' invoices\n   uab-example ("+c.VATID+"): its first invoice\n\n"+
		"   a) issue them through aga\n"+
		"   $ aga invoice new --client uab-example\n"+
		"   $ aga invoice issue <number>   # the number invoice new printed\n"+
		"   Arguments:\n"+
		"     --client  id of the client, as invoice client list shows it; the draft starts from its items\n"+
		"     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)\n\n"+
		"   b) or import one issued elsewhere, from its PDF\n"+
		"   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes\n"+
		"   $ aga books fx-fetch   # the NBP rate the invoice needs\n"+
		"   Arguments:\n"+
		"     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin\n")
	assert.NotContains(t, out, "first invoice\n   no invoices yet", "with a profile the clients' step replaces the books' first-invoice step")

	// a draft for September: the drafts step covers it, October is due from its last 7 days
	_, err = runNew(t, r, "--client", "uab-example", "--period", "2026-09", "--issue-date", "2026-10-02")
	require.NoError(t, err)
	out = nextAt(t, 2026, 10, 24)
	assert.Contains(t, out, "Issue the drafts\n")
	assert.NotContains(t, out, "Issue your clients' invoices")
	out = nextAt(t, 2026, 10, 25)
	assert.Contains(t, out, "Issue your clients' invoices\n   uab-example ("+c.VATID+") for 2026-10: due by 2026-11-15\n")
	out = nextAt(t, 2026, 11, 16)
	assert.Contains(t, out, "   uab-example ("+c.VATID+") for 2026-10: late, it was due by 2026-11-15\n")
	out = nextAt(t, 2026, 12, 1)
	assert.NotContains(t, out, "Issue your clients' invoices", "paused after November")

	// a client never invoiced comes after the earlier month
	_, err = runClientAdd(t, r, "--name", "Acme GmbH", "--vat-id", "DE123456789", "--address-line1", "Hauptstr. 1, 10115 Berlin",
		"--item-name", "Consulting", "--item-price", "1000")
	require.NoError(t, err)
	out = nextAt(t, 2026, 11, 20)
	assert.Contains(t, out, "Issue your clients' invoices\n"+
		"   uab-example ("+c.VATID+") for 2026-10: late, it was due by 2026-11-15\n"+
		"   acme-gmbh (DE123456789): its first invoice\n\n"+
		"   a) issue them through aga\n"+
		"   $ aga invoice new --client uab-example\n"+
		"   $ aga invoice new --client acme-gmbh\n")
}

func TestNext_ClientInvoicesNeedAProfile(t *testing.T) {
	newTestBooks(t)
	setKSeFCredentials(t, "prod")
	assert.NotContains(t, runNext(t), "Issue your clients' invoices")
}

func TestNext_BrokenClient(t *testing.T) {
	r := setupBooks(t)
	require.NoError(t, r.WriteFile("invoices/clients/broken.json", []byte("junk")))
	_, err := r.Commit(context.Background(), "a broken client")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	assert.ErrorContains(t, printNext(context.Background(), s), "invoices/clients/broken.json")
}

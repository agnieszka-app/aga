package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runSkipOut(t *testing.T, r *repo.Repo, arg, input string, args ...string) (string, error) {
	t.Helper()
	o := &invoiceSkipOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams(input)
	err := o.run(context.Background(), r, arg, s)
	return out.String(), err
}

// otherSupplierDoc is a purchase outside KSeF from another supplier with the
// number of the fixture
const otherSupplierDoc = `{"schema":"domestic-purchase/v1","number":"FV/0412/09/2026","issue_date":"2026-10-01",
  "currency":"PLN","supplier":{"name":"Sklep Testowy","nip":"9876543210"},
  "lines":[{"name":"Papier","net":"100.00","vat_rate":"23","vat":"23.00"}],
  "net_total":"100.00","vat_total":"23.00","gross_total":"123.00",
  "source":{"file":"FV.pdf","sha256":"` + "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd" + `"}}`

// skipRecord is the record of the fixture's purchase
func skipRecord(t *testing.T, r *repo.Repo) invoices.PurchaseRecord {
	t.Helper()
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	p, err := findPurchaseRecord(recs, purchaseID)
	require.NoError(t, err)
	return p
}

// booking is the purchase stored as id, if the books have it
func booking(t *testing.T, r *repo.Repo, id string) (books.StoredDomesticPurchase, bool) {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	for _, p := range state.inputs.DomesticPurchases {
		if p.Invoice.ID() == id {
			return p, true
		}
	}
	return books.StoredDomesticPurchase{}, false
}

// purchasePayments are the payments recorded with books pay for the
// purchases of supplier
func purchasePayments(t *testing.T, r *repo.Repo, supplier string) []books.Payment {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	var out []books.Payment
	for _, pay := range state.inputs.Payments {
		if pay.Document == books.DocumentPurchase && pay.Supplier == books.Slug(supplier) {
			out = append(out, pay)
		}
	}
	return out
}

func TestInvoiceSkip_Replace(t *testing.T) {
	r := fetchedBooks(t, unpaidFixture(t))
	_, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/0412/09/2026", "--date", "2026-10-03", "--amount", "977.99", "--supplier", "Biuro Rachunkowe Sp. z o.o."))
	_, err = runImportPurchase(t, r, "", writeInvoice(t, otherSupplierDoc), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/0412/09/2026", "--date", "2026-10-04", "--amount", "123.00", "--supplier", "Sklep Testowy"))

	out, err := runSkipOut(t, r, purchaseID, "y\n", "--replace", "--reason", "private after all")
	require.NoError(t, err)
	assert.Contains(t, out, "Purchase:  FV/0412/09/2026 from Biuro Rachunkowe Sp. z o.o., deducting 161.33 PLN\n")
	assert.Contains(t, out, "Payment:   977.99 PLN on 2026-10-03, removed with it\n")
	assert.NotContains(t, out, "123.00 PLN on 2026-10-04", "another supplier's payment of the same number")
	assert.Contains(t, out, "aga revert <change> brings the booking and the payments back")
	assert.Equal(t, "invoice: skip "+purchaseID+" replacing its booking\n\nReason: private after all", lastCommitMessage(t, r))
	requireClean(t, r)

	_, booked := booking(t, r, purchaseID)
	assert.False(t, booked)
	assert.Empty(t, purchasePayments(t, r, "Biuro Rachunkowe Sp. z o.o."))
	assert.Len(t, purchasePayments(t, r, "Sklep Testowy"), 1, "kept")
	_, other := booking(t, r, books.PurchaseID(books.Slug("Sklep Testowy"), "FV/0412/09/2026"))
	assert.True(t, other)
	rec := skipRecord(t, r)
	require.NotNil(t, rec.Skip)
	assert.Equal(t, "private after all", rec.Skip.Reason)
	assert.True(t, r.Exists(books.PurchaseDocumentPath(2026, purchaseID)), "its XML stays")
	requireVerified(t, r)
	history, err := r.History(context.Background())
	require.NoError(t, err)
	skipChange := history[0].Short

	// --undo takes the skip back, and names the change that brings the
	// booking and the payment back
	out, err = runSkipOut(t, r, purchaseID, "", "--undo")
	require.NoError(t, err)
	assert.Contains(t, out, "The booking and the payments the skip took out (change "+skipChange+") do not come back; book it again with aga invoice book "+purchaseID+", or bring them back with aga revert "+skipChange+".\n")
	assert.Nil(t, skipRecord(t, r).Skip)
	_, booked = booking(t, r, purchaseID)
	assert.False(t, booked)

	_, err = runRevert(t, r, skipChange, "", "--yes")
	require.NoError(t, err)
	_, booked = booking(t, r, purchaseID)
	assert.True(t, booked, "aga revert brings the booking back")
	assert.Len(t, purchasePayments(t, r, "Biuro Rachunkowe Sp. z o.o."), 1, "and the payment")
	assert.Nil(t, skipRecord(t, r).Skip)
	requireVerified(t, r)

	// a skip without a booking taken out says nothing on --undo
	require.NoError(t, runSkip(t, r, "123/092026/5", "--reason", "x"))
	out, err = runSkipOut(t, r, "123/092026/5", "", "--undo")
	require.NoError(t, err)
	assert.NotContains(t, out, "do not come back")
}

// a purchase on the supplier's cash method skipped with its booking, taken
// back and booked again deducts nothing until it is paid again
func TestInvoiceSkip_ReplaceCashMethod(t *testing.T) {
	r := fetchedBooks(t, strings.Replace(unpaidFixture(t), "<P_16>2</P_16>", "<P_16>1</P_16>", 1))
	_, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/0412/09/2026", "--date", "2026-10-03", "--amount", "977.99"))
	portions := func() []books.DeductionPortion {
		state, err := loadBooks(r)
		require.NoError(t, err)
		for _, d := range state.ledger.DomesticPurchases {
			if d.ID == purchaseID {
				return d.Portions
			}
		}
		t.Fatal("the purchase is not in the books")
		return nil
	}
	require.NotEmpty(t, portions(), "deducted as paid")

	_, err = runSkipOut(t, r, purchaseID, "", "--replace", "--yes", "--reason", "booked twice")
	require.NoError(t, err)
	require.NoError(t, runSkip(t, r, purchaseID, "--undo"))
	out, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "as paid (cash method)")
	assert.Empty(t, portions(), "nothing deducted until it is paid again")
}

func TestInvoiceSkip_ReplaceRefusals(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	_, err := runSkipOut(t, r, purchaseID, "", "--replace", "--reason", "x")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" is not in the books; skip it without --replace")
	_, err = runSkipOut(t, r, purchaseID, "", "--replace")
	assert.ErrorContains(t, err, "--replace needs --reason")
	_, err = runSkipOut(t, r, purchaseID, "", "--replace", "--undo")
	assert.ErrorContains(t, err, "--replace and --undo do not go together")
	_, err = runSkipOut(t, r, "123/092026/5", "", "--replace", "--reason", "x")
	assert.ErrorContains(t, err, "--replace is for a purchase in the books; 123/092026/5 is a sale")

	_, err = runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	booked := head(t, r)
	assert.ErrorContains(t, runSkip(t, r, purchaseID, "--reason", "x"),
		"purchase "+purchaseID+" is in the books; to take it out of them: aga invoice skip "+purchaseID+" --replace --reason")
	_, err = runSkipOut(t, r, purchaseID, "n\n", "--replace", "--reason", "x")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" stays in the books")
	assert.Equal(t, booked, head(t, r), "nothing committed")
	requireClean(t, r)

	correction := `{"schema":"domestic-purchase/v1","number":"KOR/1","issue_date":"2026-10-12",
  "corrects":{"number":"FV/0412/09/2026","issue_date":"2026-10-02"},
  "currency":"PLN","supplier":{"name":"Biuro Rachunkowe Sp. z o.o.","nip":"1234563218"},
  "lines":[{"name":"Prowadzenie księgowości","net":"-100.00","vat_rate":"23","vat":"-23.00"}],
  "net_total":"-100.00","vat_total":"-23.00","gross_total":"-123.00",
  "source":{"file":"KOR.pdf","sha256":"` + strings.Repeat("f", 64) + `"}}`
	_, err = runImportPurchase(t, r, "", writeInvoice(t, correction), "--yes")
	require.NoError(t, err)
	_, err = runSkipOut(t, r, purchaseID, "", "--replace", "--yes", "--reason", "x")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" is corrected by KOR/1 in the books, which would then correct nothing; take the correction out first (aga revert of its import)")
	_, still := booking(t, r, purchaseID)
	assert.True(t, still)
}

// the booking of a fetched purchase imported with its lines split, under
// another supplier name, is the one taken out, by its own path
func TestInvoiceSkip_ReplaceSplitLineImport(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	split := `{"schema":"domestic-purchase/v1","number":"FV/0412/09/2026","issue_date":"2026-10-02","sale_date":"2026-09-30",
  "ksef_number":"` + purchaseKSeF + `","currency":"PLN","supplier":{"name":"Biuro Rachunkowe","nip":"1234563218"},
  "lines":[{"name":"Księgowość","net":"333.33","vat_rate":"23","vat":"76.66"},{"name":"Kadry","net":"333.33","vat_rate":"23","vat":"76.67","deduction":"half"},
    {"name":"Książka","net":"100.00","vat_rate":"8","vat":"8.00"},{"name":"Szkolenie","net":"50.00","vat_rate":"zw","vat":"0.00"}],
  "net_total":"816.66","vat_total":"161.33","gross_total":"977.99",
  "source":{"file":"FV.pdf","sha256":"` + strings.Repeat("e", 64) + `"}}`
	_, err := runImportPurchase(t, r, "", writeInvoice(t, split), "--yes")
	require.NoError(t, err)
	splitID := books.PurchaseID(books.Slug("Biuro Rachunkowe"), "FV/0412/09/2026")
	stored, ok := booking(t, r, splitID)
	require.True(t, ok)

	_, err = runSkipOut(t, r, purchaseID, "", "--replace", "--yes", "--reason", "not for the business")
	require.NoError(t, err)
	assert.False(t, r.Exists(stored.Path))
	_, ok = booking(t, r, splitID)
	assert.False(t, ok)
	require.NotNil(t, skipRecord(t, r).Skip)
	requireVerified(t, r)
}

// septemberKSeF is the KSeF number of the purchase septemberFetched fetches
const septemberKSeF = "1234563218-20260922-0A1B2C3D4E5F-01"

// septemberFetched are books with the purchase of the fixture issued and
// received in September, fetched from KSeF and booked, and September filed
// and closed, with October open
func septemberFetched(t *testing.T) *repo.Repo {
	t.Helper()
	ctx := context.Background()
	r := newTestBooksWith(t, append([]string{"--from", "2026-01", "--vat-method", "accrual"}, jpkFlags...)...)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", v7mKSeF)
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))

	f := withFakeKSeF(t, "prod")
	xml := strings.NewReplacer("2026-10-02", "2026-09-20", "<P_6>2026-09-30</P_6>", "<P_6>2026-09-15</P_6>").Replace(unpaidFixture(t))
	f.AddPurchase(fake.Purchase{KSeFNumber: septemberKSeF, InvoiceNumber: "FV/0412/09/2026", SellerNIP: "1234563218",
		SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN", IssueDate: time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC),
		Invoicing: time.Date(2026, 9, 22, 9, 0, 0, 0, time.UTC), Net: "816.66", VAT: "161.33", Gross: "977.99", XML: []byte(xml)})
	_, _, err = runFetch(t, r, "--from", "2026-09-01")
	require.NoError(t, err)
	out, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	require.Contains(t, out, "Deduction: 161.33 PLN in 2026-09\n")

	v7mSettings(t, r, true)
	_, err = runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	return r
}

func TestInvoiceBookAndSkip_ReplaceClosedMonth(t *testing.T) {
	r := septemberFetched(t)
	closed := head(t, r)

	out, err := runBook(t, r, purchaseID, "N\n", "--replace", "--reason", "line 1 half", "--line", "1=half")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" stays as it is booked")
	assert.Contains(t, out, "This changes a closed month:\n")
	assert.Contains(t, out, "purchase "+purchaseID+" in 2026-09: closed with deduction 161.33 PLN, the inputs now give 123.00 PLN")

	out, err = runSkipOut(t, r, purchaseID, "n\n", "--replace", "--reason", "private")
	assert.ErrorContains(t, err, "stays in the books")
	assert.Contains(t, out, "This changes a closed month:\n")
	assert.Contains(t, out, "purchase "+purchaseID+" in 2026-09: closed with deduction 161.33 PLN, the inputs now give 0.00 PLN")
	assert.Equal(t, closed, head(t, r), "nothing committed")
}

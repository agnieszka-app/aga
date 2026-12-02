package cmd

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unpaidFixture is the purchase fixture without the payment printed on it,
// so that books pay records its payments
func unpaidFixture(t *testing.T) string {
	t.Helper()
	xml := string(purchaseFixture(t))
	start, end := strings.Index(xml, "<Platnosc>"), strings.Index(xml, "</Platnosc>")
	require.True(t, start > 0 && end > start)
	return xml[:start] + xml[end+len("</Platnosc>"):]
}

func TestInvoiceBook_Replace(t *testing.T) {
	r := fetchedBooks(t, unpaidFixture(t))
	_, err := runBook(t, r, purchaseID, "", "--yes", "--line", "1=half", "--deduct-in", "2026-11")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/0412/09/2026", "--date", "2026-10-03", "--amount", "977.99"))

	out, err := runBook(t, r, purchaseID, "2=none 1=asset\ny\n", "--replace", "--reason", "line 2 is private")
	require.NoError(t, err)
	assert.Contains(t, out, "  1. Prowadzenie księgowości, wrzesień 2026: net 333.33, VAT 76.66 at 23, half deducted (as booked), fixed asset (chosen), was not a fixed asset\n")
	assert.Contains(t, out, "  2. Kadry i płace, wrzesień 2026: net 333.33, VAT 76.67 at 23, not deducted (chosen), was deducted in full\n")
	assert.Contains(t, out, "  3. Książka \"Ryczałt 2026\": net 100.00, VAT 8.00 at 8, deducted in full (as booked)\n")
	assert.Contains(t, out, "Booked:    123.00 PLN deducted\n")
	assert.Contains(t, out, "Deduction: 46.33 PLN in 2026-11\n", "deduct_in kept as booked")
	assert.Equal(t, "invoice: book "+purchaseID+" again\n\nReason: line 2 is private", lastCommitMessage(t, r))
	requireClean(t, r)

	p := bookedPurchase(t, r)
	assert.Equal(t, books.DeductHalf, p.Lines[0].Deduct())
	assert.True(t, p.Lines[0].FixedAsset)
	assert.Equal(t, books.DeductNone, p.Lines[1].Deduct())
	require.NotNil(t, p.DeductIn)
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Len(t, state.inputs.DomesticPurchases, 1, "replaced, not added")
	assert.Len(t, state.inputs.Payments, 1, "the payment recorded with books pay stays")
	requireVerified(t, r)

	// the month cleared, the mark taken off
	_, err = runBook(t, r, purchaseID, "", "--yes", "--replace", "--reason", "October after all", "--deduct-in", "earliest", "--line", "1=noasset")
	require.NoError(t, err)
	p = bookedPurchase(t, r)
	assert.Nil(t, p.DeductIn)
	assert.False(t, p.Lines[0].FixedAsset)
}

func TestInvoiceBook_ReplaceRefusals(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	_, err := runBook(t, r, purchaseID, "", "--yes", "--replace", "--reason", "x")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" is not in the books; book it without --replace")
	_, err = runBook(t, r, purchaseID, "", "--yes", "--replace")
	assert.ErrorContains(t, err, "--replace needs --reason")
	_, err = runBook(t, r, purchaseID, "", "--yes", "--reason", "x")
	assert.ErrorContains(t, err, "--reason goes with --replace")
	_, err = runBook(t, r, "123/092026/5", "", "--yes", "--replace", "--reason", "x")
	assert.ErrorContains(t, err, "--replace is for a purchase in the books; 123/092026/5 is a sale")

	_, err = runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	// the XML in documents/ no longer matches its record
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	xmlPath := books.PurchaseDocumentPath(recs.Purchases[0].IssueDate.Time().Year(), purchaseID)
	require.NoError(t, r.WriteFile(xmlPath, []byte(strings.Replace(string(purchaseFixture(t)), "Szkolenie zawodowe", "Szkolenie", 1))))
	require.NoError(t, commitBooks(t.Context(), r, ioStreams{out: &discard{}}, "edited by hand", ""))
	_, err = runBook(t, r, purchaseID, "", "--yes", "--replace", "--reason", "x")
	assert.ErrorContains(t, err, "does not match the hash of purchase "+purchaseID)
}

// a fetched correction booked from a JSON with its lines split, under a
// slightly different supplier name, is the correction's booking: invoice book
// neither books it again nor replaces it from the XML
func TestInvoiceBook_SplitLineImport(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	split := `{"schema":"domestic-purchase/v1","number":"FV/0412/09/2026","issue_date":"2026-10-02","sale_date":"2026-09-30",
  "ksef_number":"` + purchaseKSeF + `","currency":"PLN","supplier":{"name":"Biuro Rachunkowe","nip":"1234563218"},
  "lines":[{"name":"Księgowość","net":"333.33","vat_rate":"23","vat":"76.66"},{"name":"Kadry","net":"333.33","vat_rate":"23","vat":"76.67","deduction":"half"},
    {"name":"Książka","net":"100.00","vat_rate":"8","vat":"8.00"},{"name":"Szkolenie","net":"50.00","vat_rate":"zw","vat":"0.00"}],
  "net_total":"816.66","vat_total":"161.33","gross_total":"977.99",
  "source":{"file":"FV.pdf","sha256":"` + strings.Repeat("e", 64) + `"}}`
	_, err := runImportPurchase(t, r, "", writeInvoice(t, split), "--yes")
	require.NoError(t, err)
	_, err = runBook(t, r, purchaseID, "", "--yes")
	assert.ErrorContains(t, err, "is in the books already")
	_, err = runBook(t, r, purchaseID, "", "--yes", "--replace", "--reason", "x")
	assert.ErrorContains(t, err, "is booked as biuro-rachunkowe--FV-0412-09-2026 from another document, not from its XML; change it with aga books import-purchase <file> --replace biuro-rachunkowe--FV-0412-09-2026")
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Len(t, state.inputs.DomesticPurchases, 1, "booked once")
}

func TestInvoiceBook_ImportedPurchase(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "accrual")
	_, err := runImportPurchase(t, r, "", writeInvoice(t, domesticDoc("FV/0412/09/2026", "a")), "--yes")
	require.NoError(t, err)
	_, err = runBook(t, r, "FV/0412/09/2026", "", "--yes")
	assert.ErrorContains(t, err, "was imported, not fetched from KSeF; to change it, import its document again: aga books import-purchase <file> --replace biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026")
}

func TestInvoiceBook_ReplaceNamesCorrections(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	_, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	correction := `{"schema":"domestic-purchase/v1","number":"KOR/1","issue_date":"2026-10-12",
  "corrects":{"number":"FV/0412/09/2026","issue_date":"2026-10-02"},
  "currency":"PLN","supplier":{"name":"Biuro Rachunkowe Sp. z o.o.","nip":"1234563218"},
  "lines":[{"name":"Prowadzenie księgowości","net":"-100.00","vat_rate":"23","vat":"-23.00"}],
  "net_total":"-100.00","vat_total":"-23.00","gross_total":"-123.00",
  "source":{"file":"KOR.pdf","sha256":"` + strings.Repeat("f", 64) + `"}}`
	_, err = runImportPurchase(t, r, "", writeInvoice(t, correction), "--yes")
	require.NoError(t, err)

	out, err := runBook(t, r, purchaseID, "", "--yes", "--replace", "--reason", "line 1 half", "--line", "1=half")
	require.NoError(t, err)
	assert.Contains(t, out, "Correction KOR/1 of this purchase keeps its own choices; if they should change, import it again too: aga books import-purchase <file> --replace biuro-rachunkowe-sp-z-o-o--KOR-1 --reason …\n")
}

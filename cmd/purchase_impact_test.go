package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// closedSeptember are books with September filed and closed and October open
func closedSeptember(t *testing.T, initArgs ...string) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, append(append([]string{"--from", "2026-01"}, initArgs...), jpkFlags...)...)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", v7mKSeF)
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	v7mSettings(t, r, true)
	_, err = runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	require.NoError(t, closeBooksPeriod(context.Background(), r, "2026-09", s))
	return r
}

// lateDoc is a Polish purchase outside KSeF received in September, so it is
// deducted in September; extra goes into the document, number and sha tell
// documents apart
func lateDoc(number, sha, received, extra string) string {
	return `{"schema":"domestic-purchase/v1","number":"` + number + `","issue_date":"2026-09-20","received_date":"` + received + `",
  "currency":"PLN","supplier":{"name":"Biuro Rachunkowe Sp. z o.o.","nip":"1234563218"},` + extra + `
  "lines":[{"name":"Accounting","net":"400.00","vat_rate":"23","vat":"92.00"}],
  "net_total":"400.00","vat_total":"92.00","gross_total":"492.00",
  "source":{"file":"FV.pdf","sha256":"` + strings.Repeat(sha, 64) + `"}}`
}

func TestPurchaseImpact_ClosedMonth(t *testing.T) {
	r := closedSeptember(t, "--vat-method", "accrual")
	out, err := runImportPurchase(t, r, "n\n", writeInvoice(t, lateDoc("FV/1", "a", "2026-09-25", "")))
	assert.ErrorContains(t, err, "import cancelled")
	assert.Contains(t, out, "This changes a closed month:\n")
	assert.Contains(t, out, "purchase biuro-rachunkowe-sp-z-o-o--FV-1 in 2026-09: closed with deduction 0.00 PLN, the inputs now give 92.00 PLN")
	assert.Contains(t, out, "aga books period amend 2026-09")
	assert.Contains(t, out, "Or deduct it later, in an open month: in=2026-10\n")

	// booked in September anyway, the books have the problem; a purchase of
	// October changes no closed month, and the problem is not shown as its
	_, err = runImportPurchase(t, r, "", writeInvoice(t, lateDoc("FV/1", "a", "2026-09-25", "")), "--yes")
	require.NoError(t, err)
	out, err = runImportPurchase(t, r, "n\n", writeInvoice(t, lateDoc("FV/2", "b", "2026-10-02", "")))
	assert.ErrorContains(t, err, "import cancelled")
	assert.NotContains(t, out, "This changes a closed month")
	assert.NotContains(t, out, "Or deduct it later")

	// moved to October, it no longer changes September; the books' own
	// problem is not this change's
	out, err = runImportPurchase(t, r, "n\n", writeInvoice(t, lateDoc("FV/1", "c", "2026-09-25", `"deduct_in":"2026-10",`)),
		"--replace", "FV/1", "--reason", "deducted in October")
	assert.ErrorContains(t, err, "import cancelled")
	assert.NotContains(t, out, "This changes a closed month")
	assert.NotContains(t, out, "Or deduct it later", "a replacement is booked already")
}

func TestPurchaseImpact_CashMethodAcrossMonths(t *testing.T) {
	paid := `"payments":[{"date":"2026-09-26","amount":"246.00"},{"date":"2026-10-05","amount":"246.00"}],`
	for _, tc := range []struct {
		name, method, extra string
	}{
		{"the supplier's cash method", "accrual", `"cash_method":true,` + paid},
		{"the taxpayer's cash method", "cash", paid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := closedSeptember(t, "--vat-method", tc.method)
			out, err := runImportPurchase(t, r, "n\n", writeInvoice(t, lateDoc("FV/1", "a", "2026-09-25", tc.extra)))
			assert.ErrorContains(t, err, "import cancelled")
			assert.Contains(t, out, "This changes a closed month:\n")
			assert.Contains(t, out, "in 2026-09: closed with deduction 0.00 PLN, the inputs now give 46.00 PLN", "the half paid in September")
			assert.NotContains(t, out, "Or deduct it later", "no deduct_in under the cash method")
		})
	}
}

func TestPurchaseImpact_OpenMonth(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	out, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	assert.NotContains(t, out, "This changes a closed month")
	assert.NotContains(t, out, "Or deduct it later")
}

// a line's deduction changed on an invoice in EUR keeps the VAT in PLN printed
// on it, split across its lines
func TestInvoiceBook_ForeignCurrencyDeduction(t *testing.T) {
	eur := strings.Replace(string(purchaseFixture(t)), "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>", 1)
	eur = strings.Replace(eur, "<P_14_1>153.33</P_14_1>", "<P_14_1>153.33</P_14_1>\n    <P_14_1W>651.65</P_14_1W>", 1)
	eur = strings.Replace(eur, "<P_14_2>8.00</P_14_2>", "<P_14_2>8.00</P_14_2>\n    <P_14_2W>34.00</P_14_2W>", 1)
	eur = strings.ReplaceAll(eur, "</P_12>", "</P_12>\n      <KursWaluty>4.2500</KursWaluty>")

	deducted := func(args ...string) string {
		r := fetchedBooks(t, eur)
		_, err := runBook(t, r, purchaseID, "", append([]string{"--yes"}, args...)...)
		require.NoError(t, err)
		state, err := loadBooks(r)
		require.NoError(t, err)
		v, _ := state.ledger.VAT(books.NewMonth(2026, 10))
		return v.P43.StringFixed(0)
	}
	assert.Equal(t, "686", deducted(), "the printed 651.65 and 34.00 PLN")
	assert.Equal(t, "523", deducted("--line", "2=half"), "half of line 2's share of the printed 651.65 PLN")
}

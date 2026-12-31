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

// books pay records a payment in its invoice's currency only: one in another
// is refused before anything is written
func TestBooksPay_RefusesAnotherCurrency(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", "")), "--yes")
	require.NoError(t, err)
	before := lastCommitMessage(t, r)

	sale := []string{"--date", "2026-10-06", "--amount", "100"}
	assert.EqualError(t, runPay(t, r, "FV/2026/09/001", append(sale, "--currency", "PLN")...),
		"invoice FV/2026/09/001 is in EUR: record the payment in EUR")
	assert.EqualError(t, runPay(t, r, "FV/2026/09/001", append(sale, "--currency", "USD")...),
		"invoice FV/2026/09/001 is in EUR: record the payment in EUR")
	purchase := []string{"--date", "2026-10-06", "--amount", "20"}
	assert.EqualError(t, runPay(t, r, "INV-1", append(purchase, "--currency", "EUR")...),
		"purchase INV-1 from Acme Software Inc. is in USD: record the payment in USD")
	assert.Equal(t, before, lastCommitMessage(t, r), "nothing written")
	assert.False(t, r.Exists(books.PaymentPath(books.NewDate(2026, 10, 6), "FV/2026/09/001", 1)))

	// the invoice's own currency, given in any case, is the payment's
	require.NoError(t, runPay(t, r, "FV/2026/09/001", append(sale, "--currency", "eur")...))
	assert.Equal(t, "books: pay FV/2026/09/001 100.00 EUR on 2026-10-06", lastCommitMessage(t, r))
	assert.Equal(t, "EUR", readPayment(t, r, "2026-10-06", "FV/2026/09/001", 1).Currency)
	require.NoError(t, runPay(t, r, "INV-1", append(purchase, "--currency", "USD")...))
	assert.Equal(t, "books: pay purchase acme-software-inc--INV-1 20.00 USD on 2026-10-06", lastCommitMessage(t, r))
}

// a new payment of a day comes after the highest seq the day has, so one
// recorded again after another was taken out sorts after the others
func TestBooksPay_SeqAfterTheDaysLast(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", "")), "--yes")
	require.NoError(t, err)
	day := books.NewDate(2026, 10, 6)
	s, _, _ := testStreams("")

	sale := []string{"--date", "2026-10-06", "--amount", "100"}
	require.NoError(t, runPay(t, r, "FV/2026/09/001", sale...))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", sale...))
	require.NoError(t, r.RemoveFile(books.PaymentPath(day, "FV/2026/09/001", 1)))
	require.NoError(t, commitBooks(context.Background(), r, s, "hand edit", ""))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", sale...))
	assert.False(t, r.Exists(books.PaymentPath(day, "FV/2026/09/001", 1)), "the gap stays")
	assert.Equal(t, 3, readPayment(t, r, "2026-10-06", "FV/2026/09/001", 3).Seq)

	purchase := []string{"--date", "2026-10-06", "--amount", "20"}
	id := "acme-software-inc--INV-1"
	require.NoError(t, runPay(t, r, "INV-1", purchase...))
	require.NoError(t, runPay(t, r, "INV-1", purchase...))
	require.NoError(t, r.RemoveFile(books.PurchasePaymentPath(day, id, 1)))
	require.NoError(t, commitBooks(context.Background(), r, s, "hand edit", ""))
	require.NoError(t, runPay(t, r, "INV-1", purchase...))
	assert.False(t, r.Exists(books.PurchasePaymentPath(day, id, 1)))
	assert.True(t, r.Exists(books.PurchasePaymentPath(day, id, 3)))

	// the seq counts per invoice: another invoice's payments that day do not move it
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "100.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/09/002", sale...))
	assert.True(t, r.Exists(books.PaymentPath(day, "FV/2026/09/002", 1)))
}

func runPayOut(t *testing.T, r *repo.Repo, number string, args ...string) (string, error) {
	t.Helper()
	o := &booksPayOptions{}
	parseOpts(t, o, args...)
	o.invoice = number
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

const closedWithoutRate = " is closed: fetch the rate (aga books fx-fetch), then aga says what this payment changes there; a wrong date is taken back with aga books unpay.\n"

// a payment that lands in a closed month whose rate is not stored yet: aga
// cannot say yet what it changes there, and says so
func TestBooksPay_ClosedMonthWithoutRate(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")

	// a sale in EUR: the line beside the missing rate's hint
	r := newTestBooksWith(t, "--start", "2026-10")
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) }
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-10", s))
	out, err := runPayOut(t, r, "FV/2026/09/001", "--date", "2026-10-20", "--amount", "5000")
	require.NoError(t, err)
	requireOrder(t, out, "✓ pay FV/2026/09/001 5000.00 EUR on 2026-10-20", "EUR rate for ", ": not fetched yet (run: aga books fx-fetch)",
		"2026-10"+closedWithoutRate)

	// with the rate stored the problems say what follows: no line
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	out, err = runPayOut(t, r, "FV/2026/09/001", "--date", "2026-10-20", "--amount", "1")
	require.NoError(t, err)
	assert.NotContains(t, out, closedWithoutRate)

	// a sale in PLN needs no rate
	_, err = runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/10/009", "2026-10-31", "2026-10-31", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)
	out, err = runPayOut(t, r, "FV/2026/10/009", "--date", "2026-10-31", "--amount", "1230")
	require.NoError(t, err)
	assert.NotContains(t, out, closedWithoutRate)
}

// a purchase paid before its service ends has its VAT tax point on the
// payment date, which needs that day's rate; one paid after needs none
func TestBooksPay_ClosedMonthWithoutRate_Purchase(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")
	r := newTestBooksWith(t, "--start", "2026-09")
	october := strings.Replace(purchaseJSON("INV-9", "Acme Software Inc.", "US", "", "199.00", ""),
		`"service_period": {"from": "2026-09-01", "to": "2026-09-30"}`, `"service_period": {"from": "2026-10-01", "to": "2026-10-31"}`, 1)
	october = strings.Replace(october, `"issue_date": "2026-09-03"`, `"issue_date": "2026-10-31"`, 1)
	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) }
	_, err := runImportPurchase(t, r, "", writeInvoice(t, october), "--yes")
	require.NoError(t, err)
	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "50.00", "")), "--yes")
	require.NoError(t, err)
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	booksToday = func() books.Date { return books.NewDate(2026, 10, 2) }
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) }

	out, err := runPayOut(t, r, "INV-9", "--date", "2026-09-20", "--amount", "199")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-09"+closedWithoutRate)

	// paid after its service ended: the payment is no tax point
	out, err = runPayOut(t, r, "INV-1", "--date", "2026-09-30", "--amount", "50")
	require.NoError(t, err)
	assert.NotContains(t, out, closedWithoutRate)
}

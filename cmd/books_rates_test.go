package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// twoItemInvoiceJSON returns a parser document with a development and a
// rental item
func twoItemInvoiceJSON(number, to, dev, rental string) string {
	sum := sha256.Sum256([]byte(number + to + dev + rental))
	total := decimal.RequireFromString(dev).Add(decimal.RequireFromString(rental)).StringFixed(2)
	return fmt.Sprintf(`{
  "schema": "sale-invoice/v1",
  "number": %q,
  "issue_date": "2026-10-06",
  "service_period": {"from": "%s-01", "to": %q},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [
    {"name": "Software development", "quantity": "1", "unit": "service", "net_price": %q},
    {"name": "Najem sprzętu", "quantity": "1", "unit": "service", "net_price": %q}],
  "net_total": %q,
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": %q}
}`, number, to[:7], to, dev, rental, total, hex.EncodeToString(sum[:]))
}

func readRates(t *testing.T, r *repo.Repo, number string) books.SaleRates {
	t.Helper()
	data, err := r.ReadFile(books.SaleRatesPath(2026, number))
	require.NoError(t, err)
	rates, err := books.Decode[books.SaleRates](data)
	require.NoError(t, err)
	return rates
}

func rateList(r books.SaleRates) []string {
	out := make([]string, len(r.Items))
	for i, it := range r.Items {
		out[i] = it.Rate.String() + " " + it.Source
	}
	return out
}

// addRateRule adds a rate rule to the settings of the books
func addRateRule(t *testing.T, r *repo.Repo, rule books.RateRule) {
	t.Helper()
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	settings, err := books.Decode[books.Settings](data)
	require.NoError(t, err)
	settings.RateRules = append(settings.RateRules, rule)
	s, _, _ := testStreams("")
	require.NoError(t, writeDocument(r, books.SettingsFile, settings, settings.Validate()))
	require.NoError(t, commitBooks(context.Background(), r, s, "rate rule "+rule.ID, ""))
}

func TestBooksImport_Rates(t *testing.T) {
	r := newTestBooks(t)
	out, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "  1. Software development: 1 × 4000.00 EUR, ryczałt 12% (default)")
	assert.Equal(t, []string{"0.12 default", "0.12 default"}, rateList(readRates(t, r, "FV/1")))

	_, err = runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/2", "2026-09-30", "4000.00", "1001.00")), "--yes", "--item-rate", "2=8.5")
	require.NoError(t, err)
	assert.Equal(t, []string{"0.12 default", "0.085 item"}, rateList(readRates(t, r, "FV/2")))

	_, err = runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/3", "2026-09-30", "4000.00", "1002.00")), "--yes", "--rate", "15", "--item-rate", "1=12")
	require.NoError(t, err)
	assert.Equal(t, []string{"0.12 item", "0.15 invoice"}, rateList(readRates(t, r, "FV/3")))

	addRateRule(t, r, books.RateRule{ID: "rental", NameContains: "najem", Rate: books.NewFraction(decimal.RequireFromString("0.085"))})
	out, err = runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/4", "2026-09-30", "4000.00", "1003.00")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Najem sprzętu: 1 × 1003.00 EUR, ryczałt 8.5% (rule:rental)")
	assert.Equal(t, []string{"0.12 default", "0.085 rule:rental"}, rateList(readRates(t, r, "FV/4")))
	assert.Equal(t, "0.12", readRates(t, r, "FV/1").Items[1].Rate.String(), "a new rule does not reclassify imported invoices")
}

func TestBooksImport_RateErrors(t *testing.T) {
	r := newTestBooks(t)
	file := writeInvoice(t, twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00"))

	_, err := runImport(t, r, "", file, "--yes", "--rate", "13")
	assert.ErrorContains(t, err, "ryczałt rate 13% is not supported")
	_, err = runImport(t, r, "", file, "--yes", "--item-rate", "0=12")
	assert.ErrorContains(t, err, "use N=RATE, with items numbered from 1")
	_, err = runImport(t, r, "", file, "--yes", "--item-rate", "1=12", "--item-rate", "1=8.5")
	assert.ErrorContains(t, err, "--item-rate gives item 1 twice")
	_, err = runImport(t, r, "", file, "--yes", "--item-rate", "3=12")
	assert.ErrorContains(t, err, "invoice FV/1 has no item 3 (items are numbered 1 to 2)")

	addRateRule(t, r, books.RateRule{ID: "a", NameContains: "najem", Rate: books.NewFraction(decimal.RequireFromString("0.085"))})
	addRateRule(t, r, books.RateRule{ID: "b", NameContains: "sprzęt", Rate: books.NewFraction(decimal.RequireFromString("0.15"))})
	_, err = runImport(t, r, "", file, "--yes")
	assert.ErrorContains(t, err, "matches rate rules with different rates (a, b); give its rate with --item-rate 2=<rate> or --rate")

	_, err = runImport(t, r, "", file, "--yes", "--item-rate", "2=8.5")
	require.NoError(t, err)
	out, err := runImport(t, r, "", file, "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "already imported", "a plain re-import still does nothing")
	_, err = runImport(t, r, "", file, "--yes", "--rate", "12")
	assert.ErrorContains(t, err, "to change its rates use books set-rate", "rate flags on a re-import are not ignored")
}

func TestBooksImport_ReplaceKeepsPinsAndRemovesTheOldRecord(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00")), "--yes", "--item-rate", "2=8.5")
	require.NoError(t, err)

	// renumbered, and the development item's amount was misread
	out, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1A", "2026-09-30", "4100.00", "1000.00")), "--yes",
		"--replace", "FV/1", "--reason", "number and amount misread")
	require.NoError(t, err)
	assert.False(t, r.Exists(books.SaleRatesPath(2026, "FV/1")), "the old record goes with the old invoice")
	assert.Equal(t, []string{"0.12 default", "0.085 item"}, rateList(readRates(t, r, "FV/1A")), "the unchanged item keeps its pin")
	assert.Contains(t, out, "ryczałt 8.5% (item)")

	out, err = runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1A", "2026-09-30", "4100.00", "1000.00")), "--yes",
		"--replace", "FV/1A", "--reason", "rental is 12%", "--rate", "12")
	require.NoError(t, err)
	assert.Contains(t, out, "Najem sprzętu: 1 × 1000.00 EUR, ryczałt 12% (invoice, was 8.5%)")
}

func runSetRate(t *testing.T, r *repo.Repo, invoice string, args ...string) (string, error) {
	t.Helper()
	o := &booksSetRateOptions{invoice: invoice}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func TestBooksSetRate(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00")), "--yes", "--item-rate", "1=15")
	require.NoError(t, err)

	_, err = runSetRate(t, r, "FV/1", "--item", "2", "--rate", "8.5", "--reason", "item 2 is rental")
	require.NoError(t, err)
	got := readRates(t, r, "FV/1")
	assert.Equal(t, []string{"0.15 item", "0.085 item"}, rateList(got))
	assert.Equal(t, "item 2 is rental", got.Reason)
	assert.Contains(t, lastCommitMessage(t, r), "books: set-rate FV/1 item 2 8.5%")

	_, err = runSetRate(t, r, "FV/1", "--rate", "12", "--reason", "all development")
	require.NoError(t, err)
	assert.Equal(t, []string{"0.12 invoice", "0.12 invoice"}, rateList(readRates(t, r, "FV/1")), "an invoice rate replaces item pins")

	out, err := runSetRate(t, r, "FV/1", "--rate", "12", "--reason", "again")
	require.NoError(t, err)
	assert.Equal(t, "FV/1 already has these rates\n", out)
}

func TestBooksSetRate_PinsALegacySale(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00")), "--yes")
	require.NoError(t, err)
	// a sale imported before rate records existed
	require.NoError(t, r.RemoveFile(books.SaleRatesPath(2026, "FV/1")))
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "legacy", ""))

	_, err = runSetRate(t, r, "FV/1", "--item", "2", "--rate", "8.5", "--reason", "rental")
	require.NoError(t, err)
	assert.Equal(t, []string{"0.12 default", "0.085 item"}, rateList(readRates(t, r, "FV/1")))
}

func TestBooksSetRate_Refusals(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00")), "--yes")
	require.NoError(t, err)

	_, err = runSetRate(t, r, "FV/9", "--rate", "12", "--reason", "x")
	assert.ErrorContains(t, err, "invoice FV/9 is not in the books")
	_, err = runSetRate(t, r, "FV/1", "--item", "3", "--rate", "12", "--reason", "x")
	assert.ErrorContains(t, err, "invoice FV/1 has no item 3 (items are numbered 1 to 2)")
	_, err = runSetRate(t, r, "FV/1", "--rate", "12")
	assert.ErrorContains(t, err, "--reason is required")
	_, err = runSetRate(t, r, "FV/1", "--reason", "x")
	assert.ErrorContains(t, err, "--rate is required")
	_, err = runSetRate(t, r, "FV/1", "--rate", "11", "--reason", "x")
	assert.ErrorContains(t, err, "ryczałt rate 11% is not supported")
}

func TestBooksAdjust_Rate(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-10")
	ctx := context.Background()
	s, _, _ := testStreams("")
	adjust := func(args ...string) error {
		o := &booksAdjustOptions{}
		parseOpts(t, o, args...)
		return o.run(ctx, r, s)
	}
	read := func(date, document string) books.RegisterAdjustment {
		t.Helper()
		data, err := r.ReadFile(books.AdjustmentPath(books.NewDate(2026, 10, 15), document))
		require.NoError(t, err)
		a, err := books.Decode[books.RegisterAdjustment](data)
		require.NoError(t, err)
		return a
	}

	require.NoError(t, adjust("--date", "2026-10-15", "--document", "A", "--amount", "100", "--reason", "rental", "--rate", "8.5"))
	assert.Equal(t, "0.085", read("2026-10-15", "A").Rate.String())
	require.NoError(t, adjust("--date", "2026-10-15", "--document", "B", "--amount", "50", "--reason", "development"))
	assert.Equal(t, "0.12", read("2026-10-15", "B").Rate.String(), "the default rate is written, not left to the settings")

	register, err := r.ReadFile("derived/register/2026.csv")
	require.NoError(t, err)
	assert.Contains(t, string(register), ",A,0.085,100.00,rental")
	assert.Contains(t, string(register), ",B,0.12,50.00,development")

	assert.ErrorContains(t, adjust("--date", "2026-10-16", "--document", "C", "--amount", "1", "--reason", "x", "--rate", "9"), "ryczałt rate 9% is not supported")
}

func TestBooksCorrect_RateOnlyChangeNeedsTargetOriginal(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/2026/09/001", "2026-09-30", "4000.00", "1000.00")), "--yes", "--ksef-number", "K-1")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	_, err = runSetRate(t, r, "FV/2026/09/001", "--item", "2", "--rate", "8.5", "--reason", "item 2 is rental")
	require.NoError(t, err)

	correct := &booksCorrectOptions{invoice: "FV/2026/09/001"}
	parseOpts(t, correct, "--period", "2026-09", "--target", "current", "--reason", "rental")
	assert.ErrorContains(t, correct.run(ctx, r, s), "only the ryczałt rates of FV/2026/09/001 changed, which corrects 2026-09 itself: use --target original")

	correct = &booksCorrectOptions{invoice: "FV/2026/09/001"}
	parseOpts(t, correct, "--period", "2026-09", "--target", "original", "--reason", "rental")
	require.NoError(t, correct.run(ctx, r, s))
	amend := &booksPeriodAmendOptions{reason: "korekta filed"}
	require.NoError(t, amend.run(ctx, r, "2026-09", s))
	s, out, _ := testStreams("")
	require.NoError(t, verifyBooks(ctx, r, s))
	assert.Equal(t, "✓ books verify\n", out.String())
}

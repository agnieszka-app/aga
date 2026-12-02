package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
)

// readPayment reads a sale payment file back
func readPayment(t *testing.T, r *repo.Repo, date, number string, seq int) books.Payment {
	t.Helper()
	d, err := books.ParseDate(date)
	require.NoError(t, err)
	data, err := r.ReadFile(books.PaymentPath(d, number, seq))
	require.NoError(t, err)
	p, err := books.Decode[books.Payment](data)
	require.NoError(t, err)
	return p
}

// rewritePayment writes p back and commits it, as a hand edit would
func rewritePayment(t *testing.T, r *repo.Repo, p books.Payment) {
	t.Helper()
	require.NoError(t, writeDocument(r, books.PaymentPath(p.Date, p.Invoice, p.Seq), p, p.Validate()))
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "hand edit", ""))
}

func TestStoredFX_PayAndFXFetchWriteBlocks(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	fetch := &booksFXFetchOptions{client: fakeNBP(t)}

	// the payment's rate is not stored yet: no block until fx-fetch
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "2000"))
	assert.Nil(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference)
	s, out, _ := testStreams("")
	require.NoError(t, fetch.run(ctx, r, s))
	assert.Contains(t, out.String(), "stored the exchange difference of 1 payment(s)")
	b := readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference
	require.NotNil(t, b)
	assert.Equal(t, books.SetByApp, b.SetBy)
	assert.NotContains(t, out.String(), "not stored yet")

	// with the rate stored, pay writes the block in its own commit
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "3000"))
	assert.NotNil(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 2).FXDifference)

	// books from before stored differences: fx-fetch stores them though every rate is there
	old := readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1)
	want := *old.FXDifference
	old.FXDifference = nil
	rewritePayment(t, r, old)
	s, out, _ = testStreams("")
	require.NoError(t, fetch.run(ctx, r, s))
	assert.Equal(t, "stored the exchange difference of 1 payment(s)\n", out.String()[:len("stored the exchange difference of 1 payment(s)\n")])
	assert.Equal(t, "books: fx-fetch: store exchange differences", lastCommitMessage(t, r))
	assert.True(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference.Same(want), "the same figure as before")
	s, out, _ = testStreams("")
	require.NoError(t, fetch.run(ctx, r, s))
	assert.Equal(t, "All needed rates are stored.\n", out.String())

	// books replay does the same after an upgrade
	rewritePayment(t, r, old)
	s, _, _ = testStreams("")
	require.NoError(t, (&booksReplayOptions{}).run(ctx, r, s))
	assert.NotNil(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference)
}

func TestStoredFX_ReplaceRewritesAppBlocksOnly(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "2000"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "3000"))
	mine := readPayment(t, r, "2026-10-05", "FV/2026/09/001", 2)
	mine.FXDifference = &books.PaymentFXDifference{Difference: books.NewMoney(decimal.RequireFromString("-1.00")), SetBy: books.SetByUser, Reason: "bank rate"}
	rewritePayment(t, r, mine)
	before := *readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference

	// the service ended a day earlier: another revenue rate, other differences
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-29", "5000.00")),
		"--yes", "--replace", "FV/2026/09/001", "--reason", "service end misread")
	require.NoError(t, err)
	assert.Nil(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference, "the new revenue rate is not stored: aga cannot compute it")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	after := readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference
	require.NotNil(t, after)
	assert.False(t, after.Same(before), "aga's block follows the new revenue rate")
	assert.Equal(t, "-1.00", readPayment(t, r, "2026-10-05", "FV/2026/09/001", 2).FXDifference.Difference.StringFixed(2), "yours stays")
}

func TestStoredFX_ClosedMonthIsNotRewritten(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-10")
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) }
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-10", s))

	p := readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1)
	p.FXDifference.Difference = books.NewMoney(decimal.RequireFromString("-99.00"))
	rewritePayment(t, r, p)
	require.NoError(t, (&booksReplayOptions{}).run(ctx, r, s))
	assert.Equal(t, "-99.00", readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference.Difference.StringFixed(2),
		"a closed month's block is never rewritten")
}

func TestBooksPay_NoFXDifference(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")

	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000",
		"--no-fx-difference", "--reason", "booked by the previous bookkeeping"))
	assert.Equal(t, "books: pay FV/2026/09/001 5000.00 EUR on 2026-10-05\n\nReason: booked by the previous bookkeeping", lastCommitMessage(t, r))
	b := readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference
	require.NotNil(t, b)
	assert.Equal(t, books.SetByUser, b.SetBy)
	assert.True(t, b.Difference.IsZero())
	assert.Equal(t, "booked by the previous bookkeeping", b.Reason)

	// fx-fetch leaves it alone, and the month books no difference
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	assert.Equal(t, books.SetByUser, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference.SetBy)
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Empty(t, state.ledger.Export(books.NewMonth(2026, 10)).Register)

	// refusals
	assert.EqualError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-06", "--amount", "1", "--no-fx-difference"),
		"--no-fx-difference and --reason go together")
	assert.EqualError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-06", "--amount", "1", "--reason", "x"),
		"--no-fx-difference and --reason go together")
	assert.EqualError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-06", "--amount", "1", "--no-fx-difference", "--reason", "x"),
		"invoice FV/2026/09/001 is paid in full: the payment has no exchange difference")
	assert.EqualError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-06", "--amount", "1", "--currency", "USD", "--no-fx-difference", "--reason", "x"),
		"--no-fx-difference is only for a sale invoice in a foreign currency")

	_, err = runImport(t, r, "", writeInvoice(t, strings.Replace(invoiceJSON("FV/2026/09/002", "2026-09-30", "100.00"), `"EUR"`, `"PLN"`, 1)), "--yes")
	require.NoError(t, err)
	assert.EqualError(t, runPay(t, r, "FV/2026/09/002", "--date", "2026-10-06", "--amount", "1", "--no-fx-difference", "--reason", "x"),
		"--no-fx-difference is only for a sale invoice in a foreign currency")
}

func TestBooksPay_NoFXDifferenceRefusals(t *testing.T) {
	// a payment before the books start
	r := newTestBooksWith(t, "--start", "2026-10")
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	assert.EqualError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-09-25", "--amount", "1", "--no-fx-difference", "--reason", "x"),
		"2026-09-25 is before the books start 2026-10: the payment has no exchange difference")

	// a purchase
	r = newTestBooks(t)
	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("IE-5501", "Cloud Ireland Ltd", "IE", "IE1234567T", "20.00", "")), "--yes")
	require.NoError(t, err)
	assert.EqualError(t, runPay(t, r, "IE-5501", "--date", "2026-10-05", "--amount", "1", "--no-fx-difference", "--reason", "x"),
		"--no-fx-difference is only for a sale invoice in a foreign currency")
}

func runSetFX(t *testing.T, r *repo.Repo, number string, args ...string) (string, error) {
	t.Helper()
	o := &booksSetFXOptions{}
	parseOpts(t, o, args...)
	o.invoice = number
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func TestBooksSetFX(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "2000"))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "3000"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	aga := *readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference

	_, err := runSetFX(t, r, "FV/2026/09/001", "--payment", "2026-10-05", "--none", "--reason", "x")
	assert.EqualError(t, err, "invoice FV/2026/09/001 has 2 payments on 2026-10-05; add --seq")

	_, err = runSetFX(t, r, "FV/2026/09/001", "--payment", "2026-10-05", "--seq", "1", "--none", "--reason", "booked elsewhere")
	require.NoError(t, err)
	assert.Equal(t, "books: set-fx FV/2026/09/001 payment 2026-10-05: none\n\nReason: booked elsewhere", lastCommitMessage(t, r))
	b := readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference
	assert.Equal(t, books.SetByUser, b.SetBy)
	assert.True(t, b.Difference.IsZero())

	_, err = runSetFX(t, r, "FV/2026/09/001", "--payment", "2026-10-05", "--seq", "2", "--difference", "-14.20", "--reason", "bank rate")
	require.NoError(t, err)
	assert.Equal(t, "-14.20", readPayment(t, r, "2026-10-05", "FV/2026/09/001", 2).FXDifference.Difference.StringFixed(2))

	// --auto hands it back to aga
	_, err = runSetFX(t, r, "FV/2026/09/001", "--payment", "2026-10-05", "--seq", "1", "--auto")
	require.NoError(t, err)
	assert.True(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference.Same(aga))

	// refusals
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--payment", "2026-10-05", "--seq", "1", "--none"}, "--none and --difference need --reason"},
		{[]string{"--payment", "2026-10-05", "--seq", "1", "--difference", "-1"}, "--none and --difference need --reason"},
		{[]string{"--payment", "2026-10-05", "--seq", "1"}, "give one of --none, --difference and --auto"},
		{[]string{"--payment", "2026-10-06", "--auto"}, "invoice FV/2026/09/001 has no payment on 2026-10-06"},
		{[]string{"--payment", "2026-10-05", "--seq", "3", "--auto"}, "invoice FV/2026/09/001 has no payment on 2026-10-05"},
		{[]string{"--payment", "2026-10-05", "--seq", "1", "--difference", "abc", "--reason", "x"}, `invalid amount "abc"`},
	} {
		_, err := runSetFX(t, r, "FV/2026/09/001", c.args...)
		assert.EqualError(t, err, c.want, c.args)
	}
	_, err = runSetFX(t, r, "FV/9", "--payment", "2026-10-05", "--auto")
	assert.EqualError(t, err, "invoice FV/9 is not in the books")
	_, err = runImport(t, r, "", writeInvoice(t, strings.Replace(invoiceJSON("FV/2026/09/002", "2026-09-30", "100.00"), `"EUR"`, `"PLN"`, 1)), "--yes")
	require.NoError(t, err)
	_, err = runSetFX(t, r, "FV/2026/09/002", "--payment", "2026-10-05", "--auto")
	assert.EqualError(t, err, "invoice FV/2026/09/002 is in PLN: its payments have no exchange difference")
}

func TestBooksSetFX_ClosedMonth(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-10")
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) }
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-10", s))

	out, err := runSetFX(t, r, "FV/2026/09/001", "--payment", "2026-10-05", "--none", "--reason", "booked elsewhere")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-10 is closed: aga will ask how to correct it (books correct)\n")
	state, err := loadBooks(r)
	require.NoError(t, err)
	var kinds []string
	for _, p := range state.ledger.Problems {
		kinds = append(kinds, p.Kind)
	}
	assert.Contains(t, kinds, "unresolved_correction", "the closed month filed a difference that is gone")
}

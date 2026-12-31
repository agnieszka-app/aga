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

func runUnpay(t *testing.T, r *repo.Repo, input, number string, args ...string) (string, error) {
	t.Helper()
	o := &booksUnpayOptions{}
	parseOpts(t, o, args...)
	o.invoice = number
	s, out, _ := testStreams(input)
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// a payment recorded with the wrong date is taken out and recorded again
func TestBooksUnpay_TakeOutAndPayAgain(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))

	out, err := runUnpay(t, r, "y\n", "FV/2026/09/001", "--date", "2026-10-05", "--reason", "the money arrived on the 6th")
	require.NoError(t, err)
	requireOrder(t, out, "Payment:   5000.00 EUR on 2026-10-05, invoice FV/2026/09/001 (seq 1)",
		"Take this payment out of the books? [y/N]", "✓ unpay FV/2026/09/001 5000.00 EUR on 2026-10-05")
	assert.Equal(t, "books: unpay FV/2026/09/001 5000.00 EUR on 2026-10-05\n\nReason: the money arrived on the 6th", lastCommitMessage(t, r))
	assert.False(t, r.Exists(books.PaymentPath(books.NewDate(2026, 10, 5), "FV/2026/09/001", 1)))
	requireClean(t, r)
	requireVerified(t, r)

	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-06", "--amount", "4000"))
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Len(t, state.inputs.Payments, 1)
	assert.Equal(t, "4000.00", state.inputs.Payments[0].Amount.StringFixed(2))

	// aga revert brings an unpaid payment back
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-07", "--amount", "1000"))
	_, err = runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-07", "--reason", "x", "--yes")
	require.NoError(t, err)
	unpay := headHash(t, r)
	_, err = runRevert(t, r, unpay[:7], "", "--yes")
	require.NoError(t, err)
	assert.True(t, r.Exists(books.PaymentPath(books.NewDate(2026, 10, 7), "FV/2026/09/001", 1)), "the payment is back")
	requireVerified(t, r)
}

// a payment entered twice: the listing asks for --seq, which takes one out
func TestBooksUnpay_EnteredTwice(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "2500"))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "2500"))

	_, err := runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-05", "--reason", "entered twice", "--yes")
	assert.EqualError(t, err, "invoice FV/2026/09/001 has 2 payments on 2026-10-05 (seq 1: 2500.00 EUR on 2026-10-05; 2: 2500.00 EUR on 2026-10-05); add --seq")
	_, err = runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-05", "--seq", "3", "--reason", "entered twice", "--yes")
	assert.EqualError(t, err, "invoice FV/2026/09/001 has no payment 3 on 2026-10-05 (seq 1: 2500.00 EUR on 2026-10-05; 2: 2500.00 EUR on 2026-10-05)")

	_, err = runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-05", "--seq", "2", "--reason", "entered twice", "--yes")
	require.NoError(t, err)
	assert.True(t, r.Exists(books.PaymentPath(books.NewDate(2026, 10, 5), "FV/2026/09/001", 1)))
	assert.False(t, r.Exists(books.PaymentPath(books.NewDate(2026, 10, 5), "FV/2026/09/001", 2)))

	// recorded again, it comes after the day's last
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "2500"))
	assert.True(t, r.Exists(books.PaymentPath(books.NewDate(2026, 10, 5), "FV/2026/09/001", 2)), "seq 2 is free again: the day's last is 1")
}

// what unpay shows: the figure the user set, and the VAT in PLN
func TestBooksUnpay_Shows(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000",
		"--no-fx-difference", "--reason", "booked by the previous bookkeeping"))
	out, err := runUnpay(t, r, "n\n", "FV/2026/09/001", "--date", "2026-10-05", "--reason", "x")
	assert.EqualError(t, err, "the payment stays in the books")
	assert.Contains(t, out, "Payment:   5000.00 EUR on 2026-10-05, exchange difference set by you, invoice FV/2026/09/001 (seq 1)")
	assert.Contains(t, out, "Exchange difference: none, set by you: booked by the previous bookkeeping")
	assert.True(t, r.Exists(books.PaymentPath(books.NewDate(2026, 10, 5), "FV/2026/09/001", 1)), "declined: nothing changes")

	r = newTestBooks(t)
	_, err = runImport(t, r, "", writeInvoice(t, usdDomesticJSON()), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-05", "--vat-pln", "500"))
	out, err = runUnpay(t, r, "", "FV/2026/10/007", "--date", "2026-11-05", "--reason", "the VAT came on the 6th", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Payment:   500.00 PLN of its VAT on 2026-11-05, invoice FV/2026/10/007 (seq 1)")
	assert.Equal(t, "books: unpay FV/2026/10/007 500.00 PLN of its VAT on 2026-11-05\n\nReason: the VAT came on the 6th", lastCommitMessage(t, r))
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-06", "--vat-pln", "920"), "the whole VAT in PLN is unpaid again")
}

// a later payment beyond the total gains its exchange difference once the
// payment before it is taken out
func TestBooksUnpay_RefreshesDifferences(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-06", "--amount", "5000"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	later := readPayment(t, r, "2026-10-06", "FV/2026/09/001", 1).FXDifference
	assert.True(t, later == nil || later.Difference.IsZero(), "beyond the net: no difference")

	_, err := runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-05", "--reason", "the client paid once", "--yes")
	require.NoError(t, err)
	later = readPayment(t, r, "2026-10-06", "FV/2026/09/001", 1).FXDifference
	require.NotNil(t, later)
	assert.False(t, later.Difference.IsZero(), "it settles the invoice now")
	requireVerified(t, r)
}

// under kasowy PIT the payment is the revenue: taking it out takes its
// register line out
func TestBooksUnpay_KasowyPIT(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	switchToCash(t, r)
	require.NoError(t, commitBooks(ctx, r, s, "pit-method 2026 cash", ""))
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/09/002", "--date", "2026-10-05", "--amount", "1000"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	register := func() string {
		state, err := loadBooks(r)
		require.NoError(t, err)
		var lines []string
		for _, e := range state.ledger.Export(books.NewMonth(2026, 10)).Register {
			lines = append(lines, e.Document)
		}
		return strings.Join(lines, " ")
	}
	assert.Contains(t, register(), "FV/2026/09/002")

	_, err = runUnpay(t, r, "", "FV/2026/09/002", "--date", "2026-10-05", "--reason", "a wrong invoice", "--yes")
	require.NoError(t, err)
	assert.NotContains(t, register(), "FV/2026/09/002")
}

// a purchase's payment, by its number and supplier as books pay finds it
func TestBooksUnpay_Purchase(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("INV-1", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	for _, doc := range []string{
		purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", ""),
		purchaseJSON("INV-1", "Cloud Ireland Ltd", "IE", "IE1234567T", "20.00", ""),
		purchaseJSON("CARD-7", "Acme Software Inc.", "US", "", "10.00", `[{"date": "2026-09-03", "amount": "10.00"}]`),
	} {
		_, err := runImportPurchase(t, r, "", writeInvoice(t, doc), "--yes")
		require.NoError(t, err)
	}
	require.NoError(t, runPay(t, r, "INV-1", "--date", "2026-09-25", "--amount", "20", "--supplier", "cloud ireland ltd"))
	when := []string{"--date", "2026-09-25", "--reason", "x", "--yes"}

	_, err = runUnpay(t, r, "", "INV-1", when...)
	assert.EqualError(t, err, "INV-1 is both a sale invoice and a purchase; add --sale or --purchase")
	_, err = runUnpay(t, r, "", "INV-1", append(when, "--purchase")...)
	assert.EqualError(t, err, "several purchases have number INV-1 (acme-software-inc--INV-1, cloud-ireland-ltd--INV-1); add --supplier")
	_, err = runUnpay(t, r, "", "CARD-7", when...)
	assert.ErrorContains(t, err, "purchase CARD-7 from Acme Software Inc. lists its payments on the document")
	_, err = runUnpay(t, r, "", "INV-1", append(when, "--supplier", "acme software inc")...)
	assert.EqualError(t, err, "purchase INV-1 from Acme Software Inc. has no payments recorded")

	out, err := runUnpay(t, r, "", "INV-1", append(when, "--supplier", "cloud ireland ltd")...)
	require.NoError(t, err)
	assert.Contains(t, out, "Payment:   20.00 USD on 2026-09-25, purchase INV-1 from Cloud Ireland Ltd (seq 1)")
	assert.Equal(t, "books: unpay purchase cloud-ireland-ltd--INV-1 20.00 USD on 2026-09-25\n\nReason: x", lastCommitMessage(t, r))
	assert.False(t, r.Exists(books.PurchasePaymentPath(books.NewDate(2026, 9, 25), "cloud-ireland-ltd--INV-1", 1)))
	requireVerified(t, r)
}

func TestBooksUnpay_Refused(t *testing.T) {
	r := septemberBooks(t)
	_, err := runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-05", "--reason", "x", "--yes")
	assert.EqualError(t, err, "invoice FV/2026/09/001 has no payments recorded")
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-07", "--amount", "100"))
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "100"))
	_, err = runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-06", "--reason", "x", "--yes")
	assert.EqualError(t, err, "invoice FV/2026/09/001 has no payment on 2026-10-06; its payments are on 2026-10-05, 2026-10-07")
	_, err = runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-05", "--reason", " ", "--yes")
	assert.EqualError(t, err, "--reason is required")
	_, err = runUnpay(t, r, "", "NOPE", "--date", "2026-10-05", "--reason", "x", "--yes")
	assert.EqualError(t, err, "invoice NOPE is not in the books")
}

// a payment in a closed month can be taken out: the problem printed after the
// change says what follows there
func TestBooksUnpay_ClosedMonth(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")

	// a sale: the invoice's figures change in the closed month
	r := newTestBooksWith(t, "--start", "2026-10")
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) }
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-10", s))
	out, err := runUnpay(t, r, "", "FV/2026/09/001", "--date", "2026-10-05", "--reason", "a payment of another client", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "changed since 2026-10 was closed")

	// a purchase paid before its service: the payment was its VAT tax point
	// in the closed month
	r = newTestBooksWith(t, "--start", "2026-09")
	doc := strings.Replace(purchaseJSON("INV-9", "Acme Software Inc.", "US", "", "199.00", ""),
		`"service_period": {"from": "2026-09-01", "to": "2026-09-30"}`, `"service_period": {"from": "2026-10-01", "to": "2026-10-31"}`, 1)
	doc = strings.Replace(doc, `"issue_date": "2026-09-03"`, `"issue_date": "2026-10-31"`, 1)
	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) }
	_, err = runImportPurchase(t, r, "", writeInvoice(t, doc), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "INV-9", "--date", "2026-09-20", "--amount", "199"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	booksToday = func() books.Date { return books.NewDate(2026, 10, 2) }
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	out, err = runUnpay(t, r, "", "INV-9", "--date", "2026-09-20", "--reason", "paid in October", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-09")
	state, err := loadBooks(r)
	require.NoError(t, err)
	var kinds []string
	for _, p := range state.ledger.Problems {
		kinds = append(kinds, p.Kind)
	}
	assert.Contains(t, kinds, books.KindClosedVATChanged)
}

// a mistyped ZUS payment is taken out and recorded again
func TestBooksUnpayZUS_TakeOutAndRecordAgain(t *testing.T) {
	r := newTestBooks(t)
	_, err := runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-10", "--social", "1788.29", "--labour-fund", "138.47", "--health", "48.39")
	require.NoError(t, err)

	out, err := runUnpay(t, r, "y\n", "", "--zus", "--date", "2026-10-18", "--reason", "the health was mistyped")
	require.NoError(t, err)
	requireOrder(t, out, "ZUS:       payment for 2026-10 on 2026-10-18: social 1788.29, Fundusz Pracy 138.47, health 48.39",
		"Take this ZUS payment out of the books? [y/N]", "✓ unpay zus 2026-10 on 2026-10-18")
	assert.Equal(t, "books: unpay zus 2026-10 on 2026-10-18\n\nReason: the health was mistyped", lastCommitMessage(t, r))
	assert.False(t, r.Exists(books.ZUSPath(books.NewDate(2026, 10, 18))))
	requireVerified(t, r)
	_, err = runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-10", "--as-expected")
	require.NoError(t, err)

	// two records that day: --for picks one, by its own name
	_, err = runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	_, err = runUnpay(t, r, "", "", "--zus", "--date", "2026-10-18", "--reason", "x", "--yes")
	assert.ErrorContains(t, err, "2026-10-18 has 2 of them (for 2026-09: social 1788.29, Fundusz Pracy 138.47, health ")
	assert.ErrorContains(t, err, "; for 2026-10: social 1788.29, Fundusz Pracy 138.47, health ")
	assert.ErrorContains(t, err, "); add --for")
	_, err = runUnpay(t, r, "", "", "--zus", "--date", "2026-10-18", "--for", "2026-09", "--reason", "for the wrong month", "--yes")
	require.NoError(t, err)
	assert.False(t, r.Exists("inputs/zus/2026/2026-10-18_2026-09.json"))
	assert.True(t, r.Exists(books.ZUSPath(books.NewDate(2026, 10, 18))))
	requireVerified(t, r)
}

// a ZUS payment of a closed month: taken out, the month's PPE changed and
// waits for its amend; one recorded there late and taken out leaves the
// month as it was closed
func TestBooksUnpayZUS_ClosedMonth(t *testing.T) {
	ctx := context.Background()
	r := septemberBooks(t)
	_, err := runZUSPaid(t, r, "--date", "2026-09-20", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	out, err := runUnpay(t, r, "", "", "--zus", "--date", "2026-09-20", "--reason", "paid from the private account", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS paid in 2026-09 changed since it was closed: social 1788.29 -> 0.00 PLN")
	assert.Contains(t, out, "take the change back (a payment recorded by mistake: aga books unpay --zus)")

	// recorded again: back as it was closed, nothing to amend
	_, err = runZUSPaid(t, r, "--date", "2026-09-20", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	_, err = runZUSPaid(t, r, "--date", "2026-09-25", "--for", "2026-09", "--social", "5", "--labour-fund", "0", "--health", "0")
	require.NoError(t, err)
	out, err = runUnpay(t, r, "", "", "--zus", "--date", "2026-09-25", "--reason", "recorded by mistake", "--yes")
	require.NoError(t, err)
	assert.NotContains(t, out, "changed since it was closed")
	verify, err := runVerify(t, r)
	require.NoError(t, err)
	assert.Equal(t, "✓ books verify\n", verify)
}

// the payment's month is open, the month it is for is closed: that month
// keeps what it was closed with, and aga says so
func TestBooksUnpayZUS_ForAClosedMonth(t *testing.T) {
	ctx := context.Background()
	r := septemberBooks(t)
	_, err := runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	out, err := runUnpay(t, r, "", "", "--zus", "--date", "2026-10-05", "--reason", "x", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-09 is closed: it keeps what it was closed with, so books period show 2026-09 goes on counting this payment for it.\n")
}

// a credit taken out: the month is short again, and zus_underpaid says so
func TestBooksUnpayZUS_Credit(t *testing.T) {
	r := newTestBooks(t)
	state, err := loadBooks(r)
	require.NoError(t, err)
	aug, _ := state.ledger.ExpectedZUS(books.NewMonth(2026, 8))
	_, err = runZUSPaid(t, r, "--date", "2026-09-10", "--for", "2026-08", "--social", "2788.29", "--labour-fund", "138.47", "--health", aug.Expected.Health.StringFixed(2))
	require.NoError(t, err)
	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--credit", "--social", "600.00")
	require.NoError(t, err)
	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)

	_, err = runUnpay(t, r, "", "", "--zus", "--date", "2026-10-05", "--for", "2026-10", "--credit", "--reason", "x", "--yes")
	assert.EqualError(t, err, "no ZUS credit on 2026-10-05 is for 2026-10 (for 2026-09: social 600.00, Fundusz Pracy 0.00, health 0.00)")
	out, err := runUnpay(t, r, "", "", "--zus", "--date", "2026-10-05", "--credit", "--reason", "ZUS took it back", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS:       credit for 2026-09 on 2026-10-05: social 600.00")
	assert.Equal(t, "books: unpay zus credit 2026-09 on 2026-10-05\n\nReason: ZUS took it back", lastCommitMessage(t, r))
	show, err := runPeriodShow(t, r, "2026-09", false)
	require.NoError(t, err)
	assert.Contains(t, show, "recorded social 1188.29 of 1788.29 (600.00 short)")
	assert.Contains(t, show, "or take a payment recorded wrong out (aga books unpay --zus --date YYYY-MM-DD --for 2026-09 --reason …) and record it again")
	assert.True(t, r.Exists(books.ZUSPath(books.NewDate(2026, 10, 5))), "the cash payment stays")
}

func TestBooksUnpayZUS_Refused(t *testing.T) {
	r := newTestBooks(t)
	_, err := runUnpay(t, r, "", "", "--zus", "--date", "2026-10-18", "--reason", "x", "--yes")
	assert.EqualError(t, err, "no ZUS payment is recorded on 2026-10-18")
	_, err = runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-10", "--social", "1", "--labour-fund", "0", "--health", "0")
	require.NoError(t, err)
	_, err = runUnpay(t, r, "", "", "--zus", "--date", "2026-10-18", "--for", "2026-09", "--reason", "x", "--yes")
	assert.EqualError(t, err, "no ZUS payment on 2026-10-18 is for 2026-09 (for 2026-10: social 1.00, Fundusz Pracy 0.00, health 0.00)")
	_, err = runUnpay(t, r, "", "", "--zus", "--date", "2026-10-18", "--credit", "--reason", "x", "--yes")
	assert.EqualError(t, err, "no ZUS credit is recorded on 2026-10-18")
	_, err = runUnpay(t, r, "", "FV/2026/09/001", "--zus", "--date", "2026-10-18", "--reason", "x", "--yes")
	assert.EqualError(t, err, "--zus takes a ZUS payment out: give no invoice number")
	_, err = runUnpay(t, r, "", "", "--date", "2026-10-18", "--credit", "--reason", "x", "--yes")
	assert.EqualError(t, err, "--for and --credit go with --zus")
	_, err = runUnpay(t, r, "", "", "--date", "2026-10-18", "--reason", "x", "--yes")
	assert.EqualError(t, err, "give the invoice number, or --zus for a ZUS payment")

	// one date, month and kind twice, written by hand
	require.NoError(t, r.WriteFile("inputs/zus/2026/2026-10-18_2026-10.json", []byte(`{"schema":"zus-payment/v1","date":"2026-10-18","for_month":"2026-10","social":"2","labour_fund":"0","health":"0"}`)))
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "hand edit", ""))
	_, err = runUnpay(t, r, "", "", "--zus", "--date", "2026-10-18", "--for", "2026-10", "--reason", "x", "--yes")
	assert.EqualError(t, err, "2026-10-18 has two records for 2026-10 (inputs/zus/2026/2026-10-18.json, inputs/zus/2026/2026-10-18_2026-10.json): one date, month and kind is one record; join them by hand and run books replay")

	// zus-paid points to unpay for the same key
	_, err = runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-10", "--social", "1")
	assert.EqualError(t, err, "a ZUS payment for 2026-10 on 2026-10-18 is already recorded; if you paid again that day, take it out (aga books unpay --zus --date 2026-10-18 --for 2026-10 --reason …) and record the sum")
}

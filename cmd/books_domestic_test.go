package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/cli"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// domesticJSON is a PLN invoice to a Polish business at 23%, issued on
// issued for the services of to's month
func domesticJSON(number, issued, to, net, vat, gross string) string {
	sum := sha256.Sum256([]byte(number + to + net))
	return fmt.Sprintf(`{
  "schema": "sale-invoice/v1",
  "number": %q,
  "issue_date": %q,
  "service_period": {"from": "%s-01", "to": %q},
  "currency": "PLN",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "ACME Sp. z o.o.", "country": "PL", "nip": "5260250274"},
  "items": [{"name": "Software development", "quantity": "1", "unit": "service", "net_price": %q, "vat_rate": "23"}],
  "net_total": %q,
  "vat": [{"rate": "23", "net": %q, "vat": %q}],
  "gross_total": %q,
  "vat_treatment": "domestic",
  "source": {"file": "invoice.pdf", "sha256": %q}
}`, number, issued, to[:7], to, net, net, net, vat, gross, hex.EncodeToString(sum[:]))
}

// a payment of a domestic sale before its invoice was issued is an advance,
// which books pay refuses; one after it is recorded
func TestBooksPay_DomesticAdvanceRefused(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/10/007", "2026-10-25", "2026-11-30", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)
	assert.ErrorContains(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-10-20", "--amount", "500"),
		"the payment of 2026-10-20 is before the invoice was issued on 2026-10-25, in a month before its services end on 2026-11-30: an advance")
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-10-28", "--amount", "500"))
	assert.Equal(t, "PLN", readPayment(t, r, "2026-10-28", "FV/2026/10/007", 1).Currency)
}

// a domestic sale-invoice/v1 JSON goes through books import and replays
// under either method: at completion on accrual, when paid on the cash
// method
func TestBooksImport_DomesticJSONBothMethods(t *testing.T) {
	for method, want := range map[string]string{"accrual": "2026-10 completion", "cash": "2026-11 payment"} {
		t.Run(method, func(t *testing.T) {
			r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", method)
			invoice := domesticJSON("FV/2026/10/007", "2026-11-02", "2026-10-31", "1000.00", "230.00", "1230.00")
			if method == "cash" {
				invoice = strings.Replace(invoice, `"vat_treatment": "domestic"`, `"vat_treatment": "domestic", "cash_method": true`, 1)
			}
			_, err := runImport(t, r, "", writeInvoice(t, invoice), "--yes")
			require.NoError(t, err)
			require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-10", "--amount", "1230.00"))
			state, err := loadBooks(r)
			require.NoError(t, err)
			var got []string
			for _, s := range state.ledger.Sales {
				if s.Invoice.Number == "FV/2026/10/007" {
					for _, p := range s.VAT {
						got = append(got, p.Period.String()+" "+p.Cause)
					}
				}
			}
			assert.Equal(t, []string{want}, got)
		})
	}
}

// a payment before the invoice was issued, after its services ended or in
// the month they end, is no advance: books pay records it, and invoice list
// and aga next show the sale paid
func TestBooksPay_DomesticBeforeIssue(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01")
	booksToday = func() books.Date { return books.NewDate(2026, 11, 10) }
	_, err := runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/10/007", "2026-11-05", "2026-10-31", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-10-20", "--amount", "230"), "in the month the services end")
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-02", "--amount", "1000"), "after they ended")
	assert.NotContains(t, runNext(t), "FV/2026/10/007: ", "nothing left to pay")
	assert.Contains(t, runList(t, r), "paid")
}

// a note is not counted among the books' problems on a commit
func TestPrintProblemHint_NotesLeftOut(t *testing.T) {
	var b strings.Builder
	printProblemHint(&b, cli.NewPainter(false), []books.Problem{{Kind: books.KindCashMarker, Subject: "invoice FV/1", Message: "a note"}})
	assert.Empty(t, b.String())
	printProblemHint(&b, cli.NewPainter(false), []books.Problem{{Kind: books.KindCashMarker, Subject: "invoice FV/1", Message: "a note"},
		{Kind: books.KindInvalidInput, Subject: "invoice FV/2", Message: "a problem"}})
	assert.Contains(t, b.String(), "1 problem(s) in the books")
	assert.NotContains(t, b.String(), "a note")
}

// once the books hold an invoice with a KSeF number, a sale of either kind
// issued from its date without one is warned of at import, not at close
func TestBooksImport_KSeFNumberWarnedAtImport(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01")
	booksToday = func() books.Date { return books.NewDate(2026, 11, 10) }
	runImportErr := func(json string, args ...string) string {
		t.Helper()
		o := &booksImportOptions{}
		parseOpts(t, o, append(args, "--yes")...)
		require.NoError(t, o.parse())
		s, _, errOut := testStreams("")
		require.NoError(t, o.run(context.Background(), r, writeInvoice(t, json), s))
		return errOut.String()
	}
	// before any KSeF invoice: nothing to warn of
	assert.Empty(t, runImportErr(invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")))
	assert.Empty(t, runImportErr(invoiceJSON("FV/2026/10/001", "2026-10-31", "1000.00"), "--ksef-number", "5555555555-20261005-0A1B2C3D4E5F-01"))

	warn := runImportErr(domesticJSON("FV/2026/10/007", "2026-11-02", "2026-10-31", "1000.00", "230.00", "1230.00"))
	assert.Contains(t, warn, "invoice FV/2026/10/007 is issued on or after")
	assert.Contains(t, warn, "its month will not close until its KSeF number is recorded (aga books set-ksef FV/2026/10/007 <KSeF number>)")
	assert.Contains(t, warn, "an invoice issued outside KSeF from that date cannot be booked yet")
	assert.Contains(t, runImportErr(invoiceJSON("FV/2026/10/008", "2026-10-31", "500.00")), "invoice FV/2026/10/008 is issued on or after", "an EU sale too")
}

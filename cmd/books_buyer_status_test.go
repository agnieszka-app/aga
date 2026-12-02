package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	wlfake "github.com/agnieszka-app/aga/internal/whitelist/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runBuyerStatus(t *testing.T, r *repo.Repo, number string) (string, error) {
	t.Helper()
	o := &booksBuyerStatusOptions{invoice: number}
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// cashSaleBooks are cash-method books holding the Polish sale FV/2026/10/007,
// imported from its JSON and unpaid, on day; the fake white list answers
func cashSaleBooks(t *testing.T, day books.Date) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "cash")
	invoice := strings.Replace(domesticJSON("FV/2026/10/007", "2026-11-02", "2026-10-31", "1000.00", "230.00", "1230.00"),
		`"vat_treatment": "domestic"`, `"vat_treatment": "domestic", "cash_method": true`, 1)
	_, err := runImport(t, r, "", writeInvoice(t, invoice), "--yes")
	require.NoError(t, err)
	booksToday = func() books.Date { return day }
	polishEntries(fakeWhiteList(t))
	return r
}

// a sale imported from its JSON has no status: aga next asks for it, the
// command records it, and the step is gone; revert takes it back
func TestBooksBuyerStatus(t *testing.T) {
	r := cashSaleBooks(t, books.NewDate(2026, 11, 20))
	next := runNext(t)
	assert.Contains(t, next, "Record the VAT status of your Polish buyers")
	assert.Contains(t, next, "aga books buyer-status FV/2026/10/007")
	assert.Contains(t, next, "the VAT still unpaid on 2027-04-28, day 180, is due on that day")

	out, err := runBuyerStatus(t, r, "FV/2026/10/007")
	require.NoError(t, err)
	assert.Contains(t, out, "active on 2026-10-31 (request ")
	assert.Contains(t, out, "An active VAT payer: under the cash method the VAT of FV/2026/10/007 is due as it is paid, with no limit of 180 days.")
	assert.Equal(t, "books: buyer-status FV/2026/10/007", lastCommitMessage(t, r))
	path := books.BuyerStatusPath(2026, "FV/2026/10/007")
	data, err := r.ReadFile(path)
	require.NoError(t, err)
	b, err := books.Decode[books.BuyerStatus](data)
	require.NoError(t, err)
	assert.Equal(t, "5260250274 2026-10-31 active", b.NIP+" "+b.ForDate.String()+" "+b.Status)
	assert.NotContains(t, runNext(t), "Record the VAT status of your Polish buyers")
	requireClean(t, r)
	requireVerified(t, r)

	_, err = runRevert(t, r, headHash(t, r)[:7], "", "--yes")
	require.NoError(t, err)
	assert.False(t, r.Exists(path))
	assert.Contains(t, runNext(t), "aga books buyer-status FV/2026/10/007")
}

// a buyer that is not active: what day 180 means for the sale
func TestBooksBuyerStatus_NotActive(t *testing.T) {
	r := cashSaleBooks(t, books.NewDate(2026, 11, 20))
	f := fakeWhiteList(t)
	f.Add("5260250274", wlfake.Entry{Name: "ACME SPÓŁKA Z OGRANICZONĄ ODPOWIEDZIALNOŚCIĄ", Status: wlfake.Exempt, ResidenceAddress: "ŚWIĘTOKRZYSKA 12, 00-916 WARSZAWA"})
	out, err := runBuyerStatus(t, r, "FV/2026/10/007")
	require.NoError(t, err)
	assert.Contains(t, out, "Not an active VAT payer: under the cash method the VAT of FV/2026/10/007 still unpaid on 2027-04-28, day 180, is due then (art. 21 ust. 1 pkt 2).")
}

func TestBooksBuyerStatus_Refusals(t *testing.T) {
	r := cashSaleBooks(t, books.NewDate(2026, 10, 20))
	_, err := runBuyerStatus(t, r, "FV/2026/10/007")
	assert.EqualError(t, err, "the services of FV/2026/10/007 end on 2026-10-31: ask then, as the register answers about no day ahead")

	booksToday = func() books.Date { return books.NewDate(2026, 11, 20) }
	f := fakeWhiteList(t)
	f.Fail(500, "", "")
	before := headHash(t, r)
	_, err = runBuyerStatus(t, r, "FV/2026/10/007")
	assert.ErrorContains(t, err, "nothing is written: run the command again later")
	assert.Equal(t, before, headHash(t, r))
	assert.False(t, r.Exists(books.BuyerStatusPath(2026, "FV/2026/10/007")))

	polishEntries(fakeWhiteList(t))
	_, err = runBuyerStatus(t, r, "FV/2026/10/007")
	require.NoError(t, err)
	_, err = runBuyerStatus(t, r, "FV/2026/10/007")
	assert.EqualError(t, err, "the books hold the VAT status of the buyer of FV/2026/10/007 already (inputs/sales/2026/FV-2026-10-007.buyer-status.json)")

	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes")
	require.NoError(t, err)
	_, err = runBuyerStatus(t, r, "FV/2026/09/002")
	assert.EqualError(t, err, "invoice FV/2026/09/002 is taxed in the buyer's country: the VAT status of its buyer does not change its VAT")
	_, err = runBuyerStatus(t, r, "FV/2026/09/999")
	assert.EqualError(t, err, "invoice FV/2026/09/999 is not in the books")
}

// on accrual the status is kept, and the command says it changes nothing
func TestBooksBuyerStatus_Accrual(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01")
	_, err := runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/10/007", "2026-11-02", "2026-10-31", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)
	booksToday = func() books.Date { return books.NewDate(2026, 11, 20) }
	polishEntries(fakeWhiteList(t))
	assert.NotContains(t, runNext(t), "Record the VAT status of your Polish buyers")
	out, err := runBuyerStatus(t, r, "FV/2026/10/007")
	require.NoError(t, err)
	assert.Contains(t, out, "FV/2026/10/007 is on accrual: its VAT is due when the services end, whatever the status")
}

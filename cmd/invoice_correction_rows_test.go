package cmd

import (
	"bytes"
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInvoiceList_Corrections(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	original := loadSale(t, r, issued)
	total := original.Draft.NetTotal()
	require.NoError(t, runPay(t, r, issued, "--date", "2026-10-06", "--amount", total.StringFixed(2)))
	_, err := runCorrect(t, r, issued, "--cause", "later", "--qty", "0.5", "--reason", "half the month")
	require.NoError(t, err)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)

	rows := listJSON(t, r)
	kor := rows[corrected]
	assert.Equal(t, invoices.StateBooked, kor.State)
	assert.Equal(t, issued, kor.Corrects)
	half := books.NewMoney(total.Div(total.Add(total.Decimal).Div(total.Decimal)))
	assert.Equal(t, "-"+half.StringFixed(2), kor.Amount.StringFixed(2), "a correction's amount is its difference")
	fv := rows[issued]
	assert.Equal(t, invoices.StateOverpaid, fv.State, "paid in full before the discount")
	require.NotNil(t, fv.OwedBack)
	assert.Equal(t, half.StringFixed(2), fv.OwedBack.StringFixed(2))

	table := runList(t, r)
	assert.Contains(t, table, "booked, corrects FV/2026/10/001")
	assert.Contains(t, table, "overpaid, owed back ("+half.StringFixed(2)+")")
	assert.NotContains(t, runList(t, r, "--todo"), corrected, "nothing waits for you")

	var out bytes.Buffer
	require.NoError(t, showInvoice(r, issued, &out))
	assert.Contains(t, out.String(), "Correction:    KOR/2026/10/001 -"+half.StringFixed(2)+" EUR, booked")
	assert.Contains(t, out.String(), "Owed back:     "+half.StringFixed(2)+" EUR")
	out.Reset()
	require.NoError(t, showInvoice(r, corrected, &out))
	assert.Contains(t, out.String(), "Corrects:      FV/2026/10/001")
}

func TestInvoiceFetch_SkipsOwnCorrections(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--zero", "--reason", "issued twice")
	require.NoError(t, err)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)

	_, _, err = runFetch(t, r)
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	for _, k := range recs.KSeFSales {
		assert.NotEqual(t, corrected, k.Number, "aga's own correction is no sale issued elsewhere")
	}
}

func TestExistingSales_ZeroAndANewInvoice(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--period", "2026-11", "--reason", "wrong month")
	require.NoError(t, err)
	next := loadSale(t, r, corrected).FollowedBy
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)

	state, err := loadBooks(r)
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	flags := map[string]string{}
	for _, e := range existingSales(recs, state.ledger, "") {
		flags[e.Number] = map[bool]string{true: "correction", false: ""}[e.Correction] + map[bool]string{true: "zeroed", false: ""}[e.Zeroed]
	}
	assert.Equal(t, map[string]string{issued: "zeroed", corrected: "correction", next: ""}, flags)

	c, err := invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)
	due, ok := invoices.DueMonth(c, existingSales(recs, state.ledger, ""), books.NewDate(2026, 12, 28))
	require.True(t, ok)
	assert.Equal(t, "2026-12", due.Month.String(), "the new invoice gives the client's month")
}

func TestCloseBlockers_Corrections(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")
	r := septemberBooks(t)
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	state, err := loadBooks(r)
	require.NoError(t, err)

	sept := books.Period{From: books.NewDate(2026, 9, 1), To: books.NewDate(2026, 9, 30)}
	rec := func(cause string, issue books.Date) invoices.SaleRecord {
		return invoices.SaleRecord{Draft: fa3.Draft{ServicePeriod: sept, IssueDate: issue, Correction: &fa3.Correction{Cause: cause}}}
	}
	assert.Equal(t, "2026-09", blockedMonth(invoices.SaleRecord{Draft: fa3.Draft{ServicePeriod: sept}}, state).String())
	assert.Equal(t, "2026-10", blockedMonth(rec(books.CauseMistake, books.NewDate(2026, 11, 4)), state).String(),
		"a mistake in a closed month blocks the first open month")
	assert.Equal(t, "2026-11", blockedMonth(rec(books.CauseLater, books.NewDate(2026, 11, 4)), state).String(),
		"a later cause blocks the month of the correction")

	// a correction with KSeF blocks its month
	r2, orig := bookedSale(t)
	kor := correctionRecord(t, r2, orig, books.CauseMistake, "-100")
	sentCorrection(t, r2, kor, ksef.StatusPending)
	require.NoError(t, commitBooks(ctx, r2, s, "sent", ""))
	state2, err := loadBooks(r2)
	require.NoError(t, err)
	blockers, err := closeBlockers(r2, state2, books.NewMonth(2026, 10))
	require.NoError(t, err)
	assert.Contains(t, blockers, "invoice KOR/2026/10/001 for 2026-10 is pending in KSeF and not in the books: aga invoice issue KOR/2026/10/001")
}

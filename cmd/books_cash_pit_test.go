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

// switchToCash records kasowy PIT for 2026 in the books by hand
func switchToCash(t *testing.T, r *repo.Repo) {
	t.Helper()
	require.NoError(t, r.WriteFile(books.PITMethodPath(2026), []byte(`{"schema":"pit-method/v1","year":2026,"method":"cash","recorded_on":"2026-02-10"}`)))
}

func TestKasowyPIT_StoredDifferencesAndRefusals(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")

	// under accrual the payment stores its exchange difference
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	require.NotNil(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference)

	switchToCash(t, r)
	require.NoError(t, commitBooks(ctx, r, s, "pit-method 2026 cash", ""))
	state, err := loadBooks(r)
	require.NoError(t, err)
	var msgs []string
	for _, p := range state.ledger.Problems {
		msgs = append(msgs, books.ProblemText(p))
	}
	assert.Contains(t, strings.Join(msgs, "\n"), "the payment of 2026-10-05 has a stored exchange difference, but under kasowy PIT a payment is revenue at its own rate and has none")

	// fx-fetch removes it
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	assert.Nil(t, readPayment(t, r, "2026-10-05", "FV/2026/09/001", 1).FXDifference)

	_, err = runSetFX(t, r, "FV/2026/09/001", "--payment", "2026-10-05", "--none", "--reason", "booked before")
	assert.EqualError(t, err, "invoice FV/2026/09/001 uses kasowy PIT: each payment is revenue at its own rate and has no exchange difference")
	err = (&booksSetEnteredOptions{invoice: "FV/2026/09/001", date: "2026-10-06"}).run(ctx, r, s)
	assert.EqualError(t, err, "invoice FV/2026/09/001 uses kasowy PIT: its register lines are entered on their payment dates")

	// a cash invoice: a note at import, no late-entry warning, no exchange difference to waive
	out, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Note: kasowy PIT: the invoice is revenue when it is paid, each payment on its own date (aga books pay).\n")
	assert.NotContains(t, out, "(§ 6)")
	assert.EqualError(t, runPay(t, r, "FV/2026/09/002", "--date", "2026-10-05", "--amount", "100", "--no-fx-difference", "--reason", "booked before"),
		"invoice FV/2026/09/002 uses kasowy PIT: each payment is revenue at its own rate and has no exchange difference")
}

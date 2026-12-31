package cmd

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// arrears and the current month paid on one day: two records, both counted
// for their months and both deducted in the payment's month
func TestBooksZUSPaid_TwoMonthsOneDay(t *testing.T) {
	r := newTestBooks(t)
	_, err := runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	_, err = runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-10", "--as-expected")
	require.NoError(t, err)
	assert.Equal(t, "books: zus-paid 2026-10-18 for 2026-10", lastCommitMessage(t, r))
	assert.True(t, r.Exists("inputs/zus/2026/2026-10-18.json"))
	assert.True(t, r.Exists("inputs/zus/2026/2026-10-18_2026-10.json"))

	_, err = runZUSPaid(t, r, "--date", "2026-10-18", "--for", "2026-10", "--social", "1")
	assert.ErrorContains(t, err, "a ZUS payment for 2026-10 on 2026-10-18 is already recorded; ")

	state, err := loadBooks(r)
	require.NoError(t, err)
	for _, m := range []books.Month{books.NewMonth(2026, 9), books.NewMonth(2026, 10)} {
		z, _ := state.ledger.ExpectedZUS(m)
		assert.Equal(t, z.Expected.SocialTotal.StringFixed(2), z.Paid.Social.StringFixed(2), m)
		assert.Equal(t, z.HealthDue().StringFixed(2), z.Paid.Health.StringFixed(2), m)
	}
	for _, p := range state.ledger.Problems {
		assert.NotEqual(t, books.KindZUSUnderpaid, p.Kind, books.ProblemText(p))
	}
	assert.Equal(t, "3576.58", state.ledger.Export(books.NewMonth(2026, 10)).PIT.SocialPaid.StringFixed(2), "both deducted in October")
	requireVerified(t, r)
}

// two credits on one day, for two months, and the cash rest beside them
func TestBooksZUSPaid_TwoCreditsOneDay(t *testing.T) {
	r := newTestBooks(t)
	state, err := loadBooks(r)
	require.NoError(t, err)
	aug, _ := state.ledger.ExpectedZUS(books.NewMonth(2026, 8))
	_, err = runZUSPaid(t, r, "--date", "2026-09-10", "--for", "2026-08", "--social", "2788.29", "--labour-fund", "138.47", "--health", aug.Expected.Health.StringFixed(2))
	require.NoError(t, err)

	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--credit", "--social", "600.00")
	require.NoError(t, err)
	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-10", "--credit", "--social", "400.00")
	require.NoError(t, err)
	assert.True(t, r.Exists("inputs/zus/2026/2026-10-05.credit.json"))
	assert.True(t, r.Exists("inputs/zus/2026/2026-10-05_2026-10.credit.json"))
	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	assert.True(t, r.Exists(books.ZUSPath(books.NewDate(2026, 10, 5))))

	state, err = loadBooks(r)
	require.NoError(t, err)
	assert.Equal(t, "1188.29", state.ledger.Export(books.NewMonth(2026, 10)).PIT.SocialPaid.StringFixed(2), "the credits are not deducted")
	requireVerified(t, r)
}

package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitCallsOf runs f and returns how many git processes it started
func gitCallsOf(t *testing.T, f func()) int64 {
	t.Helper()
	before := repo.GitCalls()
	f()
	return repo.GitCalls() - before
}

// how many git processes a command starts, with the identity of TestMain
// (all four GIT_* variables; a user whose identity is in git's config has
// one call more per command, the lookup). A failure means a command starts
// git more often than it did: find the new call (TESTING.md says how) and
// read what it asks from what the command already has, or raise the count
// here when the call is needed.
func TestGitCalls(t *testing.T) {
	ctx := context.Background()

	t.Run("books pay", func(t *testing.T) {
		r := newTestBooks(t)
		_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
		require.NoError(t, err)
		calls := gitCallsOf(t, func() {
			require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
		})
		assert.Equal(t, int64(3), calls, "books pay: status, add, commit")
	})

	t.Run("period close", func(t *testing.T) {
		r := septemberBooks(t)
		s, _, _ := testStreams("")
		calls := gitCallsOf(t, func() {
			require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
		})
		assert.Equal(t, int64(4), calls, "period close: status, add, commit, tag")
	})

	t.Run("revert", func(t *testing.T) {
		r := newTestBooks(t)
		for range 5 {
			require.NoError(t, r.WriteFile("inputs/note.json", []byte(time.Now().String())))
			_, err := r.Commit(ctx, "books: replay")
			require.NoError(t, err)
		}
		calls := gitCallsOf(t, func() { listRevert(t, r) })
		assert.Equal(t, int64(2), calls, "aga revert: the history and the changes above the stop")
	})

	t.Run("invoice book walk", func(t *testing.T) {
		r, f := issueBooks(t, "prod")
		fixture := string(purchaseFixture(t))
		for i, p := range []struct{ number, ksefNumber string }{
			{"FV/0500/10/2026", "1234563218-20261001-0A1B2C3D4E5F-02"},
			{"FV/0600/10/2026", "1234563218-20261002-0A1B2C3D4E5F-03"},
		} {
			f.AddPurchase(fake.Purchase{KSeFNumber: p.ksefNumber, InvoiceNumber: p.number, SellerNIP: "1234563218",
				SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN", IssueDate: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
				Invoicing: time.Date(2026, 10, 1+i, 9, 0, 0, 0, time.UTC), Net: "816.66", VAT: "161.33", Gross: "977.99",
				XML: []byte(strings.Replace(fixture, "<P_2>FV/0412/09/2026</P_2>", "<P_2>"+p.number+"</P_2>", 1))})
		}
		_, _, err := runFetch(t, r)
		require.NoError(t, err)
		var out string
		calls := gitCallsOf(t, func() {
			out, err = runWalk(t, r, "y\ny\n")
			require.NoError(t, err)
		})
		require.Contains(t, out, "✓ booked: 2, skipped: 0")
		assert.Equal(t, int64(9), calls,
			"the walk of 2 purchases answered y: status at the start, then per purchase status to show it, status, add and commit to book it")
	})
}

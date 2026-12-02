package cmd

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitRevert reverts commits of the books with plain git, as a user might,
// which loses the record of a send
func gitRevert(t *testing.T, r *repo.Repo, commits ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.Dir(), "revert", "--no-edit"}, commits...)...)
	// the test's home has no git identity, and git's guess from the host
	// name fails on a host without a domain
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=aga test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=aga test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

// sentThenReverted are books whose issue of FV/2026/10/001 was reverted with
// git: the draft stays, KSeF has the invoice
func sentThenReverted(t *testing.T) (*repo.Repo, *fake.Server) {
	t.Helper()
	r, f := issuedSale(t, "prod")
	gitRevert(t, r, "HEAD")
	require.Equal(t, invoices.StateDraft, issueState(t, r), "the books forgot the send")
	return r, f
}

// the record of the send of issued, which must exist
func issuedJournal(t *testing.T, r *repo.Repo, number string) *ksef.Submission {
	t.Helper()
	sub, err := saleJournal(r, loadSale(t, r, number))
	require.NoError(t, err)
	require.NotNil(t, sub)
	return sub
}

func TestInvoiceIssue_TakeOverAfterRevert(t *testing.T) {
	r, f := sentThenReverted(t)
	invs := f.Invoices()
	require.Len(t, invs, 1)

	out, _, err := runIssue(t, r, "y\n")
	require.NoError(t, err)
	assert.Contains(t, out, "Invoice FV/2026/10/001 is in KSeF already (KSeF "+invs[0].KSeFNumber+", accepted ")
	assert.Contains(t, out, "aga takes it over from KSeF; nothing is sent.")
	assert.Contains(t, out, "Invoice:   FV/2026/10/001, issued 2026-10-06\n")
	assert.Contains(t, out, "Take it over and book it? [y/N] ")
	assert.NotContains(t, out, "legal invoice in KSeF production")
	assert.Equal(t, 1, f.Count("POST /sessions/online"), "nothing is sent again")
	assert.Equal(t, "invoice: issue FV/2026/10/001 (KSeF "+invs[0].KSeFNumber+"), taken over from KSeF", lastCommitMessage(t, r))
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	requireClean(t, r)
	requireVerified(t, r)

	xml, err := r.ReadFile(books.DocumentPath(2026, issued, ".xml"))
	require.NoError(t, err)
	assert.Equal(t, invs[0].XML, xml, "KSeF's bytes")
	sub := issuedJournal(t, r, issued)
	assert.NotNil(t, sub.TakenOverAt)
	assert.Equal(t, invs[0].KSeFNumber, sub.KSeFNumber)
	assert.Empty(t, sub.UPOFile, "no session, no UPO")
	assert.False(t, r.Exists(books.DocumentPath(2026, issued, ".upo.xml")))

	_, errOut, err := runIssue(t, r, "")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF and in the books already")
}

func TestInvoiceIssue_TakeOverDeclined(t *testing.T) {
	r, f := sentThenReverted(t)
	before := head(t, r)
	_, _, err := runIssue(t, r, "n\n")
	require.ErrorIs(t, err, errCancelled)
	assert.Equal(t, before, head(t, r))
	requireClean(t, r)
	assert.Equal(t, invoices.StateDraft, issueState(t, r))
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestInvoiceIssue_TakeOverNoBook(t *testing.T) {
	r, f := sentThenReverted(t)
	out, _, err := runIssue(t, r, "y\n", "--no-book")
	require.NoError(t, err)
	assert.Contains(t, out, "Take it over? [y/N] ")
	assert.Contains(t, out, "Book it with: aga invoice book FV/2026/10/001\n")
	assert.Equal(t, "invoice: issue FV/2026/10/001 (KSeF "+f.Invoices()[0].KSeFNumber+"), taken over from KSeF, not booked", lastCommitMessage(t, r))
	assert.Equal(t, invoices.StateAccepted, issueState(t, r))
	requireVerified(t, r)

	_, err = runBook(t, r, issued, "", "--yes")
	require.NoError(t, err, "a taken-over send has no UPO to wait for")
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
}

// the books refuse the booking now: the invoice is taken over all the same,
// and booked once that is fixed
func TestInvoiceIssue_TakeOverNotBooked(t *testing.T) {
	r, f := sentThenReverted(t)
	rec := loadSale(t, r, issued)
	rec.Booking = invoices.Booking{ItemRates: map[string]string{"1": "7"}}
	require.NoError(t, writeRecord(r, rec.Path(), rec))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "a rate the books refuse", ""))

	out, _, err := runIssue(t, r, "", "--yes")
	require.Error(t, err)
	assert.Contains(t, out, "the books do not take it now: ")
	assert.Contains(t, err.Error(), "but booking it failed: ")
	assert.Contains(t, err.Error(), "book it with aga invoice book FV/2026/10/001")
	assert.Equal(t, "invoice: issue FV/2026/10/001 (KSeF "+f.Invoices()[0].KSeFNumber+"), taken over from KSeF, not booked", lastCommitMessage(t, r))
	assert.Equal(t, invoices.StateAccepted, issueState(t, r))
	requireClean(t, r)
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestInvoiceIssue_KSeFHasAnotherInvoice(t *testing.T) {
	t.Run("written by aga, another price", func(t *testing.T) {
		r, f := issueBooks(t, "prod")
		rec := loadSale(t, r, issued)
		d := rec.Draft
		d.Items = append([]books.InvoiceItem(nil), d.Items...)
		d.Items[0].NetPrice = books.NewMoney(d.Items[0].NetPrice.Add(decimal.NewFromInt(1)))
		seedSent(t, f, d, fa3.SystemInfoPrefix+" 0.9.1", takenKSeF)
		before := head(t, r)

		_, _, err := runIssue(t, r, "", "--yes")
		assert.ErrorContains(t, err, "KSeF already has invoice FV/2026/10/001 from this seller (KSeF "+takenKSeF+"), written by aga, and it differs from this draft in: items.")
		assert.ErrorContains(t, err, "aga invoice new --replace FV/2026/10/001 --number <new>")
		assert.Zero(t, f.Count("POST /sessions/online"))
		assert.Equal(t, before, head(t, r))
		requireClean(t, r)
	})
	t.Run("issued elsewhere", func(t *testing.T) {
		r, f := issueBooks(t, "prod")
		seedSent(t, f, loadSale(t, r, issued).Draft, "inFakt", takenKSeF)
		_, _, err := runIssue(t, r, "", "--yes")
		assert.EqualError(t, err, "The number FV/2026/10/001 is taken in KSeF by an invoice issued elsewhere (KSeF "+takenKSeF+"); give the draft another number with aga invoice new --replace FV/2026/10/001 --number <new>")
		assert.Zero(t, f.Count("POST /sessions/online"))
		requireClean(t, r)
	})
}

// the lookup misses (KSeF has not indexed it, or the issue date differs):
// KSeF refuses the fresh XML as a duplicate, and aga takes the original over
// with the UPO of its session
func TestInvoiceIssue_TakeOverAfterADuplicate(t *testing.T) {
	r, f := sentThenReverted(t)
	faNow = func() time.Time { return time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC) } // a fresh XML in other bytes
	f.MetadataDelay = 1

	_, _, err := runIssue(t, r, "y\n")
	require.NoError(t, err)
	invs := f.Invoices()
	require.Len(t, invs, 2)
	assert.Equal(t, 440, invs[1].Status.Code)
	assert.False(t, f.SessionOpen(invs[1].Session), "the duplicate's session is closed")
	assert.Equal(t, "invoice: issue FV/2026/10/001 (KSeF "+invs[0].KSeFNumber+"), taken over from KSeF", lastCommitMessage(t, r))
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))

	xml, err := r.ReadFile(books.DocumentPath(2026, issued, ".xml"))
	require.NoError(t, err)
	assert.Equal(t, invs[0].XML, xml, "KSeF's bytes replace the fresh XML")
	sub := issuedJournal(t, r, issued)
	assert.NotNil(t, sub.TakenOverAt)
	assert.Equal(t, invs[0].Session, sub.SessionReference, "the original's session")
	assert.Equal(t, "FV-2026-10-001.upo.xml", sub.UPOFile, "its UPO came")
	require.Len(t, sub.PreviousAttempts, 1)
	assert.Equal(t, "duplicate", sub.PreviousAttempts[0].Reason)
	assert.Equal(t, invs[1].Session, sub.PreviousAttempts[0].SessionReference)
	requireClean(t, r)
	requireVerified(t, r)
}

// KSeF could not be asked about the original after the 440: the send stays
// rejected, and the next run looks it up and takes it over
func TestInvoiceIssue_DuplicateLookedUpAgain(t *testing.T) {
	r, f := sentThenReverted(t)
	invs := f.Invoices()
	api, _ := booksAPI(t, r)
	_, err := api.DownloadInvoice(context.Background(), invs[0].KSeFNumber, invs[0].Hash)
	require.NoError(t, err)
	f.DownloadsBefore429 = f.Downloads() // the original's download after the 440 fails
	faNow = func() time.Time { return time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC) }
	f.MetadataDelay = 1

	_, _, err = runIssue(t, r, "y\n")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "give this invoice a new number")
	assert.NotContains(t, err.Error(), "fix the draft")
	assert.Equal(t, invoices.StateRejected, issueState(t, r))
	requireClean(t, r)

	f.DownloadsBefore429 = 0
	_, _, err = runIssue(t, r, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	sub := issuedJournal(t, r, issued)
	assert.NotNil(t, sub.TakenOverAt)
	require.Len(t, sub.PreviousAttempts, 1, "the refused send's attempt is kept")
	assert.Equal(t, "duplicate", sub.PreviousAttempts[0].Reason)
	assert.False(t, f.SessionOpen(f.Invoices()[1].Session), "its session is closed")
	assert.Equal(t, 2, f.Count("POST /sessions/online"))
	requireVerified(t, r)
}

func TestInvoiceIssue_TakeOverACorrection(t *testing.T) {
	r, f := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--cause", "later", "--qty", "0.5", "--reason", "half the month, as agreed")
	require.NoError(t, err)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	gitRevert(t, r, "HEAD")
	require.Equal(t, invoices.StateDraft, stateOf(t, r, corrected))

	out, err := runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Correction KOR/2026/10/001 of FV/2026/10/001")
	assert.Contains(t, lastCommitMessage(t, r), "invoice: issue KOR/2026/10/001 (KSeF ")
	assert.Contains(t, lastCommitMessage(t, r), "), taken over from KSeF")
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	assert.Equal(t, 2, f.Count("POST /sessions/online"), "the invoice and the correction, each once")
	requireClean(t, r)
	requireVerified(t, r)
}

// a correction to zero with its new invoice, both reverted: the correction
// is taken over, then its new invoice
func TestInvoiceIssue_TakeOverACorrectionAndItsNewInvoice(t *testing.T) {
	r, f := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--period", "2026-11", "--reason", "wrong month")
	require.NoError(t, err)
	next := loadSale(t, r, corrected).FollowedBy
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	require.Equal(t, invoices.StateOutstanding, stateOf(t, r, next))
	sends := f.Count("POST /sessions/online")
	gitRevert(t, r, "HEAD", "HEAD~1")
	require.Equal(t, invoices.StateDraft, stateOf(t, r, corrected))
	require.Equal(t, invoices.StateDraft, stateOf(t, r, next))

	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, next))
	assert.Equal(t, sends, f.Count("POST /sessions/online"), "nothing is sent again")
	requireClean(t, r)
	requireVerified(t, r)
}

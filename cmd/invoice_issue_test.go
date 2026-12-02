package cmd

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const issued = "FV/2026/10/001"

// issueBooks are books with the draft FV/2026/10/001 and a fake KSeF in env
func issueBooks(t *testing.T, env string) (*repo.Repo, *fake.Server) {
	t.Helper()
	oldNow := faNow
	faNow = func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { faNow = oldNow })
	r, _ := draftBooks(t)
	f := withFakeKSeF(t, env)
	return r, f
}

func runIssue(t *testing.T, r *repo.Repo, input string, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceIssueOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", "", err
	}
	s, out, errOut := testStreams(input)
	err := o.run(context.Background(), r, issued, s)
	return out.String(), errOut.String(), err
}

// requireClean fails when the books have uncommitted changes
func requireClean(t *testing.T, r *repo.Repo) {
	t.Helper()
	status, err := r.Status(context.Background())
	require.NoError(t, err)
	require.Empty(t, status)
}

// requireVerified runs books verify
func requireVerified(t *testing.T, r *repo.Repo) {
	t.Helper()
	s, out, _ := testStreams("")
	require.NoError(t, verifyBooks(context.Background(), r, s), out.String())
	assert.Equal(t, "✓ books verify\n", out.String())
}

func issueState(t *testing.T, r *repo.Repo) invoices.State {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	rec := loadSale(t, r, issued)
	journal, err := saleJournal(r, rec)
	require.NoError(t, err)
	return invoices.SaleStatus(rec, journal, invoiceBooks{state.ledger}, booksToday()).State
}

func TestInvoiceIssue_AcceptedAndBooked(t *testing.T) {
	r, f := issueBooks(t, "prod")
	out, errOut, err := runIssue(t, r, "y\n")
	require.NoError(t, err)
	assert.Contains(t, out, "Invoice:   FV/2026/10/001, issued 2026-10-06\n")
	assert.Contains(t, out, "KSeF:      prod environment\n")
	assert.Contains(t, out, "legal invoice in KSeF production")
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF")

	invs := f.Invoices()
	require.Len(t, invs, 1)
	assert.Equal(t, "invoice: issue FV/2026/10/001 (KSeF "+invs[0].KSeFNumber+")", lastCommitMessage(t, r))
	assert.Contains(t, out, "KSeF number: "+invs[0].KSeFNumber)
	requireClean(t, r)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	assert.True(t, r.Exists("documents/sales/2026/FV-2026-10-001.upo.xml"))
	attrs, err := r.ReadFile(".gitattributes")
	require.NoError(t, err)
	assert.Contains(t, string(attrs), repo.DocumentsAttribute)
	requireVerified(t, r)

	// a second run sends nothing
	_, errOut, err = runIssue(t, r, "")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF and in the books already")
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestInvoiceIssue_Declined(t *testing.T) {
	r, f := issueBooks(t, "prod")
	before := head(t, r)
	_, _, err := runIssue(t, r, "n\n")
	require.ErrorIs(t, err, errCancelled)
	assert.Zero(t, f.Count("POST /sessions/online"), "KSeF is only asked whether it has the invoice")
	assert.Equal(t, before, head(t, r))
	requireClean(t, r)
	assert.Equal(t, invoices.StateDraft, issueState(t, r))
}

func TestInvoiceIssue_PendingThenResumed(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.InvoicePolls = 1000
	_, _, err := runIssue(t, r, "", "--yes", "--wait", "5s")
	require.ErrorIs(t, err, ksef.ErrPending)
	assert.Equal(t, "invoice: issue FV/2026/10/001: pending in KSeF", lastCommitMessage(t, r))
	requireClean(t, r)
	assert.Equal(t, invoices.StatePending, issueState(t, r))
	requireVerified(t, r)

	// a draft KSeF has cannot change
	_, err = runNew(t, r, "--replace", issued, "--price", "1")
	assert.ErrorContains(t, err, "is pending there")

	f.FinishProcessing()
	_, errOut, err := runIssue(t, r, "")
	require.NoError(t, err, "no question: it was sent already")
	assert.Contains(t, errOut, "Continuing the send of invoice FV/2026/10/001 (pending)")
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
	requireVerified(t, r)
}

func TestInvoiceIssue_InterruptedThenResumed(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.DropSendResponse = true
	_, _, err := runIssue(t, r, "", "--yes")
	require.Error(t, err)
	assert.Equal(t, invoices.StateSending, issueState(t, r))
	requireClean(t, r)

	// the commit is lost too, as when aga was killed after the send: other
	// commands point to issue, which finishes without a second send
	require.NoError(t, exec.Command("git", "-C", r.Dir(), "reset", "--mixed", "--quiet", "HEAD~1").Run())
	_, err = runClientSet(t, r, "uab-example", "--term-days", "30")
	var dirty *repo.DirtyError
	require.ErrorAs(t, err, &dirty)
	assert.Contains(t, sendHint(err), "finish it with: aga invoice issue FV/2026/10/001")

	_, _, err = runIssue(t, r, "")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	require.Len(t, f.Invoices(), 1, "KSeF got the invoice once")
	requireClean(t, r)
	requireVerified(t, r)
}

func TestInvoiceIssue_UnresolvedThenResend(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.LoseSendRequest = true
	_, _, err := runIssue(t, r, "", "--yes")
	require.Error(t, err)
	_, _, err = runIssue(t, r, "")
	require.ErrorIs(t, err, ksef.ErrUnresolved)
	assert.Equal(t, invoices.StateUnresolved, issueState(t, r))
	assert.Equal(t, "invoice: issue FV/2026/10/001: unresolved in KSeF", lastCommitMessage(t, r))
	requireVerified(t, r)

	_, _, err = runIssue(t, r, "y\n", "--resend")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	requireVerified(t, r)
}

func TestInvoiceIssue_RejectedThenReplaced(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.Reject = &fake.Status{Code: 450, Description: "Błąd weryfikacji semantyki dokumentu faktury"}
	_, _, err := runIssue(t, r, "", "--yes")
	var rejected *ksef.RejectedError
	require.True(t, errors.As(err, &rejected), "%v", err)
	assert.Contains(t, err.Error(), "fix the draft with aga invoice new --replace FV/2026/10/001")
	assert.Equal(t, "invoice: issue FV/2026/10/001: rejected in KSeF", lastCommitMessage(t, r))
	assert.Equal(t, invoices.StateRejected, issueState(t, r))
	requireVerified(t, r)

	_, _, err = runIssue(t, r, "")
	assert.ErrorContains(t, err, "KSeF rejected invoice FV/2026/10/001 (Błąd weryfikacji semantyki dokumentu faktury)")

	_, err = runNew(t, r, "--replace", issued, "--price", "8100")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateDraft, issueState(t, r))
	f.Reject = nil
	_, _, err = runIssue(t, r, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r), "the same number, which KSeF never used")
	requireVerified(t, r)
}

func TestInvoiceIssue_UPOFailsThenFinishes(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.FailUPO = true
	_, _, err := runIssue(t, r, "", "--yes")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "run aga invoice issue FV/2026/10/001 again to finish")
	assert.Contains(t, lastCommitMessage(t, r), "), not booked")
	assert.Equal(t, invoices.StateAccepted, issueState(t, r))
	requireVerified(t, r)

	f.FailUPO = false
	_, _, err = runIssue(t, r, "")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestInvoiceIssue_NoBookThenIssueAgain(t *testing.T) {
	r, f := issueBooks(t, "prod")
	out, _, err := runIssue(t, r, "", "--yes", "--no-book")
	require.NoError(t, err)
	assert.Contains(t, out, "Book it with: aga invoice book FV/2026/10/001\n")
	assert.Equal(t, invoices.StateAccepted, issueState(t, r))
	requireClean(t, r)
	requireVerified(t, r)

	_, _, err = runIssue(t, r, "")
	require.NoError(t, err, "the send is done; only the booking is left")
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestInvoiceIssue_BookingFailsAfterAcceptance(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	old := bookIssuedSale
	bookIssuedSale = func(context.Context, *repo.Repo, ioStreams, invoices.SaleRecord, string, func(string) bool) error {
		return errors.New("the disk is full")
	}
	t.Cleanup(func() { bookIssuedSale = old })

	_, _, err := runIssue(t, r, "", "--yes")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is in KSeF (")
	assert.Contains(t, err.Error(), "but booking it failed: the disk is full; when that is fixed, book it with aga invoice book FV/2026/10/001")
	requireClean(t, r)
	assert.Equal(t, invoices.StateAccepted, issueState(t, r))

	bookIssuedSale = old
	_, _, err = runIssue(t, r, "")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
}

func TestInvoiceIssue_TrialBooks(t *testing.T) {
	r, f := issueBooks(t, "test")
	out, _, err := runIssue(t, r, "", "--yes")
	require.NoError(t, err, "the books' environment, no flag")
	assert.NotContains(t, out, "production")
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r), "trial books take it")
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestInvoiceIssue_RefusedBeforeKSeF(t *testing.T) {
	r, f := issueBooks(t, "prod")
	before := head(t, r)

	require.NoError(t, r.WriteFile("notes.txt", []byte("x")))
	_, _, err := runIssue(t, r, "", "--yes")
	var dirty *repo.DirtyError
	require.ErrorAs(t, err, &dirty)
	require.NoError(t, r.RemoveFile("notes.txt"))

	_, _, err = runIssue(t, r, "", "--resend")
	assert.ErrorContains(t, err, "was not sent yet; send it without --resend")

	// a hand-edited draft that FA(3) cannot carry
	rec := loadSale(t, r, issued)
	rec.Draft.Payment.BankAccount = "PL 61"
	require.NoError(t, writeRecord(r, rec.Path(), rec))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "broken draft", ""))
	_, _, err = runIssue(t, r, "", "--yes")
	assert.ErrorContains(t, err, "invalid draft")

	o := &invoiceIssueOptions{}
	parseOpts(t, o, "--wait", "0s")
	assert.ErrorContains(t, o.parse(), "--wait must be positive")
	assert.Empty(t, f.Requests())
	assert.False(t, r.Exists("documents/sales/2026/FV-2026-10-001.xml"))
	_ = before

	s, _, _ := testStreams("")
	assert.ErrorContains(t, (&invoiceIssueOptions{wait: time.Minute}).run(context.Background(), r, "FV/9", s), "there is no draft FV/9")
}

func TestInvoiceIssue_AddsTheDocumentsAttribute(t *testing.T) {
	r, f := issueBooks(t, "prod")
	attrs, err := r.ReadFile(".gitattributes")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(".gitattributes", []byte(strings.ReplaceAll(string(attrs), repo.DocumentsAttribute+"\n", ""))))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "older books", ""))

	f.InvoicePolls = 1000
	_, _, err = runIssue(t, r, "", "--yes", "--wait", "5s")
	require.ErrorIs(t, err, ksef.ErrPending)
	attrs, err = r.ReadFile(".gitattributes")
	require.NoError(t, err)
	assert.Contains(t, string(attrs), repo.DocumentsAttribute, "before the documents are committed")
	requireClean(t, r)
}

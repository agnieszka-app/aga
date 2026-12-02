package cmd

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runIssueOf(t *testing.T, r *repo.Repo, number, input string, args ...string) (string, error) {
	t.Helper()
	o := &invoiceIssueOptions{}
	parseOpts(t, o, args...)
	require.NoError(t, o.parse())
	s, out, _ := testStreams(input)
	err := o.run(context.Background(), r, number, s)
	return out.String(), err
}

func stateOf(t *testing.T, r *repo.Repo, number string) invoices.State {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	rec := loadSale(t, r, number)
	journal, err := saleJournal(r, rec)
	require.NoError(t, err)
	return invoices.SaleStatus(rec, journal, invoiceBooks{state.ledger}, booksToday()).State
}

// issuedSale are books on a fake KSeF in env with FV/2026/10/001 issued and
// booked
func issuedSale(t *testing.T, env string) (*repo.Repo, *fake.Server) {
	t.Helper()
	r, f := issueBooks(t, env)
	_, _, err := runIssue(t, r, "", "--yes")
	require.NoError(t, err)
	return r, f
}

func TestInvoiceIssue_Correction(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--cause", "later", "--qty", "0.5", "--reason", "half the month, as agreed")
	require.NoError(t, err)

	out, err := runIssueOf(t, r, corrected, "y\n")
	require.NoError(t, err)
	assert.Contains(t, out, "Correction KOR/2026/10/001 of FV/2026/10/001")
	assert.Contains(t, out, "This issues a legal correction invoice in KSeF production")
	assert.Contains(t, lastCommitMessage(t, r), "invoice: issue KOR/2026/10/001 (KSeF ")
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	requireClean(t, r)
	requireVerified(t, r)

	state, err := loadBooks(r)
	require.NoError(t, err)
	require.Len(t, state.inputs.SaleCorrections, 1)
	assert.Equal(t, books.CauseLater, state.inputs.SaleCorrections[0].Cause)

	// again: in the books already
	_, err = runIssueOf(t, r, corrected, "")
	require.NoError(t, err)
	// a booked correction is not booked twice
	_, err = runBook(t, r, corrected, "")
	assert.ErrorContains(t, err, "invoice KOR/2026/10/001 is in the books already")
}

func TestInvoiceIssue_CorrectionRejected(t *testing.T) {
	r, f := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--zero", "--reason", "issued twice")
	require.NoError(t, err)
	f.Reject = &fake.Status{Code: 450, Description: "Błąd weryfikacji semantyki dokumentu faktury"}
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	var rejected *ksef.RejectedError
	require.True(t, errors.As(err, &rejected), "%v", err)
	assert.Contains(t, err.Error(), "make it again with aga invoice correct FV/2026/10/001 --replace KOR/2026/10/001")
	_, err = runIssueOf(t, r, corrected, "")
	assert.ErrorContains(t, err, "KSeF rejected correction KOR/2026/10/001 (Błąd weryfikacji semantyki dokumentu faktury); make it again with aga invoice correct FV/2026/10/001 --replace KOR/2026/10/001")

	_, err = runCorrect(t, r, issued, "--zero", "--reason", "issued twice", "--replace", corrected)
	require.NoError(t, err)
	f.Reject = nil
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	requireVerified(t, r)
}

func TestInvoiceIssue_ZeroAndANewInvoice(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--period", "2026-11", "--reason", "wrong month")
	require.NoError(t, err)
	next := loadSale(t, r, corrected).FollowedBy
	require.NotEmpty(t, next)

	// the new invoice waits for its correction
	_, err = runIssueOf(t, r, next, "", "--yes")
	assert.ErrorContains(t, err, "invoice "+next+" follows correction KOR/2026/10/001, which is not in KSeF and the books yet; issue the correction first: aga invoice issue KOR/2026/10/001")

	out, err := runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Next, invoice "+next+", which follows the correction:")
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, next))
	assert.Equal(t, invoices.StatePaid, stateOf(t, r, issued), "corrected to zero: nothing is owed")
	requireClean(t, r)
	requireVerified(t, r)
}

func TestInvoiceIssue_ZeroAndANewInvoice_StoppedBetween(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--period", "2026-11", "--reason", "wrong month")
	require.NoError(t, err)
	next := loadSale(t, r, corrected).FollowedBy

	// the correction is in KSeF, not in the books: the new invoice waits
	_, err = runIssueOf(t, r, corrected, "", "--yes", "--no-book")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateAccepted, stateOf(t, r, corrected))
	assert.Equal(t, invoices.StateDraft, stateOf(t, r, next))
	_, err = runIssueOf(t, r, next, "", "--yes")
	assert.ErrorContains(t, err, "which is not in KSeF and the books yet")

	// issuing the correction again books it and continues with the new invoice
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, next))
	requireClean(t, r)
}

func TestInvoiceIssue_ZeroAndANewInvoiceIntoAClosedMonth(t *testing.T) {
	ctx := context.Background()
	s, _, _ := testStreams("")
	r := septemberBooks(t)
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	oldNow := faNow
	faNow = func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { faNow = oldNow })
	withFakeKSeF(t, "prod")

	// FV/2026/10/001 for September, issued and booked while September is open
	_, err = runNew(t, r, "--client", "uab-example", "--period", "2026-09", "--again")
	require.NoError(t, err)
	_, _, err = runIssue(t, r, "", "--yes")
	require.NoError(t, err)
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	// the client's VAT ID was wrong: a correction to zero and a new invoice,
	// both for the closed September
	c, err := invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)
	c.VATID = "LT999999999"
	require.NoError(t, writeRecord(r, invoices.ClientPath(c.ID), c))
	require.NoError(t, commitWith(ctx, r, s, invoicePrefix, "client", ""))
	_, err = runCorrect(t, r, issued, "--buyer", "--reason", "wrong VAT ID")
	require.NoError(t, err)
	next := loadSale(t, r, corrected).FollowedBy
	assert.Equal(t, "2026-09", loadSale(t, r, next).Draft.ServicePeriod.To.Month().String())

	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, next))

	state, err := loadBooks(r)
	require.NoError(t, err)
	for _, p := range state.ledger.Problems {
		assert.NotEqual(t, "unresolved_correction", p.Kind, p.String())
	}
	var docs []string
	for _, k := range state.ledger.Export(books.NewMonth(2026, 10)).KorektaNeeded {
		docs = append(docs, k.Invoice+" "+k.Target)
	}
	assert.ElementsMatch(t, []string{"FV/2026/10/001 original", next + " original"}, docs)

	// the korekta filed, September is amended with both
	require.NoError(t, (&booksPeriodAmendOptions{reason: "korekta filed"}).run(ctx, r, "2026-09", s))
	requireVerified(t, r)
	state, err = loadBooks(r)
	require.NoError(t, err)
	assert.Empty(t, state.ledger.Export(books.NewMonth(2026, 10)).KorektaNeeded)
}

func TestInvoiceIssue_CorrectionsOfText(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--name", "Software development, contract 7/2026", "--reason", "the contract number")
	require.NoError(t, err)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))

	c, err := invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)
	c.Name = "UAB Example Group"
	s, _, _ := testStreams("")
	require.NoError(t, writeRecord(r, invoices.ClientPath(c.ID), c))
	require.NoError(t, commitWith(context.Background(), r, s, invoicePrefix, "client", ""))
	_, err = runCorrect(t, r, issued, "--buyer", "--reason", "the client's new name")
	require.NoError(t, err)
	_, err = runIssueOf(t, r, "KOR/2026/10/002", "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, "KOR/2026/10/002"))

	state, err := loadBooks(r)
	require.NoError(t, err)
	require.Len(t, state.inputs.SaleCorrections, 2)
	assert.Equal(t, []int{1}, state.inputs.SaleCorrections[0].Renamed)
	assert.Equal(t, "UAB Example Group", state.inputs.SaleCorrections[1].Buyer.Name)
	requireVerified(t, r)
}

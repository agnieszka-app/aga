package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runCorrect(t *testing.T, r *repo.Repo, number string, args ...string) (string, error) {
	t.Helper()
	o := &invoiceCorrectOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", err
	}
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, number, s)
	return out.String(), err
}

func TestInvoiceCorrect_Parse(t *testing.T) {
	r := newTestBooks(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--zero"}, "--reason is required"},
		{[]string{"--cause", "rabat", "--reason", "x"}, `--cause "rabat" must be mistake or later`},
		{[]string{"--price", "abc", "--reason", "x"}, `--price "abc" is not an amount`},
		{[]string{"--period", "2026-13", "--reason", "x"}, "--period"},
		{[]string{"--issue-date", "tomorrow", "--reason", "x"}, "--issue-date"},
	} {
		_, err := runCorrect(t, r, issued, tc.args...)
		assert.ErrorContains(t, err, tc.want, tc.args)
	}
}

func TestInvoiceCorrect_Amount(t *testing.T) {
	r, orig := bookedSale(t)
	price := orig.Draft.Items[0].NetPrice.Sub(orig.Draft.Items[0].NetPrice.Decimal.Div(orig.Draft.Items[0].NetPrice.Decimal)).StringFixed(2)
	out, err := runCorrect(t, r, issued, "--cause", "mistake", "--price", price, "--reason", "hours misread")
	require.NoError(t, err)
	assert.Equal(t, "invoice: correct FV/2026/10/001 (draft KOR/2026/10/001)", lastCommitMessage(t, r))
	assert.Contains(t, out, "Correction KOR/2026/10/001 of FV/2026/10/001 (KSeF "+sentKSeF+")")
	assert.Contains(t, out, "mistake: an error on the invoice, booked in its month")
	assert.Contains(t, out, "Difference: -1.00 EUR")
	assert.Contains(t, out, "Next: aga invoice issue KOR/2026/10/001")
	kor := loadSale(t, r, corrected)
	require.True(t, kor.IsCorrection())
	assert.Equal(t, "hours misread", kor.Draft.Correction.Reason)

	// one draft at a time
	_, err = runCorrect(t, r, issued, "--zero", "--reason", "issued twice")
	assert.ErrorContains(t, err, "invoice FV/2026/10/001 has a correction draft KOR/2026/10/001: make it again with --replace KOR/2026/10/001, or delete it")
	_, err = runCorrect(t, r, issued, "--zero", "--reason", "issued twice", "--replace", corrected)
	require.NoError(t, err)
	kor = loadSale(t, r, corrected)
	assert.True(t, kor.Draft.Items[0].Quantity.IsZero(), "made again as a correction to zero, under its number")

	// the record of a correction is never made again by invoice new
	_, err = runNew(t, r, "--replace", corrected)
	assert.ErrorContains(t, err, "KOR/2026/10/001 is a correction; make it again with aga invoice correct FV/2026/10/001 --replace KOR/2026/10/001")
	_, err = runNew(t, r, "--replace", issued, "--price", "1")
	assert.ErrorContains(t, err, "invoice FV/2026/10/001 is issued (outstanding); correct it with aga invoice correct FV/2026/10/001")
}

func TestInvoiceCorrect_WhileOneIsWithKSeF(t *testing.T) {
	r, orig := bookedSale(t)
	kor := correctionRecord(t, r, orig, books.CauseMistake, "-100")
	sentCorrection(t, r, kor, ksef.StatusPending)
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "sent", ""))
	_, err := runCorrect(t, r, issued, "--zero", "--reason", "issued twice")
	assert.ErrorContains(t, err, "correction KOR/2026/10/001 of invoice FV/2026/10/001 is still with KSeF (pending): finish it with aga invoice issue KOR/2026/10/001")
}

func TestInvoiceCorrect_Guards(t *testing.T) {
	t.Run("a draft", func(t *testing.T) {
		r, _ := draftBooks(t)
		_, err := runCorrect(t, r, issued, "--zero", "--reason", "x")
		assert.ErrorContains(t, err, "invoice FV/2026/10/001 is not in KSeF yet (draft): change the draft with aga invoice new --replace FV/2026/10/001")
	})
	t.Run("in KSeF, not in the books", func(t *testing.T) {
		r, rec := draftBooks(t)
		sentSale(t, r, rec, ksef.StatusAccepted, ksef.EnvProd)
		s, _, _ := testStreams("")
		require.NoError(t, commitBooks(context.Background(), r, s, "sent", ""))
		_, err := runCorrect(t, r, issued, "--zero", "--reason", "x")
		assert.ErrorContains(t, err, "invoice FV/2026/10/001 is in KSeF but not in the books; book it first with aga invoice book FV/2026/10/001")
	})
	t.Run("issued elsewhere", func(t *testing.T) {
		r := septemberBooks(t)
		_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
		require.NoError(t, err)
		_, err = runCorrect(t, r, "FV/2026/09/001", "--zero", "--reason", "x")
		assert.ErrorContains(t, err, "invoice FV/2026/09/001 was issued elsewhere; aga corrects only the invoices it issued")
		_, err = runCorrect(t, r, "FV/2026/09/009", "--zero", "--reason", "x")
		assert.ErrorContains(t, err, "there is no invoice FV/2026/09/009")
	})
	t.Run("a correction", func(t *testing.T) {
		r, orig := bookedSale(t)
		correctionRecord(t, r, orig, books.CauseMistake, "-100")
		_, err := runCorrect(t, r, corrected, "--zero", "--reason", "x")
		assert.ErrorContains(t, err, "KOR/2026/10/001 is not in KSeF yet (draft)")
	})
	t.Run("a combination", func(t *testing.T) {
		r, _ := bookedSale(t)
		_, err := runCorrect(t, r, issued, "--zero", "--price", "1", "--reason", "x")
		assert.ErrorContains(t, err, "--zero and --period correct the whole invoice; they take no other change")
	})
}

func TestInvoiceCorrect_ZeroAndANewInvoice(t *testing.T) {
	r, _ := bookedSale(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	out, err := runCorrect(t, r, issued, "--period", "2026-11", "--reason", "wrong month")
	require.NoError(t, err)
	assert.Contains(t, out, "followed by a new invoice, sent after the correction:")
	kor := loadSale(t, r, corrected)
	require.NotEmpty(t, kor.FollowedBy)
	next := loadSale(t, r, kor.FollowedBy)
	assert.Equal(t, "2026-11", next.Draft.ServicePeriod.To.Month().String())

	err = deleteDraft(ctx, r, s, next.Number())
	assert.ErrorContains(t, err, "invoice "+next.Number()+" follows the correction draft KOR/2026/10/001; delete the correction, which deletes it too: aga invoice delete KOR/2026/10/001")
	require.NoError(t, deleteDraft(ctx, r, s, corrected))
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	_, ok := recs.Sale(next.Number())
	assert.False(t, ok, "the new invoice draft goes with its correction")
}

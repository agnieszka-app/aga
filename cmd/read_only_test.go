package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readOnlyRefusal is the error of what drafts or sends in read-only books
const readOnlyRefusal = "KSeF access of these books is read-only: another program issues your invoices. To issue from aga, store access that can issue: aga ksef config --token <token> (or --cert <file> --key <file>)"

// setReadOnly commits read-only KSeF access to the books r, as ksef config
// --read-only does, without its checks
func setReadOnly(t *testing.T, r *repo.Repo) {
	t.Helper()
	c, err := books.LoadConfig(r.FS())
	require.NoError(t, err)
	if c.KSeF == nil {
		c.KSeF = &books.KSeFConfig{Environment: books.KSeFProd}
	}
	c.KSeF.ReadOnly = true
	require.NoError(t, commitConfig(context.Background(), r, c, "config: ksef "+c.KSeF.Environment+" read-only"))
}

func TestReadOnly_NothingDraftedOrSent(t *testing.T) {
	r := setupBooks(t)
	setKSeFCredentials(t, "prod")
	setReadOnly(t, r)
	first := head(t, r)

	_, err := runNew(t, r, "--client", "uab-example")
	assert.EqualError(t, err, readOnlyRefusal)
	_, err = runNew(t, r, "--replace", "FV/2026/10/001", "--price", "7480")
	assert.EqualError(t, err, readOnlyRefusal)
	_, err = runCorrect(t, r, "FV/2026/10/001", "--reason", "price")
	assert.EqualError(t, err, readOnlyRefusal)
	_, err = runIssueOf(t, r, "FV/2026/10/001", "", "--yes")
	assert.EqualError(t, err, readOnlyRefusal)
	_, err = runIssueOf(t, r, "FV/2026/10/001", "", "--resend")
	assert.EqualError(t, err, readOnlyRefusal)
	_, _, err = runKSeFSend(t, "invoice.xml", "", "--yes")
	assert.EqualError(t, err, readOnlyRefusal)

	assert.Equal(t, first, head(t, r), "nothing committed")
	status, err := r.Status(context.Background())
	require.NoError(t, err)
	assert.Empty(t, status, "nothing written")

	// a token stored without --read-only can issue again
	_, err = runKSeFConfig(t, "", configNow, "--token", sendToken)
	require.NoError(t, err)
	_, err = runNew(t, r, "--client", "uab-example")
	require.NoError(t, err)
}

func TestNext_ReadOnlyInvoiceSteps(t *testing.T) {
	r := listBooks(t)
	setReadOnly(t, r)
	out := runNext(t)
	assert.Contains(t, out, "read-only: aga drafts and sends nothing")
	assert.NotContains(t, out, "Issue the drafts", "drafts are issued in the other program")
	assert.NotContains(t, out, "aga invoice issue")
	assert.Contains(t, out, "Book or skip the purchases fetched from KSeF\n")
	assert.Contains(t, out, "Book the sales issued elsewhere\n")
}

func TestNext_ReadOnlyClientInvoices(t *testing.T) {
	r := setupBooks(t)
	setKSeFCredentials(t, "prod")
	setReadOnly(t, r)
	out := nextAt(t, 2026, 10, 6)
	assert.Contains(t, out, "Bring in your clients' invoices from KSeF\n   uab-example (")
	assert.Contains(t, out, "issue them in your other program, then bring them in from KSeF\n")
	assert.Contains(t, out, "$ aga invoice fetch\n")
	assert.Contains(t, out, "$ aga invoice book <number>   # each sale fetch brings in\n")
	assert.NotContains(t, out, "aga invoice new")
	assert.NotContains(t, out, "Issue or import your first invoice", "a profile and read-only: still nothing to issue")
}

func TestNext_ReadOnlyFirstInvoice(t *testing.T) {
	r := newTestBooks(t)
	setKSeFCredentials(t, "prod")
	setReadOnly(t, r)
	out := runNext(t)
	assert.Contains(t, out, "Bring in your first invoice\n")
	assert.Contains(t, out, "fetch it from KSeF: your other program issued it\n")
	assert.Contains(t, out, "or import one issued elsewhere, from its PDF\n")
	assert.NotContains(t, out, "aga invoice setup --from")
	assert.NotContains(t, out, "aga invoice new")

	// the switch: a token that can issue brings issuing back
	_, err := runKSeFConfig(t, "", configNow, "--token", sendToken)
	require.NoError(t, err)
	out = runNext(t)
	assert.Contains(t, out, "Issue or import your first invoice\n")
	assert.Contains(t, out, "aga invoice setup --from")
}

func TestNext_ConnectKSeFReadOnly(t *testing.T) {
	newTestBooks(t)
	out := runNext(t)
	assert.Contains(t, out, "or, while another program issues your invoices, access that only reads: aga drafts and sends nothing\n")
	assert.Contains(t, out, "$ aga ksef config --read-only --token <token>\n")
}

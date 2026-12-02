package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// commitOf is the newest commit whose subject starts with prefix
func commitOf(t *testing.T, r *repo.Repo, prefix string) string {
	t.Helper()
	history, err := r.History(context.Background())
	require.NoError(t, err)
	for _, e := range history {
		if strings.HasPrefix(e.Subject, prefix) {
			return e.Hash
		}
	}
	t.Fatalf("no commit %q in the books", prefix)
	return ""
}

// snapshotFiles reads files of the books, to compare them after a revert
func snapshotFiles(t *testing.T, r *repo.Repo, paths ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, p := range paths {
		data, err := r.ReadFile(p)
		require.NoError(t, err, p)
		files[p] = string(data)
	}
	return files
}

// sentFiles are the files of FV/2026/10/001 an issue leaves in the books
var sentFiles = []string{
	"documents/sales/2026/FV-2026-10-001.xml", "documents/sales/2026/FV-2026-10-001.upo.xml",
	"documents/sales/2026/FV-2026-10-001.ksef.json", "inputs/ksef/FV-2026-10-001.json",
	"inputs/sales/2026/FV-2026-10-001.json", "inputs/sales/2026/FV-2026-10-001.meta.json",
	"invoices/sales/2026/FV-2026-10-001.json",
}

func TestRevert_KeepsAnIssuedInvoice(t *testing.T) {
	r, f := issuedSale(t, "prod")
	sent := snapshotFiles(t, r, sentFiles...)
	draft := commitOf(t, r, "invoice: draft FV/2026/10/001")
	issue := commitOf(t, r, "invoice: issue FV/2026/10/001")
	require.NoError(t, runPay(t, r, issued, "--date", "2026-10-06", "--amount", "100"))
	pay := headHash(t, r)

	out, err := runRevert(t, r, draft[:7], "", "--yes")
	require.NoError(t, err)
	requireOrder(t, out, "Undo these changes:", pay[:7], draft[:7], "Keep, as they are:", issue[:7], "stays: sent to KSeF")
	assert.Contains(t, lastCommitMessage(t, r), "kept: "+issue[:7]+" invoice: issue FV/2026/10/001")

	assert.Equal(t, sent, snapshotFiles(t, r, sentFiles...), "the send, its documents, its booking and its draft as after the send")
	assert.False(t, r.Exists("inputs/payments/2026/2026-10-06_FV-2026-10-001_01.json"), "the payment is undone")
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	requireClean(t, r)
	requireVerified(t, r)

	_, errOut, err := runIssue(t, r, "")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF and in the books already")
	assert.Equal(t, 1, f.Count("POST /sessions/online"), "nothing is sent again")
}

func TestRevert_KeepsWhatTheSendReliesOn(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	sent := snapshotFiles(t, r, sentFiles...)
	setup := commitOf(t, r, "invoice: setup")
	credentials, err := r.ReadFile(books.ConfigFile)
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, issued, "--date", "2026-10-06", "--amount", "100"))

	// the setup and the draft go back, but the sent invoice needs its draft,
	// its client and the profile, and the books keep their credentials
	out, err := runRevert(t, r, setup[:7], "", "--yes")
	require.NoError(t, err)
	requireOrder(t, out, "Undo these changes:", "books: pay", "invoice: draft", "invoice: setup",
		"Keep, as they are:", "invoice: issue", "config: ksef prod", "stays: the books' KSeF credentials")

	assert.Equal(t, sent, snapshotFiles(t, r, sentFiles...))
	assert.True(t, r.Exists(invoices.ProfilePath), "the seller's profile the sent invoice needs is back")
	assert.True(t, r.Exists(invoices.ClientPath("uab-example")), "and its client, so it can be corrected")
	after, err := r.ReadFile(books.ConfigFile)
	require.NoError(t, err)
	var was, now books.Config
	require.NoError(t, json.Unmarshal(credentials, &was))
	require.NoError(t, json.Unmarshal(after, &now))
	assert.Equal(t, was.KSeF, now.KSeF, "the books' KSeF credentials stay")
	requireClean(t, r)
	requireVerified(t, r)
}

func TestRevert_KeepsACorrectionAndItsFollowingDraft(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--period", "2026-11", "--reason", "wrong month")
	require.NoError(t, err)
	correct := headHash(t, r)
	next := loadSale(t, r, corrected).FollowedBy
	require.NotEmpty(t, next)
	_, err = runIssueOf(t, r, corrected, "", "--yes", "--no-book")
	require.NoError(t, err)
	require.Equal(t, invoices.StateAccepted, stateOf(t, r, corrected))
	korRecord := loadSale(t, r, corrected).Path()
	kor := snapshotFiles(t, r, korRecord, "documents/sales/2026/KOR-2026-10-001.ksef.json")

	// undo the correction's draft: the correction is in KSeF, so it stays,
	// and with it the new invoice it is made for
	_, err = runRevert(t, r, correct[:7], "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, kor, snapshotFiles(t, r, korRecord, "documents/sales/2026/KOR-2026-10-001.ksef.json"))
	assert.Equal(t, invoices.StateDraft, stateOf(t, r, next), "the following draft is kept")

	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, next), "the correction's send continues with the new invoice")
	requireClean(t, r)
	requireVerified(t, r)
}

func TestRevert_KeepsABookedCorrection(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--period", "2026-11", "--reason", "wrong month")
	require.NoError(t, err)
	correct := headHash(t, r)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	corrections, err := r.ReadTree("inputs/sale-corrections")
	require.NoError(t, err)
	require.NotEmpty(t, corrections)

	_, err = runRevert(t, r, correct[:7], "", "--yes")
	require.NoError(t, err)
	after, err := r.ReadTree("inputs/sale-corrections")
	require.NoError(t, err)
	assert.Equal(t, corrections, after, "the correction's booking stays byte for byte")
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, corrected))
	requireClean(t, r)
	requireVerified(t, r)
}

func TestRevert_RefusesAReplaceUnderAKeptSend(t *testing.T) {
	r, f := issueBooks(t, "prod")
	draft := commitOf(t, r, "invoice: draft FV/2026/10/001")
	f.Reject = &fake.Status{Code: 450, Description: "Błąd weryfikacji semantyki dokumentu faktury"}
	_, _, err := runIssue(t, r, "", "--yes")
	require.Error(t, err)
	_, err = runNew(t, r, "--replace", issued, "--price", "8100")
	require.NoError(t, err)
	replace := headHash(t, r)
	f.Reject = nil
	_, _, err = runIssue(t, r, "", "--yes")
	require.NoError(t, err)
	head := headHash(t, r)

	_, err = runRevert(t, r, draft[:7], "", "--yes")
	assert.ErrorContains(t, err, replace[:7]+" (invoice: replace FV/2026/10/001) changed a draft before "+head[:7]+" sent its invoice to KSeF: undo from a change after "+replace[:7])
	assert.Equal(t, head, headHash(t, r))
	requireClean(t, r)
}

func TestRevert_RefusesTwoRecordsOfOneInvoice(t *testing.T) {
	ctx := context.Background()
	r, _ := issueBooks(t, "prod")
	record := "invoices/sales/2026/FV-2026-10-001.json"
	data, err := r.ReadFile(record)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(data, &doc))
	period := doc["draft"].(map[string]any)["service_period"].(map[string]any)
	period["from"], period["to"] = "2027-01-01", "2027-01-31"
	twin, err := json.MarshalIndent(doc, "", "  ")
	require.NoError(t, err)

	// an old record of the same number in another year, gone before the send
	commitAs(t, r, "books: replay", map[string]string{"invoices/sales/2027/FV-2026-10-001.json": string(twin)})
	require.NoError(t, r.RemoveFile("invoices/sales/2027/FV-2026-10-001.json"))
	removed, err := r.Commit(ctx, "books: replay")
	require.NoError(t, err)
	_, _, err = runIssue(t, r, "", "--yes")
	require.NoError(t, err)
	head := headHash(t, r)

	_, err = runRevert(t, r, removed[:7], "", "--yes")
	assert.ErrorContains(t, err, "the revert would leave two records of invoice FV/2026/10/001")
	assert.Equal(t, head, headHash(t, r))
	requireClean(t, r)
	assert.False(t, r.Exists("invoices/sales/2027/FV-2026-10-001.json"), "the books are back as they were")
}

func TestRevertList_ImportOfASentInvoiceStays(t *testing.T) {
	r := newTestBooks(t)
	imported := commitAs(t, r, "books: import FV/2026/09/005", map[string]string{"documents/sales/2026/FV-2026-09-005.ksef.json": "{}"})
	out := listRevert(t, r)
	requireOrder(t, out, imported[:7], "books: import FV/2026/09/005", "stays: sent to KSeF")
}

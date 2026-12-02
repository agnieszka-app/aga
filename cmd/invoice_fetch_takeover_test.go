package cmd

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// commitAdding is the commit that added path to the books
func commitAdding(t *testing.T, r *repo.Repo, path string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", r.Dir(), "log", "--diff-filter=A", "--format=%H", "--", path).Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

// the October window the fake's sends and seeded invoices fall in
var octoberWindow = []string{"--from", "2026-10-01", "--to", "2026-11-30"}

// subjects are the subjects of the last n commits, newest first
func subjects(t *testing.T, r *repo.Repo, n int) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", r.Dir(), "log", "-"+string(rune('0'+n)), "--format=%s").Output()
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

func TestInvoiceFetch_TakesOverADraftsInvoice(t *testing.T) {
	r, f := sentThenReverted(t)
	ksefNumber := f.Invoices()[0].KSeFNumber
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))

	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice FV/2026/10/001 is in KSeF (KSeF "+ksefNumber+"); the books had lost the record of its send, and aga took it over from KSeF: book it with aga invoice book FV/2026/10/001")
	assert.Equal(t, []string{"invoice: fetch 1 invoice", "invoice: fetch FV/2026/10/001 (KSeF " + ksefNumber + "), taken over from KSeF"}, subjects(t, r, 2),
		"the takeover in a commit of its own, before the rest")
	assert.Equal(t, invoices.StateAccepted, issueState(t, r))
	assert.NotNil(t, issuedJournal(t, r, issued).TakenOverAt)
	requireClean(t, r)
	requireVerified(t, r)

	_, err = runBook(t, r, issued, "", "--yes")
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	requireVerified(t, r)
}

// only the takeover came in: one commit, and no "nothing new"
func TestInvoiceFetch_OnlyATakeover(t *testing.T) {
	r, _ := sentThenReverted(t)
	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.NotContains(t, out, "Nothing new in KSeF")
	assert.Contains(t, subjects(t, r, 1)[0], "invoice: fetch FV/2026/10/001 (KSeF ")
	assert.Contains(t, subjects(t, r, 1)[0], "), taken over from KSeF")
	assert.Equal(t, invoices.StateAccepted, issueState(t, r))
}

func TestInvoiceFetch_DraftsNumberHasAnotherInvoice(t *testing.T) {
	t.Run("written by aga, another price", func(t *testing.T) {
		r, f := issueBooks(t, "prod")
		d := loadSale(t, r, issued).Draft
		d.Items = append([]books.InvoiceItem(nil), d.Items...)
		d.Items[0].NetPrice = books.NewMoney(d.Items[0].NetPrice.Add(decimal.NewFromInt(1)))
		seedSent(t, f, d, fa3.SystemInfoPrefix+" 0.9.1", takenKSeF)
		before := head(t, r)

		out, _, err := runFetch(t, r, octoberWindow...)
		require.NoError(t, err)
		assert.Contains(t, out, "KSeF already has invoice FV/2026/10/001 from this seller (KSeF "+takenKSeF+"), written by aga, and it differs from this draft in: items.")
		assert.Contains(t, out, "Nothing new in KSeF")
		assert.Equal(t, before, head(t, r))
		assert.Equal(t, invoices.StateDraft, issueState(t, r))
	})
	t.Run("issued elsewhere", func(t *testing.T) {
		r, f := issueBooks(t, "prod")
		seedSent(t, f, loadSale(t, r, issued).Draft, "inFakt", takenKSeF)
		out, _, err := runFetch(t, r, octoberWindow...)
		require.NoError(t, err)
		assert.Contains(t, out, "invoice FV/2026/10/001, issued elsewhere, is in KSeF (KSeF "+takenKSeF+") and your draft FV/2026/10/001 has the same number: give the draft another number with aga invoice new --replace FV/2026/10/001 --number <new>; the next aga invoice fetch stores the other invoice")
		recs, err := invoices.LoadRecords(r.FS())
		require.NoError(t, err)
		assert.Empty(t, recs.KSeFSales, "nothing stored on the draft's paths")
	})
}

// a copy of the books without documents/: the booking stays, and fetch puts
// the documents back from KSeF
func TestInvoiceFetch_PutsBackDocuments(t *testing.T) {
	r, f := issuedSale(t, "prod")
	ksefNumber := f.Invoices()[0].KSeFNumber
	for _, ext := range []string{".xml", ".ksef.json", ".upo.xml"} {
		require.NoError(t, r.RemoveFile(books.DocumentPath(2026, issued, ext)))
	}
	require.NoError(t, commitBooks(t.Context(), r, ioStreams{out: &discard{}}, "a copy without documents", ""))
	out, err := runVerify(t, r)
	require.Error(t, err)
	require.Contains(t, out, "its FA(3) XML documents/sales/2026/FV-2026-10-001.xml is missing")

	out, _, err = runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice FV/2026/10/001 is in the books, and its documents were missing: aga took its XML and KSeF number over from KSeF")
	assert.Equal(t, "invoice: fetch FV/2026/10/001 (KSeF "+ksefNumber+"), taken over from KSeF", lastCommitMessage(t, r))
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r), "the booking stays")
	requireClean(t, r)
	requireVerified(t, r)

	// the second fetch finds them in place
	out, _, err = runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing new in KSeF")
}

// the books were booked from other bytes than KSeF has: nothing is put back
func TestInvoiceFetch_DocumentsOfOtherBytes(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	state, err := loadBooks(r)
	require.NoError(t, err)
	sale, ok := state.findSale(issued)
	require.True(t, ok)
	for _, ext := range []string{".xml", ".ksef.json", ".upo.xml"} {
		require.NoError(t, r.RemoveFile(books.DocumentPath(2026, issued, ext)))
	}
	input, err := r.ReadFile(sale.Path)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(sale.Path, []byte(strings.Replace(string(input), sale.Invoice.Source.SHA256, strings.Repeat("e", 64), 1))))
	require.NoError(t, commitBooks(t.Context(), r, ioStreams{out: &discard{}}, "other bytes", ""))
	before := head(t, r)

	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice FV/2026/10/001 is in the books from other XML bytes than KSeF has (KSeF ")
	assert.Equal(t, before, head(t, r))
	assert.False(t, r.Exists(books.DocumentPath(2026, issued, ".xml")))
}

// the draft and the issue both reverted: fetch holds KSeF's invoice for
// invoice book, naming both ways
func TestInvoiceFetch_HoldsAnInvoiceAgaWrote(t *testing.T) {
	r, f := issuedSale(t, "prod")
	gitRevert(t, r, "HEAD", commitAdding(t, r, loadSale(t, r, issued).Path()))
	ksefNumber := f.Invoices()[0].KSeFNumber

	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice FV/2026/10/001 is in KSeF (KSeF "+ksefNumber+"), written by aga, and the books have neither its draft nor the record of its send: "+
		"if you sent it with aga ksef send and still have its XML and record, book it with aga books import <its XML>; otherwise take it over with aga invoice book FV/2026/10/001")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.KSeFSales, 1)
	k := recs.KSeFSales[0]
	assert.True(t, k.HasXML())
	require.NotNil(t, k.AcceptedAt, "when KSeF accepted it, for its takeover")
	assert.Equal(t, f.Invoices()[0].Acquired.Unix(), k.AcceptedAt.Unix())

	row := listJSON(t, r)[issued]
	assert.Equal(t, invoices.StateInKSeF, row.State)
	assert.Equal(t, "aga invoice book FV/2026/10/001", row.Next)
	state, err := loadBooks(r)
	require.NoError(t, err)
	october, err := books.ParseMonth("2026-10")
	require.NoError(t, err)
	blockers, err := closeBlockers(r, state, october)
	require.NoError(t, err)
	require.Len(t, blockers, 1)
	assert.Contains(t, blockers[0], "invoice FV/2026/10/001, written by aga and issued on 2026-10-06, is in KSeF and not in the books: aga wrote it, and the books have neither its draft nor the record of its send")
	requireVerified(t, r)
}

// a ksef send outside the books, seen by fetch before its books import: the
// import still brings its record and UPO
func TestInvoiceFetch_KSeFSendThenImport(t *testing.T) {
	withFakeKSeF(t, "test")
	path := writeInvoiceXML(t)
	_, _, err := runKSeFSend(t, path, "", "--yes")
	require.NoError(t, err)
	r, err := openBooks()
	require.NoError(t, err)

	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "if you sent it with aga ksef send and still have its XML and record, book it with aga books import <its XML>")

	_, err = runImport(t, r, "", path, "--yes")
	require.NoError(t, err)
	assert.True(t, r.Exists(books.DocumentPath(2026, issued, ".ksef.json")))
	assert.True(t, r.Exists(books.DocumentPath(2026, issued, ".upo.xml")))
	requireClean(t, r)
	requireVerified(t, r)
}

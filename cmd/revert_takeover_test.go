package cmd

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lineWith is the line of text that holds part
func lineWith(t *testing.T, text, part string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, part) {
			return line
		}
	}
	t.Fatalf("no line with %q in:\n%s", part, text)
	return ""
}

// aga revert keeps every takeover as it keeps a send, and a fetch's own
// commit of the rest stays undoable; --force lists past the git revert,
// which aga did not make
func TestRevertList_KeepsTakeovers(t *testing.T) {
	t.Run("by invoice issue", func(t *testing.T) {
		r, _ := sentThenReverted(t)
		_, _, err := runIssue(t, r, "", "--yes")
		require.NoError(t, err)
		assert.Contains(t, lineWith(t, listRevert(t, r, "--force"), "taken over from KSeF"), "stays: sent to KSeF")
	})
	t.Run("by invoice fetch", func(t *testing.T) {
		r, f := sentThenReverted(t)
		seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))
		_, _, err := runFetch(t, r, octoberWindow...)
		require.NoError(t, err)
		out := listRevert(t, r, "--force")
		assert.Contains(t, lineWith(t, out, "taken over from KSeF"), "stays: sent to KSeF")
		assert.NotContains(t, lineWith(t, out, "invoice: fetch 1 invoice"), "stays")
	})
	t.Run("by invoice book", func(t *testing.T) {
		r, _, _ := heldInvoice(t)
		_, err := runBook(t, r, issued, "", "--yes")
		require.NoError(t, err)
		out := listRevert(t, r, "--force")
		assert.Contains(t, lineWith(t, out, "invoice: book FV/2026/10/001"), "stays: sent to KSeF")
		assert.NotContains(t, lineWith(t, out, "invoice: fetch 1 invoice"), "stays", "the fetch that held it")
	})
}

// a fetch held the invoice and brought a purchase; invoice book took the
// invoice over. Undoing the fetch takes the purchase back and keeps the
// invoice whole, with the XML the fetch wrote
func TestRevert_UndoesAFetchUnderATakeover(t *testing.T) {
	r, f := issuedSale(t, "prod")
	gitRevert(t, r, "HEAD", commitAdding(t, r, loadSale(t, r, issued).Path()))
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))
	_, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	fetch := headHash(t, r)
	_, err = runBook(t, r, issued, "", "--yes")
	require.NoError(t, err)

	_, err = runRevert(t, r, fetch[:7], "", "--yes")
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	assert.Empty(t, recs.Purchases, "the purchase is undone")
	assert.Empty(t, recs.KSeFSales)
	assert.True(t, r.Exists(books.DocumentPath(2026, issued, ".xml")), "the XML the fetch wrote stays with the takeover")
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	requireClean(t, r)
	requireVerified(t, r)
}

// the same for the books import of a ksef send after fetch held it
func TestRevert_UndoesAFetchUnderAnImport(t *testing.T) {
	withFakeKSeF(t, "test")
	path := writeInvoiceXML(t)
	_, _, err := runKSeFSend(t, path, "", "--yes")
	require.NoError(t, err)
	r, err := openBooks()
	require.NoError(t, err)
	_, _, err = runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	fetch := headHash(t, r)
	_, err = runImport(t, r, "", path, "--yes")
	require.NoError(t, err)

	_, err = runRevert(t, r, fetch[:7], "", "--yes")
	require.NoError(t, err)
	assert.True(t, r.Exists(books.DocumentPath(2026, issued, ".xml")))
	assert.True(t, r.Exists(books.DocumentPath(2026, issued, ".ksef.json")))
	requireClean(t, r)
	requireVerified(t, r)
}

// undoing a change made while the invoice was held keeps the takeover and
// does not bring the held record back beside the draft
func TestRevert_UndoesAChangeUnderATakeover(t *testing.T) {
	r, f := issuedSale(t, "prod")
	gitRevert(t, r, "HEAD", commitAdding(t, r, loadSale(t, r, issued).Path()))
	seedElsewhereSale(t, f)
	_, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	require.NoError(t, runSkip(t, r, "123/092026/5", "--reason", "a client's test"))
	skip := headHash(t, r)
	_, err = runBook(t, r, issued, "", "--yes")
	require.NoError(t, err)

	_, err = runRevert(t, r, skip[:7], "", "--yes")
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.KSeFSales, 1, "only the sale issued elsewhere")
	assert.Equal(t, "123/092026/5", recs.KSeFSales[0].Number)
	assert.Nil(t, recs.KSeFSales[0].Skip, "its skip is undone")
	_, ok := recs.Sale(issued)
	assert.True(t, ok)
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	requireClean(t, r)
	requireVerified(t, r)
}

// a draft record and a held record of one number are refused as two
// records of one invoice
func TestRevert_RefusesADraftBesideAHeldRecord(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	k := invoices.KSeFSaleRecord{Schema: invoices.SchemaKSeFSale, KSeFNumber: "5555555555-20261006-0000000000D1-D1", Environment: "prod",
		Number: issued, IssueDate: books.NewDate(2026, 10, 6), Currency: "EUR"}
	data, err := books.MarshalDocument(k)
	require.NoError(t, err)
	commitAs(t, r, "books: replay", map[string]string{k.Path(): string(data)})
	require.NoError(t, r.RemoveFile(k.Path()))
	removed, err := r.Commit(t.Context(), "books: replay")
	require.NoError(t, err)
	head := headHash(t, r)

	_, err = runRevert(t, r, removed[:7], "", "--yes")
	assert.ErrorContains(t, err, "the revert would leave two records of invoice FV/2026/10/001")
	assert.Equal(t, head, headHash(t, r))
	requireClean(t, r)
}

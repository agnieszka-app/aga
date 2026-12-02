package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// commitAs writes files and commits them under message, as a command or a
// hand edit would, and returns the commit's hash
func commitAs(t *testing.T, r *repo.Repo, message string, files map[string]string) string {
	t.Helper()
	for p, content := range files {
		require.NoError(t, r.WriteFile(p, []byte(content)))
	}
	hash, err := r.Commit(context.Background(), message)
	require.NoError(t, err)
	return hash
}

// headHash is the books' HEAD
func headHash(t *testing.T, r *repo.Repo) string {
	t.Helper()
	hash, err := r.HeadCommit(context.Background())
	require.NoError(t, err)
	return hash
}

// listRevert runs aga revert without a change and returns what it printed
func listRevert(t *testing.T, r *repo.Repo, args ...string) string {
	t.Helper()
	o := &revertOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	require.NoError(t, o.run(context.Background(), r, s))
	return out.String()
}

// requireOrder fails unless each part appears in text after the one before
func requireOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	at := 0
	for _, part := range parts {
		i := strings.Index(text[at:], part)
		require.GreaterOrEqual(t, i, 0, "%q after position %d in:\n%s", part, at, text)
		at += i + len(part)
	}
}

func TestRevertList(t *testing.T) {
	ctx := context.Background()
	r := septemberBooks(t)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	closed := headHash(t, r)

	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/10/001", "2026-10-31", "100.00")), "--yes")
	require.NoError(t, err)
	imported := headHash(t, r)
	issued := commitAs(t, r, "invoice: issue FV/2026/10/002 (KSeF K-2)", map[string]string{"documents/sales/2026/FV-2026-10-002.ksef.json": "{}"})
	credentials := commitAs(t, r, "config: ksef test", map[string]string{"ksef-note.txt": "x"})

	out := listRevert(t, r)
	requireOrder(t, out,
		"Changes you can undo, newest first",
		credentials[:7], "config: ksef test", "stays: the books' KSeF credentials",
		issued[:7], "invoice: issue FV/2026/10/002", "stays: sent to KSeF",
		imported[:7], "books: import FV/2026/10/001",
		"Stops at "+closed[:7], "books: close 2026-09",
		"a closed month is corrected with a korekta (aga books correct)")
	assert.NotContains(t, out, "fx-fetch", "nothing below the close is listed")
}

func TestRevertList_ForcePastAHandCommit(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "1.00")), "--yes")
	require.NoError(t, err)
	hand := commitAs(t, r, "fix the settings by hand", map[string]string{"note.txt": "x"})
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "2.00")), "--yes")
	require.NoError(t, err)

	out := listRevert(t, r)
	requireOrder(t, out, "books: import FV/2026/09/002", "Stops at "+hand[:7], "fix the settings by hand",
		"made outside aga: add --force to undo past it")
	assert.NotContains(t, out, "FV/2026/09/001")

	out = listRevert(t, r, "--force")
	requireOrder(t, out, "books: import FV/2026/09/002", hand[:7], "fix the settings by hand", "made outside aga",
		"books: import FV/2026/09/001", "Stops at ", "books: init", "the books' start")
}

func TestRevertList_FiledStops(t *testing.T) {
	for _, subject := range []string{"books: jpk-ewp 2026 v1", "books: vat-ue 2026-09 v1 filed"} {
		t.Run(subject, func(t *testing.T) {
			r := newTestBooks(t)
			filed := commitAs(t, r, subject, map[string]string{"jpk/2026/file.json": "{}"})
			_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "1.00")), "--yes")
			require.NoError(t, err)

			out := listRevert(t, r)
			requireOrder(t, out, "books: import FV/2026/09/001", "Stops at "+filed[:7], subject, "it was filed with the offices")
		})
	}
}

func TestRevertList_NothingToUndo(t *testing.T) {
	ctx := context.Background()
	r := septemberBooks(t)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	closed := headHash(t, r)

	out := listRevert(t, r)
	assert.Equal(t, "Nothing to undo since "+closed[:7], strings.SplitN(out, " (", 2)[0])
	assert.Contains(t, out, "books: close 2026-09")

	commitAs(t, r, "invoice: issue FV/2026/10/002 (KSeF K-2)", map[string]string{"documents/sales/2026/FV-2026-10-002.ksef.json": "{}"})
	out = listRevert(t, r)
	assert.True(t, strings.HasPrefix(out, "Nothing to undo since "+closed[:7]), "a kept send alone is nothing to undo:\n%s", out)
}

func TestRevertList_UndoneByAnEarlierRevert(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "1.00")), "--yes")
	require.NoError(t, err)
	first := headHash(t, r)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "2.00")), "--yes")
	require.NoError(t, err)
	second := headHash(t, r)
	undo := commitAs(t, r, "books: revert "+first[:7]+" and 1 later change\n\nrange: "+first+".."+second, map[string]string{"undo.txt": "x"})

	out := listRevert(t, r)
	requireOrder(t, out, undo[:7], "books: revert",
		second[:7], "undone by "+undo[:7],
		first[:7], "undone by "+undo[:7])

	redo := commitAs(t, r, "books: revert "+undo[:7]+"\n\nrange: "+undo+".."+undo, map[string]string{"redo.txt": "x"})
	out = listRevert(t, r)
	requireOrder(t, out, redo[:7], undo[:7], "undone by "+redo[:7], second[:7], first[:7])
	assert.NotContains(t, out, "undone by "+undo[:7], "the changes the undone revert took back are back")
}

func TestRevertList_Polish(t *testing.T) {
	withLanguage(t)
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "1.00")), "--yes")
	require.NoError(t, err)

	i18n.Set(i18n.PL)
	out := listRevert(t, r)
	requireOrder(t, out, "Zmiany, które możesz cofnąć, od najnowszej", "books: import FV/2026/09/001", "Kończy się na ", "books: init", "początek ksiąg")
}

// runRevert runs aga revert <change> with input as the answer to its
// question and returns what it printed
func runRevert(t *testing.T, r *repo.Repo, change, input string, args ...string) (string, error) {
	t.Helper()
	o := &revertOptions{}
	parseOpts(t, o, args...)
	o.change = change
	s, out, _ := testStreams(input)
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func TestRevert_LastPayment(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	pay := headHash(t, r)
	require.True(t, r.Exists("inputs/payments/2026/2026-10-05_FV-2026-09-001_01.json"))

	out, err := runRevert(t, r, pay[:7], "y\n")
	require.NoError(t, err)
	requireOrder(t, out, "Undo these changes:", pay[:7]+"  books: pay FV/2026/09/001 5000.00 EUR on 2026-10-05",
		"Undo them? [y/N]", "✓ revert "+pay[:7]+" (commit ")
	assert.Equal(t, "books: revert "+pay[:7]+"\n\nrange: "+pay+".."+pay+"\nundone: "+pay[:7]+" books: pay FV/2026/09/001 5000.00 EUR on 2026-10-05",
		lastCommitMessage(t, r))
	assert.False(t, r.Exists("inputs/payments/2026/2026-10-05_FV-2026-09-001_01.json"), "the payment is gone")
	requireClean(t, r)
	requireVerified(t, r)

	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"), "the payment can be recorded again")
}

func TestRevert_OlderChangeTakesTheLaterOnes(t *testing.T) {
	ctx := context.Background()
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	pay := headHash(t, r)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	fx := headHash(t, r)
	zus := &booksZUSPaidOptions{}
	parseOpts(t, zus, "--date", "2026-10-06", "--for", "2026-09", "--social", "1788.29", "--labour-fund", "138.47", "--health", "483.95")
	require.NoError(t, zus.run(ctx, r, s))
	paid := headHash(t, r)

	out, err := runRevert(t, r, pay[:7], "", "--yes", "--reason", "booked the wrong payment")
	require.NoError(t, err)
	assert.NotContains(t, out, "[y/N]", "--yes asks nothing")
	requireOrder(t, out, "Undo these changes:", paid[:7], fx[:7], pay[:7], "✓ revert "+pay[:7]+" and 2 later changes")
	msg := lastCommitMessage(t, r)
	requireOrder(t, msg, "books: revert "+pay[:7]+" and 2 later changes", "range: "+pay+".."+paid,
		"undone: "+paid[:7]+" books: zus-paid", "undone: "+fx[:7]+" books: fx-fetch", "undone: "+pay[:7]+" books: pay",
		"Reason: booked the wrong payment")
	assert.False(t, r.Exists("inputs/payments/2026/2026-10-05_FV-2026-09-001_01.json"))
	assert.False(t, r.Exists("inputs/zus/2026/2026-10-06.json"))
	requireClean(t, r)
	requireVerified(t, r)
}

func TestRevert_Redo(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	pay := headHash(t, r)
	_, err := runRevert(t, r, pay[:7], "", "--yes")
	require.NoError(t, err)
	undo := headHash(t, r)

	_, err = runRevert(t, r, pay[:7], "", "--yes")
	assert.ErrorContains(t, err, pay[:7]+" was undone already by "+undo[:7]+": undo "+undo[:7]+" to bring it back")

	_, err = runRevert(t, r, undo[:7], "", "--yes")
	require.NoError(t, err)
	assert.True(t, r.Exists("inputs/payments/2026/2026-10-05_FV-2026-09-001_01.json"), "undoing the revert brings the payment back")
	assert.Contains(t, listRevert(t, r), "undone by "+headHash(t, r)[:7])
	requireVerified(t, r)
}

func TestRevert_NothingChanges(t *testing.T) {
	ctx := context.Background()
	r := newTestBooks(t)
	added := commitAs(t, r, "books: replay", map[string]string{"notes.md": "x"})
	require.NoError(t, r.RemoveFile("notes.md"))
	_, err := r.Commit(ctx, "books: replay")
	require.NoError(t, err)
	head := headHash(t, r)

	out, err := runRevert(t, r, added[:7], "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing changes: the books are as they were before "+added[:7]+".")
	assert.Equal(t, head, headHash(t, r), "nothing is committed")
	requireClean(t, r)
}

func TestRevert_Refusals(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	pay := headHash(t, r)

	_, err := runRevert(t, r, "zz-top", "", "--yes")
	assert.ErrorContains(t, err, "zz-top is not a change: name one by the hash aga revert lists")
	_, err = runRevert(t, r, "abcdef12", "", "--yes")
	assert.ErrorContains(t, err, "abcdef12 is not among the books' changes")

	out, err := runRevert(t, r, pay[:7], "n\n")
	assert.ErrorContains(t, err, "revert cancelled; the books are unchanged")
	assert.Contains(t, out, "Undo these changes:")
	assert.Equal(t, pay, headHash(t, r))

	require.NoError(t, r.WriteFile("inputs/stray.json", []byte("{}")))
	_, err = runRevert(t, r, pay[:7], "", "--yes")
	assert.ErrorContains(t, err, "uncommitted changes")
	require.NoError(t, r.RemoveFile("inputs/stray.json"))

	for _, op := range []struct{ marker, name string }{{"REVERT_HEAD", "revert"}, {"MERGE_HEAD", "merge"}} {
		marker := r.Dir() + "/.git/" + op.marker
		require.NoError(t, r.WriteFile(".git/"+op.marker, []byte(pay)))
		_, err = runRevert(t, r, pay[:7], "", "--yes")
		assert.ErrorContains(t, err, "a git "+op.name+" is in progress in the books: finish it, or run git "+op.name+" --abort")
		require.NoError(t, os.Remove(marker))
	}

	issued := commitAs(t, r, "invoice: issue FV/2026/10/009 (KSeF K-9)", map[string]string{"documents/sales/2026/FV-2026-10-009.ksef.json": "{}"})
	_, err = runRevert(t, r, issued[:7], "", "--yes")
	assert.ErrorContains(t, err, issued[:7]+" stays: it was sent to KSeF; name a change above it in the list")
}

func TestRevert_StopsAtTheClose(t *testing.T) {
	ctx := context.Background()
	r := septemberBooks(t)
	imported := headHash(t, r)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	closed := headHash(t, r)

	for _, name := range []string{imported[:7], closed[:7]} {
		_, err := runRevert(t, r, name, "", "--yes")
		assert.ErrorContains(t, err, name+" cannot be undone: the list stops at "+closed[:7]+" (books: close 2026-09): a closed month is corrected with a korekta")
	}
	assert.Equal(t, closed, headHash(t, r))
}

func TestRevert_ForcePastAHandCommit(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "1.00")), "--yes")
	require.NoError(t, err)
	imported := headHash(t, r)
	commitAs(t, r, "notes by hand", map[string]string{"notes.md": "x"})

	_, err = runRevert(t, r, imported[:7], "", "--yes")
	assert.ErrorContains(t, err, "made outside aga: add --force to undo past it")

	out, err := runRevert(t, r, imported[:7], "", "--yes", "--force")
	require.NoError(t, err)
	assert.Contains(t, out, "notes by hand")
	assert.False(t, r.Exists("notes.md"), "the hand commit is undone too")
	assert.False(t, r.Exists("inputs/sales/2026/FV-2026-09-001.json"))
	requireVerified(t, r)
}

func TestRevert_FailedCommitPutsTheBooksBack(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	pay := headHash(t, r)

	old := commitBooksMessage
	commitBooksMessage = func(context.Context, *repo.Repo, string) (string, error) { return "", errors.New("disk full") }
	t.Cleanup(func() { commitBooksMessage = old })

	_, err := runRevert(t, r, pay[:7], "", "--yes")
	assert.ErrorContains(t, err, "disk full")
	assert.Equal(t, pay, headHash(t, r))
	requireClean(t, r)
	assert.True(t, r.Exists("inputs/payments/2026/2026-10-05_FV-2026-09-001_01.json"), "the payment is back in place")
}

func TestRevertWalkFind(t *testing.T) {
	row := func(hash string) revertRow {
		return revertRow{Entry: repo.Entry{Hash: hash, Short: hash[:7], Subject: "books: replay"}, kind: kindUndoable}
	}
	stop := revertRow{Entry: repo.Entry{Hash: "9999999aaaa", Short: "9999999", Subject: "books: close 2026-09"}, kind: kindStop, prefix: booksPrefix, word: "close"}
	w := revertWalk{rows: []revertRow{row("abcd111aaaa"), row("abcd222aaaa"), row("ef01333aaaa")}, stop: &stop,
		below: []repo.Entry{{Hash: "1234567aaaa", Short: "1234567"}}}

	at, err := w.find("EF01")
	require.NoError(t, err)
	assert.Equal(t, 2, at, "a prefix in any case")
	_, err = w.find("abcd")
	assert.ErrorContains(t, err, "abcd names several changes (abcd111, abcd222): give more of its hash")
	for _, past := range []string{"9999", "1234"} {
		_, err = w.find(past)
		assert.ErrorContains(t, err, "the list stops at 9999999 (books: close 2026-09)")
	}
	_, err = w.find("5555")
	assert.ErrorContains(t, err, "is not among the books' changes")
}

func TestRevert_LeavesTagsAlone(t *testing.T) {
	ctx := context.Background()
	r := septemberBooks(t)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	closed := headHash(t, r)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	pay := headHash(t, r)

	_, err := runRevert(t, r, pay[:7], "", "--yes")
	require.NoError(t, err)
	tagged, err := exec.Command("git", "-C", r.Dir(), "rev-parse", "period/2026-09^{commit}").Output()
	require.NoError(t, err)
	assert.Equal(t, closed, strings.TrimSpace(string(tagged)), "the close's tag stays where it was")
	requireVerified(t, r)
}

// a revert never takes back .gitignore: the rule that keeps the insecure
// credentials out of git stays, so they never show as untracked
func TestRevert_KeepsGitignore(t *testing.T) {
	r := septemberBooks(t)
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	pay := headHash(t, r)
	// as ksef config adds the rule to books from before it
	require.NoError(t, r.WriteFile(".gitignore", []byte("notes/\n")))
	require.NoError(t, r.EnsureIgnore(repo.CredentialsIgnore))
	commitAs(t, r, "config: ksef test", nil)
	require.NoError(t, os.MkdirAll(filepath.Join(r.Dir(), repo.CredentialsDir), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), repo.CredentialsDir, "ksef_credentials.0123456789abcdef.cred"), []byte("{}"), 0o600))

	_, err := runRevert(t, r, pay[:7], "", "--yes", "--reason", "the wrong payment")
	require.NoError(t, err)
	assert.False(t, r.Exists("inputs/payments/2026/2026-10-05_FV-2026-09-001_01.json"), "the payment undone")
	data, err := r.ReadFile(".gitignore")
	require.NoError(t, err)
	assert.Equal(t, "notes/\n/.credentials/\n", string(data), ".gitignore as it is at HEAD")
	requireClean(t, r)
}

// the walk reads the history, then the changes of the commits above the
// stop in one more call, however many they are
func TestRevertWalk_TwoGitCalls(t *testing.T) {
	ctx := context.Background()
	r := newTestBooks(t)
	for i := range 5 {
		commitAs(t, r, "books: replay", map[string]string{fmt.Sprintf("inputs/n%d.json", i): "{}"})
	}
	sent := commitAs(t, r, "books: import FV/2026/10/002", map[string]string{"documents/sales/2026/FV-2026-10-002.ksef.json": "{}"})

	before := repo.GitCalls()
	w, err := walkRevert(ctx, r, false)
	require.NoError(t, err)
	assert.Equal(t, int64(2), repo.GitCalls()-before)
	require.Len(t, w.rows, 7, "the sent import, 5 replays and the params")
	assert.Equal(t, kindKept, w.rows[0].kind, "a send read from the changes")
	assert.Equal(t, sent, w.rows[0].Hash)
	assert.Equal(t, []string{"documents/sales/2026/FV-2026-10-002.ksef.json"}, w.rows[0].sends)
	assert.Equal(t, "books: init", w.stop.Subject)

	// nothing above the stop: the history alone
	commitAs(t, r, "books: close 2026-09", map[string]string{"periods/2026-09.json": "{}"})
	before = repo.GitCalls()
	w, err = walkRevert(ctx, r, false)
	require.NoError(t, err)
	assert.Equal(t, int64(1), repo.GitCalls()-before)
	assert.Empty(t, w.rows)
	assert.Equal(t, "books: close 2026-09", w.stop.Subject)
}

// a period/ tag stops the list whatever git's log.decorate says: with
// log.decorate=full aga read no tag before, so --force went past a hand
// commit tagged period/…
func TestRevertList_ForceStopsAtATaggedHandCommitWhateverTheDecoration(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "1.00")), "--yes")
	require.NoError(t, err)
	hand := commitAs(t, r, "fix the settings by hand", map[string]string{"note.txt": "x"})
	out, err := exec.Command("git", "-C", r.Dir(), "tag", "period/2026-09").CombinedOutput()
	require.NoError(t, err, string(out))
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "2.00")), "--yes")
	require.NoError(t, err)
	out, err = exec.Command("git", "-C", r.Dir(), "config", "log.decorate", "full").CombinedOutput()
	require.NoError(t, err, string(out))

	list := listRevert(t, r, "--force")
	requireOrder(t, list, "books: import FV/2026/09/002", "Stops at "+hand[:7], "fix the settings by hand")
	assert.NotContains(t, list, "FV/2026/09/001")
}

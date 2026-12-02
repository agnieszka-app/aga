package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHistory(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}")))
	first, err := r.Commit(ctx, "books: import a\n\nReason: first one")
	require.NoError(t, err)
	require.NoError(t, r.Tag(ctx, "period/2026-09", "close"))
	require.NoError(t, r.WriteFile("inputs/b.json", []byte("{}")))
	second, err := r.Commit(ctx, "books: import b")
	require.NoError(t, err)

	h, err := r.History(ctx)
	require.NoError(t, err)
	require.Len(t, h, 3, "init, a, b")
	assert.Equal(t, second, h[0].Hash, "newest first")
	assert.Equal(t, "books: import b", h[0].Subject)
	assert.Empty(t, h[0].Body)
	assert.Empty(t, h[0].Tags)
	assert.Equal(t, 1, h[0].Parents)
	assert.True(t, len(h[0].Short) >= 7 && second[:len(h[0].Short)] == h[0].Short)
	assert.False(t, h[0].Time.IsZero())

	assert.Equal(t, first, h[1].Hash)
	assert.Equal(t, "Reason: first one", h[1].Body)
	assert.Equal(t, []string{"period/2026-09"}, h[1].Tags)

	assert.Equal(t, "books: init", h[2].Subject)
	assert.Equal(t, 0, h[2].Parents)
}

func TestFilesAtCommit(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	require.NoError(t, r.WriteFile("invoices/sales/2026/FV-1.json", []byte(`{"a":1}`)))
	require.NoError(t, r.WriteFile("invoices/sales/2027/FV-2.json", []byte("{}")))
	at, err := r.Commit(ctx, "invoice: draft")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("invoices/sales/2026/FV-1.json", []byte(`{"a":2}`)))
	_, err = r.Commit(ctx, "invoice: replace")
	require.NoError(t, err)

	assert.True(t, r.ExistsAt(ctx, at, "invoices/sales/2026/FV-1.json"))
	assert.False(t, r.ExistsAt(ctx, at, "invoices/sales/2026/FV-9.json"))
	data, err := r.ReadAt(ctx, at, "invoices/sales/2026/FV-1.json")
	require.NoError(t, err)
	assert.Equal(t, `{"a":1}`, string(data), "as that commit has it")
	files, err := r.FilesAt(ctx, at, "invoices/sales")
	require.NoError(t, err)
	assert.Equal(t, []string{"invoices/sales/2026/FV-1.json", "invoices/sales/2027/FV-2.json"}, files)
}

func TestRestore(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	before, err := r.HeadCommit(ctx)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}")))
	require.NoError(t, r.WriteFile("derived/periods/2026-09.json", []byte("{}")))
	require.NoError(t, r.WriteFile(".gitattributes", []byte("* text eol=lf\nmore\n")))
	_, err = r.Commit(ctx, "books: import a")
	require.NoError(t, err)

	require.NoError(t, r.Restore(ctx, before, ".", ":(exclude)derived", ":(exclude).gitattributes"))
	assert.False(t, r.Exists("inputs/a.json"), "a file the source does not have is removed")
	assert.True(t, r.Exists("derived/periods/2026-09.json"), "excluded derived/ stays")
	attrs, err := r.ReadFile(".gitattributes")
	require.NoError(t, err)
	assert.Contains(t, string(attrs), "more", "excluded .gitattributes stays")
	status, err := r.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"inputs/a.json"}, status, "the removal is staged")

	assert.Error(t, r.Restore(ctx, before, "inputs/missing.json"), "a path neither the source nor the index has")
}

func TestRollback(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	parent, err := r.HeadCommit(ctx)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}")))
	require.NoError(t, r.WriteFile(".gitignore", []byte("secret.cred\n")))
	head, err := r.Commit(ctx, "books: import a")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), "secret.cred"), []byte("x"), 0o600))

	// a revert that got as far as writing derived files before failing
	require.NoError(t, r.Restore(ctx, parent, ".", ":(exclude)derived"))
	require.NoError(t, r.WriteDerived(map[string][]byte{"derived/periods/2026-10.json": []byte("{}")}))
	status, err := r.Status(ctx)
	require.NoError(t, err)
	require.Contains(t, status, "derived/periods/2026-10.json")

	require.NoError(t, r.Rollback(ctx))
	got, err := r.HeadCommit(ctx)
	require.NoError(t, err)
	assert.Equal(t, head, got, "HEAD unchanged")
	assert.True(t, r.Exists("inputs/a.json"), "the tracked file is back")
	assert.True(t, r.Exists(".gitignore"))
	assert.False(t, r.Exists("derived/periods/2026-10.json"), "the untracked derived file is gone")
	assert.True(t, r.Exists("secret.cred"), "a file git ignores stays")
	assert.NoError(t, r.RequireClean(ctx))
}

func TestChanged(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	changed, err := r.Changed(ctx)
	require.NoError(t, err)
	assert.False(t, changed)

	// staged one way, written back as HEAD has it: a status, but no change
	before, err := r.HeadCommit(ctx)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}")))
	_, err = r.Commit(ctx, "books: import a")
	require.NoError(t, err)
	require.NoError(t, r.Restore(ctx, before, "."))
	require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}")))
	status, err := r.Status(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, status)
	changed, err = r.Changed(ctx)
	require.NoError(t, err)
	assert.False(t, changed)

	require.NoError(t, r.WriteFile("inputs/b.json", []byte("{}")))
	changed, err = r.Changed(ctx)
	require.NoError(t, err)
	assert.True(t, changed)
}

func TestOperationInProgress(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	_, ok := r.OperationInProgress(ctx)
	assert.False(t, ok)

	for _, tt := range []struct{ marker, name string }{
		{"REVERT_HEAD", "revert"}, {"MERGE_HEAD", "merge"}, {"CHERRY_PICK_HEAD", "cherry-pick"}, {"rebase-merge", "rebase"},
	} {
		path := filepath.Join(r.Dir(), ".git", tt.marker)
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
		name, ok := r.OperationInProgress(ctx)
		assert.True(t, ok, tt.marker)
		assert.Equal(t, tt.name, name)
		require.NoError(t, os.Remove(path))
	}
}

// historyFixture are books whose history holds the first commit, a commit
// adding, changing and deleting files (in a subdirectory, with a space and
// non-ASCII letters in a name), an empty commit, a tag and a merge
func historyFixture(t *testing.T) *Repo {
	t.Helper()
	r := newRepo(t)
	ctx := context.Background()
	require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}")))
	require.NoError(t, r.WriteFile("inputs/b.json", []byte("{}")))
	require.NoError(t, r.WriteFile("inputs/x/y.json", []byte("{}")))
	_, err := r.Commit(ctx, "books: add")
	require.NoError(t, err)
	require.NoError(t, r.Tag(ctx, "period/2026-09", "books: close 2026-09"))

	require.NoError(t, r.WriteFile("inputs/a.json", []byte(`{"x":1}`)))
	require.NoError(t, r.RemoveFile("inputs/b.json"))
	require.NoError(t, r.WriteFile("inputs/c d.json", []byte("{}")))
	require.NoError(t, r.WriteFile("inputs/zażółć.json", []byte("{}")))
	require.NoError(t, r.RemoveFile("inputs/x/y.json"))
	require.NoError(t, r.WriteFile("inputs/x/z.json", []byte("{}")))
	_, err = r.Commit(ctx, "books: change")
	require.NoError(t, err)

	gitIn(t, r.Dir(), "commit", "--quiet", "--allow-empty", "-m", "empty")
	gitIn(t, r.Dir(), "checkout", "--quiet", "-b", "side")
	require.NoError(t, r.WriteFile("inputs/side.json", []byte("{}")))
	_, err = r.Commit(ctx, "books: side")
	require.NoError(t, err)
	gitIn(t, r.Dir(), "checkout", "--quiet", "main")
	require.NoError(t, r.WriteFile("inputs/main.json", []byte("{}")))
	_, err = r.Commit(ctx, "books: main")
	require.NoError(t, err)
	gitIn(t, r.Dir(), "merge", "--quiet", "--no-ff", "-m", "merge side", "side")
	return r
}

// changesByCommit reads the changes of each commit of h one by one, as aga
// did before HistoryChanges: diff-tree against the first parent, or against
// nothing for the first commit
func changesByCommit(t *testing.T, r *Repo, h []Entry) [][]Change {
	t.Helper()
	var all [][]Change
	for _, e := range h {
		args := []string{"-C", r.Dir(), "diff-tree", "-z", "--no-commit-id", "--name-status", "-r", "--no-renames"}
		if e.Parents > 0 {
			args = append(args, e.Hash+"^1", e.Hash)
		} else {
			args = append(args, "--root", e.Hash)
		}
		out, err := exec.Command("git", args...).Output()
		require.NoError(t, err)
		fields := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
		var changes []Change
		for i := 0; i+1 < len(fields); i += 2 {
			changes = append(changes, Change{Status: fields[i][0], Path: fields[i+1]})
		}
		all = append(all, changes)
	}
	return all
}

func assertSameChanges(t *testing.T, want, got [][]Change) {
	t.Helper()
	require.Len(t, got, len(want))
	for i := range want {
		assert.ElementsMatch(t, want[i], got[i], "commit %d", i)
	}
}

func TestHistoryChanges(t *testing.T) {
	r := historyFixture(t)
	ctx := context.Background()
	h, err := r.History(ctx)
	require.NoError(t, err)
	require.Len(t, h, 6, "init, add, change, empty, main, merge")
	assert.Equal(t, 2, h[0].Parents)
	want := changesByCommit(t, r, h)
	assert.Equal(t, []Change{{'A', "inputs/side.json"}}, want[0], "a merge against its first parent")
	assert.Empty(t, want[2], "the empty commit")
	assert.Contains(t, want[5], Change{'A', "inputs/settings.json"}, "the first commit against nothing")
	assert.ElementsMatch(t, []Change{{'M', "inputs/a.json"}, {'D', "inputs/b.json"}, {'A', "inputs/c d.json"},
		{'A', "inputs/zażółć.json"}, {'D', "inputs/x/y.json"}, {'A', "inputs/x/z.json"}}, want[3])

	for n := 1; n <= len(h); n++ {
		before := GitCalls()
		got, err := r.HistoryChanges(ctx, h[:n])
		require.NoError(t, err)
		assert.Equal(t, int64(1), GitCalls()-before)
		assertSameChanges(t, want[:n], got)
	}

	before := GitCalls()
	got, err := r.HistoryChanges(ctx, nil)
	require.NoError(t, err)
	assert.Nil(t, got)
	assert.Zero(t, GitCalls()-before, "nothing to read, no call")

	// a run of commits from below the top reads as well
	got, err = r.HistoryChanges(ctx, h[2:4])
	require.NoError(t, err)
	assertSameChanges(t, want[2:4], got)

	for _, entries := range [][]Entry{{h[0], h[2]}, {h[1], h[0]}, {{Hash: strings.Repeat("0", 40)}}} {
		_, err = r.HistoryChanges(ctx, entries)
		assert.Error(t, err)
	}
	// more entries than the history has commits
	_, err = r.HistoryChanges(ctx, append(append([]Entry{}, h[4:]...), h[0]))
	assert.ErrorContains(t, err, "the books' history changed while aga read it")
}

// the logs read the same whatever the books' git config says
func TestHistoryChanges_PinnedSettings(t *testing.T) {
	r := historyFixture(t)
	ctx := context.Background()
	h, err := r.History(ctx)
	require.NoError(t, err)
	want, err := r.HistoryChanges(ctx, h)
	require.NoError(t, err)

	order := filepath.Join(t.TempDir(), "order")
	require.NoError(t, os.WriteFile(order, []byte("inputs/x/*\ninputs/c d.json\n"), 0o600))
	for _, kv := range [][2]string{
		{"log.showRoot", "false"}, {"log.diffMerges", "combined"}, {"diff.renames", "copies"},
		{"diff.orderFile", order}, {"log.showSignature", "true"}, {"log.decorate", "full"},
		{"log.excludeDecoration", "refs/tags/"}, {"core.quotePath", "true"}, {"diff.relative", "true"},
		{"color.ui", "always"}, {"format.pretty", "oneline"}, {"log.graph", "true"},
	} {
		gitIn(t, r.Dir(), "config", kv[0], kv[1])
	}
	got, err := r.History(ctx)
	require.NoError(t, err)
	assert.Equal(t, h, got)
	changes, err := r.HistoryChanges(ctx, got)
	require.NoError(t, err)
	assertSameChanges(t, want, changes)
}

// History reads a tag as period/… whatever log.decorate and
// log.excludeDecoration say
func TestHistory_TagsWhateverTheDecoration(t *testing.T) {
	for _, kv := range [][2]string{{"log.decorate", "full"}, {"log.excludeDecoration", "refs/tags/"}} {
		t.Run(kv[0], func(t *testing.T) {
			r := historyFixture(t)
			gitIn(t, r.Dir(), "config", kv[0], kv[1])
			h, err := r.History(context.Background())
			require.NoError(t, err)
			assert.Equal(t, []string{"period/2026-09"}, h[4].Tags)
			for i, e := range h {
				if i != 4 {
					assert.Empty(t, e.Tags, e.Subject)
				}
			}
		})
	}
}

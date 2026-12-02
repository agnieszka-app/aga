package repo

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	// no user identity, signing or hooks from the developer's machine
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// no background git maintenance: a detached repack in a books .git races
	// the removal of the test's temp directory ("directory not empty")
	os.Setenv("GIT_CONFIG_COUNT", "1")
	os.Setenv("GIT_CONFIG_KEY_0", "maintenance.auto")
	os.Setenv("GIT_CONFIG_VALUE_0", "false")
	os.Exit(m.Run())
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

func newRepo(t *testing.T) *Repo {
	t.Helper()
	requireGit(t)
	r, err := Init(context.Background(), filepath.Join(t.TempDir(), "books"), []byte("{}\n"))
	require.NoError(t, err)
	return r
}

func TestInit_CommitsWithoutUserIdentity(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	head, err := r.HeadCommit(ctx)
	require.NoError(t, err)
	assert.Len(t, head, 40)

	author, err := r.git.run(ctx, "log", "-1", "--format=%an <%ae> %s")
	require.NoError(t, err)
	assert.Equal(t, "Agnieszka <aga@localhost> books: init", author)

	assert.True(t, r.Exists("inputs/settings.json"))
	assert.NoError(t, r.RequireClean(ctx))
}

func TestInit_RefusesNonEmptyDir(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "x"), nil, 0o600))

	_, err := Init(context.Background(), dir, []byte("{}"))
	assert.ErrorContains(t, err, "is not empty")
}

func TestOpen(t *testing.T) {
	r := newRepo(t)

	opened, err := Open(r.Dir())
	require.NoError(t, err)
	assert.Equal(t, r.Dir(), opened.Dir())

	_, err = Open(t.TempDir())
	assert.ErrorIs(t, err, ErrNotBooks)
}

func TestDirtyDetection(t *testing.T) {
	ctx := context.Background()

	t.Run("untracked input", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.WriteFile("inputs/zus/2026/2026-10-18.json", []byte("{}")))

		var dirty *DirtyError
		require.ErrorAs(t, r.RequireClean(ctx), &dirty)
		assert.Equal(t, []string{"inputs/zus/2026/2026-10-18.json"}, dirty.Paths)
		assert.Equal(t, r.Dir(), dirty.Dir)

		accepted, err := r.RequireCleanExcept(ctx, IsInput)
		require.NoError(t, err)
		assert.Equal(t, []string{"inputs/zus/2026/2026-10-18.json"}, accepted)
	})

	t.Run("modified input", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.WriteFile("inputs/settings.json", []byte(`{"changed":true}`)))

		accepted, err := r.RequireCleanExcept(ctx, IsInput)
		require.NoError(t, err)
		assert.Equal(t, []string{"inputs/settings.json"}, accepted)
	})

	t.Run("only what allowed accepts", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.WriteFile("config.json", []byte("{}")))
		require.NoError(t, r.WriteFile("documents/sales/2026/.FV-1.ksef.json.123", []byte("{}")))

		var dirty *DirtyError
		_, err := r.RequireCleanExcept(ctx, IsInput)
		require.ErrorAs(t, err, &dirty, "not allowed unless accepted")
		assert.Equal(t, []string{"config.json", "documents/sales/2026/.FV-1.ksef.json.123"}, dirty.Paths)

		accepted, err := r.RequireCleanExcept(ctx, func(p string) bool { return p == "config.json" || strings.HasPrefix(p, "documents/") })
		require.NoError(t, err)
		assert.Equal(t, []string{"config.json", "documents/sales/2026/.FV-1.ksef.json.123"}, accepted)
	})

	t.Run("a clean tree accepts nothing", func(t *testing.T) {
		r := newRepo(t)
		accepted, err := r.RequireCleanExcept(ctx, IsInput)
		require.NoError(t, err)
		assert.Empty(t, accepted)
		require.NoError(t, r.RequireClean(ctx))
	})

	t.Run("derived or other files are refused", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.WriteFile("derived/register/2026.csv", []byte("x")))
		require.NoError(t, r.WriteFile("notes.txt", []byte("x")))

		var dirty *DirtyError
		_, err := r.RequireCleanExcept(ctx, IsInput)
		require.ErrorAs(t, err, &dirty)
		assert.Equal(t, []string{"derived/register/2026.csv", "notes.txt"}, dirty.Paths)
		assert.Equal(t, []string{"derived/register/2026.csv", "notes.txt"}, dirty.Untracked)
	})

	t.Run("an edited tracked file is not untracked", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.WriteFile("inputs/settings.json", []byte(`{"changed":true}`)))
		require.NoError(t, r.WriteFile("invoice.json", []byte("{}")))

		var dirty *DirtyError
		require.ErrorAs(t, r.RequireClean(ctx), &dirty)
		assert.Equal(t, []string{"inputs/settings.json", "invoice.json"}, dirty.Paths)
		assert.Equal(t, []string{"invoice.json"}, dirty.Untracked)
	})
}

func TestStatusEntries(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)
	require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}")))
	require.NoError(t, r.WriteFile(".gitignore", []byte("ignored.txt\n")))
	_, err := r.Commit(ctx, "books: import a")
	require.NoError(t, err)

	require.NoError(t, r.WriteFile("inputs/settings.json", []byte(`{"changed":true}`)))
	require.NoError(t, r.WriteFile("invoice.json", []byte("{}")))
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), "ignored.txt"), []byte("x"), 0o600))
	// a staged rename: under -z git prints the original path as a field of its own
	_, err = r.git.run(ctx, "mv", "inputs/a.json", "inputs/b.json")
	require.NoError(t, err)

	entries, err := r.StatusEntries(ctx)
	require.NoError(t, err)
	assert.Equal(t, []StatusEntry{
		{Path: "inputs/b.json", State: "R "},
		{Path: "inputs/settings.json", State: " M"},
		{Path: "invoice.json", State: "??"},
	}, entries, "the rename's original path is no entry, the ignored file none either")
	assert.True(t, entries[2].Untracked())
	assert.False(t, entries[0].Untracked())

	paths, err := r.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"inputs/b.json", "inputs/settings.json", "invoice.json"}, paths)
}

func TestCommitAndTag(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	require.NoError(t, r.WriteFile("inputs/zus/2026/2026-10-18.json", []byte("{}")))
	hash, err := r.Commit(ctx, "books: zus-paid 2026-10-18\n\nReason: test")
	require.NoError(t, err)
	assert.Len(t, hash, 40)
	assert.NoError(t, r.RequireClean(ctx))

	_, err = r.Commit(ctx, "books: nothing")
	assert.Error(t, err, "an empty commit is an error")

	exists, err := r.TagExists(ctx, "period/2026-09")
	require.NoError(t, err)
	assert.False(t, exists)

	require.NoError(t, r.Tag(ctx, "period/2026-09", "close 2026-09"))
	exists, err = r.TagExists(ctx, "period/2026-09")
	require.NoError(t, err)
	assert.True(t, exists)

	assert.ErrorContains(t, r.Tag(ctx, "period/2026-09", "again"), "already exists")
}

func TestWriteDerived_ReplacesContents(t *testing.T) {
	r := newRepo(t)

	require.NoError(t, r.WriteDerived(map[string][]byte{
		"derived/register/2026.csv":    []byte("a"),
		"derived/periods/2026-09.json": []byte("b"),
	}))
	require.NoError(t, r.WriteDerived(map[string][]byte{
		"derived/register/2026.csv": []byte("c"),
	}))

	data, err := r.ReadFile("derived/register/2026.csv")
	require.NoError(t, err)
	assert.Equal(t, "c", string(data))
	assert.False(t, r.Exists("derived/periods/2026-09.json"), "stale derived files are removed")

	assert.ErrorContains(t, r.WriteDerived(map[string][]byte{"inputs/x.json": nil}), "is not under derived/")
}

func TestWriteSnapshot_RefusesOverwrite(t *testing.T) {
	r := newRepo(t)

	require.NoError(t, r.WriteSnapshot("2026-09.json", []byte("v1")))
	assert.ErrorIs(t, r.WriteSnapshot("2026-09.json", []byte("v2")), ErrSnapshotExists)

	require.NoError(t, r.WriteSnapshot("2026-09.v2.json", []byte("v2")))
	names, err := r.Snapshots()
	require.NoError(t, err)
	assert.Equal(t, []string{"2026-09.json", "2026-09.v2.json"}, names)
}

func TestInputsAt(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	first, err := r.HeadCommit(ctx)
	require.NoError(t, err)

	require.NoError(t, r.WriteFile("inputs/settings.json", []byte(`{"v":2}`)))
	require.NoError(t, r.WriteFile("inputs/zus/2026/2026-10-18.json", []byte("{}")))
	_, err = r.Commit(ctx, "books: change")
	require.NoError(t, err)

	old, err := r.InputsAt(ctx, first)
	require.NoError(t, err)
	data, err := fs.ReadFile(old, "inputs/settings.json")
	require.NoError(t, err)
	assert.Equal(t, "{}\n", string(data))
	_, err = fs.ReadFile(old, "inputs/zus/2026/2026-10-18.json")
	assert.True(t, errors.Is(err, fs.ErrNotExist))
}

func TestGitErrors(t *testing.T) {
	requireGit(t)
	ctx := context.Background()

	// a plain directory with inputs/ but no git repo
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "inputs"), 0o700))
	r := &Repo{dir: dir, git: git{dir: dir}}
	_, err := r.Status(ctx)
	assert.ErrorContains(t, err, "git status: fatal: not a git repository")
}

// never skips: it is about git being absent
func TestGitNotFound(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()

	_, err := Init(context.Background(), dir, []byte("{}"))
	assert.ErrorIs(t, err, ErrGitNotFound)
}

func TestInside(t *testing.T) {
	r := newRepo(t)
	outside := t.TempDir()
	tests := []struct {
		name   string
		path   string
		rel    string
		inside bool
	}{
		{"a file in the books", filepath.Join(r.Dir(), "invoice.json"), "invoice.json", true},
		{"a file deeper in the books", filepath.Join(r.Dir(), "documents", "sales", "fv.xml"), "documents/sales/fv.xml", true},
		{"a file not written yet in a directory not made yet", filepath.Join(r.Dir(), "new", "dir", "x.html"), "new/dir/x.html", true},
		{"the books directory itself", r.Dir(), ".", true},
		{"a file outside", filepath.Join(outside, "invoice.json"), "", false},
		{"a missing file in a missing directory outside", filepath.Join(outside, "a", "b", "x.html"), "", false},
		{"the parent of the books", filepath.Dir(r.Dir()), "", false},
		{"a sibling whose name starts like the books'", r.Dir() + "-other/x.json", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rel, inside, err := r.Inside(tt.path)
			require.NoError(t, err)
			assert.Equal(t, tt.inside, inside)
			assert.Equal(t, tt.rel, rel)
		})
	}
}

// the books reached through a symlink, and a path given through one: macOS
// /tmp is a symlink to /private/tmp
func TestInside_Symlinks(t *testing.T) {
	r := newRepo(t)
	link := filepath.Join(t.TempDir(), "books-link")
	require.NoError(t, os.Symlink(r.Dir(), link))

	rel, inside, err := r.Inside(filepath.Join(link, "invoice.json"))
	require.NoError(t, err)
	assert.True(t, inside, "a path through a link to the books")
	assert.Equal(t, "invoice.json", rel)

	other, err := Open(link)
	require.NoError(t, err)
	rel, inside, err = other.Inside(filepath.Join(r.Dir(), "inputs", "x.json"))
	require.NoError(t, err)
	assert.True(t, inside, "books opened through the link, the path given directly")
	assert.Equal(t, "inputs/x.json", rel)
}

func TestInside_RelativePath(t *testing.T) {
	r := newRepo(t)
	t.Chdir(r.Dir())
	rel, inside, err := r.Inside("invoice.json")
	require.NoError(t, err)
	assert.True(t, inside)
	assert.Equal(t, "invoice.json", rel)

	_, inside, err = r.Inside(filepath.Join("..", "invoice.json"))
	require.NoError(t, err)
	assert.False(t, inside)
}

// new books ignore the secrets of AGA_INSECURE_STORAGE and Finder's
// .DS_Store, in their first commit
func TestInit_Gitignore(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)
	data, err := r.ReadFile(".gitignore")
	require.NoError(t, err)
	assert.Equal(t, "/.credentials/\n.DS_Store\n", string(data))
	tracked, err := r.git.run(ctx, "ls-files", "--error-unmatch", ".gitignore")
	require.NoError(t, err, "committed with books: init")
	assert.Equal(t, ".gitignore", strings.TrimSpace(tracked))

	require.NoError(t, os.MkdirAll(filepath.Join(r.Dir(), CredentialsDir), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), CredentialsDir, "ksef_credentials.0123456789abcdef.cred"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), ".DS_Store"), []byte("x"), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(r.Dir(), "inputs", "sales"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), "inputs", "sales", ".DS_Store"), []byte("x"), 0o600))
	entries, err := r.StatusEntries(ctx)
	require.NoError(t, err)
	assert.Empty(t, entries, "the credentials and every .DS_Store stay out of git")
	require.NoError(t, r.RequireClean(ctx))
}

func TestEnsureIgnore(t *testing.T) {
	r := newRepo(t)
	read := func() string {
		data, err := r.ReadFile(".gitignore")
		require.NoError(t, err)
		return string(data)
	}

	require.NoError(t, r.EnsureIgnore(CredentialsIgnore))
	assert.Equal(t, "/.credentials/\n.DS_Store\n", read(), "a file with the line stays as it is")

	require.NoError(t, os.Remove(filepath.Join(r.Dir(), ".gitignore")))
	require.NoError(t, r.EnsureIgnore(CredentialsIgnore))
	assert.Equal(t, "/.credentials/\n", read(), "books from before it get the file")

	require.NoError(t, r.WriteFile(".gitignore", []byte("notes/\n*.tmp")))
	require.NoError(t, r.EnsureIgnore(CredentialsIgnore))
	assert.Equal(t, "notes/\n*.tmp\n/.credentials/\n", read(), "the user's own lines kept, the missing newline added")
	require.NoError(t, r.EnsureIgnore(CredentialsIgnore))
	assert.Equal(t, "notes/\n*.tmp\n/.credentials/\n", read(), "added once")
}

func TestGitCalls_CountsEachProcess(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()

	before := GitCalls()
	_, err := r.StatusEntries(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), GitCalls()-before)

	// no git on PATH: nothing is started, so nothing is counted
	t.Setenv("PATH", "")
	before = GitCalls()
	_, err = r.StatusEntries(ctx)
	require.ErrorIs(t, err, ErrGitNotFound)
	assert.Zero(t, GitCalls()-before)
}

// clearIdentityEnv removes the four identity variables for one test
func clearIdentityEnv(t *testing.T) {
	t.Helper()
	for _, name := range identityEnv {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}
}

// the identity of aga's commits and tags is what it was before the lookup
// was skipped and kept: author, committer and tagger as git records them
func TestCommitIdentity(t *testing.T) {
	for _, tt := range []struct {
		name              string
		env               map[string]string
		config            [][2]string
		author, committer string
		lookups           int64
	}{
		{name: "none", author: "Agnieszka <aga@localhost>", committer: "Agnieszka <aga@localhost>", lookups: 1},
		{name: "in the books' config", config: [][2]string{{"user.name", "Real"}, {"user.email", "real@x"}},
			author: "Real <real@x>", committer: "Real <real@x>", lookups: 1},
		{name: "all four variables", env: map[string]string{"GIT_AUTHOR_NAME": "A", "GIT_AUTHOR_EMAIL": "a@env",
			"GIT_COMMITTER_NAME": "C", "GIT_COMMITTER_EMAIL": "c@env"},
			author: "A <a@env>", committer: "C <c@env>"},
		{name: "three of the four", env: map[string]string{"GIT_AUTHOR_NAME": "A", "GIT_AUTHOR_EMAIL": "a@env",
			"GIT_COMMITTER_EMAIL": "c@env"},
			author: "A <a@env>", committer: "Agnieszka <c@env>", lookups: 1},
		{name: "a) user.name in config, emails in the variables", config: [][2]string{{"user.name", "Real Name"}},
			env:    map[string]string{"GIT_AUTHOR_EMAIL": "a@env", "GIT_COMMITTER_EMAIL": "a@env"},
			author: "Agnieszka <a@env>", committer: "Agnieszka <a@env>", lookups: 1},
		{name: "b) user.email empty", config: [][2]string{{"user.name", "X"}, {"user.email", ""}},
			author: "Agnieszka <aga@localhost>", committer: "Agnieszka <aga@localhost>", lookups: 1},
		{name: "c) author.* and committer.name, no user.email",
			config: [][2]string{{"author.name", "AN"}, {"author.email", "an@x"}, {"committer.name", "C"}},
			author: "AN <an@x>", committer: "C <aga@localhost>", lookups: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			clearIdentityEnv(t)
			made := newRepo(t)
			ctx := context.Background()
			for _, kv := range tt.config {
				gitIn(t, made.Dir(), "config", kv[0], kv[1])
			}
			for name, value := range tt.env {
				t.Setenv(name, value)
			}
			// opened again: the lookup's answer is kept per Repo
			r, err := Open(made.Dir())
			require.NoError(t, err)

			before := GitCalls()
			require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}\n")))
			_, err = r.Commit(ctx, "books: a")
			require.NoError(t, err)
			require.NoError(t, r.Tag(ctx, "period/2026-09", "books: close 2026-09"))
			// add, commit and tag, with the lookup once when it runs
			assert.Equal(t, 3+tt.lookups, GitCalls()-before)

			assert.Equal(t, tt.author+"|"+tt.committer, gitIn(t, r.Dir(), "log", "-1", "--format=%an <%ae>|%cn <%ce>"))
			assert.Equal(t, tt.committer, gitIn(t, r.Dir(), "for-each-ref", "--format=%(taggername) %(taggeremail)",
				"refs/tags/period/2026-09"))
		})
	}
}

func TestCommitIdentity_LookupKept(t *testing.T) {
	clearIdentityEnv(t)
	made := newRepo(t)
	ctx := context.Background()

	// a zero git value, as a Repo built by hand has, keeps the answer too
	r := &Repo{dir: made.Dir(), git: git{dir: made.Dir()}}
	lookups := func(f func()) int64 {
		before := GitCalls()
		f()
		return GitCalls() - before
	}
	assert.Equal(t, int64(3), lookups(func() {
		require.NoError(t, r.WriteFile("inputs/a.json", []byte("{}\n")))
		_, err := r.Commit(ctx, "books: a")
		require.NoError(t, err)
	}), "add, the lookup, commit")
	assert.Equal(t, int64(2), lookups(func() {
		require.NoError(t, r.WriteFile("inputs/b.json", []byte("{}\n")))
		_, err := r.Commit(ctx, "books: b")
		require.NoError(t, err)
	}), "add and commit: the answer is kept")
	assert.Equal(t, int64(1), lookups(func() {
		require.NoError(t, r.Tag(ctx, "period/2026-09", "books: close 2026-09"))
	}))
	assert.Equal(t, "Agnieszka <aga@localhost>", gitIn(t, r.Dir(), "log", "-1", "--format=%an <%ae>"))
}

func TestGitErrors_NameTheSubcommand(t *testing.T) {
	clearIdentityEnv(t)
	r := newRepo(t)

	// nothing staged: the commit fails with the fallback identity in front
	_, err := r.Commit(context.Background(), "books: nothing")
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "git commit: "), err.Error())
}

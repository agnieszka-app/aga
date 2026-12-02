package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitIn runs git in dir with an identity of its own, as a person working on
// the books by hand would, and returns its trimmed output
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@x", "-c", "tag.gpgsign=false",
		"-c", "commit.gpgsign=false"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return strings.TrimSpace(string(out))
}

// answers are what HeadCommit and TagExists say, or what git's own commands
// say, about one books directory
type answers struct {
	head    string
	headErr bool
	tag     bool
	tagErr  bool
}

// repoAnswers asks r and returns the answers and how many git processes
// they took
func repoAnswers(t *testing.T, r *Repo, tag string) (answers, int64) {
	t.Helper()
	ctx := context.Background()
	before := GitCalls()
	var a answers
	var err error
	a.head, err = r.HeadCommit(ctx)
	a.headErr = err != nil
	a.tag, err = r.TagExists(ctx, tag)
	a.tagErr = err != nil
	return a, GitCalls() - before
}

// gitAnswers runs the git commands HeadCommit and TagExists ran before they
// read refs themselves
func gitAnswers(dir, tag string) answers {
	var a answers
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		a.headErr = true
	} else {
		a.head = strings.TrimSpace(string(out))
	}
	out, err = exec.Command("git", "-C", dir, "tag", "--list", tag).Output()
	a.tagErr = err != nil
	a.tag = err == nil && strings.TrimSpace(string(out)) == tag
	return a
}

// assertLikeGit checks r answers as git does, reading refs itself (no git
// call) or leaving them to git, as plain says
func assertLikeGit(t *testing.T, r *Repo, tag string, plain bool) answers {
	t.Helper()
	got, calls := repoAnswers(t, r, tag)
	want := gitAnswers(r.Dir(), tag)
	if got.headErr {
		got.head = ""
	}
	assert.Equal(t, want, got)
	if plain {
		assert.Zero(t, calls, "refs read from .git")
	} else {
		assert.Positive(t, calls, "refs left to git")
	}
	return got
}

// bareBooks is a directory with inputs/ and a git repository made by git
// itself with initArgs, holding one commit, opened as books
func bareBooks(t *testing.T, initArgs ...string) *Repo {
	t.Helper()
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "books")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "inputs"), 0o700))
	gitIn(t, dir, append([]string{"init", "--quiet", "--initial-branch=main"}, initArgs...)...)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "inputs", "settings.json"), []byte("{}\n"), 0o600))
	gitIn(t, dir, "add", "--all")
	gitIn(t, dir, "commit", "--quiet", "-m", "books: init")
	r, err := Open(dir)
	require.NoError(t, err)
	return r
}

// gitAtLeast reports whether git is at least major.minor
func gitAtLeast(t *testing.T, major, minor int) bool {
	t.Helper()
	out := gitIn(t, ".", "version")
	fields := strings.Split(strings.Fields(strings.TrimPrefix(out, "git version "))[0], ".")
	if len(fields) < 2 {
		return false
	}
	ma, _ := strconv.Atoi(fields[0])
	mi, _ := strconv.Atoi(fields[1])
	return ma > major || ma == major && mi >= minor
}

func writeGitFile(t *testing.T, r *Repo, rel, content string) {
	t.Helper()
	path := filepath.Join(r.Dir(), ".git", filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestRefs_PlainBooks(t *testing.T) {
	ctx := context.Background()

	t.Run("loose branch and tag", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.Tag(ctx, "period/2026-09", "books: close 2026-09"))
		got := assertLikeGit(t, r, "period/2026-09", true)
		assert.Len(t, got.head, 40)
		assert.True(t, got.tag)
		assertLikeGit(t, r, "period/2026-10", true)
	})

	t.Run("packed branch and annotated tag", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.Tag(ctx, "period/2026-09", "books: close 2026-09"))
		gitIn(t, r.Dir(), "pack-refs", "--all")
		packed, err := os.ReadFile(filepath.Join(r.Dir(), ".git", "packed-refs"))
		require.NoError(t, err)
		require.Contains(t, string(packed), "\n^", "the annotated tag has its peeled line")
		require.NoFileExists(t, filepath.Join(r.Dir(), ".git", "refs", "heads", "main"))
		got := assertLikeGit(t, r, "period/2026-09", true)
		assert.True(t, got.tag)
		assertLikeGit(t, r, "period/2026-10", true)
	})

	t.Run("detached HEAD", func(t *testing.T) {
		r := newRepo(t)
		gitIn(t, r.Dir(), "checkout", "--quiet", "--detach")
		got := assertLikeGit(t, r, "period/2026-09", true)
		assert.Len(t, got.head, 40)
	})

	t.Run("a tag named period", func(t *testing.T) {
		// no tag period/… can exist beside a file refs/tags/period
		r := newRepo(t)
		gitIn(t, r.Dir(), "tag", "period")
		got := assertLikeGit(t, r, "period/2026-09", true)
		assert.False(t, got.tag)
	})

	t.Run("no commit yet", func(t *testing.T) {
		requireGit(t)
		dir := filepath.Join(t.TempDir(), "books")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "inputs"), 0o700))
		gitIn(t, dir, "init", "--quiet", "--initial-branch=main")
		r, err := Open(dir)
		require.NoError(t, err)

		before := GitCalls()
		_, err = r.HeadCommit(ctx)
		assert.ErrorContains(t, err, "git rev-parse: ", "git's own error")
		assert.Equal(t, int64(1), GitCalls()-before)

		before = GitCalls()
		exists, err := r.TagExists(ctx, "period/2026-09")
		require.NoError(t, err)
		assert.False(t, exists)
		assert.Zero(t, GitCalls()-before)
	})
}

func TestRefs_NotPlainBooks(t *testing.T) {
	const tag = "period/2026-09"

	t.Run("reftable", func(t *testing.T) {
		requireGit(t)
		if !gitAtLeast(t, 2, 45) {
			t.Skip("git older than 2.45 makes no reftable books")
		}
		r := bareBooks(t, "--ref-format=reftable")
		gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
		assert.True(t, assertLikeGit(t, r, tag, false).tag)
	})

	t.Run("worktree", func(t *testing.T) {
		r := newRepo(t)
		gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
		wt := filepath.Join(t.TempDir(), "wt")
		gitIn(t, r.Dir(), "worktree", "add", "--quiet", "--detach", wt)
		w, err := Open(wt)
		require.NoError(t, err)
		assert.True(t, assertLikeGit(t, w, tag, false).tag)
	})

	t.Run("commondir", func(t *testing.T) {
		common := newRepo(t)
		gitIn(t, common.Dir(), "tag", "-a", tag, "-m", "x")
		dir := filepath.Join(t.TempDir(), "books")
		for _, sub := range []string{"inputs", ".git/objects", ".git/refs"} {
			require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0o700))
		}
		r, err := Open(dir)
		require.NoError(t, err)
		writeGitFile(t, r, "HEAD", "ref: refs/heads/main\n")
		writeGitFile(t, r, "commondir", filepath.Join(common.Dir(), ".git")+"\n")
		got := assertLikeGit(t, r, tag, false)
		assert.True(t, got.tag, "the tag of the common dir")
	})

	for _, name := range []string{"GIT_DIR", "GIT_REFERENCE_BACKEND"} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
			value := filepath.Join(r.Dir(), ".git")
			if name == "GIT_REFERENCE_BACKEND" {
				value = "reftable"
			}
			t.Setenv(name, value)
			assertLikeGit(t, r, tag, false)
		})
	}

	t.Run("sha256", func(t *testing.T) {
		requireGit(t)
		if !gitAtLeast(t, 2, 29) {
			t.Skip("git older than 2.29 makes no sha256 books")
		}
		r := bareBooks(t, "--object-format=sha256")
		gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
		got := assertLikeGit(t, r, tag, false)
		assert.Len(t, got.head, 64)
	})

	t.Run("extensions in capitals", func(t *testing.T) {
		r := newRepo(t)
		gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
		gitIn(t, r.Dir(), "config", "core.repositoryformatversion", "1")
		config, err := os.ReadFile(filepath.Join(r.Dir(), ".git", "config"))
		require.NoError(t, err)
		writeGitFile(t, r, "config", string(config)+"[EXTENSIONS]\n\tWORKTREECONFIG = false\n")
		assert.True(t, assertLikeGit(t, r, tag, false).tag)
	})

	t.Run("a .git without HEAD inside another repository", func(t *testing.T) {
		outer := newRepo(t)
		gitIn(t, outer.Dir(), "tag", "-a", tag, "-m", "x")
		dir := filepath.Join(outer.Dir(), "books")
		for _, sub := range []string{"inputs", ".git/objects", ".git/refs"} {
			require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0o700))
		}
		r, err := Open(dir)
		require.NoError(t, err)
		got := assertLikeGit(t, r, tag, false)
		assert.True(t, got.tag, "git walks up to the outer repository")
	})
}

func TestRefs_LeftToGitInPlainBooks(t *testing.T) {
	const tag = "period/2026-09"

	t.Run("HEAD outside refs", func(t *testing.T) {
		r := newRepo(t)
		writeGitFile(t, r, "HEAD", "ref: ../../x\n")
		got := assertLikeGit(t, r, tag, false)
		assert.True(t, got.headErr)
	})

	t.Run("symbolic refs deeper than 5", func(t *testing.T) {
		r := newRepo(t)
		writeGitFile(t, r, "HEAD", "ref: refs/heads/l1\n")
		for i := 1; i <= 5; i++ {
			writeGitFile(t, r, "refs/heads/l"+strconv.Itoa(i), "ref: refs/heads/l"+strconv.Itoa(i+1)+"\n")
		}
		writeGitFile(t, r, "refs/heads/l6", "ref: refs/heads/main\n")
		got, calls := repoAnswers(t, r, tag)
		assert.Equal(t, gitAnswers(r.Dir(), tag).headErr, got.headErr)
		assert.Positive(t, calls)
	})

	t.Run("a symbolic ref loop", func(t *testing.T) {
		r := newRepo(t)
		writeGitFile(t, r, "HEAD", "ref: refs/heads/l1\n")
		writeGitFile(t, r, "refs/heads/l1", "ref: refs/heads/l2\n")
		writeGitFile(t, r, "refs/heads/l2", "ref: refs/heads/l1\n")
		got := assertLikeGit(t, r, tag, false)
		assert.True(t, got.headErr)
	})

	t.Run("malformed loose content", func(t *testing.T) {
		r := newRepo(t)
		writeGitFile(t, r, "refs/tags/"+tag, "garbage\n")
		assertLikeGit(t, r, tag, false)
	})

	t.Run("hash and tab", func(t *testing.T) {
		r := newRepo(t)
		h, err := r.HeadCommit(context.Background())
		require.NoError(t, err)
		writeGitFile(t, r, "refs/tags/"+tag, h+"\tnot-for-merge\n")
		assert.True(t, assertLikeGit(t, r, tag, false).tag)
	})

	t.Run("a directory at the tag's path", func(t *testing.T) {
		r := newRepo(t)
		gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
		assert.False(t, assertLikeGit(t, r, "period", false).tag)
	})

	t.Run("packed-refs with a malformed line", func(t *testing.T) {
		r := newRepo(t)
		gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
		gitIn(t, r.Dir(), "pack-refs", "--all")
		packed, err := os.ReadFile(filepath.Join(r.Dir(), ".git", "packed-refs"))
		require.NoError(t, err)
		writeGitFile(t, r, "packed-refs", string(packed)+"garbage\n")
		assertLikeGit(t, r, tag, false)
	})

	t.Run("packed-refs with CRLF", func(t *testing.T) {
		r := newRepo(t)
		gitIn(t, r.Dir(), "tag", "-a", tag, "-m", "x")
		gitIn(t, r.Dir(), "pack-refs", "--all")
		packed, err := os.ReadFile(filepath.Join(r.Dir(), ".git", "packed-refs"))
		require.NoError(t, err)
		writeGitFile(t, r, "packed-refs", strings.ReplaceAll(string(packed), "\n", "\r\n"))
		got := assertLikeGit(t, r, tag, false)
		assert.True(t, got.headErr, "git refuses the file")
	})
}

// a tag of another case: on a case-insensitive disk the loose file answers
// for both names, so TagExists is true where git tag --list prints nothing;
// period close then refuses before it writes (cmd tests that)
func TestRefs_TagOfAnotherCase(t *testing.T) {
	r := newRepo(t)
	gitIn(t, r.Dir(), "tag", "-a", "Period/2026-09", "-m", "x")
	_, err := os.Stat(filepath.Join(r.Dir(), ".git", "head"))
	insensitive := err == nil

	before := GitCalls()
	exists, err := r.TagExists(context.Background(), "period/2026-09")
	require.NoError(t, err)
	assert.Zero(t, GitCalls()-before)
	assert.Equal(t, insensitive, exists)
	assert.False(t, gitAnswers(r.Dir(), "period/2026-09").tag, "git lists no tag of that case")
}

func TestOperationInProgress_GitDir(t *testing.T) {
	ctx := context.Background()

	t.Run("plain", func(t *testing.T) {
		r := newRepo(t)
		before := GitCalls()
		_, ok := r.OperationInProgress(ctx)
		assert.False(t, ok)
		writeGitFile(t, r, "REVERT_HEAD", "x")
		name, ok := r.OperationInProgress(ctx)
		assert.True(t, ok)
		assert.Equal(t, "revert", name)
		assert.Zero(t, GitCalls()-before)
	})

	t.Run("worktree", func(t *testing.T) {
		r := newRepo(t)
		wt := filepath.Join(t.TempDir(), "wt")
		gitIn(t, r.Dir(), "worktree", "add", "--quiet", "--detach", wt)
		w, err := Open(wt)
		require.NoError(t, err)
		gitDir := gitIn(t, wt, "rev-parse", "--absolute-git-dir")

		before := GitCalls()
		_, ok := w.OperationInProgress(ctx)
		assert.False(t, ok)
		require.NoError(t, os.WriteFile(filepath.Join(gitDir, "REVERT_HEAD"), []byte("x"), 0o600))
		name, ok := w.OperationInProgress(ctx)
		assert.True(t, ok)
		assert.Equal(t, "revert", name)
		assert.Equal(t, int64(2), GitCalls()-before, "the git dir asked of git")

		// the main books' own git dir has no marker
		_, ok = r.OperationInProgress(ctx)
		assert.False(t, ok)
	})
}

package repo

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// Entry is one commit of the books' first-parent history
type Entry struct {
	Hash    string
	Short   string
	Time    time.Time
	Subject string
	Body    string
	Parents int
	Tags    []string
}

// Change is a path a commit added (A), modified (M) or deleted (D), against
// its first parent
type Change struct {
	Status byte
	Path   string
}

// field and record separators of the history format, which no subject holds
const (
	fieldSep  = "\x1f"
	recordSep = "\x1e"
	// commitSep starts each commit of the changes log
	commitSep = "\x1d"
)

// logPins keep both logs reading the same whatever git's config says: no gpg
// text (log.showSignature) and tags decorated as "tag: <name>", the only
// decoration (log.decorate, log.excludeDecoration)
var logPins = []string{"--no-show-signature", "--decorate=short", "--decorate-refs=refs/tags/"}

// History returns the books' first-parent history from HEAD, newest first
func (r *Repo) History(ctx context.Context) ([]Entry, error) {
	format := strings.Join([]string{"%H", "%h", "%ct", "%P", "%D", "%s", "%b"}, "%x1f") + "%x1e"
	args := append(append([]string{"log", "--first-parent"}, logPins...), "--format="+format)
	out, err := r.git.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, record := range strings.Split(out, recordSep) {
		record = strings.TrimLeft(record, "\n")
		if record == "" {
			continue
		}
		f := strings.SplitN(record, fieldSep, 7)
		if len(f) != 7 {
			continue
		}
		secs, _ := strconv.ParseInt(f[2], 10, 64)
		e := Entry{Hash: f[0], Short: f[1], Time: time.Unix(secs, 0), Subject: f[5], Body: strings.TrimSpace(f[6]),
			Parents: len(strings.Fields(f[3]))}
		for _, ref := range strings.Split(f[4], ", ") {
			if name, ok := strings.CutPrefix(ref, "tag: "); ok {
				e.Tags = append(e.Tags, name)
			}
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// HistoryChanges returns the changes of entries, the newest commits of the
// books' first-parent history as History gave them, in one git call: for
// each, the paths it added, modified or deleted against its first parent
// (against nothing for the first commit), renames as a delete and an add.
// The log starts at the first entry, so it reads the commits History read;
// a list that is not such a run of commits is an error.
func (r *Repo) HistoryChanges(ctx context.Context, entries []Entry) ([][]Change, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	args := append([]string{"log", "-n", strconv.Itoa(len(entries)), "--first-parent", "-m", "--root",
		"--name-status", "--no-renames"}, logPins...)
	args = append(args, "-z", "--format=%x1d%H%x1e", entries[0].Hash)
	// a merge's changes against its first parent, whatever log.diffMerges says
	out, err := r.git.runRaw(ctx, nil, []string{"log.diffMerges=first-parent"}, args...)
	if err != nil {
		return nil, err
	}
	var changes [][]Change
	tokens := strings.Split(string(out), "\x00")
	for i := 0; i < len(tokens); i++ {
		token := strings.TrimPrefix(tokens[i], "\n")
		switch {
		case token == "" && i == len(tokens)-1:
		case strings.HasPrefix(token, commitSep) && strings.HasSuffix(token, recordSep):
			n := len(changes)
			if hash := token[1 : len(token)-1]; n >= len(entries) || hash != entries[n].Hash {
				return nil, i18n.Errorf("the books' history changed while aga read it; run the command again")
			}
			changes = append(changes, nil)
		case len(token) == 1 && len(changes) > 0 && i+1 < len(tokens):
			last := len(changes) - 1
			changes[last] = append(changes[last], Change{Status: token[0], Path: tokens[i+1]})
			i++
		default:
			return nil, i18n.Errorf("git log: unexpected output %q", token)
		}
	}
	if len(changes) != len(entries) {
		return nil, i18n.Errorf("the books' history changed while aga read it; run the command again")
	}
	return changes, nil
}

// ExistsAt reports whether commit has a file at rel
func (r *Repo) ExistsAt(ctx context.Context, commit, rel string) bool {
	_, err := r.git.run(ctx, "cat-file", "-e", commit+":"+rel)
	return err == nil
}

// ReadAt returns the file at rel as commit has it
func (r *Repo) ReadAt(ctx context.Context, commit, rel string) ([]byte, error) {
	return r.git.runRaw(ctx, nil, nil, "show", commit+":"+rel)
}

// FilesAt lists the files under dir (relative to the books directory) as
// commit has them
func (r *Repo) FilesAt(ctx context.Context, commit, dir string) ([]string, error) {
	out, err := r.git.runRaw(ctx, nil, nil, "ls-tree", "-r", "-z", "--name-only", commit, "--", dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// Restore puts the paths matching pathspecs back as they are in source, in
// the index and the working tree; a tracked path source does not have is
// removed. Each pathspec must match something in source or the index.
func (r *Repo) Restore(ctx context.Context, source string, pathspecs ...string) error {
	args := append([]string{"restore", "--source=" + source, "--staged", "--worktree", "--"}, pathspecs...)
	_, err := r.git.run(ctx, args...)
	return err
}

// Changed stages every change and reports whether the books then differ from
// HEAD; a file staged one way and written back another can leave a status
// with nothing to commit
func (r *Repo) Changed(ctx context.Context) (bool, error) {
	if _, err := r.git.run(ctx, "add", "--all"); err != nil {
		return false, err
	}
	out, err := r.git.run(ctx, "diff", "--cached", "--name-only", "HEAD")
	if err != nil {
		return false, err
	}
	return out != "", nil
}

// Rollback undoes everything uncommitted after a change failed before its
// commit: tracked files go back as they are at HEAD and every untracked file
// is removed (files git ignores stay). Only for books that were clean when
// the change began.
func (r *Repo) Rollback(ctx context.Context) error {
	if err := r.Restore(ctx, "HEAD", "."); err != nil {
		return err
	}
	out, err := r.git.run(ctx, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	for _, rel := range strings.Split(out, "\x00") {
		if rel == "" {
			continue
		}
		if err := os.Remove(r.path(rel)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// operations are git's markers of an unfinished operation in the git dir
var operations = []struct{ marker, name string }{
	{"REVERT_HEAD", "revert"},
	{"MERGE_HEAD", "merge"},
	{"CHERRY_PICK_HEAD", "cherry-pick"},
	{"rebase-merge", "rebase"},
	{"rebase-apply", "rebase"},
}

// OperationInProgress names a git operation left unfinished in the books
// (revert, merge, cherry-pick or rebase)
func (r *Repo) OperationInProgress(ctx context.Context) (string, bool) {
	dir, plain := r.plainGitDir()
	if !plain {
		var err error
		if dir, err = r.git.run(ctx, "rev-parse", "--git-dir"); err != nil {
			return "", false
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(r.dir, dir)
		}
	}
	for _, op := range operations {
		if _, err := os.Stat(filepath.Join(dir, op.marker)); err == nil {
			return op.name, true
		}
	}
	return "", false
}

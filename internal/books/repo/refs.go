package repo

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// refState is what reading a ref from .git found
type refState int

const (
	// refUnknown means aga cannot answer exactly as git would; the caller
	// runs git
	refUnknown refState = iota
	// refFound means the ref resolves to a commit hash
	refFound
	// refAbsent means git has no such ref
	refAbsent
)

// maxSymrefDepth is how many "ref: …" links a ref read follows before it
// leaves the answer to git
const maxSymrefDepth = 5

// gitDirEnv are the variables that make git read another git dir, work
// tree, ref store or namespace than the books' own .git
var gitDirEnv = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_REFERENCE_BACKEND"}

// plainGitDir returns the books' .git when git certainly reads the refs from
// the files there: a directory git takes as a git dir (a valid HEAD file,
// objects and refs), not shared with another (commondir), not a reftable
// store, with no extensions in its config and no variable pointing git
// elsewhere. Anything else is not plain and its refs are read by git.
func (r *Repo) plainGitDir() (string, bool) {
	for _, name := range gitDirEnv {
		if os.Getenv(name) != "" {
			return "", false
		}
	}
	dir := filepath.Join(r.dir, ".git")
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", false
	}
	for _, sub := range []string{"objects", "refs"} {
		if fi, err := os.Stat(filepath.Join(dir, sub)); err != nil || !fi.IsDir() {
			return "", false
		}
	}
	for _, name := range []string{"commondir", "reftable"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, fs.ErrNotExist) {
			return "", false
		}
	}
	// git walks up from a .git whose HEAD it does not take as one, so a HEAD
	// that is not a regular file holding a branch or a hash is not plain
	if fi, err := os.Lstat(filepath.Join(dir, "HEAD")); err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	head, err := os.ReadFile(filepath.Join(dir, "HEAD"))
	if err != nil {
		return "", false
	}
	if content := trimRef(head); !isHash(content) && !strings.HasPrefix(content, "ref: refs/") {
		return "", false
	}
	// an [extensions] section can move the refs (refStorage) or change the
	// hash (objectFormat); git reads extensions from this file alone
	config, err := os.ReadFile(filepath.Join(dir, "config"))
	if err != nil || bytes.Contains(bytes.ToLower(config), []byte("extensions")) {
		return "", false
	}
	return dir, true
}

// resolveRef reads a ref (HEAD or a name under refs/) from the books' .git
// as git's files backend does: the loose file first, then packed-refs,
// following "ref: …" links. It answers only when it is sure to agree with
// git and returns refUnknown otherwise.
func (r *Repo) resolveRef(name string) (string, refState) {
	dir, ok := r.plainGitDir()
	if !ok {
		return "", refUnknown
	}
	for range maxSymrefDepth {
		if !plainRefName(name) {
			return "", refUnknown
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		switch {
		case err == nil:
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
			// a file where a directory of the name should be leaves no room
			// for the ref, as no file does
			return packedRef(dir, name)
		default:
			return "", refUnknown
		}
		content := trimRef(data)
		if isHash(content) {
			return content, refFound
		}
		target, ok := strings.CutPrefix(content, "ref: ")
		if !ok {
			return "", refUnknown
		}
		name = target
	}
	return "", refUnknown
}

// packedRef looks name up in .git/packed-refs; a file git would read
// differently or refuse (a CR, a line of another form, names out of order)
// is left to git
func packedRef(dir, name string) (string, refState) {
	data, err := os.ReadFile(filepath.Join(dir, "packed-refs"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", refAbsent
	}
	if err != nil || bytes.IndexByte(data, '\r') >= 0 {
		return "", refUnknown
	}
	text := string(data)
	if text == "" {
		return "", refAbsent
	}
	body, ok := strings.CutSuffix(text, "\n")
	if !ok {
		return "", refUnknown
	}
	hash, prev, afterRef := "", "", false
	for i, line := range strings.Split(body, "\n") {
		switch {
		case i == 0 && strings.HasPrefix(line, "# pack-refs with:"):
		case strings.HasPrefix(line, "^") && afterRef && isHash(line[1:]):
			afterRef = false
		default:
			h, ref, ok := strings.Cut(line, " ")
			if !ok || !isHash(h) || !plainRefName(ref) || ref <= prev {
				return "", refUnknown
			}
			if ref == name {
				hash = h
			}
			prev, afterRef = ref, true
		}
	}
	if hash == "" {
		return "", refAbsent
	}
	return hash, refFound
}

// plainRefName reports whether name is HEAD or a name under refs/ that git
// accepts, with nothing a path could read another way
func plainRefName(name string) bool {
	if name == "HEAD" {
		return true
	}
	if !strings.HasPrefix(name, "refs/") || strings.Contains(name, "..") || strings.Contains(name, "@{") {
		return false
	}
	for _, c := range name {
		if c < 0x20 || c == 0x7f || strings.ContainsRune(" ~^:?*[\\", c) {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// trimRef is a ref file's content without its trailing whitespace
func trimRef(data []byte) string {
	return strings.TrimRight(string(data), " \t\r\n")
}

// isHash reports whether s is a SHA-1 commit hash as git writes it: 40
// lowercase hex digits
func isHash(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

package repo

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// directories of a books repo
const (
	inputsDir  = "inputs"
	derivedDir = "derived"
	periodsDir = "periods"
)

// ErrNotBooks means a directory is not an initialized books repo
var ErrNotBooks = i18n.NewError("not a books directory")

// ErrSnapshotExists means a closed-period snapshot would be overwritten
var ErrSnapshotExists = i18n.NewError("snapshot already exists")

// DirtyError lists uncommitted changes that block a command
type DirtyError struct {
	// Dir is the books directory the paths are relative to
	Dir   string
	Paths []string
	// Untracked are the paths of Paths that git does not track yet
	Untracked []string
}

func (e *DirtyError) Error() string {
	return i18n.Sprintf("books directory has uncommitted changes: %s", strings.Join(e.Paths, ", "))
}

// Repo is an open books directory
type Repo struct {
	dir string
	git git
}

// Init creates a books directory at dir with the given settings document and
// records it in a first commit. dir must not exist or be empty.
func Init(ctx context.Context, dir string, settings []byte) (*Repo, error) {
	return InitWith(ctx, dir, map[string][]byte{inputsDir + "/settings.json": settings}, nil)
}

// InitWith creates a books directory at dir whose first commit holds files
// (paths relative to the books directory) and, when derive is not nil, the
// derived files it returns from the books as written, so the first commit is
// what a replay would leave. dir must not exist or be empty.
func InitWith(ctx context.Context, dir string, files map[string][]byte, derive func(*Repo) (map[string][]byte, error)) (*Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if entries, err := os.ReadDir(abs); err == nil && len(entries) > 0 {
		return nil, i18n.Errorf("%s is not empty", abs)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}

	r := &Repo{dir: abs, git: git{dir: abs}}
	if _, err := r.git.run(ctx, "init", "--quiet", "--initial-branch=main"); err != nil {
		return nil, err
	}
	if err := r.WriteFile(".gitattributes", []byte("* text eol=lf\n"+DocumentsAttribute+"\n")); err != nil {
		return nil, err
	}
	if err := r.WriteFile(".gitignore", []byte(CredentialsIgnore+"\n"+FinderIgnore+"\n")); err != nil {
		return nil, err
	}
	for rel, data := range files {
		if err := r.WriteFile(rel, data); err != nil {
			return nil, err
		}
	}
	if derive != nil {
		derived, err := derive(r)
		if err != nil {
			return nil, err
		}
		if err := r.WriteDerived(derived); err != nil {
			return nil, err
		}
	}
	if _, err := r.Commit(ctx, "books: init"); err != nil {
		return nil, err
	}
	return r, nil
}

// Open opens an existing books directory
func Open(dir string) (*Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for _, required := range []string{".git", inputsDir} {
		if _, err := os.Stat(filepath.Join(abs, required)); err != nil {
			return nil, i18n.Errorf("%s: %w", abs, ErrNotBooks)
		}
	}
	return &Repo{dir: abs, git: git{dir: abs}}, nil
}

// Dir returns the absolute path of the books directory
func (r *Repo) Dir() string { return r.dir }

// Inside reports whether path, as given on the command line, lies inside the
// books directory, and as which slash path there ("." for the directory
// itself). Symlinks are resolved on both sides, through the nearest directory
// of path that exists, so /tmp and /private/tmp on macOS name one place and a
// file not written yet is placed where it would land
func (r *Repo) Inside(path string) (rel string, inside bool, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false, err
	}
	dir, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		return "", false, err
	}
	for parent, rest := filepath.Dir(abs), filepath.Base(abs); ; parent, rest = filepath.Dir(parent), filepath.Join(filepath.Base(parent), rest) {
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			abs = filepath.Join(resolved, rest)
			break
		}
		if filepath.Dir(parent) == parent {
			break
		}
	}
	rel, err = filepath.Rel(dir, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false, nil
	}
	return filepath.ToSlash(rel), true, nil
}

// FS returns the working tree as a file system
func (r *Repo) FS() fs.FS { return os.DirFS(r.dir) }

// CredentialsDir holds the secrets of AGA_INSECURE_STORAGE in the books; git
// ignores it
const CredentialsDir = ".credentials"

// lines of .gitignore: the secrets of AGA_INSECURE_STORAGE never reach a
// commit or a remote, and neither does the .DS_Store macOS Finder writes into
// a folder it shows
const (
	CredentialsIgnore = "/" + CredentialsDir + "/"
	FinderIgnore      = ".DS_Store"
)

// StatusEntry is a path with uncommitted changes and its state as git status
// --porcelain prints it: "??" untracked, " M" modified, "R " renamed, ...
type StatusEntry struct {
	Path  string
	State string
}

// Untracked reports whether git does not track the path yet
func (e StatusEntry) Untracked() bool { return e.State == "??" }

// StatusEntries returns every path with uncommitted changes, untracked files
// included, sorted by path; files git ignores are not among them
func (r *Repo) StatusEntries(ctx context.Context) ([]StatusEntry, error) {
	out, err := r.git.run(ctx, "status", "--porcelain=v1", "--untracked-files=all", "-z")
	if err != nil {
		return nil, err
	}
	var entries []StatusEntry
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) <= 3 {
			continue
		}
		e := StatusEntry{Path: f[3:], State: f[:2]}
		entries = append(entries, e)
		if strings.ContainsAny(e.State, "RC") {
			i++ // a rename or copy: the original path follows as a field of its own
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

// Status returns every path with uncommitted changes, untracked files included
func (r *Repo) Status(ctx context.Context) ([]string, error) {
	entries, err := r.StatusEntries(ctx)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	return paths, nil
}

// RequireClean fails with a DirtyError when anything is uncommitted
func (r *Repo) RequireClean(ctx context.Context) error {
	_, err := r.RequireCleanExcept(ctx, nil)
	return err
}

// RequireCleanExcept fails with a DirtyError listing the uncommitted paths
// allowed does not accept, and returns those it accepts; a nil allowed
// accepts none
func (r *Repo) RequireCleanExcept(ctx context.Context, allowed func(path string) bool) ([]string, error) {
	entries, err := r.StatusEntries(ctx)
	if err != nil {
		return nil, err
	}
	var accepted, rest, untracked []string
	for _, e := range entries {
		switch {
		case allowed != nil && allowed(e.Path):
			accepted = append(accepted, e.Path)
		case e.Untracked():
			rest = append(rest, e.Path)
			untracked = append(untracked, e.Path)
		default:
			rest = append(rest, e.Path)
		}
	}
	if len(rest) > 0 {
		return nil, &DirtyError{Dir: r.dir, Paths: rest, Untracked: untracked}
	}
	return accepted, nil
}

// IsInput reports whether path, relative to the books directory, is under
// inputs/
func IsInput(path string) bool { return strings.HasPrefix(path, inputsDir+"/") }

// ReadFile reads a file relative to the books directory
func (r *Repo) ReadFile(rel string) ([]byte, error) {
	return os.ReadFile(r.path(rel))
}

// Exists reports whether a file exists relative to the books directory
func (r *Repo) Exists(rel string) bool {
	_, err := os.Stat(r.path(rel))
	return err == nil
}

// WriteFile writes a file relative to the books directory atomically
func (r *Repo) WriteFile(rel string, data []byte) error {
	full := r.path(rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), full)
}

// RemoveFile removes a file relative to the books directory
func (r *Repo) RemoveFile(rel string) error {
	return os.Remove(r.path(rel))
}

// WriteDerived makes derived/ contain exactly files (paths relative to the
// books directory, each under derived/)
func (r *Repo) WriteDerived(files map[string][]byte) error {
	for rel := range files {
		if !strings.HasPrefix(rel, derivedDir+"/") {
			return i18n.Errorf("%s is not under %s/", rel, derivedDir)
		}
	}

	root := r.path(derivedDir)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.SkipAll
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(r.dir, p)
		if err != nil {
			return err
		}
		if _, keep := files[filepath.ToSlash(rel)]; !keep {
			return os.Remove(p)
		}
		return nil
	})
	if err != nil {
		return err
	}

	for rel, data := range files {
		if err := r.WriteFile(rel, data); err != nil {
			return err
		}
	}
	return nil
}

// WriteSnapshot writes a closed-period snapshot, refusing to overwrite one
func (r *Repo) WriteSnapshot(name string, data []byte) error {
	rel := periodsDir + "/" + name
	if r.Exists(rel) {
		return i18n.Errorf("%s: %w", rel, ErrSnapshotExists)
	}
	return r.WriteFile(rel, data)
}

// JPKAttribute keeps the JPK files aga writes byte for byte
const JPKAttribute = "jpk/** -text"

// ZUSAttribute keeps the ZUS files aga writes byte for byte
const ZUSAttribute = "zus/** -text"

// FilingAttribute is the attribute that keeps a declaration file aga writes
// byte for byte: rel's top directory, jpk/ or zus/
func FilingAttribute(rel string) string {
	top, _, _ := strings.Cut(rel, "/")
	return top + "/** -text"
}

// WriteOnce writes rel unless it already exists: files that record what was
// filed are never replaced
func (r *Repo) WriteOnce(rel string, data []byte) error {
	if r.Exists(rel) {
		return i18n.Errorf("%s already exists; aga does not overwrite it", rel)
	}
	return r.WriteFile(rel, data)
}

// JPKRecords lists the JSON records under jpk/<year>/, as paths relative to
// the books, sorted
func (r *Repo) JPKRecords() ([]string, error) { return r.Records("jpk") }

// Records lists the JSON records under dir/<year>/ (jpk/, zus/), as paths
// relative to the books, sorted
func (r *Repo) Records(dir string) ([]string, error) {
	years, err := os.ReadDir(r.path(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, y := range years {
		if !y.IsDir() {
			continue
		}
		entries, err := os.ReadDir(r.path(dir + "/" + y.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				out = append(out, dir+"/"+y.Name()+"/"+e.Name())
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// Snapshots lists snapshot file names in periods/, sorted
func (r *Repo) Snapshots() ([]string, error) {
	entries, err := os.ReadDir(r.path(periodsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// Commit stages every change and commits it, returning the commit hash
func (r *Repo) Commit(ctx context.Context, message string) (string, error) {
	if _, err := r.git.run(ctx, "add", "--all"); err != nil {
		return "", err
	}
	if err := r.git.commit(ctx, message); err != nil {
		return "", err
	}
	return r.HeadCommit(ctx)
}

// HeadCommit returns the current commit hash; books with no commit yet get
// git's own error
func (r *Repo) HeadCommit(ctx context.Context) (string, error) {
	if hash, state := r.resolveRef("HEAD"); state == refFound {
		return hash, nil
	}
	return r.git.run(ctx, "rev-parse", "HEAD")
}

// Tag creates an annotated tag at HEAD
func (r *Repo) Tag(ctx context.Context, name, message string) error {
	return r.git.tag(ctx, name, message)
}

// TagExists reports whether a tag exists
func (r *Repo) TagExists(ctx context.Context, name string) (bool, error) {
	switch _, state := r.resolveRef("refs/tags/" + name); state {
	case refFound:
		return true, nil
	case refAbsent:
		return false, nil
	}
	out, err := r.git.run(ctx, "tag", "--list", name)
	if err != nil {
		return false, err
	}
	return out == name, nil
}

// InputsAt returns the inputs/ tree as of commit, as a file system
func (r *Repo) InputsAt(ctx context.Context, commit string) (fs.FS, error) {
	out, err := r.git.runRaw(ctx, nil, nil, "archive", "--format=tar", commit, inputsDir)
	if err != nil {
		return nil, err
	}
	files := fstest.MapFS{}
	tr := tar.NewReader(bytes.NewReader(out))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, i18n.Errorf("read inputs at %s: %w", commit, err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		files[hdr.Name] = &fstest.MapFile{Data: data}
	}
	return files, nil
}

func (r *Repo) path(rel string) string {
	return filepath.Join(r.dir, filepath.FromSlash(rel))
}

// ReadTree reads every file under dir (relative to the books directory) into a
// map keyed by slash-separated relative paths
func (r *Repo) ReadTree(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	root := r.path(dir)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.SkipAll
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(r.dir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	return files, err
}

// DocumentsAttribute keeps the KSeF documents byte for byte: their hashes are
// checked, so git must not change their line endings
const DocumentsAttribute = "documents/** -text"

// EnsureAttribute adds line to .gitattributes when it is missing, for books
// created before the line existed
func (r *Repo) EnsureAttribute(line string) error {
	return r.ensureLine(".gitattributes", line)
}

// EnsureIgnore adds line to .gitignore when it is missing, for books created
// before the line existed; the other lines stay as they are
func (r *Repo) EnsureIgnore(line string) error {
	return r.ensureLine(".gitignore", line)
}

// Ignores reports whether .gitignore has line
func (r *Repo) Ignores(line string) (bool, error) {
	data, err := os.ReadFile(r.path(".gitignore"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return hasLine(data, line), nil
}

// hasLine reports whether a line of data is line, spaces around it aside
func hasLine(data []byte, line string) bool {
	for _, l := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}

// ensureLine appends line to the file name when no line of it is line,
// creating the file when there is none
func (r *Repo) ensureLine(name, line string) error {
	data, err := os.ReadFile(r.path(name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if hasLine(data, line) {
		return nil
	}
	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		data = append(data, '\n')
	}
	return r.WriteFile(name, append(data, []byte(line+"\n")...))
}

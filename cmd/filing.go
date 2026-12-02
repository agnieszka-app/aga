package cmd

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/xsd"
)

// filedRecord is a record that a close or an amend confirms as filed, written
// into the snapshot's commit
type filedRecord struct {
	file    string // the declaration file
	path    string // its record
	version int
	record  any
}

// filingKind is one kind of declaration file aga writes for a month, as
// period close and amend see it
type filingKind struct {
	// confirm checks the month's current file against the figures frozen and
	// returns its record as filed by by, nil when there is no file to
	// confirm, without writing anything
	confirm func(r *repo.Repo, state *booksState, m books.Month, frozen books.PeriodExport, by string) (*filedRecord, error)
	// changed reports whether an amendment from before to after changes the
	// month's file of this kind
	changed func(state *booksState, m books.Month, before, after books.PeriodExport) bool
}

// filingKinds are the kinds close and amend confirm, in this order
var filingKinds = []filingKind{jpkV7MFiling, vatUEFiling, vat9MFiling, zusDRAFiling}

// confirmFilings checks the month's file of every kind against the figures
// frozen, and only then writes the records confirmed, so that a refusal by
// any kind leaves the working tree as it was. For an amend, before is the
// snapshot it replaces and only the kinds it changes are checked. An I/O
// failure while writing can still leave records written; the next command's
// clean-tree check reports them.
func confirmFilings(r *repo.Repo, state *booksState, m books.Month, before *books.PeriodExport, frozen books.PeriodExport, by string) ([]filedRecord, error) {
	var out []filedRecord
	for _, k := range filingKinds {
		if before != nil && !k.changed(state, m, *before, frozen) {
			continue
		}
		f, err := k.confirm(r, state, m, frozen, by)
		if err != nil {
			return nil, err
		}
		if f != nil {
			out = append(out, *f)
		}
	}
	for _, f := range out {
		if err := writeDocument(r, f.path, f.record, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// printFiledConfirmed says which files a close or an amend recorded as filed
func printFiledConfirmed(s ioStreams, filed []filedRecord) {
	for _, f := range filed {
		i18n.Fprintf(s.out, "%s (v%d) recorded as filed\n", f.file, f.version)
	}
}

// writeFiling commits a file aga wrote and its record, in one commit; the
// paths in replaced, a candidate's files under another name, go in it too
func writeFiling(ctx context.Context, r *repo.Repo, s ioStreams, subject, file string, data []byte, record string, rec any, replaced ...string) error {
	return recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		write: func() error {
			if err := r.EnsureAttribute(repo.FilingAttribute(file)); err != nil {
				return err
			}
			for _, p := range replaced {
				if err := r.RemoveFile(p); err != nil {
					return err
				}
			}
			if err := r.WriteFile(file, data); err != nil {
				return err
			}
			return writeDocument(r, record, rec, nil)
		},
	})
}

// checkFiledBytes refuses a file that differs from what aga wrote, before
// aga records it as filed
func checkFiledBytes(r *repo.Repo, file, sha string) error {
	data, err := r.ReadFile(file)
	if err != nil {
		return err
	}
	if ksef.SHA256Hex(data) != sha {
		return i18n.Errorf("%s changed since aga wrote it; aga records as filed only the file it wrote", file)
	}
	return nil
}

// checkCandidate takes the candidate a rerun names as the file to upload: its
// bytes as aga wrote them, validated against schema when asked, and copied to
// output when given
func checkCandidate(ctx context.Context, r *repo.Repo, file, sha string, schema xsd.Schema, validate bool, output string) error {
	data, err := r.ReadFile(file)
	if err != nil {
		return err
	}
	if ksef.SHA256Hex(data) != sha {
		return i18n.Errorf("%s changed since aga wrote it; restore the file aga wrote, which the books' git history keeps", file)
	}
	if validate {
		if err := xsd.Validate(ctx, data, schema); err != nil {
			return err
		}
	}
	if output != "" {
		return writeNewFile(output, data)
	}
	return nil
}

// markFiled records a candidate as filed now (--filed): the file aga wrote,
// unchanged. header points into rec, a pointer to the record, which is
// written with it marked.
func markFiled(ctx context.Context, r *repo.Repo, s ioStreams, command, file, record string, header *books.FilingHeader, rec any) error {
	if err := checkFiledBytes(r, file, header.SHA256); err != nil {
		return err
	}
	header.MarkFiled(books.FiledByMark, booksToday())
	err := recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("%s %s v%d filed", command, header.Period, header.Version),
		write:   func() error { return writeDocument(r, record, rec, nil) },
	})
	if err != nil {
		return err
	}
	fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ %s (v%d) recorded as filed\n", file, header.Version)))
	return nil
}

// loadFilings reads one kind's records in dir (jpk/, zus/), each month's
// oldest version first. parse gives the month, version and form a record path stands for
// (ok false for another kind's), decode reads a record, and check refuses one
// that contradicts its path; a month has one record per version.
func loadFilings[R books.FilingRecord](r *repo.Repo, dir string, parse func(rel string) (books.Month, int, string, bool),
	decode func([]byte) (R, error), check func(rel string, m books.Month, version int, form string, rec R) error) (map[books.Month][]R, error) {
	paths, err := r.Records(dir)
	if err != nil {
		return nil, err
	}
	out := map[books.Month][]R{}
	for _, rel := range paths {
		m, version, form, ok := parse(rel)
		if !ok {
			continue
		}
		data, err := r.ReadFile(rel)
		if err != nil {
			return nil, err
		}
		rec, err := decode(data)
		if err != nil {
			return nil, i18n.Errorf("%s: %w", rel, err)
		}
		if err := check(rel, m, version, form, rec); err != nil {
			return nil, err
		}
		for _, other := range out[m] {
			if other.Header().Version == version {
				return nil, i18n.Errorf("%s: %s has two files of version %d", rel, m, version)
			}
		}
		out[m] = append(out[m], rec)
	}
	for m := range out {
		slices.SortFunc(out[m], func(a, b R) int { return a.Header().Version - b.Header().Version })
	}
	return out, nil
}

// filingFile is a file aga wrote and the hash its record names
type filingFile struct {
	name, path, sha string
}

// verifyFilingFiles checks that every file still has the bytes its record
// names: a file edited by hand is no longer what was filed
func verifyFilingFiles(r *repo.Repo, files []filingFile) []string {
	var issues []string
	for _, f := range files {
		data, err := r.ReadFile(f.path)
		if err != nil {
			issues = append(issues, i18n.Sprintf("%s file %s: %v", f.name, f.path, err))
			continue
		}
		if ksef.SHA256Hex(data) != f.sha {
			issues = append(issues, i18n.Sprintf("%s file %s: changed since aga wrote it", f.name, f.path))
		}
	}
	return issues
}

// filingFiles lists a kind's files, month by month, oldest version first;
// describe names a record's form and file
func filingFiles[R books.FilingRecord](records map[books.Month][]R, describe func(R) (name, path string)) []filingFile {
	var out []filingFile
	for _, m := range slices.SortedFunc(maps.Keys(records), func(a, b books.Month) int { return a.Compare(b) }) {
		for _, rec := range records[m] {
			name, path := describe(rec)
			out = append(out, filingFile{name: name, path: path, sha: rec.Header().SHA256})
		}
	}
	return out
}

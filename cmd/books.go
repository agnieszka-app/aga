package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/jpkewp"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/spf13/cobra"
)

// booksDirFlag names the books directory for every command, above
// AGA_BOOKS_DIR and the current directory
var booksDirFlag string

// booksDirEnv names the books directory for every command, below --books-dir
// and above the current directory
const booksDirEnv = "AGA_BOOKS_DIR"

// booksCmd represents the books command group
var booksCmd = &cobra.Command{
	Use:   "books",
	Short: "Keep ryczałt books of service invoices (git-backed)",
	Long: `Keep books for a ryczałt taxpayer invoicing business clients abroad, in the EU
and outside it, in any currency NBP publishes, and in Poland in PLN: the revenue register (ewidencja przychodów), the monthly PPE advance,
expected ZUS DRA, and the JPK_V7M and VAT-UE figures.

Books live in their own directory, a git repository managed by aga. Every
input (invoices from your parser, payments, ZUS payments, exchange rates) is a
versioned JSON file under inputs/; everything else is derived from them and
committed together. Closed months are frozen snapshots under periods/.

See docs/BOOKS.md for the workflow and the tax rules aga assumes.`,
	Example: `  aga books init --books-dir books --nip 5555555555 --zus-type full
  parse-invoice FV_2026_09_001.pdf | aga books import - --yes --ksef-number <number>
  aga books fx-fetch
  aga books period show 2026-09`,
}

func init() {
	rootCmd.AddCommand(groupCommand(booksCmd))
	rootCmd.PersistentFlags().StringVar(&booksDirFlag, "books-dir", "", "Books directory (default: AGA_BOOKS_DIR, else the current directory)")
}

// booksToday is the current date for import and decision records; tests
// replace it
var booksToday = func() books.Date {
	t := types.Today()
	return books.NewDate(t.Year(), t.Month(), t.Day())
}

// resolveBooksDir picks the books directory: --books-dir, else
// AGA_BOOKS_DIR, else the current directory; source says which. aga uses the
// directory as given and no home directory: a ~ the shell left unexpanded
// (Windows PowerShell passes --books-dir ~\books as typed, any shell a quoted
// '~/books') is refused, or books init would create a directory named ~
func resolveBooksDir() (dir, source string, err error) {
	switch {
	case booksDirFlag != "":
		dir, source = booksDirFlag, "--books-dir"
	case os.Getenv(booksDirEnv) != "":
		dir, source = os.Getenv(booksDirEnv), booksDirEnv
	default:
		return ".", i18n.T("current directory"), nil
	}
	if strings.HasPrefix(dir, "~") {
		return "", "", i18n.Errorf("%s (%s): aga does not expand ~: give the directory's full path, or a path relative to the current directory", dir, source)
	}
	return dir, source, nil
}

// openBooks opens the books directory from --books-dir, AGA_BOOKS_DIR or
// the current directory
func openBooks() (*repo.Repo, error) {
	dir, source, err := resolveBooksDir()
	if err != nil {
		return nil, err
	}
	r, err := repo.Open(dir)
	if errors.Is(err, repo.ErrNotBooks) {
		return nil, notBooksError(dir, source)
	}
	return r, err
}

// notBooksError says that dir, found through source, holds no books and how
// to point aga at them
func notBooksError(dir, source string) error {
	return i18n.Wrap(repo.ErrNotBooks, "%s (%s) is not a books directory: cd into your books, or use --books-dir or AGA_BOOKS_DIR", absPath(dir), source)
}

// absPath is dir made absolute, or dir itself when that fails
func absPath(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// booksState is a replay of a books directory
type booksState struct {
	ledger    *books.Ledger
	inputs    books.Inputs
	snapshots []books.PeriodExport // every version
	latest    []books.PeriodExport // latest version per month
}

// loadBooks reads inputs and snapshots from the working tree and replays them
func loadBooks(r *repo.Repo) (*booksState, error) {
	names, err := r.Snapshots()
	if err != nil {
		return nil, err
	}
	var snapshots []books.PeriodExport
	for _, name := range names {
		m, version, err := books.ParseSnapshotName(name)
		if err != nil {
			return nil, err
		}
		data, err := r.ReadFile(path.Join(books.PeriodsDir, name))
		if err != nil {
			return nil, err
		}
		snap, err := books.DecodeSnapshot(data)
		if err != nil {
			return nil, i18n.Errorf("%s: %w", name, err)
		}
		if snap.Period != m || max(snap.Version, 1) != version {
			return nil, i18n.Errorf("%s: contents are for %s version %d", name, snap.Period, snap.Version)
		}
		snapshots = append(snapshots, snap)
	}

	in, probs, err := books.LoadInputs(r.FS())
	if err != nil {
		return nil, err
	}
	latest := books.LatestSnapshots(snapshots)
	ledger := books.Replay(in, probs, books.ClosedFrom(latest))
	if ledger.JPKFiled, err = loadJPKFiled(r); err != nil {
		return nil, err
	}
	if ledger.JPKV7M, err = loadJPKV7M(r); err != nil {
		return nil, err
	}
	if ledger.VATUE, err = loadVATUE(r); err != nil {
		return nil, err
	}
	if ledger.VAT9MRecords, err = loadVAT9M(r); err != nil {
		return nil, err
	}
	if ledger.ZUSDRA, err = loadZUSDRA(r); err != nil {
		return nil, err
	}
	return &booksState{
		ledger:    ledger,
		inputs:    in,
		snapshots: snapshots,
		latest:    latest,
	}, nil
}

// loadJPKFiled reads the records of the JPK_EWP files written in jpk/ and the
// rows of each year's latest file
func loadJPKFiled(r *repo.Repo) (map[int]books.JPKFiled, error) {
	paths, err := r.JPKRecords()
	if err != nil {
		return nil, err
	}
	filed := map[int]books.JPKFiled{}
	for _, rel := range paths {
		year, version, ok := books.ParseJPKEWPRecordPath(rel)
		if !ok {
			continue
		}
		data, err := r.ReadFile(rel)
		if err != nil {
			return nil, err
		}
		rec, err := books.Decode[books.JPKEWPRecord](data)
		if err != nil {
			return nil, i18n.Errorf("%s: %w", rel, err)
		}
		if rec.Year != year || rec.Version != version {
			return nil, i18n.Errorf("%s: contents are for %d version %d", rel, rec.Year, rec.Version)
		}
		if prev, ok := filed[year]; ok && prev.Record.Version > version {
			continue
		}
		file, _ := books.JPKEWPPaths(year, version)
		xml, err := r.ReadFile(file)
		if err != nil {
			return nil, err
		}
		rows, err := jpkewp.ParseRows(xml)
		if err != nil {
			return nil, i18n.Errorf("%s: %w", file, err)
		}
		filed[year] = books.JPKFiled{Record: rec, Rows: rows}
	}
	return filed, nil
}

// loadJPKV7M reads the records of the JPK_V7M and JPK_V7K files written in
// jpk/, each month's oldest version first: a record's structure must be the
// one its name says, and a month's files are all of one structure
func loadJPKV7M(r *repo.Repo) (map[books.Month][]books.JPKV7MRecord, error) {
	check := func(rel string, m books.Month, version int, structure string, rec books.JPKV7MRecord) error {
		if rec.Period != m || rec.Version != version || rec.FileStructure() != structure {
			return i18n.Errorf("%s: contents are for the %s of %s, version %d", rel, rec.FileStructure(), rec.Period, rec.Version)
		}
		return nil
	}
	recs, err := loadFilings(r, books.JPKDir, books.ParseJPKRecordPath, books.Decode[books.JPKV7MRecord], check)
	if err != nil {
		return nil, err
	}
	for m, list := range recs {
		for _, rec := range list[1:] {
			if rec.FileStructure() != list[0].FileStructure() {
				return nil, i18n.Errorf("%s has JPK files of two structures, %s and %s; a month is filed in one", m, list[0].FileStructure(), rec.FileStructure())
			}
		}
	}
	return recs, nil
}

// loadVATUE reads the records of the VAT-UE and VAT-UEK files written in
// jpk/, each month's oldest version first: a record's form must be the one
// its name says
func loadVATUE(r *repo.Repo) (map[books.Month][]books.VATUERecord, error) {
	check := func(rel string, m books.Month, version int, form string, rec books.VATUERecord) error {
		if rec.Period != m || rec.Version != version || rec.Form != form {
			return i18n.Errorf("%s: contents are for the %s of %s, version %d", rel, rec.Form, rec.Period, rec.Version)
		}
		return nil
	}
	return loadFilings(r, books.JPKDir, books.ParseVATUERecordPath, books.Decode[books.VATUERecord], check)
}

// loadVAT9M reads the records of the VAT-9M files written in jpk/, each
// month's oldest version first
func loadVAT9M(r *repo.Repo) (map[books.Month][]books.VAT9MRecord, error) {
	parse := func(rel string) (books.Month, int, string, bool) {
		m, version, ok := books.ParseVAT9MRecordPath(rel)
		return m, version, "", ok
	}
	check := func(rel string, m books.Month, version int, _ string, rec books.VAT9MRecord) error {
		if rec.Period != m || rec.Version != version {
			return i18n.Errorf("%s: contents are for the VAT-9M of %s, version %d", rel, rec.Period, rec.Version)
		}
		return nil
	}
	return loadFilings(r, books.JPKDir, parse, books.Decode[books.VAT9MRecord], check)
}

// loadZUSDRA reads the records of the KEDU files written in zus/, each
// month's oldest version first
func loadZUSDRA(r *repo.Repo) (map[books.Month][]books.ZUSDRARecord, error) {
	parse := func(rel string) (books.Month, int, string, bool) {
		m, version, ok := books.ParseZUSDRARecordPath(rel)
		return m, version, "", ok
	}
	check := func(rel string, m books.Month, version int, _ string, rec books.ZUSDRARecord) error {
		if rec.Period != m || rec.Version != version {
			return i18n.Errorf("%s: contents are for the ZUS DRA of %s, version %d", rel, rec.Period, rec.Version)
		}
		return nil
	}
	return loadFilings(r, books.ZUSDir, parse, books.Decode[books.ZUSDRARecord], check)
}

// commit subject prefixes: books commands, and invoice commands
const (
	booksPrefix   = "books: "
	invoicePrefix = "invoice: "
)

// booksChange is one input change recorded by a mutating books command
type booksChange struct {
	subject string // commit subject after the prefix
	reason  string // optional Reason: trailer
	// prefix starts the commit subject; empty means booksPrefix
	prefix string
	// allowDirty accepts uncommitted paths this change commits along, such
	// as the documents of a send; nil means the tree must be clean
	allowDirty func(path string) bool
	write      func() error
	// repeatable makes a change that leaves every file as it was, as a
	// setting given twice does, a line that says so, not an error
	repeatable bool
}

// recordBooksChange writes an input change, replays, regenerates derived/ and
// commits everything in one commit. The tree must be clean beforehand, apart
// from what allowDirty accepts, so the commit holds exactly this change.
func recordBooksChange(ctx context.Context, r *repo.Repo, s ioStreams, change booksChange) error {
	if _, err := r.RequireCleanExcept(ctx, change.allowDirty); err != nil {
		return err
	}
	if err := change.write(); err != nil {
		return err
	}
	changed, err := commitWithBody(ctx, r, s, change.prefix, change.subject, "", change.reason, change.repeatable)
	if err == nil && !changed {
		fmt.Fprintln(s.out, i18n.T("Nothing changed: the books have this already"))
	}
	return err
}

// commitBooks replays the working tree, writes derived/ and commits
func commitBooks(ctx context.Context, r *repo.Repo, s ioStreams, subject, reason string) error {
	return commitWith(ctx, r, s, booksPrefix, subject, reason)
}

// commitWith is commitBooks with the subject prefix, booksPrefix when empty
func commitWith(ctx context.Context, r *repo.Repo, s ioStreams, prefix, subject, reason string) error {
	_, err := commitWithBody(ctx, r, s, prefix, subject, "", reason, false)
	return err
}

// commitWithBody is commitWith with a body between the subject and the
// reason; with skipEmpty, a change that leaves every file as it was commits
// nothing and returns false
func commitWithBody(ctx context.Context, r *repo.Repo, s ioStreams, prefix, subject, body, reason string, skipEmpty bool) (bool, error) {
	if prefix == "" {
		prefix = booksPrefix
	}
	state, err := loadBooks(r)
	if err != nil {
		return false, err
	}
	files, err := state.ledger.Derived()
	if err != nil {
		return false, err
	}
	if err := r.WriteDerived(files); err != nil {
		return false, err
	}
	if skipEmpty {
		changed, err := r.Changed(ctx)
		if err != nil || !changed {
			return false, err
		}
	}

	msg := prefix + subject
	if body != "" {
		msg += "\n\n" + body
	}
	if reason != "" {
		msg += "\n\nReason: " + reason
	}
	hash, err := commitBooksMessage(ctx, r, msg)
	if err != nil {
		return false, err
	}

	p := cli.PainterFor(s.out)
	fmt.Fprint(s.out, commitLine(p, subject, hash))
	if !s.holdProblems {
		printProblemHint(s.out, p, state.ledger.Problems)
	}
	return true, nil
}

// commitBooksMessage stages every change of the books and commits it; a
// variable, so a test can make the commit fail after the derived files are
// written
var commitBooksMessage = func(ctx context.Context, r *repo.Repo, msg string) (string, error) {
	return r.Commit(ctx, msg)
}

// commitLine is the line that tells what was committed: the mark green, the
// short hash dim
func commitLine(p cli.Painter, subject, hash string) string {
	return p.Marked(i18n.Sprintf("✓ %s (commit %s)\n", subject, p.Dim(hash[:7])))
}

// printProblemHint tells the user the books have open problems: the header
// painted as a warning, the aga commands in the problems painted
func printProblemHint(out io.Writer, p cli.Painter, all []books.Problem) {
	// notes are not problems: aga next and period show say them
	var problems []books.Problem
	for _, pr := range all {
		if !books.IsNote(pr.Kind) {
			problems = append(problems, pr)
		}
	}
	if len(problems) == 0 {
		return
	}
	header := i18n.N("%d problem(s) in the books:\n", len(problems), len(problems))
	fmt.Fprint(out, p.Warning(strings.TrimSuffix(header, "\n"))+"\n")
	for _, problem := range problems {
		fmt.Fprintf(out, "  %s\n", paintProse(p, books.ProblemText(problem)))
	}
}

// writeDocument validates and writes one input document
func writeDocument(r *repo.Repo, rel string, doc any, problems []books.Problem) error {
	if len(problems) > 0 {
		return problemsError(problems)
	}
	data, err := books.MarshalDocument(doc)
	if err != nil {
		return err
	}
	return r.WriteFile(rel, data)
}

// findSale returns the stored sale with number
func (st *booksState) findSale(number string) (books.StoredSale, bool) {
	for _, s := range st.inputs.Sales {
		if s.Invoice.Number == number {
			return s, true
		}
	}
	return books.StoredSale{}, false
}

// ksefNumberOf is the KSeF number the books keep for invoice number, empty
// when none
func (st *booksState) ksefNumberOf(number string) string {
	for _, k := range st.inputs.KSeF {
		if k.Invoice == number {
			return k.KSeFNumber
		}
	}
	return ""
}

// commitf formats a commit subject; commit messages stay English in every
// language, like the files they commit
func commitf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

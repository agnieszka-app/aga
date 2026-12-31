package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// --- books replay ---

// booksReplayOptions holds the flags of books replay
type booksReplayOptions struct {
	reason string
}

func newBooksReplayCmd() *cobra.Command {
	o := &booksReplayOptions{}
	cmd := &cobra.Command{
		Use:   "replay",
		Short: "Commit hand-edited inputs with regenerated derived files",
		Long: `After editing files under inputs/ by hand (settings, yearly parameters, a
corrected document), replay regenerates derived/ and commits both. Also use it
after an aga upgrade changed a calculation. --reason is required when inputs
changed.`,
		Example: `  aga books replay --reason "2026 ZUS parameters"`,
		Args:    cobra.NoArgs,
	}
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the inputs changed")
	cmd.RunE = runOnBooks(o.run)
	return cmd
}

func (o *booksReplayOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	dirty, err := r.RequireCleanExcept(ctx, func(p string) bool {
		return repo.IsInput(p) || p == books.ConfigFile || isInvoicePath(p)
	})
	if err != nil {
		return err
	}
	var dirtyInputs []string
	var dirtyConfig, dirtyInvoices bool
	for _, p := range dirty {
		switch {
		case repo.IsInput(p):
			dirtyInputs = append(dirtyInputs, p)
		case p == books.ConfigFile:
			dirtyConfig = true
		default:
			dirtyInvoices = true
		}
	}
	if len(dirtyInputs) > 0 && strings.TrimSpace(o.reason) == "" {
		return i18n.Errorf("inputs changed (%s); add --reason", strings.Join(dirtyInputs, ", "))
	}
	// config.json and the invoice records are aga's own, not inputs: they
	// only have to be valid
	if dirtyConfig {
		if _, err := books.LoadConfig(r.FS()); err != nil {
			return err
		}
	}
	if dirtyInvoices {
		if err := checkInvoiceFiles(r.FS()); err != nil {
			return err
		}
	}

	// an upgrade or a hand edit may leave aga's stored differences behind
	if _, err := refreshFXDifferences(r); err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	files, err := state.ledger.Derived()
	if err != nil {
		return err
	}
	if err := r.WriteDerived(files); err != nil {
		return err
	}
	if changed, err := r.Status(ctx); err != nil {
		return err
	} else if len(changed) == 0 {
		i18n.Fprintf(s.out, "Books are up to date.\n")
		return nil
	}
	return commitBooks(ctx, r, s, "replay", o.reason)
}

// --- books verify ---

func newBooksVerifyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Check derived files and closed months against a fresh replay",
		Long: `Replay the books and compare with the committed derived/ files, and compare
every closed month with its snapshot. A difference in a closed month is reported
as a data change (its inputs changed since closing), a logic change (aga now
computes different figures from the same inputs), or both.

Invoices issued through KSeF must have their FA(3) XML and KSeF record in
documents/, matching the books, and the UPO their record names (an invoice
taken over from KSeF may have none).

Exits with an error when derived files do not match, a KSeF document does not
match, or a logic change is found.`,
		Args: cobra.NoArgs,
		RunE: runOnBooks(verifyBooks),
	}
}

func verifyBooks(ctx context.Context, r *repo.Repo, s ioStreams) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	fresh, err := state.ledger.Derived()
	if err != nil {
		return err
	}
	onDisk, err := r.ReadTree(books.DerivedDir)
	if err != nil {
		return err
	}

	failed := false
	for _, m := range books.CompareDerived(fresh, onDisk) {
		i18n.Fprintf(s.out, "derived file %s: %s\n", m.Path, m.Issue)
		failed = true
	}

	for _, month := range state.ledger.ChangedClosedMonths() {
		change, err := classifyClosedMonth(ctx, r, state, month)
		if err != nil {
			return err
		}
		var kinds []string
		if change.Data {
			kinds = append(kinds, i18n.T("data change (inputs edited since closing)"))
		}
		if change.Logic {
			kinds = append(kinds, i18n.T("logic change (same inputs, different figures)"))
			failed = true
		}
		if change.Carry {
			kinds = append(kinds, i18n.T("carried VAT changed (an earlier month changed)"))
		}
		i18n.Fprintf(s.out, "%s differs from its snapshot: %s\n", month, strings.Join(kinds, " and "))
	}

	issues, err := verifyDocuments(r, state)
	if err != nil {
		return err
	}
	issues = append(issues, verifyFilingFiles(r, filingFiles(state.ledger.JPKV7M, func(rec books.JPKV7MRecord) (string, string) {
		file, _ := rec.Paths()
		return books.JPKForm(rec.FileStructure()), file
	}))...)
	issues = append(issues, verifyFilingFiles(r, filingFiles(state.ledger.VATUE, func(rec books.VATUERecord) (string, string) {
		file, _ := books.VATUEPaths(rec.Period, rec.Version, rec.Form)
		return rec.Form, file
	}))...)
	issues = append(issues, verifyFilingFiles(r, filingFiles(state.ledger.VAT9MRecords, func(rec books.VAT9MRecord) (string, string) {
		file, _ := books.VAT9MPaths(rec.Period, rec.Version)
		return "VAT-9M", file
	}))...)
	issues = append(issues, verifyFilingFiles(r, filingFiles(state.ledger.ZUSDRA, func(rec books.ZUSDRARecord) (string, string) {
		file, _ := books.ZUSDRAPaths(rec.Period, rec.Version)
		return "ZUS DRA", file
	}))...)
	for _, issue := range issues {
		fmt.Fprintln(s.out, issue)
		failed = true
	}

	for _, p := range state.ledger.Problems {
		switch p.Kind {
		case books.KindClosedZUSChanged, books.KindClosedVATChanged, books.KindClosedPPEDeductions, books.KindClosedPPECarry:
			fmt.Fprintf(s.out, "%s\n", books.ProblemText(p))
		}
	}

	if failed {
		return i18n.Errorf("books do not verify")
	}
	fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ books verify\n")))
	return nil
}

// classifyClosedMonth replays the inputs as of a closed month's snapshot with
// the current code, to tell data changes from logic changes
func classifyClosedMonth(ctx context.Context, r *repo.Repo, state *booksState, month books.Month) (books.Change, error) {
	var snapshot books.PeriodExport
	var before []books.PeriodExport
	for _, snap := range state.latest {
		if snap.Period == month {
			snapshot = snap
		} else if snap.Period.Before(month) {
			before = append(before, snap)
		}
	}

	fsys, err := r.InputsAt(ctx, snapshot.InputCommit)
	if err != nil {
		return books.Change{}, err
	}
	in, probs, err := books.LoadInputs(fsys)
	if err != nil {
		return books.Change{}, err
	}
	atCommit := books.Replay(in, probs, books.ClosedFrom(before))
	return books.ClassifyChange(snapshot, state.ledger, atCommit), nil
}

func init() {
	booksCmd.AddCommand(newBooksReplayCmd(), newBooksVerifyCmd())
}

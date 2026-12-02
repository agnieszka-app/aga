package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/vat9m"
	"github.com/agnieszka-app/aga/internal/xsd"
)

// booksVAT9MOptions holds the flags of books vat-9m
type booksVAT9MOptions struct {
	output   string
	validate bool
	check    bool
	filed    bool
	replace  bool
}

func newBooksVAT9MCmd() *cobra.Command {
	o := &booksVAT9MOptions{}
	cmd := &cobra.Command{
		Use:   "vat-9m <YYYY-MM>",
		Short: "Write a month's VAT-9M to upload in e-Deklaracje",
		Long: `Write the month's VAT-9M(11), the VAT declaration of a month exempt from VAT
(art. 113) all month in which you bought services from abroad (import usług,
art. 28b): their VAT is due from you with no right to deduct it (art. 17
ust. 1 pkt 4, art. 99 ust. 9). P_10 and P_11 are the services bought outside
the EU, P_12 and P_13 those from EU businesses, P_18 the VAT to pay; aga keeps
the file in jpk/ with a record of what it holds. A month with a day of Polish
VAT declares its imports in its JPK_V7M instead, and a month with no import
has no VAT-9M.

Write it after the month ends; then upload it in the e-Deklaracje XML tool
(https://klient-eformularz.mf.gov.pl/declaration-client/upload), sign it there
(dane autoryzujące, Profil Zaufany or a qualified signature) and send it by
the 25th of the next month, pay its VAT to your tax micro-account
(mikrorachunek podatkowy) by then, and close the month (aga books period
close), which records it as filed. An import from an EU business needs your
registration for VAT-UE before it (art. 97 ust. 3 pkt 1).

When the month's imports change after its VAT-9M was filed, it writes the
korekta (CelZlozenia 2) with the month's figures as they are now, at zero
when it has no import left; period amend records it as filed. VAT-9M(11)
covers periods from March 2025: an earlier month's VAT-9M(10) is filed by
hand.

A file written but not filed is replaced when the books change only with
--replace: the file you uploaded may be that one. --filed records the current
file as filed now, for a month filed while an earlier one is still open.`,
		Example: `  aga books vat-9m 2026-10 --check --output <VAT-9M_2026-10.xml>   # look at it first, records nothing
  aga books vat-9m 2026-10 --validate                              # the file to upload
  aga books vat-9m 2026-11 --filed                                 # filed before 2026-10 closed`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
				return o.run(ctx, r, args[0], s)
			})(c, args)
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksVAT9MOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "Also write the XML to this file (never overwritten)")
	cmd.Flags().BoolVar(&o.validate, "validate", false, "Check the XML against the VAT-9M(11) schema with xmllint")
	cmd.Flags().BoolVar(&o.check, "check", false, "Build and validate the file without recording it in the books")
	cmd.Flags().BoolVar(&o.filed, "filed", false, "Record the month's current file as filed")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Replace or remove a file written but not filed that differs from the books")
}

func init() {
	booksCmd.AddCommand(newBooksVAT9MCmd())
}

// vat9MFile is what a run of books vat-9m would write for a month
type vat9MFile struct {
	figures  books.VAT9MFigures
	baseline books.VAT9MBaseline
	header   vat9m.Header
	// has says the month has a VAT-9M now: imports in a month exempt all
	// month
	has bool
}

func (f vat9MFile) purpose() int {
	if f.baseline.Filed {
		return vat9m.PurposeKorekta
	}
	return vat9m.PurposeFirst
}

// nothing reports a month with nothing to file: no VAT-9M and nothing filed,
// or nothing changed since what was filed
func (f vat9MFile) nothing() bool {
	if f.baseline.Filed {
		return f.baseline.Figures.Equal(f.figures)
	}
	return !f.has
}

// sameAs reports whether rec, a candidate, is the file f would write
func (f vat9MFile) sameAs(rec books.VAT9MRecord) bool {
	return rec.Purpose == f.purpose() && rec.Matches(f.figures) && rec.HeaderDigest == f.header.Digest()
}

// summary says what the file holds: its fields, and for a korekta what it
// corrects
func (f vat9MFile) summary() string {
	v := f.figures
	fields := i18n.Sprintf("P_10 %s, P_11 %s, P_12 %s, P_13 %s, P_18 %s PLN", v.P10.StringFixed(0), v.P11.StringFixed(0), v.P12.StringFixed(0), v.P13.StringFixed(0), v.P18.StringFixed(0))
	if f.baseline.Filed {
		return i18n.Sprintf("a korekta of %s: %s, P_18 filed %s PLN", f.baseline.From, fields, f.baseline.Figures.P18.StringFixed(0))
	}
	return fields
}

func (o *booksVAT9MOptions) run(ctx context.Context, r *repo.Repo, month string, s ioStreams) error {
	m, err := books.ParseMonth(month)
	if err != nil {
		return err
	}
	if m.Before(books.VAT9MStart) {
		return i18n.Errorf("VAT-9M(11) covers periods from %s; the VAT-9M of %s is VAT-9M(10), which aga does not write: file it by hand", books.VAT9MStart, m)
	}
	if o.output != "" {
		if err := outputOutsideBooks(r, o.output); err != nil {
			return err
		}
		if _, err := os.Lstat(o.output); err == nil {
			return i18n.Errorf("%s already exists; aga does not overwrite it", o.output)
		}
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if err := state.ledger.CheckInBooks(m); err != nil {
		return err
	}
	if o.filed {
		return markVAT9MFiled(ctx, r, state, m, s)
	}
	if !m.Before(booksToday().Month()) {
		return i18n.Errorf("%s has not ended yet; its VAT-9M is written after it ends", m)
	}
	l := state.ledger
	if l.Settings == nil {
		return i18n.Errorf("settings are missing")
	}
	if err := l.Settings.JPK.Check(true); err != nil {
		return err
	}
	f := vat9MFile{baseline: l.VAT9MBaseline(m), header: vat9m.Header{NIP: l.Settings.TaxpayerNIP, Taxpayer: *l.Settings.JPK}}
	var fresh *books.VAT9MMonth
	if v, ok := l.VAT9M(m); ok {
		fresh, f.has = &v, true
	}
	f.figures = books.VAT9MFiguresOf(fresh)
	current, hasCandidate := l.VAT9MCurrent(m)
	hasCandidate = hasCandidate && !current.IsFiled()
	if !f.has && !f.baseline.Filed && !hasCandidate {
		if !l.AllExempt(m) {
			return i18n.Errorf("%s is not exempt from VAT (art. 113) all month: it has no VAT-9M, and its imports of services are in its JPK_V7M", m)
		}
		return i18n.Errorf("%s has no import of services: it has no VAT-9M", m)
	}

	blockers := l.VAT9MBlockers(m)
	records, err := closeBlockers(r, state, m)
	if err != nil {
		return err
	}
	if blockers = append(blockers, records...); len(blockers) > 0 {
		return i18n.Errorf("the VAT-9M of %s cannot be written yet:\n  %s", m, strings.Join(blockers, "\n  "))
	}

	// a candidate first: the file uploaded may be that one
	if hasCandidate {
		file, record := books.VAT9MPaths(m, current.Version)
		switch {
		case !f.nothing() && f.sameAs(current):
			return o.rerun(ctx, r, file, current, s)
		case o.check:
		case !o.replace && f.nothing():
			return i18n.Errorf("%s, written on %s, is not needed any more: %s has nothing to file now. If you filed it, record that first: aga books vat-9m %s --filed, and this command then writes its korekta. If you did not, remove it with --replace", file, current.WrittenOn, m, m)
		case !o.replace:
			return i18n.Errorf("%s, written on %s, differs from the books now. If you filed it, record that first: aga books vat-9m %s --filed, and this command then writes its korekta. If you did not, run again with --replace", file, current.WrittenOn, m)
		case f.nothing():
			err := recordBooksChange(ctx, r, s, booksChange{
				subject: commitf("vat-9m %s v%d removed", m, current.Version),
				write: func() error {
					if err := r.RemoveFile(file); err != nil {
						return err
					}
					return r.RemoveFile(record)
				},
			})
			if err != nil {
				return err
			}
			fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ removed %s, which was not filed: %s has nothing to file now\n", file, m)))
			return nil
		}
	}
	if f.nothing() {
		if f.baseline.Filed {
			i18n.Fprintf(s.out, "the VAT-9M of %s has not changed since %s; nothing to correct\n", m, f.baseline.From)
		} else {
			i18n.Fprintf(s.out, "no VAT-9M for %s: no import of services\n", m)
		}
		return nil
	}

	doc, err := vat9m.Build(m, f.figures.Month(), f.header, f.purpose())
	if err != nil {
		return err
	}
	data, err := vat9m.Marshal(doc)
	if err != nil {
		return err
	}
	if o.validate || o.check {
		if err := xsd.Validate(ctx, data, vat9m.Schema); err != nil {
			return err
		}
	}

	version := l.VAT9MNextVersion(m)
	file, record := books.VAT9MPaths(m, version)
	if o.check {
		name := filepath.Base(file)
		if o.output != "" {
			if err := writeNewFile(o.output, data); err != nil {
				return err
			}
			name = o.output
		}
		fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ %s: %s, valid against the %s schema (not recorded)\n", name, f.summary(), vat9m.Schema.Name)))
		return nil
	}

	rec := books.VAT9MRecord{
		FilingHeader: books.FilingHeader{Schema: books.SchemaVAT9M, Period: m, Version: version, Status: books.FilingGenerated,
			WrittenOn: booksToday(), SHA256: ksef.SHA256Hex(data), InputsHash: l.InputsHash},
		Purpose: f.purpose(), VAT9MFigures: f.figures, HeaderDigest: f.header.Digest(),
	}
	if err := writeFiling(ctx, r, s, commitf("vat-9m %s v%d", m, version), file, data, record, rec); err != nil {
		return err
	}
	if o.output != "" {
		if err := writeNewFile(o.output, data); err != nil {
			return err
		}
	}
	i18n.Fprintf(s.out, "  %s: %s\n", cli.PainterFor(s.out).Strong(file), f.summary())
	if o.validate {
		i18n.Fprintf(s.out, "  valid against the %s schema\n", vat9m.Schema.Name)
	}
	due := m.Next().Day(25)
	if f.baseline.Filed {
		i18n.Fprintf(s.out, "  upload it in the e-Deklaracje XML tool (%s) and sign it there\n", vatUEUpload)
		switch diff := f.figures.P18.Sub(f.baseline.Figures.P18.Decimal); {
		case diff.IsPositive():
			fprintProse(s.out, i18n.Sprintf("  pay the %s PLN it adds to the VAT filed to your tax micro-account (mikrorachunek podatkowy), with interest for late payment (odsetki za zwłokę) from %s\n", diff.StringFixed(0), due.AddDays(1)))
		case diff.IsNegative():
			fprintProse(s.out, i18n.Sprintf("  it lowers the VAT filed by %s PLN: if you paid it, that is an overpayment (nadpłata) the tax office refunds or sets against your other taxes\n", diff.Neg().StringFixed(0)))
		}
	} else {
		i18n.Fprintf(s.out, "  upload it by %s in the e-Deklaracje XML tool (%s) and sign it there\n", due, vatUEUpload)
		fprintProse(s.out, i18n.Sprintf("  pay its VAT, %s PLN (P_18), by %s to your tax micro-account (mikrorachunek podatkowy)\n", f.figures.P18.StringFixed(0), due))
	}
	switch {
	case l.IsClosed(m):
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period amend %s --reason \"%s filed\", or aga books vat-9m %s --filed when the books have nothing else to amend\n", m, "VAT-9M", m))
	case len(l.Open) > 0 && l.Open[0].Before(m):
		fprintProse(s.out, i18n.Sprintf("  %s is still open, so %s cannot close yet: after filing, record it with aga books vat-9m %s --filed\n", l.Open[0], m, m))
	default:
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period close %s\n", m))
	}
	return nil
}

// rerun names the candidate as the file to upload: its bytes, checked, and
// validated when asked
func (o *booksVAT9MOptions) rerun(ctx context.Context, r *repo.Repo, file string, rec books.VAT9MRecord, s ioStreams) error {
	if err := checkCandidate(ctx, r, file, rec.SHA256, vat9m.Schema, o.validate || o.check, o.output); err != nil {
		return err
	}
	i18n.Fprintf(s.out, "%s (written on %s) is up to date; upload it in the e-Deklaracje XML tool (%s)\n", file, rec.WrittenOn, vatUEUpload)
	if o.validate || o.check {
		i18n.Fprintf(s.out, "  valid against the %s schema\n", vat9m.Schema.Name)
	}
	return nil
}

// markVAT9MFiled records month m's current VAT-9M file as filed (--filed):
// the file aga wrote, unchanged
func markVAT9MFiled(ctx context.Context, r *repo.Repo, state *booksState, m books.Month, s ioStreams) error {
	current, ok := state.ledger.VAT9MCurrent(m)
	if !ok || current.IsFiled() {
		return i18n.Errorf("%s has no VAT-9M file waiting to be filed; write one with aga books vat-9m %s", m, m)
	}
	file, record := books.VAT9MPaths(m, current.Version)
	return markFiled(ctx, r, s, "vat-9m", file, record, &current.FilingHeader, &current)
}

// vat9MFiling is VAT-9M as close and amend confirm it
var vat9MFiling = filingKind{
	confirm: func(r *repo.Repo, state *booksState, m books.Month, frozen books.PeriodExport, by string) (*filedRecord, error) {
		return confirmVAT9MFile(r, state, m, frozen.VAT9M, by)
	},
	changed: func(state *booksState, m books.Month, before, after books.PeriodExport) bool {
		if _, ok := state.ledger.VAT9MCurrent(m); !ok {
			return false
		}
		return !books.VAT9MFiguresOf(before.VAT9M).Equal(books.VAT9MFiguresOf(after.VAT9M))
	},
}

// confirmVAT9MFile checks month m's VAT-9M file against the figures being
// frozen, by a close or by an amend that changes them (none: a korekta to
// zero), and returns the current file's record as filed when it says what
// they say. A month without a file aga wrote was filed by hand, or has no
// VAT-9M: nothing to check.
func confirmVAT9MFile(r *repo.Repo, state *booksState, m books.Month, frozen *books.VAT9MMonth, by string) (*filedRecord, error) {
	current, ok := state.ledger.VAT9MCurrent(m)
	if !ok {
		return nil, nil
	}
	file, record := books.VAT9MPaths(m, current.Version)
	if current.Matches(books.VAT9MFiguresOf(frozen)) {
		if current.IsFiled() {
			return nil, nil
		}
		if err := checkFiledBytes(r, file, current.SHA256); err != nil {
			return nil, err
		}
		current.MarkFiled(by, booksToday())
		return &filedRecord{file: file, path: record, version: current.Version, record: current}, nil
	}
	if current.IsFiled() {
		return nil, i18n.Errorf("%s, filed, differs from the books: write its korekta with aga books vat-9m %s and file it first", file, m)
	}
	return nil, i18n.Errorf("%s, written on %s, differs from the books: write it again with aga books vat-9m %s --replace and file that one, or, if you filed this one, record it with aga books vat-9m %s --filed and file its korekta", file, current.WrittenOn, m, m)
}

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
	"github.com/agnieszka-app/aga/internal/vatue"
	"github.com/agnieszka-app/aga/internal/xsd"

	"github.com/shopspring/decimal"
)

// vatUEUpload is where a VAT-UE file is uploaded and signed
const vatUEUpload = "https://klient-eformularz.mf.gov.pl/declaration-client/upload"

// booksVATUEOptions holds the flags of books vat-ue
type booksVATUEOptions struct {
	output    string
	validate  bool
	check     bool
	filed     bool
	replace   bool
	handFiled string
	compare   string
}

func newBooksVATUECmd() *cobra.Command {
	o := &booksVATUEOptions{}
	cmd := &cobra.Command{
		Use:   "vat-ue <YYYY-MM>",
		Short: "Write a month's VAT-UE to upload in e-Deklaracje",
		Long: `Write the month's VAT-UE(5), part E: your services to buyers in other EU
member states, one row per buyer VAT ID, from the books, and keep it in jpk/
with a record of what it holds. Write it after the month ends and before you
file it; then upload it in the e-Deklaracje XML tool
(https://klient-eformularz.mf.gov.pl/declaration-client/upload), sign it there
(dane autoryzujące, Profil Zaufany or a qualified signature) and send it, and
close the month (aga books period close), which records it as filed. A month
without such services has no VAT-UE.

When a month's rows change after its VAT-UE was filed, it writes the
korekta, a VAT-UEK(5), with the buyers that differ: each row as filed and as
it is now; period amend records it as filed.

A file written but not filed is replaced when the books change only with
--replace: the file you uploaded may be that one. --filed records the current
file as filed now, for a month filed while an earlier one is still open.
--hand-filed is asked for only when a month you filed by hand lists a buyer at
0 PLN in its closed figures.

--compare puts another program's VAT-UE of the month next to aga's rows, for
books kept next to that program: each buyer that differs is listed, matched on
the country and VAT ID; rows of other parts (goods, call-off stock) are named
as not in aga's books. It records nothing and needs neither the jpk block nor
xmllint; it ends without an error, as differences are a result.`,
		Example: `  aga books vat-ue 2026-10 --check --output <VAT-UE_2026-10.xml>   # look at it first, records nothing
  aga books vat-ue 2026-10 --validate                              # the file to upload
  aga books vat-ue 2026-11 --filed                                 # filed before 2026-10 closed
  aga books vat-ue 2026-10 --compare other.xml                     # another program's file, records nothing`,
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

func (o *booksVATUEOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "Also write the XML to this file (never overwritten)")
	cmd.Flags().BoolVar(&o.validate, "validate", false, "Check the XML against the VAT-UE(5) or VAT-UEK(5) schema with xmllint")
	cmd.Flags().BoolVar(&o.check, "check", false, "Build and validate the file without recording it in the books")
	cmd.Flags().BoolVar(&o.filed, "filed", false, "Record the month's current file as filed")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Replace or remove a file written but not filed that differs from the books")
	cmd.Flags().StringVar(&o.handFiled, "hand-filed", "", "What you filed by hand for a month whose closed figures list a buyer at 0 PLN: all, nonzero or none")
	cmd.Flags().StringVar(&o.compare, "compare", "", "Another program's VAT-UE of the month: each row that differs is listed; records nothing")
}

// vatUEFile is what a run of books vat-ue would write for a month
type vatUEFile struct {
	form     string
	model    books.VATUEModel
	baseline books.VATUEBaseline
	entries  []books.VATUEEntry
	header   vatue.Header
}

// nothing reports a month with nothing to file: no rows and nothing filed,
// or nothing changed since what was filed
func (f vatUEFile) nothing() bool {
	if f.form == books.FormVATUEK {
		return len(f.entries) == 0
	}
	return len(f.model.Rows) == 0
}

// sameAs reports whether rec, a candidate, is the file f would write
func (f vatUEFile) sameAs(rec books.VATUERecord) bool {
	return rec.Form == f.form && rec.Digest == f.model.Digest() && rec.BaselineDigest == f.baseline.Digest() && rec.HeaderDigest == f.header.Digest()
}

func (o *booksVATUEOptions) run(ctx context.Context, r *repo.Repo, month string, s ioStreams) error {
	m, err := books.ParseMonth(month)
	if err != nil {
		return err
	}
	if m.Before(books.VATUEStart) {
		return i18n.Errorf("VAT-UE(5) covers periods from %s; aga does not write the VAT-UE of %s", books.VATUEStart, m)
	}
	if o.compare != "" && (o.check || o.validate || o.replace || o.filed || o.handFiled != "" || o.output != "") {
		return i18n.NewError("--compare goes with no other flag of the command: it records nothing and writes no file")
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
		return markVATUEFiled(ctx, r, state, m, s)
	}
	if !m.Before(booksToday().Month()) {
		return i18n.Errorf("%s has not ended yet; its VAT-UE is written after it ends", m)
	}
	l := state.ledger
	if l.Settings == nil {
		return i18n.Errorf("settings are missing")
	}
	if o.compare == "" {
		// a comparison puts the rows side by side: the header waits
		if err := l.Settings.JPK.Check(true); err != nil {
			return err
		}
	}
	blockers := l.VATUEBlockers(m)
	records, err := closeBlockers(r, state, m)
	if err != nil {
		return err
	}
	if blockers = append(blockers, records...); len(blockers) > 0 {
		return i18n.Errorf("the VAT-UE of %s cannot be written yet:\n  %s", m, strings.Join(blockers, "\n  "))
	}
	if o.compare != "" {
		return compareVATUE(l, m, o.compare, s)
	}
	f, err := vatUEFileOf(l, m, o.handFiled)
	if err != nil {
		return err
	}
	warnings := l.VATUEWarnings(m)

	// a candidate first: the file uploaded may be that one
	current, hasCandidate := l.VATUECurrent(m)
	hasCandidate = hasCandidate && !current.IsFiled()
	if hasCandidate {
		file, record := books.VATUEPaths(m, current.Version, current.Form)
		switch {
		case !f.nothing() && f.sameAs(current):
			return o.rerun(ctx, r, file, current, warnings, s)
		case o.check:
		case !o.replace && f.nothing():
			return i18n.Errorf("%s, written on %s, is not needed any more: %s has nothing to file now. If you filed it, record that first: aga books vat-ue %s --filed, and this command then writes its VAT-UEK. If you did not, remove it with --replace", file, current.WrittenOn, m, m)
		case !o.replace:
			return i18n.Errorf("%s, written on %s, differs from the books now. If you filed it, record that first: aga books vat-ue %s --filed, and this command then writes its VAT-UEK. If you did not, run again with --replace", file, current.WrittenOn, m)
		case f.nothing():
			err := recordBooksChange(ctx, r, s, booksChange{
				subject: commitf("vat-ue %s v%d removed", m, current.Version),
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
		if f.form == books.FormVATUEK {
			i18n.Fprintf(s.out, "the VAT-UE of %s has not changed since %s; nothing to correct\n", m, f.baseline.From)
		} else {
			i18n.Fprintf(s.out, "no VAT-UE for %s: no services to buyers in other EU member states\n", m)
		}
		return nil
	}

	var doc vatue.Doc
	schema := vatue.SchemaVATUE
	if f.form == books.FormVATUEK {
		doc, err = vatue.BuildCorrection(m, f.entries, f.header)
		schema = vatue.SchemaVATUEK
	} else {
		doc, err = vatue.Build(f.model, f.header)
	}
	if err != nil {
		return err
	}
	data, err := vatue.Marshal(doc)
	if err != nil {
		return err
	}
	if o.validate || o.check {
		if err := xsd.Validate(ctx, data, schema); err != nil {
			return err
		}
	}

	version := l.VATUENextVersion(m)
	file, record := books.VATUEPaths(m, version, f.form)
	summary := f.summary()
	if o.check {
		name := filepath.Base(file)
		if o.output != "" {
			if err := writeNewFile(o.output, data); err != nil {
				return err
			}
			name = o.output
		}
		fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ %s: %s, valid against the %s schema (not recorded)\n", name, summary, schema.Name)))
		printVATUEWarnings(s, warnings)
		return nil
	}

	rec := books.VATUERecord{
		FilingHeader: books.FilingHeader{Schema: books.SchemaVATUE, Period: m, Version: version, Status: books.FilingGenerated,
			WrittenOn: booksToday(), SHA256: ksef.SHA256Hex(data), InputsHash: l.InputsHash},
		Form: f.form, Structure: schema.Name, Rows: f.model.Rows, Digest: f.model.Digest(), HeaderDigest: f.header.Digest(),
		Baseline: f.baseline.From, HandFiled: f.baseline.HandFiled, BaselineDigest: f.baseline.Digest(), Entries: len(doc.PozycjeSzczegolowe.Grupa3),
	}
	// a candidate of the other form is replaced under another name
	var replaced []string
	if hasCandidate && current.Form != f.form {
		oldFile, oldRecord := books.VATUEPaths(m, current.Version, current.Form)
		replaced = []string{oldFile, oldRecord}
	}
	if err := writeFiling(ctx, r, s, commitf("vat-ue %s v%d", m, version), file, data, record, rec, replaced...); err != nil {
		return err
	}
	if o.output != "" {
		if err := writeNewFile(o.output, data); err != nil {
			return err
		}
	}
	i18n.Fprintf(s.out, "  %s: %s\n", cli.PainterFor(s.out).Strong(file), summary)
	printVATUEWarnings(s, warnings)
	if o.validate {
		i18n.Fprintf(s.out, "  valid against the %s schema\n", schema.Name)
	}
	if f.form == books.FormVATUEK {
		i18n.Fprintf(s.out, "  upload it in the e-Deklaracje XML tool (%s) and sign it there\n", vatUEUpload)
	} else {
		i18n.Fprintf(s.out, "  upload it by %s in the e-Deklaracje XML tool (%s) and sign it there\n", m.Next().Day(25), vatUEUpload)
	}
	switch {
	case l.IsClosed(m):
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period amend %s --reason \"%s filed\", or aga books vat-ue %s --filed when the books have nothing else to amend\n", m, f.form, m))
	case len(l.Open) > 0 && l.Open[0].Before(m):
		fprintProse(s.out, i18n.Sprintf("  %s is still open, so %s cannot close yet: after filing, record it with aga books vat-ue %s --filed\n", l.Open[0], m, m))
	default:
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period close %s\n", m))
	}
	return nil
}

// vatUEFileOf works out the file month m's VAT-UE needs now: its model, the
// baseline and, once anything was filed, the VAT-UEK entries
func vatUEFileOf(l *books.Ledger, m books.Month, handFiled string) (vatUEFile, error) {
	_, ue := l.VAT(m)
	model, err := books.VATUEModelOf(m, ue)
	if err != nil {
		return vatUEFile{}, err
	}
	baseline, err := l.VATUEBaseline(m, handFiled)
	if err != nil {
		return vatUEFile{}, err
	}
	f := vatUEFile{form: books.FormVATUE, model: model, baseline: baseline,
		header: vatue.Header{NIP: l.Settings.TaxpayerNIP, Taxpayer: *l.Settings.JPK}}
	if baseline.Filed {
		f.form = books.FormVATUEK
		f.entries = books.VATUECorrection(baseline.Rows, model.Rows)
	}
	return f, nil
}

// summary says what the file holds: its buyers and total, or for a VAT-UEK
// the buyers it corrects and what against
func (f vatUEFile) summary() string {
	if f.form == books.FormVATUEK {
		return i18n.Sprintf("a VAT-UEK of %d buyers, against %s", len(f.entries), f.baseline.From)
	}
	total := decimal.Zero
	for _, r := range f.model.Rows {
		total = total.Add(r.Amount.Decimal)
	}
	return i18n.Sprintf("%d buyers, %s PLN", len(f.model.Rows), total.StringFixed(0))
}

// rerun names the candidate as the file to upload: its bytes, checked, and
// validated when asked
func (o *booksVATUEOptions) rerun(ctx context.Context, r *repo.Repo, file string, rec books.VATUERecord, warnings []string, s ioStreams) error {
	schema := vatue.SchemaVATUE
	if rec.Form == books.FormVATUEK {
		schema = vatue.SchemaVATUEK
	}
	if err := checkCandidate(ctx, r, file, rec.SHA256, schema, o.validate || o.check, o.output); err != nil {
		return err
	}
	i18n.Fprintf(s.out, "%s (written on %s) is up to date; upload it in the e-Deklaracje XML tool (%s)\n", file, rec.WrittenOn, vatUEUpload)
	printVATUEWarnings(s, warnings)
	if o.validate || o.check {
		i18n.Fprintf(s.out, "  valid against the %s schema\n", schema.Name)
	}
	return nil
}

func printVATUEWarnings(s ioStreams, warnings []string) {
	for _, w := range warnings {
		i18n.Fprintf(s.out, "  ⚠️  %s\n", w)
	}
}

// markVATUEFiled records month m's current VAT-UE file as filed (--filed):
// the file aga wrote, unchanged
func markVATUEFiled(ctx context.Context, r *repo.Repo, state *booksState, m books.Month, s ioStreams) error {
	current, ok := state.ledger.VATUECurrent(m)
	if !ok || current.IsFiled() {
		return i18n.Errorf("%s has no VAT-UE file waiting to be filed; write one with aga books vat-ue %s", m, m)
	}
	file, record := books.VATUEPaths(m, current.Version, current.Form)
	return markFiled(ctx, r, s, "vat-ue", file, record, &current.FilingHeader, &current)
}

func init() {
	booksCmd.AddCommand(newBooksVATUECmd())
}

// vatUEFiling is VAT-UE as close and amend confirm it
var vatUEFiling = filingKind{
	confirm: func(r *repo.Repo, state *booksState, m books.Month, frozen books.PeriodExport, by string) (*filedRecord, error) {
		return confirmVATUEFile(r, state, m, frozen.VATUE, by)
	},
	changed: func(state *booksState, m books.Month, before, after books.PeriodExport) bool {
		if _, ok := state.ledger.VATUECurrent(m); !ok {
			return false
		}
		b, errBefore := books.VATUEModelOf(m, before.VATUE)
		a, errAfter := books.VATUEModelOf(m, after.VATUE)
		// a model aga cannot build is confirm's to report
		return errBefore != nil || errAfter != nil || b.Digest() != a.Digest()
	},
}

// confirmVATUEFile checks month m's VAT-UE file against the rows being
// frozen, by a close or by an amend that changes them, and returns the
// current file's record as filed when it says what they say. A month without
// a file aga wrote was filed by hand, or has no VAT-UE: nothing to check.
func confirmVATUEFile(r *repo.Repo, state *booksState, m books.Month, frozen books.VATUEMonth, by string) (*filedRecord, error) {
	current, ok := state.ledger.VATUECurrent(m)
	if !ok {
		return nil, nil
	}
	file, record := books.VATUEPaths(m, current.Version, current.Form)
	model, err := books.VATUEModelOf(m, frozen)
	if err != nil {
		return nil, err
	}
	if current.Matches(model) {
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
		return nil, i18n.Errorf("%s, filed, differs from the books: write its VAT-UEK with aga books vat-ue %s and file it first", file, m)
	}
	return nil, i18n.Errorf("%s, written on %s, differs from the books: write it again with aga books vat-ue %s --replace and file that one, or, if you filed this one, record it with aga books vat-ue %s --filed and file its VAT-UEK", file, current.WrittenOn, m, m)
}

// compareVATUE puts the VAT-UE of another program at path next to aga's rows
// of the month m and prints what differs; it records nothing
func compareVATUE(l *books.Ledger, m books.Month, path string, s ioStreams) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return i18n.Errorf("read %s: %w", path, err)
	}
	other, err := vatue.ParseFile(data)
	if err != nil {
		return i18n.Wrap(err, "%s: %v", path, err)
	}
	if other.Year != m.Year() || other.Month != int(m.FirstDay().Time().Month()) {
		return i18n.Errorf("%s is the VAT-UE of %04d-%02d, not of %s", path, other.Year, other.Month, m)
	}
	_, ue := l.VAT(m)
	model, err := books.VATUEModelOf(m, ue)
	if err != nil {
		return err
	}
	c := vatue.Compare(model.Rows, other)
	p := cli.PainterFor(s.out)
	fmt.Fprintln(s.out, p.Labeled(c.Summary(m.String())))
	for _, line := range c.Lines() {
		text := "  " + line.Text
		if line.Written {
			text = p.Dim(text)
		}
		fmt.Fprintln(s.out, text)
	}
	return nil
}

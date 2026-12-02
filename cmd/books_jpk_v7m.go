package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/jpkv7m"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/xsd"
)

// booksJPKV7MOptions holds the flags of books jpk-v7m
type booksJPKV7MOptions struct {
	output     string
	validate   bool
	check      bool
	filed      bool
	replace    bool
	correction bool
	compare    string
	// figures prints a past quarter's VAT-7K figures (books jpk-v7k only)
	figures bool
}

func newBooksJPKV7MCmd() *cobra.Command {
	o := &booksJPKV7MOptions{}
	cmd := &cobra.Command{
		Use:   "jpk-v7m <YYYY-MM>",
		Short: "Write a month's JPK_V7M to file in Klient JPK WEB",
		Long: `Write the month's JPK_V7M(3), the VAT ledger with the VAT-7(23) declaration,
from the books, and keep it in jpk/ with a record of what it holds. Write it
after the month ends and before you file it; then file it in Klient JPK WEB and
close the month (aga books period close), which records the file as filed. For
a closed month whose VAT changed, it writes the korekta (CelZlozenia 2) with
only the parts that changed, measured against what was filed; period amend
records it as filed.

A file written but not filed is replaced when the books change, only with
--replace: the file you uploaded may be that one. --filed records the current
file as filed now, for a month filed while an earlier one is still open.
Months from February 2026 (JPK_V7M(3)); earlier ones use an older structure.

--compare puts another program's JPK_V7M of the month next to aga's, for books
kept next to that program: each position of the declaration and each ledger
row that differs is listed, rows matched on the KSeF number, else on the
document number and the counterparty. It records nothing and needs neither the
jpk block nor xmllint; it ends without an error, as differences are a result.`,
		Example: `  aga books jpk-v7m 2026-10 --check --output <JPK_V7M_2026-10.xml>   # look at it first, records nothing
  aga books jpk-v7m 2026-10 --validate                               # the file to upload
  aga books jpk-v7m 2026-11 --filed                                  # filed before 2026-10 closed
  aga books jpk-v7m 2026-10 --compare other.xml                      # another program's file, records nothing`,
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

func (o *booksJPKV7MOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "Also write the XML to this file (never overwritten)")
	cmd.Flags().BoolVar(&o.validate, "validate", false, "Check the XML against the JPK_V7M(3) schema with xmllint")
	cmd.Flags().BoolVar(&o.check, "check", false, "Build and validate the file without recording it in the books")
	cmd.Flags().BoolVar(&o.filed, "filed", false, "Record the month's current file as filed")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Replace a file written but not filed that differs from the books")
	cmd.Flags().BoolVar(&o.correction, "correction", false, "The month was filed elsewhere: write a korekta (CelZlozenia 2)")
	cmd.Flags().StringVar(&o.compare, "compare", "", "Another program's JPK_V7M of the month: each field and ledger row that differs is listed; records nothing")
}

func (o *booksJPKV7MOptions) run(ctx context.Context, r *repo.Repo, month string, s ioStreams) error {
	return o.runFor(ctx, r, month, s, books.StructureV7M)
}

// jpkStructure is the writer's structure of a record's
func jpkStructure(structure string) jpkv7m.Structure {
	if structure == books.StructureV7K {
		return jpkv7m.V7K
	}
	return jpkv7m.V7M
}

// runFor writes month m's JPK file of structure: books jpk-v7m writes
// JPK_V7M(3), books jpk-v7k JPK_V7K(3), and each refuses a month the
// settings file in the other form
func (o *booksJPKV7MOptions) runFor(ctx context.Context, r *repo.Repo, month string, s ioStreams, structure string) error {
	m, err := books.ParseMonth(month)
	if err != nil {
		return err
	}
	form, command, js := books.JPKForm(structure), books.JPKCommand(structure), jpkStructure(structure)
	if m.Before(books.JPKV7M3Start) {
		return i18n.Errorf("%s covers periods from %s; %s uses an older %s structure, which aga does not write", structure, books.JPKV7M3Start, m, form)
	}
	if o.compare != "" && (o.check || o.validate || o.replace || o.filed || o.correction || o.output != "") {
		return i18n.NewError("--compare goes with no other flag of the command: it records nothing and writes no file")
	}
	if o.figures && (o.check || o.validate || o.replace || o.filed || o.correction || o.output != "") {
		return i18n.NewError("--figures goes with no other flag of the command: it records nothing and writes no file")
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
	// a month before the books is the earlier bookkeeping's to file, even
	// when the settings start there for its ZUS DRA
	if err := state.ledger.CheckInBooks(m); err != nil {
		return err
	}
	if o.figures {
		return printQuarterFigures(state, m, s)
	}
	if o.filed {
		return markJPKFiled(ctx, r, state, m, s, structure)
	}
	if !m.Before(booksToday().Month()) {
		return i18n.Errorf("%s has not ended yet; its %s is written after it ends", m, form)
	}
	l := state.ledger
	if l.Settings == nil {
		return i18n.Errorf("settings are missing")
	}
	if l.AllExempt(m) {
		return i18n.Errorf("%s is a month of the VAT exemption (art. 113) all month: no %s is filed for it (art. 99 ust. 7, art. 109 ust. 3)", m, form)
	}
	if want := l.JPKStructure(m); want != structure {
		if want == books.StructureV7K {
			return i18n.Errorf("%s is filed quarterly (vat_filing in settings.json): write its JPK_V7K with aga books jpk-v7k %s", m, m)
		}
		return i18n.Errorf("%s is filed monthly: write its JPK_V7M with aga books jpk-v7m %s; quarterly filing is \"vat_filing\": \"quarterly\" in settings.json", m, m)
	}
	for _, w := range l.FilingWarnings(m) {
		cli.FprintWarning(s.errOut, w)
	}
	if o.compare == "" {
		// a comparison puts the figures side by side: the header waits
		if err := l.Settings.JPK.CheckV7M(); err != nil {
			return err
		}
	}
	var model books.JPKV7MModel
	var notes []string
	if o.compare != "" {
		// books kept next to another program may not have decided the GTU
		// codes yet: the comparison then shows the other file's as theirs
		v, _ := l.VAT(m)
		gtu, err := l.Settings.JPKV7MGTU(m)
		if err != nil {
			notes = append(notes, i18n.Sprintf("settings.json has no jpk_gtu for %s: aga's rows carry no GTU code", m))
		}
		model = books.JPKV7MModelOf(m, v, gtu)
	} else if model, err = l.JPKV7MModel(m); err != nil {
		return err
	}
	v, _ := l.VAT(m)
	blockers, err := jpkV7MBlockers(r, state, m, v)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return i18n.Errorf("the %s of %s cannot be written yet:\n  %s", form, m, strings.Join(blockers, "\n  "))
	}
	if o.compare != "" {
		return compareJPKV7M(l, m, model, o.compare, notes, s, structure)
	}

	// a month is filed in one form: one filed in the other is the past
	// periods' question, and a file of the other form never filed is a
	// candidate --replace removes
	recs := l.JPKV7M[m]
	if filed, ok := books.LastFiled(recs, func(rec books.JPKV7MRecord) bool { return rec.FileStructure() != structure }); ok {
		file, _ := filed.Paths()
		return i18n.Errorf("%s was filed as %s (%s): aga writes no %s over it; whether months filed monthly are filed again as JPK_V7K, as first filings or as korekty, is a question for your accountant (docs/BOOKS.md, Open questions)", m, books.JPKForm(filed.FileStructure()), file, form)
	}
	var replaced []string
	if current, ok := l.JPKV7MCurrent(m); ok && current.FileStructure() != structure {
		file, record := current.Paths()
		if !o.replace && !o.check {
			return i18n.Errorf("%s, written on %s as %s, is not the form %s is filed in now (vat_filing): if you did not file it, run again with --replace, which removes it; if you filed it, the month was filed as %s", file, current.WrittenOn, books.JPKForm(current.FileStructure()), m, books.JPKForm(current.FileStructure()))
		}
		replaced = []string{file, record}
	}

	var snapshot *books.PeriodExport
	for i := range state.latest {
		if state.latest[i].Period == m {
			snapshot = &state.latest[i]
		}
	}
	gtu, _ := l.Settings.JPKV7MGTU(m)
	baseline := l.JPKV7MBaseline(m, snapshot, gtu)
	first := l.JPKFirstParts(m)
	purpose, parts, against := jpkv7m.PurposeFirst, first, ""
	switch {
	case !baseline.IsZero():
		purpose, parts = jpkv7m.PurposeCorrection, baseline.Changes(model)
		// a quarterly month 1 or 2 has no declaration to correct
		parts.Declaration = parts.Declaration && first.Declaration
		against = baselineText(baseline, parts)
		if !parts.Declaration && !parts.Ledger {
			return i18n.Errorf("the %s of %s has not changed since %s; nothing to correct", form, m, against)
		}
	case o.correction:
		purpose, against = jpkv7m.PurposeCorrection, books.JPKBaselineElsewhere
	}

	version := l.JPKV7MNextVersion(m)
	if current, ok := l.JPKV7MCurrent(m); ok && current.FileStructure() == structure && current.Status == books.FilingGenerated {
		file, _ := current.Paths()
		if current.Matches(model) && current.Purpose == purpose && sameParts(current.Parts, parts.Names()) {
			// the file to upload is the one written: its bytes, checked
			if err := checkCandidate(ctx, r, file, current.SHA256, js.Schema(), o.validate || o.check, o.output); err != nil {
				return err
			}
			i18n.Fprintf(s.out, "%s (written on %s) is up to date; file it in Klient JPK WEB\n", file, current.WrittenOn)
			if o.validate || o.check {
				i18n.Fprintf(s.out, "  valid against the %s schema\n", structure)
			}
			return nil
		}
		if !o.replace && !o.check {
			return i18n.Errorf("%s, written on %s, differs from the books now. If you filed it, record that first: aga books %s %s --filed, and this command then writes its korekta. If you did not, run again with --replace", file, current.WrittenOn, command, m)
		}
	}

	created := jpkNow().Truncate(time.Second)
	doc, err := jpkv7m.Build(model, jpkv7m.Header{NIP: l.Settings.TaxpayerNIP, Taxpayer: *l.Settings.JPK, Purpose: purpose, Created: created, Structure: js}, parts)
	if err != nil {
		return err
	}
	data, err := jpkv7m.Marshal(doc)
	if err != nil {
		return err
	}
	if o.validate || o.check {
		if err := xsd.Validate(ctx, data, js.Schema()); err != nil {
			return err
		}
	}

	file, record := books.JPKPaths(m, version, structure)
	summary := i18n.Sprintf("%d sales rows, %d purchase rows, VAT to pay %s PLN", len(model.Ledger.Sales), len(model.Ledger.Purchases), model.Declaration.P51.StringFixed(0))
	switch {
	case !first.Declaration:
		summary = i18n.Sprintf("%d sales rows, %d purchase rows, the ledger only: the quarter %s is declared with %s", len(model.Ledger.Sales), len(model.Ledger.Purchases), m.QuarterLabel(), m.QuarterEnd())
	case structure == books.StructureV7K:
		summary = i18n.Sprintf("%d sales rows, %d purchase rows, the VAT-7K of %s: VAT to pay %s PLN", len(model.Ledger.Sales), len(model.Ledger.Purchases), m.QuarterLabel(), model.Declaration.P51.StringFixed(0))
	}
	if o.check {
		name := filepath.Base(file)
		if o.output != "" {
			if err := writeNewFile(o.output, data); err != nil {
				return err
			}
			name = o.output
		}
		fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ %s: %s, valid against the %s schema (not recorded)\n", name, summary, structure)))
		printJPKV7MCorrection(s, purpose, parts, against)
		return nil
	}

	declaration, ledger := model.Digests()
	rec := books.JPKV7MRecord{Schema: books.SchemaJPKV7M, Period: m, Version: version, Purpose: purpose, Parts: parts.Names(),
		Status: books.FilingGenerated, WrittenOn: booksToday(), Created: doc.Naglowek.DataWytworzeniaJPK, Structure: structure,
		SHA256: ksef.SHA256Hex(data), GTU: append([]string{}, gtu...), Baseline: against, InputsHash: l.InputsHash,
		SalesRows: len(model.Ledger.Sales), PurchaseRows: len(model.Ledger.Purchases), P51: model.Declaration.P51, P62: model.Declaration.P62}
	if parts.Declaration {
		rec.DeclarationDigest = declaration
		if structure == books.StructureV7K {
			rec.Quarter = &books.Period{From: m.QuarterStart().FirstDay(), To: m.LastDay()}
		}
	}
	if parts.Ledger {
		rec.LedgerDigest = ledger
	}
	if err := writeFiling(ctx, r, s, commitf("%s %s v%d", command, m, version), file, data, record, rec, replaced...); err != nil {
		return err
	}
	if o.output != "" {
		if err := writeNewFile(o.output, data); err != nil {
			return err
		}
	}
	i18n.Fprintf(s.out, "  %s: %s\n", cli.PainterFor(s.out).Strong(file), summary)
	printJPKV7MCorrection(s, purpose, parts, against)
	if o.validate {
		i18n.Fprintf(s.out, "  valid against the %s schema\n", structure)
	}
	i18n.Fprintf(s.out, "  file it in Klient JPK WEB by %s\n", m.Next().Day(25))
	switch {
	case l.IsClosed(m) && purpose == jpkv7m.PurposeFirst:
		// a month closed exempt all month that has days with VAT now
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period amend %s --reason \"first %s filed\", or aga books %s %s --filed when the books have nothing else to amend\n", m, form, command, m))
	case l.IsClosed(m):
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period amend %s --reason \"%s korekta filed\", or aga books %s %s --filed when the books have nothing else to amend\n", m, form, command, m))
	case len(l.Open) > 0 && l.Open[0].Before(m):
		fprintProse(s.out, i18n.Sprintf("  %s is still open, so %s cannot close yet: after filing, record it with aga books %s %s --filed\n", l.Open[0], m, command, m))
	default:
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period close %s\n", m))
	}
	return nil
}

// printJPKV7MCorrection says what a korekta carries and what it is measured
// against
func printJPKV7MCorrection(s ioStreams, purpose int, parts books.JPKV7MParts, against string) {
	if purpose != jpkv7m.PurposeCorrection {
		return
	}
	if against == books.JPKBaselineElsewhere {
		i18n.Fprintf(s.out, "  a korekta (CelZlozenia 2) of a month filed elsewhere, with both parts: aga does not know what was filed\n")
		return
	}
	switch {
	case parts.Declaration && parts.Ledger:
		i18n.Fprintf(s.out, "  a korekta (CelZlozenia 2) of the declaration and the ledger, against %s\n", against)
	case parts.Declaration:
		i18n.Fprintf(s.out, "  a korekta (CelZlozenia 2) of the declaration only, against %s\n", against)
	default:
		i18n.Fprintf(s.out, "  a korekta (CelZlozenia 2) of the ledger only, against %s\n", against)
	}
	if strings.HasPrefix(against, "snapshot") {
		i18n.Fprintf(s.out, "  the month was filed by hand: aga compares with its closed figures, not with the file you filed, whose GTU codes it does not know\n")
	}
}

// baselineText names what a korekta is measured against: the filed file of
// the parts it carries, or the closed snapshot
func baselineText(b books.JPKV7MBaseline, parts books.JPKV7MParts) string {
	from := b.DeclarationFrom
	if !parts.Declaration || from == "" {
		from = b.LedgerFrom
	}
	if parts.Declaration && parts.Ledger && b.DeclarationFrom != b.LedgerFrom {
		return i18n.Sprintf("%s and %s", b.DeclarationFrom, b.LedgerFrom)
	}
	return from
}

func sameParts(a, b []string) bool {
	return strings.Join(a, ",") == strings.Join(b, ",")
}

// jpkV7MBlockers are why month m's JPK_V7M cannot be written: the books'
// (problems that touch it, sales without their KSeF number), the invoice
// records that keep m from closing, and a sale issued elsewhere whose FA(3)
// carries a JPK_V7M marker aga does not write
func jpkV7MBlockers(r *repo.Repo, state *booksState, m books.Month, v books.VATMonth) ([]string, error) {
	out := state.ledger.JPKV7MBlockers(m)
	records, err := closeBlockers(r, state, m)
	if err != nil {
		return nil, err
	}
	out = append(out, records...)

	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	byKSeF := map[string]invoices.KSeFSaleRecord{}
	for _, k := range recs.KSeFSales {
		byKSeF[k.KSeFNumber] = k
	}
	for _, row := range v.Rows {
		k, ok := byKSeF[row.KSeFNumber]
		if row.KSeFNumber == "" || !ok || !k.HasXML() {
			continue
		}
		f, err := readFetchedSale(r, k)
		if err != nil {
			out = append(out, i18n.Sprintf("invoice %s: %v", row.Invoice, err))
			continue
		}
		var ref *fa3.SaleRefusal
		if errors.As(f.refusal, &ref) && ref.Marker {
			out = append(out, i18n.Sprintf("invoice %s carries a JPK_V7M marker (GTU, TP or a procedure), which aga does not write: file the JPK_V7M of %s from another program", row.Invoice, m))
		}
	}
	return out, nil
}

// printQuarterFigures prints the VAT-7K figures of the quarter month m ends,
// from its three closed months, for refiling a quarter filed monthly in
// another program; it records nothing and decides nothing about how it is
// filed
func printQuarterFigures(state *booksState, m books.Month, s ioStreams) error {
	if !m.IsQuarterEnd() {
		return i18n.Errorf("--figures takes a quarter's third month: %s is in %s, whose third month is %s", m, m.QuarterLabel(), m.QuarterEnd())
	}
	snapshot := func(q books.Month) (books.PeriodExport, bool) {
		for _, e := range state.latest {
			if e.Period == q {
				return e, true
			}
		}
		return books.PeriodExport{}, false
	}
	var months []books.VATMonth
	for q := m.QuarterStart(); !m.Before(q); q = q.Next() {
		e, ok := snapshot(q)
		if !ok {
			return i18n.Errorf("%s is not closed: --figures sums the quarter's closed months", q)
		}
		months = append(months, e.VAT)
	}
	// the surplus carried in: the month before's, or at the books start the
	// opening's; books without an opening carried nothing in
	start, l := m.QuarterStart(), state.ledger
	carry := books.WholePLN{}
	switch e, ok := snapshot(start.Prev()); {
	case ok:
		carry = e.VAT.CarriedOut()
	case l.Opening != nil && l.Opening.Start == start:
		carry = l.Opening.VATCarryIn
	}
	d := books.QuarterFigures(months, carry)
	w := func(v books.WholePLN) string { return v.StringFixed(0) }
	p := cli.PainterFor(s.out)
	fmt.Fprint(s.out, p.Strong(i18n.Sprintf("VAT-7K of %s from the closed months %s to %s, recomputed from their rows; aga records nothing\n", m.QuarterLabel(), start, m)))
	i18n.Fprintf(s.out, "  P_11 %s  P_12 %s  P_37 %s  P_38 %s\n", w(d.P11), w(d.P12), w(d.P37), w(d.P38))
	i18n.Fprintf(s.out, "  P_27 %s  P_28 %s  P_29 %s  P_30 %s\n", w(d.P27), w(d.P28), w(d.P29), w(d.P30))
	i18n.Fprintf(s.out, "  P_39 %s  P_40 %s  P_41 %s  P_42 %s  P_43 %s  P_48 %s\n", w(d.P39), w(d.P40), w(d.P41), w(d.P42), w(d.P43), w(d.P48))
	i18n.Fprintf(s.out, "  P_51 %s  P_53 %s  P_62 %s: no refund asked for (P_54), which is yours to decide when filing\n", w(d.P51), w(d.P53), w(d.P62))
	fprintProse(s.out, i18n.Sprintf("  for refiling the quarter in another program: whether as a first filing or as a korekta is a question for your accountant (docs/BOOKS.md, Open questions)\n"))
	return nil
}

// markJPKFiled records month m's current file of structure as filed
// (--filed): the file aga wrote, unchanged
func markJPKFiled(ctx context.Context, r *repo.Repo, state *booksState, m books.Month, s ioStreams, structure string) error {
	command := books.JPKCommand(structure)
	current, ok := state.ledger.JPKV7MCurrent(m)
	if !ok || current.IsFiled() || current.FileStructure() != structure {
		return i18n.Errorf("%s has no %s file waiting to be filed; write one with aga books %s %s", m, books.JPKForm(structure), command, m)
	}
	file, record := current.Paths()
	return markFiled(ctx, r, s, command, file, record, &current.FilingHeader, &current)
}

func init() {
	booksCmd.AddCommand(newBooksJPKV7MCmd())
}

// jpkV7MFiling is JPK_V7M as close and amend confirm it
var jpkV7MFiling = filingKind{
	confirm: func(r *repo.Repo, state *booksState, m books.Month, frozen books.PeriodExport, by string) (*filedRecord, error) {
		return confirmJPKV7MFile(r, state, m, frozen.VAT, by)
	},
	changed: func(state *booksState, m books.Month, before, after books.PeriodExport) bool {
		current, ok := state.ledger.JPKV7MCurrent(m)
		// a month that changed sides of the exemption changes its JPK_V7M even
		// with no rows: none filed before, one now, or the reverse
		return ok && (before.VAT.Exempt != after.VAT.Exempt || jpkV7MChanged(m, before.VAT, after.VAT, current.GTU))
	},
}

// confirmJPKV7MFile checks month m's JPK_V7M file against the figures being
// frozen, by a close or by an amend that changes them, and returns the
// current file's record as filed when it matches, for the commit that freezes
// them. A month without a file aga wrote was filed by hand: nothing to check.
// The comparison uses the GTU codes the file was written with.
func confirmJPKV7MFile(r *repo.Repo, state *booksState, m books.Month, frozen books.VATMonth, by string) (*filedRecord, error) {
	current, ok := state.ledger.JPKV7MCurrent(m)
	if !ok {
		return nil, nil
	}
	file, record := current.Paths()
	if frozen.Exempt && current.IsFiled() {
		// a month that filed a JPK_V7M and is exempt all month now: its
		// korekta to zero is filed by hand (vat_status_side)
		return nil, nil
	}
	if want := state.ledger.JPKStructure(m); current.FileStructure() != want {
		if current.IsFiled() {
			return nil, i18n.Errorf("%s was filed as %s (%s): aga writes no %s over it; whether months filed monthly are filed again as JPK_V7K, as first filings or as korekty, is a question for your accountant (docs/BOOKS.md, Open questions)", m, books.JPKForm(current.FileStructure()), file, books.JPKForm(want))
		}
		return nil, i18n.Errorf("%s was written as %s, but %s is filed as %s now (vat_filing): write its %s with aga books %s %s --replace before closing", file, books.JPKForm(current.FileStructure()), m, books.JPKForm(want), books.JPKForm(want), books.JPKCommand(want), m)
	}
	command := books.JPKCommand(current.FileStructure())
	model := books.JPKV7MModelOf(m, frozen, current.GTU)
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
	declaration, ledger := model.Digests()
	differs := i18n.T("the declaration")
	switch {
	case current.HasPart(books.PartDeclaration) && current.DeclarationDigest != declaration &&
		current.HasPart(books.PartLedger) && current.LedgerDigest != ledger:
		differs = i18n.Sprintf("%s and %s", i18n.T("the declaration"), i18n.T("the ledger"))
	case current.HasPart(books.PartLedger) && current.LedgerDigest != ledger:
		differs = i18n.T("the ledger")
	}
	if current.Status == books.FilingFiled {
		return nil, i18n.Errorf("%s, filed, differs from the books in %s: write its korekta with aga books %s %s and file it first", file, differs, command, m)
	}
	return nil, i18n.Errorf("%s, written on %s, differs from the books in %s: write it again with aga books %s %s --replace and file that one, or, if you filed this one, record it with aga books %s %s --filed and file its korekta", file, current.WrittenOn, differs, command, m, command, m)
}

// jpkV7MChanged reports whether an amendment changes month m's JPK_V7M: what
// the figures of the snapshot before it and of the amended one say differs
func jpkV7MChanged(m books.Month, before, after books.VATMonth, gtu []string) bool {
	bd, bl := books.JPKV7MModelOf(m, before, gtu).Digests()
	ad, al := books.JPKV7MModelOf(m, after, gtu).Digests()
	return bd != ad || bl != al
}

// compareJPKV7M puts the JPK file of another program at path, of the
// month's structure, next to aga's file of the month m, built from model as
// a first file, and prints what differs; it records nothing
func compareJPKV7M(l *books.Ledger, m books.Month, model books.JPKV7MModel, path string, notes []string, s ioStreams, structure string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return i18n.Errorf("read %s: %w", path, err)
	}
	other, err := jpkv7m.ParseFile(data)
	if err != nil {
		return i18n.Wrap(err, "%s: %v", path, err)
	}
	js := jpkStructure(structure)
	if other.Structure != js {
		return i18n.Errorf("%s is a %s, but %s is filed as %s: aga compares a month's file only with another program's file of the same form",
			path, other.Structure.Name(), m, books.JPKForm(structure))
	}
	if other.Year != m.Year() || other.Month != int(m.FirstDay().Time().Month()) {
		return i18n.Errorf("%s is the %s of %04d-%02d, not of %s", path, books.JPKForm(structure), other.Year, other.Month, m)
	}
	taxpayer := books.JPKTaxpayer{}
	if l.Settings.JPK != nil {
		taxpayer = *l.Settings.JPK
	}
	doc, err := jpkv7m.Build(model, jpkv7m.Header{NIP: l.Settings.TaxpayerNIP, Taxpayer: taxpayer, Purpose: jpkv7m.PurposeFirst, Created: jpkNow(), Structure: js},
		l.JPKFirstParts(m))
	if err != nil {
		return err
	}
	ours, err := jpkv7m.Marshal(doc)
	if err != nil {
		return err
	}
	own, err := jpkv7m.ParseFile(ours)
	if err != nil {
		return err
	}
	c := jpkv7m.Compare(own, other)
	for _, n := range notes {
		cli.FprintWarning(s.errOut, n)
	}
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

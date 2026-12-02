package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/kedu"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/xsd"
)

// ePlatnikImport is where a KEDU file goes in eZUS
const ePlatnikImport = "eZUS → ePłatnik → Dokumenty ubezpieczeniowe → Import KEDU"

// booksZUSDRAOptions holds the flags of books zus-dra
type booksZUSDRAOptions struct {
	output     string
	validate   bool
	check      bool
	filed      bool
	replace    bool
	identifier string
	html       bool
	compare    string
}

func newBooksZUSDRACmd() *cobra.Command {
	o := &booksZUSDRAOptions{}
	cmd := &cobra.Command{
		Use:   "zus-dra <YYYY-MM>",
		Short: "Write a month's ZUS DRA as a KEDU file to import in ePłatnik",
		Long: `Write the month's ZUS DRA, the deklaracja rozliczeniowa of a payer who pays
only for themselves, as a KEDU 5.7 file from the books, and keep it in zus/
with a record of what it holds. A wakacje składkowe month adds its two ZUS RCA,
and the first month of a Mały ZUS Plus record its ZUS DRA cz. II. Write it after
the month ends and before you file it; then import it in eZUS (ePłatnik →
Dokumenty ubezpieczeniowe → Import KEDU), or in the Płatnik program, sign it
there and send it, and close the month (aga books period close), which records
it as filed.

When a month's DRA changes after it was filed, it writes the korekta: the
whole DRA again under the next identifier (01, 02, …); period amend records it
as filed. A DRA filed outside aga needs --identifier for its first korekta:
the next number after the last one sent. The settings need the zus block
(pesel, regon, short_name, and id_document when your ZUS registration names
an identity document) and the jpk block's name and birth date.

A file written but not filed is replaced when the books change only with
--replace: the file you imported may be that one. --filed records the current
file as filed now, for a month filed while an earlier one is still open.
--check takes the settings as they are: what the zus or jpk block lacks is a
warning, and the file is built with those fields empty.

--html shows the month's file as its form, as aga view does, recording
nothing, with what the settings lack as warnings; --compare with it marks
every field another program's KEDU file of the month has otherwise.`,
		Example: `  aga books zus-dra 2026-10 --check --output <ZUS_DRA_2026-10.xml>   # look at it first, records nothing
  aga books zus-dra 2026-10 --validate                                 # the file to import
  aga books zus-dra 2026-09 --identifier 02                            # a korekta of a DRA filed outside aga
  aga books zus-dra 2026-10 --html --compare eplatnik.xml -o <dra.html>  # the form, compared with another program's file`,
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

func (o *booksZUSDRAOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "Also write the XML to this file, or with --html the page instead of stdout (never overwritten)")
	cmd.Flags().BoolVar(&o.validate, "validate", false, "Check the XML against the KEDU 5.7 schema with xmllint")
	cmd.Flags().BoolVar(&o.check, "check", false, "Build and validate the file without recording it in the books")
	cmd.Flags().BoolVar(&o.filed, "filed", false, "Record the month's current file as filed")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Replace or remove a file written but not filed that differs from the books")
	cmd.Flags().StringVar(&o.identifier, "identifier", "", "The identifier (01 to 39) of a korekta whose number aga cannot count: the next after the last one sent")
	cmd.Flags().BoolVar(&o.html, "html", false, "Show the month's file as its form in HTML, recording nothing")
	cmd.Flags().StringVar(&o.compare, "compare", "", "With --html: another program's KEDU file of the month, each field that differs marked")
}

// zusDRAFile is what a run of books zus-dra would write for a month
type zusDRAFile struct {
	model   books.ZUSDRAModel
	content books.ZUSDRAContent
	header  kedu.Header
}

// sameAs reports whether rec, a candidate, is the file f would write
func (f zusDRAFile) sameAs(rec books.ZUSDRARecord) bool {
	return rec.Matches(f.model) && rec.HeaderDigest == f.header.Digest() && slices.Equal(rec.Documents, f.content.Documents(f.model))
}

func (o *booksZUSDRAOptions) run(ctx context.Context, r *repo.Repo, month string, s ioStreams) error {
	m, err := books.ParseMonth(month)
	if err != nil {
		return err
	}
	switch {
	case o.html && (o.check || o.filed || o.replace):
		return i18n.Errorf("--html shows the month's file and records nothing: it goes with neither --check, --filed nor --replace")
	case o.compare != "" && !o.html:
		return i18n.Errorf("--compare goes with --html: aga books zus-dra %s --html --compare %s", m, o.compare)
	}
	if err := freeOutput(o.output); err != nil {
		return err
	}
	if o.output != "" {
		if err := outputOutsideBooks(r, o.output); err != nil {
			return err
		}
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if o.filed {
		return markZUSDRAFiled(ctx, r, state, m, s)
	}
	if !m.Before(booksToday().Month()) {
		return i18n.Errorf("%s has not ended yet; its DRA is written after it ends", m)
	}
	l := state.ledger
	if l.Settings == nil {
		return i18n.Errorf("settings are missing")
	}
	gaps := l.Settings.ZUSDRAGaps()
	if !o.check && !o.html {
		if err := gaps.Err(); err != nil {
			return err
		}
	}
	blockers := l.ZUSDRABlockers(m)
	records, err := closeBlockers(r, state, m)
	if err != nil {
		return err
	}
	if blockers = append(blockers, records...); len(blockers) > 0 {
		return i18n.Errorf("the DRA of %s cannot be written yet:\n  %s", m, strings.Join(blockers, "\n  "))
	}
	var notes []string
	for _, w := range zusDRAWarnings(*l.Settings, gaps) {
		notes = append(notes, w.String())
	}
	if o.html {
		return o.preview(ctx, r, l, m, notes, s)
	}
	f, err := zusDRAFileOf(l, m, o.identifier)
	if err != nil {
		return err
	}
	printNotes(notes, s)

	// a candidate first: the file imported may be that one
	current, hasCandidate := l.ZUSDRACurrent(m)
	hasCandidate = hasCandidate && !current.IsFiled()
	if hasCandidate {
		file, record := books.ZUSDRAPaths(m, current.Version)
		switch {
		case !f.content.Nothing && f.sameAs(current):
			return o.rerun(ctx, r, file, current, s)
		case o.check:
		case !o.replace && f.content.Nothing:
			return i18n.Errorf("%s, written on %s, is not needed any more: the DRA of %s is as filed. If you filed it, record that first: aga books zus-dra %s --filed, and this command then writes its korekta. If you did not, remove it with --replace", file, current.WrittenOn, m, m)
		case !o.replace:
			return i18n.Errorf("%s, written on %s, differs from the books now. If you filed it, record that first: aga books zus-dra %s --filed, and this command then writes its korekta. If you did not, run again with --replace", file, current.WrittenOn, m)
		case f.content.Nothing:
			err := recordBooksChange(ctx, r, s, booksChange{
				subject: commitf("zus-dra %s v%d removed", m, current.Version),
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
			fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ removed %s, which was not filed: the DRA of %s is as filed\n", file, m)))
			return nil
		}
	}
	if f.content.Nothing {
		if last, ok := books.LastFiled(l.ZUSDRA[m], nil); ok {
			file, _ := books.ZUSDRAPaths(m, last.Version)
			i18n.Fprintf(s.out, "%s is filed and says what the books say; nothing to correct\n", file)
		} else {
			i18n.Fprintf(s.out, "the DRA of %s was filed as its closed figures show it; nothing to correct\n", m)
		}
		return nil
	}

	build := kedu.Build
	if o.check {
		build = kedu.BuildPreview
	}
	doc, err := build(kedu.File{Model: f.model, Content: f.content, Day: booksToday(), Version: version}, f.header)
	if err != nil {
		return err
	}
	data, err := kedu.Marshal(doc)
	if err != nil {
		return err
	}
	if o.validate || o.check {
		if err := xsd.Validate(ctx, data, kedu.Schema); err != nil {
			return err
		}
	}

	v := l.ZUSDRANextVersion(m)
	file, record := books.ZUSDRAPaths(m, v)
	summary := f.summary()
	if o.check {
		name := filepath.Base(file)
		if o.output != "" {
			if err := writeNewFile(o.output, data); err != nil {
				return err
			}
			name = o.output
		}
		fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ %s: %s, valid against the %s schema (not recorded)\n", name, summary, kedu.Schema.Name)))
		return nil
	}

	header := books.FilingHeader{Schema: books.SchemaZUSDRA, Period: m, Version: v, Status: books.FilingGenerated,
		WrittenOn: booksToday(), SHA256: ksef.SHA256Hex(data), InputsHash: l.InputsHash}
	rec := l.ZUSDRARecordFor(m, f.model, f.content, header, f.header.Digest())
	if err := writeFiling(ctx, r, s, commitf("zus-dra %s v%d", m, v), file, data, record, rec); err != nil {
		return err
	}
	if o.output != "" {
		if err := writeNewFile(o.output, data); err != nil {
			return err
		}
	}
	i18n.Fprintf(s.out, "  %s: %s\n", cli.PainterFor(s.out).Strong(file), summary)
	if o.validate {
		i18n.Fprintf(s.out, "  valid against the %s schema\n", kedu.Schema.Name)
	}
	if f.content.DRA && f.content.DRAIdentifier == "01" {
		i18n.Fprintf(s.out, "  import it by %s in %s (or in the Płatnik program), sign it there and send it\n", m.Next().Day(20), ePlatnikImport)
	} else {
		i18n.Fprintf(s.out, "  import it in %s (or in the Płatnik program), sign it there and send it\n", ePlatnikImport)
	}
	switch {
	case l.IsClosed(m):
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period amend %s --reason \"DRA korekta filed\", or aga books zus-dra %s --filed when the books have nothing else to amend\n", m, m))
	case len(l.Open) > 0 && l.Open[0].Before(m):
		fprintProse(s.out, i18n.Sprintf("  %s is still open, so %s cannot close yet: after filing, record it with aga books zus-dra %s --filed\n", l.Open[0], m, m))
	case !slices.Contains(l.Open, m):
		// the month before the books: never closed
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books zus-dra %s --filed\n", m))
	default:
		fprintProse(s.out, i18n.Sprintf("  after filing it: aga books period close %s\n", m))
	}
	return nil
}

// zusDRAFileOf works out the file month m's DRA needs now: its model from
// the month's ZUS figures, what the file holds and the payer
func zusDRAFileOf(l *books.Ledger, m books.Month, identifier string) (zusDRAFile, error) {
	z, _ := l.ExpectedZUS(m)
	model, err := l.ZUSDRAModel(m, z)
	if err != nil {
		return zusDRAFile{}, err
	}
	content, err := l.ZUSDRAContent(m, model, identifier)
	if err != nil {
		return zusDRAFile{}, err
	}
	h := kedu.Header{NIP: l.Settings.TaxpayerNIP}
	// a preview takes settings without a zus or jpk block; the file kept in
	// the books has refused them before
	if l.Settings.ZUS != nil {
		h.Payer = *l.Settings.ZUS
	}
	if l.Settings.JPK != nil {
		h.Taxpayer = *l.Settings.JPK
	}
	return zusDRAFile{model: model, content: content, header: h}, nil
}

// preview shows month m's file as its form (--html), recording nothing: the
// candidate when it is what the books would write, the last filed file when
// nothing is to be corrected, else what the command would write now, with a
// note on the page saying which. A korekta whose identifier aga cannot count
// is shown with that box empty, and a month filed by hand with its figures as
// the books close them
func (o *booksZUSDRAOptions) preview(ctx context.Context, r *repo.Repo, l *books.Ledger, m books.Month, notes []string, s ioStreams) error {
	f, err := zusDRAFileOf(l, m, o.identifier)
	var need *books.IdentifierNeededError
	if errors.As(err, &need) {
		f, err = zusDRAFileOf(l, m, "39")
		f.content.DRAIdentifier, f.content.Cz2Identifier = clearIf(f.content.DRAIdentifier), clearIf(f.content.Cz2Identifier)
		notes = append(notes, i18n.Sprintf("aga does not know the identifier of %s's korekta, the next after the last one sent: its box is empty; --identifier gives it", m))
	}
	if err != nil {
		return err
	}
	current, written := l.ZUSDRACurrent(m)
	var file string
	var data []byte
	switch {
	case written && !current.IsFiled() && !f.content.Nothing && f.sameAs(current):
		file, _ = books.ZUSDRAPaths(m, current.Version)
		notes = append(notes, i18n.Sprintf("%s, written on %s and not filed, is what the books would write", file, current.WrittenOn))
		if data, err = r.ReadFile(file); err != nil {
			return err
		}
	case f.content.Nothing:
		if last, ok := books.LastFiled(l.ZUSDRA[m], nil); ok {
			file, _ = books.ZUSDRAPaths(m, last.Version)
			notes = append(notes, i18n.Sprintf("%s is filed and says what the books say", file))
			if data, err = r.ReadFile(file); err != nil {
				return err
			}
			break
		}
		f.content = books.ZUSDRAContent{DRA: true, Cz2: f.model.SmallPlus != nil}
		file, _ = books.ZUSDRAPaths(m, 1)
		notes = append(notes, i18n.Sprintf("aga has no file of %s, filed as its closed figures show it: the page shows those figures, the identifier left empty", m))
		if data, err = previewXML(f); err != nil {
			return err
		}
	default:
		file, _ = books.ZUSDRAPaths(m, l.ZUSDRANextVersion(m))
		if written && !current.IsFiled() {
			old, _ := books.ZUSDRAPaths(m, current.Version)
			notes = append(notes, i18n.Sprintf("%s, written on %s, differs from the books: the page shows what --replace would write", old, current.WrittenOn))
		}
		if data, err = previewXML(f); err != nil {
			return err
		}
	}
	switch {
	case !o.validate:
		notes = append(notes, i18n.Sprintf("not checked against the %s schema: add --validate", kedu.Schema.Name))
	default:
		if err := xsd.Validate(ctx, data, kedu.Schema); err != nil {
			notes = append(notes, i18n.Sprintf("not valid against the %s schema: %v", kedu.Schema.Name, err))
		} else {
			notes = append(notes, i18n.Sprintf("valid against the %s schema", kedu.Schema.Name))
		}
	}
	return showForm(file, data, o.compare, notes, o.output, s)
}

// clearIf is "" for the identifier a preview borrowed to build a korekta
// whose own aga cannot count
func clearIf(id string) string {
	if id == "39" {
		return ""
	}
	return id
}

// previewXML is the KEDU file f, built with whatever payer data there is
func previewXML(f zusDRAFile) ([]byte, error) {
	doc, err := kedu.BuildPreview(kedu.File{Model: f.model, Content: f.content, Day: booksToday(), Version: version}, f.header)
	if err != nil {
		return nil, err
	}
	return kedu.Marshal(doc)
}

// zusDRAWarnings are what a KEDU file built from settings s lacks: the gaps a
// preview takes the identity with (none for the file kept in the books, which
// refused them), and the identity document ePłatnik may compare with the
// registration
func zusDRAWarnings(s books.Settings, gaps books.ZUSDRAGaps) []i18n.Msg {
	out := gaps.Warnings()
	if s.ZUS != nil && s.ZUS.IDDocument == nil {
		out = append(out, i18n.M("no id_document: if your ZUS registration names an identity document, ePłatnik drafts a ZUS ZIPA when it imports this file"))
	}
	return out
}

// identifierText is a DRA's identifier as the form writes it: 01 10 2026
func identifierText(number string, m books.Month) string {
	return fmt.Sprintf("%s %s %d", number, m.String()[5:], m.Year())
}

// summary says what the file holds and what to pay
func (f zusDRAFile) summary() string {
	c, d := f.content, f.model
	var parts []string
	if c.DRA {
		parts = append(parts, i18n.Sprintf("DRA %s", identifierText(c.DRAIdentifier, d.Period)))
		if d.Holiday != nil {
			parts = append(parts, i18n.Sprintf("2 RCA (wakacje składkowe)"))
		}
		if c.CancelHoliday != "" {
			parts = append(parts, i18n.Sprintf("an RCA cancelling code %s", c.CancelHoliday))
		}
	}
	if c.Cz2 {
		parts = append(parts, i18n.Sprintf("DRA cz. II %s for %d", c.Cz2Identifier, d.SmallPlus.Year+1))
	}
	out := strings.Join(parts, ", ")
	if !c.DRA {
		return out
	}
	health := d.Health.StringFixed(2)
	if s := d.Settlement; s != nil && s.TopUp.IsPositive() {
		health = i18n.Sprintf("%s with the rozliczenie roczne %s", health, s.TopUp.StringFixed(2))
	}
	return i18n.Sprintf("%s; to pay %s: social %s, health %s, Fundusz Pracy %s", out, d.Due().StringFixed(2),
		d.Insured.Total().StringFixed(2), health, d.LabourFund.StringFixed(2))
}

// rerun names the candidate as the file to import: its bytes, checked, and
// validated when asked
func (o *booksZUSDRAOptions) rerun(ctx context.Context, r *repo.Repo, file string, rec books.ZUSDRARecord, s ioStreams) error {
	if err := checkCandidate(ctx, r, file, rec.SHA256, kedu.Schema, o.validate || o.check, o.output); err != nil {
		return err
	}
	i18n.Fprintf(s.out, "%s (written on %s) is up to date; import it in %s\n", file, rec.WrittenOn, ePlatnikImport)
	if o.validate || o.check {
		i18n.Fprintf(s.out, "  valid against the %s schema\n", kedu.Schema.Name)
	}
	return nil
}

// markZUSDRAFiled records month m's current KEDU file as filed (--filed):
// the file aga wrote, unchanged
func markZUSDRAFiled(ctx context.Context, r *repo.Repo, state *booksState, m books.Month, s ioStreams) error {
	current, ok := state.ledger.ZUSDRACurrent(m)
	if !ok || current.IsFiled() {
		return i18n.Errorf("%s has no DRA file waiting to be filed; write one with aga books zus-dra %s", m, m)
	}
	file, record := books.ZUSDRAPaths(m, current.Version)
	return markFiled(ctx, r, s, "zus-dra", file, record, &current.FilingHeader, &current)
}

func init() {
	booksCmd.AddCommand(newBooksZUSDRACmd())
}

// zusDRAFiling is the ZUS DRA as close and amend confirm it
var zusDRAFiling = filingKind{
	confirm: func(r *repo.Repo, state *booksState, m books.Month, frozen books.PeriodExport, by string) (*filedRecord, error) {
		return confirmZUSDRAFile(r, state, m, frozen.ZUS, by)
	},
	changed: func(state *booksState, m books.Month, before, after books.PeriodExport) bool {
		if _, ok := state.ledger.ZUSDRACurrent(m); !ok {
			return false
		}
		b, errBefore := state.ledger.ZUSDRAModel(m, before.ZUS)
		a, errAfter := state.ledger.ZUSDRAModel(m, after.ZUS)
		// a model aga cannot build is confirm's to report
		return errBefore != nil || errAfter != nil || b.Digest() != a.Digest()
	},
}

// confirmZUSDRAFile checks month m's KEDU file against the ZUS figures being
// frozen, by a close or by an amend that changes them, and returns the
// current file's record as filed when it says what they say. A month without
// a file aga wrote was filed by hand: nothing to check.
func confirmZUSDRAFile(r *repo.Repo, state *booksState, m books.Month, frozen books.ZUSMonth, by string) (*filedRecord, error) {
	current, ok := state.ledger.ZUSDRACurrent(m)
	if !ok {
		return nil, nil
	}
	file, record := books.ZUSDRAPaths(m, current.Version)
	model, err := state.ledger.ZUSDRAModel(m, frozen)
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
		return nil, i18n.Errorf("%s, filed, differs from the books: write its korekta with aga books zus-dra %s and file it first", file, m)
	}
	return nil, i18n.Errorf("%s, written on %s, differs from the books: write it again with aga books zus-dra %s --replace and file that one, or, if you filed this one, record it with aga books zus-dra %s --filed and file its korekta", file, current.WrittenOn, m, m)
}

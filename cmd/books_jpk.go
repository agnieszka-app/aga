package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/jpkewp"
	"github.com/agnieszka-app/aga/internal/xsd"
)

// jpkNow is the time written as DataWytworzeniaJPK; tests replace it
var jpkNow = time.Now

// booksJPKEWPOptions holds the flags of books jpk-ewp
type booksJPKEWPOptions struct {
	output     string
	correction bool
	validate   bool
	check      bool
	compare    string
}

func newBooksJPKEWPCmd() *cobra.Command {
	o := &booksJPKEWPOptions{}
	cmd := &cobra.Command{
		Use:   "jpk-ewp <year>",
		Short: "Write the year's revenue register as JPK_EWP XML",
		Long: `Write the revenue register (ewidencja przychodów) of a year as JPK_EWP(4), the
XML file you send once a year by the PIT-28 deadline, and upload it in Klient
JPK WEB. Every month of the year in the books must be closed, the jpk block of
settings.json must name you (first_name, surname, birth_date, tax_office_code),
and books that took over a register kept elsewhere in that year are refused:
aga has no lines of it.

The file is kept in the books (jpk/<year>/JPK_EWP_<year>.xml) and committed:
writing it means sending it, so run the command when you send the file, and
look at it first with --check, which records nothing. When the register of a
year already written changes, the next run writes a correction
(JPK_EWP_<year>.v2.xml, CelZlozenia 2). --correction marks a year first sent
from outside aga.

Not final: MF publishes the structure of JPK_EWP(4) but no official instructions
on how the register becomes its rows; aga's mapping is its own reading (see
docs/BOOKS.md). Check the file before filing.

--compare puts another program's JPK_EWP of the year next to aga's rows, for
books kept next to that program through the whole year: each row that differs
is listed, matched on the document number and the rate. It records nothing and
needs neither the jpk block nor xmllint; it ends without an error, as
differences are a result.`,
		Example: `  aga books jpk-ewp 2026 --check -o JPK_EWP_2026.xml   # look at it first
  aga books jpk-ewp 2026 --validate                     # when you send it
  aga books jpk-ewp 2026 --compare other.xml            # another program's file, records nothing`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		year, err := strconv.Atoi(args[0])
		if err != nil || len(args[0]) != 4 {
			return i18n.Errorf("invalid year %q: use YYYY", args[0])
		}
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			return o.run(ctx, r, year, s)
		})(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksJPKEWPOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "Also write a copy of the file here")
	cmd.Flags().BoolVar(&o.correction, "correction", false, "The year was first sent from outside aga: this file replaces it (CelZlozenia 2)")
	cmd.Flags().BoolVar(&o.validate, "validate", false, "Check the XML against the JPK_EWP(4) schema with xmllint")
	cmd.Flags().BoolVar(&o.check, "check", false, "Build and validate the file without recording it in the books")
	cmd.Flags().StringVar(&o.compare, "compare", "", "Another program's JPK_EWP of the year: each row that differs is listed; records nothing")
}

func (o *booksJPKEWPOptions) run(ctx context.Context, r *repo.Repo, year int, s ioStreams) error {
	if year < books.JPKEWPFirstYear {
		return i18n.Errorf("JPK_EWP(4) covers the years from %d", books.JPKEWPFirstYear)
	}
	if o.compare != "" && (o.check || o.validate || o.correction || o.output != "") {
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
	l := state.ledger
	if l.Settings != nil && o.compare == "" {
		// a comparison puts the rows side by side: the header waits
		if err := l.Settings.JPK.Check(true); err != nil {
			return err
		}
	}
	if err := l.JPKYearReady(year); err != nil {
		return err
	}
	rows, warnings, err := l.EWPRowsOf(year)
	if err != nil {
		return err
	}
	if o.compare != "" {
		for _, w := range warnings {
			cli.FprintWarning(s.errOut, w)
		}
		return compareJPKEWP(rows, year, o.compare, s)
	}

	version, purpose := 1, books.JPKPurposeFirst
	if o.correction {
		purpose = books.JPKPurposeCorrection
	}
	filed, written := l.JPKFiled[year]
	if written {
		purpose = books.JPKPurposeCorrection
		version = filed.Record.Version + 1
		if !o.check {
			changes, err := l.EWPChanges(year)
			if err != nil {
				return err
			}
			if len(changes) == 0 {
				last, _ := books.JPKEWPPaths(year, filed.Record.Version)
				return i18n.Errorf("nothing changed since %s (v%d); file that one", last, filed.Record.Version)
			}
		}
	}
	doc, err := jpkewp.Build(rows, jpkewp.Header{Year: year, NIP: l.Settings.TaxpayerNIP, Taxpayer: *l.Settings.JPK, Purpose: purpose, Created: jpkNow().Truncate(time.Second)})
	if err != nil {
		return err
	}
	data, err := jpkewp.Marshal(doc)
	if err != nil {
		return err
	}
	if o.validate || o.check {
		if err := xsd.Validate(ctx, data, jpkewp.Schema); err != nil {
			return err
		}
	}
	for _, w := range warnings {
		i18n.Fprintf(s.out, "⚠️  %s\n", w)
	}

	file, record := books.JPKEWPPaths(year, version)
	if o.check {
		name := filepath.Base(file)
		if o.output != "" {
			if err := writeNewFile(o.output, data); err != nil {
				return err
			}
			name = o.output
		}
		fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ %s: %d rows, revenue %s PLN, valid against the JPK_EWP(4) schema (not recorded)\n", name, doc.Ctrl.LiczbaWierszy, doc.Ctrl.SumaPrzychodow)))
		return nil
	}

	rec := books.JPKEWPRecord{Schema: books.SchemaJPKEWP, Year: year, Version: version, Purpose: purpose,
		WrittenOn: booksToday(), Rows: doc.Ctrl.LiczbaWierszy, Total: books.NewMoney(decimal.RequireFromString(doc.Ctrl.SumaPrzychodow))}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("jpk-ewp %d v%d", year, version),
		write: func() error {
			if err := r.EnsureAttribute(repo.JPKAttribute); err != nil {
				return err
			}
			if err := r.WriteOnce(file, data); err != nil {
				return err
			}
			return writeDocument(r, record, rec, nil)
		},
	})
	if err != nil {
		return err
	}
	if o.output != "" {
		if err := writeNewFile(o.output, data); err != nil {
			return err
		}
	}
	i18n.Fprintf(s.out, "  %s: %d rows, revenue %s PLN\n", cli.PainterFor(s.out).Strong(file), doc.Ctrl.LiczbaWierszy, doc.Ctrl.SumaPrzychodow)
	if purpose == books.JPKPurposeCorrection {
		i18n.Fprintf(s.out, "  a correction (CelZlozenia 2)\n")
	}
	if o.validate {
		i18n.Fprintf(s.out, "  valid against the JPK_EWP(4) schema\n")
	}
	i18n.Fprintf(s.out, "  file it in Klient JPK WEB by %s\n", books.NewDate(year+1, time.April, 30))
	i18n.Fprintf(s.out, "  not final: MF gives no official instructions for the rows; check the file before filing\n")
	return nil
}

func init() {
	booksCmd.AddCommand(newBooksJPKEWPCmd())
}

// compareJPKEWP puts the JPK_EWP of another program at path next to aga's
// rows of year and prints what differs; it records nothing
func compareJPKEWP(rows []books.EWPRow, year int, path string, s ioStreams) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return i18n.Errorf("read %s: %w", path, err)
	}
	other, err := jpkewp.ParseFile(data)
	if err != nil {
		return i18n.Wrap(err, "%s: %v", path, err)
	}
	if other.Year != year {
		return i18n.Errorf("%s is the JPK_EWP of %d, not of %d", path, other.Year, year)
	}
	c := jpkewp.Compare(rows, other.Rows)
	p := cli.PainterFor(s.out)
	fmt.Fprintln(s.out, p.Labeled(c.Summary(year)))
	for _, line := range c.Lines() {
		text := "  " + line.Text
		if line.Written {
			text = p.Dim(text)
		}
		fmt.Fprintln(s.out, text)
	}
	return nil
}

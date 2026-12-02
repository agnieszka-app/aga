package cmd

import (
	"context"
	"strconv"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// --- books register ---

// booksRegisterOptions holds the flags of books register
type booksRegisterOptions struct {
	json      bool
	entryDate string
}

func newBooksRegisterCmd() *cobra.Command {
	o := &booksRegisterOptions{}
	cmd := &cobra.Command{
		Use:   "register [YYYY | YYYY-MM]",
		Short: "Show the revenue register (ewidencja przychodów) of a year or a month",
		Long: `Show the ewidencja przychodów of ryczałt month by month: its lines, each
month's total per rate and the revenue of the year to date. Without an
argument, the year of the latest month in the books is shown. With a month,
only that month is shown; its year-to-date total still counts the months
before it. --json prints the register/v1 export
(schemas/register.v1.json) for transformers, such as a script that renders it
for printing.

Entry dates are the dates aga booked each line: the import date of an
invoice. --entry-date revenue prints the revenue date instead, as other
bookkeeping programs do; the books themselves do not change.

The year the books start in also shows the last lp and the revenue kept by
the earlier bookkeeping. This is the ryczałt register only; the KPiR (księga
przychodów i rozchodów) of other tax forms is not supported yet.`,
		Example: `  aga books register
  aga books register 2026 --json > register-2026.json
  aga books register 2026-09 --json --entry-date revenue`,
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		var which string
		if len(args) == 1 {
			which = args[0]
		}
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			return o.run(r, which, s)
		})(c, args)
	}
	cmd.Flags().BoolVarP(&o.json, "json", "j", false, "Print the register/v1 JSON export")
	cmd.Flags().StringVar(&o.entryDate, "entry-date", books.EntryDateImport, "Entry date to print: import (when aga booked the line) or revenue (the revenue date)")
	return cmd
}

func (o *booksRegisterOptions) run(r *repo.Repo, which string, s ioStreams) error {
	if o.entryDate == "" {
		o.entryDate = books.EntryDateImport
	}
	if o.entryDate != books.EntryDateImport && o.entryDate != books.EntryDateRevenue {
		return i18n.Errorf("--entry-date %q: use import or revenue", o.entryDate)
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	export, err := registerExport(state.ledger, which, o.entryDate)
	if err != nil {
		return err
	}
	if o.json {
		data, err := books.MarshalRegister(export)
		if err != nil {
			return err
		}
		err = cli.FwriteJSON(s.out, data)
		return err
	}
	books.WriteRegister(s.out, export)
	return nil
}

// registerExport exports a month (YYYY-MM), a year (YYYY) or, when which is
// empty, the year of the latest month in the books
func registerExport(l *books.Ledger, which, entryDates string) (books.RegisterExport, error) {
	switch {
	case which == "":
		var latest books.Month
		if len(l.Open) > 0 {
			latest = l.Open[len(l.Open)-1]
		} else if len(l.Closed) > 0 {
			latest = l.Closed[len(l.Closed)-1].Month
		} else {
			return books.RegisterExport{}, i18n.Errorf("no open month yet; import an invoice first")
		}
		return l.RegisterYear(latest.Year(), entryDates), nil
	case len(which) == 4:
		year, err := strconv.Atoi(which)
		if err != nil || year < 1 {
			return books.RegisterExport{}, i18n.Errorf("invalid year %q: use YYYY", which)
		}
		return l.RegisterYear(year, entryDates), nil
	}
	m, err := books.ParseMonth(which)
	if err != nil {
		return books.RegisterExport{}, err
	}
	return l.RegisterMonthExport(m, entryDates)
}

func init() {
	booksCmd.AddCommand(newBooksRegisterCmd())
}

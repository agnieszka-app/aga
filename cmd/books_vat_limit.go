package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// --- books vat-limit ---

// booksVATLimitOptions holds the argument and flags of books vat-limit
type booksVATLimitOptions struct {
	year string
	json bool
}

func newBooksVATLimitCmd() *cobra.Command {
	o := &booksVATLimitOptions{}
	cmd := &cobra.Command{
		Use:   "vat-limit [YEAR]",
		Short: "Show the year's sales toward the art. 113 VAT exemption limit",
		Long: `Show what the art. 113 limit counts in a year (this year by default): each
sale to a Polish business, exempt or taxed, net in PLN on the day its services
end, a correction of a mistake on that day and one of a later cause on its own,
and with books started that year the sales before them; the running total, the
limit (prorated in the year a business starts) and what is left. Services taxed
abroad (np I, np II) do not count. It reads the books, which hold what you
recorded; it is not the daily sales record of art. 109 ust. 1.`,
		Example: `  aga books vat-limit
  aga books vat-limit 2026 --json`,
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 1 {
			o.year = args[0]
		}
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksVATLimitOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&o.json, "json", false, "Print it as JSON")
}

func init() {
	booksCmd.AddCommand(newBooksVATLimitCmd())
}

// vatLimitEntry is one line of books vat-limit: an entry and the total after it
type vatLimitEntry struct {
	books.LimitEntry
	Total books.Money `json:"total"`
}

// vatLimitReport is books vat-limit --json
type vatLimitReport struct {
	Year          int               `json:"year"`
	Limit         books.Money       `json:"limit"`
	BusinessStart *books.Date       `json:"business_start,omitempty"`
	Entries       []vatLimitEntry   `json:"entries"`
	Count         books.Money       `json:"count"`
	Left          books.Money       `json:"left"`
	Status        []books.VATStatus `json:"status"`
}

func (o *booksVATLimitOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	year := booksToday().Time().Year()
	if o.year != "" {
		y, err := strconv.Atoi(o.year)
		if err != nil || y < 2000 || y > 2100 {
			return i18n.Errorf("invalid year %q", o.year)
		}
		year = y
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	l := state.ledger
	rep := vatLimitReport{Year: year, Limit: books.NewMoney(l.YearLimit(year)), BusinessStart: l.BusinessStartIn(year), Entries: []vatLimitEntry{}, Status: []books.VATStatus{}}
	total := books.NewMoney(rep.Count.Decimal)
	for _, e := range l.LimitEntries(year) {
		total = books.NewMoney(total.Add(e.Net.Decimal))
		rep.Entries = append(rep.Entries, vatLimitEntry{LimitEntry: e, Total: total})
	}
	rep.Count = total
	rep.Left = books.NewMoney(rep.Limit.Sub(total.Decimal))
	for _, v := range l.VATStatuses {
		if v.From.Time().Year() <= year {
			rep.Status = append(rep.Status, v)
		}
	}
	if o.json {
		data, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		return cli.FwriteJSON(s.out, append(data, '\n'))
	}

	provision := "ust. 1"
	if rep.BusinessStart != nil {
		provision = i18n.Sprintf("ust. 9, prorated from %s", rep.BusinessStart)
	}
	i18n.Fprintf(s.out, "VAT exemption limit %d (art. 113 %s): %s PLN\n", year, provision, rep.Limit.StringFixed(2))
	day := l.StatusOn(books.NewDate(year, 12, 31))
	if today := booksToday(); today.Time().Year() == year {
		day = l.StatusOn(today)
	}
	switch {
	case day.Record == nil:
		i18n.Fprintf(s.out, "VAT status: active (no VAT status recorded)\n")
	case day.Exempt:
		i18n.Fprintf(s.out, "VAT status: exempt from %s\n", day.Record.From)
	default:
		i18n.Fprintf(s.out, "VAT status: active from %s (%s)\n", day.Record.From, day.Record.Cause)
	}
	if len(rep.Entries) == 0 {
		i18n.Fprintf(s.out, "No sales to Polish businesses in %d.\n", year)
	}
	for _, e := range rep.Entries {
		what := e.Invoice
		switch {
		case e.Invoice == "" && e.Correction == "":
			what = i18n.T("before the books")
		case e.Correction != "":
			what = e.Correction + " → " + e.Invoice
		case e.Exempt:
			what = i18n.Sprintf("%s, exempt", e.Invoice)
		}
		fmt.Fprintf(s.out, "  %s  %-32s %12s %12s\n", e.Day, what, e.Net.StringFixed(2), e.Total.StringFixed(2))
	}
	if rep.Left.IsNegative() {
		i18n.Fprintf(s.out, "Over the limit by %s PLN\n", rep.Left.Neg().StringFixed(2))
	} else {
		i18n.Fprintf(s.out, "Left: %s PLN\n", rep.Left.StringFixed(2))
	}
	return nil
}

package cmd

import (
	"context"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// booksPITMethodOptions holds the arguments and flags of books pit-method
type booksPITMethodOptions struct {
	year     string
	method   string
	boundary string
	reason   string
}

func newBooksPITMethodCmd() *cobra.Command {
	o := &booksPITMethodOptions{}
	cmd := &cobra.Command{
		Use:   "pit-method <YYYY> --method accrual|cash",
		Short: "Record the PIT method from a year on: accrual or kasowy PIT",
		Long: `Record how revenue is counted from a year on, until the next record: accrual,
at the end of the service period (the method without any record), or cash,
kasowy PIT (art. 14c ustawy o PIT): each payment is revenue on its own date,
and what is still unpaid two years after the invoice was issued is revenue
then. An invoice follows the method of the year it was issued in.

--boundary is for the invoices of a cash year whose service ended in an
earlier accrual year: keep-accrual (the default) leaves them revenue at the
end of the service, issue-year makes them revenue when paid. One invoice can
differ: books set-pit.

Kasowy PIT is chosen by an oświadczenie to the tax office by 20 February (or
the 20th of the month after the business starts) and needs last year's
revenue up to 2 000 000 zł (1 000 000 zł for 2025); aga checks neither.`,
		Example: `  aga books pit-method 2026 --method cash
  aga books pit-method 2026 --method cash --boundary issue-year --reason "agreed with the accountant"
  aga books pit-method 2027 --method accrual`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.year = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksPITMethodCmd())
}

func (o *booksPITMethodOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.method, "method", "", "accrual or cash (kasowy PIT)")
	cmd.MarkFlagRequired("method")
	cmd.Flags().StringVar(&o.boundary, "boundary", "", "With cash: keep-accrual or issue-year, for invoices whose service ended in an earlier accrual year")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why a recorded method is changed (required then)")
}

// pitMethodRecord builds the record of year from the flag values
func pitMethodRecord(year int, method, boundary, reason string) (books.PITMethod, error) {
	doc := books.PITMethod{Schema: books.SchemaPITMethod, Year: year, Method: strings.TrimSpace(method),
		Boundary: strings.ReplaceAll(strings.TrimSpace(boundary), "-", "_"), RecordedOn: booksToday(), Reason: strings.TrimSpace(reason)}
	if probs := doc.Validate(); len(probs) > 0 {
		return doc, problemsError(probs)
	}
	return doc, nil
}

func (o *booksPITMethodOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	year, err := strconv.Atoi(o.year)
	if err != nil {
		return i18n.Errorf("invalid year %q", o.year)
	}
	doc, err := pitMethodRecord(year, o.method, o.boundary, o.reason)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if existing, ok := state.ledger.PITMethods[year]; ok {
		if existing.Method == doc.Method && existing.Boundary == doc.Boundary {
			i18n.Fprintf(s.out, "%d already has PIT method %s\n", year, doc.Method)
			return nil
		}
		if doc.Reason == "" {
			return i18n.Errorf("%d already has PIT method %s; to change it add --reason", year, existing.Method)
		}
	}
	subject := commitf("pit-method %d %s", year, doc.Method)
	if doc.Boundary != "" {
		subject = commitf("pit-method %d %s %s", year, doc.Method, doc.Boundary)
	}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		reason:  doc.Reason,
		write: func() error {
			if err := writeDocument(r, books.PITMethodPath(year), doc, nil); err != nil {
				return err
			}
			// payments change between revenue and exchange differences
			_, err := refreshFXDifferences(r)
			return err
		},
	})
	if err != nil {
		return err
	}
	var closed []string
	for _, c := range state.ledger.Closed {
		if c.Month.Year() >= year {
			closed = append(closed, c.Month.String())
		}
	}
	if len(closed) > 0 {
		i18n.Fprintf(s.out, "closed months from %d (%s) may change: aga will ask how to correct them (books correct)\n", year, strings.Join(closed, ", "))
	}
	if doc.Method == books.PITCash {
		i18n.Fprintf(s.out, "Kasowy PIT needs an oświadczenie to the tax office by 20 February %d (or the 20th of the month after the business starts) and last year's revenue up to %s; aga checks neither.\n",
			year, cashLimit(year))
	}
	return nil
}

// cashLimit is the previous year's revenue up to which kasowy PIT may be
// chosen for year (art. 14c ust. 1 pkt 1)
func cashLimit(year int) string {
	if year < 2026 {
		return "1 000 000 zł"
	}
	return "2 000 000 zł"
}

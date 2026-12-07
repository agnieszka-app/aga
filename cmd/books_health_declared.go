package cmd

import (
	"context"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// booksHealthDeclaredOptions holds the arguments and flags of books
// health-declared
type booksHealthDeclaredOptions struct {
	year   string
	amount string
	reason string
}

func newBooksHealthDeclaredCmd() *cobra.Command {
	o := &booksHealthDeclaredOptions{}
	cmd := &cobra.Command{
		Use:   "health-declared <YYYY> <amount>",
		Short: "Record the health contributions declared for the year before the books",
		Long: `Record the health contributions (składki zdrowotne) declared for the whole
year before the books start. aga settles that year in the April DRA of the
books' first year (rozliczenie roczne) and needs what was declared for it.

Give the whole year, December included, also when aga made December's DRA:
the April DRA's block XII field 25, or the sum of the year's monthly DRAs. A
figure one month short of the year is refused. To change a recorded figure,
run the command again with --reason.`,
		Example: `  aga books health-declared 2025 9233.16`,
		Args:    cobra.ExactArgs(2),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.year, o.amount = args[0], args[1]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksHealthDeclaredCmd())
}

func (o *booksHealthDeclaredOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why a recorded figure is changed (required then)")
}

func (o *booksHealthDeclaredOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	year, err := strconv.Atoi(o.year)
	if err != nil {
		return i18n.Errorf("invalid year %q", o.year)
	}
	amount, err := decimal.NewFromString(o.amount)
	if err != nil {
		return i18n.Errorf("invalid amount %q", o.amount)
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	doc := books.HealthDeclared{Schema: books.SchemaHealthDeclared, Year: year, Amount: books.NewMoney(amount),
		RecordedOn: booksToday(), Reason: strings.TrimSpace(o.reason)}
	if probs := doc.Validate(); len(probs) > 0 {
		return problemsError(probs)
	}
	if existing, ok := state.ledger.HealthDeclared[year]; ok {
		if existing.Amount.Equal(amount) {
			i18n.Fprintf(s.out, "the health contributions declared for %d are already recorded as %s\n", year, existing.Amount.StringFixed(2))
			return nil
		}
		if doc.Reason == "" {
			return i18n.Errorf("the health contributions declared for %d are already recorded as %s; to change them add --reason", year, existing.Amount.StringFixed(2))
		}
	}
	// the books' own check of the record, before it is written
	if why, refused := state.ledger.HealthDeclaredMisplaced(year); refused {
		return i18n.Errorf("aga takes no health contributions declared for %d: %s", year, why)
	}
	if why, refused := state.ledger.HealthDeclaredShort(year, amount); refused {
		return i18n.Errorf("health contributions declared for %d: %s", year, why)
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("health-declared %d %s", year, doc.Amount.StringFixed(2)),
		reason:  doc.Reason,
		write:   func() error { return writeDocument(r, books.HealthDeclaredPath(year), doc, nil) },
	})
}

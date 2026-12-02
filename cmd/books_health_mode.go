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

// booksHealthModeOptions holds the arguments and flags of books health-mode
type booksHealthModeOptions struct {
	year   string
	mode   string
	reason string
}

func newBooksHealthModeCmd() *cobra.Command {
	o := &booksHealthModeOptions{}
	cmd := &cobra.Command{
		Use:   "health-mode <YYYY> --mode current-year|previous-year",
		Short: "Record how the year's health contribution (składka zdrowotna) is computed",
		Long: `Record how the ryczałt health contribution (składka zdrowotna) of a year is
computed, as you declared it in the year's first DRA (art. 81 ust. 2h ustawy o
świadczeniach). aga computes no health contribution in a year without it.

  current-year   each month by the year's revenue from January through the month,
                 less the social contributions paid in that time; the bracket
                 rises from the month a threshold is crossed
  previous-year  every month of the year by the previous year's revenue less the
                 social contributions paid in it; only if the business ran
                 through the whole previous year

Either way the year is settled in the April DRA of the next year (rozliczenie
roczne). To change a recorded mode, run the command again with --reason.`,
		Example: `  aga books health-mode 2026 --mode current-year
  aga books health-mode 2027 --mode previous-year`,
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
	booksCmd.AddCommand(newBooksHealthModeCmd())
}

func (o *booksHealthModeOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.mode, "mode", "", "current-year or previous-year")
	cmd.MarkFlagRequired("mode")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why a recorded mode is changed (required then)")
}

// healthModeValue maps the command spelling to the record value
func healthModeValue(s string) (string, error) {
	switch strings.ReplaceAll(strings.TrimSpace(s), "-", "_") {
	case books.HealthCurrentYear:
		return books.HealthCurrentYear, nil
	case books.HealthPreviousYear:
		return books.HealthPreviousYear, nil
	}
	return "", i18n.Errorf("health mode %q is not current-year or previous-year", s)
}

func (o *booksHealthModeOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	year, err := strconv.Atoi(o.year)
	if err != nil {
		return i18n.Errorf("invalid year %q", o.year)
	}
	mode, err := healthModeValue(o.mode)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	doc := books.HealthMode{Schema: books.SchemaHealthMode, Year: year, Mode: mode, RecordedOn: booksToday(), Reason: strings.TrimSpace(o.reason)}
	for _, existing := range state.inputs.HealthModes {
		if existing.Year != year {
			continue
		}
		if existing.Mode == mode {
			i18n.Fprintf(s.out, "%d already has health mode %s\n", year, mode)
			return nil
		}
		if doc.Reason == "" {
			return i18n.Errorf("%d already has health mode %s; to change it add --reason", year, existing.Mode)
		}
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("health-mode %d %s", year, mode),
		reason:  doc.Reason,
		write:   func() error { return writeDocument(r, books.HealthModePath(year), doc, doc.Validate()) },
	})
}

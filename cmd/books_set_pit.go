package cmd

import (
	"context"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// booksSetPITOptions holds the arguments and flags of books set-pit
type booksSetPITOptions struct {
	invoice string
	method  string
	reason  string
}

func newBooksSetPITCmd() *cobra.Command {
	o := &booksSetPITOptions{}
	cmd := &cobra.Command{
		Use:   "set-pit <invoice-number> --method accrual|cash",
		Short: "Set the PIT method of one imported invoice",
		Long: `Override the year's PIT method for one invoice, kept in its rate record:
accrual for an invoice kasowy PIT excludes (a related party, a buyer in a tax
haven, a buyer who is not a business, a fixed asset), or either for an invoice
whose service ended in an earlier accrual year (see books pit-method
--boundary). cash is only for an invoice issued in a kasowy PIT year.

Changing an invoice in a closed month is a correction of that month.`,
		Example: `  aga books set-pit FV/2026/09/001 --method accrual --reason "the buyer is a related party"
  aga books set-pit FV/2025/12/002 --method cash --reason "invoiced in January, counted when paid"`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksSetPITCmd())
}

func (o *booksSetPITOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.method, "method", "", "accrual or cash (required)")
	cmd.MarkFlagRequired("method")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the invoice differs from its year (required)")
}

func (o *booksSetPITOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	method := strings.TrimSpace(o.method)
	if strings.TrimSpace(o.reason) == "" {
		return i18n.Errorf("--reason is required")
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	sale, ok := state.findSale(o.invoice)
	if !ok {
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	}
	if err := state.ledger.CheckPITOverride(sale.Invoice, method); err != nil {
		return err
	}
	doc := books.SaleRates{Schema: books.SchemaSaleRates, Invoice: o.invoice}
	if sale.Rates != nil {
		doc = *sale.Rates
	} else {
		// a sale imported before rate records gets one with its current rates
		doc.Items, _ = state.ledger.ItemRates(o.invoice)
	}
	if doc.PITMethod == method {
		i18n.Fprintf(s.out, "%s already has PIT method %s\n", o.invoice, method)
		return nil
	}
	doc.PITMethod, doc.Reason = method, strings.TrimSpace(o.reason)

	path := books.SaleRatesPath(sale.Invoice.ServicePeriod.To.Time().Year(), o.invoice)
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("set-pit %s %s", o.invoice, method),
		reason:  doc.Reason,
		write: func() error {
			if err := writeDocument(r, path, doc, doc.Validate()); err != nil {
				return err
			}
			// payments change between revenue and exchange differences
			_, err := refreshFXDifferences(r)
			return err
		},
	})
	if err == nil && state.ledger.IsClosed(sale.Invoice.ServicePeriod.To.Month()) {
		i18n.Fprintf(s.out, "%s is closed: aga will ask how to correct it (books correct)\n", sale.Invoice.ServicePeriod.To.Month())
	}
	return err
}

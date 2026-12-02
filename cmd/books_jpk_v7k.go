package cmd

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
)

// booksJPKV7KOptions holds the flags of books jpk-v7k: those of jpk-v7m,
// and --figures
type booksJPKV7KOptions struct {
	booksJPKV7MOptions
}

func newBooksJPKV7KCmd() *cobra.Command {
	o := &booksJPKV7KOptions{}
	cmd := &cobra.Command{
		Use:   "jpk-v7k <YYYY-MM>",
		Short: "Write a month's JPK_V7K to file in Klient JPK WEB",
		Long: `Write the month's JPK_V7K(3) from the books, for a month the settings file
quarterly ("vat_filing": "quarterly" in settings.json): a small taxpayer on the
cash method files VAT for quarters (art. 99 ust. 2 ustawy o VAT), and others
may choose to (ust. 3). The first two months of a quarter are the ledger only;
the third also carries the VAT-7K(17) declaration of the whole quarter. aga
keeps the file in jpk/ with a record of what it holds. Write it after the month
ends and before you file it; then file it in Klient JPK WEB and close the month
(aga books period close), which records the file as filed. For a closed month
whose ledger changed, it writes the korekta (CelZlozenia 2) of the ledger.

A file written but not filed is replaced when the books change, only with
--replace: the file you uploaded may be that one. --replace also removes a
JPK_V7M written for the month before its settings said quarterly and never
filed. --filed records the current file as filed now, for a month filed while
an earlier one is still open. A month filed monthly is written with aga books
jpk-v7m.

--figures prints a quarter's VAT-7K figures from its three closed months, also
of months filed monthly, for refiling that quarter in another program. It
records nothing; whether such a quarter is filed again as a first filing or as
a korekta is a question for your accountant.

--compare puts another program's JPK_V7K of the month next to aga's, as aga
books jpk-v7m --compare does for a JPK_V7M: the ledger's rows, and in a
quarter's third month the VAT-7K's positions. It records nothing.`,
		Example: `  aga books jpk-v7k 2026-10 --check --output <JPK_V7K_2026-10.xml>   # look at it first, records nothing
  aga books jpk-v7k 2026-10 --validate                               # the file to upload
  aga books jpk-v7k 2026-11 --filed                                  # filed before 2026-10 closed
  aga books jpk-v7k 2026-09 --figures                                # Q3's VAT-7K figures, from its closed months
  aga books jpk-v7k 2026-12 --compare other.xml                      # another program's file, records nothing`,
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

func (o *booksJPKV7KOptions) run(ctx context.Context, r *repo.Repo, month string, s ioStreams) error {
	return o.runFor(ctx, r, month, s, books.StructureV7K)
}

func (o *booksJPKV7KOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "Also write the XML to this file (never overwritten)")
	cmd.Flags().BoolVar(&o.validate, "validate", false, "Check the XML against the JPK_V7K(3) schema with xmllint")
	cmd.Flags().BoolVar(&o.check, "check", false, "Build and validate the file without recording it in the books")
	cmd.Flags().BoolVar(&o.filed, "filed", false, "Record the month's current file as filed")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Replace a file written but not filed that differs from the books, or a JPK_V7M of the month never filed")
	cmd.Flags().BoolVar(&o.correction, "correction", false, "The month was filed elsewhere: write a korekta (CelZlozenia 2)")
	cmd.Flags().BoolVar(&o.figures, "figures", false, "Print the VAT-7K figures of the quarter this month ends, from its three closed months; records nothing")
	cmd.Flags().StringVar(&o.compare, "compare", "", "Another program's JPK_V7K of the month: each field and ledger row that differs is listed; records nothing")
}

func init() {
	booksCmd.AddCommand(newBooksJPKV7KCmd())
}

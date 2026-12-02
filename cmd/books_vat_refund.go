package cmd

import (
	"context"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// booksVATRefundOptions holds the arguments and flags of books vat-refund
type booksVATRefundOptions struct {
	month  string
	amount string
	days   int
	reason string
}

func newBooksVATRefundCmd() *cobra.Command {
	o := &booksVATRefundOptions{}
	cmd := &cobra.Command{
		Use:   "vat-refund <YYYY-MM>",
		Short: "Ask for part of a month's VAT surplus to be refunded",
		Long: `Record that you ask for part of a month's VAT surplus (nadwyżka, P_53) to be
refunded (zwrot, P_54) in that month's JPK_V7M, with a refund term of 40 or 180
days (60 or 180 for months before February 2026); the shorter one by default.
The rest is carried to the next month (P_62). aga never asks for a refund on
its own: without this record the whole surplus is carried.

The month must be open and the amount at most its surplus. To change a recorded
refund, run the command again with --reason. In books filing VAT quarterly
(JPK_V7K), the refund is the quarter's, asked for in its VAT-7K: record it for
the quarter's third month. A closed month takes a refund only when the month
after it is exempt from VAT (art. 113), so its surplus would carry into a month
with no declaration: with --reason, then file its korekta and run aga books
period amend.`,
		Example: `  aga books vat-refund 2026-11 --amount 1472 --days 40`,
		Args:    cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.month = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksVATRefundCmd())
}

func (o *booksVATRefundOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.amount, "amount", "", "Amount to refund, in whole PLN, at most the month's surplus (P_53)")
	cmd.MarkFlagRequired("amount")
	cmd.Flags().IntVar(&o.days, "days", 0, "Refund term in days: 40 or 180, or 60 or 180 before 2026-02 (default the shorter)")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why a recorded refund is changed (required then)")
}

func (o *booksVATRefundOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	m, err := books.ParseMonth(o.month)
	if err != nil {
		return err
	}
	amount, err := decimal.NewFromString(o.amount)
	if err != nil || !amount.Equal(amount.Truncate(0)) {
		return i18n.Errorf("invalid amount %q: whole PLN", o.amount)
	}
	terms := books.RefundTerms(m)
	if o.days == 0 {
		o.days = terms[0]
	}
	if !books.IsRefundTerm(m, o.days) {
		return i18n.Errorf("%s has a refund term of %d or %d days, not %d", m, terms[0], terms[1], o.days)
	}

	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	open := false
	for _, om := range state.ledger.Open {
		open = open || om == m
	}
	if !open {
		// the return to the exemption: the surplus of the last declaration
		// before it is refunded, as no declaration would take it on
		if !state.ledger.IsClosed(m) || !state.ledger.AllExempt(m.Next()) {
			return i18n.Errorf("%s is not an open month", m)
		}
		if strings.TrimSpace(o.reason) == "" {
			return i18n.Errorf("%s is closed: a refund recorded for it, as %s is exempt from VAT, needs --reason; then file its korekta and run aga books period amend %s", m, m.Next(), m)
		}
	}
	if l := state.ledger; l.Settings != nil && l.Settings.Quarterly(m) && !m.IsQuarterEnd() {
		return i18n.Errorf("%s is a month of a quarter filed quarterly, which has no declaration of its own: the quarter's refund goes with its third month: aga books vat-refund %s --amount %s", m, m.QuarterEnd(), amount.StringFixed(0))
	}
	vat, _ := state.ledger.VAT(m)
	if amount.GreaterThan(vat.P53.Decimal) {
		return i18n.Errorf("%s has a VAT surplus of %s PLN; a refund of %s PLN is more", m, vat.P53.StringFixed(0), amount.StringFixed(0))
	}

	doc := books.VATRefund{Schema: books.SchemaVATRefund, Month: m, Amount: books.NewWholePLN(amount), Days: o.days,
		RecordedOn: booksToday(), Reason: strings.TrimSpace(o.reason)}
	for _, existing := range state.inputs.VATRefunds {
		if existing.Month != m {
			continue
		}
		if existing.Amount.Equal(doc.Amount.Decimal) && existing.Days == doc.Days {
			i18n.Fprintf(s.out, "%s already has this refund recorded\n", m)
			return nil
		}
		if doc.Reason == "" {
			return i18n.Errorf("%s already has a refund of %s PLN recorded; to change it add --reason", m, existing.Amount.StringFixed(0))
		}
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("vat-refund %s %s PLN %d days", m, doc.Amount.StringFixed(0), doc.Days),
		reason:  doc.Reason,
		write:   func() error { return writeDocument(r, books.VATRefundPath(m), doc, doc.Validate()) },
	})
}

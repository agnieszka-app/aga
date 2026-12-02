package cmd

import (
	"context"
	"strings"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// booksSetFXOptions holds the flags of books set-fx
type booksSetFXOptions struct {
	invoice    string
	payment    string
	seq        int
	none       bool
	difference string
	auto       bool
	reason     string
}

func newBooksSetFXCmd() *cobra.Command {
	o := &booksSetFXOptions{}
	cmd := &cobra.Command{
		Use:   "set-fx <invoice-number>",
		Short: "Set the exchange difference of a recorded payment",
		Long: `Set the exchange difference (różnice kursowe) of a payment already recorded
for a sale invoice in a foreign currency: --none books no difference, --difference
books your own amount in PLN, --auto hands it back to aga, which computes it
from the NBP rates. Your figure is stored with the payment and aga never
changes it; aga next notes when aga would compute another one.

Changing a payment of a closed month is a correction of that month.`,
		Example: `  aga books set-fx FV/2026/09/001 --payment 2026-10-14 --none --reason "booked by the previous bookkeeping"
  aga books set-fx FV/2026/09/001 --payment 2026-10-14 --difference -14.20 --reason "bank conversion rate"
  aga books set-fx FV/2026/09/001 --payment 2026-10-14 --auto`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksSetFXOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.payment, "payment", "", "Date of the payment (YYYY-MM-DD)")
	cmd.MarkFlagRequired("payment")
	cmd.Flags().IntVar(&o.seq, "seq", 0, "Which payment of that date, from 1, when there are several")
	cmd.Flags().BoolVar(&o.none, "none", false, "Book no exchange difference for the payment")
	cmd.Flags().StringVar(&o.difference, "difference", "", "Your exchange difference in PLN, negative for a loss")
	cmd.Flags().BoolVar(&o.auto, "auto", false, "Let aga compute the difference again")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why (stored with the payment and in the git log); required with --none and --difference")
	cmd.MarkFlagsMutuallyExclusive("none", "difference", "auto")
	cmd.MarkFlagsOneRequired("none", "difference", "auto")
}

func (o *booksSetFXOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	modes := 0
	for _, set := range []bool{o.none, o.difference != "", o.auto} {
		if set {
			modes++
		}
	}
	if modes != 1 {
		return i18n.Errorf("give one of --none, --difference and --auto")
	}
	if !o.auto && strings.TrimSpace(o.reason) == "" {
		return i18n.Errorf("--none and --difference need --reason")
	}
	date, err := books.ParseDate(o.payment)
	if err != nil {
		return err
	}
	var own decimal.Decimal
	if o.difference != "" {
		if own, err = decimal.NewFromString(o.difference); err != nil {
			return i18n.Errorf("invalid amount %q", o.difference)
		}
	}

	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	sale, ok := state.findSale(o.invoice)
	if !ok {
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	}
	if sale.Invoice.Currency == "PLN" {
		return i18n.Errorf("invoice %s is in PLN: its payments have no exchange difference", o.invoice)
	}
	if op := state.inputs.Opening; op != nil && date.Month().Before(op.Start) {
		return i18n.Errorf("%s is before the books start %s: the payment has no exchange difference", date, op.Start)
	}
	if !o.auto && state.ledger.PaymentWithoutFX(o.invoice, date) {
		return kasowyNoFXError(o.invoice)
	}
	p, err := o.findPayment(state, date)
	if err != nil {
		return err
	}

	what := "auto"
	switch {
	case o.none:
		p.FXDifference = &books.PaymentFXDifference{SetBy: books.SetByUser, Reason: o.reason}
		what = "none"
	case o.difference != "":
		p.FXDifference = &books.PaymentFXDifference{Difference: books.NewMoney(own), SetBy: books.SetByUser, Reason: o.reason}
		what = p.FXDifference.Difference.StringFixed(2)
	default:
		if b, ok := state.ledger.ComputedFXDifference(state.inputs.FX, o.invoice, p); ok {
			p.FXDifference = &b
		} else {
			p.FXDifference = nil // fx-fetch stores it once the rates are there
		}
	}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("set-fx %s payment %s: %s", o.invoice, date, what),
		reason:  o.reason,
		write:   func() error { return writeDocument(r, books.PaymentPath(p.Date, p.Invoice, p.Seq), p, p.Validate()) },
	})
	if err == nil && state.ledger.IsClosed(date.Month()) {
		i18n.Fprintf(s.out, "%s is closed: aga will ask how to correct it (books correct)\n", date.Month())
	}
	return err
}

// findPayment finds the sale payment of the invoice on date, picking --seq
// when there are several
func (o *booksSetFXOptions) findPayment(state *booksState, date books.Date) (books.Payment, error) {
	var found []books.Payment
	for _, p := range state.inputs.Payments {
		if !p.ForPurchase() && p.Invoice == o.invoice && p.Date == date && (o.seq == 0 || p.Seq == o.seq) {
			found = append(found, p)
		}
	}
	switch {
	case len(found) == 0:
		return books.Payment{}, i18n.Errorf("invoice %s has no payment on %s", o.invoice, date)
	case len(found) > 1:
		return books.Payment{}, i18n.Errorf("invoice %s has %d payments on %s; add --seq", o.invoice, len(found), date)
	}
	return found[0], nil
}

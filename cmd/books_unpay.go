package cmd

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/spf13/cobra"
)

// --- books unpay ---

// booksUnpayOptions holds the arguments and flags of books unpay
type booksUnpayOptions struct {
	invoice  string
	date     string
	seq      int
	sale     bool
	purchase bool
	supplier string
	reason   string
	yes      bool
	// zus takes a ZUS payment out, of forMonth, a credit with credit
	zus      bool
	forMonth string
	credit   bool
}

func newBooksUnpayCmd() *cobra.Command {
	o := &booksUnpayOptions{}
	cmd := &cobra.Command{
		Use:   "unpay [<invoice-number>]",
		Short: "Take a recorded payment out of the books",
		Long: `Take one recorded payment out of the books: one recorded with the wrong date or
amount, or entered twice. aga shows the payment and asks before it removes it;
--yes skips the question. To correct a payment, take it out and record it
again with aga books pay. --reason says why: the payment's file is gone
afterwards, and the reason stays in the git log.

The number is looked up as books pay looks it up: add --sale or --purchase when
both have it, --supplier when two suppliers used it. When the invoice has
several payments on the date, aga lists them; add --seq with the one to take
out. A purchase whose document lists its payments cannot be changed here.

A payment in a closed month can be taken out too: the problems shown after the
change say what it changes there and what to file.

With --zus it takes a ZUS payment out, recorded with books zus-paid: by --date
and, when the day has records for several months, --for; --credit takes out a
part ZUS settled from an overpayment. Record it again with books zus-paid.`,
		Example: `  aga books unpay FV/2026/09/001 --date 2026-10-14 --reason "the money arrived on the 15th"
  aga books unpay FV/2026/09/001 --date 2026-10-14 --seq 2 --reason "entered twice"
  aga books unpay --zus --date 2026-10-18 --for 2026-10 --reason "the health was mistyped"`,
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 1 {
			o.invoice = args[0]
		}
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksUnpayOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.date, "date", "", "Date the payment is recorded on (YYYY-MM-DD)")
	cmd.MarkFlagRequired("date")
	cmd.Flags().IntVar(&o.seq, "seq", 0, "Which of the day's payments, when the invoice has several on the date")
	cmd.Flags().BoolVar(&o.sale, "sale", false, "The number is a sale invoice (when a purchase has it too)")
	cmd.Flags().BoolVar(&o.purchase, "purchase", false, "The number is a purchase (when a sale invoice has it too)")
	cmd.Flags().StringVar(&o.supplier, "supplier", "", "Supplier of the purchase (when several suppliers used the number)")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the payment is taken out (kept in the git log)")
	cmd.MarkFlagRequired("reason")
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "Take it out without asking for confirmation")
	cmd.Flags().BoolVar(&o.zus, "zus", false, "Take a ZUS payment out, recorded with books zus-paid")
	cmd.Flags().StringVar(&o.forMonth, "for", "", "With --zus: the month the ZUS payment is for (YYYY-MM), when the day has several")
	cmd.Flags().BoolVar(&o.credit, "credit", false, "With --zus: a part ZUS settled from an overpayment")
	cmd.MarkFlagsMutuallyExclusive("sale", "purchase")
	cmd.MarkFlagsMutuallyExclusive("sale", "supplier")
	for _, f := range []string{"seq", "sale", "purchase", "supplier"} {
		cmd.MarkFlagsMutuallyExclusive("zus", f)
	}
}

func (o *booksUnpayOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if strings.TrimSpace(o.reason) == "" {
		return i18n.Errorf("--reason is required")
	}
	date, err := books.ParseDate(o.date)
	if err != nil {
		return err
	}
	switch {
	case o.zus && o.invoice != "":
		return i18n.Errorf("--zus takes a ZUS payment out: give no invoice number")
	case o.zus:
		return o.runZUS(ctx, r, s, date)
	case o.credit || o.forMonth != "":
		return i18n.Errorf("--for and --credit go with --zus")
	case o.invoice == "":
		return i18n.Errorf("give the invoice number, or --zus for a ZUS payment")
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	_, isSale := state.findSale(o.invoice)
	isSale = isSale && !o.purchase && o.supplier == ""
	var purchases []storedPurchase
	if !o.sale {
		purchases = state.findPurchases(o.invoice, o.supplier)
	}
	var (
		of   func(books.Payment) bool
		path func(books.Payment) string
		name string
	)
	switch {
	case isSale && len(purchases) > 0:
		return i18n.Errorf("%s is both a sale invoice and a purchase; add --sale or --purchase", o.invoice)
	case len(purchases) > 1:
		return i18n.Errorf("several purchases have number %s (%s); add --supplier", o.invoice, purchaseIDs(purchases))
	case len(purchases) == 1:
		p := purchases[0]
		if p.onDocument {
			return i18n.Errorf("purchase %s from %s lists its payments on the document; re-import it with --replace to change them", p.number, p.supplier)
		}
		of = func(pay books.Payment) bool {
			return pay.ForPurchase() && books.PurchaseID(pay.Supplier, pay.Invoice) == p.id
		}
		path = func(pay books.Payment) string { return books.PurchasePaymentPath(pay.Date, p.id, pay.Seq) }
		name = i18n.Sprintf("purchase %s from %s", p.number, p.supplier)
	case !isSale:
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	default:
		of = func(pay books.Payment) bool { return !pay.ForPurchase() && pay.Invoice == o.invoice }
		path = func(pay books.Payment) string { return books.PaymentPath(pay.Date, pay.Invoice, pay.Seq) }
		name = i18n.Sprintf("invoice %s", o.invoice)
	}

	var all, onDate []books.Payment
	for _, pay := range state.inputs.Payments {
		if of(pay) {
			all = append(all, pay)
			if pay.Date == date {
				onDate = append(onDate, pay)
			}
		}
	}
	pay, err := o.pick(name, date, all, onDate)
	if err != nil {
		return err
	}

	p := cli.PainterFor(s.out)
	fprintLabeled(s.out, p, i18n.Sprintf("Payment:   %s, %s (seq %d)\n", paymentWhat(pay), name, pay.Seq))
	if b := pay.FXDifference; b != nil && b.SetBy == books.SetByUser {
		if b.Difference.IsZero() {
			fprintLabeled(s.out, p, i18n.Sprintf("Exchange difference: none, set by you: %s\n", b.Reason))
		} else {
			fprintLabeled(s.out, p, i18n.Sprintf("Exchange difference: %s PLN, set by you: %s\n", b.Difference.StringFixed(2), b.Reason))
		}
	}
	if !o.yes && !confirm(s, i18n.T("Take this payment out of the books? [y/N] ")) {
		return i18n.Errorf("the payment stays in the books")
	}

	subject := commitf("unpay %s %s %s on %s", pay.Invoice, pay.Amount.StringFixed(2), pay.Currency, pay.Date)
	switch {
	case pay.ForPurchase():
		subject = commitf("unpay purchase %s %s %s on %s", books.PurchaseID(pay.Supplier, pay.Invoice), pay.Amount.StringFixed(2), pay.Currency, pay.Date)
	case pay.Part == books.PaymentPartVAT:
		subject = commitf("unpay %s %s PLN of its VAT on %s", pay.Invoice, pay.Amount.StringFixed(2), pay.Date)
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		reason:  o.reason,
		write: func() error {
			if err := r.RemoveFile(path(pay)); err != nil {
				return err
			}
			// a later payment beyond the total may now settle the invoice
			_, err := refreshFXDifferences(r)
			return err
		},
	})
}

// runZUS takes a ZUS payment or credit of date out: the day's only one of
// its kind, or the one --for names
func (o *booksUnpayOptions) runZUS(ctx context.Context, r *repo.Repo, s ioStreams, date books.Date) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	var onDate []books.ZUSPayment
	for _, z := range state.inputs.ZUS {
		if z.Date == date && z.Credit == o.credit {
			onDate = append(onDate, z)
		}
	}
	// listed by month, whatever their files are named
	sort.SliceStable(onDate, func(i, j int) bool { return onDate[i].ForMonth.Before(onDate[j].ForMonth) })
	z, err := o.pickZUS(date, onDate)
	if err != nil {
		return err
	}

	p := cli.PainterFor(s.out)
	line := i18n.Sprintf("ZUS:       payment for %s on %s: social %s, Fundusz Pracy %s, health %s\n",
		z.ForMonth, z.Date, z.Social.StringFixed(2), z.LabourFund.StringFixed(2), z.Health.StringFixed(2))
	if z.Credit {
		line = i18n.Sprintf("ZUS:       credit for %s on %s: social %s, Fundusz Pracy %s, health %s\n",
			z.ForMonth, z.Date, z.Social.StringFixed(2), z.LabourFund.StringFixed(2), z.Health.StringFixed(2))
	}
	fprintLabeled(s.out, p, line)
	if state.ledger.IsClosed(z.ForMonth) && !state.ledger.IsClosed(z.Date.Month()) {
		i18n.Fprintf(s.out, "%s is closed: it keeps what it was closed with, so books period show %s goes on counting this payment for it.\n", z.ForMonth, z.ForMonth)
	}
	if !o.yes && !confirm(s, i18n.T("Take this ZUS payment out of the books? [y/N] ")) {
		return i18n.Errorf("the ZUS payment stays in the books")
	}
	subject := commitf("unpay zus %s on %s", z.ForMonth, z.Date)
	if z.Credit {
		subject = commitf("unpay zus credit %s on %s", z.ForMonth, z.Date)
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		reason:  o.reason,
		write:   func() error { return r.RemoveFile(z.Path) },
	})
}

// pickZUS is the ZUS record to take out among the date's of its kind
func (o *booksUnpayOptions) pickZUS(date books.Date, onDate []books.ZUSPayment) (books.ZUSPayment, error) {
	if len(onDate) == 0 {
		if o.credit {
			return books.ZUSPayment{}, i18n.Errorf("no ZUS credit is recorded on %s", date)
		}
		return books.ZUSPayment{}, i18n.Errorf("no ZUS payment is recorded on %s", date)
	}
	var list []string
	for _, z := range onDate {
		list = append(list, i18n.Sprintf("for %s: social %s, Fundusz Pracy %s, health %s", z.ForMonth, z.Social.StringFixed(2), z.LabourFund.StringFixed(2), z.Health.StringFixed(2)))
	}
	if o.forMonth == "" {
		if len(onDate) > 1 {
			return books.ZUSPayment{}, i18n.Errorf("%s has %d of them (%s); add --for", date, len(onDate), strings.Join(list, "; "))
		}
		return onDate[0], nil
	}
	forMonth, err := books.ParseMonth(o.forMonth)
	if err != nil {
		return books.ZUSPayment{}, err
	}
	var found []books.ZUSPayment
	for _, z := range onDate {
		if z.ForMonth == forMonth {
			found = append(found, z)
		}
	}
	switch len(found) {
	case 0:
		if o.credit {
			return books.ZUSPayment{}, i18n.Errorf("no ZUS credit on %s is for %s (%s)", date, forMonth, strings.Join(list, "; "))
		}
		return books.ZUSPayment{}, i18n.Errorf("no ZUS payment on %s is for %s (%s)", date, forMonth, strings.Join(list, "; "))
	case 1:
		return found[0], nil
	}
	var paths []string
	for _, z := range found {
		paths = append(paths, z.Path)
	}
	return books.ZUSPayment{}, i18n.Errorf("%s has two records for %s (%s): one date, month and kind is one record; join them by hand and run books replay", date, forMonth, strings.Join(paths, ", "))
}

// pick is the payment to take out: the date's only one, or the one --seq
// names; otherwise the refusal says what there is
func (o *booksUnpayOptions) pick(name string, date books.Date, all, onDate []books.Payment) (books.Payment, error) {
	if len(onDate) == 0 {
		if len(all) == 0 {
			return books.Payment{}, i18n.Errorf("%s has no payments recorded", name)
		}
		var dates []string
		for _, pay := range all {
			if d := pay.Date.String(); !slices.Contains(dates, d) {
				dates = append(dates, d)
			}
		}
		slices.Sort(dates)
		return books.Payment{}, i18n.Errorf("%s has no payment on %s; its payments are on %s", name, date, strings.Join(dates, ", "))
	}
	slices.SortFunc(onDate, func(a, b books.Payment) int { return a.Seq - b.Seq })
	if o.seq == 0 && len(onDate) == 1 {
		return onDate[0], nil
	}
	for _, pay := range onDate {
		if o.seq != 0 && pay.Seq == o.seq {
			return pay, nil
		}
	}
	var list []string
	for _, pay := range onDate {
		list = append(list, fmt.Sprintf("%d: %s", pay.Seq, paymentWhat(pay)))
	}
	if o.seq == 0 {
		return books.Payment{}, i18n.Errorf("%s has %d payments on %s (seq %s); add --seq", name, len(onDate), date, strings.Join(list, "; "))
	}
	return books.Payment{}, i18n.Errorf("%s has no payment %d on %s (seq %s)", name, o.seq, date, strings.Join(list, "; "))
}

// paymentWhat is a payment as books unpay names it: its amount and date, and
// the VAT in PLN or the user's figure it carries
func paymentWhat(pay books.Payment) string {
	what := i18n.Sprintf("%s %s on %s", pay.Amount.StringFixed(2), pay.Currency, pay.Date)
	if pay.Part == books.PaymentPartVAT {
		what = i18n.Sprintf("%s PLN of its VAT on %s", pay.Amount.StringFixed(2), pay.Date)
	}
	if b := pay.FXDifference; b != nil && b.SetBy == books.SetByUser {
		what += i18n.Sprintf(", exchange difference set by you")
	}
	return what
}

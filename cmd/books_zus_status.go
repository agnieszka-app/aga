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

// --- books zus-status ---

// zusStatusFlags are the flags describing a ZUS status, shared by books
// zus-status and books init
type zusStatusFlags struct {
	zusType       string
	sickness      bool
	since         string
	businessStart string
	income        string
	revenue       string
	days          int
}

func (f *zusStatusFlags) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.sickness, "sickness", false, "Voluntary sickness insurance (chorobowe); not with start-relief")
	cmd.Flags().StringVar(&f.since, "preferential-since", "", "First full month of preferencyjny ZUS, when it began before the books (YYYY-MM; for a start on the 16th, the next month)")
	cmd.Flags().StringVar(&f.businessStart, "business-start", "", "Date the business started (YYYY-MM-DD), on its first ZUS status")
	cmd.Flags().StringVar(&f.revenue, "revenue", "", "small-plus: last year's revenue (przychód), when the books do not hold that year; aga computes the income from it")
	cmd.Flags().StringVar(&f.income, "income", "", "replaced by --revenue")
	cmd.Flags().MarkHidden("income")
	cmd.Flags().IntVar(&f.days, "days", 0, "small-plus: days of business last year (overrides aga's count)")
}

// booksZUSStatusOptions holds the flags of books zus-status
type booksZUSStatusOptions struct {
	zusStatusFlags
	from   string
	reason string
}

func newBooksZUSStatusCmd() *cobra.Command {
	o := &booksZUSStatusOptions{}
	cmd := &cobra.Command{
		Use:   "zus-status",
		Short: "Record a change of ZUS status",
		Long: `Record the ZUS status from a month on: full, preferential, start-relief (ulga na
start) or small-plus (Mały ZUS Plus). It applies until the next recorded status.

Only the allowed transitions are accepted; aga books zus-check shows them.
For small-plus, aga computes last year's revenue and business days from the
books when they hold that year; otherwise give them with --revenue and --days.
The income is half the revenue under ryczałt (art. 18c ustawy o systemie
ubezpieczeń społecznych).`,
		Example: `  aga books zus-status --from 2026-09 --type preferential
  aga books zus-status --from 2026-02 --type start-relief --business-start 2026-02-16
  aga books zus-status --from 2027-01 --type small-plus --sickness --revenue 84000 --days 319`,
		Args: cobra.NoArgs,
	}
	cmd.RunE = runOnBooks(o.run)
	o.bindFlags(cmd)
	return cmd
}

func (o *booksZUSStatusOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.from, "from", "", "First month of the status (YYYY-MM)")
	cmd.MarkFlagRequired("from")
	cmd.Flags().StringVar(&o.zusType, "type", "", "full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)")
	cmd.MarkFlagRequired("type")
	o.zusStatusFlags.bindFlags(cmd)
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the status changes")
}

// parseZUSType accepts the type with a dash or an underscore
func parseZUSType(s string) (string, error) {
	t := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "-", "_")
	switch t {
	case books.ZUSFull, books.ZUSPreferential, books.ZUSStartRelief, books.ZUSSmallPlus:
		return t, nil
	}
	return "", i18n.Errorf("invalid ZUS type %q: use full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)", s)
}

// doc builds the record starting in m from the flags, refusing flags that do
// not belong to the type
func (f zusStatusFlags) doc(m books.Month) (books.ZUSStatus, error) {
	t, err := parseZUSType(f.zusType)
	if err != nil {
		return books.ZUSStatus{}, err
	}
	since, businessStart, revenue, days := f.since, f.businessStart, f.revenue, f.days
	if f.income != "" {
		return books.ZUSStatus{}, i18n.Errorf("--income is replaced by --revenue: give last year's revenue (przychód); aga computes the income, half of it under ryczałt")
	}
	only := func(set bool, flag, typ string) error {
		if set && t != typ {
			return i18n.Errorf("--%s is only for --type %s", flag, strings.ReplaceAll(typ, "_", "-"))
		}
		return nil
	}
	if businessStart != "" && t == books.ZUSSmallPlus {
		return books.ZUSStatus{}, i18n.Errorf("--business-start is not used with --type small-plus")
	}
	for _, err := range []error{
		only(since != "", "preferential-since", books.ZUSPreferential),
		only(revenue != "", "revenue", books.ZUSSmallPlus),
		only(days != 0, "days", books.ZUSSmallPlus),
	} {
		if err != nil {
			return books.ZUSStatus{}, err
		}
	}

	doc := books.ZUSStatus{Schema: books.SchemaZUSStatus, From: m, Type: t, SicknessInsurance: f.sickness}
	if since != "" {
		sm, err := books.ParseMonth(since)
		if err != nil {
			return doc, err
		}
		doc.Since = &sm
	}
	if businessStart != "" {
		d, err := books.ParseDate(businessStart)
		if err != nil {
			return doc, err
		}
		doc.BusinessStart = &d
	}
	if t == books.ZUSSmallPlus {
		doc.SmallPlus = &books.SmallPlusData{IncomeYear: m.Year() - 1}
		if revenue != "" {
			d, err := decimal.NewFromString(revenue)
			if err != nil {
				return doc, i18n.Errorf("invalid --revenue %q", revenue)
			}
			money := books.NewMoney(d)
			doc.SmallPlus.AnnualRevenue = &money
		}
		if days != 0 {
			doc.SmallPlus.BusinessDays = &days
		}
	}
	return doc, nil
}

func (o *booksZUSStatusOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	from, err := books.ParseMonth(o.from)
	if err != nil {
		return err
	}
	doc, err := o.doc(from)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if err := state.ledger.CheckNewZUSStatus(doc); err != nil {
		return err
	}

	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("zus-status %s from %s", doc.Type, doc.From),
		reason:  o.reason,
		write:   func() error { return writeDocument(r, books.ZUSStatusPath(doc.From), doc, doc.Validate()) },
	})
	if err != nil {
		return err
	}

	after, err := loadBooks(r)
	if err != nil {
		return err
	}
	z, _ := after.ledger.ExpectedZUS(doc.From)
	if z.ZUSType == "" {
		i18n.Fprintf(s.out, "ZUS status from %s: %s (no parameters for %d yet)\n", doc.From, books.ZUSTypeName(doc.Type), doc.From.Year())
		return nil
	}
	i18n.Fprintf(s.out, "ZUS status from %s: %s, contribution base %s, social contributions %s, Fundusz Pracy %s\n", doc.From, books.ZUSTypeName(z.ZUSType),
		z.SocialBase.StringFixed(2), z.Expected.SocialTotal.StringFixed(2), z.Expected.LabourFund.StringFixed(2))
	books.WriteZUSStatus(s.out, z)
	return nil
}

func init() {
	booksCmd.AddCommand(newBooksZUSStatusCmd())
}

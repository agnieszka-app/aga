package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// booksPeriodCmd groups the month commands
var booksPeriodCmd = &cobra.Command{
	Use:   "period",
	Short: "Show, close and amend months",
	Long: `A month is open until you close it after filing. Closing freezes its figures as
a snapshot under periods/ with a git tag; later changes to its inputs show up as
corrections instead of rewriting what was filed.`,
}

func init() {
	booksCmd.AddCommand(groupCommand(booksPeriodCmd))
	booksPeriodCmd.AddCommand(newBooksPeriodShowCmd(), newBooksPeriodCloseCmd(), newBooksPeriodAmendCmd())
}

// --- books period show ---

// booksPeriodShowOptions holds the flags of books period show
type booksPeriodShowOptions struct {
	json bool
}

func newBooksPeriodShowCmd() *cobra.Command {
	o := &booksPeriodShowOptions{}
	cmd := &cobra.Command{
		Use:   "show [YYYY-MM]",
		Short: "Show a month's figures",
		Long: `Show the figures for a month: revenue register, PPE, expected ZUS DRA, JPK_V7M
and VAT-UE, deadlines, corrections needed and problems. Without a month, the
first open month is shown. --json prints the period/v1 export
(schemas/period.v1.json) for transformers.

The month before the books start shows only its expected ZUS DRA, which you
file and pay in the start month; --json then prints just that month's zus
block. A ZUS status must be in force in that month (books init --prev-month-zus
or --business-start).`,
		Example: `  aga books period show
  aga books period show 2026-09 --json > 2026-09.json`,
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		var month string
		if len(args) == 1 {
			month = args[0]
		}
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			return o.run(r, month, s)
		})(c, args)
	}
	cmd.Flags().BoolVarP(&o.json, "json", "j", false, "Print the period/v1 JSON export")
	return cmd
}

func (o *booksPeriodShowOptions) run(r *repo.Repo, month string, s ioStreams) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if pre, ok := state.ledger.PreStart(); ok && month == pre.Period.String() {
		if o.json {
			data, err := books.MarshalDocument(pre)
			if err != nil {
				return err
			}
			err = cli.FwriteJSON(s.out, data)
			return err
		}
		books.WritePreStartSummaryStyled(s.out, pre, summaryStyle(cli.PainterFor(s.out)))
		writeHolidayOverpaid(s, state.ledger, pre.Period)
		return nil
	}
	export, err := state.export(month)
	if err != nil {
		return err
	}
	if o.json {
		data, err := books.MarshalExport(export)
		if err != nil {
			return err
		}
		err = cli.FwriteJSON(s.out, data)
		return err
	}
	books.WriteSummaryStyled(s.out, export, summaryStyle(cli.PainterFor(s.out)))
	if line, ok := limitLine(state.ledger, export.Period); ok {
		fmt.Fprint(s.out, line)
	}
	writeHolidayOverpaid(s, state.ledger, export.Period)
	return nil
}

// writeHolidayOverpaid shows the overpayment of holiday month m and what ZUS
// settled for m from an overpayment, computed live (no snapshot keeps them),
// when there are any
func writeHolidayOverpaid(s ioStreams, l *books.Ledger, m books.Month) {
	if o, ok := l.HolidayOverpaid(m); ok {
		fmt.Fprintf(s.out, "\n%s\n%s\n", o.Line(), o.Advice())
	}
	if c := l.ZUSCredited(m); c.IsPositive() {
		i18n.Fprintf(s.out, "\nZUS for %s: %s settled by ZUS from an overpayment, not deducted\n", m, c.StringFixed(2))
	}
}

// limitLine is the art. 113 count by the end of month m, computed live (no
// snapshot keeps it), for a month with a day of the exemption
func limitLine(l *books.Ledger, m books.Month) (string, bool) {
	exempt := l.StatusOn(m.FirstDay()).Exempt
	for _, v := range l.VATStatuses {
		exempt = exempt || (v.Exempt() && v.From.Month() == m)
	}
	if !exempt {
		return "", false
	}
	y := m.Year()
	count := books.NewMoney(decimal.Zero)
	for _, e := range l.LimitEntries(y) {
		if !e.Day.After(m.LastDay()) {
			count = books.NewMoney(count.Add(e.Net.Decimal))
		}
	}
	limit := l.YearLimit(y)
	return i18n.Sprintf("\nVAT exemption limit %d: %s of %s PLN counted by %s, %s PLN left (aga books vat-limit %d)\n",
		y, count.StringFixed(2), limit.StringFixed(2), m.LastDay(), limit.Sub(count.Decimal).StringFixed(2), y), true
}

// export returns the snapshot of a closed month or the live export of any
// other month; an empty month means the first open one
func (st *booksState) export(month string) (books.PeriodExport, error) {
	var m books.Month
	if month == "" {
		if len(st.ledger.Open) == 0 {
			return books.PeriodExport{}, i18n.Errorf("no open month yet; import an invoice first")
		}
		m = st.ledger.Open[0]
	} else {
		parsed, err := books.ParseMonth(month)
		if err != nil {
			return books.PeriodExport{}, err
		}
		m = parsed
	}
	if err := st.ledger.CheckInBooks(m); err != nil {
		return books.PeriodExport{}, err
	}
	for _, snap := range st.latest {
		if snap.Period == m {
			return snap, nil
		}
	}
	return st.ledger.Export(m), nil
}

// --- books period close ---

func newBooksPeriodCloseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "close YYYY-MM",
		Short: "Close a month after filing it",
		Long: `Freeze a month's figures as periods/YYYY-MM.json and tag it period/YYYY-MM.
A month closes only after it ends, and months close in order. A month cannot
close while it has problems (a missing rate or parameters, an invoice without a
KSeF number, an undecided correction).
When aga wrote the month's JPK_V7M (books jpk-v7m) or JPK_V7K (books jpk-v7k),
VAT-UE (books vat-ue) or ZUS DRA (books zus-dra), each file must match the
figures, and close records it as filed.`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
				return closeBooksPeriod(ctx, r, args[0], s)
			})(c, args)
		},
	}
}

func closeBooksPeriod(ctx context.Context, r *repo.Repo, month string, s ioStreams) error {
	m, err := books.ParseMonth(month)
	if err != nil {
		return err
	}
	// its declarations are filed after it ends
	if !booksToday().After(m.LastDay()) {
		return i18n.Errorf("%w %s: it ends on %s; file it and close it from %s",
			books.ErrCannotClose, m, m.LastDay(), m.Next().FirstDay())
	}
	if err := r.RequireClean(ctx); err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	blockers, err := closeBlockers(r, state, m)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return cannotCloseError(m, blockers)
	}
	snapshot, err := state.ledger.Close(m)
	if err != nil {
		return err
	}
	confirmed, err := confirmFilings(r, state, m, nil, snapshot, books.FiledByClose)
	if err != nil {
		return cannotCloseError(m, []string{err.Error()})
	}
	if err := writeBooksSnapshot(ctx, r, snapshot, commitf("close %s", m), "", s); err != nil {
		return err
	}
	printFiledConfirmed(s, confirmed)
	writeZUSPaymentWarnings(s.out, m, snapshot.ZUS)
	return nil
}

// writeZUSPaymentWarnings tells about a closed month's DRA that has no payment
// recorded yet or is overpaid; a short payment blocks the close instead
func writeZUSPaymentWarnings(w io.Writer, m books.Month, z books.ZUSMonth) {
	if z.ZUSType == "" {
		return
	}
	health := z.HealthDue()
	if z.Paid.Social.IsZero() && z.Paid.LabourFund.IsZero() && z.Paid.Health.IsZero() {
		i18n.Fprintf(w, "⚠️  no ZUS payment recorded for %s yet (expected social %s, Fundusz Pracy %s, health %s)\n",
			m, z.Expected.SocialTotal.StringFixed(2), z.Expected.LabourFund.StringFixed(2), health.StringFixed(2))
		return
	}
	over := func(label string, paid, due books.Money) {
		if d := paid.Sub(due.Decimal); d.IsPositive() {
			i18n.Fprintf(w, "⚠️  ZUS %s: recorded %s more %s than the DRA expects\n", m, books.NewMoney(d).StringFixed(2), label)
		}
	}
	over(i18n.T("social"), z.Paid.Social, z.Expected.SocialTotal)
	over(i18n.T("Fundusz Pracy"), z.Paid.LabourFund, z.Expected.LabourFund)
	over(i18n.T("health"), z.Paid.Health, health)
}

// --- books period amend ---

// booksPeriodAmendOptions holds the flags of books period amend
type booksPeriodAmendOptions struct {
	reason string
}

func newBooksPeriodAmendCmd() *cobra.Command {
	o := &booksPeriodAmendOptions{}
	cmd := &cobra.Command{
		Use:   "amend YYYY-MM",
		Short: "Record corrected figures for a closed month",
		Long: `Write the next version of a closed month's snapshot (periods/YYYY-MM.vN.json,
tag period/YYYY-MM-vN) with its corrections applied, after you filed the
korekta. Every change in the month needs a decision (books correct) first,
apart from a correction invoice's, which decides its own.
When the change reaches the month's JPK_V7M, VAT-UE or ZUS DRA and aga wrote its
file, the korekta aga wrote (for VAT-UE a VAT-UEK) must match, and amend records
it as filed.`,
		Example: `  aga books period amend 2026-09 --reason "JPK_V7M and PPE korekta filed 2026-11-05"`,
		Args:    cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&o.reason, "reason", "", "What was corrected and filed")
	cmd.MarkFlagRequired("reason")
	cmd.RunE = func(c *cobra.Command, args []string) error {
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			return o.run(ctx, r, args[0], s)
		})(c, args)
	}
	return cmd
}

func (o *booksPeriodAmendOptions) run(ctx context.Context, r *repo.Repo, month string, s ioStreams) error {
	m, err := books.ParseMonth(month)
	if err != nil {
		return err
	}
	if err := r.RequireClean(ctx); err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	snapshot, err := state.ledger.Amend(m, o.reason)
	if err != nil {
		return err
	}
	// a month with a file aga wrote confirms the korekta of an amendment that
	// changes that file
	var confirmed []filedRecord
	for _, before := range state.latest {
		if before.Period == m {
			if confirmed, err = confirmFilings(r, state, m, &before, snapshot, books.FiledByAmend); err != nil {
				return err
			}
		}
	}
	if err := writeBooksSnapshot(ctx, r, snapshot, commitf("amend %s (v%d)", m, snapshot.Version), o.reason, s); err != nil {
		return err
	}
	printFiledConfirmed(s, confirmed)
	after, err := loadBooks(r)
	if err != nil {
		return err
	}
	writeHolidayOverpaid(s, after.ledger, m)
	return nil
}

// writeBooksSnapshot stores a snapshot made from the committed inputs, commits
// it with the regenerated derived files, and tags the commit
func writeBooksSnapshot(ctx context.Context, r *repo.Repo, snapshot books.PeriodExport, subject, reason string, s ioStreams) error {
	inputCommit, err := r.HeadCommit(ctx)
	if err != nil {
		return err
	}
	snapshot.InputCommit = inputCommit

	tag := books.SnapshotTag(snapshot.Period, snapshot.Version)
	if exists, err := r.TagExists(ctx, tag); err != nil {
		return err
	} else if exists {
		return i18n.Errorf("tag %s already exists", tag)
	}

	data, err := books.MarshalExport(snapshot)
	if err != nil {
		return err
	}
	if err := r.WriteSnapshot(books.SnapshotName(snapshot.Period, snapshot.Version), data); err != nil {
		return err
	}
	if err := commitBooks(ctx, r, s, subject, reason); err != nil {
		return err
	}
	if err := r.Tag(ctx, tag, "books: "+subject); err != nil {
		return err
	}
	i18n.Fprintf(s.out, "tagged %s\n", tag)
	if len(snapshot.KorektaNeeded) > 0 {
		var invoices []string
		for _, k := range snapshot.KorektaNeeded {
			invoices = append(invoices, k.Invoice)
		}
		i18n.Fprintf(s.out, "corrections recorded for: %s\n", strings.Join(invoices, ", "))
	}
	return nil
}

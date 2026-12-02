package cmd

import (
	"context"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// booksZUSHolidayOptions holds the argument and flags of books zus-holiday
type booksZUSHolidayOptions struct {
	month    string
	reason   string
	cancel   bool
	sickness string
}

func newBooksZUSHolidayCmd() *cobra.Command {
	o := &booksZUSHolidayOptions{}
	cmd := &cobra.Command{
		Use:   "zus-holiday <YYYY-MM>",
		Short: "Record the month of wakacje składkowe, free of social contributions",
		Long: `Record the month of a year ZUS granted as wakacje składkowe: once a calendar
year, one month free of your own social contributions (art. 17a ustawy o systemie
ubezpieczeń społecznych). The state budget finances emerytalne, rentowe and
wypadkowe, and chorobowe when ZUS's decision exempts it; Fundusz Pracy is waived.
The health contribution stays due.

File the RWS on eZUS during the month before the holiday; ZUS considers no other
month. Record the month once ZUS has granted it, with the decision on chorobowe:
--sickness exempt or --sickness due. If the RWS is still undecided when the DRA
is due, file the month with ordinary contributions, then record the holiday and
file a DRA korekta. A record made before the decision is confirmed the same way.
aga checks that you were insured two months before the holiday; it cannot check
the other conditions (at most 10 insured, the de minimis limit).

If ZUS refuses or withdraws it, remove the record with --cancel. A closed month
needs --reason, a DRA korekta and aga books period amend.`,
		Example: `  aga books zus-holiday 2026-12 --sickness exempt
  aga books zus-holiday 2026-12 --cancel --reason "ZUS withdrew it"`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.month = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksZUSHolidayCmd())
}

func (o *booksZUSHolidayOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.sickness, "sickness", "", "ZUS's decision on chorobowe: exempt or due")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why: required to cancel, to move the year's holiday, to change the decision, or in a closed month")
	cmd.Flags().BoolVar(&o.cancel, "cancel", false, "Remove the record, when ZUS refused or withdrew the holiday")
}

func (o *booksZUSHolidayOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	m, err := books.ParseMonth(o.month)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	l := state.ledger
	reason := strings.TrimSpace(o.reason)
	recorded, has := l.ZUSHolidays[m.Year()]
	if o.cancel {
		return o.cancelHoliday(ctx, r, s, l, m, has && recorded.Month == m, reason)
	}
	sickness := strings.ToLower(strings.TrimSpace(o.sickness))
	if sickness != "" && sickness != books.HolidaySicknessExempt && sickness != books.HolidaySicknessDue {
		return i18n.Errorf("--sickness must be exempt or due")
	}
	if has && recorded.Month == m {
		return o.confirmHoliday(ctx, r, s, l, recorded, sickness, reason)
	}
	if sickness == "" {
		return i18n.Errorf("record wakacje składkowe once ZUS has granted them, with its decision on chorobowe: aga books zus-holiday %s --sickness exempt or --sickness due", m)
	}

	today := booksToday()
	doc := books.ZUSHoliday{Schema: books.SchemaZUSHoliday, Month: m, RecordedOn: today, GrantedOn: &today, Sickness: sickness, Reason: reason}
	if err := l.CheckNewZUSHoliday(doc); err != nil {
		return err
	}
	switch {
	case has && reason == "":
		return i18n.Errorf("wakacje składkowe of %d are recorded for %s; to move them to %s add --reason", m.Year(), recorded.Month, m)
	case l.IsClosed(m) && reason == "":
		return i18n.Errorf("%s is closed: its DRA is filed; to record wakacje składkowe in it add --reason", m)
	}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("zus-holiday %s", m),
		reason:  reason,
		write:   func() error { return writeDocument(r, books.ZUSHolidayPath(m.Year()), doc, doc.Validate()) },
	})
	if err != nil {
		return err
	}
	return reportHoliday(r, s, m, sickness)
}

// confirmHoliday records ZUS's decision in the year's record for its month:
// a record made before the decision, or a decision recorded differently
func (o *booksZUSHolidayOptions) confirmHoliday(ctx context.Context, r *repo.Repo, s ioStreams, l *books.Ledger, recorded books.ZUSHoliday, sickness, reason string) error {
	m := recorded.Month
	switch {
	case sickness == "" && !recorded.Confirmed():
		return i18n.Errorf("wakacje składkowe %s were recorded before ZUS's decision; once ZUS has granted them, confirm them with the decision on chorobowe: aga books zus-holiday %s --sickness exempt or --sickness due", m, m)
	case sickness == "" || recorded.Sickness == sickness:
		i18n.Fprintf(s.out, "wakacje składkowe %s are already recorded\n", m)
		return nil
	case recorded.Confirmed() && reason == "":
		return i18n.Errorf("the decision recorded for wakacje składkowe %s leaves chorobowe %s; to change it add --reason", m, recorded.Sickness)
	case l.IsClosed(m) && reason == "":
		return i18n.Errorf("%s is closed: its DRA is filed; to record ZUS's decision in it add --reason", m)
	}
	doc := recorded
	doc.Sickness = sickness
	if doc.GrantedOn == nil {
		today := booksToday()
		doc.GrantedOn = &today
	}
	if reason != "" {
		doc.Reason = reason
	}
	err := recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("zus-holiday %s granted", m),
		reason:  reason,
		write:   func() error { return writeDocument(r, books.ZUSHolidayPath(m.Year()), doc, doc.Validate()) },
	})
	if err != nil {
		return err
	}
	return reportHoliday(r, s, m, sickness)
}

// reportHoliday shows the holiday month's DRA after its record changed
func reportHoliday(r *repo.Repo, s ioStreams, m books.Month, sickness string) error {
	after, err := loadBooks(r)
	if err != nil {
		return err
	}
	l := after.ledger
	z, _ := l.ExpectedZUS(m)
	i18n.Fprintf(s.out, "wakacje składkowe %s: social contributions %s, Fundusz Pracy %s, health contribution %s due\n",
		m, z.Expected.SocialTotal.StringFixed(2), z.Expected.LabourFund.StringFixed(2), z.Expected.Health.StringFixed(2))
	books.WriteZUSStatus(s.out, z)
	switch exempt := sickness == books.HolidaySicknessExempt; {
	case exempt && !l.ZUSHolidaySicknessInferred(m):
		i18n.Fprintf(s.out, "ZUS's decision exempts chorobowe, which the books alone would leave due\n")
	case !exempt && l.ZUSHolidaySicknessInferred(m):
		i18n.Fprintf(s.out, "ZUS's decision leaves chorobowe due, which the books alone would exempt\n")
	}
	unseen, first := l.ZUSHolidayUnseen(m)
	for _, u := range unseen {
		i18n.Fprintf(s.out, "aga cannot see %s, before the first ZUS status: it counts it as insured, with the sickness insurance of the status from %s\n", u, first)
	}
	writeHolidayKorekta(s, l, m)
	return nil
}

// cancelHoliday removes the year's record when it names m
func (o *booksZUSHolidayOptions) cancelHoliday(ctx context.Context, r *repo.Repo, s ioStreams, l *books.Ledger, m books.Month, recorded bool, reason string) error {
	if !recorded {
		return i18n.Errorf("no wakacje składkowe are recorded for %s", m)
	}
	if reason == "" {
		return i18n.Errorf("--cancel needs --reason, for example: ZUS withdrew it")
	}
	err := recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("zus-holiday %s cancelled", m),
		reason:  reason,
		write:   func() error { return r.RemoveFile(books.ZUSHolidayPath(m.Year())) },
	})
	if err != nil {
		return err
	}
	after, err := loadBooks(r)
	if err != nil {
		return err
	}
	z, _ := after.ledger.ExpectedZUS(m)
	i18n.Fprintf(s.out, "wakacje składkowe %s cancelled: social contributions %s and Fundusz Pracy %s are due again\n",
		m, z.Expected.SocialTotal.StringFixed(2), z.Expected.LabourFund.StringFixed(2))
	writeHolidayKorekta(s, l, m)
	return nil
}

// writeHolidayKorekta tells what a closed month needs after its holiday changed
func writeHolidayKorekta(s ioStreams, l *books.Ledger, m books.Month) {
	if l.IsClosed(m) {
		i18n.Fprintf(s.out, "%s is closed: file a DRA korekta and run: aga books period amend %s\n", m, m)
	}
}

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
	applied  string
	check    bool
}

func newBooksZUSHolidayCmd() *cobra.Command {
	o := &booksZUSHolidayOptions{}
	cmd := &cobra.Command{
		Use:   "zus-holiday [YYYY-MM]",
		Short: "Record the month of wakacje składkowe, free of social contributions",
		Long: `Record wakacje składkowe: once a calendar year, one month free of your own
social contributions (art. 17a ustawy o systemie ubezpieczeń społecznych). The
state budget finances emerytalne, rentowe and wypadkowe, and chorobowe when
ZUS's decision exempts it; Fundusz Pracy is waived. The health contribution
stays due.

--check reports on a month, next month without one, recording nothing: when
the RWS goes in, what the books show, an estimate of what the holiday saves,
and the conditions only you can check, each with where to find it.

File the RWS in eZUS during the month before the holiday; ZUS considers no
other month. Then record it with --applied and the day you filed it: the month
stays ordinary, and aga next reminds you to check eZUS for ZUS's answer. If ZUS
has not answered when you file the month's DRA, file the ordinary DRA and pay
as usual. Once ZUS grants it, record its decision on chorobowe: --sickness
exempt or --sickness due; a grant after the DRA was sent needs a DRA korekta.
A record made before the decision by older aga is confirmed the same way.
aga checks that you were insured two months before the holiday; it cannot check
the other conditions (at most 10 insured, the de minimis limit).

If ZUS refuses or withdraws it, remove the record with --cancel: that clears
aga's record only, and an RWS still open in eZUS is withdrawn there. Another
month of the same year is recorded only after --cancel. A closed month needs
--reason, and a holiday granted or withdrawn there a DRA korekta and aga books
period amend.`,
		Example: `  aga books zus-holiday --check
  aga books zus-holiday 2027-01 --applied 2026-12-10
  aga books zus-holiday 2027-01 --sickness exempt
  aga books zus-holiday 2027-01 --cancel --reason "ZUS refused the RWS"`,
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 1 {
			o.month = args[0]
		}
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksZUSHolidayCmd())
}

func (o *booksZUSHolidayOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.applied, "applied", "", "Day you filed the RWS in eZUS (YYYY-MM-DD): the month stays ordinary until ZUS grants it")
	cmd.Flags().StringVar(&o.sickness, "sickness", "", "ZUS's decision on chorobowe: exempt or due")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why: required to cancel, to change a recorded day or decision, or in a closed month")
	cmd.Flags().BoolVar(&o.cancel, "cancel", false, "Remove aga's record, when ZUS refused or withdrew the holiday (an RWS open in eZUS is withdrawn there)")
	cmd.Flags().BoolVar(&o.check, "check", false, "Report on the month (next month without one) before or after the RWS, recording nothing")
}

func (o *booksZUSHolidayOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	reason := strings.TrimSpace(o.reason)
	sickness := strings.ToLower(strings.TrimSpace(o.sickness))
	applied := strings.TrimSpace(o.applied)
	switch {
	case o.check && (applied != "" || sickness != "" || o.cancel || reason != ""):
		return i18n.Errorf("--check only reports: it goes with no other flag")
	case applied != "" && (o.cancel || sickness != ""):
		return i18n.Errorf("--applied records the RWS you filed; ZUS's answer is a separate run: --sickness when granted, --cancel when refused")
	case o.month == "" && !o.check:
		return i18n.Errorf("give the month, YYYY-MM; only --check goes without one (next month)")
	}
	named := o.month != ""
	m := booksToday().Month().Next()
	if named {
		var err error
		if m, err = books.ParseMonth(o.month); err != nil {
			return err
		}
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	l := state.ledger
	if o.check {
		writeHolidayCheck(s, l.HolidayCheck(m, booksToday()), named)
		return nil
	}
	recorded, has := l.ZUSHolidays[m.Year()]
	if o.cancel {
		return o.cancelHoliday(ctx, r, s, l, m, has && recorded.Month == m, reason)
	}
	if applied != "" {
		return o.applyHoliday(ctx, r, s, l, m, applied, reason)
	}
	if sickness != "" && sickness != books.HolidaySicknessExempt && sickness != books.HolidaySicknessDue {
		return i18n.Errorf("--sickness must be exempt or due")
	}
	if has && recorded.Month == m {
		return o.confirmHoliday(ctx, r, s, l, recorded, sickness, reason)
	}
	if sickness == "" {
		return i18n.Errorf("record the RWS you filed with --applied YYYY-MM-DD, or ZUS's grant with its decision on chorobowe: aga books zus-holiday %s --sickness exempt or --sickness due", m)
	}

	today := booksToday()
	doc := books.ZUSHoliday{Schema: books.SchemaZUSHoliday, Month: m, RecordedOn: today, GrantedOn: &today, Sickness: sickness, Reason: reason}
	if err := l.CheckNewZUSHoliday(doc); err != nil {
		return err
	}
	if l.IsClosed(m) && reason == "" {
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
	return reportHoliday(r, s, m, sickness, false)
}

// confirmHoliday records ZUS's decision in the year's record for its month:
// a record made before the decision, or a decision recorded differently
func (o *booksZUSHolidayOptions) confirmHoliday(ctx context.Context, r *repo.Repo, s ioStreams, l *books.Ledger, recorded books.ZUSHoliday, sickness, reason string) error {
	m := recorded.Month
	switch {
	case sickness == "" && recorded.Pending():
		i18n.Fprintf(s.out, "the RWS for %s is pending since %s; once ZUS has answered: aga books zus-holiday %s --sickness exempt or --sickness due when granted, --cancel --reason ... when refused\n",
			m, *recorded.AppliedOn, m)
		return nil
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
	if err := l.CheckNewZUSHoliday(doc); err != nil {
		return err
	}
	err := recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("zus-holiday %s granted", m),
		reason:  reason,
		write:   func() error { return writeDocument(r, books.ZUSHolidayPath(m.Year()), doc, doc.Validate()) },
	})
	if err != nil {
		return err
	}
	return reportHoliday(r, s, m, sickness, recorded.Pending())
}

// applyHoliday records the RWS filed for month m on the day applied: a
// pending record, which leaves the month ordinary until ZUS grants it
func (o *booksZUSHolidayOptions) applyHoliday(ctx context.Context, r *repo.Repo, s ioStreams, l *books.Ledger, m books.Month, applied, reason string) error {
	day, err := books.ParseDate(applied)
	if err != nil {
		return err
	}
	if before := m.Prev(); day.Month() != before {
		return i18n.Errorf("the RWS for %s goes in during %s; ZUS considers no other month", m, before)
	}
	if today := booksToday(); day.After(today) {
		return i18n.Errorf("--applied %s is in the future", day)
	}
	recorded, has := l.ZUSHolidays[m.Year()]
	doc := books.ZUSHoliday{Schema: books.SchemaZUSHoliday, Month: m, RecordedOn: booksToday(), AppliedOn: &day, Reason: reason}
	if has && recorded.Month == m {
		switch {
		case recorded.Confirmed():
			i18n.Fprintf(s.out, "wakacje składkowe %s are already granted\n", m)
			return nil
		case !recorded.Pending():
			return i18n.Errorf("wakacje składkowe %s were recorded before ZUS's decision; once ZUS has granted them, confirm them with the decision on chorobowe: aga books zus-holiday %s --sickness exempt or --sickness due", m, m)
		case recorded.AppliedOn.String() == day.String():
			i18n.Fprintf(s.out, "the RWS for %s filed on %s is already recorded\n", m, day)
			return nil
		case reason == "":
			return i18n.Errorf("the RWS for %s is recorded as filed on %s; to change the day add --reason", m, *recorded.AppliedOn)
		}
		doc.RecordedOn = recorded.RecordedOn
	}
	if err := l.CheckNewZUSHoliday(doc); err != nil {
		return err
	}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("zus-holiday %s applied", m),
		reason:  reason,
		write:   func() error { return writeDocument(r, books.ZUSHolidayPath(m.Year()), doc, doc.Validate()) },
	})
	if err != nil {
		return err
	}
	i18n.Fprintf(s.out, "RWS for %s recorded as filed on %s: the month stays ordinary until ZUS grants it, and aga next reminds you to check eZUS for ZUS's answer\n", m, day)
	return nil
}

// reportHoliday shows the holiday month's DRA after its record changed
func reportHoliday(r *repo.Repo, s ioStreams, m books.Month, sickness string, wasPending bool) error {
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
	writeHolidayDRA(s, l, m, wasPending)
	writeHolidayOverpaid(s, l, m)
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
	pending := l.ZUSHolidays[m.Year()].Pending()
	err := recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("zus-holiday %s cancelled", m),
		reason:  reason,
		write:   func() error { return r.RemoveFile(books.ZUSHolidayPath(m.Year())) },
	})
	if err != nil {
		return err
	}
	if pending {
		i18n.Fprintf(s.out, "aga's record of the RWS for %s is cleared; the month's DRA was ordinary all along\n", m)
		i18n.Fprintf(s.out, "If you meant to withdraw an RWS ZUS hasn't decided yet, choose Wycofanie wniosku in eZUS.\n")
		return nil
	}
	after, err := loadBooks(r)
	if err != nil {
		return err
	}
	z, _ := after.ledger.ExpectedZUS(m)
	i18n.Fprintf(s.out, "wakacje składkowe %s cancelled: social contributions %s and Fundusz Pracy %s are due again\n",
		m, z.Expected.SocialTotal.StringFixed(2), z.Expected.LabourFund.StringFixed(2))
	writeHolidayDRA(s, after.ledger, m, false)
	return nil
}

// writeHolidayDRA tells what month m's DRA needs after its holiday was
// granted or cancelled, by where the DRA stands; wasPending is a grant of an
// RWS recorded as pending, whose DRA may have gone out ordinary outside aga
func writeHolidayDRA(s ioStreams, l *books.Ledger, m books.Month, wasPending bool) {
	closed := l.IsClosed(m)
	switch l.ZUSDRAFiling(m) {
	case books.DRANotByAga:
		if closed {
			i18n.Fprintf(s.out, "%s is closed: correct its DRA in eZUS and run: aga books period amend %s\n", m, m)
			return
		}
		if m.Before(booksToday().Month()) {
			i18n.Fprintf(s.out, "if you already sent the DRA of %s, correct it in eZUS\n", m)
		}
	case books.DRANone:
		if wasPending && m.Before(booksToday().Month()) {
			i18n.Fprintf(s.out, "if you already sent the DRA of %s outside aga, its korekta is: aga books zus-dra %s --identifier 02 (or the next after the last one sent)\n", m, m)
		}
	case books.DRAWritten:
		i18n.Fprintf(s.out, "if you have not sent the DRA of %s, write it again: aga books zus-dra %s --replace\n", m, m)
		i18n.Fprintf(s.out, "if you sent it, record that first: aga books zus-dra %s --filed, then write the korekta: aga books zus-dra %s --validate\n", m, m)
		if closed {
			i18n.Fprintf(s.out, "%s is closed: once the korekta is filed, run: aga books period amend %s\n", m, m)
		}
	case books.DRAFiled:
		if closed {
			i18n.Fprintf(s.out, "file the DRA korekta of %s: aga books zus-dra %s --validate, then run: aga books period amend %s\n", m, m, m)
			return
		}
		i18n.Fprintf(s.out, "file the DRA korekta of %s: aga books zus-dra %s --validate; closing the month records it\n", m, m)
	case books.DRAFiledElsewhere:
		i18n.Fprintf(s.out, "%s is closed and its DRA was filed outside aga: correct it in eZUS, or write the korekta with aga books zus-dra %s --identifier NN (the next after the last one sent); then run: aga books period amend %s\n", m, m, m)
	}
}

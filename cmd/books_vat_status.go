package cmd

import (
	"context"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// --- books vat-status ---

// booksVATStatusOptions holds the flags of books vat-status
type booksVATStatusOptions struct {
	from          string
	exempt        bool
	active        bool
	cause         string
	noExcluded    bool
	businessStart string
	reason        string
}

func newBooksVATStatusCmd() *cobra.Command {
	o := &booksVATStatusOptions{}
	cmd := &cobra.Command{
		Use:   "vat-status",
		Short: "Record your VAT status: exempt under art. 113 or active",
		Long: `Record the VAT status from a day on: exempt under art. 113 ustawy o VAT
(zwolnienie podmiotowe), or active (czynny). It applies until the next
recorded status; without any record the books are active.

An exempt record needs --no-excluded-services, your statement that you provide
none of the services art. 113 ust. 13 excludes (legal, advisory, jewellery, debt
collection); aga asks for it when it is missing. An exempt record after an active
status is a return to the exemption (ust. 11). --business-start gives the first
day of a business started that year, whose limit is prorated (ust. 9).

The exemption ends with --active and a cause: limit, from the day of the sale
that passed the limit (that day may still have exempt sales that fit); resigned,
from the start of a month (ust. 4); excluded, from the day a service ust. 13
excludes starts. With no flags it shows the records and today's status.`,
		Example: `  aga books vat-status
  aga books vat-status --from 2027-01-01 --exempt --no-excluded-services
  aga books vat-status --from 2027-11-30 --active --cause limit
  aga books vat-status --from 2029-01-01 --exempt --no-excluded-services --reason "back after ust. 11's year"`,
		Args: cobra.NoArgs,
	}
	cmd.RunE = runOnBooks(o.run)
	o.bindFlags(cmd)
	return cmd
}

func (o *booksVATStatusOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.from, "from", "", "First day of the status (YYYY-MM-DD)")
	cmd.Flags().BoolVar(&o.exempt, "exempt", false, "Exempt from VAT under art. 113 from --from")
	cmd.Flags().BoolVar(&o.active, "active", false, "Active (czynny) from --from, with --cause")
	cmd.Flags().StringVar(&o.cause, "cause", "", "Why the exemption ends: limit (passed, ust. 5), resigned (given up, ust. 4) or excluded (a service ust. 13 excludes)")
	cmd.Flags().BoolVar(&o.noExcluded, "no-excluded-services", false, "Your statement that you provide none of the services art. 113 ust. 13 excludes (legal, advisory, jewellery, debt collection)")
	cmd.Flags().StringVar(&o.businessStart, "business-start", "", "First day of a business started in the year of --from (YYYY-MM-DD), whose limit is prorated (ust. 9)")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the status changes")
}

func init() {
	booksCmd.AddCommand(newBooksVATStatusCmd())
}

// errNoExcludedServices refuses an exempt record without the user's ust. 13
// statement, naming the services that need it
func errNoExcludedServices() error {
	return i18n.Errorf(`an exempt record needs your statement that you provide none of the services art. 113 ust. 13 excludes from the exemption, whatever your sales:
  - legal services (usługi prawnicze)
  - advisory services (w zakresie doradztwa), agricultural advisory aside
  - jewellery (usługi jubilerskie)
  - debt collection, factoring included (ściąganie długów)
IT consulting is often taken for doradztwo; ask your accountant whether yours is. When none applies to you, add --no-excluded-services`)
}

// vatStatusRecord builds the record from the flags against the books: an
// exempt record with no record before it on the books' first day states
// the status, after an active one it is a return
func (o *booksVATStatusOptions) vatStatusRecord(l *books.Ledger, day books.Date) (books.VATStatus, error) {
	doc := books.VATStatus{Schema: books.SchemaVATStatus, From: day, Reason: o.reason}
	first := l.BooksFirstDay()
	statement := len(l.VATStatuses) == 0 && !first.IsZero() && !day.Before(first) && !day.After(first)
	switch {
	case o.exempt == o.active:
		return doc, i18n.Errorf("give --exempt or --active")
	case o.exempt:
		if o.cause != "" {
			return doc, i18n.Errorf("--cause is for --active; an exempt record after an active status is a return to the exemption")
		}
		if !o.noExcluded {
			return doc, errNoExcludedServices()
		}
		yes := true
		doc.Status, doc.NoExcludedServices = books.VATStatusExempt, &yes
		if !statement {
			doc.Cause = books.VATCauseReturn
		}
		if o.businessStart != "" {
			b, err := books.ParseDate(o.businessStart)
			if err != nil {
				return doc, i18n.Wrap(err, "--business-start: %v", err)
			}
			doc.BusinessStart = &b
		}
	default:
		if o.noExcluded || o.businessStart != "" {
			return doc, i18n.Errorf("--no-excluded-services and --business-start are for --exempt")
		}
		doc.Status = books.VATStatusActive
		switch o.cause {
		case books.VATCauseLimit, books.VATCauseResigned, books.VATCauseExcluded:
			doc.Cause = o.cause
		case "":
			if !statement {
				return doc, i18n.Errorf("--active needs --cause: limit, resigned or excluded")
			}
		default:
			return doc, i18n.Errorf("invalid --cause %q: use limit, resigned or excluded", o.cause)
		}
	}
	if probs := doc.Validate(); len(probs) > 0 {
		return doc, problemsError(probs)
	}
	return doc, nil
}

// vatStatusRefused are the kinds a new record must not raise: the record
// contradicts the rules or the books, so it is refused rather than written
var vatStatusRefused = map[string]bool{books.KindVATStatusInvalid: true, books.KindVATStatusPending: true}

// vatStatusShown are the kinds a new record may raise that the user acts on
// next: printed after it is written
var vatStatusShown = map[string]bool{
	books.KindVATStatusQuarter: true, books.KindVATStatusCarry: true, books.KindVATStatusMismatch: true, books.KindVATLimitExceeded: true,
	books.KindVATDeductionLost: true, books.KindVATReturnArt91: true, books.KindVATStatusGTU12: true, books.KindVATRegistrationDiffers: true,
}

// newVATStatusProblems replays the books with doc and returns the problems
// it adds
func newVATStatusProblems(state *booksState, doc books.VATStatus) []books.Problem {
	in := state.inputs
	in.VATStatuses = append(append([]books.VATStatus(nil), in.VATStatuses...), doc)
	after := books.Replay(in, nil, books.ClosedFrom(state.latest))
	before := map[string]bool{}
	for _, p := range state.ledger.Problems {
		before[p.String()] = true
	}
	var out []books.Problem
	for _, p := range after.Problems {
		if !before[p.String()] {
			out = append(out, p)
		}
	}
	return out
}

func (o *booksVATStatusOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if o.from == "" {
		if o.exempt || o.active || o.cause != "" || o.noExcluded || o.businessStart != "" {
			return i18n.Errorf("--from is required to record a VAT status")
		}
		return showVATStatus(state.ledger, s)
	}
	day, err := books.ParseDate(o.from)
	if err != nil {
		return err
	}
	doc, err := o.vatStatusRecord(state.ledger, day)
	if err != nil {
		return err
	}
	if r.Exists(books.VATStatusPath(day)) {
		return i18n.Errorf("a VAT status from %s is already recorded (%s): undo it with aga revert, or edit the file by hand", day, books.VATStatusPath(day))
	}
	added := newVATStatusProblems(state, doc)
	var refused []string
	for _, p := range added {
		if vatStatusRefused[p.Kind] {
			refused = append(refused, books.ProblemText(p))
		}
	}
	if len(refused) > 0 {
		return i18n.Errorf("the VAT status from %s is not recorded:\n  %s", day, strings.Join(refused, "\n  "))
	}

	subject := commitf("vat-status %s from %s", doc.Status, doc.From)
	if doc.Cause != "" {
		subject = commitf("vat-status %s from %s (%s)", doc.Status, doc.From, doc.Cause)
	}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		reason:  o.reason,
		write:   func() error { return writeDocument(r, books.VATStatusPath(doc.From), doc, doc.Validate()) },
	})
	if err != nil {
		return err
	}

	after, err := loadBooks(r)
	if err != nil {
		return err
	}
	l := after.ledger
	if doc.Exempt() {
		i18n.Fprintf(s.out, "VAT status from %s: exempt (%s), limit %s PLN for %d\n", doc.From, l.ExemptionProvision(doc.From), l.YearLimit(doc.From.Time().Year()).StringFixed(2), doc.From.Time().Year())
	} else {
		i18n.Fprintf(s.out, "VAT status from %s: active (%s)\n", doc.From, doc.Cause)
	}
	for _, line := range vatStatusNextLines(l, doc) {
		fprintProse(s.out, line+"\n")
	}
	for _, p := range added {
		if vatStatusShown[p.Kind] {
			cli.FprintWarning(s.out, books.ProblemText(p))
		}
	}
	return nil
}

// vatStatusNextLines say what the tax office needs after record doc
func vatStatusNextLines(l *books.Ledger, doc books.VATStatus) []string {
	switch doc.Cause {
	case books.VATCauseLimit:
		return []string{i18n.Sprintf("Register as podatnik VAT czynny with a VAT-R update before your next taxed sale (art. 96 ust. 1): from %s your invoices to Polish businesses carry VAT", doc.From)}
	case books.VATCauseResigned:
		return []string{i18n.Sprintf("Give the tax office the written notice before %s (art. 113 ust. 4) and update VAT-R as podatnik VAT czynny", doc.From)}
	case books.VATCauseExcluded:
		return []string{i18n.Sprintf("Register as podatnik VAT czynny with a VAT-R update before the first service art. 113 ust. 13 excludes, on %s", doc.From)}
	}
	lines := []string{i18n.Sprintf("Update VAT-R as podatnik VAT zwolniony: optional for the exemption (art. 96 ust. 3), but VAT-UE needs it when you sell to or buy from EU businesses (art. 97 ust. 3)")}
	if doc.Cause == books.VATCauseReturn && !l.HasVATLoss(doc.From) {
		lines = append(lines, i18n.Sprintf("aga cannot check art. 113 ust. 11 here, the books holding no loss or giving up of the exemption: a return is allowed only from 1 January of the second year after the year you lost or gave it up (2026 aside, after a 2025 loss by the limit)"))
	}
	return lines
}

// showVATStatus prints the records and today's status
func showVATStatus(l *books.Ledger, s ioStreams) error {
	today := booksToday()
	day := l.StatusOn(today)
	switch {
	case day.Record == nil:
		i18n.Fprintf(s.out, "VAT status on %s: active (no VAT status recorded)\n", today)
	case day.Exempt:
		i18n.Fprintf(s.out, "VAT status on %s: exempt (%s) from %s, limit %s PLN for %d\n", today, l.ExemptionProvision(today), day.Record.From, l.YearLimit(today.Time().Year()).StringFixed(2), today.Time().Year())
	default:
		i18n.Fprintf(s.out, "VAT status on %s: active from %s (%s)\n", today, day.Record.From, day.Record.Cause)
	}
	for _, r := range l.VATStatuses {
		cause := r.Cause
		if cause == "" {
			cause = "-"
		}
		i18n.Fprintf(s.out, "  %s  %-7s %s\n", r.From, r.Status, cause)
	}
	return nil
}

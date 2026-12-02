package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
)

// closeBlockers are the invoices that keep month m from closing: a sale of
// m that KSeF has, may have or accepted and the books lack, and a sale
// issued elsewhere by the invoicing deadline of m that is neither booked nor
// skipped. Purchases never block: their deduction may come later
func closeBlockers(r *repo.Repo, state *booksState, m books.Month) ([]string, error) {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	b := invoiceBooks{state.ledger}
	today := booksToday()
	var out []string
	for _, rec := range recs.Sales {
		if blockedMonth(rec, state) != m {
			continue
		}
		journal, err := saleJournal(r, rec)
		if err != nil {
			return nil, err
		}
		st := invoices.SaleStatus(rec, journal, b, today)
		switch st.State {
		case invoices.StateSending, invoices.StatePending, invoices.StateUnresolved, invoices.StateAccepted:
			out = append(out, i18n.Sprintf("invoice %s for %s is %s and not in the books: %s",
				rec.Number(), m, stateText(st.State), invoices.NextStep(st, rec.Number())))
		}
	}
	deadline := books.NewDate(m.Next().FirstDay().Time().Year(), m.Next().FirstDay().Time().Month(), invoices.DeadlineDay)
	for _, k := range recs.KSeFSales {
		if k.IssueDate.After(deadline) {
			continue
		}
		st := invoices.KSeFSaleStatus(k, "", b, today)
		switch {
		case st.State != invoices.StateInKSeF:
		case heldByAga(r, k):
			out = append(out, i18n.Sprintf("invoice %s, written by aga and issued on %s, is in KSeF and not in the books: %s",
				k.Number, k.IssueDate, fetchedSaleWays(r, k)))
		default:
			out = append(out, i18n.Sprintf("invoice %s, issued elsewhere on %s, is in KSeF and not in the books: %s",
				k.Number, k.IssueDate, fetchedSaleWays(r, k)))
		}
	}
	return out, nil
}

// blockedMonth is the month a sale aga issues keeps from closing until the
// books have it: its service month; for a correction agreed later the month
// it is issued in, for any other correction its invoice's month, or the
// first open month once that is closed
func blockedMonth(rec invoices.SaleRecord, state *booksState) books.Month {
	m := rec.Draft.ServicePeriod.To.Month()
	if !rec.IsCorrection() {
		return m
	}
	if rec.Draft.Correction.Cause == books.CauseLater {
		return rec.Draft.IssueDate.Month()
	}
	if state.ledger.IsClosed(m) && len(state.ledger.Open) > 0 {
		return state.ledger.Open[0]
	}
	return m
}

// refuseReadOnly refuses what drafts or sends an invoice in books whose KSeF
// access only reads (aga ksef config --read-only): another program issues
// their invoices
func refuseReadOnly(r *repo.Repo) error {
	c, err := books.LoadConfig(r.FS())
	if err != nil {
		return err
	}
	if !c.KSeFReadOnly() {
		return nil
	}
	return i18n.NewError("KSeF access of these books is read-only: another program issues your invoices. To issue from aga, store access that can issue: aga ksef config --token <token> (or --cert <file> --key <file>)")
}

// invoiceSteps are the aga next steps of the invoices: sends to finish,
// drafts to issue, and invoices fetched from KSeF to book or skip
func invoiceSteps(r *repo.Repo, state *booksState) ([]books.Step, error) {
	rows, err := invoiceRows(r, state)
	if err != nil {
		return nil, err
	}
	readOnly := ksefReadOnly(r)
	var finish, drafts, fetched, elsewhere books.Step
	finish.Title = i18n.T("Finish the sends to KSeF")
	drafts.Title = i18n.T("Issue the drafts")
	fetched.Title = i18n.T("Book or skip the purchases fetched from KSeF")
	elsewhere.Title = i18n.T("Book the sales issued elsewhere")
	// the purchases waiting to be booked: two or more are walked through
	// with one command, one is named
	var waiting []string
	for _, row := range rows {
		if row.Kind == kindPurchase && row.State == invoices.StateFetched {
			waiting = append(waiting, row.Next)
		}
	}
	if len(waiting) >= 2 {
		fetched.Commands = append(fetched.Commands, fmt.Sprintf("aga invoice book   # %s", i18n.T("one by one, each shown and asked")))
	}
	for _, row := range rows {
		var step *books.Step
		if readOnly {
			switch row.State {
			case invoices.StateDraft, invoices.StateSending, invoices.StatePending, invoices.StateUnresolved, invoices.StateRejected:
				continue // their next step drafts or sends: another program issues the invoices
			}
		}
		switch row.State {
		case invoices.StateSending, invoices.StatePending, invoices.StateUnresolved, invoices.StateAccepted, invoices.StateRejected:
			step = &finish
		case invoices.StateDraft:
			step = &drafts
		case invoices.StateFetched:
			step = &fetched
		case invoices.StateCannotBook:
			step = &fetched
			if row.Kind == kindSale {
				step = &elsewhere
			}
		case invoices.StateInKSeF:
			step = &elsewhere
		default:
			continue
		}
		why := i18n.Sprintf("%s %s: %s, %s %s", row.key(), row.Counterparty, stateText(row.State), row.Amount.StringFixed(2), row.Currency)
		if row.Detail != "" {
			why += " (" + row.Detail + ")"
		}
		step.Why = append(step.Why, why)
		if row.Kind == kindPurchase && row.State == invoices.StateFetched && len(waiting) >= 2 {
			continue // the walk books it
		}
		step.Commands = append(step.Commands, row.Next)
	}
	var steps []books.Step
	for _, s := range []books.Step{finish, drafts, fetched, elsewhere} {
		if len(s.Why) > 0 {
			steps = append(steps, s)
		}
	}
	return steps, nil
}

// clientSteps are the aga next steps of the invoices the clients are due
// for (invoices.DueMonth), when the books have an invoice profile: one step for
// all of them, the earliest month first
func clientSteps(r *repo.Repo, state *booksState) ([]books.Step, error) {
	if !r.Exists(invoices.ProfilePath) {
		return nil, nil
	}
	if _, err := invoices.LoadProfile(r.FS()); err != nil {
		return nil, err
	}
	clients, err := invoices.LoadClients(r.FS())
	if err != nil {
		return nil, err
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	existing := existingSales(recs, state.ledger, "")
	type clientDue struct {
		client invoices.Client
		due    invoices.Due
	}
	var list []clientDue
	for _, c := range clients {
		if d, ok := invoices.DueMonth(c, existing, booksToday()); ok {
			list = append(list, clientDue{c, d})
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].due.Month.Before(list[j].due.Month) })

	readOnly := ksefReadOnly(r)
	step := books.Step{Title: i18n.T("Issue your clients' invoices")}
	issue := books.Way{Title: i18n.T("issue them through aga")}
	if readOnly {
		step.Title = i18n.T("Bring in your clients' invoices from KSeF")
	}
	for _, x := range list {
		c, d := x.client, x.due
		switch {
		case d.First:
			step.Why = append(step.Why, i18n.Sprintf("%s (%s): its first invoice", c.ID, c.Identifier()))
		case d.Late:
			step.Why = append(step.Why, i18n.Sprintf("%s (%s) for %s: late, it was due by %s", c.ID, c.Identifier(), d.Month, d.By))
		default:
			step.Why = append(step.Why, i18n.Sprintf("%s (%s) for %s: due by %s", c.ID, c.Identifier(), d.Month, d.By))
		}
		issue.Commands = append(issue.Commands, "aga invoice new --client "+c.ID)
	}
	issue.Commands = append(issue.Commands,
		fmt.Sprintf("aga invoice issue %s   # %s", i18n.T("<number>"), i18n.T("the number invoice new printed")))
	step.Ways = []books.Way{issue, {Title: i18n.T("or import one issued elsewhere, from its PDF"), Commands: books.ImportCommands()}}
	if readOnly {
		// KSeF access that only reads: the other program issues them, and
		// aga brings them in once KSeF has them
		step.Ways = []books.Way{{
			Title:    i18n.T("issue them in your other program, then bring them in from KSeF"),
			Commands: books.FetchCommands(),
		}}
	}
	return []books.Step{step}, nil
}

// cannotCloseError is the error of a month invoices keep from closing
func cannotCloseError(m books.Month, blockers []string) error {
	return i18n.Errorf("%w %s: %s", books.ErrCannotClose, m, strings.Join(blockers, "; "))
}

// accountSteps warn of the accounts of invoices to Polish clients: a client
// whose currency has no account in the profile, so invoice new refuses its
// invoices, and an account the latest issued domestic invoice found not on
// the seller's entry in the MF white list
func accountSteps(r *repo.Repo) ([]books.Step, error) {
	if !r.Exists(invoices.ProfilePath) {
		return nil, nil
	}
	profile, err := invoices.LoadProfile(r.FS())
	if err != nil {
		return nil, err
	}
	clients, err := invoices.LoadClients(r.FS())
	if err != nil {
		return nil, err
	}
	var steps []books.Step
	missing := books.Step{Title: i18n.T("Add the account for your Polish clients' invoices")}
	asked := map[string]bool{}
	for _, c := range clients {
		cur := c.CurrencyOf()
		if _, ok := profile.Payment.AccountFor(cur); ok || !c.Polish() {
			continue
		}
		missing.Why = append(missing.Why, i18n.Sprintf("client %s is invoiced in %s, and the invoice profile has no %s account: invoice new refuses its invoices", c.ID, cur, cur))
		if !asked[cur] {
			asked[cur] = true
			missing.Commands = append(missing.Commands, fmt.Sprintf("aga invoice profile set --currency %s --bank-account %s", cur, i18n.T("<account>")))
		}
	}
	if len(missing.Why) > 0 {
		steps = append(steps, missing)
	}

	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	var latest *invoices.SaleRecord
	for i, s := range recs.Sales {
		if s.WhiteList == nil || s.WhiteList.Account == nil {
			continue
		}
		if latest == nil || latest.Draft.IssueDate.Before(s.Draft.IssueDate) {
			latest = &recs.Sales[i]
		}
	}
	if latest == nil {
		return steps, nil
	}
	// the invoice's own account, in its currency, and the PLN account it
	// prints for its VAT
	checks := []struct {
		check    *invoices.AccountCheck
		currency string
	}{{latest.WhiteList.Account, latest.Draft.Currency}, {latest.WhiteList.VATAccount, "PLN"}}
	for _, c := range checks {
		if c.check == nil || c.check.Assigned != invoices.AccountNotAssigned {
			continue
		}
		a := c.check
		steps = append(steps, books.Step{
			Title: i18n.T("Report your account to the tax office"),
			Why: []string{i18n.Sprintf("%s, the account of invoice %s, was not on your entry in the MF white list (wykaz podatników VAT) on %s: a Polish buyer paying more than 15,000 PLN to it loses the cost deduction and shares the liability for the VAT. The common case is a sole trader's private account: report it as the business account (CEIDG or NIP-8); the next invoice issued asks again",
				a.Account, latest.Number(), a.ForDate)},
			Commands: []string{fmt.Sprintf("aga invoice profile set --currency %s --bank-account %s   # %s", c.currency, a.Account, i18n.T("asks the white list again"))},
		})
	}
	return steps, nil
}

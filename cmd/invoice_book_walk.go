package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
)

// walkLeft is a purchase the walk did not book or skip, and why
type walkLeft struct {
	id  string
	why string
}

// walkReport is what a walk did: its commits, and the purchases it left
type walkReport struct {
	booked, skipped int
	commits         []string
	left            []walkLeft
}

// walk decides every fetched purchase that waits, oldest first by the day
// KSeF received it, each booked or skipped in a commit of its own; the books'
// problems are printed once, at the end. It ends normally when every
// purchase is decided or left, at q and at the end of input; an error in one
// purchase rolls back what it wrote and stops the walk.
func (o *invoiceBookOptions) walk(ctx context.Context, r *repo.Repo, s ioStreams) error {
	switch {
	case o.yes:
		return i18n.NewError("invoice book without a number asks about each purchase; to book one without asking: aga invoice book <id> --yes")
	case o.purchaseFlags() || o.saleFlags() || o.replace:
		return i18n.NewError("--line, --fixed-asset, --deduct-in, --replace, --reason, --rate, --item-rate, --entered-on and --pit are for one invoice; give it: aga invoice book <number|id> …")
	}
	if err := r.RequireClean(ctx); err != nil {
		return err
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	waiting := waitingPurchases(recs, invoiceBooks{state.ledger})
	p := cli.PainterFor(s.out)
	if len(waiting) == 0 {
		printNothingWaits(s.out, p, r, recs, invoiceBooks{state.ledger})
		return nil
	}

	ws := s
	ws.holdProblems = true
	var rep walkReport
	for i, rec := range waiting {
		if i > 0 {
			fmt.Fprintln(s.out)
		}
		fmt.Fprint(s.out, p.Heading(i18n.Sprintf("Purchase %d of %d\n", i+1, len(waiting))))
		outcome, err := o.decidePurchase(ctx, r, rec, ws, true)
		switch outcome {
		case outcomeBooked, outcomeSkipped:
			if outcome == outcomeBooked {
				rep.booked++
			} else {
				rep.skipped++
			}
			if h, err := r.HeadCommit(ctx); err == nil {
				rep.commits = append(rep.commits, h[:7])
			}
			continue
		case outcomeDeferred:
			rep.left = append(rep.left, walkLeft{rec.ID(), i18n.T("not now")})
			continue
		case outcomeUnsupported:
			fmt.Fprint(s.out, p.Warning(i18n.Localize(err))+"\n")
			rep.left = append(rep.left, walkLeft{rec.ID(), i18n.T("aga cannot book it")})
			continue
		case outcomeFailed:
			return rep.fail(ctx, r, s, p, rec, err)
		}
		// q or the end of input: this purchase and the ones after it wait
		why := i18n.T("end of input")
		if outcome == outcomeStopped {
			why = i18n.T("stopped")
		}
		rep.left = append(rep.left, walkLeft{rec.ID(), why})
		for _, rest := range waiting[i+1:] {
			rep.left = append(rep.left, walkLeft{rest.ID(), i18n.T("not reached")})
		}
		break
	}
	return rep.finish(s, p, r)
}

// fail rolls back what deciding rec wrote, prints the commits made before it
// and returns err, which stopped the walk
func (rep walkReport) fail(ctx context.Context, r *repo.Repo, s ioStreams, p cli.Painter, rec invoices.PurchaseRecord, err error) error {
	if rerr := r.Rollback(ctx); rerr != nil {
		err = errors.Join(err, rerr)
	}
	if len(rep.commits) > 0 {
		i18n.Fprintf(s.out, "The walk stopped at purchase %s; the commits before it stay: %s\n", rec.ID(), strings.Join(rep.commits, ", "))
	} else {
		i18n.Fprintf(s.out, "The walk stopped at purchase %s, before any commit.\n", rec.ID())
	}
	if state, lerr := loadBooks(r); lerr == nil && len(rep.commits) > 0 {
		printProblemHint(s.out, p, state.ledger.Problems)
	}
	return err
}

// finish prints the books' problems once and what the walk did
func (rep walkReport) finish(s ioStreams, p cli.Painter, r *repo.Repo) error {
	fmt.Fprintln(s.out)
	if rep.booked+rep.skipped > 0 {
		state, err := loadBooks(r)
		if err != nil {
			return err
		}
		printProblemHint(s.out, p, state.ledger.Problems)
	}
	if len(rep.left) == 0 {
		fmt.Fprint(s.out, p.Marked(i18n.Sprintf("✓ booked: %d, skipped: %d; no fetched purchase waits\n", rep.booked, rep.skipped)))
		return nil
	}
	i18n.Fprintf(s.out, "Booked: %d, skipped: %d, left: %d (aga invoice list --todo):\n", rep.booked, rep.skipped, len(rep.left))
	for _, l := range rep.left {
		fmt.Fprintf(s.out, "  %s (%s)\n", l.id, l.why)
	}
	return nil
}

// waitingPurchases are the fetched purchases neither booked nor skipped,
// oldest first by the day KSeF received them, then by id
func waitingPurchases(recs invoices.Records, b invoices.Books) []invoices.PurchaseRecord {
	var out []invoices.PurchaseRecord
	for _, p := range recs.Purchases {
		if p.Skip == nil && !b.Purchase(p.ID(), p.KSeFNumber) {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		di, dj := receivedOn(out[i]), receivedOn(out[j])
		if di != dj {
			return di.Before(dj)
		}
		return out[i].ID() < out[j].ID()
	})
	return out
}

// receivedOn is the day KSeF received a purchase, the date in its KSeF number
// (NIP-YYYYMMDD-…), else its issue date
func receivedOn(p invoices.PurchaseRecord) books.Date {
	if n := p.KSeFNumber; len(n) >= 19 && n[10] == '-' {
		if d, err := time.Parse("20060102", n[11:19]); err == nil {
			return books.NewDate(d.Year(), d.Month(), d.Day())
		}
	}
	return p.IssueDate
}

// printNothingWaits says that no fetched purchase waits, naming the sales
// issued elsewhere that do, each booked by its own number
func printNothingWaits(out io.Writer, p cli.Painter, r *repo.Repo, recs invoices.Records, b invoices.Books) {
	var sales []string
	for _, k := range recs.KSeFSales {
		st, next := fetchedSaleStatus(r, k, b, booksToday())
		if st.Todo() && strings.HasPrefix(next, "aga invoice book ") {
			sales = append(sales, next)
		}
	}
	if len(sales) == 0 {
		i18n.Fprintf(out, "No fetched purchase waits to be booked; aga invoice fetch brings new ones from KSeF.\n")
		return
	}
	i18n.Fprintf(out, "No fetched purchase waits to be booked. Sales issued elsewhere wait, each booked by its number:\n")
	for _, cmd := range sales {
		fmt.Fprintf(out, "  %s\n", paintProse(p, cmd))
	}
}

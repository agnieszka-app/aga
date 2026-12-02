package cmd

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// booksFXFetchOptions holds the dependencies of books fx-fetch
type booksFXFetchOptions struct {
	client *nbp.Client
}

func newBooksFXFetchCmd() *cobra.Command {
	o := &booksFXFetchOptions{}
	cmd := &cobra.Command{
		Use:   "fx-fetch",
		Short: "Fetch the NBP exchange rates the books need",
		Long: `Fetch from the NBP API the table A rate of each date the books need (the last
table before that date) and store it under inputs/fx/, with the days after it
that had no table. This is the only books command that uses the network; replay
then works from the stored rates, so past months always give the same figures.

Rates for dates that NBP cannot have published yet are skipped. Then it stores
the exchange difference of every payment that can be computed and has none.`,
		Args: cobra.NoArgs,
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.client = nbp.NewClient()
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksFXFetchCmd())
}

// fxRange is one request to NBP and the reference dates it serves, latest first
type fxRange struct {
	currency string
	period   books.Period
	refs     []books.Date
}

func (o *booksFXFetchOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if err := r.RequireClean(ctx); err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}

	ranges, skipped := missingFXRanges(state, booksToday())
	for _, ref := range skipped {
		i18n.Fprintf(s.out, "skipped %s: not published yet\n", ref)
	}

	// only the rate each date uses is kept, with the days after it that had
	// no table; a date already settled by a part written here is skipped
	var fetched []string
	known := state.inputs.FX
	seen := map[string]bool{}
	for _, rg := range ranges {
		doc, err := o.client.Fetch(ctx, rg.currency, rg.period)
		if err != nil {
			return err
		}
		for _, ref := range rg.refs {
			if books.RateSettled(known, rg.currency, ref) {
				continue
			}
			part, ok := books.UsedPart(doc, ref)
			if !ok {
				continue
			}
			if err := writeDocument(r, books.FXPath(part.Currency, part.Covered), part, part.Validate()); err != nil {
				return err
			}
			known = append(known, part)
			if len(part.Rates) == 0 {
				fetched = append(fetched, fmt.Sprintf("%s %s..%s", part.Currency, part.Covered.From, part.Covered.To))
				i18n.Fprintf(s.out, "NBP published no %s rate between %s and %s\n", part.Currency, part.Covered.From, part.Covered.To)
				continue
			}
			rate := part.Rates[0]
			if key := part.Currency + " " + rate.EffectiveDate.String(); !seen[key] {
				seen[key] = true
				fetched = append(fetched, key)
				i18n.Fprintf(s.out, "%s rate of %s: %s (table %s)\n", part.Currency, rate.EffectiveDate, rate.Rate.Text(), rate.Table)
			}
		}
	}
	stored, err := refreshFXDifferences(r)
	if err != nil {
		return err
	}
	if stored > 0 {
		fmt.Fprint(s.out, i18n.N("stored the exchange difference of %d payment(s)\n", stored, stored))
	}
	switch {
	case len(fetched) > 0:
		return commitBooks(ctx, r, s, "fx-fetch "+strings.Join(fetched, ", "), "")
	case stored > 0:
		return commitBooks(ctx, r, s, "fx-fetch: store exchange differences", "")
	}
	i18n.Fprintf(s.out, "All needed rates are stored.\n")
	return nil
}

// refreshFXDifferences keeps aga's stored exchange differences current for
// the sale payments of open months: it writes a missing one, rewrites one the
// computation no longer gives and removes one aga cannot compute any more.
// Differences the user set are left alone. It returns how many payment files
// it changed.
func refreshFXDifferences(r *repo.Repo) (int, error) {
	state, err := loadBooks(r)
	if err != nil {
		return 0, err
	}
	l := state.ledger
	changed := 0
	for _, p := range state.inputs.Payments {
		if p.ForPurchase() || p.Currency == "PLN" || l.IsClosed(p.Date.Month()) {
			continue
		}
		b := p.FXDifference
		if b != nil && b.SetBy == books.SetByUser {
			continue
		}
		computed, ok := l.ComputedFXDifference(state.inputs.FX, p.Invoice, p)
		switch {
		case ok && (b == nil || !b.Same(computed)):
			p.FXDifference = &computed
		case !ok && b != nil:
			p.FXDifference = nil
		default:
			continue
		}
		if err := writeDocument(r, books.PaymentPath(p.Date, p.Invoice, p.Seq), p, p.Validate()); err != nil {
			return 0, err
		}
		changed++
	}
	return changed, nil
}

// missingFXRanges returns the date ranges to fetch so every needed reference
// window is covered, merging overlapping or adjacent windows while a request
// stays within the NBP limit. References whose window reaches today or later
// are returned as skipped: NBP cannot have published those rates yet.
func missingFXRanges(state *booksState, today books.Date) ([]fxRange, []string) {
	var ranges []fxRange
	var skipped []string

	needed := state.ledger.NeededFXDates()
	currencies := make([]string, 0, len(needed))
	for cur := range needed {
		currencies = append(currencies, cur)
	}
	sort.Strings(currencies)

	for _, cur := range currencies {
		var open *books.Period
		var refs []books.Date
		flush := func() {
			if open != nil {
				// latest first, so a date whose part also settles an
				// earlier one (a Sunday and the Saturday before) is
				// written once
				sort.Slice(refs, func(i, j int) bool { return refs[j].Before(refs[i]) })
				ranges = append(ranges, fxRange{currency: cur, period: *open, refs: refs})
				open, refs = nil, nil
			}
		}
		for _, ref := range needed[cur] {
			window := books.ReferenceWindow(ref)
			if books.RateSettled(state.inputs.FX, cur, ref) {
				continue
			}
			if !window.To.Before(today) {
				skipped = append(skipped, i18n.Sprintf("%s rate for %s", cur, ref))
				continue
			}
			if open != nil && !window.From.After(open.To.AddDays(1)) && spanDays(open.From, window.To) <= nbp.MaxRangeDays {
				if open.To.Before(window.To) {
					open.To = window.To
				}
				refs = append(refs, ref)
				continue
			}
			flush()
			w := window
			open = &w
			refs = []books.Date{ref}
		}
		flush()
	}
	return ranges, skipped
}

// spanDays counts the days from from to to, both included
func spanDays(from, to books.Date) int {
	return int(to.Time().Sub(from.Time()).Hours()/24) + 1
}

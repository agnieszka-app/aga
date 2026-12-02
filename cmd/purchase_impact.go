package cmd

import (
	"fmt"
	"io"
	"slices"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// closedVATImpact lists the closed_vat_changed problems the books would have
// with their inputs changed by change, leaving out the ones they have now:
// what the change would do to the closed months, in the books' own words
func closedVATImpact(state *booksState, change func(in *books.Inputs)) []books.Problem {
	in := state.inputs
	in.DomesticPurchases = slices.Clone(in.DomesticPurchases)
	in.Payments = slices.Clone(in.Payments)
	change(&in)
	trial := books.Replay(in, nil, books.ClosedFrom(state.latest))

	have := map[string]bool{}
	for _, p := range state.ledger.Problems {
		if p.Kind == books.KindClosedVATChanged {
			have[p.Subject+"\x00"+p.Message] = true
		}
	}
	var out []books.Problem
	for _, p := range trial.Problems {
		if p.Kind == books.KindClosedVATChanged && !have[p.Subject+"\x00"+p.Message] {
			out = append(out, p)
		}
	}
	return out
}

// withDomesticPurchase is the change that books p at path, in place of the
// purchases stored at path and at the paths removed
func withDomesticPurchase(p books.DomesticPurchase, path string, removed ...string) func(in *books.Inputs) {
	return func(in *books.Inputs) {
		in.DomesticPurchases = slices.DeleteFunc(in.DomesticPurchases, func(s books.StoredDomesticPurchase) bool {
			return s.Path == path || slices.Contains(removed, s.Path)
		})
		in.DomesticPurchases = append(in.DomesticPurchases, books.StoredDomesticPurchase{Invoice: p, Path: path})
	}
}

// printImpact prints what booking a Polish purchase would do to the closed
// months, after its preview
func (imp *purchaseImport) printImpact(out io.Writer) {
	d := imp.doc.domestic
	if d == nil {
		return
	}
	var removed []string
	notBooked := d
	if imp.old != nil {
		removed, notBooked = []string{imp.old.path}, nil
	}
	impact := closedVATImpact(imp.state, withDomesticPurchase(*d, books.PurchasePath(imp.doc.issueYear, imp.doc.id), removed...))
	printPurchaseImpact(out, cli.PainterFor(out), imp.state, impact, notBooked)
}

// printPurchaseImpact prints, before the question, the closed months the
// change would alter, and for a purchase not booked yet whose deduction
// month is closed the later month it may be deducted in
func printPurchaseImpact(out io.Writer, p cli.Painter, state *booksState, impact []books.Problem, notBooked *books.DomesticPurchase) {
	if len(impact) > 0 {
		fmt.Fprint(out, p.Warning(i18n.T("This changes a closed month:"))+"\n")
		for _, problem := range impact {
			fmt.Fprintf(out, "  %s\n", paintProse(p, books.ProblemText(problem)))
		}
	}
	if notBooked == nil {
		return
	}
	if m, ok := state.ledger.OpenDeductionMonth(*notBooked); ok {
		i18n.Fprintf(out, "Or deduct it later, in an open month: in=%s\n", m.String())
	}
}

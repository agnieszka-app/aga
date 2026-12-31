package invoices

import (
	"slices"

	"github.com/agnieszka-app/aga/internal/books"
)

// NextNumber is the next number of a numbering, and the clients whose next
// invoice gets it
type NextNumber struct {
	Pattern Pattern
	Number  string
	// Month is the month of the services, zero when the number does not show
	// it
	Month books.Month
	// Counted says the pattern has a counter; After is the number it counts
	// on from, empty when it begins, and Year and InMonth what it counts in,
	// InMonth 0 for one that restarts per year
	Counted       bool
	After         string
	Year, InMonth int
	// Taken says a number made from the dates alone is in the books already
	Taken bool
	// Profile says it is the profile's numbering, not a client's own;
	// Correction that it is one of correction invoices, and ForAll that no
	// client has another for them
	Profile, Correction, ForAll bool
	// Clients are the ids of the clients whose next invoice gets the number;
	// SharedWith are those with another number from the same counter
	Clients, SharedWith []string
}

// NextNumbers returns the number the next invoice issued on issue gets in
// each numbering in use, as NewSale gives it: the profile's first, also when
// no client follows it, then the clients' own, then the corrections' in the
// same order. existing are the sales the records and the books hold; period
// is the month of the services, nil for the one each client's next invoice is
// for
func NextNumbers(p Profile, clients []Client, existing []Existing, issue books.Date, period *books.Month) ([]NextNumber, error) {
	numbers := numbersOf(existing)
	var out []NextNumber
	next := func(numbering string, month books.Month) (NextNumber, error) {
		pattern, err := ParsePattern(numbering)
		if err != nil {
			return NextNumber{}, err
		}
		n := NextNumber{Pattern: pattern, Number: pattern.Next(issue, month, numbers)}
		if pattern.byService() {
			n.Month = month
		}
		if n.Counted = pattern.counter >= 0; n.Counted {
			n.After, _ = pattern.latest(issue, month, numbers)
			n.Year, n.InMonth = pattern.scope(issue, month)
		} else {
			n.Taken = slices.Contains(numbers, n.Number)
		}
		return n, nil
	}
	add := func(numbering string, month books.Month, client string) error {
		n, err := next(numbering, month)
		if err != nil {
			return err
		}
		n.Profile = numbering == p.Numbering
		i := slices.IndexFunc(out, func(o NextNumber) bool { return o.Pattern.String() == numbering && o.Number == n.Number })
		if i < 0 {
			i = len(out)
			out = append(out, n)
		}
		if client != "" {
			out[i].Clients = append(out[i].Clients, client)
		}
		return nil
	}

	var own []Client
	for _, c := range clients {
		if numberingOf(p, &c) != p.Numbering {
			own = append(own, c)
		} else if err := add(p.Numbering, serviceMonth(c, existing, issue, period), c.ID); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		if err := add(p.Numbering, serviceMonth(Client{}, nil, issue, period), ""); err != nil {
			return nil, err
		}
	}
	for _, c := range own {
		if err := add(c.Numbering, serviceMonth(c, existing, issue, period), c.ID); err != nil {
			return nil, err
		}
	}
	corrections, err := nextCorrections(p, clients, func(numbering string) (NextNumber, error) {
		return next(numbering, serviceMonth(Client{}, nil, issue, period))
	})
	if err != nil {
		return nil, err
	}
	out = append(out, corrections...)
	for i, n := range out {
		for j, o := range out {
			if i != j && n.Counted && !o.Correction && o.Pattern.String() == n.Pattern.String() && o.Year == n.Year && o.InMonth == n.InMonth {
				out[i].SharedWith = append(out[i].SharedWith, o.Clients...)
			}
		}
	}
	return out, nil
}

// nextCorrections are the numberings of correction invoices: the profile's,
// with the clients that follow it, and the clients' own
func nextCorrections(p Profile, clients []Client, next func(string) (NextNumber, error)) ([]NextNumber, error) {
	numberings := []string{p.CorrectionPattern()}
	follow := map[string][]string{}
	for _, c := range clients {
		numbering := CorrectionNumberingOf(p, &c)
		if !slices.Contains(numberings, numbering) {
			numberings = append(numberings, numbering)
		}
		follow[numbering] = append(follow[numbering], c.ID)
	}
	var out []NextNumber
	for i, numbering := range numberings {
		n, err := next(numbering)
		if err != nil {
			return nil, err
		}
		n.Correction, n.Profile, n.ForAll, n.Clients = true, i == 0, len(numberings) == 1, follow[numbering]
		out = append(out, n)
	}
	return out, nil
}

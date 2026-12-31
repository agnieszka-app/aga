package invoices

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/agnieszka-app/aga/internal/books"
)

// Numbered is an invoice as its number is read: the number, the issue date
// and the month its services end, zero when it is not known
type Numbered struct {
	Number  string
	Issue   books.Date
	Service books.Month
}

// Reading is the numbering pattern read from the number of one invoice. The
// number alone seldom settles it, as patterns that write the same number go
// on differently: Restart, Service and Other are the readings the seller's
// other invoices do not rule out, empty when there is none
type Reading struct {
	Pattern Pattern
	// Count is the invoice's counter as its number shows it, empty in a
	// pattern without one; Yearly says the counter restarts per year
	Count  string
	Yearly bool
	// Month is the month (and year) token's source: the issue date's, else
	// the services'; HasMonth is false in a pattern without a month
	HasMonth, ByService bool
	// Restart is the pattern with one counter for the whole year in place of
	// one for each month
	Restart string
	// Service is the pattern with the month of the services in place of the
	// month of issue
	Service string
	// Other is a pattern that reads the number's parts as something else, a
	// month in place of the counter
	Other string
	// PaddingGuessed says the number does not show whether its counter or its
	// month is padded with zeros, being of two digits already
	PaddingGuessed bool
}

// the costs of a reading, by what it takes the number's parts for: the
// lowest is the likeliest
const (
	costNoCounter   = 5  // one invoice for a month or a day
	costDay         = 10 // the counter before the day
	costLiteral     = 30 // digits no token explains
	costGlued       = 8  // a counter without zeros next to a date's digits
	costGluedPadded = 1
	costService     = 1  // the issue date before the services
	costMixed       = 12 // the year of the one, the month of the other
	costMonthCount  = 10 // a counter that is the month's two digits
	costUnpadded    = 1  // {m} for a month of two digits
	costBetween     = 2  // the counter between the month and the year
	// a reading this much dearer is still worth a word
	costMargin = 10

	maxGroups, maxGroupDigits = 6, 12
)

// candidate is a pattern that may have written a number
type candidate struct {
	parts   []string
	cost    int
	literal int
	// what the parts are
	year, month, day, counter string
	count                     string
}

// pattern is the candidate's text
func (c candidate) pattern() string { return strings.Join(c.parts, "") }

// kind tells candidates apart by what they take the parts for, not by the
// date's source or the padding
func (c candidate) kind() string {
	s := strings.ReplaceAll(c.pattern(), ":service", "")
	s = strings.NewReplacer("{mm}", "{m}", "{dd}", "{d}", "{yy}", "{y}", "{yyyy}", "{y}").Replace(s)
	for strings.Contains(s, "nn") {
		s = strings.ReplaceAll(s, "nn", "n")
	}
	return s
}

// ReadPattern reads the numbering pattern out of the number of inv, an
// invoice from another program, with the seller's other invoices to choose
// between the patterns that write it. It reports false when no pattern does,
// or several do with nothing to choose by; every pattern it returns writes
// inv's number for inv's dates
func ReadPattern(inv Numbered, others []Numbered) (Reading, bool) {
	if inv.Issue.IsZero() || !plainNumber(inv.Number) {
		return Reading{}, false
	}
	// a number of so many digits is no invoice counter's, and has too many
	// readings to weigh
	groups := 0
	for _, g := range digitGroups(inv.Number) {
		if unicode.IsDigit(rune(g[0])) {
			groups++
			if len(g) > maxGroupDigits {
				return Reading{}, false
			}
		}
	}
	if groups > maxGroups {
		return Reading{}, false
	}
	type read struct {
		candidate
		pattern Pattern
		score   int
	}
	var fits []read
	best := 0
	for _, c := range candidates(inv) {
		p, err := ParsePattern(c.pattern())
		if err != nil {
			continue
		}
		if _, ok := p.Made(inv.Number, inv.Issue, inv.Service); !ok {
			continue
		}
		score := 0
		for _, o := range others {
			if o.Number != inv.Number && p.Wrote(o) {
				score++
			}
		}
		if p.noCount(inv, others) {
			continue
		}
		best = max(best, score)
		fits = append(fits, read{c, p, score})
	}
	fits = slices.DeleteFunc(fits, func(r read) bool { return r.score < best })
	if len(fits) == 0 {
		return Reading{}, false
	}
	slices.SortStableFunc(fits, func(a, b read) int { return a.cost - b.cost })
	first := fits[0]
	// digits left as text are a guess the other invoices must bear out, and
	// so is a counter next to the day: 123 of 123/122026/31 is more likely
	// the client's number, as few issue so many invoices in a month
	if best == 0 && (first.literal > 0 || first.day != "" && first.counter != "" && first.count[0] != '0' && first.count != "1") {
		return Reading{}, false
	}

	out := Reading{Pattern: first.pattern, Count: first.count, Yearly: first.counter != "" && !first.pattern.monthly,
		HasMonth: first.month != "", ByService: strings.Contains(first.month, ":service")}
	for _, r := range fits[1:] {
		switch {
		case r.kind() == first.kind():
			if out.Service == "" && first.month != "" && !out.ByService && r.year+r.month == serviceForm(first.year)+serviceForm(first.month) && r.counter == first.counter {
				out.Service = r.candidate.pattern()
			}
			if r.year == first.year && serviceForm(r.month) != serviceForm(first.month) || r.counter != first.counter {
				out.PaddingGuessed = true
			}
		case out.Other == "" && r.literal == 0 && r.cost < first.cost+costMargin:
			out.Other = r.candidate.pattern()
		}
	}
	if first.counter != "" && first.pattern.monthly {
		yearly := strings.Replace(first.candidate.pattern(), first.counter, strings.TrimSuffix(first.counter, "}")+":year}", 1)
		switch p, err := ParsePattern(yearly); {
		case err != nil:
		case p.countsOn(append([]Numbered{inv}, others...)):
			out.Pattern, out.Yearly = p, true
			if out.Service != "" {
				out.Service = strings.Replace(out.Service, first.counter, strings.TrimSuffix(first.counter, "}")+":year}", 1)
			}
		case !first.pattern.restarts(append([]Numbered{inv}, others...)):
			out.Restart = yearly
		}
	}
	return out, true
}

// serviceForm is a year or month token's :service form
func serviceForm(token string) string {
	if token == "" || strings.HasSuffix(token, ":service}") {
		return token
	}
	return strings.TrimSuffix(token, "}") + ":service}"
}

// plainNumber reports whether a number can stand in double quotes in any
// shell, and holds nothing a pattern reads as its own
func plainNumber(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && strings.IndexFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !(r >= '0' && r <= '9') && !strings.ContainsRune(" /-_.,:+#()", r)
	}) < 0
}

// Wrote reports whether the pattern writes the number of an invoice; one
// whose service month is not known is judged by the rest of its number
func (p Pattern) Wrote(o Numbered) bool {
	if o.Issue.IsZero() {
		return false
	}
	if o.Service.IsZero() && p.byService() {
		values, ok := p.read(o.Number)
		if !ok {
			return false
		}
		o.Service = o.Issue.Month()
		for i, part := range p.parts {
			if part.service && part.isMonth() && time.Month(values[i]) != o.Service.FirstDay().Time().Month() {
				// the month before is the other month an invoice is issued for
				o.Service = o.Service.Prev()
				break
			}
		}
	}
	_, ok := p.Made(o.Number, o.Issue, o.Service)
	return ok
}

// noCount reports a counter that is none, by the other invoices it reads: all
// show the same one, above 1, as a supplier's number in each of them would
// be, or each shows the day it was issued on
func (p Pattern) noCount(inv Numbered, others []Numbered) bool {
	if p.counter < 0 {
		return false
	}
	values, _ := p.read(inv.Number)
	count := values[p.counter]
	read, same, days, above1 := 0, true, count == inv.Issue.Time().Day(), 0
	if count > 1 {
		above1++
	}
	for _, o := range others {
		if o.Number == inv.Number || !p.Wrote(o) {
			continue
		}
		values, _ := p.read(o.Number)
		n := values[p.counter]
		read++
		same = same && n == count
		days = days && n == o.Issue.Time().Day()
		if n > 1 {
			above1++
		}
	}
	return read > 0 && above1 > 1 && (same || days)
}

// byService reports a token of the month of the services
func (p Pattern) byService() bool {
	return slices.ContainsFunc(p.parts, func(part patternPart) bool { return part.service })
}

// counters are the counters the pattern reads in the numbers of list, by the
// year and month the numbers show
func (p Pattern) counters(list []Numbered) map[int]map[int][]int {
	out := map[int]map[int][]int{}
	seen := map[string]bool{}
	for _, o := range list {
		if seen[o.Number] || !p.Wrote(o) {
			continue
		}
		seen[o.Number] = true
		values, _ := p.read(o.Number)
		year, month := values[p.yearPart], values[p.monthPart]
		if out[year] == nil {
			out[year] = map[int][]int{}
		}
		out[year][month] = append(out[year][month], values[p.counter])
	}
	return out
}

// restarts reports whether list shows the counter begun again within a year:
// a counter no higher than one of an earlier month
func (p Pattern) restarts(list []Numbered) bool {
	for _, months := range p.counters(list) {
		highest := 0
		for m := 1; m <= 12; m++ {
			if len(months[m]) == 0 {
				continue
			}
			if highest > 0 && slices.Min(months[m]) <= highest {
				return true
			}
			highest = max(highest, slices.Max(months[m]))
		}
	}
	return false
}

// countsOn reports whether list shows one counter through the months of a
// year: each month begins right after the one before it, in at least two
func (p Pattern) countsOn(list []Numbered) bool {
	shown := false
	for _, months := range p.counters(list) {
		highest := 0
		for m := 1; m <= 12; m++ {
			if len(months[m]) == 0 {
				continue
			}
			if highest > 0 {
				if slices.Min(months[m]) != highest+1 {
					return false
				}
				shown = true
			}
			highest = slices.Max(months[m])
		}
	}
	return shown
}

// candidates are the patterns that may have written inv's number: each group
// of its digits is the year, the month, the day or the counter, several of
// them written together, or text
func candidates(inv Numbered) []candidate {
	list := []candidate{{}}
	for _, group := range digitGroups(inv.Number) {
		var next []candidate
		for _, c := range list {
			if !unicode.IsDigit(rune(group[0])) {
				next = append(next, c.with(group))
				continue
			}
			lit := c.with(group)
			lit.cost += costLiteral
			lit.literal++
			next = append(append(next, lit), c.read(group, inv, false)...)
		}
		list = next
	}
	out := list[:0]
	for _, c := range list {
		if c.year == "" {
			continue
		}
		if c.counter == "" {
			c.cost += costNoCounter
		}
		if c.month == "" && c.counter == "{nn}" && inv.isMonth(c.count) {
			c.cost += costMonthCount
		}
		if c.month != "" && c.counter != "" {
			at := func(token string) int { return slices.Index(c.parts, token) }
			if n := at(c.counter); (at(c.month) < n) == (n < at(c.year)) {
				c.cost += costBetween
			}
		}
		if y, m := strings.Contains(c.year, ":service"), strings.Contains(c.month, ":service"); c.month != "" && y != m {
			c.cost += costMixed
		} else if y {
			c.cost += costService
		}
		out = append(out, c)
	}
	return out
}

// isMonth reports whether digits are the month of issue or of the services,
// of two digits
func (n Numbered) isMonth(digits string) bool {
	return digits == fmt.Sprintf("%02d", int(n.Issue.Time().Month())) ||
		!n.Service.IsZero() && digits == fmt.Sprintf("%02d", int(n.Service.FirstDay().Time().Month()))
}

// digitGroups splits a number into its runs of digits and the text between
func digitGroups(s string) []string {
	var out []string
	digit := false
	for i, r := range s {
		d := r >= '0' && r <= '9'
		if i == 0 || d != digit {
			out = append(out, "")
		}
		out[len(out)-1] += string(r)
		digit = d
	}
	return out
}

// with is c with one more part
func (c candidate) with(part string) candidate {
	c.parts = append(slices.Clone(c.parts), part)
	return c
}

// read returns c with the digits of group read as tokens in every way the
// dates of inv allow; glued says other tokens of the same group come before
func (c candidate) read(group string, inv Numbered, glued bool) []candidate {
	if group == "" {
		return []candidate{c}
	}
	var out []candidate
	// a date's token at the start, and the rest after it
	take := func(text, token string, field func(*candidate) *string, cost int) {
		if *field(&c) != "" || !strings.HasPrefix(group, text) {
			return
		}
		next := c.with(token)
		*field(&next) = token
		next.cost += cost
		out = append(out, next.read(group[len(text):], inv, true)...)
	}
	yearOf := func(c *candidate) *string { return &c.year }
	monthOf := func(c *candidate) *string { return &c.month }
	dayOf := func(c *candidate) *string { return &c.day }
	issue := inv.Issue.Time()
	type source struct {
		year, month int
		suffix      string
	}
	sources := []source{{issue.Year(), int(issue.Month()), ""}}
	if !inv.Service.IsZero() {
		sources = append(sources, source{inv.Service.Year(), int(inv.Service.FirstDay().Time().Month()), ":service"})
	}
	for _, s := range sources {
		take(fmt.Sprintf("%04d", s.year), "{yyyy"+s.suffix+"}", yearOf, 0)
		take(fmt.Sprintf("%02d", s.year%100), "{yy"+s.suffix+"}", yearOf, 0)
		take(fmt.Sprintf("%02d", s.month), "{mm"+s.suffix+"}", monthOf, 0)
		// a month or a day without zeros only alone: next to other digits it
		// could not be read back
		if m := strconv.Itoa(s.month); !glued && group == m {
			cost := 0
			if s.month > 9 {
				cost = costUnpadded
			}
			take(m, "{m"+s.suffix+"}", monthOf, cost)
		}
	}
	take(fmt.Sprintf("%02d", issue.Day()), "{dd}", dayOf, costDay)
	if d := strconv.Itoa(issue.Day()); !glued && group == d {
		take(d, "{d}", dayOf, costDay+costUnpadded)
	}
	// the counter: the whole rest of the group, or what a date's token
	// follows
	if c.counter == "" {
		for end := 1; end <= len(group); end++ {
			digits, rest := group[:end], group[end:]
			widths := []int{len(digits)}
			if digits[0] != '0' {
				widths = nil
				for w := 1; w <= len(digits); w++ {
					widths = append(widths, w)
				}
			}
			for _, w := range widths {
				next := c.with("{" + strings.Repeat("n", w) + "}")
				next.counter, next.count = next.parts[len(next.parts)-1], digits
				if digits[0] != '0' {
					next.cost += w - 1
				}
				if glued || rest != "" {
					if digits[0] == '0' {
						next.cost += costGluedPadded
					} else {
						next.cost += costGlued
					}
				}
				tails := next.read(rest, inv, true)
				out = append(out, tails...)
			}
		}
	}
	return out
}

// ForCorrections is the pattern of correction numbers that look like the
// pattern's invoices: KOR in place of the letters it begins with, or before
// it, and the date of issue in place of the services', as a correction is
// often issued months after them. A pattern without a counter would give two
// corrections of one day the same number, so a counter takes the place of its day; empty
// when it has none
func (p Pattern) ForCorrections() string {
	s := strings.ReplaceAll(p.raw, ":service}", "}")
	if p.counter < 0 {
		counted := strings.NewReplacer("{dd}", "{n}", "{d}", "{n}").Replace(s)
		if counted == s {
			return ""
		}
		s = counted
	}
	rest := strings.TrimLeftFunc(s, unicode.IsLetter)
	switch {
	case rest == s:
		s = "KOR/" + s
	case strings.HasPrefix(rest, "{"):
		s = "KOR/" + rest
	default:
		s = "KOR" + rest
	}
	if _, err := ParsePattern(s); err != nil || s == p.raw {
		return ""
	}
	return s
}

package invoices

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// Pattern is a parsed numbering pattern such as FV/{yyyy}/{mm}/{nnn}: tokens
// of the issue date ({yyyy} {yy} {mm} {m} {dd} {d}), of the month of the
// services ({yyyy:service} {yy:service} {mm:service} {m:service}) and an
// optional counter {n…}, zero-padded to the number of n. The counter restarts
// per month ({n…:month}) or per year ({n…:year}); without a scope, per month
// when the pattern has a month token, else per year
type Pattern struct {
	raw   string
	parts []patternPart
	re    *regexp.Regexp
	// counter is the index of the counter part, -1 without one
	counter int
	// monthly is the counter's scope: per month, else per year
	monthly bool
	// yearPart and monthPart are the parts the counter's year and month are
	// read from: the issue date's, else the service month's; -1 without one
	yearPart, monthPart int
}

type patternPart struct {
	literal string
	// field is "yyyy", "yy", "mm", "m", "dd", "d" or "n"; empty for a literal
	field   string
	service bool
	// width is the counter's padding
	width int
	name  string // the token as written, for messages
}

// variable reports whether the part's digits vary in number, so that two
// such parts written together cannot be read apart
func (p patternPart) variable() bool {
	return p.field == "m" || p.field == "d" || p.field == "n"
}

func (p patternPart) isYear() bool  { return p.field == "yyyy" || p.field == "yy" }
func (p patternPart) isMonth() bool { return p.field == "mm" || p.field == "m" }

// tokenFields are the date tokens; the year and month ones have a :service
// form
var tokenFields = map[string]bool{"yyyy": true, "yy": true, "mm": true, "m": true, "dd": true, "d": true}

// ParsePattern reads a numbering pattern. It needs a year, or numbers would
// repeat every year; the counter is optional
func ParsePattern(s string) (Pattern, error) {
	p := Pattern{raw: s, counter: -1, yearPart: -1, monthPart: -1}
	seen := map[string]bool{}
	for rest := s; rest != ""; {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			p.addLiteral(rest)
			break
		}
		p.addLiteral(rest[:open])
		end := strings.IndexByte(rest[open:], '}')
		if end < 0 {
			return Pattern{}, i18n.NewError("numbering %q: a { without its }", s)
		}
		name := rest[open+1 : open+end]
		rest = rest[open+end+1:]

		part, err := parseToken(s, name)
		if err != nil {
			return Pattern{}, err
		}
		// the year, the month or the day once per source, one counter
		key := part.field
		switch {
		case part.isYear():
			key = "year"
		case part.isMonth():
			key = "month"
		case part.field == "dd" || part.field == "d":
			key = "day"
		}
		if part.service {
			key += ":service"
		}
		if seen[key] {
			return Pattern{}, i18n.NewError("numbering %q: {%s} occurs more than once", s, name)
		}
		seen[key] = true
		p.parts = append(p.parts, part)
	}

	for i, part := range p.parts {
		switch {
		case part.field == "n":
			p.counter = i
		case part.isYear() && (p.yearPart < 0 || p.parts[p.yearPart].service && !part.service):
			p.yearPart = i
		case part.isMonth() && (p.monthPart < 0 || p.parts[p.monthPart].service && !part.service):
			p.monthPart = i
		}
	}
	if p.yearPart < 0 {
		return Pattern{}, i18n.NewError("numbering %q has no year ({yyyy}, {yy} or their :service form), so its numbers would repeat every year", s)
	}
	if p.counter >= 0 {
		c := p.parts[p.counter]
		_, scope, _ := strings.Cut(c.name, ":")
		switch scope {
		case "month":
			if p.monthPart < 0 {
				return Pattern{}, i18n.NewError("numbering %q: {%s} needs a month placeholder to restart per month", s, c.name)
			}
			p.monthly = true
		case "":
			p.monthly = p.monthPart >= 0
		}
	}
	if err := p.checkGlued(); err != nil {
		return Pattern{}, err
	}
	p.compile()
	return p, nil
}

// parseToken reads the token name of pattern s: a date token with an
// optional :service source, or a counter with an optional :month or :year
// scope
func parseToken(s, name string) (patternPart, error) {
	base, mod, hasMod := strings.Cut(name, ":")
	part := patternPart{name: name}
	switch {
	case base != "" && strings.Trim(base, "n") == "":
		if hasMod && mod != "month" && mod != "year" {
			return part, i18n.NewError("numbering %q: {%s}: the counter restarts per month or per year, not %q", s, name, mod)
		}
		part.field, part.width = "n", len(base)
	case tokenFields[base]:
		if hasMod {
			if mod != "service" {
				return part, i18n.NewError("numbering %q: {%s}: the source is service, not %q", s, name, mod)
			}
			if base == "dd" || base == "d" {
				return part, i18n.NewError("numbering %q: {%s}: only the year and month placeholders have a :service form", s, name)
			}
			part.service = true
		}
		part.field = base
	default:
		return part, i18n.NewError("numbering %q: {%s} is not a placeholder; aga invoice numbering lists them", s, name)
	}
	return part, nil
}

// checkGlued refuses two variable-width tokens with nothing between them but
// digits: their numbers could not be read apart
func (p Pattern) checkGlued() error {
	var first *patternPart
	for i := range p.parts {
		part := &p.parts[i]
		switch {
		case part.field == "":
			if strings.Trim(part.literal, "0123456789") != "" {
				first = nil // a separator
			}
		case part.variable():
			if first != nil {
				return i18n.NewError("numbering %q: {%s} and {%s} touch: their numbers cannot be told apart; put a separator between them or use {mm}/{dd}", p.raw, first.name, part.name)
			}
			first = part
		}
	}
	return nil
}

func (p *Pattern) addLiteral(s string) {
	if s != "" {
		p.parts = append(p.parts, patternPart{literal: s})
	}
}

// compile makes the regexp that reads numbers back
func (p *Pattern) compile() {
	var re strings.Builder
	re.WriteString("^")
	for _, part := range p.parts {
		switch part.field {
		case "":
			re.WriteString(regexp.QuoteMeta(part.literal))
		case "yyyy":
			re.WriteString(`(\d{4})`)
		case "yy", "mm", "dd":
			re.WriteString(`(\d{2})`)
		case "m", "d":
			re.WriteString(`(\d{1,2})`)
		case "n":
			re.WriteString(`(\d{` + strconv.Itoa(part.width) + `,})`)
		}
	}
	re.WriteString("$")
	p.re = regexp.MustCompile(re.String())
}

// String is the pattern as written
func (p Pattern) String() string { return p.raw }

// value is the date value of part for an invoice issued on issue for the
// services of month service
func value(part patternPart, issue books.Date, service books.Month) int {
	year, month := issue.Time().Year(), int(issue.Time().Month())
	if part.service {
		year, month = service.Year(), int(service.FirstDay().Time().Month())
	}
	switch part.field {
	case "yyyy":
		return year
	case "yy":
		return year % 100
	case "mm", "m":
		return month
	}
	return issue.Time().Day()
}

// Format is the number n of the counter for an invoice issued on issue for
// the services of month service
func (p Pattern) Format(issue books.Date, service books.Month, n int) string {
	var b strings.Builder
	for _, part := range p.parts {
		switch part.field {
		case "":
			b.WriteString(part.literal)
		case "yyyy":
			fmt.Fprintf(&b, "%04d", value(part, issue, service))
		case "yy", "mm", "dd":
			fmt.Fprintf(&b, "%02d", value(part, issue, service))
		case "m", "d":
			fmt.Fprintf(&b, "%d", value(part, issue, service))
		case "n":
			fmt.Fprintf(&b, "%0*d", part.width, n)
		}
	}
	return b.String()
}

// read reads the values of the token parts of number, in their order
func (p Pattern) read(number string) ([]int, bool) {
	m := p.re.FindStringSubmatch(number)
	if m == nil {
		return nil, false
	}
	values := make([]int, len(p.parts))
	groups := m[1:]
	for i, part := range p.parts {
		if part.field == "" {
			continue
		}
		v, err := strconv.Atoi(groups[0])
		if err != nil {
			return nil, false // a counter too long for an int
		}
		groups = groups[1:]
		if (part.isMonth() && (v < 1 || v > 12)) || ((part.field == "dd" || part.field == "d") && (v < 1 || v > 31)) {
			return nil, false
		}
		values[i] = v
	}
	return values, true
}

// Made reports whether number is what the pattern writes for an invoice
// issued on issue for the services of month service, and its counter (0
// without one)
func (p Pattern) Made(number string, issue books.Date, service books.Month) (int, bool) {
	values, ok := p.read(number)
	if !ok {
		return 0, false
	}
	n := 0
	if p.counter >= 0 {
		n = values[p.counter]
	}
	return n, p.Format(issue, service, n) == number
}

// Next is the number of the next invoice issued on issue for the services of
// month service: without a counter the formatted number, else the highest
// counter among existing numbers the pattern writes in the same year (and
// month, for a monthly counter) plus one. The year and month are the ones
// the number shows: the issue date's, else the service month's
func (p Pattern) Next(issue books.Date, service books.Month, existing []string) string {
	if p.counter < 0 {
		return p.Format(issue, service, 0)
	}
	_, highest := p.latest(issue, service, existing)
	return p.Format(issue, service, highest+1)
}

// scope is the year, and the month of a monthly counter, that the counter of
// an invoice counts in: the ones its number shows
func (p Pattern) scope(issue books.Date, service books.Month) (year, month int) {
	year = value(p.parts[p.yearPart], issue, service)
	if p.monthly {
		month = value(p.parts[p.monthPart], issue, service)
	}
	return year, month
}

// latest is the existing number with the highest counter among those Next
// counts on from, and that counter; empty and 0 when there is none
func (p Pattern) latest(issue books.Date, service books.Month, existing []string) (string, int) {
	year, month := p.scope(issue, service)
	latest, highest := "", 0
	for _, number := range existing {
		values, ok := p.read(number)
		if !ok || values[p.yearPart] != year || (p.monthly && values[p.monthPart] != month) {
			continue
		}
		if values[p.counter] > highest {
			latest, highest = number, values[p.counter]
		}
	}
	return latest, highest
}

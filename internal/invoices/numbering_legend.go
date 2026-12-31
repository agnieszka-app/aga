package invoices

import (
	"fmt"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// TokenNote describes one placeholder of a numbering pattern: the token as
// written, what it is in a number, empty when none is given, and in words
type TokenNote struct {
	Token, Value, Text string
}

// Describe describes the pattern's placeholders in their order, with what
// they are in number when the pattern reads it
func (p Pattern) Describe(number string) []TokenNote {
	var texts []string
	if m := p.re.FindStringSubmatch(number); m != nil {
		texts = m[1:]
	}
	var out []TokenNote
	for _, part := range p.parts {
		if part.field == "" {
			continue
		}
		n := TokenNote{Token: "{" + part.name + "}", Text: part.describe(p.monthly)}
		if len(texts) > len(out) {
			n.Value = texts[len(out)]
		}
		out = append(out, n)
	}
	return out
}

// describe says what a placeholder stands for; monthly is the counter's scope
func (p patternPart) describe(monthly bool) string {
	switch {
	case p.field == "n" && monthly:
		return i18n.T("the count, starting again every month")
	case p.field == "n":
		return i18n.T("the count, starting again every year")
	case p.isYear() && p.service:
		return i18n.T("the year of the work (when the services end)")
	case p.isYear():
		return i18n.T("the year of issue")
	case p.isMonth() && p.service:
		return i18n.T("the month of the work (when the services end)")
	case p.isMonth():
		return i18n.T("the month of issue")
	}
	return i18n.T("the day of issue")
}

// PlaceholderIssue and PlaceholderMonth are the dates Placeholders shows its
// values for: an invoice issued early in January for the December before
var (
	PlaceholderIssue = books.NewDate(2026, 1, 5)
	PlaceholderMonth = books.NewMonth(2025, 12)
)

// Placeholders lists every placeholder a numbering pattern takes, with what
// invoice 7 of PlaceholderIssue and PlaceholderMonth has for it
func Placeholders() []TokenNote {
	return []TokenNote{
		{"{n}", "7", i18n.T("the count, starting again every month, or every year in a number without a month")},
		{"{nnn}", "007", i18n.T("the count with zeros in front, to as many digits as there are n")},
		{"{n:year}", "7", i18n.T("one count for the whole year")},
		{"{yyyy} {yy}", "2026 26", i18n.T("the year of issue; a pattern needs a year")},
		{"{mm} {m}", "01 1", i18n.T("the month of issue")},
		{"{dd} {d}", "05 5", i18n.T("the day of issue")},
		{"{mm:service} {yyyy:service}", "12 2025", i18n.T("the month and the year of the work (when the services end)")},
	}
}

// TokenTable lays notes out in columns, each line after indent
func TokenTable(notes []TokenNote, indent string) string {
	token, value := 0, 0
	for _, n := range notes {
		token, value = max(token, len(n.Token)), max(value, len(n.Value))
	}
	var b strings.Builder
	for _, n := range notes {
		line := fmt.Sprintf("%s%-*s  ", indent, token, n.Token)
		if value > 0 {
			line += fmt.Sprintf("%-*s  ", value, n.Value)
		}
		b.WriteString(strings.TrimRight(line+n.Text, " ") + "\n")
	}
	return b.String()
}

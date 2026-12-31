package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// numbered is an invoice by its number, issue date and service month, ""
// when that is not known
func numbered(t *testing.T, number, issue, service string) Numbered {
	t.Helper()
	d, err := books.ParseDate(issue)
	require.NoError(t, err)
	n := Numbered{Number: number, Issue: d}
	if service != "" {
		n.Service, err = books.ParseMonth(service)
		require.NoError(t, err)
	}
	return n
}

func TestReadPattern(t *testing.T) {
	tests := []struct {
		number, issue, service           string
		pattern, restart, services, more string
	}{
		{"7/04/2026", "2026-04-30", "2026-04", "{n}/{mm}/{yyyy}", "{n:year}/{mm}/{yyyy}", "{n}/{mm:service}/{yyyy:service}", ""},
		{"FV/2026/04/001", "2026-04-30", "2026-04", "FV/{yyyy}/{mm}/{nnn}", "FV/{yyyy}/{mm}/{nnn:year}", "FV/{yyyy:service}/{mm:service}/{nnn}", ""},
		// issued early in the next month
		{"1/12/2025", "2026-01-02", "2025-12", "{n}/{mm:service}/{yyyy:service}", "{n:year}/{mm:service}/{yyyy:service}", "", ""},
		{"3/05/2026", "2026-05-02", "2026-04", "{n}/{mm}/{yyyy}", "{n:year}/{mm}/{yyyy}", "", ""},
		{"3/05/2026", "2026-05-02", "", "{n}/{mm}/{yyyy}", "{n:year}/{mm}/{yyyy}", "", ""},
		{"FV 12/2026", "2026-04-30", "2026-04", "FV {n}/{yyyy}", "", "", ""},
		// a count or the month
		{"4/2026", "2026-04-30", "2026-04", "{n}/{yyyy}", "", "", "{m}/{yyyy}"},
		{"04/04/2026", "2026-04-30", "2026-04", "{nn}/{mm}/{yyyy}", "{nn:year}/{mm}/{yyyy}", "{nn}/{mm:service}/{yyyy:service}", "{mm}/{nn}/{yyyy}"},
		// a count, not the day
		{"1/04/2026", "2026-04-01", "2026-03", "{n}/{mm}/{yyyy}", "{n:year}/{mm}/{yyyy}", "", ""},
		{"FV/202604/7", "2026-04-30", "2026-04", "FV/{yyyy}{mm}/{n}", "FV/{yyyy}{mm}/{n:year}", "FV/{yyyy:service}{mm:service}/{n}", ""},
		{"FV/0412/09/2026", "2026-09-30", "2026-09", "FV/{nnnn}/{mm}/{yyyy}", "FV/{nnnn:year}/{mm}/{yyyy}", "FV/{nnnn}/{mm:service}/{yyyy:service}", ""},
		{"26/04/3", "2026-04-30", "2026-04", "{yy}/{mm}/{n}", "{yy}/{mm}/{n:year}", "{yy:service}/{mm:service}/{n}", ""},
		{"Usługa #5 (2026)", "2026-04-30", "2026-04", "Usługa #{n} ({yyyy})", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.number+" "+tt.issue, func(t *testing.T) {
			inv := numbered(t, tt.number, tt.issue, tt.service)
			got, ok := ReadPattern(inv, nil)
			require.True(t, ok)
			assert.Equal(t, tt.pattern, got.Pattern.String())
			assert.Equal(t, []string{tt.restart, tt.services, tt.more}, []string{got.Restart, got.Service, got.Other}, "restart, service, other")
			for _, s := range []string{tt.pattern, tt.restart, tt.services, tt.more} {
				if s != "" {
					p, err := ParsePattern(s)
					require.NoError(t, err)
					assert.True(t, p.Wrote(inv), "%s writes the number", s)
				}
			}
		})
	}
}

func TestReadPattern_None(t *testing.T) {
	for name, inv := range map[string]Numbered{
		"no year":                   numbered(t, "A17", "2026-04-30", "2026-04"),
		"another year":              numbered(t, "7/04/2024", "2026-04-30", "2026-04"),
		"two unknown numbers":       numbered(t, "88/2026/5", "2026-04-30", "2026-04"),
		"no issue date":             {Number: "7/04/2026"},
		"a quote":                   numbered(t, `7"/04/2026`, "2026-04-30", "2026-04"),
		"a command":                 numbered(t, "$(ls)/7/2026", "2026-04-30", "2026-04"),
		"a backtick":                numbered(t, "`7`/2026", "2026-04-30", "2026-04"),
		"a brace":                   numbered(t, "{7}/2026", "2026-04-30", "2026-04"),
		"a line break":              numbered(t, "7/\n2026", "2026-04-30", "2026-04"),
		"the month of no zero date": numbered(t, "7/01/0001", "2026-04-30", ""),
		"too long":                  numbered(t, "2026/1234567890123", "2026-04-30", "2026-04"),
		"too many parts":            numbered(t, "1/2/3/4/5/6/2026", "2026-04-30", "2026-04"),
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := ReadPattern(inv, nil)
			assert.False(t, ok, "%s", got.Pattern)
		})
	}
}

// the other invoices choose between the patterns that write the number
func TestReadPattern_Others(t *testing.T) {
	type list [][3]string
	tests := []struct {
		name                       string
		inv                        [3]string
		others                     list
		pattern, restart, services string
		other                      string
	}{
		{"the count starts again", [3]string{"1/04/2026", "2026-04-30", "2026-04"}, list{{"2/03/2026", "2026-03-31", "2026-03"}, {"1/03/2026", "2026-03-30", "2026-03"}},
			"{n}/{mm}/{yyyy}", "", "{n}/{mm:service}/{yyyy:service}", ""},
		{"one count for the year", [3]string{"7/04/2026", "2026-04-30", "2026-04"}, list{{"6/03/2026", "2026-03-31", "2026-03"}, {"5/03/2026", "2026-03-30", "2026-03"}, {"8/05/2026", "2026-05-29", "2026-05"}},
			"{n:year}/{mm}/{yyyy}", "", "{n:year}/{mm:service}/{yyyy:service}", ""},
		{"a gap settles nothing", [3]string{"7/04/2026", "2026-04-30", "2026-04"}, list{{"2/03/2026", "2026-03-31", "2026-03"}},
			"{n}/{mm}/{yyyy}", "{n:year}/{mm}/{yyyy}", "{n}/{mm:service}/{yyyy:service}", ""},
		{"the month of issue", [3]string{"1/04/2026", "2026-04-30", "2026-04"}, list{{"1/03/2026", "2026-03-02", "2026-02"}},
			"{n}/{mm}/{yyyy}", "", "", ""},
		{"the month of the services", [3]string{"1/04/2026", "2026-04-30", "2026-04"}, list{{"1/03/2026", "2026-04-02", "2026-03"}},
			"{n}/{mm:service}/{yyyy:service}", "", "", ""},
		{"the services not known, the month before", [3]string{"1/04/2026", "2026-04-30", "2026-04"}, list{{"1/03/2026", "2026-04-02", ""}},
			"{n}/{mm:service}/{yyyy:service}", "", "", ""},
		{"zeros", [3]string{"12/2026", "2026-04-30", "2026-04"}, list{{"07/2026", "2026-03-31", "2026-03"}},
			"{nn}/{yyyy}", "", "", ""},
		{"no zeros", [3]string{"12/2026", "2026-04-30", "2026-04"}, list{{"7/2026", "2026-03-31", "2026-03"}},
			"{n}/{yyyy}", "", "", ""},
		{"a count, not the month", [3]string{"4/2026", "2026-04-30", "2026-04"}, list{{"3/2026", "2026-04-15", "2026-04"}},
			"{n}/{yyyy}", "", "", ""},
		{"a fixed number, not a count", [3]string{"FV/0412/09/2026", "2026-09-30", "2026-09"}, list{{"FV/0412/08/2026", "2026-08-31", "2026-08"}},
			"FV/0412/{mm}/{yyyy}", "", "FV/0412/{mm:service}/{yyyy:service}", ""},
		{"a fixed number and the day", [3]string{"123/122025/5", "2026-01-05", "2025-12"}, list{{"123/112025/3", "2025-12-03", "2025-11"}, {"123/102025/4", "2025-11-04", "2025-10"}},
			"123/{mm:service}{yyyy:service}/{d}", "", "", ""},
		{"another client's numbers say nothing", [3]string{"7/04/2026", "2026-04-30", "2026-04"}, list{{"N/2026/11", "2026-03-31", "2026-03"}},
			"{n}/{mm}/{yyyy}", "{n:year}/{mm}/{yyyy}", "{n}/{mm:service}/{yyyy:service}", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := numbered(t, tt.inv[0], tt.inv[1], tt.inv[2])
			others := []Numbered{inv} // the books may hold the invoice itself
			for _, o := range tt.others {
				others = append(others, numbered(t, o[0], o[1], o[2]))
			}
			got, ok := ReadPattern(inv, others)
			require.True(t, ok)
			assert.Equal(t, tt.pattern, got.Pattern.String())
			assert.Equal(t, []string{tt.restart, tt.services, tt.other}, []string{got.Restart, got.Service, got.Other}, "restart, service, other")
		})
	}
}

func TestReadPattern_PaddingGuessed(t *testing.T) {
	guessed := func(number, issue, service string, others ...Numbered) bool {
		got, ok := ReadPattern(numbered(t, number, issue, service), others)
		require.True(t, ok)
		return got.PaddingGuessed
	}
	assert.False(t, guessed("7/04/2026", "2026-04-30", "2026-04"))
	assert.True(t, guessed("12/2026", "2026-04-30", "2026-04"), "{n} or {nn}")
	assert.True(t, guessed("3/10/2026", "2026-10-30", "2026-10"), "{mm} or {m}")
	assert.False(t, guessed("3/10/2026", "2026-10-30", "2026-10", numbered(t, "2/09/2026", "2026-09-30", "2026-09")))
}

func TestPatternDescribe(t *testing.T) {
	p, err := ParsePattern("{n}/{mm:service}/{yyyy}")
	require.NoError(t, err)
	assert.Equal(t, []TokenNote{
		{"{n}", "7", "the count, starting again every month"},
		{"{mm:service}", "04", "the month of the work (when the services end)"},
		{"{yyyy}", "2026", "the year of issue"},
	}, p.Describe("7/04/2026"))
	p, err = ParsePattern("A{nnn:year}-{m}-{yy:service}-{d}")
	require.NoError(t, err)
	assert.Equal(t, "  {nnn:year}    the count, starting again every year\n"+
		"  {m}           the month of issue\n"+
		"  {yy:service}  the year of the work (when the services end)\n"+
		"  {d}           the day of issue\n", TokenTable(func() []TokenNote {
		notes := p.Describe("another number")
		return notes
	}(), "  "))
}

// every placeholder listed is one a pattern takes
func TestPlaceholders(t *testing.T) {
	for _, n := range Placeholders() {
		for _, token := range splitTokens(n.Token) {
			_, err := ParsePattern("{yyyy}")
			require.NoError(t, err)
			_, err = parseToken(token, token[1:len(token)-1])
			assert.NoError(t, err, token)
		}
	}
}

func splitTokens(s string) []string {
	var out []string
	start := 0
	for i, r := range s {
		if r == '{' {
			start = i
		}
		if r == '}' {
			out = append(out, s[start:i+1])
		}
	}
	return out
}

func TestPatternForCorrections(t *testing.T) {
	for in, want := range map[string]string{
		"{n}/{mm}/{yyyy}":                    "KOR/{n}/{mm}/{yyyy}",
		"FV/{yyyy}/{mm}/{nnn}":               DefaultCorrectionNumbering,
		"FV {n}/{yyyy}":                      "KOR {n}/{yyyy}",
		"F{yyyy}-{n}":                        "KOR/{yyyy}-{n}",
		"2/{n:year}/{mm}/{yyyy}":             "KOR/2/{n:year}/{mm}/{yyyy}",
		"{n}/{mm:service}/{yyyy:service}":    "KOR/{n}/{mm}/{yyyy}",    // by the date of issue
		"KOR/{n}/{yyyy}":                     "",                       // the invoices' own already
		"123/{mm:service}{yyyy:service}/{d}": "KOR/123/{mm}{yyyy}/{n}", // a count for the day
		"FV/{yyyy}/{mm}/{dd}":                "KOR/{yyyy}/{mm}/{n}",
		"123/{mm}/{yyyy}":                    "", // no count and no day
	} {
		p, err := ParsePattern(in)
		require.NoError(t, err)
		assert.Equal(t, want, p.ForCorrections(), in)
	}
}

// a counter next to the day is taken for one only when the number or the
// other invoices show it is
func TestReadPattern_CountOrClientNumber(t *testing.T) {
	december := books.NewMonth(2026, 12)
	inv := func(number string, day int) Numbered {
		return Numbered{Number: number, Issue: books.NewDate(2026, 12, day), Service: december}
	}
	_, ok := ReadPattern(inv("123/122026/31", 31), nil)
	assert.False(t, ok, "123 is as likely the client's number")
	for number, want := range map[string]string{
		"1/31/12/2026":   "{n}/{dd}/{mm}/{yyyy}",
		"002/31/12/2026": "{nnn}/{dd}/{mm}/{yyyy}",
	} {
		got, ok := ReadPattern(inv(number, 31), nil)
		require.True(t, ok, number)
		assert.Equal(t, want, got.Pattern.String())
	}
	got, ok := ReadPattern(inv("7/31/12/2026", 31), []Numbered{inv("5/30/12/2026", 30), inv("6/30/12/2026", 30)})
	require.True(t, ok)
	assert.Equal(t, "{n}/{dd}/{mm}/{yyyy}", got.Pattern.String())
}

func TestCorrectionsAfter(t *testing.T) {
	const own, monthly, yearly = "K/{n}/{yyyy}", "{n}/{mm}/{yyyy}", "{n}/{yyyy}"
	for _, tt := range []struct{ name, corrections, was, now, want string }{
		{"none set", "", DefaultNumbering, monthly, "KOR/" + monthly},
		{"they go with the old one", "KOR/" + monthly, monthly, yearly, "KOR/" + yearly},
		{"chosen apart", own, monthly, yearly, own},
		{"like another numbering", "KOR/" + yearly, monthly, DefaultNumbering, "KOR/" + yearly},
		{"back to the profile's", "KOR/" + monthly, monthly, "", ""},
		{"chosen apart, back to the profile's", own, monthly, "", own},
		{"none to go with it", "KOR/" + monthly, monthly, "123/{mm}/{yyyy}", "KOR/" + monthly},
		{"no pattern", "", monthly, "{n", ""},
	} {
		assert.Equal(t, tt.want, CorrectionsAfter(tt.corrections, tt.was, tt.now), tt.name)
	}
	assert.True(t, Profile{Numbering: monthly}.CorrectionsFollow())
	assert.True(t, Profile{Numbering: monthly, CorrectionNumbering: "KOR/" + monthly}.CorrectionsFollow())
	assert.False(t, Profile{Numbering: monthly, CorrectionNumbering: own}.CorrectionsFollow())
}

package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustPattern(t *testing.T, s string) Pattern {
	t.Helper()
	p, err := ParsePattern(s)
	require.NoError(t, err)
	return p
}

// december is the service month of an invoice issued on 5 January 2026
var (
	january5 = books.NewDate(2026, 1, 5)
	december = books.NewMonth(2025, 12)
)

func TestPatternFormat(t *testing.T) {
	issue := books.NewDate(2026, 3, 31)
	march := issue.Month()
	assert.Equal(t, "FV/2026/03/001", mustPattern(t, "FV/{yyyy}/{mm}/{nnn}").Format(issue, march, 1))
	assert.Equal(t, "FV/2026/03/1234", mustPattern(t, "FV/{yyyy}/{mm}/{nnn}").Format(issue, march, 1234), "a counter past the width is longer")
	assert.Equal(t, "7/2026", mustPattern(t, "{n}/{yyyy}").Format(issue, march, 7))
	assert.Equal(t, "INV-2026-0042", mustPattern(t, "INV-{yyyy}-{nnnn}").Format(issue, march, 42))

	// literals are matched as written, also characters special in a regexp
	special := mustPattern(t, "F.V+{yyyy}(a){nn}")
	assert.Equal(t, "F.V+2026(a)05", special.Format(issue, march, 5))
	_, ok := special.Made("F.V+2026(a)05", issue, march)
	assert.True(t, ok)
	_, ok = special.Made("FxV+2026(a)05", issue, march)
	assert.False(t, ok)
	assert.Equal(t, "F.V+2026(a)06", special.Next(issue, march, []string{"F.V+2026(a)05", "FVV2026a05"}))
}

func TestPatternTokens(t *testing.T) {
	for pattern, want := range map[string]string{
		// a supplier id, the service month and year, the issue day: no counter
		"123/{mm:service}{yyyy:service}/{d}": "123/122025/5",
		"{yyyy}-{mm}-{dd}":                   "2026-01-05",
		"{yy}-{m}-{d}":                       "26-1-5",
		"{yyyy:service}-{mm:service}":        "2025-12",
		"{yy:service}-{m:service}":           "25-12",
		// inFakt's formats
		"{n}/{mm}/{yyyy}":      "7/01/2026",
		"{yyyy}/{mm}/{n}":      "2026/01/7",
		"{mm}/{n}/{yyyy}":      "01/7/2026",
		"{n}/{yyyy}":           "7/2026",
		"{yyyy}/{n}":           "2026/7",
		"{n:year}/{mm}/{yyyy}": "7/01/2026",
	} {
		assert.Equal(t, want, mustPattern(t, pattern).Format(january5, december, 7), pattern)
	}
}

func TestPatternNextPerMonth(t *testing.T) {
	p := mustPattern(t, "FV/{yyyy}/{mm}/{nnn}")
	existing := []string{
		"FV/2026/10/001", "FV/2026/10/003", // the highest of October counts, gaps are not filled
		"FV/2026/09/007",      // another month
		"FV/2025/10/009",      // another year
		"123/092026/5",        // an inFakt number
		"FV/2026/10/1",        // not padded: not one the pattern writes
		"FV/2026/10/004/KOR",  // a longer number
		"FV/2026/10/0002",     // a counter written longer than the width counts
		"XFV/2026/10/099",     // a prefix
		"FV/2026/10/099 copy", // a suffix
	}
	october := books.NewMonth(2026, 10)
	assert.Equal(t, "FV/2026/10/004", p.Next(books.NewDate(2026, 10, 31), october, existing))
	assert.Equal(t, "FV/2026/11/001", p.Next(books.NewDate(2026, 11, 2), october, existing), "a new month starts at 1")
	assert.Equal(t, "FV/2026/10/001", p.Next(books.NewDate(2026, 10, 31), october, nil))
}

func TestPatternNextPerYear(t *testing.T) {
	p := mustPattern(t, "{nnn}/{yyyy}")
	existing := []string{"001/2026", "014/2026", "200/2025"}
	assert.Equal(t, "015/2026", p.Next(books.NewDate(2026, 12, 1), books.NewMonth(2026, 11), existing), "the counter runs through the year")
	assert.Equal(t, "001/2027", p.Next(books.NewDate(2027, 1, 5), books.NewMonth(2026, 12), existing))

	// a yearly counter beside the month, as inFakt's "nr faktury w roku / miesiąc / rok"
	p = mustPattern(t, "{n:year}/{mm}/{yyyy}")
	assert.Equal(t, "3/02/2026", p.Next(books.NewDate(2026, 2, 3), books.NewMonth(2026, 1), []string{"1/01/2026", "2/01/2026", "9/12/2025"}))
}

func TestPatternNextScope(t *testing.T) {
	// the counter's year and month are the ones the number shows
	service := mustPattern(t, "{n}/{mm:service}/{yyyy:service}")
	assert.Equal(t, "3/12/2025", service.Next(january5, december, []string{"1/12/2025", "2/12/2025", "7/11/2025"}), "per service month")

	mixed := mustPattern(t, "{yyyy}/{mm:service}/{n}")
	assert.Equal(t, "2026/12/2", mixed.Next(january5, december, []string{"2026/12/1", "2026/11/5", "2025/12/9"}), "issue year, service month")

	both := mustPattern(t, "{yyyy}/{yyyy:service}/{n:year}")
	assert.Equal(t, "2026/2025/10", both.Next(january5, december, []string{"2026/2025/3", "2026/2024/9", "2025/2025/7"}),
		"the issue year wins: 2026/2024/9 is of the same year")

	// without a counter the number is the dates alone
	none := mustPattern(t, "123/{mm:service}{yyyy:service}/{d}")
	assert.Equal(t, "123/122025/5", none.Next(january5, december, []string{"123/122025/5"}), "a used number is refused by the caller, not changed")
}

func TestPatternMade(t *testing.T) {
	p := mustPattern(t, "FV/{yyyy}/{mm}/{nnn}")
	october31 := books.NewDate(2026, 10, 31)
	n, ok := p.Made("FV/2026/10/007", october31, october31.Month())
	assert.True(t, ok)
	assert.Equal(t, 7, n)
	n, ok = p.Made("FV/2026/10/1000", october31, october31.Month())
	assert.True(t, ok)
	assert.Equal(t, 1000, n)
	for _, number := range []string{"FV/2026/09/007", "FV/2026/10/01", "FV/26/10/001", "fv/2026/10/001", "123/092026/5"} {
		_, ok := p.Made(number, october31, october31.Month())
		assert.False(t, ok, number)
	}
	assert.Equal(t, "FV/{yyyy}/{mm}/{nnn}", p.String())

	none := mustPattern(t, "123/{mm:service}{yyyy:service}/{d}")
	_, ok = none.Made("123/122025/5", january5, december)
	assert.True(t, ok)
	_, ok = none.Made("123/122025/6", january5, december)
	assert.False(t, ok, "another issue day")
	_, ok = none.Made("123/132025/5", january5, december)
	assert.False(t, ok, "no month 13")
}

func TestParsePatternValid(t *testing.T) {
	// today's patterns, glued ones included, stay valid
	for _, s := range []string{"FV/{yyyy}/{mm}/{nnn}", "{n}{yyyy}", "{yyyy}{nnn}", "{n}{mm}{yyyy}", "{nnn}/{yyyy}",
		"123/{mm:service}{yyyy:service}/{d}", "{m}{yyyy}", "{yy:service}/{n}", "{n:month}/{m:service}/{yyyy}"} {
		_, err := ParsePattern(s)
		assert.NoError(t, err, s)
	}
}

func TestParsePatternErrors(t *testing.T) {
	tests := []struct{ pattern, want string }{
		{"FV/{mm}/{nnn}", `numbering "FV/{mm}/{nnn}" has no year ({yyyy}, {yy} or their :service form), so its numbers would repeat every year`},
		{"FV/{yyyy}/{q}/{nnn}", "{q} is not a token; use {yyyy} {yy} {mm} {m} {dd} {d}, the :service form of the year and month tokens, and a counter {n…}"},
		{"FV/{yyyy}/{}/{nnn}", "{} is not a token"},
		{"FV/{yyyy}/{nnn", "a { without its }"},
		{"FV/{yyyy}/{nnn}/{nn}", "{nn} occurs more than once"},
		{"{yyyy}/{yyyy}/{n}", "{yyyy} occurs more than once"},
		{"{yyyy}/{yy}/{n}", "{yy} occurs more than once"},
		{"{yyyy}/{mm:servise}", `{mm:servise}: the source is service, not "servise"`},
		{"{yyyy}/{dd:service}", "{dd:service}: only the year and month tokens have a :service form"},
		{"{yyyy}/{nnn:quarter}", `{nnn:quarter}: the counter restarts per month or per year, not "quarter"`},
		{"{yyyy}/{n:month}", "{n:month} needs a month token to restart per month"},
		{"{yyyy}/{m}{d}", "{m} and {d} touch: their numbers cannot be told apart; put a separator between them or use {mm}/{dd}"},
		{"{yyyy}/{nnn}{d}", "{nnn} and {d} touch"},
		{"{m}{yyyy}{d}", "{m} and {d} touch"},
		{"{yyyy}/{m}0{d}", "{m} and {d} touch"},
		{"", "has no year"},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			_, err := ParsePattern(tt.pattern)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestProfileValidateNumbering(t *testing.T) {
	p := exampleProfile(t)
	p.Numbering = "FV/{nnn}"
	assert.True(t, containsText(texts(p.Validate()), ProfilePath+`: numbering "FV/{nnn}" has no year`))
}

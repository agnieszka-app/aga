package fa3

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// AmountWords is an amount in words as invoices print it, in Polish and in
// English: the whole units in words, the cents as a fraction of 100, such as
// "pięć tysięcy EUR 0/100"
type AmountWords struct {
	PL string `json:"pl"`
	EN string `json:"en"`
}

// maxWordsAmount is the largest amount InWords writes, below a trillion
var maxWordsAmount = decimal.New(1, 12)

// InWords writes amount in currency in words
func InWords(amount books.Money, currency string) (AmountWords, error) {
	d := amount.Round(2)
	if d.IsNegative() || d.GreaterThanOrEqual(maxWordsAmount) {
		return AmountWords{}, i18n.NewError("amount %s cannot be written in words", d.StringFixed(2))
	}
	whole := d.Truncate(0)
	cents := d.Sub(whole).Shift(2).IntPart()
	n := whole.IntPart()
	fraction := fmt.Sprintf("%s %d/100", currency, cents)
	return AmountWords{
		PL: polishWords(n) + " " + fraction,
		EN: capitalize(englishWords(n)) + " " + fraction,
	}, nil
}

var (
	plUnits    = []string{"zero", "jeden", "dwa", "trzy", "cztery", "pięć", "sześć", "siedem", "osiem", "dziewięć"}
	plTeens    = []string{"dziesięć", "jedenaście", "dwanaście", "trzynaście", "czternaście", "piętnaście", "szesnaście", "siedemnaście", "osiemnaście", "dziewiętnaście"}
	plTens     = []string{"", "", "dwadzieścia", "trzydzieści", "czterdzieści", "pięćdziesiąt", "sześćdziesiąt", "siedemdziesiąt", "osiemdziesiąt", "dziewięćdziesiąt"}
	plHundreds = []string{"", "sto", "dwieście", "trzysta", "czterysta", "pięćset", "sześćset", "siedemset", "osiemset", "dziewięćset"}
	// plScales are the words of a thousand, a million and a billion: one, two
	// to four (not 12 to 14), and the rest
	plScales = [][3]string{
		{"tysiąc", "tysiące", "tysięcy"},
		{"milion", "miliony", "milionów"},
		{"miliard", "miliardy", "miliardów"},
	}
)

// polishWords writes n, below a trillion, in Polish words
func polishWords(n int64) string {
	if n == 0 {
		return plUnits[0]
	}
	var parts []string
	groups := splitThousands(n)
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		if g == 0 {
			continue
		}
		if i == 0 {
			parts = append(parts, polishGroup(g))
			continue
		}
		scale := plScales[i-1]
		switch tens, unit := g%100, g%10; {
		case g == 1:
			parts = append(parts, scale[0]) // "tysiąc", not "jeden tysiąc"
		case unit >= 2 && unit <= 4 && (tens < 12 || tens > 14):
			parts = append(parts, polishGroup(g), scale[1])
		default:
			parts = append(parts, polishGroup(g), scale[2])
		}
	}
	return strings.Join(parts, " ")
}

// polishGroup writes 1 to 999
func polishGroup(g int64) string {
	var parts []string
	if h := g / 100; h > 0 {
		parts = append(parts, plHundreds[h])
	}
	switch rest := g % 100; {
	case rest >= 10 && rest < 20:
		parts = append(parts, plTeens[rest-10])
	default:
		if t := rest / 10; t > 0 {
			parts = append(parts, plTens[t])
		}
		if u := rest % 10; u > 0 {
			parts = append(parts, plUnits[u])
		}
	}
	return strings.Join(parts, " ")
}

var (
	enUnits  = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	enTeens  = []string{"ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
	enTens   = []string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
	enScales = []string{"thousand", "million", "billion"}
)

// englishWords writes n, below a trillion, in English words, with "and"
// after the hundreds and before a last group below a hundred, as British
// English writes amounts
func englishWords(n int64) string {
	if n == 0 {
		return enUnits[0]
	}
	var parts []string
	groups := splitThousands(n)
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		if g == 0 {
			continue
		}
		words := englishGroup(g)
		if i == 0 && g < 100 && len(parts) > 0 {
			words = "and " + words
		}
		if i > 0 {
			words += " " + enScales[i-1]
		}
		parts = append(parts, words)
	}
	return strings.Join(parts, " ")
}

// englishGroup writes 1 to 999
func englishGroup(g int64) string {
	var parts []string
	if h := g / 100; h > 0 {
		parts = append(parts, enUnits[h], "hundred")
	}
	rest := g % 100
	if rest == 0 {
		return strings.Join(parts, " ")
	}
	if len(parts) > 0 {
		parts = append(parts, "and")
	}
	switch t, u := rest/10, rest%10; {
	case rest < 10:
		parts = append(parts, enUnits[rest])
	case rest < 20:
		parts = append(parts, enTeens[rest-10])
	case u == 0:
		parts = append(parts, enTens[t])
	default:
		parts = append(parts, enTens[t]+"-"+enUnits[u])
	}
	return strings.Join(parts, " ")
}

// splitThousands splits n into groups of three digits, the lowest first
func splitThousands(n int64) []int64 {
	var groups []int64
	for ; n > 0; n /= 1000 {
		groups = append(groups, n%1000)
	}
	return groups
}

func capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

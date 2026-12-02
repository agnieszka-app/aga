package formview

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// format prints v as a box of kind k shows it; a value that is not of its
// kind is printed as the file has it
func format(v string, k Kind) string {
	if v == "" {
		return ""
	}
	switch k {
	case Text:
		return strings.ToUpper(v)
	case Amount:
		return formatAmount(v)
	case Rate:
		if d, err := decimal.NewFromString(v); err == nil {
			return strings.Replace(d.StringFixed(2), ".", ",", 1)
		}
	case Date:
		if t, err := time.Parse("2006-01-02", v); err == nil {
			return t.Format("02-01-2006")
		}
	case Month:
		if t, err := time.Parse("2006-01", v); err == nil {
			return t.Format("01 2006")
		}
	case Tick:
		switch v {
		case "true", "1":
			return "X"
		case "false", "0":
			return ""
		}
	}
	return v
}

// formatAmount prints an amount as the form does: 1 234,56, the thousands
// apart by a no-break space
func formatAmount(v string) string {
	d, err := decimal.NewFromString(v)
	if err != nil {
		return v
	}
	s := d.Abs().StringFixed(2)
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	if d.IsNegative() {
		b.WriteByte('-')
	}
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(" ")
		}
		b.WriteRune(c)
	}
	b.WriteString(",")
	b.WriteString(frac)
	return b.String()
}

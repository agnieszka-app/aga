// Package books keeps git-backed books for a ryczałt taxpayer: versioned input
// documents, a pure replay that derives the revenue register and monthly
// figures, and closed-period snapshots.
package books

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// Every value in a books document is a JSON string in one canonical form, so the
// same facts always produce the same bytes. The types below marshal themselves
// and ignore decimal.MarshalJSONWithoutQuotes, which other packages set globally.

// Money is an amount with at most two decimal places, written as "1234.50"
type Money struct{ decimal.Decimal }

// Rate is an exchange rate, written with four decimal places as NBP publishes it
type Rate struct{ decimal.Decimal }

// Fraction is a dimensionless factor such as a contribution rate, written in its
// shortest form ("0.0975")
type Fraction struct{ decimal.Decimal }

// WholePLN is an amount rounded to whole złoty, written as an integer string
type WholePLN struct{ decimal.Decimal }

// NewMoney wraps d without rounding
func NewMoney(d decimal.Decimal) Money { return Money{d} }

// NewRate wraps d
func NewRate(d decimal.Decimal) Rate { return Rate{d} }

// NewFraction wraps d
func NewFraction(d decimal.Decimal) Fraction { return Fraction{d} }

// NewWholePLN rounds d to whole złoty, half up
func NewWholePLN(d decimal.Decimal) WholePLN { return WholePLN{RoundWholePLN(d)} }

// RoundGrosze rounds to two decimal places, halves away from zero
func RoundGrosze(d decimal.Decimal) decimal.Decimal { return d.Round(2) }

// RoundWholePLN rounds to whole złoty, halves away from zero (Ordynacja
// podatkowa art. 63: below 50 groszy down, 50 groszy and more up)
func RoundWholePLN(d decimal.Decimal) decimal.Decimal { return d.Round(0) }

func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(m.StringFixed(2)) }

func (m *Money) UnmarshalJSON(b []byte) error {
	d, err := decodeDecimal(b)
	if err != nil {
		return err
	}
	if d.Exponent() < -2 && !d.Equal(d.Round(2)) {
		return i18n.NewError("amount %s has more than 2 decimal places", d)
	}
	m.Decimal = d
	return nil
}

// Text is the rate as aga writes and shows it: at least 4 decimals, as NBP
// publishes most rates, and every decimal it has beyond them, as NBP gives
// the rate of a unit of JPY, HUF or IDR with 6 or more
func (r Rate) Text() string {
	places := int32(4)
	if s := r.Decimal.String(); strings.Contains(s, ".") {
		if n := int32(len(s) - strings.IndexByte(s, '.') - 1); n > places {
			places = n
		}
	}
	return r.StringFixed(places)
}

func (r Rate) MarshalJSON() ([]byte, error) { return json.Marshal(r.Text()) }

func (r *Rate) UnmarshalJSON(b []byte) error {
	d, err := decodeDecimal(b)
	if err != nil {
		return err
	}
	if !d.IsPositive() {
		return i18n.NewError("rate %s must be positive", d)
	}
	r.Decimal = d
	return nil
}

func (f Fraction) MarshalJSON() ([]byte, error) { return json.Marshal(f.String()) }

func (f *Fraction) UnmarshalJSON(b []byte) error {
	d, err := decodeDecimal(b)
	if err != nil {
		return err
	}
	f.Decimal = d
	return nil
}

func (w WholePLN) MarshalJSON() ([]byte, error) { return json.Marshal(w.StringFixed(0)) }

func (w *WholePLN) UnmarshalJSON(b []byte) error {
	d, err := decodeDecimal(b)
	if err != nil {
		return err
	}
	if !d.Equal(d.Truncate(0)) {
		return i18n.NewError("whole PLN amount %s has decimal places", d)
	}
	w.Decimal = d
	return nil
}

// decodeDecimal reads a decimal from a JSON string; bare JSON numbers are
// rejected so documents never depend on float parsing
func decodeDecimal(b []byte) (decimal.Decimal, error) {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return decimal.Decimal{}, i18n.NewError("expected a decimal string, got %s", b)
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Decimal{}, i18n.NewError("invalid decimal %q", s)
	}
	return d, nil
}

// Date is a calendar date without time or zone, written as "2006-01-02"
type Date struct{ t time.Time }

const dateLayout = "2006-01-02"

// NewDate returns the date for year, month, day
func NewDate(year int, month time.Month, day int) Date {
	return Date{time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

// ParseDate parses "2006-01-02"
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return Date{}, i18n.NewError("invalid date %q, expected YYYY-MM-DD", s)
	}
	return Date{t}, nil
}

// IsZero reports whether d was never set
func (d Date) IsZero() bool { return d.t.IsZero() }

// String returns "2006-01-02"
func (d Date) String() string { return d.t.Format(dateLayout) }

// Time returns d as midnight UTC
func (d Date) Time() time.Time { return d.t }

// AddDays returns d moved by n days
func (d Date) AddDays(n int) Date { return Date{d.t.AddDate(0, 0, n)} }

// Before reports whether d is strictly before o
func (d Date) Before(o Date) bool { return d.t.Before(o.t) }

// After reports whether d is strictly after o
func (d Date) After(o Date) bool { return d.t.After(o.t) }

// Month returns the month d falls in
func (d Date) Month() Month { return Month{year: d.t.Year(), month: d.t.Month()} }

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return i18n.NewError("expected a date string")
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Month is a calendar month, written as "2006-01"
type Month struct {
	year  int
	month time.Month
}

const monthLayout = "2006-01"

// NewMonth returns the month for year and month
func NewMonth(year int, month time.Month) Month { return Month{year: year, month: month} }

// ParseMonth parses "2006-01"
func ParseMonth(s string) (Month, error) {
	t, err := time.Parse(monthLayout, s)
	if err != nil {
		return Month{}, i18n.NewError("invalid month %q, expected YYYY-MM", s)
	}
	return Month{year: t.Year(), month: t.Month()}, nil
}

// IsZero reports whether m was never set
func (m Month) IsZero() bool { return m.year == 0 }

// Year returns the year of m
func (m Month) Year() int { return m.year }

// String returns "2006-01"
func (m Month) String() string { return fmt.Sprintf("%04d-%02d", m.year, int(m.month)) }

// FirstDay returns the first day of m
func (m Month) FirstDay() Date { return NewDate(m.year, m.month, 1) }

// LastDay returns the last day of m
func (m Month) LastDay() Date { return m.Next().FirstDay().AddDays(-1) }

// Next returns the following month
func (m Month) Next() Month { return m.FirstDay().AddMonths(1).Month() }

// Prev returns the preceding month
func (m Month) Prev() Month { return m.FirstDay().AddMonths(-1).Month() }

// Compare returns -1, 0 or 1 as m is before, equal to or after o
func (m Month) Compare(o Month) int {
	switch {
	case m.year != o.year:
		return compareInts(m.year, o.year)
	default:
		return compareInts(int(m.month), int(o.month))
	}
}

// Before reports whether m is strictly before o
func (m Month) Before(o Month) bool { return m.Compare(o) < 0 }

// Day returns day n of m
func (m Month) Day(n int) Date { return NewDate(m.year, m.month, n) }

// Quarter returns the number of m's quarter, 1 to 4
func (m Month) Quarter() int { return (int(m.month)-1)/3 + 1 }

// QuarterStart returns the first month of m's quarter
func (m Month) QuarterStart() Month { return NewMonth(m.year, time.Month((m.Quarter()-1)*3+1)) }

// QuarterEnd returns the third month of m's quarter
func (m Month) QuarterEnd() Month { return NewMonth(m.year, time.Month(m.Quarter()*3)) }

// IsQuarterStart reports whether m opens a quarter
func (m Month) IsQuarterStart() bool { return m == m.QuarterStart() }

// IsQuarterEnd reports whether m closes a quarter
func (m Month) IsQuarterEnd() bool { return m == m.QuarterEnd() }

// QuarterLabel names m's quarter, as 2026-Q4
func (m Month) QuarterLabel() string { return fmt.Sprintf("%04d-Q%d", m.year, m.Quarter()) }

func (m Month) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

func (m *Month) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return i18n.NewError("expected a month string")
	}
	parsed, err := ParseMonth(s)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// AddMonths returns d moved by n months; only used on first days, so it never
// overflows into the following month
func (d Date) AddMonths(n int) Date { return Date{d.t.AddDate(0, n, 0)} }

func compareInts(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

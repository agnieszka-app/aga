package types

import (
	"os"
	"time"
)

// Today returns the current calendar date with no time component.
//
// Dates in aga are calendar dates, not instants: an invoice is issued on a
// day, not at a moment. Every stored date is parsed with time.Parse, which
// yields midnight UTC, so a default built from time.Now() carried a wall clock
// that no parsed date could ever match. Comparing the two rejected a same-day
// due date at any time after midnight — in every timezone, UTC included.
//
// The calendar day is taken in the local zone, since that is the day the user
// believes it is, and rendered at midnight UTC to match the parsed form. Taking
// the UTC calendar day instead would stamp yesterday's date on an invoice
// issued early in the morning east of Greenwich.
//
// AGA_TODAY (YYYY-MM-DD) pins the date, so tests that run the binary get the
// same output every day; a malformed value is ignored here and rejected at
// startup by the root command.
func Today() time.Time {
	if d, ok, err := ParseToday(os.Getenv(TodayEnv)); ok && err == nil {
		return d
	}
	return StartOfDay(time.Now())
}

// TodayEnv names the variable that pins Today to a fixed date
const TodayEnv = "AGA_TODAY"

// ParseToday parses an AGA_TODAY value; ok is false when it is empty
func ParseToday(v string) (d time.Time, ok bool, err error) {
	if v == "" {
		return time.Time{}, false, nil
	}
	d, err = time.Parse("2006-01-02", v)
	return d, true, err
}

// StartOfDay strips the time component from t, keeping t's calendar date as
// observed in its own location and returning it at midnight UTC.
func StartOfDay(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

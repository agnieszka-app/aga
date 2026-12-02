package types

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withZone forces the local zone for the duration of a test.
//
// t.Setenv("TZ", ...) is deliberately not used: Go resolves time.Local once per
// process and caches it, so only the first test in a binary to touch local time
// would see any effect. A later test setting TZ would assert nothing while still
// reporting PASS. Assigning time.Local directly is deterministic and needs no
// tzdata, at the cost of ruling out t.Parallel.
func withZone(t *testing.T, offsetHours int) {
	t.Helper()

	// the real clock: AGA_TODAY would pin Today
	t.Setenv(TodayEnv, "")
	original := time.Local
	time.Local = time.FixedZone("test", offsetHours*60*60)
	t.Cleanup(func() { time.Local = original })
}

func TestToday_ReturnsLocalCalendarDateAtMidnightUTC(t *testing.T) {
	tests := []struct {
		name        string
		offsetHours int
	}{
		{name: "east of UTC (Warsaw in summer)", offsetHours: 2},
		{name: "far east (Kiritimati)", offsetHours: 14},
		{name: "west of UTC (US Pacific)", offsetHours: -8},
		{name: "far west (Baker Island)", offsetHours: -12},
		{name: "UTC itself", offsetHours: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withZone(t, tt.offsetHours)

			today := Today()
			wantYear, wantMonth, wantDay := time.Now().Date()

			gotYear, gotMonth, gotDay := today.Date()
			assert.Equal(t, wantYear, gotYear)
			assert.Equal(t, wantMonth, gotMonth)
			assert.Equal(t, wantDay, gotDay, "must be the calendar day the user sees locally")

			assert.Equal(t, time.UTC, today.Location(), "must be rendered in UTC to match parsed dates")
			assert.Zero(t, today.Hour())
			assert.Zero(t, today.Minute())
			assert.Zero(t, today.Second())
			assert.Zero(t, today.Nanosecond())
		})
	}
}

// the regression: a date parsed from storage and the default "today" must be
// directly comparable, so a same-day due date is not rejected
func TestToday_ComparesEqualToParsedSameDate(t *testing.T) {
	for _, offset := range []int{2, -8, 0, 14, -12} {
		t.Run(time.FixedZone("", offset*3600).String(), func(t *testing.T) {
			withZone(t, offset)

			today := Today()
			parsed, err := time.Parse("2006-01-02", today.Format("2006-01-02"))
			require.NoError(t, err)

			assert.True(t, today.Equal(parsed), "today must equal the same date parsed from storage")
			assert.False(t, parsed.Before(today), "a same-day due date must not look earlier than today")
			assert.False(t, today.After(parsed), "today must not look later than a same-day due date")
		})
	}
}

func TestToday_AGA_TODAY(t *testing.T) {
	withZone(t, 2)
	t.Setenv(TodayEnv, "2026-01-20")
	assert.Equal(t, time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC), Today())

	t.Setenv(TodayEnv, "20.01.2026")
	assert.Equal(t, StartOfDay(time.Now()), Today(), "a malformed value falls back to the real clock")

	_, ok, err := ParseToday("")
	assert.False(t, ok)
	assert.NoError(t, err)
	_, ok, err = ParseToday("2026-13-01")
	assert.True(t, ok)
	assert.Error(t, err)
}

func TestStartOfDay(t *testing.T) {
	tests := []struct {
		name  string
		input time.Time
		want  string
	}{
		{
			name:  "strips a wall clock",
			input: time.Date(2026, 8, 10, 16, 39, 42, 123, time.UTC),
			want:  "2026-08-10",
		},
		{
			name:  "already midnight is unchanged",
			input: time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC),
			want:  "2026-08-10",
		},
		{
			name:  "keeps the calendar day of the input's own zone",
			input: time.Date(2026, 8, 10, 1, 0, 0, 0, time.FixedZone("east", 2*60*60)),
			want:  "2026-08-10",
		},
		{
			name:  "late evening west of UTC keeps its own day, not the UTC day",
			input: time.Date(2026, 8, 10, 20, 0, 0, 0, time.FixedZone("west", -8*60*60)),
			want:  "2026-08-10",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StartOfDay(tt.input)

			assert.Equal(t, tt.want, got.Format("2006-01-02"))
			assert.Equal(t, time.UTC, got.Location())
			assert.Zero(t, got.Hour())
		})
	}
}

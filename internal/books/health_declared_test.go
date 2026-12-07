package books

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHealthDeclaredValidate(t *testing.T) {
	recorded := mustDate("2026-01-20")
	for _, tc := range []struct {
		name string
		h    HealthDeclared
		want string
	}{
		{"whole year", HealthDeclared{Year: 2025, Amount: NewMoney(dec("9233.16")), RecordedOn: recorded}, ""},
		{"zero", HealthDeclared{Year: 2025, Amount: NewMoney(dec("0")), RecordedOn: recorded}, ""},
		{"no recorded_on", HealthDeclared{Year: 2025, Amount: NewMoney(dec("9233.16"))}, "year and recorded_on are required"},
		{"no year", HealthDeclared{Amount: NewMoney(dec("9233.16")), RecordedOn: recorded}, "year and recorded_on are required"},
		{"negative", HealthDeclared{Year: 2025, Amount: NewMoney(dec("-1")), RecordedOn: recorded}, "amount cannot be negative"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probs := tc.h.Validate()
			if tc.want == "" {
				assert.Empty(t, probs)
				return
			}
			require.Len(t, probs, 1)
			assert.Equal(t, tc.want, probs[0].Message)
		})
	}
}

func TestLoadHealthDeclared(t *testing.T) {
	fsys := validInputsFS()
	fsys[HealthDeclaredPath(2025)] = &fstest.MapFile{Data: []byte(`{"schema":"health-declared/v1","year":2025,"amount":"9233.16","recorded_on":"2026-01-20"}`)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.Len(t, in.HealthDeclared, 1)
	assert.Equal(t, "9233.16", in.HealthDeclared[0].Amount.StringFixed(2))
	assert.Equal(t, "9233.16", Replay(in, nil, nil).HealthDeclared[2025].Amount.StringFixed(2))

	fsys[HealthDeclaredPath(2024)] = &fstest.MapFile{Data: []byte(`{"schema":"health-declared/v1","year":2025,"amount":"9233.16","recorded_on":"2026-01-20"}`)}
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err, "a misplaced record is a problem")
	assert.Contains(t, joinProblems(probs), "health contributions declared for 2025 belong at inputs/health-declared/2025.json")

	delete(fsys, HealthDeclaredPath(2024))
	fsys[HealthDeclaredPath(2025)] = &fstest.MapFile{Data: []byte(`{"schema":"health-declared/v1","year":2025,"amount":"-5","recorded_on":"2026-01-20"}`)}
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	assert.Contains(t, joinProblems(probs), "amount cannot be negative")
}

func TestHealthYearMonths(t *testing.T) {
	without := func(in Inputs) Inputs {
		// settings from the start: no status in force in the month before
		in.Settings.Periods[0].From = in.Opening.Start
		return in
	}
	business := func(from Month, start string, books Month) Inputs {
		in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: from, Type: ZUSPreferential, BusinessStart: ptrDate(start)})
		in.Opening.Start = books
		return in
	}
	jan, feb, may, jun := NewMonth(2026, time.January), NewMonth(2026, time.February), NewMonth(2026, time.May), NewMonth(2026, time.June)
	for _, tt := range []struct {
		name          string
		in            Inputs
		own, before   int
		settles, need bool
	}{
		{"january, december computed", januaryStart(t, ""), 1, 11, true, true},
		{"january, december not computed", without(startInputs(t, jan)), 0, 12, true, true},
		{"february", startInputs(t, feb), 0, 12, true, true},
		{"business from May 2025, january", business(NewMonth(2025, time.May), "2025-05-12", jan), 1, 7, true, true},
		{"business from December 2025, january", business(december2025, "2025-12-01", jan), 1, 0, true, false},
		{"business in the start year", business(feb, "2026-02-16", feb), 0, 0, true, false},
		{"may, april computed", startInputs(t, may), 0, 12, true, true},
		{"may, april not computed", without(startInputs(t, may)), 0, 12, false, false},
		{"june", startInputs(t, jun), 0, 12, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := Replay(tt.in, nil, nil)
			h := l.healthYearMonths(2025)
			assert.Equal(t, tt.own, len(h.Own), "own")
			assert.Equal(t, tt.before, h.Before, "before")
			assert.Equal(t, tt.own+tt.before, h.Months())
			assert.Equal(t, tt.settles, l.settlesYear(2025), "settles")
			assert.Equal(t, tt.need, l.needsYearDeclared(2025), "needs the figure")
		})
	}
}

// declaredRecord is the whole-year record of y with amount
func declaredRecord(y int, amount string) HealthDeclared {
	return HealthDeclared{Schema: SchemaHealthDeclared, Year: y, Amount: NewMoney(dec(amount)), RecordedOn: mustDate("2026-01-20")}
}

// declaredProblems are the messages of the health-declared check, with their
// periods
func declaredProblems(l *Ledger) []string {
	var out []string
	for _, p := range l.Problems {
		if p.Kind == KindHealthDeclared {
			out = append(out, p.Period+" "+p.Message)
		}
	}
	return out
}

func TestHealthDeclaredCheck_MonthShort(t *testing.T) {
	in := januaryStart(t, "250000")
	for _, tt := range []struct{ name, amount, want string }{
		{"January to November", "8463.73", "2026-04 8463.73 is the health contributions of 11 months of 2025, and the year has 12: give the whole year, the April DRA's block XII field 25 or the sum of all the year's DRAs"},
		{"the whole year", "9233.16", ""},
		{"a corrected month", "8463.74", ""},
		{"ZUS's example", "5539.87", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in.HealthDeclared = []HealthDeclared{declaredRecord(2025, tt.amount)}
			got := declaredProblems(Replay(in, nil, nil))
			if tt.want == "" {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, []string{tt.want}, got)
		})
	}

	in.Params = map[int]Params{2026: in.Params[2026]}
	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "8463.73")}
	assert.Empty(t, declaredProblems(Replay(in, nil, nil)), "without the 2025 parameters the settlement asks for them")
}

func TestHealthDeclaredCheck_BusinessFromMay(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: NewMonth(2025, time.May), Type: ZUSPreferential, BusinessStart: ptrDate("2025-05-12")})
	in.Opening.Start = NewMonth(2026, time.January)
	in.Params[2025] = params2025(t)
	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "5386.01")} // 7 × 769.43, May to November
	assert.Equal(t, []string{"2026-04 5386.01 is the health contributions of 7 months of 2025, and the year has 8: give the whole year, the April DRA's block XII field 25 or the sum of all the year's DRAs"},
		declaredProblems(Replay(in, nil, nil)))
	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "6155.44")} // 8 × 769.43
	assert.Empty(t, declaredProblems(Replay(in, nil, nil)))
}

func TestHealthDeclaredCheck_Misplaced(t *testing.T) {
	jun := startInputs(t, NewMonth(2026, time.June))
	jun.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
	// a period before the books moves to their first month
	assert.Equal(t, []string{"2026-06 the rozliczenie roczne of 2025 is in the April DRA of 2026, which aga does not write: remove this record"},
		declaredProblems(Replay(jun, nil, nil)))

	jan := januaryStart(t, "250000")
	jan.HealthDeclared = []HealthDeclared{declaredRecord(2024, "9233.16")}
	assert.Equal(t, []string{"2026-01 only the year before the books start takes it, 2025: remove this record"}, declaredProblems(Replay(jan, nil, nil)))

	started := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: NewMonth(2026, time.February), Type: ZUSStartRelief, BusinessStart: ptrDate("2026-02-16")})
	started.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
	assert.Equal(t, []string{"2026-04 the business started on 2026-02-16, after 2025: remove this record"}, declaredProblems(Replay(started, nil, nil)))

	none := testInputs(t)
	none.Opening = nil
	none.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
	assert.Equal(t, []string{"2026-04 the books have no start (inputs/opening.json): the figure is for the year before it"}, declaredProblems(Replay(none, nil, nil)))
}

// the check catches a total one month short only if no total of n months
// equals one of n − 1 months: true of every year aga ships the wages of
func TestHealthDeclared_ShippedYearsTellMonthsApart(t *testing.T) {
	for _, y := range ShippedWagesYears() {
		w, _ := ShippedWages(y)
		p, err := NewParams(y, w)
		require.NoError(t, err)
		amounts := monthlyHealthAmounts(p)
		require.Len(t, amounts, 3, "%d: three ryczałt brackets", y)
		for n := 2; n <= 12; n++ {
			for a := 0; a <= n-1; a++ {
				for b := 0; a+b <= n-1; b++ {
					c := n - 1 - a - b
					total := amounts[0].Mul(decimal.NewFromInt(int64(a))).Add(amounts[1].Mul(decimal.NewFromInt(int64(b)))).Add(amounts[2].Mul(decimal.NewFromInt(int64(c))))
					assert.False(t, sumOf(amounts, n, total), "%d: %s is both %d and %d months", y, total, n-1, n)
					assert.True(t, monthsShort(p, n, total), "%d: %s is %d months", y, total, n-1)
				}
			}
		}
	}
}

func TestLoadInputs_RetiredOpening(t *testing.T) {
	fsys := validInputsFS()
	fsys[OpeningFile] = &fstest.MapFile{Data: []byte(`{"schema":"opening/v1","start":"2026-01","register_last_lp":0,"ytd_revenue":"0.00","pit_carry":"0.00","prev_year_health_declared":"8463.73"}`)}
	_, _, err := LoadInputs(fsys)
	require.Error(t, err, "a hard error, not a problem: nothing replays")
	assert.Equal(t, "inputs/opening.json holds prev_year_health_declared, which aga no longer reads: make the books again with books init, giving --prev-year-health-declared for the whole year (the April DRA's block XII field 25)", err.Error())
}

func TestHealthDeclared_ChangeAfterAprilIsClosed(t *testing.T) {
	in := januaryStart(t, "250000")
	in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
	var snaps []PeriodExport
	for m := NewMonth(2026, time.January); m.Before(NewMonth(2026, time.May)); m = m.Next() {
		snaps = append(snaps, closeMonth(t, Replay(in, nil, ClosedFrom(snaps)), m, "c-"+m.String()))
	}
	require.NotNil(t, snaps[3].ZUS.HealthReconciliation)
	assert.Equal(t, "9233.16", snaps[3].ZUS.HealthReconciliation.Declared.StringFixed(2))

	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9420.12")}
	l := Replay(in, nil, ClosedFrom(snaps))
	var changed []string
	for _, p := range l.Problems {
		if p.Kind == KindClosedZUSChanged {
			changed = append(changed, p.String())
		}
	}
	require.Len(t, changed, 1, "the April DRA's settlement changed: a korekta")
	assert.Contains(t, changed[0], "ZUS 2026-04: closed with")
	assert.Contains(t, changed[0], "file a DRA korekta and run: aga books period amend 2026-04")
}

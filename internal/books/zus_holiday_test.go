package books

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func zusHoliday(m string) ZUSHoliday {
	return ZUSHoliday{Schema: SchemaZUSHoliday, Month: month(m), RecordedOn: mustDate("2026-06-10")}
}

// granted is a holiday record with ZUS's decision on chorobowe
func granted(m, sickness string) ZUSHoliday {
	h := zusHoliday(m)
	day := mustDate("2026-06-20")
	h.GrantedOn, h.Sickness = &day, sickness
	return h
}

// ZUS's decision on chorobowe wins over what the books show, both ways; a
// record without one is not confirmed
func TestZUSHoliday_SicknessDecision(t *testing.T) {
	// full with sickness from 2026-07: the books exempt chorobowe in 2026-09,
	// not in 2026-08
	l := zusLedger(t, nil)
	sep, aug := month("2026-09"), month("2026-08")
	for _, tt := range []struct {
		h        ZUSHoliday
		sickness string
		inferred bool
	}{
		{zusHoliday("2026-09"), "0.00", true},
		{granted("2026-09", HolidaySicknessDue), "138.47", true},
		{granted("2026-08", HolidaySicknessExempt), "0.00", false},
		{granted("2026-08", HolidaySicknessDue), "138.47", false},
	} {
		l.ZUSHolidays = map[int]ZUSHoliday{2026: tt.h}
		got, _ := l.ExpectedZUS(tt.h.Month)
		assert.Equal(t, tt.sickness, got.Expected.Sickness.StringFixed(2), tt.h.Month.String()+" "+tt.h.Sickness)
		assert.Equal(t, tt.inferred, l.ZUSHolidaySicknessInferred(tt.h.Month))
		assert.Equal(t, tt.h.Confirmed(), l.ZUSHolidayConfirmed(tt.h.Month))
	}
	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessExempt)}
	assert.True(t, l.ZUSHolidayConfirmed(sep))
	assert.False(t, l.ZUSHolidayConfirmed(aug), "another month")
}

func TestZUSHoliday_Validate(t *testing.T) {
	tests := []struct {
		name string
		h    ZUSHoliday
		want string
	}{
		{"valid", zusHoliday("2026-07"), ""},
		{"the first month", zusHoliday("2024-12"), ""},
		{"before the scheme", zusHoliday("2024-11"), "wakacje składkowe began with 2024-12"},
		{"no month", ZUSHoliday{Schema: SchemaZUSHoliday, RecordedOn: mustDate("2026-06-10")}, "month and recorded_on are required"},
		{"no recorded_on", ZUSHoliday{Schema: SchemaZUSHoliday, Month: month("2026-07")}, "month and recorded_on are required"},
		{"granted", granted("2026-07", HolidaySicknessDue), ""},
		{"a decision without its day", func() ZUSHoliday { h := zusHoliday("2026-07"); h.Sickness = HolidaySicknessExempt; return h }(),
			"granted_on and sickness go together: they record ZUS's decision"},
		{"a day without the decision", func() ZUSHoliday { h := granted("2026-07", HolidaySicknessDue); h.Sickness = ""; return h }(),
			"granted_on and sickness go together: they record ZUS's decision"},
		{"another verdict", granted("2026-07", "maybe"), "sickness must be exempt or due"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			probs := tt.h.Validate()
			if tt.want == "" {
				assert.Empty(t, probs)
				return
			}
			assert.Contains(t, joinProblems(probs), tt.want)
		})
	}
}

func TestZUSHolidayPath(t *testing.T) {
	assert.Equal(t, "inputs/zus-holiday/2026.json", ZUSHolidayPath(2026))
}

func TestLoadInputs_ZUSHoliday(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/zus-holiday/2026.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-holiday/v1","month":"2026-07","recorded_on":"2026-06-10"}`)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.Len(t, in.ZUSHolidays, 1)

	l := Replay(in, probs, nil)
	assert.Equal(t, month("2026-07"), l.ZUSHolidays[2026].Month)
	_, other := l.ZUSHolidays[2025]
	assert.False(t, other)
}

func TestLoadInputs_ZUSHolidayAtAnotherYear(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/zus-holiday/2025.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-holiday/v1","month":"2026-07","recorded_on":"2026-06-10"}`)}
	_, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Contains(t, joinProblems(probs), "inputs/zus-holiday/2025.json: wakacje składkowe of 2026 belong at inputs/zus-holiday/2026.json")
}

func amountsLine(a ZUSAmounts) string {
	return fmt.Sprintf("pension %s disability %s sickness %s accident %s social %s FP %s health %s",
		a.Pension.StringFixed(2), a.Disability.StringFixed(2), a.Sickness.StringFixed(2), a.Accident.StringFixed(2),
		a.SocialTotal.StringFixed(2), a.LabourFund.StringFixed(2), a.Health.StringFixed(2))
}

func TestZUSHoliday_ExemptAmounts(t *testing.T) {
	// settings: preferential without sickness from 2026-01, full with sickness from 2026-07
	tests := []struct {
		name     string
		holiday  string
		exempt   string
		expected string
	}{
		{"preferential", "2026-03",
			"pension 281.44 disability 115.34 sickness 0.00 accident 24.08 social 420.86 FP 0.00 health 0.00",
			"pension 0.00 disability 0.00 sickness 0.00 accident 0.00 social 0.00 FP 0.00"},
		{"full, sickness insured in H-2 and H-1", "2026-09",
			"pension 1103.27 disability 452.16 sickness 138.47 accident 94.39 social 1788.29 FP 138.47 health 0.00",
			"pension 0.00 disability 0.00 sickness 0.00 accident 0.00 social 0.00 FP 0.00"},
		{"full, sickness only from H-1", "2026-08",
			"pension 1103.27 disability 452.16 sickness 0.00 accident 94.39 social 1649.82 FP 138.47 health 0.00",
			"pension 0.00 disability 0.00 sickness 138.47 accident 0.00 social 138.47 FP 0.00"},
		{"before the first status, which has no business start", "2026-01",
			"pension 281.44 disability 115.34 sickness 0.00 accident 24.08 social 420.86 FP 0.00 health 0.00",
			"pension 0.00 disability 0.00 sickness 0.00 accident 0.00 social 0.00 FP 0.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := zusLedger(t, nil)
			h := month(tt.holiday)
			before, _ := l.ExpectedZUS(h)
			prev, _ := l.ExpectedZUS(h.Prev())
			next, _ := l.ExpectedZUS(h.Next())
			l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday(tt.holiday)}

			got, probs := l.ExpectedZUS(h)
			require.Empty(t, probs)
			require.NotNil(t, got.Holiday)
			assert.Equal(t, tt.exempt, amountsLine(got.Holiday.Exempt))
			assert.Equal(t, tt.expected+" health "+before.Expected.Health.StringFixed(2), amountsLine(got.Expected), "health stays due")

			for _, other := range []ZUSMonth{prev, next} {
				z, _ := l.ExpectedZUS(other.Period)
				assert.Nil(t, z.Holiday, other.Period)
				assert.Equal(t, amountsLine(other.Expected), amountsLine(z.Expected), other.Period)
			}
		})
	}
}

// reliefInputs are books of a business started 2026-02-16 on ulga na start
// (to 2026-08-31), preferential from 2026-09
func reliefInputs(t *testing.T, holiday string) Inputs {
	t.Helper()
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-02"), Type: ZUSStartRelief, BusinessStart: ptrDate("2026-02-16")})
	in.ZUSStatuses = append(in.ZUSStatuses, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-09"), Type: ZUSPreferential})
	in.ZUSHolidays = []ZUSHoliday{zusHoliday(holiday)}
	return in
}

func holidayProblems(probs []Problem) []Problem {
	var out []Problem
	for _, p := range probs {
		if p.Kind == KindZUSHolidayNotAllowed {
			out = append(out, p)
		}
	}
	return out
}

func TestZUSHoliday_AfterUlgaNaStart(t *testing.T) {
	for _, h := range []string{"2026-05", "2026-09", "2026-10"} {
		t.Run(h+" refused", func(t *testing.T) {
			l := Replay(reliefInputs(t, h), nil, nil)
			probs := holidayProblems(l.Problems)
			require.Len(t, probs, 1)
			assert.Equal(t, h, probs[0].Period, "blocks only the holiday month")
			assert.Equal(t, "wakacje składkowe 2026", probs[0].Subject)
			assert.Contains(t, probs[0].Message, "need social insurance in "+addMonths(month(h), -2).String())
			assert.Contains(t, probs[0].Message, "aga books zus-holiday "+h+" --cancel --reason ...")

			z, _ := l.ExpectedZUS(month(h))
			assert.Nil(t, z.Holiday, "a refused holiday changes no amount")
			assert.Empty(t, holidayProblems(l.Export(month(h).Next()).Problems), "other months are not blocked")
		})
	}
	l := Replay(reliefInputs(t, "2026-11"), nil, nil)
	assert.Empty(t, holidayProblems(l.Problems), "the third month after the ulga")
	z, _ := l.ExpectedZUS(month("2026-11"))
	require.NotNil(t, z.Holiday)
	assert.Equal(t, "420.86", z.Holiday.Exempt.SocialTotal.StringFixed(2))
	assert.Equal(t, "0.00", z.Expected.SocialTotal.StringFixed(2))
}

func TestZUSHoliday_AfterMidMonthBusinessStart(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-16")})
	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-06")}
	l := Replay(in, nil, nil)
	require.Len(t, holidayProblems(l.Problems), 1, "2026-04 is before the business")

	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-07")}
	l = Replay(in, nil, nil)
	assert.Empty(t, holidayProblems(l.Problems), "one insured day of 2026-05 is enough")
	z, _ := l.ExpectedZUS(month("2026-07"))
	require.NotNil(t, z.Holiday)
	assert.Nil(t, z.PartialMonth)
}

func TestZUSHoliday_HealthOnlyPayment(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-01")})
	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-07")}
	july, august := month("2026-07"), month("2026-08")

	rest, _, err := Replay(in, nil, nil).ZUSRest(july)
	require.NoError(t, err)
	assert.Equal(t, "0.00 0.00 483.95", rest.Social.StringFixed(2)+" "+rest.LabourFund.StringFixed(2)+" "+rest.Health.StringFixed(2),
		"--as-expected records health only")

	in.ZUS = []ZUSPayment{
		{Date: mustDate("2026-07-15"), ForMonth: month("2026-06"), Social: NewMoney(dec("420.86")), Health: NewMoney(dec("483.95"))},
		{Date: mustDate("2026-08-15"), ForMonth: july, Social: NewMoney(dec("0")), Health: NewMoney(dec("483.95"))},
	}
	l := Replay(in, nil, nil)
	for _, p := range l.Export(july).Problems {
		assert.NotEqual(t, KindZUSUnderpaid, p.Kind, p.Message)
	}
	assert.Equal(t, "420.86", l.Export(july).PIT.SocialPaid.StringFixed(2), "July deducts June's DRA, paid in July")
	pit := l.Export(august).PIT
	assert.Equal(t, "0.00", pit.SocialPaid.StringFixed(2), "the holiday's DRA, paid in August, has no social part")
	require.NotNil(t, pit.HealthPaid)
	assert.Equal(t, "483.95", pit.HealthPaid.StringFixed(2))
}

func TestZUSHoliday_SicknessChangeInTheFilingMonth(t *testing.T) {
	sick := `"sickness_insurance":true`
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-12"), zusRecord("2026-01", ZUSFull, sick))
	l.Params = map[int]Params{2026: paramsFor(t, 2026)}
	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-09")}
	z, _ := l.ExpectedZUS(month("2026-09"))
	require.NotNil(t, z.Holiday)
	assert.Equal(t, "138.47", z.Holiday.Exempt.Sickness.StringFixed(2))

	// a later record drops sickness insurance for August, the month the RWS is filed
	l = statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-12"), zusRecord("2026-01", ZUSFull, sick),
		zusRecord("2026-08", ZUSFull, `"sickness_insurance":false`), zusRecord("2026-09", ZUSFull, sick))
	l.Params = map[int]Params{2026: paramsFor(t, 2026)}
	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-09")}
	z, _ = l.ExpectedZUS(month("2026-09"))
	require.NotNil(t, z.Holiday)
	assert.Equal(t, "0.00", z.Holiday.Exempt.Sickness.StringFixed(2))
	assert.Equal(t, "138.47", z.Expected.Sickness.StringFixed(2), "sickness stays due")
	assert.Equal(t, "138.47", z.Expected.SocialTotal.StringFixed(2))
}

func TestZUSHoliday_ClosedMonth(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential})
	may := month("2026-05")
	snap := closeMonth(t, Replay(in, nil, nil), may, "c1")

	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-05")}
	after := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	var kinds []string
	for _, p := range after.Problems {
		kinds = append(kinds, p.Kind)
	}
	assert.Contains(t, kinds, KindClosedZUSChanged, "a holiday recorded behind a filed DRA")
}

func TestZUSHoliday_PreStartMonth(t *testing.T) {
	baseline, ok := Replay(januaryStart(t, "250000"), nil, nil).PreStart()
	require.True(t, ok)

	in := januaryStart(t, "250000")
	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2025-12")}
	l := Replay(in, nil, nil)
	assert.Empty(t, holidayProblems(l.Problems))
	e, ok := l.PreStart()
	require.True(t, ok)
	require.NotNil(t, e.ZUS.Holiday)
	assert.Equal(t, baseline.ZUS.Expected.SocialTotal.StringFixed(2), e.ZUS.Holiday.Exempt.SocialTotal.StringFixed(2))
	assert.Equal(t, baseline.ZUS.Expected.Sickness.StringFixed(2), e.ZUS.Holiday.Exempt.Sickness.StringFixed(2),
		"the months before the first status take its sickness insurance")
	assert.Equal(t, "0.00", e.ZUS.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, baseline.ZUS.Expected.Health.StringFixed(2), e.ZUS.Expected.Health.StringFixed(2))
}

func TestZUSHoliday_Shown(t *testing.T) {
	l := zusLedger(t, nil)
	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-03")}
	march, _ := l.ExpectedZUS(month("2026-03"))
	april, _ := l.ExpectedZUS(month("2026-04"))

	var buf bytes.Buffer
	writeZUSBlock(&buf, SummaryStyle{}, month("2026-03"), march)
	assert.Contains(t, buf.String(), "  wakacje składkowe: social contributions 420.86 financed by the state budget\n",
		"preferential pays no Fundusz Pracy, so none is waived")
	assert.NotContains(t, buf.String(), "chorobowe")

	buf.Reset()
	writeZUSBlock(&buf, SummaryStyle{}, month("2026-04"), april)
	assert.NotContains(t, buf.String(), "wakacje", "a month without a holiday prints as before")

	// full ZUS with sickness insurance from 2026-07: the RWS for August is
	// filed in July, which has it; June, the month before, does not
	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-08")}
	august, _ := l.ExpectedZUS(month("2026-08"))
	buf.Reset()
	WriteZUSStatus(&buf, august)
	assert.Equal(t, "  wakacje składkowe: social contributions 1649.82 financed by the state budget, Fundusz Pracy 138.47 waived\n"+
		"  sickness insurance (chorobowe) 138.47 stays due: the exemption needs it in both 2026-06 and 2026-07\n", buf.String())

	setLang(t, i18n.PL)
	buf.Reset()
	WriteZUSStatus(&buf, august)
	assert.Equal(t, "  wakacje składkowe: składki społeczne 1649.82 finansuje budżet państwa, Fundusz Pracy 138.47 zwolniony\n"+
		"  ubezpieczenie chorobowe 138.47 pozostaje należne: zwolnienie wymaga go zarówno w 2026-06, jak i w 2026-07\n", buf.String())
}

func TestNextSteps_PayZUSOfAHolidayMonth(t *testing.T) {
	in := testInputs(t)
	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-09")}
	pay := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-08"), NextOptions{}), "Pay ZUS for 2026-09 and record it")
	assert.Equal(t, []string{
		"expected DRA for 2026-09 (due 2026-10-20): social contributions 0.00, Fundusz Pracy 0.00, health contribution 483.95",
		"wakacje składkowe: only the health contribution and what is not exempt are due",
	}, pay.Why)
	assert.Equal(t, "aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected", pay.Commands[0])
	assert.Contains(t, pay.Commands[1], "--social 0.00 --labour-fund 0.00 --health 483.95")
}

func TestNextSteps_RefusedHoliday(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-09"), Type: ZUSPreferential, BusinessStart: ptrDate("2026-09-01")})
	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-10")}
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-11-05"), NextOptions{})
	var why []string
	for _, s := range steps {
		why = append(why, s.Why...)
	}
	assert.Contains(t, strings.Join(why, "\n"),
		"wakacje składkowe in 2026-10 need social insurance in 2026-08, the month before the RWS is filed; cancel the record: aga books zus-holiday 2026-10 --cancel --reason ...")
}

func TestCheckNewZUSHoliday(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-01")})
	l := Replay(in, nil, nil)
	assert.NoError(t, l.CheckNewZUSHoliday(zusHoliday("2026-07")))
	assert.NoError(t, l.CheckNewZUSHoliday(zusHoliday("2026-12")), "a month ahead, the RWS still to be filed")
	assert.EqualError(t, l.CheckNewZUSHoliday(zusHoliday("2026-03")), "2026-03 is outside the books: aga computes no DRA for it")
	assert.EqualError(t, l.CheckNewZUSHoliday(zusHoliday("2026-06")), "wakacje składkowe in 2026-06 need social insurance in 2026-04, the month before the RWS is filed")
	assert.EqualError(t, l.CheckNewZUSHoliday(ZUSHoliday{Schema: SchemaZUSHoliday, Month: month("2026-07")}), "month and recorded_on are required")

	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-05")}
	in.ZUSStatuses[0].BusinessStart = nil
	l = Replay(in, nil, nil)
	assert.NoError(t, l.CheckNewZUSHoliday(zusHoliday("2026-07")), "an open recorded month can be moved")
	l.Closed = []Closed{{Month: month("2026-05")}}
	assert.EqualError(t, l.CheckNewZUSHoliday(zusHoliday("2026-07")),
		"wakacje składkowe of 2026 are recorded for 2026-05, which is closed; if ZUS withdrew them, cancel them first: aga books zus-holiday 2026-05 --cancel --reason ...")
}

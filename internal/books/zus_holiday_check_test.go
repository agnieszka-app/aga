package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHolidayCheck_Window(t *testing.T) {
	l := zusLedger(t, nil)
	sep := month("2026-09")
	for _, tt := range []struct {
		today, window string
	}{
		{"2026-07-31", WindowNotYet},
		{"2026-08-01", WindowOpen},
		{"2026-08-31", WindowOpen},
		{"2026-09-01", WindowPassed},
	} {
		c := l.HolidayCheck(sep, mustDate(tt.today))
		assert.Equal(t, tt.window, c.Window, tt.today)
		assert.Equal(t, "2026-08-01 2026-08-31", c.Opens.String()+" "+c.Closes.String())
	}
	assert.Equal(t, VerdictCanApply, l.HolidayCheck(sep, mustDate("2026-08-15")).Verdict)
	assert.Equal(t, VerdictPassed, l.HolidayCheck(sep, mustDate("2026-09-01")).Verdict)
	assert.Equal(t, VerdictCanApply, l.HolidayCheck(sep, mustDate("2026-07-31")).Verdict, "not open yet")

	// across the year: the RWS for January goes in during December
	jan := Replay(newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential}), nil, nil)
	c := jan.HolidayCheck(month("2027-01"), mustDate("2026-12-05"))
	assert.Equal(t, WindowOpen, c.Window)
	assert.Equal(t, "2026-12-01 2026-12-31", c.Opens.String()+" "+c.Closes.String())
	assert.Equal(t, month("2026-11"), c.Insured)
	assert.Equal(t, WindowPassed, jan.HolidayCheck(month("2027-01"), mustDate("2027-01-01")).Window)
}

// ulga na start and a month without a ZUS status are told apart
func TestHolidayCheck_RuledOut(t *testing.T) {
	in := reliefInputs(t, "2026-09")
	in.ZUSHolidays = nil
	c := Replay(in, nil, nil).HolidayCheck(month("2026-09"), mustDate("2026-08-10"))
	assert.False(t, c.InsuredOK)
	assert.True(t, c.Relief)
	assert.Equal(t, month("2026-07"), c.Insured)
	assert.Equal(t, VerdictRuledOut, c.Verdict)

	in = newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-16")})
	c = Replay(in, nil, nil).HolidayCheck(month("2026-06"), mustDate("2026-05-20"))
	assert.False(t, c.InsuredOK)
	assert.False(t, c.Relief, "no business in 2026-04, not ulga na start")
	assert.Equal(t, VerdictRuledOut, c.Verdict)
}

// the months before the first status are counted as insured, to confirm
func TestHolidayCheck_BeforeTheFirstStatus(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-12"), zusRecord("2026-01", ZUSFull, `"sickness_insurance":true`))
	l.Params = map[int]Params{2026: paramsFor(t, 2026)}
	c := l.HolidayCheck(month("2026-02"), mustDate("2026-01-10"))
	assert.True(t, c.InsuredOK)
	assert.Equal(t, []Month{month("2025-12")}, c.Unseen)
	assert.Equal(t, month("2026-01"), c.FirstStatus)
	assert.Equal(t, VerdictToConfirm, c.Verdict)
}

// the estimate needs the month's status, the year's figures and a Mały ZUS
// Plus base; never the health contribution
func TestHolidayCheck_Estimate(t *testing.T) {
	// full with sickness from 2026-07: chorobowe exempt in 2026-09, due in 2026-08
	l := zusLedger(t, nil)
	c := l.HolidayCheck(month("2026-09"), mustDate("2026-08-10"))
	require.NotNil(t, c.Exempt)
	assert.True(t, c.SicknessExempt)
	assert.Equal(t, "pension 1103.27 disability 452.16 sickness 138.47 accident 94.39 social 1788.29 FP 138.47 health 0.00", amountsLine(*c.Exempt))
	assert.True(t, c.SicknessDue.IsZero())

	c = l.HolidayCheck(month("2026-08"), mustDate("2026-07-10"))
	require.NotNil(t, c.Exempt)
	assert.False(t, c.SicknessExempt)
	assert.Equal(t, "0.00", c.Exempt.Sickness.StringFixed(2))
	assert.Equal(t, "138.47", c.SicknessDue.StringFixed(2))

	// no health mode: the health contribution cannot be computed, the estimate can
	l.HealthModes = nil
	_, probs := l.ExpectedZUS(month("2026-09"))
	require.NotEmpty(t, probs)
	c = l.HolidayCheck(month("2026-09"), mustDate("2026-08-10"))
	require.NotNil(t, c.Exempt)
	assert.Equal(t, "1788.29", c.Exempt.SocialTotal.StringFixed(2))

	// the next year without its figures
	c = l.HolidayCheck(month("2027-01"), mustDate("2026-12-05"))
	assert.Nil(t, c.Exempt)
	assert.Equal(t, 2027, c.ParamsYear)
	assert.Contains(t, c.ParamsCommands[0], "aga books params 2027")

	// Mały ZUS Plus without its base
	sp := statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2027-03"),
		zusRecord("2027-01", ZUSSmallPlus, `"small_plus":{"income_year":2026}`))
	sp.Params = map[int]Params{2027: paramsFor(t, 2027)}
	c = sp.HolidayCheck(month("2027-03"), mustDate("2027-02-10"))
	assert.Nil(t, c.Exempt)
	assert.Equal(t, 0, c.ParamsYear)
	assert.Contains(t, c.EstimateGap.String(), "the Mały ZUS Plus base of the status from 2027-01")
}

func TestHolidayCheck_Records(t *testing.T) {
	l := zusLedger(t, nil)
	sep, today := month("2026-09"), mustDate("2026-08-20")
	for _, tt := range []struct {
		name    string
		h       ZUSHoliday
		verdict string
	}{
		{"pending", pendingRWS("2026-09", "2026-08-05"), VerdictPending},
		{"granted", granted("2026-09", HolidaySicknessDue), VerdictGranted},
		{"undated", zusHoliday("2026-09"), VerdictToConfirm},
		{"another month granted", granted("2026-08", HolidaySicknessDue), VerdictRuledOut},
		{"another month pending", pendingRWS("2026-08", "2026-07-05"), VerdictToConfirm},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l.ZUSHolidays = map[int]ZUSHoliday{2026: tt.h}
			c := l.HolidayCheck(sep, today)
			assert.Equal(t, tt.verdict, c.Verdict)
			if tt.h.Month == sep {
				require.NotNil(t, c.Record)
				assert.Nil(t, c.Other)
			} else {
				require.NotNil(t, c.Other)
				assert.Nil(t, c.Record)
			}
		})
	}

	// a granted month shows what the grant takes off, chorobowe as decided
	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessDue)}
	c := l.HolidayCheck(sep, today)
	require.NotNil(t, c.Exempt)
	assert.Equal(t, "0.00 138.47", c.Exempt.Sickness.StringFixed(2)+" "+c.SicknessDue.StringFixed(2))

	// earlier holidays, for the de minimis certificates; a pending one is none
	l.ZUSHolidays = map[int]ZUSHoliday{2025: granted("2025-06", HolidaySicknessDue), 2024: pendingRWS("2024-12", "2024-11-05")}
	c = l.HolidayCheck(sep, today)
	require.Len(t, c.Granted, 1)
	assert.Equal(t, month("2025-06"), c.Granted[0].Month)
}

package books

import (
	"fmt"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZUSStatus_Validate(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string // "" means valid
	}{
		{"full", `{"schema":"zus-status/v1","from":"2029-01","type":"full","sickness_insurance":true}`, ""},
		{"preferential with since", `{"schema":"zus-status/v1","from":"2026-09","type":"preferential","since":"2025-08"}`, ""},
		{"start relief", `{"schema":"zus-status/v1","from":"2026-02","type":"start_relief","business_start":"2026-02-16"}`, ""},
		{"small plus without income", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus","small_plus":{"income_year":2026}}`, ""},
		{"full new business", `{"schema":"zus-status/v1","from":"2026-05","type":"full","business_start":"2026-05-01"}`, ""},
		{"preferential new business", `{"schema":"zus-status/v1","from":"2026-05","type":"preferential","business_start":"2026-05-01"}`, ""},
		{"full mid-month start", `{"schema":"zus-status/v1","from":"2026-05","type":"full","business_start":"2026-05-16"}`, ""},
		{"preferential mid-month start", `{"schema":"zus-status/v1","from":"2026-05","type":"preferential","business_start":"2026-05-16"}`, ""},
		{"small plus with income", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus","sickness_insurance":true,"small_plus":{"income_year":2026,"annual_income":"84000.00","business_days":319}}`, ""},

		{"no from", `{"schema":"zus-status/v1","type":"full"}`, "from is required"},
		{"unknown type", `{"schema":"zus-status/v1","from":"2026-01","type":"small"}`, `type "small" must be`},
		{"full with since", `{"schema":"zus-status/v1","from":"2026-01","type":"full","since":"2025-01"}`, "since is not used with type full"},
		{"since after from", `{"schema":"zus-status/v1","from":"2026-01","type":"preferential","since":"2026-03"}`, "since 2026-03 is after from 2026-01"},
		{"relief with sickness", `{"schema":"zus-status/v1","from":"2026-02","type":"start_relief","business_start":"2026-02-16","sickness_insurance":true}`, "no sickness insurance"},
		{"relief without start", `{"schema":"zus-status/v1","from":"2026-02","type":"start_relief"}`, "business_start is required"},
		{"relief from another month", `{"schema":"zus-status/v1","from":"2026-03","type":"start_relief","business_start":"2026-02-16"}`, "from must be the month of business_start 2026-02-16"},
		{"relief with small plus", `{"schema":"zus-status/v1","from":"2026-02","type":"start_relief","business_start":"2026-02-16","small_plus":{"income_year":2025}}`, "small_plus is not used"},
		{"small plus without data", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus"}`, "small_plus is required"},
		{"small plus wrong year", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus","small_plus":{"income_year":2027}}`, "income_year must be 2026"},
		{"small plus negative income", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus","small_plus":{"income_year":2026,"annual_income":"-1"}}`, "annual_income cannot be negative"},
		{"small plus negative revenue", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus","small_plus":{"income_year":2026,"annual_revenue":"-1"}}`, "annual_revenue cannot be negative"},
		{"small plus days", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus","small_plus":{"income_year":2026,"business_days":367}}`, "business_days must be 1 to 366"},
		{"full start in another month", `{"schema":"zus-status/v1","from":"2026-06","type":"full","business_start":"2026-05-01"}`, "from must be the month of business_start 2026-05-01"},
		{"preferential since with start", `{"schema":"zus-status/v1","from":"2026-05","type":"preferential","business_start":"2026-05-01","since":"2026-05"}`, "since is not used here: the records show when preferencyjny ZUS began"},
		{"small plus with business start", `{"schema":"zus-status/v1","from":"2027-01","type":"small_plus","business_start":"2026-02-16","small_plus":{"income_year":2026}}`, "business_start is not used"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			z, err := Decode[ZUSStatus]([]byte(tt.json))
			require.NoError(t, err)
			if tt.want == "" {
				assert.Empty(t, z.Validate())
				return
			}
			assert.Contains(t, joinProblems(z.Validate()), tt.want)
		})
	}
}

func TestSettings_LegacyZUSOptional(t *testing.T) {
	s, err := Decode[Settings]([]byte(`{"schema":"settings/v1","taxpayer_nip":"5555555555","ryczalt_rate":"0.12",
	  "periods":[{"from":"2026-01","vat_method":"cash","eu_services_vat_tax_point":"completion"}]}`))
	require.NoError(t, err)
	assert.Empty(t, s.Validate())
	assert.False(t, s.Periods[0].HasZUS())

	data, err := MarshalDocument(s)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "zus_type")
	assert.NotContains(t, string(data), "sickness_insurance")

	off := false
	s.Periods[0].SicknessInsurance = &off
	assert.Contains(t, joinProblems(s.Validate()), "sickness_insurance in the settings period from 2026-01 needs zus_type")
}

func TestSettings_LegacySicknessFalseKeptOnWrite(t *testing.T) {
	s, err := Decode[Settings]([]byte(validSettingsJSON))
	require.NoError(t, err)
	assert.False(t, s.Periods[0].Sickness())
	assert.True(t, s.Periods[1].Sickness())

	data, err := MarshalDocument(s)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"sickness_insurance": false`, "an explicit false stays in legacy files")
}

func TestLoadInputs_ZUSStatuses(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/zus-status/2026-02.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-status/v1","from":"2026-02","type":"start_relief","business_start":"2026-02-16"}`)}
	fsys["inputs/zus-status/2026-09.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-status/v1","from":"2026-09","type":"preferential"}`)}

	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.Len(t, in.ZUSStatuses, 2)
	assert.Equal(t, "inputs/zus-status/2026-09.json", ZUSStatusPath(NewMonth(2026, 9)))

	l := Replay(in, probs, nil)
	require.Len(t, l.ZUSStatuses, 2)
	assert.Equal(t, ZUSStartRelief, l.ZUSStatuses[0].Type, "ordered by from")

	fsys["inputs/zus-status/2026-10.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-status/v1","from":"2026-11","type":"full"}`)}
	fsys["inputs/zus-status/2026-12.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-status/v1","from":"2026-12","type":"start_relief"}`)}
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	msg := joinProblems(probs)
	assert.Contains(t, msg, "ZUS status from 2026-11 belongs at inputs/zus-status/2026-11.json")
	assert.Contains(t, msg, "inputs/zus-status/2026-12.json: ZUS status 2026-12: business_start is required")
}

func TestParams_SmallPlusRevenueLimit(t *testing.T) {
	p, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	assert.Nil(t, p.SmallPlusRevenueLimit, "optional")

	limit := NewMoney(dec("120000"))
	p.SmallPlusRevenueLimit = &limit
	assert.Empty(t, p.Validate())
	zero := NewMoney(dec("0"))
	p.SmallPlusRevenueLimit = &zero
	assert.Contains(t, joinProblems(p.Validate()), "small_plus_revenue_limit must be positive")
}

const noZUSSettingsJSON = `{"schema":"settings/v1","taxpayer_nip":"5555555555","ryczalt_rate":"0.12",
  "periods":[{"from":"2025-01","vat_method":"cash","eu_services_vat_tax_point":"completion"}]}`

// statusLedger builds a ledger with the given settings and zus-status records
// (as JSON), open from first through last
func statusLedger(t *testing.T, settings string, first, last Month, records ...string) *Ledger {
	t.Helper()
	s, err := Decode[Settings]([]byte(settings))
	require.NoError(t, err)
	l := &Ledger{Settings: &s, HealthModes: map[int]HealthMode{
		2026: {Year: 2026, Mode: HealthCurrentYear}, 2027: {Year: 2027, Mode: HealthCurrentYear},
	}}
	var statuses []ZUSStatus
	for _, r := range records {
		z, err := Decode[ZUSStatus]([]byte(r))
		require.NoError(t, err)
		require.Empty(t, z.Validate(), r)
		statuses = append(statuses, z)
	}
	l.ZUSStatuses = sortedZUSStatuses(statuses)
	for m := first; !last.Before(m); m = m.Next() {
		l.Open = append(l.Open, m)
	}
	return l
}

func zusRecord(from, typ, extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return `{"schema":"zus-status/v1","from":"` + from + `","type":"` + typ + `"` + extra + `}`
}

func ptr[T any](v T) *T { return &v }

func month(s string) Month {
	m, err := ParseMonth(s)
	if err != nil {
		panic(err)
	}
	return m
}

func TestZUSStatusFor_RecordsOverLegacy(t *testing.T) {
	// legacy: preferential from 2026-01, full with sickness from 2026-07
	l := statusLedger(t, validSettingsJSON, month("2026-01"), month("2026-12"),
		zusRecord("2026-10", ZUSSmallPlus, `"small_plus":{"income_year":2025}`))

	s, ok := l.ZUSStatusFor(month("2026-03"))
	require.True(t, ok)
	assert.Equal(t, ZUSPreferential, s.Type)
	assert.True(t, s.Legacy)

	s, _ = l.ZUSStatusFor(month("2026-08"))
	assert.Equal(t, ZUSFull, s.Type)
	assert.True(t, s.Sickness)

	s, _ = l.ZUSStatusFor(month("2026-11"))
	assert.Equal(t, ZUSSmallPlus, s.Type)
	assert.False(t, s.Legacy)

	_, ok = l.ZUSStatusFor(month("2025-12"))
	assert.False(t, ok, "nothing before the first state")

	// legacy periods from the first record on are ignored
	l = statusLedger(t, validSettingsJSON, month("2026-01"), month("2026-01"),
		zusRecord("2026-03", ZUSFull, ""))
	s, _ = l.ZUSStatusFor(month("2026-09"))
	assert.False(t, s.Legacy, "the record, not the legacy full period from 2026-07")
	assert.False(t, s.Sickness)

	l = statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-01"))
	_, ok = l.ZUSStatusFor(month("2026-01"))
	assert.False(t, ok, "no records and no legacy ZUS")
}

func TestReliefEnd(t *testing.T) {
	assert.Equal(t, "2026-08-31", ReliefEnd(mustDate("2026-02-16")).String(), "partial February, then March to August")
	assert.Equal(t, "2026-07-31", ReliefEnd(mustDate("2026-02-01")).String(), "February counts as full")
	assert.Equal(t, "2027-05-31", ReliefEnd(mustDate("2026-11-30")).String(), "across the year end")
}

func TestCheckZUSStatuses_RunOut(t *testing.T) {
	tests := []struct {
		name    string
		records []string
		first   string
		last    string
		want    string // "" means no problem
	}{
		{"relief in force", []string{zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`)}, "2026-02", "2026-08", ""},
		{"relief ended", []string{zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`)}, "2026-02", "2026-09",
			"ZUS 2026-09: ulga na start ended on 2026-08-31; record the next ZUS status"},
		{"preferential month 24", []string{zusRecord("2026-01", ZUSPreferential, "")}, "2027-12", "2027-12", ""},
		{"preferential month 25", []string{zusRecord("2026-01", ZUSPreferential, "")}, "2028-01", "2028-01",
			"preferencyjny ZUS from 2026-01 ended after 24 months in 2027-12"},
		{"preferential since before the books", []string{zusRecord("2026-01", ZUSPreferential, `"since":"2025-08"`)}, "2027-08", "2027-08",
			"preferencyjny ZUS from 2025-08 ended after 24 months in 2027-07"},
		{"sickness change does not restart", []string{zusRecord("2026-01", ZUSPreferential, ""), zusRecord("2026-06", ZUSPreferential, `"sickness_insurance":true`)},
			"2028-01", "2028-01", "preferencyjny ZUS from 2026-01 ended"},
		{"preferential from mid-May, month 24", []string{zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-16"`)}, "2028-05", "2028-05", ""},
		{"preferential from mid-May, month 25", []string{zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-16"`)}, "2028-06", "2028-06",
			"preferencyjny ZUS from 2026-06 ended after 24 months in 2028-05"},
		{"preferential from mid-May with a sickness change", []string{zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-16"`), zusRecord("2027-01", ZUSPreferential, `"sickness_insurance":true`)},
			"2028-06", "2028-06", "preferencyjny ZUS from 2026-06 ended after 24 months in 2028-05"},
		{"preferential from 1 May", []string{zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-01"`)}, "2028-05", "2028-05",
			"preferencyjny ZUS from 2026-05 ended after 24 months in 2028-04"},
		{"preferential after the relief, month 24", []string{zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`), zusRecord("2026-09", ZUSPreferential, "")}, "2028-08", "2028-08", ""},
		{"preferential after the relief, month 25", []string{zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`), zusRecord("2026-09", ZUSPreferential, "")}, "2028-09", "2028-09",
			"preferencyjny ZUS from 2026-09 ended after 24 months in 2028-08"},
		{"small plus own year", []string{zusRecord("2027-01", ZUSSmallPlus, `"small_plus":{"income_year":2026,"annual_revenue":"0.00","business_days":365}`)}, "2027-12", "2027-12", ""},
		{"small plus next year", []string{zusRecord("2027-01", ZUSSmallPlus, `"small_plus":{"income_year":2026,"annual_revenue":"0.00","business_days":365}`)}, "2028-01", "2028-01",
			"Mały ZUS Plus 2027 does not cover 2028"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := statusLedger(t, noZUSSettingsJSON, month(tt.first), month(tt.last), tt.records...)
			l.checkZUSStatuses()
			if tt.want == "" {
				assert.Empty(t, l.Problems)
				return
			}
			require.NotEmpty(t, l.Problems)
			assert.Contains(t, joinProblems(l.Problems), tt.want)
			assert.Equal(t, "missing_zus_status", l.Problems[0].Kind)
			assert.Equal(t, tt.last, l.Problems[len(l.Problems)-1].Period)
		})
	}
}

func TestCheckZUSStatuses_LegacyPreferentialHasNoLimit(t *testing.T) {
	// a run that began in the settings has no known start: no 24-month problem
	legacy := `{"schema":"settings/v1","taxpayer_nip":"5555555555","ryczalt_rate":"0.12",
	  "periods":[{"from":"2024-01","zus_type":"preferential","vat_method":"cash","eu_services_vat_tax_point":"completion"}]}`
	l := statusLedger(t, legacy, month("2027-01"), month("2027-01"))
	l.checkZUSStatuses()
	assert.Empty(t, l.Problems, "legacy books behave as before")

	l = statusLedger(t, legacy, month("2027-01"), month("2027-01"), zusRecord("2026-01", ZUSPreferential, `"sickness_insurance":true`))
	l.checkZUSStatuses()
	assert.Empty(t, l.Problems, "the run continues from the settings")

	l = statusLedger(t, legacy, month("2027-01"), month("2027-01"), zusRecord("2026-01", ZUSPreferential, `"sickness_insurance":true,"since":"2024-01"`))
	l.checkZUSStatuses()
	assert.Contains(t, joinProblems(l.Problems), "preferencyjny ZUS from 2024-01 ended after 24 months in 2025-12")
}

func TestCheckZUSStatuses_SmallPlus36In60(t *testing.T) {
	var records []string
	for y := 2027; y <= 2030; y++ {
		records = append(records, zusRecord(NewMonth(y, time.January).String(), ZUSSmallPlus,
			fmt.Sprintf(`"small_plus":{"income_year":%d,"annual_revenue":"0.00","business_days":365}`, y-1)))
	}
	l := statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2029-12"), records[:3]...)
	l.checkZUSStatuses()
	assert.Empty(t, l.Problems, "36 months is the limit")

	l = statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2030-12"), records...)
	l.checkZUSStatuses()
	msg := joinProblems(l.Problems)
	assert.Contains(t, msg, "ZUS status 2030-01: Mały ZUS Plus for 48 months in the 60 months up to 2030-12; at most 36 are allowed")
	assert.Equal(t, "zus_status", l.Problems[0].Kind)
}

func TestCheckTransition(t *testing.T) {
	relief := ZUSState{From: month("2026-02"), Type: ZUSStartRelief, BusinessStart: ptr(mustDate("2026-02-16"))}
	pref := ZUSState{From: month("2026-09"), Type: ZUSPreferential}
	plus := ZUSState{From: month("2027-01"), Type: ZUSSmallPlus}
	full := ZUSState{From: month("2027-03"), Type: ZUSFull}
	next := func(from, typ string, sickness bool) ZUSState {
		return ZUSState{From: month(from), Type: typ, Sickness: sickness}
	}

	tests := []struct {
		name string
		prev *ZUSState
		next ZUSState
		want string // "" means allowed
	}{
		{"first record, any type", nil, next("2026-02", ZUSStartRelief, false), ""},
		{"relief to preferential after the end", &relief, next("2026-09", ZUSPreferential, false), ""},
		{"relief to small plus after the end", &relief, next("2026-09", ZUSSmallPlus, false), ""},
		{"relief to full after the end", &relief, next("2026-09", ZUSFull, true), ""},
		{"relief left early", &relief, next("2026-08", ZUSFull, false), "ulga na start runs until 2026-08-31, so the next status starts in 2026-09"},
		{"relief with a gap", &relief, next("2026-10", ZUSFull, false), "next status starts in 2026-09"},
		{"relief again", &relief, next("2026-09", ZUSStartRelief, false), "ulga na start can only be the first ZUS status"},
		{"preferential sickness change", &pref, next("2026-12", ZUSPreferential, true), ""},
		{"preferential no change", &pref, next("2026-12", ZUSPreferential, false), "already in force with the same sickness"},
		{"preferential to small plus mid-year", &pref, next("2027-04", ZUSSmallPlus, false), ""},
		{"preferential to full", &pref, next("2027-04", ZUSFull, false), ""},
		{"preferential to relief", &pref, next("2027-04", ZUSStartRelief, false), "can only be the first"},
		{"small plus next January", &plus, next("2028-01", ZUSSmallPlus, false), ""},
		{"small plus same year", &plus, next("2027-06", ZUSSmallPlus, true), "the next record starts in 2028-01"},
		{"small plus skipping a year", &plus, next("2029-01", ZUSSmallPlus, false), "the next record starts in 2028-01"},
		{"small plus to full", &plus, next("2027-06", ZUSFull, false), ""},
		{"small plus to preferential", &plus, next("2027-06", ZUSPreferential, false), "preferencyjny ZUS cannot follow Mały ZUS Plus"},
		{"full to small plus in January", &full, next("2028-01", ZUSSmallPlus, false), ""},
		{"full to small plus mid-year", &full, next("2027-06", ZUSSmallPlus, false), "only from January"},
		{"full to preferential", &full, next("2027-06", ZUSPreferential, false), "preferencyjny ZUS cannot follow pełny ZUS"},
		{"full sickness change", &full, next("2027-06", ZUSFull, true), ""},
		{"full no change", &full, next("2027-06", ZUSFull, false), "already in force"},
		{"legacy full to preferential", &ZUSState{From: month("2025-01"), Type: ZUSFull, Legacy: true}, next("2026-01", ZUSPreferential, false), "cannot follow pełny ZUS"},
		{"a later status with a business start", &pref, ZUSState{From: month("2027-04"), Type: ZUSFull, BusinessStart: ptr(mustDate("2027-04-01"))}, "business_start belongs to the first ZUS status"},
		{"a business start after the relief", &relief, ZUSState{From: month("2026-09"), Type: ZUSPreferential, BusinessStart: ptr(mustDate("2026-09-01"))}, "business_start belongs to the first ZUS status"},
		{"a business start after legacy settings", &ZUSState{From: month("2025-01"), Type: ZUSFull, Legacy: true}, ZUSState{From: month("2026-01"), Type: ZUSFull, BusinessStart: ptr(mustDate("2026-01-01"))}, "business_start belongs to the first ZUS status"},
		{"legacy preferential to small plus", &ZUSState{From: month("2025-01"), Type: ZUSPreferential, Legacy: true}, next("2026-01", ZUSSmallPlus, false), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckTransition(tt.prev, tt.next)
			if tt.want == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestReplay_ZUSTransitionProblem(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/settings.json"] = &fstest.MapFile{Data: []byte(noZUSSettingsJSON)}
	fsys["inputs/zus-status/2026-01.json"] = &fstest.MapFile{Data: []byte(zusRecord("2026-01", ZUSFull, ""))}
	fsys["inputs/zus-status/2026-09.json"] = &fstest.MapFile{Data: []byte(zusRecord("2026-09", ZUSPreferential, ""))}

	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	l := Replay(in, probs, nil)
	require.NotEmpty(t, l.Problems)
	found := false
	for _, p := range l.Problems {
		if p.Kind == "invalid_zus_transition" {
			found = true
			assert.Equal(t, "2026-09", p.Period)
			assert.Equal(t, "ZUS status 2026-09: preferencyjny ZUS cannot follow pełny ZUS", p.String())
		}
	}
	assert.True(t, found, "the transition problem reaches Ledger.Problems")
}

// smallPlusLedger is a ledger with a 2027 small_plus record (extra JSON for
// its small_plus object) and 2026 register revenue
func smallPlusLedger(t *testing.T, smallPlus string, revenue ...string) *Ledger {
	t.Helper()
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2027-01"),
		zusRecord("2027-01", ZUSSmallPlus, `"small_plus":{"income_year":2026`+smallPlus+`}`))
	limit := NewMoney(dec("120000"))
	p := paramsFor(t, 2027)
	p.SmallPlusRevenueLimit = &limit
	l.Params = map[int]Params{2026: paramsFor(t, 2026), 2027: p}
	l.Register = map[int][]RegisterEntry{}
	for _, r := range revenue {
		l.Register[2026] = append(l.Register[2026], RegisterEntry{Amount: NewMoney(dec(r))})
	}
	return l
}

func TestSmallPlusFigures_FromTheBooks(t *testing.T) {
	l := smallPlusLedger(t, "", "40000.00", "44000.00")
	require.True(t, l.incomeYearCovered(2026), "no opening, books from January")

	l.checkZUSStatuses()
	assert.Empty(t, l.Problems)

	got, probs := l.ExpectedZUS(month("2027-01"))
	require.Empty(t, probs)
	require.NotNil(t, got.SmallPlus)
	// income 84000 × 0.5; 42000 ÷ 365 × 30 = 3452.05; × 0.5 = 1726.03
	revenue := NewMoney(dec("84000.00"))
	assert.Equal(t, SmallPlusBase{IncomeYear: 2026, AnnualRevenue: &revenue, AnnualIncome: NewMoney(dec("42000.00")), IncomeSource: "books",
		BusinessDays: 365, DaysSource: "books", ComputedBase: NewMoney(dec("1726.03"))}, *got.SmallPlus)
	assert.Equal(t, "1726.03", got.SocialBase.StringFixed(2))
}

// the guide's example: revenue 45 000 under ryczałt is an income of 22 500
// (ZUS DRA cz. II guide; art. 18c ust. 12)
func TestSmallPlusIncomeOf(t *testing.T) {
	assert.Equal(t, "22500.00", NewMoney(smallPlusIncomeOf(dec("45000"))).StringFixed(2))
	assert.Equal(t, "0.01", NewMoney(smallPlusIncomeOf(dec("0.01"))).StringFixed(2), "half a grosz rounds up")
}

// the average monthly income is rounded before it is halved (art. 18c ust. 4
// and 2): one rounding of income × 15 ÷ days can be a grosz off
func TestSmallPlusComputedBase_RoundsTwice(t *testing.T) {
	assert.Equal(t, "821.93", NewMoney(smallPlusComputedBase(dec("20000.14"), 365)).StringFixed(2), "the two-step rounding")
	assert.Equal(t, "821.92", NewMoney(RoundGrosze(dec("20000.14").Mul(decimal.NewFromInt(15)).Div(decimal.NewFromInt(365)))).StringFixed(2), "what one rounding gives")
	assert.Equal(t, "1974.92", NewMoney(smallPlusComputedBase(dec("42000"), 319)).StringFixed(2))
}

// the limit is prorated by the days of business (art. 18c ust. 7)
func TestSmallPlusLimit(t *testing.T) {
	limit := dec("120000")
	assert.Equal(t, "120000.00", NewMoney(smallPlusLimit(limit, 2026, 365)).StringFixed(2), "a full year")
	assert.Equal(t, "100602.74", NewMoney(smallPlusLimit(limit, 2026, 306)).StringFixed(2), "from 1 March")
	assert.Equal(t, "100327.87", NewMoney(smallPlusLimit(limit, 2028, 306)).StringFixed(2), "from 1 March of a leap year")
	assert.Equal(t, "120000.00", NewMoney(smallPlusLimit(limit, 2028, 366)).StringFixed(2), "a full leap year")
}

func TestSmallPlusFigures_RecordOverridesDays(t *testing.T) {
	l := smallPlusLedger(t, `,"business_days":319`, "84000.00")
	got, _ := l.ExpectedZUS(month("2027-01"))
	require.NotNil(t, got.SmallPlus)
	assert.Equal(t, "books", got.SmallPlus.IncomeSource)
	assert.Equal(t, "record", got.SmallPlus.DaysSource)
	assert.Equal(t, "1974.92", got.SocialBase.StringFixed(2), "42000 ÷ 319 × 30 = 3949.84, halved")
}

func TestSmallPlusFigures_Problems(t *testing.T) {
	tests := []struct {
		name      string
		smallPlus string
		revenue   []string
		setup     func(l *Ledger)
		want      string
		kind      string
	}{
		{"record revenue differs", `,"annual_revenue":"80000.00"`, []string{"84000.00"}, nil,
			"annual_revenue 80000.00 differs from 84000.00, the 2026 revenue in the books", "zus_status"},
		{"old record income is neither", `,"annual_income":"80000.00"`, []string{"84000.00"}, nil,
			"annual_income 80000.00 is neither 84000.00, the 2026 revenue in the books, nor 42000.00, the income from it", "zus_status"},
		{"revenue above the limit", "", []string{"120000.01"}, nil,
			"the 2026 revenue 120000.01 is above the Mały ZUS Plus limit 120000.00", "zus_status"},
		{"revenue above the prorated limit", `,"business_days":306`, []string{"100602.75"}, nil,
			"the 2026 revenue 100602.75 is above the Mały ZUS Plus limit 100602.74 for 306 days of business (120000.00 for a full year)", "zus_status"},
		{"record revenue above the prorated limit", `,"annual_revenue":"100602.75","business_days":306`, nil, func(l *Ledger) { l.Open = l.Open[3:] },
			"the 2026 revenue 100602.75 is above the Mały ZUS Plus limit 100602.74 for 306 days of business (120000.00 for a full year)", "zus_status"},
		{"limit missing", "", []string{"1000.00"}, func(l *Ledger) {
			p := l.Params[2027]
			p.SmallPlusRevenueLimit = nil
			l.Params[2027] = p
		}, "params 2027 need small_plus_revenue_limit to check the 2026 revenue", "missing_params"},
		{"fewer than 60 days", `,"business_days":59`, []string{"1000.00"}, nil,
			"Mały ZUS Plus needs at least 60 days of business in 2026, not 59", "zus_status"},
		{"books do not hold the year", "", nil, func(l *Ledger) { l.Open = l.Open[3:] },
			"the books do not hold 2026: small_plus needs annual_revenue and business_days", "missing_zus_status"},
		{"only revenue given", `,"annual_revenue":"1000.00"`, nil, func(l *Ledger) { l.Open = l.Open[3:] },
			"the books do not hold 2026: small_plus needs annual_revenue and business_days", "missing_zus_status"},
		{"old record income for a year the books do not hold", `,"annual_income":"84000.00","business_days":319`, nil, func(l *Ledger) { l.Open = l.Open[3:] },
			`inputs/zus-status/2027-01.json gives annual_income 84000.00 for 2026, which the books do not hold, and aga cannot tell whether it is the revenue or the income: add "annual_revenue" with the year's revenue (aga computes the income, half of it under ryczałt) and run aga books replay`, "zus_status"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := smallPlusLedger(t, tt.smallPlus, tt.revenue...)
			if tt.setup != nil {
				tt.setup(l)
			}
			l.checkZUSStatuses()
			require.Len(t, l.Problems, 1, joinProblems(l.Problems))
			assert.Equal(t, "ZUS status 2027-01: "+tt.want, l.Problems[0].String())
			assert.Equal(t, tt.kind, l.Problems[0].Kind)
			assert.Equal(t, "2027-01", l.Problems[0].Period)
		})
	}
}

func TestSmallPlusFigures_FromTheRecord(t *testing.T) {
	l := smallPlusLedger(t, `,"annual_revenue":"84000.00","business_days":319`)
	l.Open = l.Open[3:] // books from April: 2026 not held
	l.checkZUSStatuses()
	assert.Empty(t, l.Problems, "84000 is within the limit for 319 days (104876.71)")

	got, _ := l.ExpectedZUS(month("2027-01"))
	require.NotNil(t, got.SmallPlus)
	assert.Equal(t, "record", got.SmallPlus.IncomeSource)
	assert.Equal(t, "42000.00", got.SmallPlus.AnnualIncome.StringFixed(2))
	assert.Equal(t, "1974.92", got.SocialBase.StringFixed(2))
}

// a record written before annual_revenue, for a year the books do not hold:
// aga cannot tell revenue from income, so the month has no base rather than
// one half or twice the right size
func TestSmallPlusFigures_OldRecordIncomeIsNotGuessed(t *testing.T) {
	l := smallPlusLedger(t, `,"annual_income":"84000.00","business_days":319`)
	l.Open = l.Open[3:]
	got, _ := l.ExpectedZUS(month("2027-01"))
	assert.Nil(t, got.SmallPlus)
	assert.True(t, got.Expected.SocialTotal.IsZero())

	// the books hold the year: the old number agrees with the revenue or the
	// income, and the books' figures are used
	for _, old := range []string{"84000.00", "42000.00"} {
		l := smallPlusLedger(t, `,"annual_income":"`+old+`"`, "84000.00")
		l.checkZUSStatuses()
		assert.Empty(t, l.Problems, old)
		got, _ := l.ExpectedZUS(month("2027-01"))
		require.NotNil(t, got.SmallPlus, old)
		assert.Equal(t, "1726.03", got.SocialBase.StringFixed(2), old)
	}
}

func TestIncomeYearCovered(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-03"), month("2027-01"))
	assert.False(t, l.incomeYearCovered(2026), "books from March, no opening")
	assert.True(t, l.incomeYearCovered(2027))

	l.ZUSStatuses = []ZUSStatus{{From: month("2026-03"), Type: ZUSStartRelief, BusinessStart: ptr(mustDate("2026-03-10"))}}
	assert.True(t, l.incomeYearCovered(2026), "the business started with the books")
	assert.Equal(t, 297, l.businessDays(2026), "10 March to 31 December")

	l.Open = nil
	l.Closed = []Closed{{Month: month("2026-03")}}
	assert.True(t, l.incomeYearCovered(2026), "closed months count")

	l = statusLedger(t, noZUSSettingsJSON, month("2026-07"), month("2027-01"))
	l.Opening = &Opening{Start: month("2026-07"), YTDRevenue: NewMoney(dec("30000.00"))}
	assert.True(t, l.incomeYearCovered(2026), "the opening YTD revenue covers January to June")
	assert.False(t, l.incomeYearCovered(2025))
	l.Register = map[int][]RegisterEntry{2026: {{Amount: NewMoney(dec("12000.00"))}}}
	assert.Equal(t, "42000.00", NewMoney(l.smallPlusRevenue(2026)).StringFixed(2))

	assert.Equal(t, 366, l.businessDays(2028), "leap year")

	l = statusLedger(t, noZUSSettingsJSON, month("2026-05"), month("2027-01"))
	l.ZUSStatuses = []ZUSStatus{{From: month("2026-05"), Type: ZUSPreferential, BusinessStart: ptr(mustDate("2026-05-01"))}}
	assert.True(t, l.incomeYearCovered(2026), "a preferential business started with the books")
	assert.Equal(t, 245, l.businessDays(2026), "1 May to 31 December")
	assert.EqualError(t, l.smallPlusAllowed(2025), "needs a year of business before: the business started 2026-05-01")
}

func TestReplay_SmallPlusIncomeCountsAdjustmentsOnce(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/settings.json"] = &fstest.MapFile{Data: []byte(noZUSSettingsJSON)}
	fsys["inputs/opening.json"] = &fstest.MapFile{Data: []byte(`{"schema":"opening/v1","start":"2026-01","register_last_lp":0,"ytd_revenue":"0","pit_carry":"0"}`)}
	fsys["inputs/adjustments/2026-01-15_FV-2025-11-003.json"] = &fstest.MapFile{Data: []byte(`{"schema":"register-adjustment/v1","date":"2026-01-15","document":"FV/2025/11/003","amount":"-120.00","reason":"x"}`)}
	fsys["inputs/zus-status/2026-01.json"] = &fstest.MapFile{Data: []byte(zusRecord("2026-01", ZUSFull, ""))}

	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	l := Replay(in, probs, nil)

	var invoice, adjustments decimal.Decimal
	for _, e := range l.Register[2026] {
		if e.Document == "FV/2025/11/003" {
			adjustments = adjustments.Add(e.Amount.Decimal)
		} else {
			invoice = invoice.Add(e.Amount.Decimal)
		}
	}
	require.Equal(t, "-120.00", NewMoney(adjustments).StringFixed(2), "the adjustment is one register line")
	assert.Equal(t, NewMoney(invoice.Sub(dec("120"))).StringFixed(2), NewMoney(l.smallPlusRevenue(2026)).StringFixed(2))
}

func TestCheckNewZUSStatus(t *testing.T) {
	newRecord := func(from, typ, extra string) ZUSStatus {
		z, err := Decode[ZUSStatus]([]byte(zusRecord(from, typ, extra)))
		require.NoError(t, err)
		return z
	}
	l := statusLedger(t, noZUSSettingsJSON, month("2026-02"), month("2026-12"),
		zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`),
		zusRecord("2027-01", ZUSFull, ""))

	assert.NoError(t, l.CheckNewZUSStatus(newRecord("2026-09", ZUSPreferential, "")), "between the relief and full")
	assert.EqualError(t, l.CheckNewZUSStatus(newRecord("2026-10", ZUSPreferential, "")),
		"after ulga na start from 2026-02: ulga na start runs until 2026-08-31, so the next status starts in 2026-09")
	assert.EqualError(t, l.CheckNewZUSStatus(newRecord("2026-09", ZUSFull, "")),
		"the next status pełny ZUS from 2027-01 could not follow: pełny ZUS is already in force with the same sickness insurance")
	assert.EqualError(t, l.CheckNewZUSStatus(newRecord("2027-01", ZUSFull, `"sickness_insurance":true`)),
		"a ZUS status from 2027-01 is already recorded (edit inputs/zus-status/2027-01.json and run books replay)")
	assert.EqualError(t, l.CheckNewZUSStatus(ZUSStatus{From: month("2027-03"), Type: "small"}),
		`type "small" must be full, preferential, start_relief or small_plus`)

	assert.EqualError(t, l.CheckNewZUSStatus(newRecord("2026-09", ZUSPreferential, `"business_start":"2026-09-01"`)),
		"after ulga na start from 2026-02: business_start belongs to the first ZUS status")

	l.Closed = []Closed{{Month: month("2026-09")}}
	assert.EqualError(t, l.CheckNewZUSStatus(newRecord("2026-09", ZUSPreferential, "")),
		"2026-09 is closed: a ZUS status can start only after the last closed month 2026-09")
}

func TestCheckNewZUSStatus_BeforeTheBusinessStart(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-05"), month("2026-05"),
		zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-01"`))
	z, err := Decode[ZUSStatus]([]byte(zusRecord("2026-03", ZUSFull, "")))
	require.NoError(t, err)
	assert.EqualError(t, l.CheckNewZUSStatus(z),
		"the next status preferencyjny ZUS from 2026-05 could not follow: business_start belongs to the first ZUS status")
	assert.Contains(t, options(l, "2026-03")[ZUSFull].Reason, "business_start belongs to the first ZUS status")
}

func TestCheckZUSStatuses_BusinessStartAfterLegacy(t *testing.T) {
	legacy := `{"schema":"settings/v1","taxpayer_nip":"5555555555","ryczalt_rate":"0.12",
	  "periods":[{"from":"2025-01","zus_type":"full","vat_method":"cash","eu_services_vat_tax_point":"completion"}]}`
	l := statusLedger(t, legacy, month("2026-01"), month("2026-01"), zusRecord("2026-01", ZUSFull, `"sickness_insurance":true,"business_start":"2026-01-01"`))
	l.checkZUSStatuses()
	require.NotEmpty(t, l.Problems)
	assert.Equal(t, "invalid_zus_transition", l.Problems[0].Kind)
	assert.Contains(t, joinProblems(l.Problems), "business_start belongs to the first ZUS status")
}

// options returns the ZUSOptions of m keyed by type
func options(l *Ledger, m string) map[string]ZUSOption {
	out := map[string]ZUSOption{}
	for _, o := range l.ZUSOptions(month(m)) {
		out[o.Type] = o
	}
	return out
}

func earliest(o ZUSOption) string {
	if o.Earliest == nil {
		return "-"
	}
	return o.Earliest.String()
}

func TestZUSOptions_NoStatus(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-02"), month("2026-02"))
	for _, o := range l.ZUSOptions(month("2026-02")) {
		assert.True(t, o.Allowed, o.Type)
	}
}

func TestZUSOptions_DuringAndAfterTheRelief(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-02"), month("2026-07"),
		zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`))

	during := options(l, "2026-07")
	for _, typ := range []string{ZUSFull, ZUSPreferential} {
		assert.False(t, during[typ].Allowed, typ)
		assert.Equal(t, "2026-09", earliest(during[typ]), typ)
		assert.Contains(t, during[typ].Reason, "ulga na start runs until 2026-08-31")
	}
	assert.False(t, during[ZUSSmallPlus].Allowed)
	assert.Equal(t, "-", earliest(during[ZUSSmallPlus]), "not straight after the relief: the next status starts in 2026-09, without an income year")
	assert.Equal(t, "needs a year of business before: the business started 2026-02-16", during[ZUSSmallPlus].Reason)
	assert.False(t, during[ZUSStartRelief].Allowed)
	assert.Equal(t, "-", earliest(during[ZUSStartRelief]))

	at := options(l, "2026-09")
	assert.True(t, at[ZUSFull].Allowed)
	assert.True(t, at[ZUSPreferential].Allowed)
	assert.False(t, at[ZUSSmallPlus].Allowed)
}

func TestZUSOptions_SmallPlusAndFull(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2027-06"),
		zusRecord("2027-01", ZUSSmallPlus, `"small_plus":{"income_year":2026,"annual_revenue":"0.00","business_days":365}`))

	mid := options(l, "2027-06")
	assert.True(t, mid[ZUSFull].Allowed)
	assert.False(t, mid[ZUSSmallPlus].Allowed)
	assert.Equal(t, "2028-01", earliest(mid[ZUSSmallPlus]))
	assert.False(t, mid[ZUSPreferential].Allowed)
	assert.Equal(t, "-", earliest(mid[ZUSPreferential]), "never after Mały ZUS Plus")

	l = statusLedger(t, noZUSSettingsJSON, month("2027-03"), month("2027-06"), zusRecord("2027-03", ZUSFull, ""))
	full := options(l, "2027-06")
	assert.True(t, full[ZUSFull].Allowed, "with sickness insurance")
	assert.False(t, full[ZUSSmallPlus].Allowed)
	assert.Equal(t, "2028-01", earliest(full[ZUSSmallPlus]), "January only")
	assert.True(t, options(l, "2028-01")[ZUSSmallPlus].Allowed)
}

func TestZUSOptions_SmallPlusFromTheBooks(t *testing.T) {
	l := smallPlusLedger(t, "", "130000.00")
	l.ZUSStatuses = nil
	plus := options(l, "2027-01")[ZUSSmallPlus]
	assert.False(t, plus.Allowed)
	assert.Equal(t, "the 2026 revenue 130000.00 is above the Mały ZUS Plus limit 120000.00", plus.Reason)

	l = smallPlusLedger(t, "", "50000.00")
	l.ZUSStatuses = []ZUSStatus{{From: month("2026-11"), Type: ZUSStartRelief, BusinessStart: ptr(mustDate("2026-11-20"))}}
	plus = options(l, "2027-01")[ZUSSmallPlus]
	assert.False(t, plus.Allowed)
	assert.Contains(t, plus.Reason, "needs at least 60 days of business in 2026, the books show 42")
}

func TestZUSOptions_SmallPlusLimitWithoutParams(t *testing.T) {
	l := smallPlusLedger(t, "", "130000.00")
	l.ZUSStatuses = nil
	delete(l.Params, 2027)
	plus := options(l, "2027-01")[ZUSSmallPlus]
	assert.False(t, plus.Allowed, "the limit set by law, while the year has no params")
	assert.Equal(t, "the 2026 revenue 130000.00 is above the Mały ZUS Plus limit 120000.00", plus.Reason)

	l = smallPlusLedger(t, "", "120000.00")
	l.ZUSStatuses = nil
	delete(l.Params, 2027)
	assert.True(t, options(l, "2027-01")[ZUSSmallPlus].Allowed, "the limit itself is allowed")

	l = smallPlusLedger(t, "", "130000.00")
	l.ZUSStatuses = nil
	p := l.Params[2027]
	p.SmallPlusRevenueLimit = ptr(money("150000.00"))
	l.Params[2027] = p
	assert.True(t, options(l, "2027-01")[ZUSSmallPlus].Allowed, "the params' own limit wins")
}

func TestZUSOptions_SmallPlusRenewalNote(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-12"),
		zusRecord("2026-01", ZUSSmallPlus, `"small_plus":{"income_year":2025,"annual_revenue":"84000.00","business_days":365}`))
	plus := options(l, "2027-01")[ZUSSmallPlus]
	assert.True(t, plus.Allowed)
	assert.Equal(t, "the renewal for 2027: Mały ZUS Plus is recorded year by year", plus.Note)
	assert.False(t, options(l, "2026-12")[ZUSSmallPlus].Allowed, "not within the year")
}

func TestZUSOptions_SicknessChangeNote(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-01"), zusRecord("2026-01", ZUSPreferential, ""))
	opts := options(l, "2026-10")
	assert.True(t, opts[ZUSPreferential].Allowed)
	assert.Equal(t, "sickness change only: adds sickness insurance", opts[ZUSPreferential].Note)
	assert.Empty(t, opts[ZUSFull].Note, "a real change of type")

	l = statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-01"), zusRecord("2026-01", ZUSFull, `"sickness_insurance":true`))
	assert.Equal(t, "sickness change only: ends sickness insurance", options(l, "2026-10")[ZUSFull].Note)

	l = statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-01"))
	for _, o := range l.ZUSOptions(month("2026-01")) {
		assert.Empty(t, o.Note, "no status in force: %s", o.Type)
	}
}

func TestSinceRefusedWhereTheRecordsShowTheStart(t *testing.T) {
	relief := zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`)
	tests := []struct {
		name    string
		records []string
		refused bool
	}{
		{"after the relief", []string{relief, zusRecord("2026-09", ZUSPreferential, `"since":"2025-08"`)}, true},
		{"a sickness change after the relief", []string{relief, zusRecord("2026-09", ZUSPreferential, ""), zusRecord("2027-01", ZUSPreferential, `"sickness_insurance":true,"since":"2025-08"`)}, true},
		{"later in a run from a mid-month start", []string{zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-16"`), zusRecord("2027-01", ZUSPreferential, `"sickness_insurance":true,"since":"2026-06"`)}, true},
		{"later in a run from the 1st", []string{zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-01"`), zusRecord("2027-01", ZUSPreferential, `"sickness_insurance":true,"since":"2026-05"`)}, true},
		{"a run known only from since", []string{zusRecord("2026-09", ZUSPreferential, `"since":"2025-08"`), zusRecord("2027-01", ZUSPreferential, `"sickness_insurance":true,"since":"2025-08"`)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2027-01"), tt.records...)
			l.checkZUSStatuses()
			msg := joinProblems(l.Problems)
			if !tt.refused {
				assert.NotContains(t, msg, "since is not used here")
				return
			}
			assert.Contains(t, msg, "since is not used here: the records show when preferencyjny ZUS began")
			assert.Equal(t, "invalid_zus_transition", l.Problems[0].Kind)

			// books zus-status refuses the same record
			last, err := Decode[ZUSStatus]([]byte(tt.records[len(tt.records)-1]))
			require.NoError(t, err)
			without := statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2027-01"), tt.records[:len(tt.records)-1]...)
			assert.EqualError(t, without.CheckNewZUSStatus(last), "since is not used here: the records show when preferencyjny ZUS began")
		})
	}

	// a run after legacy settings keeps since
	legacy := `{"schema":"settings/v1","taxpayer_nip":"5555555555","ryczalt_rate":"0.12",
	  "periods":[{"from":"2024-01","zus_type":"preferential","vat_method":"cash","eu_services_vat_tax_point":"completion"}]}`
	l := statusLedger(t, legacy, month("2026-01"), month("2026-01"), zusRecord("2026-01", ZUSPreferential, `"sickness_insurance":true,"since":"2024-01"`))
	l.checkZUSStatuses()
	assert.NotContains(t, joinProblems(l.Problems), "since is not used here")

	// a business start added before a run with since makes it refused
	l = statusLedger(t, noZUSSettingsJSON, month("2027-01"), month("2027-01"), zusRecord("2027-01", ZUSPreferential, `"sickness_insurance":true,"since":"2026-06"`))
	first, err := Decode[ZUSStatus]([]byte(zusRecord("2026-05", ZUSPreferential, `"business_start":"2026-05-16"`)))
	require.NoError(t, err)
	assert.EqualError(t, l.CheckNewZUSStatus(first), "the status preferencyjny ZUS from 2027-01: since is not used here: the records show when preferencyjny ZUS began")
}

func TestZUSOptions_PreferentialAfterTheRunEnded(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2028-08"), month("2028-09"),
		zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`),
		zusRecord("2026-09", ZUSPreferential, ""))

	last := options(l, "2028-08")
	assert.True(t, last[ZUSPreferential].Allowed, "a sickness change in the 24th month")

	after := options(l, "2028-09")
	assert.False(t, after[ZUSPreferential].Allowed)
	assert.Equal(t, "preferencyjny ZUS from 2026-09 ended after 24 months in 2028-08", after[ZUSPreferential].Reason)
	assert.Equal(t, "-", earliest(after[ZUSPreferential]), "preferential never comes back")
	assert.True(t, after[ZUSFull].Allowed)
	assert.True(t, after[ZUSSmallPlus].Allowed)
}

// what a closed month's DRA korekta is for (ZUS, "Zasady korygowania
// składki zdrowotnej")
func TestZUSKorektaNeeded(t *testing.T) {
	fraction := func(s string) Fraction { return Fraction{dec(s)} }
	base := ZUSMonth{ZUSType: ZUSFull, Expected: ZUSAmounts{SocialTotal: NewMoney(dec("1649.82")), Health: NewMoney(dec("483.95"))},
		HealthBracket: HealthBracketChoice{Basis: NewMoney(dec("58000")), BaseFraction: fraction("0.6")}}
	with := func(f func(z *ZUSMonth)) ZUSMonth {
		z := base
		f(&z)
		return z
	}
	annual := NewMoney(dec("9233.11"))
	april := with(func(z *ZUSMonth) {
		z.HealthReconciliation = &HealthReconciliation{Year: 2025, Basis: NewMoney(dec("70000")), AnnualBase: &annual, Annual: annual, Declared: annual}
	})
	tests := []struct {
		name         string
		filed, fresh ZUSMonth
		want         bool
	}{
		{"nothing changed", base, base, false},
		{"current year: revenue moves the bracket", base, with(func(z *ZUSMonth) {
			z.HealthBracket.Basis, z.HealthBracket.BaseFraction, z.Expected.Health = NewMoney(dec("63000")), fraction("1"), NewMoney(dec("806.58"))
		}), false},
		{"current year: revenue within the bracket", base, with(func(z *ZUSMonth) { z.HealthBracket.Basis = NewMoney(dec("59000")) }), false},
		{"current year: a rate at the same bracket", base, with(func(z *ZUSMonth) { z.Expected.Health = NewMoney(dec("490.00")) }), true},
		{"current year: a threshold at the same basis", base, with(func(z *ZUSMonth) {
			z.HealthBracket.BaseFraction, z.Expected.Health = fraction("1"), NewMoney(dec("806.58"))
		}), true},
		{"the health mode", base, with(func(z *ZUSMonth) { z.HealthBracket.BasisYear = 2025 }), true},
		{"previous year: revenue within the bracket", with(func(z *ZUSMonth) { z.HealthBracket.BasisYear = 2025 }),
			with(func(z *ZUSMonth) { z.HealthBracket.BasisYear, z.HealthBracket.Basis = 2025, NewMoney(dec("59000")) }), true},
		{"the status", base, with(func(z *ZUSMonth) { z.ZUSType = ZUSPreferential }), true},
		{"social contributions", base, with(func(z *ZUSMonth) { z.Expected.SocialTotal = NewMoney(dec("0.00")) }), true},
		{"the settlement", april, with(func(z *ZUSMonth) {
			r := *april.HealthReconciliation
			r.Basis = NewMoney(dec("71000"))
			z.HealthReconciliation = &r
		}), true},
		{"a settlement frozen without its annual base", with(func(z *ZUSMonth) {
			z.HealthReconciliation = &HealthReconciliation{Year: 2025, Annual: annual}
		}), with(func(z *ZUSMonth) {
			z.HealthReconciliation = &HealthReconciliation{Year: 2025, Annual: NewMoney(dec("9233.16"))}
		}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, zusKorektaNeeded(tt.filed, tt.fresh))
		})
	}
}

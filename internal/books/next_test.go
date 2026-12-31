package books

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func titles(steps []Step) []string {
	var out []string
	for _, s := range steps {
		out = append(out, s.Title)
	}
	return out
}

func stepTitled(t *testing.T, steps []Step, prefix string) Step {
	t.Helper()
	for _, s := range steps {
		if strings.HasPrefix(s.Title, prefix) {
			return s
		}
	}
	require.Failf(t, "no step", "%q in %v", prefix, titles(steps))
	return Step{}
}

func TestNextSteps_NewBooks(t *testing.T) {
	in := Inputs{Params: map[int]Params{}, Hash: "x"}
	s, err := Decode[Settings]([]byte(noZUSSettingsJSON))
	require.NoError(t, err)
	in.Settings = &s
	in.Opening = &Opening{Start: month("2026-01")}
	in.ZUSStatuses = []ZUSStatus{{From: month("2026-01"), Type: ZUSPreferential}}

	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{})
	// aga makes no DRA of 2025, so the April settlement's 2025 figure is asked
	// at once
	assert.Equal(t, []string{"Add the 2026 ZUS parameters", "Choose the health contribution mode for 2026", "Issue or import your first invoice", "If you paid ZUS for 2025-12 in 2026-01, record the payment", "Record the health contributions declared for 2025"}, titles(steps))

	params := steps[0]
	assert.Nil(t, params.File, "aga writes the parameters, nothing to copy")
	assert.Equal(t, []string{"no parameters for 2026 (aga books params 2026)"}, params.Why)
	assert.Equal(t, []string{"aga books params 2026"}, params.Commands)

	inv := steps[2]
	assert.Empty(t, inv.Commands, "the commands are in its ways")
	require.Len(t, inv.Ways, 2, "both ways: issue through aga, or import an invoice issued elsewhere")
	assert.Equal(t, "issue it through aga", inv.Ways[0].Title)
	assert.Equal(t, []string{
		"aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML",
		"aga invoice new --client <client>",
		"aga invoice issue <number>",
	}, inv.Ways[0].Commands)
	assert.Nil(t, inv.Ways[0].File)
	assert.Equal(t, "or import one issued elsewhere, from its PDF", inv.Ways[1].Title)
	assert.Equal(t, []string{
		"aga books import <invoice.json> --ksef-number <KSeF number> --yes",
		"aga books fx-fetch   # the NBP rate the invoice needs",
	}, inv.Ways[1].Commands)
	require.NotNil(t, inv.Ways[1].File, "the example belongs to the import")
	assert.Contains(t, inv.Ways[1].File.Content, `"nip": "5555555555"`)
	assert.Contains(t, inv.Ways[1].File.Content, `"service_period": {"from": "2026-09-01", "to": "2026-09-30"}`, "last month")

	// with an invoice profile aga next asks for each client's invoice instead
	steps = Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{Issuing: true})
	assert.Equal(t, []string{"Add the 2026 ZUS parameters", "Choose the health contribution mode for 2026", "If you paid ZUS for 2025-12 in 2026-01, record the payment", "Record the health contributions declared for 2025"}, titles(steps))
}

func TestNextSteps_NoZUSStatus(t *testing.T) {
	in := testInputs(t)
	s, err := Decode[Settings]([]byte(noZUSSettingsJSON))
	require.NoError(t, err)
	in.Settings = &s

	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{})
	zus := stepTitled(t, steps, "Record your ZUS status")
	assert.Contains(t, zus.Why, "no ZUS status in force in 2026-09 (record one with: aga books zus-status)")
	assert.Contains(t, zus.Commands[0], "aga books zus-check")
}

func TestNextSteps_ZUSStatusCommands(t *testing.T) {
	const check = "   # which statuses can be recorded, and from when"
	addSickness := "add --sickness if you pay voluntary sickness insurance (chorobowe)"
	tests := []struct {
		name        string
		first, last string
		records     []string
		today       string
		why, cmds   []string
	}{
		{name: "Mały ZUS Plus to renew, nothing entered for january", first: "2026-01", last: "2026-12", today: "2027-01-01",
			records: []string{zusRecord("2026-01", ZUSSmallPlus, `"sickness_insurance":true,"small_plus":{"income_year":2025,"annual_revenue":"84000.00","business_days":365}`)},
			why:     []string{"Mały ZUS Plus 2026 does not cover 2027; record the next ZUS status"},
			cmds: []string{"aga books zus-check --from 2027-01" + check,
				"aga books zus-status --from 2027-01 --type full --sickness",
				"aga books zus-status --from 2027-01 --type small-plus --sickness"}},
		{name: "asked in march, still from january", first: "2026-01", last: "2026-12", today: "2027-03-10",
			records: []string{zusRecord("2026-01", ZUSSmallPlus, `"small_plus":{"income_year":2025,"annual_revenue":"84000.00","business_days":365}`)},
			why:     []string{"Mały ZUS Plus 2026 does not cover 2027; record the next ZUS status"},
			cmds: []string{"aga books zus-check --from 2027-01" + check,
				"aga books zus-status --from 2027-01 --type full",
				"aga books zus-status --from 2027-01 --type small-plus"}},
		{name: "preferencyjny ended in december, the books begin in november", first: "2026-11", last: "2026-12", today: "2027-01-04",
			records: []string{zusRecord("2026-11", ZUSPreferential, `"since":"2025-01"`)},
			why:     []string{"preferencyjny ZUS from 2025-01 ended after 24 months in 2026-12; record the next ZUS status"},
			cmds: []string{"aga books zus-check --from 2027-01" + check,
				"aga books zus-status --from 2027-01 --type full",
				"aga books zus-status --from 2027-01 --type small-plus --revenue <amount> --days <days>"}},
		{name: "ulga na start ended", first: "2026-02", last: "2026-08", today: "2026-09-02",
			records: []string{zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`)},
			why:     []string{"ulga na start ended on 2026-08-31; record the next ZUS status", addSickness},
			cmds: []string{"aga books zus-check --from 2026-09" + check,
				"aga books zus-status --from 2026-09 --type full",
				"aga books zus-status --from 2026-09 --type preferential"}},
		{name: "no status at all", first: "2026-09", last: "2026-09", today: "2026-09-10",
			why: []string{"no ZUS status in force in 2026-09 (record one with: aga books zus-status)", addSickness},
			cmds: []string{"aga books zus-check --from 2026-09" + check,
				"aga books zus-status --from 2026-09 --type full",
				"aga books zus-status --from 2026-09 --type preferential   # with --preferential-since if it began before 2026-09",
				"aga books zus-status --from 2026-09 --type small-plus --revenue <amount> --days <days>",
				"aga books zus-status --from 2026-09 --type start-relief --business-start YYYY-MM-DD"}},
		{name: "a record without its figures is corrected, not recorded again", first: "2026-01", last: "2026-01", today: "2026-01-10",
			records: []string{zusRecord("2026-01", ZUSSmallPlus, `"small_plus":{"income_year":2025}`)},
			why: []string{"ZUS status 2026-01: the books do not hold 2025: small_plus needs annual_revenue and business_days",
				"the ZUS status from 2026-01 is recorded already: correct it in inputs/zus-status/2026-01.json"},
			cmds: []string{`aga books replay --reason "<what you fixed>"   # after editing files under inputs/`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := statusLedger(t, noZUSSettingsJSON, month(tt.first), month(tt.last), tt.records...)
			l.checkZUSStatuses()
			s := stepTitled(t, l.NextSteps(mustDate(tt.today), NextOptions{}), "Record your ZUS status")
			assert.Equal(t, tt.why, s.Why)
			assert.Equal(t, tt.cmds, s.Commands)
		})
	}
}

func TestNextSteps_ZUSStatusInForce(t *testing.T) {
	for _, today := range []string{"2026-12-31", "2027-01-04"} {
		l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-12"), zusRecord("2026-01", ZUSFull, ""))
		l.checkZUSStatuses()
		assert.NotContains(t, titles(l.NextSteps(mustDate(today), NextOptions{})), "Record your ZUS status", "pełny ZUS does not run out: %s", today)
	}
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-12"),
		zusRecord("2026-01", ZUSSmallPlus, `"small_plus":{"income_year":2025,"annual_revenue":"84000.00","business_days":365}`))
	l.checkZUSStatuses()
	assert.NotContains(t, titles(l.NextSteps(mustDate("2026-12-31"), NextOptions{})), "Record your ZUS status", "Mały ZUS Plus until december ends")
}

func TestNextSteps_ZUSStatusOverTheLimit(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-11"), month("2026-12"), zusRecord("2026-11", ZUSPreferential, `"since":"2025-01"`))
	l.Opening = &Opening{Start: month("2026-11"), YTDRevenue: money("300000.00")}
	l.checkZUSStatuses()
	s := stepTitled(t, l.NextSteps(mustDate("2027-01-04"), NextOptions{}), "Record your ZUS status")
	assert.Equal(t, []string{"aga books zus-check --from 2027-01   # which statuses can be recorded, and from when",
		"aga books zus-status --from 2027-01 --type full"}, s.Commands, "no Mały ZUS Plus after 300000, before the 2027 params are in too")
}

// smallPlusOffer is the ledger of a payer on pełny ZUS whose books hold 2026
func smallPlusOffer(t *testing.T, revenue string, statuses ...string) *Ledger {
	t.Helper()
	if len(statuses) == 0 {
		statuses = []string{zusRecord("2026-01", ZUSFull, `"sickness_insurance":true`)}
	}
	l := statusLedger(t, noZUSSettingsJSON, month("2026-01"), month("2026-12"), statuses...)
	l.Register = map[int][]RegisterEntry{2026: {{Amount: money(revenue)}}}
	return l
}

func hasSmallPlusStep(l *Ledger, today string) bool {
	return slices.ContainsFunc(titles(l.NextSteps(mustDate(today), NextOptions{})), func(s string) bool {
		return strings.HasPrefix(s, "If you want Mały ZUS Plus")
	})
}

func TestNextSteps_SmallPlusInJanuary(t *testing.T) {
	steps := smallPlusOffer(t, "84000.00").NextSteps(mustDate("2027-01-04"), NextOptions{})
	s := stepTitled(t, steps, "If you want Mały ZUS Plus in 2027, register for it in ZUS by 2027-01-31")
	assert.Contains(t, s.Why, "the 2026 revenue in the books, 84000.00, is within its limit, 120000.00")
	assert.Equal(t, []string{
		"aga books zus-check --from 2027-01 --type small-plus   # records nothing",
		"aga books zus-status --from 2027-01 --type small-plus --sickness   # only once ZUS has your registration",
	}, s.Commands)
	order := titles(steps)
	assert.Greater(t, slices.Index(order, s.Title), slices.IndexFunc(order, func(t string) bool { return strings.HasPrefix(t, "File 2026-") }), "a choice, after the months to file: %v", order)

	assert.True(t, hasSmallPlusStep(smallPlusOffer(t, "120000.00"), "2027-01-31"), "the limit itself, on the last day")
	assert.True(t, hasSmallPlusStep(smallPlusOffer(t, "60000.00", zusRecord("2026-05", ZUSFull, `"business_start":"2026-05-01"`)), "2027-01-04"), "a business of 245 days, within its part of the limit")
}

// books begun in september: the opening has the revenue of the months before
func TestNextSteps_SmallPlusWithOpening(t *testing.T) {
	offered := func(ytd, start string, status string) bool {
		l := smallPlusOffer(t, "21000.00", status)
		l.Opening = &Opening{Start: month(start), YTDRevenue: money(ytd)}
		return hasSmallPlusStep(l, "2027-01-04")
	}
	full := zusRecord("2026-01", ZUSFull, "")
	assert.True(t, offered("84000.00", "2026-09", full))
	assert.False(t, offered("99000.01", "2026-09", full), "over the limit with the revenue before the books")
	assert.False(t, offered("0.00", "2026-09", full), "the revenue before september may just not be given")
	assert.True(t, offered("0.00", "2026-01", full), "nothing before january")
	assert.True(t, offered("0.00", "2026-09", zusRecord("2026-09", ZUSFull, `"business_start":"2026-09-01"`)), "the business began with the books")
	assert.False(t, offered("0.00", "2026-09", zusRecord("2026-05", ZUSFull, `"business_start":"2026-05-01"`)), "the business ran before the books")
}

func TestNextSteps_SmallPlusNotOffered(t *testing.T) {
	part := smallPlusOffer(t, "100000.00", zusRecord("2026-05", ZUSFull, `"business_start":"2026-05-01"`))
	short := smallPlusOffer(t, "5000.00", zusRecord("2026-11", ZUSFull, `"business_start":"2026-11-20"`))
	notHeld := smallPlusOffer(t, "84000.00")
	notHeld.Open = []Month{month("2026-11"), month("2026-12")}
	closed := smallPlusOffer(t, "84000.00")
	closed.Closed = []Closed{{Month: month("2027-01")}}
	tests := []struct {
		name, today string
		l           *Ledger
	}{
		{"december", "2026-12-31", smallPlusOffer(t, "84000.00")},
		{"february", "2027-02-01", smallPlusOffer(t, "84000.00")},
		{"over the limit, without params", "2027-01-04", smallPlusOffer(t, "120000.01")},
		{"over the limit of a part year", "2027-01-04", part},
		{"42 days of business", "2027-01-04", short},
		{"the books do not hold 2026", "2027-01-04", notHeld},
		{"no revenue in the books", "2027-01-04", smallPlusOffer(t, "0.00")},
		{"january closed", "2027-01-04", closed},
		{"preferencyjny", "2027-01-04", smallPlusOffer(t, "84000.00", zusRecord("2026-01", ZUSPreferential, ""))},
		{"recorded already", "2027-01-04", smallPlusOffer(t, "84000.00", zusRecord("2026-01", ZUSFull, ""), zusRecord("2027-01", ZUSSmallPlus, `"small_plus":{"income_year":2026}`))},
		{"36 months used", "2027-01-04", smallPlusOffer(t, "84000.00",
			zusRecord("2023-01", ZUSSmallPlus, `"small_plus":{"income_year":2022,"annual_revenue":"84000.00","business_days":365}`),
			zusRecord("2024-01", ZUSSmallPlus, `"small_plus":{"income_year":2023,"annual_revenue":"84000.00","business_days":365}`),
			zusRecord("2025-01", ZUSSmallPlus, `"small_plus":{"income_year":2024,"annual_revenue":"84000.00","business_days":365}`),
			zusRecord("2026-01", ZUSFull, ""))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.False(t, hasSmallPlusStep(tt.l, tt.today))
		})
	}
}

func TestNextSteps_MonthInProgress(t *testing.T) {
	steps := Replay(testInputs(t), nil, nil).NextSteps(mustDate("2026-09-15"), NextOptions{})
	wait := stepTitled(t, steps, "Wait for 2026-09 to end")
	assert.Contains(t, wait.Why[0], "2026-09 ends on 2026-09-30")
	assert.Equal(t, "2026-09 ends on 2026-09-30; import its invoices as you issue them and its purchases as you receive them", wait.Why[0])
	assert.Equal(t, []string{"aga books period show 2026-09"}, wait.Commands)
	assert.Equal(t, []Way{
		{Title: "Polish purchases, and sales issued elsewhere: fetch them from KSeF", Commands: []string{"aga invoice fetch"}},
		{Title: "a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON", Commands: []string{"aga books import-purchase <purchase.json> --yes"}},
	}, wait.Ways)

	steps = Replay(testInputs(t), nil, nil).NextSteps(mustDate("2026-09-15"), NextOptions{Issuing: true})
	wait = stepTitled(t, steps, "Wait for 2026-09 to end")
	assert.Equal(t, []string{"2026-09 ends on 2026-09-30; record its purchases as you receive them"}, wait.Why,
		"aga next asks for the clients' invoices itself")
	assert.Len(t, wait.Ways, 2)
}

func TestNextSteps_KSeFPaymentsZUSAndClose(t *testing.T) {
	in := testInputs(t)
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{})
	assert.Equal(t, []string{"Record payments when they arrive", "Pay ZUS for 2026-09 and record it", "File 2026-09 and close it"}, titles(steps),
		"the only invoice needs no KSeF number: none has one yet")

	pay := steps[0]
	assert.Equal(t, []string{"aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00"}, pay.Commands)
	zus := steps[1]
	assert.Equal(t, []string{"aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected",
		"aga books zus-paid --date YYYY-MM-DD --for 2026-09 --social 1788.29 --labour-fund 138.47 --health 483.95   # if you paid other amounts"}, zus.Commands)
	assert.Equal(t, "aga invoice fetch                      # first: what KSeF has for the month", steps[2].Commands[0])
	assert.Equal(t, "aga books period show 2026-09          # the figures to file", steps[2].Commands[1], "the comments aligned")
	assert.Equal(t, "aga books zus-dra 2026-09 --html --compare FILE.xml   # or compare aga's DRA with another program's file", steps[2].Commands[3], "any month may be compared with another program's DRA")
	assert.Contains(t, steps[2].Commands[4], "aga books period close 2026-09")

	// a later invoice with a KSeF number makes the earlier ones need one too
	addSale(t, &in, "FV/2026/09/002", "2026-09-30", "100", "2026-10-06")
	in.KSeF = []KSeFNumber{{Invoice: "FV/2026/09/002", KSeFNumber: "K-2"}}
	in.Sales[0].Invoice.IssueDate = mustDate("2026-10-07")
	steps = Replay(in, nil, nil).NextSteps(mustDate("2026-10-08"), NextOptions{})
	ksef := stepTitled(t, steps, "Record the KSeF numbers")
	assert.Equal(t, []string{"invoice FV/2026/09/001 has no KSeF number; invoices issued from 2026-10-06 on need one"}, ksef.Why)
	assert.Equal(t, []string{"aga books set-ksef FV/2026/09/001 <KSeF number>"}, ksef.Commands)
	assert.Equal(t, []string{"Record the KSeF numbers", "Record payments when they arrive", "Pay ZUS for 2026-09 and record it"}, titles(steps),
		"the missing number was the only blocker, and its step is above")
}

func TestNextSteps_FixProblems(t *testing.T) {
	in := testInputs(t)
	in.Sales[0].Invoice.Seller.NIP = "3333333333"
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{})
	fix := steps[0]
	assert.Equal(t, "Fix the problems in the books", fix.Title)
	assert.Contains(t, strings.Join(fix.Why, "\n"), "seller NIP 3333333333 is not the taxpayer NIP 5555555555")
	assert.Contains(t, fix.Commands[len(fix.Commands)-1], "aga books replay")

	for _, title := range titles(steps) {
		assert.NotContains(t, title, "Clear what blocks closing", "the blocker is already in the fix step")
	}
}

func TestNextSteps_MissingParamsOfLaterYear(t *testing.T) {
	in := testInputs(t)
	steps := Replay(in, nil, nil).NextSteps(mustDate("2027-02-01"), NextOptions{})
	params := stepTitled(t, steps, "Add the 2027 ZUS parameters")
	assert.Nil(t, params.File)
	assert.Equal(t, []string{"no parameters for 2027 (aga books params 2027)", "aga has no figures for 2027 yet: update aga, or give the three wages",
		"the figures are first needed for the DRA for 2027-01, due 2027-02-20"}, params.Why)
	assert.Equal(t, []string{"aga books params 2027 --minimum-wage <amount> --forecast-average-wage <amount> --q4-average-wage <amount>"}, params.Commands)
}

// a new year whose figures aga does not ship: the health mode is asked from
// 1 january, the figures after december's steps until january ends
func TestNextSteps_NewYear(t *testing.T) {
	const add, mode = "Add the 2027 ZUS parameters", "Choose the health contribution mode for 2027"
	steps := func(today string, change ...func(*Inputs)) []Step {
		in := testInputs(t)
		in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
		for _, c := range change {
			c(&in)
		}
		return Replay(in, nil, nil).NextSteps(mustDate(today), NextOptions{})
	}
	wait := "the Q4 average wage comes in the Prezes GUS notice after 20 January: wait for it, do not enter an estimate"
	needed := "the figures are first needed for the DRA for 2027-01, due 2027-02-20"

	assert.NotContains(t, titles(steps("2026-12-31")), add)
	assert.NotContains(t, titles(steps("2026-12-31")), mode)

	january := steps("2027-01-01")
	order := titles(january)
	assert.Equal(t, add, order[len(order)-1], "after the months to file: %v", order)
	assert.Equal(t, []string{wait, needed}, stepTitled(t, january, add).Why[2:])
	health := stepTitled(t, january, mode)
	assert.Equal(t, "you choose it in the DRA for January 2027, due 2027-02-20; aga computes no składka zdrowotna in 2027 without it", health.Why[0])
	assert.Equal(t, []string{"aga books health-mode 2027 --mode current-year", "aga books health-mode 2027 --mode previous-year"}, health.Commands)

	february := steps("2027-02-20")
	assert.Equal(t, add, february[0].Title, "it leads once january has ended")
	assert.Equal(t, []string{needed}, february[0].Why[2:], "on the due date")
	assert.Contains(t, stepTitled(t, february, mode).Why[0], "you choose it")

	late := steps("2027-02-21")
	assert.Len(t, late[0].Why, 2, "past the due date")
	assert.Contains(t, stepTitled(t, late, mode).Why[0], "you chose it in the DRA for January 2027;")

	recorded := steps("2027-01-01", func(in *Inputs) { in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026, 2027) })
	assert.NotContains(t, titles(recorded), mode)
}

// a year aga ships needs no waiting: its step leads in january too
func TestNextSteps_NewYearShipped(t *testing.T) {
	in := testInputs(t)
	in.Params = map[int]Params{}
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-01-10"), NextOptions{})
	assert.Equal(t, "Add the 2026 ZUS parameters", steps[0].Title)
	assert.Equal(t, []string{"aga books params 2026"}, steps[0].Commands)
	assert.NotContains(t, strings.Join(steps[0].Why, "\n"), "Prezes GUS")
}

func TestParamsCommand(t *testing.T) {
	why, cmds := paramsCommand(2023, nil, false)
	assert.Equal(t, []string{"aga ships figures from 2025 on: give the three wages of 2023"}, why)
	assert.Equal(t, []string{"aga books params 2023 --minimum-wage <amount> --forecast-average-wage <amount> --q4-average-wage <amount>"}, cmds)

	why, cmds = paramsCommand(2021, nil, false)
	assert.Equal(t, []string{"aga knows the ZUS figures from 2022 on: write inputs/params/2021.json yourself"}, why)
	assert.Equal(t, []string{`aga books replay --reason "2021 parameters"`}, cmds)

	why, cmds = paramsCommand(2026, []string{"params 2026 need small_plus_revenue_limit to check the 2025 revenue"}, true)
	assert.Equal(t, []string{"params 2026 need small_plus_revenue_limit to check the 2025 revenue"}, why, "a file to complete by hand")
	assert.Equal(t, []string{`aga books replay --reason "2026 parameters"`}, cmds)

	assert.Equal(t, "no parameters for 2021 (add inputs/params/2021.json)", missingParams(2021).String())
	assert.Equal(t, "no parameters for 2027 (aga books params 2027)", missingParams(2027).String())

	// the rozliczenie roczne of the year before the books names the command too
	_, probs := Replay(beforeTheBooks(t), nil, nil).ExpectedZUS(NewMonth(2026, time.April))
	var msgs []string
	for _, p := range probs {
		msgs = append(msgs, ProblemText(p))
	}
	assert.Contains(t, strings.Join(msgs, "\n"), "the rozliczenie roczne of 2025 needs the 2025 parameters (aga books params 2025)")
}

func TestNextSteps_VATSurplus(t *testing.T) {
	l := Replay(chainInputs(t), nil, nil)
	s := stepTitled(t, l.NextSteps(mustDate("2026-12-05"), NextOptions{}), "Decide on the VAT surplus")
	assert.Equal(t, []string{
		"2026-10: a VAT surplus (nadwyżka) of 2875 PLN is carried to the next month",
		"2026-11: a VAT surplus (nadwyżka) of 2875 PLN is carried to the next month",
	}, s.Why)
	assert.Equal(t, "aga books vat-refund 2026-10 --amount 2875 --days 40   # only if you ask for a refund", s.Commands[0])

	in := chainInputs(t)
	in.VATRefunds = []VATRefund{refund(october, "2875", 60)}
	for _, st := range Replay(in, nil, nil).NextSteps(mustDate("2026-12-05"), NextOptions{}) {
		assert.NotEqual(t, "Decide on the VAT surplus: carry it or ask for a refund", st.Title, "refunded in full")
	}
}

func TestNextSteps_StartRelief(t *testing.T) {
	in := Inputs{Hash: "x"}
	s, err := Decode[Settings]([]byte(noZUSSettingsJSON))
	require.NoError(t, err)
	in.Settings = &s
	p, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	in.Params = map[int]Params{2026: p}
	in.Opening = &Opening{Start: month("2026-02")}
	start := mustDate("2026-02-16")
	in.ZUSStatuses = []ZUSStatus{{From: month("2026-02"), Type: ZUSStartRelief, BusinessStart: &start}}

	l := Replay(in, nil, nil)
	steps := l.NextSteps(mustDate("2026-03-05"), NextOptions{})
	assert.Equal(t, []string{"Choose the health contribution mode for 2026", "Issue or import your first invoice"}, titles(steps),
		"the blocked close only repeated the health mode")

	health := steps[0]
	assert.Equal(t, "you choose it in your first DRA, for 2026-02, due 2026-03-20; aga computes no składka zdrowotna in 2026 without it", health.Why[0])
	assert.Equal(t, []string{"aga books health-mode 2026 --mode current-year"}, health.Commands, "no previous-year: the business did not run in 2025")
	assert.Len(t, health.Why, 2)

	assert.Contains(t, steps[1].Ways[1].File.Content, `"service_period": {"from": "2026-02-01", "to": "2026-02-28"}`, "not before the business start")

	// once 2026-02 is closed, the example is for the first open month
	l.Open = []Month{month("2026-03")}
	assert.Contains(t, l.importStep(mustDate("2026-03-05"), "", false).Ways[1].File.Content, `"number": "FV/2026/03/001"`)
	assert.Contains(t, l.importStep(mustDate("2026-03-05"), "", false).Ways[1].File.Content, `"sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"`, "shasum unless told otherwise")
	assert.Contains(t, l.importStep(mustDate("2026-03-05"), "certutil -hashfile invoice.pdf SHA256", false).Ways[1].File.Content, `<sha256 of the PDF: certutil -hashfile invoice.pdf SHA256>`)
}

func TestNextSteps_NewPreferentialBusiness(t *testing.T) {
	in := Inputs{Hash: "x"}
	s, err := Decode[Settings]([]byte(noZUSSettingsJSON))
	require.NoError(t, err)
	in.Settings = &s
	p, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	in.Params = map[int]Params{2026: p}
	in.Opening = &Opening{Start: month("2026-05")}
	start := mustDate("2026-05-01")
	in.ZUSStatuses = []ZUSStatus{{From: month("2026-05"), Type: ZUSPreferential, BusinessStart: &start}}

	health := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-05-20"), NextOptions{}), "Choose the health contribution mode for 2026")
	assert.Equal(t, "you choose it in your first DRA, for 2026-05, due 2026-06-20; aga computes no składka zdrowotna in 2026 without it", health.Why[0])
	assert.Equal(t, []string{"aga books health-mode 2026 --mode current-year"}, health.Commands, "no previous-year: the business did not run in 2025")
}

func TestNextSteps_HealthModeOfLongRunningBusiness(t *testing.T) {
	in := testInputs(t)
	in.HealthModes = nil
	health := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{}), "Choose the health contribution mode for 2026")
	assert.Equal(t, "you chose it in the DRA for January 2026; aga computes no składka zdrowotna in 2026 without it", health.Why[0])
	assert.Equal(t, []string{"aga books health-mode 2026 --mode current-year", "aga books health-mode 2026 --mode previous-year"}, health.Commands)
}

func TestNextSteps_CloseMonthWithoutInvoices(t *testing.T) {
	in := testInputs(t)
	// registered in September: the cash method files monthly in its first 12
	// months (art. 99 ust. 3a), so no filing-form warning
	in.Settings.VATRegistration = september
	in.Sales = nil
	in.Opening = &Opening{Start: month("2026-09")}
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{})
	close := stepTitled(t, steps, "File 2026-09 and close it")
	assert.Equal(t, []string{"2026-09 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-10-20, JPK_V7M on 2026-10-25"}, close.Why,
		"the import step above may be for this month")

	in = testInputs(t)
	in.Settings.VATRegistration = september
	close = stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{}), "File 2026-09 and close it")
	assert.Equal(t, []string{"2026-09 is complete: PPE and DRA are due on 2026-10-20, JPK_V7M and VAT-UE on 2026-10-25"}, close.Why)

	// without the registration month, the cash method warns of the form
	close = stepTitled(t, Replay(testInputs(t), nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{}), "File 2026-09 and close it")
	require.Len(t, close.Why, 2)
	assert.Contains(t, close.Why[1], "vat_method is cash and vat_filing is monthly for 2026-09")
}

func TestNextSteps_PayTheRestOfZUS(t *testing.T) {
	steps := func(payments ...ZUSPayment) []Step {
		in := testInputs(t)
		in.KSeF = []KSeFNumber{{Invoice: "FV/2026/09/001", KSeFNumber: "K-1", RecordedOn: mustDate("2026-10-06")}}
		in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-02", "5000.00", 1)}
		in.ZUS = payments
		return Replay(in, nil, nil).NextSteps(mustDate("2026-10-08"), NextOptions{})
	}
	paid := func(social, fund, health string) ZUSPayment {
		return ZUSPayment{Date: mustDate("2026-10-07"), ForMonth: september, Social: NewMoney(dec(social)), LabourFund: NewMoney(dec(fund)), Health: NewMoney(dec(health))}
	}

	got := steps(paid("1788.29", "138.47", "432.54"))
	rest := stepTitled(t, got, "Pay the rest of ZUS for 2026-09 and record it")
	assert.Equal(t, []string{"recorded health 432.54 of 483.95 (51.41 short): pay and record the rest (aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected), or take a payment recorded wrong out (aga books unpay --zus --date YYYY-MM-DD --for 2026-09 --reason …) and record it again"}, rest.Why)
	assert.Equal(t, []string{"aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected",
		"aga books zus-paid --date YYYY-MM-DD --for 2026-09 --social 0.00 --labour-fund 0.00 --health 51.41   # if you paid other amounts"}, rest.Commands)
	for _, s := range got {
		assert.NotEqual(t, "Fix the problems in the books", s.Title, "the shortfall has its own step")
		assert.NotContains(t, s.Title, "Clear what blocks closing", "nothing else blocks the close")
	}

	// a Fundusz Pracy payment alone is short, not unpaid
	got = steps(paid("0", "138.47", "0"))
	stepTitled(t, got, "Pay the rest of ZUS for 2026-09 and record it")
	for _, s := range got {
		assert.NotEqual(t, "Pay ZUS for 2026-09 and record it", s.Title)
	}

	got = steps(paid("1788.29", "138.47", "483.95"))
	stepTitled(t, got, "File 2026-09 and close it")
}

// jpkLedger has every month of 2026 closed with one invoice in January, the
// taxpayer named for JPK files
func jpkLedger(t *testing.T) *Ledger {
	t.Helper()
	s, err := Decode[Settings]([]byte(noZUSSettingsJSON))
	require.NoError(t, err)
	born := mustDate("1985-04-12")
	s.JPK = &JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471"}
	l := &Ledger{Settings: &s}
	entry := RegisterEntry{LP: 1, EntryDate: mustDate("2026-02-02"), RevenueDate: mustDate("2026-01-31"), Document: "FV/2026/01/001", Rate: NewFraction(dec("0.12")), Amount: NewMoney(dec("21015.00"))}
	for m := NewMonth(2026, time.January); m.Year() == 2026; m = m.Next() {
		c := Closed{Month: m}
		if m == NewMonth(2026, time.January) {
			c.Register = []RegisterEntry{entry}
		}
		l.Closed = append(l.Closed, c)
	}
	l.Register = map[int][]RegisterEntry{2026: {entry}}
	l.Sales = []Sale{{Invoice: SaleInvoice{Number: "FV/2026/01/001", Buyer: Buyer{Country: "LT", VATID: "LT123456789"}}, KSeFNumber: "5555555555-20260202-0A1B2C3D4E5F-01"}}
	return l
}

func TestJPKSteps_Send(t *testing.T) {
	l := jpkLedger(t)
	steps := l.jpkSteps(mustDate("2027-01-20"))
	require.Len(t, steps, 1)
	assert.Equal(t, "Send the 2026 JPK_EWP by 2027-04-30", steps[0].Title)
	assert.Equal(t, []string{
		"every month of 2026 is closed; the annual register goes to the tax office with PIT-28",
		"not final: MF gives no official instructions for the rows; check the file before filing",
	}, steps[0].Why)
	assert.Equal(t, []string{
		"aga books jpk-ewp 2026 --check --output JPK_EWP_2026.xml   # look at it first",
		"aga books jpk-ewp 2026 --validate   # when you send it",
	}, steps[0].Commands)

	assert.Equal(t, "Send the 2026 JPK_EWP (due 2027-04-30, late)", l.jpkSteps(mustDate("2027-05-02"))[0].Title)

	// the taxpayer is not named yet
	l.Settings.JPK = &JPKTaxpayer{Surname: "Kowalski"}
	s := l.jpkSteps(mustDate("2027-01-20"))[0]
	assert.Contains(t, s.Why, "the jpk block of settings.json: first_name is missing; birth_date is missing; tax_office_code is missing")
	assert.Equal(t, `aga books replay --reason "jpk taxpayer data"`, s.Commands[0])

	// rows the schema would reject
	l = jpkLedger(t)
	l.Sales[0].KSeFNumber = "K-1"
	assert.Contains(t, l.jpkSteps(mustDate("2027-01-20"))[0].Why, "register line 1 (FV/2026/01/001): K-1 is not a KSeF number (fix it with books set-ksef)")
}

func TestJPKSteps_None(t *testing.T) {
	l := jpkLedger(t)
	l.Closed = l.Closed[:11]
	assert.Empty(t, l.jpkSteps(mustDate("2027-01-20")), "December is not closed")

	l = jpkLedger(t)
	l.Problems = []Problem{{Kind: "invalid_input", Message: "broken"}}
	assert.Empty(t, l.jpkSteps(mustDate("2027-01-20")), "an input problem leads")

	l = jpkLedger(t)
	l.Opening = &Opening{Start: NewMonth(2026, time.July), RegisterLastLP: 14, YTDRevenue: NewMoney(dec("126000"))}
	assert.Empty(t, l.jpkSteps(mustDate("2027-01-20")), "a register taken over in July")

	l = jpkLedger(t)
	for i := range l.Closed {
		l.Closed[i].Month = NewMonth(2025, l.Closed[i].Month.FirstDay().Time().Month())
	}
	assert.Empty(t, l.jpkSteps(mustDate("2026-01-20")), "before JPK_EWP(4)")
}

func TestJPKSteps_Correction(t *testing.T) {
	l := jpkLedger(t)
	rows, _, err := l.EWPRowsOf(2026)
	require.NoError(t, err)
	l.JPKFiled = map[int]JPKFiled{2026: {Record: JPKEWPRecord{Year: 2026, Version: 1}, Rows: rows}}
	assert.Empty(t, l.jpkSteps(mustDate("2027-02-01")), "filed and unchanged")

	entered := mustDate("2026-02-01")
	l.Sales[0].Meta.EnteredOn = &entered
	steps := l.jpkSteps(mustDate("2027-02-01"))
	require.Len(t, steps, 1)
	assert.Equal(t, "Send a JPK_EWP correction for 2026", steps[0].Title)
	assert.Equal(t, []string{"FV/2026/01/001 (2026-01) changed after jpk/2026/JPK_EWP_2026.xml (v1) was written"}, steps[0].Why)
	assert.Equal(t, []string{"aga books jpk-ewp 2026 --validate   # writes JPK_EWP_2026.v2.xml as a korekta"}, steps[0].Commands)

	// the correction written: nothing left
	rows, _, err = l.EWPRowsOf(2026)
	require.NoError(t, err)
	l.JPKFiled[2026] = JPKFiled{Record: JPKEWPRecord{Year: 2026, Version: 2}, Rows: rows}
	assert.Empty(t, l.jpkSteps(mustDate("2027-02-01")))
}

// beforeTheBooks are books from 2026-01 of a business that started on
// preferential ZUS on 2025-05-12, with last year's figures in the opening
func beforeTheBooks(t *testing.T) Inputs {
	t.Helper()
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: NewMonth(2025, time.May), Type: ZUSPreferential, BusinessStart: ptrDate("2025-05-12")})
	in.Opening.Start = NewMonth(2026, time.January)
	revenue, social := NewMoney(dec("50000")), NewMoney(dec("5000"))
	in.Opening.PrevYearRevenue, in.Opening.PrevYearSocialPaid = &revenue, &social
	in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "2000")}
	return in
}

func TestNextSteps_MonthBeforeTheBooks(t *testing.T) {
	// the parameters first: the health contribution needs them
	in := beforeTheBooks(t)
	stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-04-15"), NextOptions{}), "Add the 2025 ZUS parameters")

	in.Params[2025] = in.Params[2026]
	health := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-04-15"), NextOptions{}), "Choose the health contribution mode for 2025")
	assert.Equal(t, "you chose it in your first DRA, for 2025-05; aga computes no składka zdrowotna in 2025 without it", health.Why[0])
	assert.Equal(t, []string{"aga books health-mode 2025 --mode current-year"}, health.Commands, "no previous-year: the business did not run all of 2024")

	in.HealthModes = append(in.HealthModes, healthModes(HealthCurrentYear, 2025)...)
	var left []string
	for _, s := range Replay(in, nil, nil).NextSteps(mustDate("2026-04-15"), NextOptions{}) {
		if strings.Contains(s.Title, "2025") {
			left = append(left, s.Title)
		}
	}
	assert.Equal(t, []string{"Pay ZUS for 2025-12 and record it"}, left, "only its DRA, paid in the books' first month")
	z, _ := Replay(in, nil, nil).ExpectedZUS(NewMonth(2025, time.December))
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-01-20"), ForMonth: NewMonth(2025, time.December),
		Social: z.Expected.SocialTotal, LabourFund: z.Expected.LabourFund, Health: z.Expected.Health})
	for _, s := range Replay(in, nil, nil).NextSteps(mustDate("2026-04-15"), NextOptions{}) {
		assert.NotContains(t, s.Title, "2025", "nothing left for the month before the books")
	}

	// books whose ZUS status starts with the books ask, if it was paid in
	// January, for the payment as made, until one is recorded
	in = newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: NewMonth(2026, time.January), Type: ZUSPreferential})
	left = nil
	for _, s := range Replay(in, nil, nil).NextSteps(mustDate("2026-04-15"), NextOptions{}) {
		if strings.Contains(s.Title, "2025") {
			left = append(left, s.Title)
		}
	}
	assert.Equal(t, []string{"If you paid ZUS for 2025-12 in 2026-01, record the payment", "Record the health contributions declared for 2025"}, left)
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-01-20"), ForMonth: NewMonth(2025, time.December),
		Social: NewMoney(dec("400.00")), LabourFund: NewMoney(dec("0")), Health: NewMoney(dec("300.00"))})
	left = nil
	for _, s := range Replay(in, nil, nil).NextSteps(mustDate("2026-04-15"), NextOptions{}) {
		if strings.Contains(s.Title, "2025") {
			left = append(left, s.Title)
		}
	}
	assert.Equal(t, []string{"Record the health contributions declared for 2025"}, left, "the year before is still to settle")
}

func TestBusinessStartedBeforeTheBooks(t *testing.T) {
	// 2026's health mode: previous-year is not offered, 2025 was not a full year
	in := beforeTheBooks(t)
	in.HealthModes = healthModes(HealthCurrentYear, 2025)
	health := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-02-05"), NextOptions{}), "Choose the health contribution mode for 2026")
	assert.Equal(t, []string{"aga books health-mode 2026 --mode current-year"}, health.Commands)

	// preferential ZUS from June 2025, the first full month: 24 months to May 2027
	record := zusRecord("2025-05", ZUSPreferential, `"business_start":"2025-05-12"`)
	l := statusLedger(t, noZUSSettingsJSON, month("2027-05"), month("2027-05"), record)
	l.checkZUSStatuses()
	assert.Empty(t, l.Problems)
	l = statusLedger(t, noZUSSettingsJSON, month("2027-06"), month("2027-06"), record)
	l.checkZUSStatuses()
	assert.Contains(t, joinProblems(l.Problems), "preferencyjny ZUS from 2025-06 ended after 24 months in 2027-05")

	// a start earlier in the books' year counts the days from it
	l = statusLedger(t, noZUSSettingsJSON, month("2026-07"), month("2026-07"), zusRecord("2026-02", ZUSPreferential, `"business_start":"2026-02-10"`))
	l.Opening = &Opening{Start: month("2026-07"), RegisterLastLP: 14, YTDRevenue: NewMoney(dec("126000"))}
	assert.True(t, l.incomeYearCovered(2026))
	assert.Equal(t, 325, l.businessDays(2026), "10 February to 31 December")
}

func TestNextSteps_UnpaidPurchases(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	paidOnDoc := decodeDomestic(t, domesticEURJSON)
	paidOnDoc.Payments = []DocumentPayment{{Date: mustDate("2026-09-15"), Amount: NewMoney(dec("1"))}}
	in := domesticInputs(t, d, paidOnDoc)
	in.Payments = append(in.Payments, purchasePayment(biuro, "FV/0412/09/2026", "2026-10-03", "10000.00", "PLN", 1))
	pay := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{}), "Record payments when they arrive")
	assert.Contains(t, pay.Why, "purchase FV/0412/09/2026 from Biuro Rachunkowe Sp. z o.o.: 5598.00 PLN not paid yet; its VAT is deducted when you pay it (cash method)")
	assert.Contains(t, pay.Commands, "aga books pay FV/0412/09/2026 --date YYYY-MM-DD --amount 5598.00")
	for _, c := range pay.Commands {
		assert.NotContains(t, c, "FV/EUR/7", "its payments are on the document")
	}

	// under the accrual method nothing waits for the payment
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
	pay = stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{}), "Record payments when they arrive")
	for _, w := range pay.Why {
		assert.NotContains(t, w, "purchase")
	}
}

func TestNextSteps_UnpaidPurchaseSharingASaleNumber(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	in := domesticInputs(t, d)
	in.Sales[0].Invoice.Number = d.Number
	pay := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{}), "Record payments when they arrive")
	assert.Contains(t, pay.Commands, "aga books pay FV/0412/09/2026 --purchase --date YYYY-MM-DD --amount 15598.00")
}

func jpkBlock() *JPKTaxpayer {
	born := mustDate("1985-04-12")
	return &JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471"}
}

// the close step says where the month's JPK_V7M stands when the books have a
// jpk block; without one the taxpayer files it by hand, as before
func TestNextSteps_JPKV7M(t *testing.T) {
	in := testInputs(t)
	// registered in September: the cash method files monthly in its first 12
	// months (art. 99 ust. 3a), so no filing-form warning
	in.Settings.VATRegistration = september
	closeStep := func(records ...JPKV7MRecord) Step {
		t.Helper()
		l := Replay(in, nil, nil)
		if len(records) > 0 {
			l.JPKV7M = map[Month][]JPKV7MRecord{september: records}
		}
		return stepTitled(t, l.NextSteps(mustDate("2026-10-05"), NextOptions{}), "File 2026-09")
	}
	s := closeStep()
	assert.NotContains(t, strings.Join(s.Commands, "\n"), "jpk-v7m")
	assert.Len(t, s.Why, 1)

	in.Settings.JPK = jpkBlock()
	s = closeStep()
	assert.Equal(t, "to have aga write the JPK_V7M: the jpk block of settings.json: email is missing", s.Why[1])
	assert.NotContains(t, strings.Join(s.Commands, "\n"), "jpk-v7m")
	in.Settings.JPK.Email = "jan@example.com"
	s = closeStep()
	assert.Contains(t, s.Why[1], "has no jpk_gtu")

	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{}
	}
	s = closeStep()
	require.Len(t, s.Commands, 7)
	assert.Equal(t, "aga books jpk-v7m 2026-09 --validate   # the JPK_V7M to upload in Klient JPK WEB", s.Commands[3])
	assert.Equal(t, "aga books vat-ue 2026-09 --validate    # the VAT-UE to upload in e-Deklaracje", s.Commands[4])
	assert.Contains(t, s.Commands[6], "aga books period close 2026-09", "written before the close")

	model, err := Replay(in, nil, nil).JPKV7MModel(september)
	require.NoError(t, err)
	declaration, ledger := model.Digests()
	written := JPKV7MRecord{Period: september, Version: 1, Status: FilingGenerated, Parts: bothParts,
		DeclarationDigest: declaration, LedgerDigest: ledger, GTU: []string{}, WrittenOn: mustDate("2026-10-03")}
	s = closeStep(written)
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-09.xml is written: upload it in Klient JPK WEB, then close the month", s.Why[1])
	assert.Len(t, s.Commands, 6, "the VAT-UE is still to write, and the DRA may be compared")

	filed := written
	filed.Status = FilingFiled
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-09.xml is filed", closeStep(filed).Why[1])

	stale := written
	stale.LedgerDigest = "the books before"
	s = closeStep(stale)
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-09.xml, written on 2026-10-03, no longer matches the books: write it again, or record it as filed if you filed it (aga books jpk-v7m 2026-09 --filed)", s.Why[1])
	assert.Equal(t, "aga books jpk-v7m 2026-09 --replace    # if you did not file the one written before", s.Commands[3])

	stale.Status = FilingFiled
	s = closeStep(stale)
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-09.xml, filed, no longer matches the books: file its korekta before closing", s.Why[1])
	assert.Equal(t, "aga books jpk-v7m 2026-09 --validate   # the JPK_V7M to upload in Klient JPK WEB", s.Commands[3])
}

// a korekta of a closed month's JPK_V7M names the file to write before the
// amend, for books with a jpk block
func TestNextSteps_JPKV7MKorekta(t *testing.T) {
	in, sep := closedSeptember(t)
	in.SaleCorrections = []SaleCorrection{validCorrection(t)}
	step := stepTitled(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})).NextSteps(mustDate("2026-11-05"), NextOptions{}), "File the korekty of closed months")
	assert.Equal(t, []string{`aga books period amend 2026-09 --reason "korekta filed on YYYY-MM-DD"`}, step.Commands, "filed by hand")

	in.Settings.JPK = jpkBlock()
	step = stepTitled(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})).NextSteps(mustDate("2026-11-05"), NextOptions{}), "File the korekty of closed months")
	assert.Equal(t, []string{
		"aga books jpk-v7m 2026-09 --validate   # the JPK_V7M korekta to file",
		"aga books vat-ue 2026-09 --validate    # the VAT-UEK to file",
		`aga books period amend 2026-09 --reason "korekta filed on YYYY-MM-DD"`,
	}, step.Commands)
}

// the close step says where the month's VAT-UE stands, for books with a jpk
// block and a month with services to EU buyers
func TestNextSteps_VATUE(t *testing.T) {
	in := testInputs(t)
	closeStep := func(records ...VATUERecord) Step {
		t.Helper()
		l := Replay(in, nil, nil)
		if len(records) > 0 {
			l.VATUE = map[Month][]VATUERecord{september: records}
		}
		return stepTitled(t, l.NextSteps(mustDate("2026-10-05"), NextOptions{}), "File 2026-09")
	}
	assert.NotContains(t, strings.Join(closeStep().Commands, "\n"), "vat-ue", "filed by hand without a jpk block")

	in.Settings.JPK = jpkBlock()
	in.Settings.JPK.TaxOfficeCode = ""
	assert.Contains(t, closeStep().Why, "to have aga write the VAT-UE: the jpk block of settings.json: tax_office_code is missing")
	in.Settings.JPK = jpkBlock()
	assert.Contains(t, closeStep().Commands, "aga books vat-ue 2026-09 --validate    # the VAT-UE to upload in e-Deklaracje")

	_, ue := Replay(in, nil, nil).VAT(september)
	model, err := VATUEModelOf(september, ue)
	require.NoError(t, err)
	written := VATUERecord{FilingHeader: FilingHeader{Period: september, Version: 1, Status: FilingGenerated, WrittenOn: mustDate("2026-10-03")},
		Form: FormVATUE, Rows: model.Rows, Digest: model.Digest()}
	s := closeStep(written)
	assert.Contains(t, s.Why, "jpk/2026/VAT-UE_2026-09.xml is written: upload it in e-Deklaracje, then close the month")
	assert.NotContains(t, strings.Join(s.Commands, "\n"), "vat-ue")

	filed := written
	filed.Status = FilingFiled
	assert.Contains(t, closeStep(filed).Why, "jpk/2026/VAT-UE_2026-09.xml is filed")

	stale := written
	stale.Digest = "the books before"
	s = closeStep(stale)
	assert.Contains(t, s.Why, "jpk/2026/VAT-UE_2026-09.xml, written on 2026-10-03, no longer matches the books: write it again, or record it as filed if you filed it (aga books vat-ue 2026-09 --filed)")
	assert.Contains(t, s.Commands, "aga books vat-ue 2026-09 --replace     # if you did not file the one written before")

	stale.Status = FilingFiled
	s = closeStep(stale)
	assert.Contains(t, s.Why, "jpk/2026/VAT-UE_2026-09.xml, filed, no longer matches the books: file its VAT-UEK before closing")
	assert.Contains(t, s.Commands, "aga books vat-ue 2026-09 --validate    # the VAT-UE to upload in e-Deklaracje")
}

// a month without services to EU buyers has no VAT-UE note, unless a file
// was written for it
func TestVATUENotes_MonthWithoutRows(t *testing.T) {
	in := testInputs(t)
	in.Settings.JPK = jpkBlock()
	l := Replay(in, nil, nil)
	why, command := l.vatUENotes(october)
	assert.Empty(t, why)
	assert.Empty(t, command)

	l.VATUE = map[Month][]VATUERecord{october: {{FilingHeader: FilingHeader{Period: october, Version: 1, Status: FilingGenerated, WrittenOn: mustDate("2026-11-03")},
		Form: FormVATUE, Rows: []VATUERow{ueRow("LT", "123456789", "100")}, Digest: "the books before"}}}
	why, command = l.vatUENotes(october)
	assert.Equal(t, []string{"jpk/2026/VAT-UE_2026-10.xml, written on 2026-11-03, is not needed any more: remove it, or record it as filed if you filed it (aga books vat-ue 2026-10 --filed)"}, why)
	assert.Equal(t, "aga books vat-ue 2026-10 --replace     # if you did not file the one written before", command)
}

// a korekta whose whole-PLN VAT-UE rows stay as filed needs no VAT-UEK; a
// month filed by hand with a buyer at 0 asks what was filed first
func TestNextSteps_VATUEKorekta(t *testing.T) {
	in, sep := closedSeptember(t)
	c := validCorrection(t)
	c.Items = []CorrectionItem{{Item: 2, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("1000.01"))}}
	in.SaleCorrections = []SaleCorrection{c}
	in.Settings.JPK = jpkBlock()
	step := stepTitled(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})).NextSteps(mustDate("2026-11-05"), NextOptions{}), "File the korekty of closed months")
	assert.Contains(t, step.Why, "the VAT-UE of 2026-09 needs no VAT-UEK: its rows in whole PLN are as filed")
	assert.NotContains(t, strings.Join(step.Commands, "\n"), "vat-ue")

	in.SaleCorrections = []SaleCorrection{validCorrection(t)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	for i := range l.Closed {
		if l.Closed[i].Month == september {
			l.Closed[i].VATUE = append(l.Closed[i].VATUE, VATUEService{Country: "DE", VATID: "123456789", Amount: NewWholePLN(dec("0"))})
		}
	}
	step, ok := l.korektaStep()
	require.True(t, ok)
	assert.Contains(t, step.Why, "2026-09 was filed by hand, and its closed figures (snapshot v1) list DE123456789 at 0 PLN: aga does not know whether you filed that. Say what you filed with --hand-filed all (the rows, those at 0 included), nonzero (the rows without those at 0) or none (no VAT-UE for 2026-09)")
	assert.Contains(t, step.Commands, "aga books vat-ue 2026-09 --hand-filed <all|nonzero|none>")
}

func TestNextSteps_JPKV7MClosedVATChanged(t *testing.T) {
	in := closableAccrual(t)
	in.VATRefunds = []VATRefund{refund(september, "50", 40)}
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	in.VATRefunds = []VATRefund{refund(september, "40", 40)}
	commands := func() string {
		var all []string
		for _, s := range Replay(in, nil, ClosedFrom([]PeriodExport{sep})).NextSteps(mustDate("2026-10-05"), NextOptions{}) {
			all = append(all, s.Commands...)
		}
		return strings.Join(all, "\n")
	}
	assert.NotContains(t, commands(), "jpk-v7m")
	in.Settings.JPK = jpkBlock()
	assert.Contains(t, commands(), "aga books jpk-v7m YYYY-MM --validate   # the JPK_V7M korekta to file\naga books period amend YYYY-MM")
}

func zusBlock() *ZUSPayer {
	return &ZUSPayer{PESEL: "85041201234", REGON: "123456785", ShortName: "Kowalski"}
}

// the close step says where the month's DRA stands, for books with a zus
// block
func TestNextSteps_ZUSDRA(t *testing.T) {
	in := testInputs(t)
	closeStep := func(records ...ZUSDRARecord) Step {
		t.Helper()
		l := Replay(in, nil, nil)
		if len(records) > 0 {
			l.ZUSDRA = map[Month][]ZUSDRARecord{september: records}
		}
		return stepTitled(t, l.NextSteps(mustDate("2026-10-05"), NextOptions{}), "File 2026-09")
	}
	// without a zus block: no file to write, a comparison to offer
	s := closeStep()
	assert.NotContains(t, strings.Join(s.Commands, "\n"), "zus-dra 2026-09 --validate", "filed by hand without a zus block")
	assert.Contains(t, s.Commands, "aga books zus-dra 2026-09 --html --compare FILE.xml   # or compare aga's DRA with another program's file")

	// an incomplete one: a note, and still the comparison
	in.Settings.ZUS = zusBlock()
	s = closeStep()
	assert.Contains(t, s.Why, "to have aga write the DRA: for a ZUS DRA, the jpk block of settings.json: first_name is missing; surname is missing; birth_date is missing")
	assert.Contains(t, s.Commands, "aga books zus-dra 2026-09 --html --compare FILE.xml   # or compare aga's DRA with another program's file")
	in.Settings.JPK = jpkBlock()
	s = closeStep()
	assert.Contains(t, s.Commands, "aga books zus-dra 2026-09 --validate   # if you file the DRA from aga: the file to import in ePłatnik")
	assert.Contains(t, s.Commands, "aga books zus-dra 2026-09 --html --compare FILE.xml   # or compare aga's DRA with another program's file")

	l := Replay(in, nil, nil)
	z, _ := l.ExpectedZUS(september)
	model, err := l.ZUSDRAModel(september, z)
	require.NoError(t, err)
	written := ZUSDRARecord{FilingHeader: FilingHeader{Period: september, Version: 1, Status: FilingGenerated, WrittenOn: mustDate("2026-10-03")},
		Documents: []string{DocDRA}, DRA: ZUSDRAState{Identifier: "01", Model: model, Digest: model.DRADigest()}}
	s = closeStep(written)
	assert.Contains(t, s.Why, "zus/2026/ZUS_DRA_2026-09.xml is written: import it in ePłatnik, then close the month")
	assert.NotContains(t, strings.Join(s.Commands, "\n"), "zus-dra")

	filed := written
	filed.Status = FilingFiled
	assert.Contains(t, closeStep(filed).Why, "zus/2026/ZUS_DRA_2026-09.xml is filed")

	stale := written
	stale.DRA.Digest = "the books before"
	s = closeStep(stale)
	assert.Contains(t, s.Why, "zus/2026/ZUS_DRA_2026-09.xml, written on 2026-10-03, no longer matches the books: write it again, or record it as filed if you filed it (aga books zus-dra 2026-09 --filed)")
	assert.Contains(t, s.Commands, "aga books zus-dra 2026-09 --replace    # if you did not file the one written before")
	assert.NotContains(t, strings.Join(s.Commands, "\n"), "--html", "a stale file must be dealt with first")

	stale.Status = FilingFiled
	s = closeStep(stale)
	assert.Contains(t, s.Why, "zus/2026/ZUS_DRA_2026-09.xml, filed, no longer matches the books: file its korekta before closing")
	assert.Contains(t, s.Commands, "aga books zus-dra 2026-09 --validate   # the DRA to import in ePłatnik")
}

// a closed month whose DRA changed names the korekta to write: --identifier
// when it was filed by hand, --replace when a candidate waits
func TestNextSteps_ZUSDRAKorekta(t *testing.T) {
	in, sep := closedSeptember(t)
	in.ZUSHolidays = []ZUSHoliday{granted("2026-09", HolidaySicknessExempt)}
	step := func(records ...ZUSDRARecord) Step {
		t.Helper()
		l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
		if len(records) > 0 {
			l.ZUSDRA = map[Month][]ZUSDRARecord{september: records}
		}
		return stepTitled(t, l.NextSteps(mustDate("2026-11-05"), NextOptions{}), "Fix the problems in the books")
	}
	assert.NotContains(t, strings.Join(step().Commands, "\n"), "zus-dra", "filed by hand without a zus block")

	in.Settings.ZUS, in.Settings.JPK = zusBlock(), jpkBlock()
	assert.Contains(t, step().Commands, "aga books zus-dra 2026-09 --identifier NN   # the DRA korekta, the next number after the last one sent")

	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	model, err := l.ZUSDRAModel(september, sep.ZUS)
	require.NoError(t, err)
	filed := ZUSDRARecord{FilingHeader: FilingHeader{Period: september, Version: 1, Status: FilingFiled, WrittenOn: mustDate("2026-10-03")},
		Documents: []string{DocDRA}, DRA: ZUSDRAState{Identifier: "01", Model: model, Digest: model.DRADigest()}}
	assert.Contains(t, step(filed).Commands, "aga books zus-dra 2026-09 --validate   # the DRA korekta to file")
	candidate := filed
	candidate.Version, candidate.Status = 2, FilingGenerated
	assert.Contains(t, step(filed, candidate).Commands, "aga books zus-dra 2026-09 --replace    # the DRA korekta to file")
}

func TestNextSteps_HealthDeclared(t *testing.T) {
	const title = "Record the health contributions declared for 2025"
	stepOf := func(l *Ledger, today string) (Step, bool) {
		for _, s := range l.NextSteps(mustDate(today), NextOptions{}) {
			if s.Title == title {
				return s, true
			}
		}
		return Step{}, false
	}
	business := func(t *testing.T, from Month, start string, books Month) Inputs {
		in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: from, Type: ZUSPreferential, BusinessStart: ptrDate(start)})
		in.Opening.Start = books
		in.Params[2025] = params2025(t)
		in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
		return in
	}

	t.Run("a february start asks at once", func(t *testing.T) {
		in := startInputs(t, NewMonth(2026, time.February))
		in.Params[2025] = params2025(t)
		s, ok := stepOf(Replay(in, nil, nil), "2026-02-10")
		require.True(t, ok)
		assert.Equal(t, []string{
			"the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025",
			"if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12",
		}, s.Why)
		assert.Equal(t, []string{"aga books health-declared 2025 <amount>"}, s.Commands)

		in.HealthDeclared = []HealthDeclared{declaredRecord(2025, "9233.16")}
		_, ok = stepOf(Replay(in, nil, nil), "2026-02-10")
		assert.False(t, ok, "recorded")
	})

	t.Run("a january start with december computed waits for its DRA", func(t *testing.T) {
		// the test books hold months to September, so April already asks:
		// the step alone, without April's problem
		in := januaryStart(t, "250000")
		in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
		l := Replay(in, nil, nil)
		_, ok := l.healthDeclaredStep(nil)
		assert.False(t, ok, "December's DRA is neither filed nor paid")

		if l.ZUSDRA == nil {
			l.ZUSDRA = map[Month][]ZUSDRARecord{}
		}
		l.ZUSDRA[december2025] = []ZUSDRARecord{{FilingHeader: FilingHeader{Schema: SchemaZUSDRA, Period: december2025, Version: 1, Status: FilingFiled}}}
		s, ok := l.healthDeclaredStep(nil)
		require.True(t, ok, "December's DRA filed")
		require.Len(t, s.Why, 3)
		assert.Equal(t, "the DRAs for 2025-01–2025-11 are your earlier bookkeeping's; the one for 2025-12, which aga made, has 769.43", s.Why[2])

		z, _ := Replay(in, nil, nil).ExpectedZUS(december2025)
		in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-01-20"), ForMonth: december2025,
			Social: z.Expected.SocialTotal, LabourFund: z.Expected.LabourFund, Health: z.Expected.Health})
		_, ok = Replay(in, nil, nil).healthDeclaredStep(nil)
		assert.True(t, ok, "December paid")
	})

	t.Run("april asks once, before december is filed", func(t *testing.T) {
		in := januaryStart(t, "250000")
		in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
		steps := Replay(in, nil, nil).NextSteps(mustDate("2026-04-15"), NextOptions{})
		stepTitled(t, steps, title)
		var lines []string
		for _, s := range steps {
			for _, why := range s.Why {
				if strings.Contains(why, "health contributions declared for the whole of 2025") {
					lines = append(lines, s.Title+": "+why)
				}
			}
		}
		assert.Len(t, lines, 1, "April's problem is the step's, not a fix")
	})

	t.Run("no year before to settle", func(t *testing.T) {
		for name, in := range map[string]Inputs{
			"business from december":     business(t, december2025, "2025-12-01", NewMonth(2026, time.January)),
			"business in the start year": business(t, NewMonth(2026, time.February), "2026-02-16", NewMonth(2026, time.February)),
			"a june start":               startInputs(t, NewMonth(2026, time.June)),
		} {
			for _, today := range []string{"2026-02-10", "2026-04-15", "2026-06-10"} {
				_, ok := stepOf(Replay(in, nil, nil), today)
				assert.False(t, ok, "%s on %s", name, today)
			}
		}
	})
}

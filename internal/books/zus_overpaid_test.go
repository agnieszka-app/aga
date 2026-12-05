package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// paidFor is a payment for month m on a day of the next month
func paidFor(m, social, fund, health string) ZUSPayment {
	return ZUSPayment{Date: month(m).Next().Day(15), ForMonth: month(m), Social: NewMoney(dec(social)), LabourFund: NewMoney(dec(fund)), Health: NewMoney(dec(health))}
}

func overpaidLine(o HolidayOverpayment) string {
	return o.Social.StringFixed(2) + " " + o.LabourFund.StringFixed(2)
}

// the overpayment is the holiday's share of what was paid: per fund,
// min(max(paid − corrected, 0), exempt)
func TestHolidayOverpaid(t *testing.T) {
	// 2026-09 under full ZUS with sickness insured since 2026-07: social
	// 1788.29 (chorobowe 138.47 of it) and Fundusz Pracy 138.47
	for _, tt := range []struct {
		name, sickness, social, fund, want string
	}{
		{"paid in full, chorobowe exempt", HolidaySicknessExempt, "1788.29", "138.47", "1788.29 138.47"},
		{"paid in full, chorobowe due", HolidaySicknessDue, "1788.29", "138.47", "1649.82 138.47"},
		{"paid in part: what is left after the corrected amount", HolidaySicknessDue, "1000.00", "0.00", "861.53 0.00"},
		{"paid above the ordinary amount: the holiday's share only", HolidaySicknessDue, "2000.00", "138.47", "1649.82 138.47"},
		{"paid less than the corrected amount", HolidaySicknessDue, "100.00", "0.00", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := zusLedger(t, nil, paidFor("2026-09", tt.social, tt.fund, "483.95"))
			l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", tt.sickness)}
			o, ok := l.HolidayOverpaid(month("2026-09"))
			if tt.want == "" {
				assert.False(t, ok)
				return
			}
			require.True(t, ok)
			assert.Equal(t, tt.want, overpaidLine(o))
			assert.False(t, o.Filed, "no DRA with the holiday is known to be filed")
		})
	}
}

func TestHolidayOverpaid_Nothing(t *testing.T) {
	sep := month("2026-09")
	l := zusLedger(t, nil)
	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessExempt)}
	_, ok := l.HolidayOverpaid(sep)
	assert.False(t, ok, "nothing paid")

	l = zusLedger(t, nil, paidFor("2026-09", "0.00", "0.00", "483.95"))
	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessExempt)}
	_, ok = l.HolidayOverpaid(sep)
	assert.False(t, ok, "granted before paying: the health contribution only")

	l = zusLedger(t, nil, paidFor("2026-09", "1788.29", "138.47", "483.95"))
	l.ZUSHolidays = map[int]ZUSHoliday{2026: zusHoliday("2026-09")}
	_, ok = l.HolidayOverpaid(sep)
	assert.False(t, ok, "an undated record is not a grant")
	l.ZUSHolidays = map[int]ZUSHoliday{2026: pendingRWS("2026-09", "2026-08-05")}
	_, ok = l.HolidayOverpaid(sep)
	assert.False(t, ok, "a pending RWS")
	l.ZUSHolidays = nil
	_, ok = l.HolidayOverpaid(sep)
	assert.False(t, ok, "cancelled")
}

// filed when aga knows the DRA with the holiday went out: its filed record
// carries the holiday, or the month closed with it
func TestHolidayOverpaid_Filed(t *testing.T) {
	sep := month("2026-09")
	l := zusLedger(t, nil, paidFor("2026-09", "1788.29", "138.47", "483.95"))
	l.ZUSHolidays = map[int]ZUSHoliday{2026: granted("2026-09", HolidaySicknessExempt)}

	ordinary := ZUSDRARecord{FilingHeader: FilingHeader{Period: sep, Version: 1, Status: FilingFiled}, Documents: []string{DocDRA}}
	l.ZUSDRA = map[Month][]ZUSDRARecord{sep: {ordinary}}
	o, ok := l.HolidayOverpaid(sep)
	require.True(t, ok)
	assert.False(t, o.Filed, "the filed DRA is the ordinary one: a preview")
	assert.Contains(t, o.Line(), "(a preview)")

	korekta := ordinary
	korekta.Version = 2
	korekta.DRA.Model.Holiday = &ZUSDRAHoliday{Code: "05 14"}
	l.ZUSDRA[sep] = []ZUSDRARecord{ordinary, korekta}
	o, ok = l.HolidayOverpaid(sep)
	require.True(t, ok)
	assert.True(t, o.Filed)
	assert.Equal(t, "1788.29 138.47", overpaidLine(o), "the same figure as the preview")
	assert.Equal(t, "overpaid for 2026-09: 1926.76 PLN (social 1788.29, Fundusz Pracy 138.47) beyond what the holiday month's DRA asks", o.Line())

	unsent := korekta
	unsent.Version, unsent.Status = 3, FilingGenerated
	l.ZUSDRA[sep] = []ZUSDRARecord{ordinary, unsent}
	o, _ = l.HolidayOverpaid(sep)
	assert.False(t, o.Filed, "written, not filed")
}

// a closed month reads its frozen block once it has the holiday, the live
// figures before; the payment and the paying month's PPE stay as they are
func TestHolidayOverpaid_ClosedMonth(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential})
	may := month("2026-05") // the books start in it
	in.ZUS = []ZUSPayment{paidFor("2026-05", "420.86", "0.00", "483.95")}
	ppe := Replay(in, nil, nil).Export(month("2026-06")).PIT.SocialPaid.StringFixed(2)
	ordinary := closeMonth(t, Replay(in, nil, nil), may, "c1")

	// granted after the close: a preview from the live figures
	in.ZUSHolidays = []ZUSHoliday{granted("2026-05", HolidaySicknessExempt)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{ordinary}))
	o, ok := l.HolidayOverpaid(may)
	require.True(t, ok)
	assert.False(t, o.Filed)
	assert.Equal(t, "420.86 0.00", overpaidLine(o))
	assert.Equal(t, "420.86", ppe)
	assert.Equal(t, ppe, l.Export(month("2026-06")).PIT.SocialPaid.StringFixed(2), "the payment is deducted as made")

	// amended with the holiday: filed, from the frozen block
	amended, err := l.Amend(may, "DRA korekta filed")
	require.NoError(t, err)
	amended.InputCommit = "c2"
	amended = roundTrip(t, amended)
	require.NotNil(t, amended.ZUS.Holiday)
	l = Replay(in, nil, ClosedFrom([]PeriodExport{amended}))
	o, ok = l.HolidayOverpaid(may)
	require.True(t, ok)
	assert.True(t, o.Filed)
	assert.Equal(t, "420.86 0.00", overpaidLine(o))

	// the live figures drift (the decision changed after the amend): the
	// frozen block holds
	in.ZUSHolidays = []ZUSHoliday{granted("2026-05", HolidaySicknessDue)}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{amended}))
	o, _ = l.HolidayOverpaid(may)
	assert.Equal(t, "420.86 0.00", overpaidLine(o))

	// a frozen block whose other figures changed (health) leaves the holiday's share
	frozen := amended
	frozen.ZUS.Expected.Health = NewMoney(dec("500.00"))
	l = Replay(in, nil, ClosedFrom([]PeriodExport{frozen}))
	o, _ = l.HolidayOverpaid(may)
	assert.Equal(t, "420.86 0.00", overpaidLine(o))
}

// aga next names the overpayment in the step that asks for the month's
// korekta: the close step of an open month whose filed DRA changed, the fix
// step of a closed one
func TestNextSteps_HolidayOverpaid(t *testing.T) {
	in := testInputs(t)
	in.Settings.ZUS, in.Settings.JPK = zusBlock(), jpkBlock()
	sep := month("2026-09")
	ordinary, _ := Replay(in, nil, nil).ExpectedZUS(sep)
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-10-05"), ForMonth: sep, Social: ordinary.Expected.SocialTotal, LabourFund: ordinary.Expected.LabourFund, Health: ordinary.Expected.Health}}
	model, err := Replay(in, nil, nil).ZUSDRAModel(sep, ordinary)
	require.NoError(t, err)
	filed := ZUSDRARecord{FilingHeader: FilingHeader{Period: sep, Version: 1, Status: FilingFiled, WrittenOn: mustDate("2026-10-03")},
		Documents: []string{DocDRA}, DRA: ZUSDRAState{Identifier: "01", Model: model, Digest: model.DRADigest()}}
	in.ZUSHolidays = []ZUSHoliday{granted("2026-09", HolidaySicknessExempt)}

	l := Replay(in, nil, nil)
	o, ok := l.HolidayOverpaid(sep)
	require.True(t, ok)
	l.ZUSDRA = map[Month][]ZUSDRARecord{sep: {filed}}
	s := stepTitled(t, l.NextSteps(mustDate("2026-10-06"), NextOptions{}), "File 2026-09")
	assert.Contains(t, s.Why, "zus/2026/ZUS_DRA_2026-09.xml, filed, no longer matches the books: file its korekta before closing")
	assert.Contains(t, s.Why, o.Line())

	// closed with the ordinary DRA, then granted
	in.ZUSHolidays = nil
	snap := closeMonth(t, Replay(in, nil, nil), sep, "c1")
	in.ZUSHolidays = []ZUSHoliday{granted("2026-09", HolidaySicknessExempt)}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	s = stepTitled(t, l.NextSteps(mustDate("2026-10-25"), NextOptions{}), "Fix the problems in the books")
	assert.Contains(t, s.Why, o.Line())
}

// creditInputs: preferential ZUS from 2026-05; May paid as due, June paid
// 579.14 above its social contributions, July's health paid in cash
func creditInputs(t *testing.T) Inputs {
	t.Helper()
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: month("2026-05"), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-01")})
	health, _ := Replay(in, nil, nil).ExpectedZUS(month("2026-05"))
	h := health.Expected.Health.StringFixed(2)
	in.ZUS = []ZUSPayment{
		paidFor("2026-05", "420.86", "0.00", h),
		paidFor("2026-06", "1000.00", "0.00", h),
		paidFor("2026-07", "0.00", "0.00", h),
	}
	return in
}

func creditFor(m, date, social string) ZUSPayment {
	return ZUSPayment{Date: mustDate(date), ForMonth: month(m), Social: NewMoney(dec(social)), LabourFund: NewMoney(dec("0")), Health: NewMoney(dec("0")), Credit: true}
}

func underpaid(l *Ledger, m Month) bool {
	for _, p := range l.Export(m).Problems {
		if p.Kind == KindZUSUnderpaid && p.Period == m.String() {
			return true
		}
	}
	return false
}

// a credit counts towards the month's dues and nowhere else
func TestZUSCredit_CountsForTheDuesOnly(t *testing.T) {
	in := creditInputs(t)
	july, august := month("2026-07"), month("2026-08")
	without := Replay(in, nil, nil)
	require.True(t, underpaid(without, july), "July's social contributions are not paid")

	in.ZUS = append(in.ZUS, creditFor("2026-07", "2026-08-20", "420.86"))
	with := Replay(in, nil, nil)
	assert.False(t, underpaid(with, july), "the credit settles them")
	z, _ := with.ExpectedZUS(july)
	assert.Equal(t, "420.86", z.Paid.Social.StringFixed(2))
	assert.Equal(t, "420.86", with.ZUSCredited(july).StringFixed(2))

	// the PPE of the month it is dated in, the health contribution paid, the
	// health bracket's revenue and April's rozliczenie roczne stay as they were
	a, b := without.Export(august).PIT, with.Export(august).PIT
	assert.Equal(t, a.SocialPaid.StringFixed(2), b.SocialPaid.StringFixed(2))
	assert.Equal(t, a.HealthPaid, b.HealthPaid)
	assert.Equal(t, a.HealthPaidHalf, b.HealthPaidHalf)
	ra, _ := without.revenueLessSocial(month("2026-12"))
	rb, _ := with.revenueLessSocial(month("2026-12"))
	assert.Equal(t, ra.StringFixed(2), rb.StringFixed(2))
	za, _ := without.ExpectedZUS(month("2027-04"))
	zb, _ := with.ExpectedZUS(month("2027-04"))
	assert.Equal(t, za.HealthReconciliation, zb.HealthReconciliation)
	assert.Equal(t, za.Expected.Health.StringFixed(2), zb.Expected.Health.StringFixed(2))
}

// the cap: one total over the other months' overpayments, earlier or later,
// less the credits recorded
func TestZUSCreditRoom(t *testing.T) {
	in := creditInputs(t)
	l := Replay(in, nil, nil)
	assert.Equal(t, "579.14", l.ZUSCreditRoom(month("2026-07")).StringFixed(2))
	assert.Equal(t, "579.14", l.ZUSCreditRoom(month("2026-05")).StringFixed(2), "a later month's overpayment counts")
	assert.Equal(t, "0.00", l.ZUSCreditRoom(month("2026-06")).StringFixed(2), "not from its own overpayment")
	assert.Equal(t, []Month{month("2026-06")}, l.ZUSOverpaidMonths(month("2026-07")))
	assert.Empty(t, l.ZUSOverpaidMonths(month("2026-06")))

	in.ZUS = append(in.ZUS, creditFor("2026-07", "2026-08-20", "420.86"))
	l = Replay(in, nil, nil)
	assert.Equal(t, "158.28", l.ZUSCreditRoom(month("2026-08")).StringFixed(2), "less the credits recorded")
	assert.Equal(t, []Month{month("2026-06")}, l.ZUSOverpaidMonths(month("2026-08")), "a credit makes no overpayment of its own")
}

// a holiday cancelled after its credit leaves the credit, and nothing reports it
func TestZUSCredit_HolidayCancelledAfter(t *testing.T) {
	// July granted after it was paid in full: 420.86 overpaid; August's
	// health paid in cash, its social contributions settled from it
	in := creditInputs(t)
	h := in.ZUS[0].Health.StringFixed(2)
	in.ZUS = []ZUSPayment{in.ZUS[0], paidFor("2026-06", "420.86", "0.00", h), paidFor("2026-07", "420.86", "0.00", h),
		paidFor("2026-08", "0.00", "0.00", h), creditFor("2026-08", "2026-09-20", "420.86")}
	in.ZUSHolidays = []ZUSHoliday{granted("2026-07", HolidaySicknessExempt)}
	l := Replay(in, nil, nil)
	assert.False(t, underpaid(l, month("2026-08")))

	in.ZUSHolidays = nil
	l = Replay(in, nil, nil)
	assert.False(t, underpaid(l, month("2026-08")), "the credit stays as recorded")
	for _, p := range l.Problems {
		assert.NotContains(t, p.Message, "credit", p.Message)
	}
	assert.Equal(t, "0.00", l.ZUSCreditRoom(month("2026-09")).StringFixed(2))
}

// Pay the rest names --credit only when another month was overpaid
func TestNextSteps_PayTheRestNamesACredit(t *testing.T) {
	in := creditInputs(t)
	july := month("2026-07")
	step, ok := Replay(in, nil, nil).zusStep(july, map[string]bool{})
	require.True(t, ok)
	assert.Equal(t, "Pay the rest of ZUS for 2026-07 and record it", step.Title)
	assert.Contains(t, step.Why, "if ZUS settled part of it from the overpayment of 2026-06, record that part: aga books zus-paid --date YYYY-MM-DD --for 2026-07 --credit --social ... --labour-fund ... --health ...")

	in.ZUS[1] = paidFor("2026-06", "420.86", "0.00", in.ZUS[1].Health.StringFixed(2))
	step, ok = Replay(in, nil, nil).zusStep(july, map[string]bool{})
	require.True(t, ok)
	assert.Len(t, step.Why, 1, "no overpayment, no credit line")
}

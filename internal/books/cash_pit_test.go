package books

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cashInputs are testInputs (FV/2026/09/001, EUR 5000, service September 2026,
// issued 2026-10-06) under kasowy PIT from 2026, with payments
func cashInputs(t *testing.T, payments ...Payment) Inputs {
	t.Helper()
	in := testInputs(t)
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
	in.Payments = payments
	return in
}

func TestCashPortions_Payments(t *testing.T) {
	// EUR 3500 against the EUR 3000 left: the excess is no revenue
	l := Replay(cashInputs(t, pay("FV/2026/09/001", "2026-10-14", "2000.00", 1), pay("FV/2026/09/001", "2026-11-05", "3500.00", 2)), nil, nil)
	s := l.Sales[0]
	assert.Equal(t, PITCash, s.PITMethod)
	assert.True(t, s.PITPeriod.IsZero(), "no accrual revenue date")
	assert.Nil(t, s.PIT)
	assert.Empty(t, s.FXDifferences, "a cash payment has no exchange difference")

	require.Len(t, s.PITPortions, 2)
	first, second := s.PITPortions[0], s.PITPortions[1]
	assert.Equal(t, PITPayment, first.Cause)
	assert.Equal(t, "2026-10-14 2026-10 2000.00 1", first.Date.String()+" "+first.Period.String()+" "+first.Amount.StringFixed(2)+" "+strconv.Itoa(first.PaymentSeq))
	require.NotNil(t, first.Rate)
	assert.Equal(t, "2026-10-13", first.Rate.EffectiveDate.String(), "the business day before the payment (art. 11a)")
	assert.Equal(t, "8402.60", first.PLN.StringFixed(2))
	assert.Equal(t, "3000.00", second.Amount.StringFixed(2), "capped at the rest of the net total")
	assert.Equal(t, "12601.20", second.PLN.StringFixed(2))

	var lines []string
	for _, e := range l.Register[2026] {
		lines = append(lines, e.RevenueDate.String()+" "+e.PITCause+" "+e.Amount.StringFixed(2))
	}
	assert.Equal(t, []string{"2026-10-14 payment 8402.60", "2026-11-05 payment 12601.20"}, lines, "no line at the end of the service")
	assert.Equal(t, "8402.60", l.pitAmounts(month("2026-10"))["FV/2026/09/001"].total().StringFixed(2))
	assert.True(t, l.PaymentWithoutFX("FV/2026/09/001", mustDate("2026-10-14")))
	_, ok := l.ComputedFXDifference(nil, "FV/2026/09/001", pay("FV/2026/09/001", "2026-10-14", "2000.00", 1))
	assert.False(t, ok, "fx-fetch removes a stored difference")

	// the September export still lists the invoice for its VAT, with its portions
	e := l.Export(september)
	require.Len(t, e.Sales, 1)
	data, err := MarshalExport(e)
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"pit_period"`)
	assert.Contains(t, string(data), `"pit_method": "cash"`)
	snap, err := DecodeSnapshot([]byte(strings.Replace(string(data), `"status": "open"`, `"status": "closed"`, 1)))
	require.NoError(t, err, "a snapshot holding a cash sale decodes")
	assert.Len(t, snap.Sales[0].PITPortions, 2)
}

func TestCashPortions_AdvanceUnpaidAndPLN(t *testing.T) {
	// an advance before the service ends is revenue when paid
	l := Replay(cashInputs(t, pay("FV/2026/09/001", "2026-09-28", "1000.00", 1)), nil, nil)
	require.Len(t, l.Sales[0].PITPortions, 1)
	require.NotNil(t, l.Sales[0].PITPortions[0].Rate)
	assert.Equal(t, "2026-09-25", l.Sales[0].PITPortions[0].Rate.EffectiveDate.String())

	// unpaid: no revenue at all yet
	l = Replay(cashInputs(t), nil, nil)
	assert.Empty(t, l.Sales[0].PITPortions)
	assert.Empty(t, l.Register[2026])

	// a PLN invoice converts at 1
	in := cashInputs(t, Payment{Schema: SchemaPayment, Invoice: "FV/2026/09/001", Date: mustDate("2026-10-14"), Amount: money("5000.00"), Currency: "PLN", Seq: 1})
	in.Sales[0].Invoice.Currency = "PLN"
	l = Replay(in, nil, nil)
	require.Len(t, l.Sales[0].PITPortions, 1)
	assert.Equal(t, "5000.00", l.Sales[0].PITPortions[0].PLN.StringFixed(2))
}

func TestCashPortions_BeforeTheBooksAndStoredDifference(t *testing.T) {
	// a payment before the books start lowers the balance and stays with the
	// bookkeeping kept before
	in := cashInputs(t, pay("FV/2026/09/001", "2026-10-14", "2000.00", 1), pay("FV/2026/09/001", "2026-11-05", "3000.00", 2))
	in.Opening = &Opening{Schema: SchemaOpening, Start: month("2026-11"), YTDRevenue: money("0.00"), PITCarry: money("0.00"), VATCarryIn: NewWholePLN(dec("0")), YTDSocialPaid: money("0.00")}
	l := Replay(in, nil, nil)
	require.Len(t, l.Sales[0].PITPortions, 1)
	assert.Equal(t, "2026-11-05 3000.00", l.Sales[0].PITPortions[0].Date.String()+" "+l.Sales[0].PITPortions[0].Amount.StringFixed(2))

	// a difference stored before the switch to cash is reported
	stored := pay("FV/2026/09/001", "2026-10-14", "5000.00", 1)
	stored.FXDifference = &PaymentFXDifference{Difference: money("12.00"), SetBy: SetByApp}
	l = Replay(cashInputs(t, stored), nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "the payment of 2026-10-14 has a stored exchange difference, but under kasowy PIT a payment is revenue at its own rate and has none")
	assert.Empty(t, l.Sales[0].FXDifferences, "it is not booked")
}

// eurRates are made-up EUR rates for the weekdays of a period: 4.30 plus a
// hundredth of the day of the month
func eurRates(from, to string) FXRates {
	f := FXRates{Schema: SchemaFXRates, Source: "nbp", Currency: "EUR", Covered: Period{From: mustDate(from), To: mustDate(to)}}
	n := 0
	for day := f.Covered.From; !day.After(f.Covered.To); day = day.AddDays(1) {
		if wd := day.Time().Weekday(); wd == 0 || wd == 6 {
			continue
		}
		n++
		f.Rates = append(f.Rates, FXRate{Table: strconv.Itoa(n) + "/A/NBP/2027", EffectiveDate: day, Rate: NewRate(dec("4.3000").Add(dec("0.0001").Mul(dec(day.Time().Format("2")))))})
	}
	return f
}

// deadlineInputs: FV/2025/01/001, EUR 1000, issued 2025-02-03 (deadline
// 2027-02-03), kasowy PIT from 2025, the books starting in start
func deadlineInputs(t *testing.T, start string, payments ...Payment) Inputs {
	t.Helper()
	in := testInputs(t)
	in.Sales[0].Invoice.Number = "FV/2025/01/001"
	in.Sales[0].Invoice.IssueDate = mustDate("2025-02-03")
	in.Sales[0].Invoice.ServicePeriod = Period{From: mustDate("2025-01-01"), To: mustDate("2025-01-31")}
	in.Sales[0].Invoice.Items = in.Sales[0].Invoice.Items[:1]
	in.Sales[0].Invoice.Items[0].Quantity = frac("1")
	in.Sales[0].Invoice.Items[0].NetPrice = money("1000.00")
	in.Sales[0].Invoice.NetTotal = money("1000.00")
	in.Sales[0].Meta.Invoice = "FV/2025/01/001"
	in.Sales[0].Meta.ImportedOn = mustDate("2025-02-03")
	in.Settings.Periods[0].From = month("2025-01")
	in.Opening = &Opening{Schema: SchemaOpening, Start: month(start), YTDRevenue: money("0.00"), PITCarry: money("0.00"), VATCarryIn: NewWholePLN(dec("0")), YTDSocialPaid: money("0.00")}
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2025, Method: PITCash, RecordedOn: mustDate("2025-02-10")}}
	in.FX = []FXRates{eurRates("2027-01-15", "2027-03-31")}
	p := in.Params[2026]
	p.Year = 2027
	in.Params[2027] = p
	in.Payments = payments
	return in
}

func TestPITDeadline(t *testing.T) {
	assert.Equal(t, "2027-02-03", pitDeadline(mustDate("2025-02-03")).String())
	assert.Equal(t, "2030-02-28", pitDeadline(mustDate("2028-02-29")).String(), "29 February counts to 28 February")
}

func TestDeadlinePortion(t *testing.T) {
	// EUR 1000: 400 before the deadline, 600 after it in the same month
	in := deadlineInputs(t, "2027-02", pay("FV/2025/01/001", "2027-02-01", "400.00", 1), pay("FV/2025/01/001", "2027-02-15", "600.00", 2))
	l := Replay(in, nil, nil)
	s := l.Sales[0]
	require.Len(t, s.PITPortions, 2)
	assert.Equal(t, "2027-02-01 payment 400.00", s.PITPortions[0].Date.String()+" "+s.PITPortions[0].Cause+" "+s.PITPortions[0].Amount.StringFixed(2))
	deadline := s.PITPortions[1]
	assert.Equal(t, "2027-02-03 deadline 600.00", deadline.Date.String()+" "+deadline.Cause+" "+deadline.Amount.StringFixed(2))
	require.NotNil(t, deadline.Rate)
	assert.Equal(t, "2027-02-02", deadline.Rate.EffectiveDate.String())
	assert.Equal(t, "2580.12", deadline.PLN.StringFixed(2), "600 at 4.3002")
	require.Len(t, s.FXDifferences, 1, "only the payment after the deadline")
	assert.Equal(t, "600.00 0.60", s.FXDifferences[0].Amount.StringFixed(2)+" "+s.FXDifferences[0].Difference.StringFixed(2), "600 at 4.3012 against 4.3002")

	assert.True(t, l.PaymentWithoutFX("FV/2025/01/001", mustDate("2027-02-03")), "on the deadline: a payment, no difference")
	assert.False(t, l.PaymentWithoutFX("FV/2025/01/001", mustDate("2027-02-15")))
	b, ok := l.ComputedFXDifference(in.FX, "FV/2025/01/001", pay("FV/2025/01/001", "2027-02-15", "600.00", 2))
	require.True(t, ok, "fx-fetch stores the difference of a late payment")
	assert.Equal(t, "0.60", b.Difference.StringFixed(2))
	_, ok = l.ComputedFXDifference(in.FX, "FV/2025/01/001", pay("FV/2025/01/001", "2027-02-01", "400.00", 1))
	assert.False(t, ok)
	assert.Contains(t, l.NeededFXDates()["EUR"], mustDate("2027-02-03"))
}

func TestDeadlinePortion_BeyondAndBeforeTheBooks(t *testing.T) {
	// the books end before the deadline: nothing yet
	in := deadlineInputs(t, "2026-10")
	in.FX = append(in.FX, eurAutumn2026())
	l := Replay(in, nil, nil)
	assert.Empty(t, l.Sales[0].PITPortions, "a deadline never opens a month")

	// the deadline before the books start, a payment inside them: no line for
	// the deadline, an exchange difference against its rate
	l = Replay(deadlineInputs(t, "2027-03", pay("FV/2025/01/001", "2027-03-10", "1000.00", 1)), nil, nil)
	s := l.Sales[0]
	require.Len(t, s.PITPortions, 1)
	assert.Equal(t, PITDeadline, s.PITPortions[0].Cause)
	require.Len(t, l.Register[2027], 1, "the deadline revenue belongs to the bookkeeping kept before")
	assert.Equal(t, "FV/2025/01/001", l.Register[2027][0].Invoice, "only the exchange-difference line")
	require.Len(t, s.FXDifferences, 1)
	assert.Equal(t, "0.70", s.FXDifferences[0].Difference.StringFixed(2), "1000 at 4.3009 against 4.3002")
	assert.NotContains(t, joinProblems(l.Problems), "fx_missing")
}

func TestDeadlineNote(t *testing.T) {
	note := func(start, today string) []string {
		t.Helper()
		in := deadlineInputs(t, start)
		in.FX = append(in.FX, eurAutumn2026())
		for _, s := range Replay(in, nil, nil).NextSteps(mustDate(today), NextOptions{}) {
			if s.Title == "Record payments when they arrive" {
				return s.Why
			}
		}
		return nil
	}
	assert.Equal(t, []string{"invoice FV/2025/01/001: 1000.00 EUR not paid yet",
		"kasowy PIT: 1000.00 EUR still unpaid on 2027-02-03, two years after the invoice, becomes revenue then"}, note("2026-11", "2026-11-20"))
	assert.Equal(t, []string{"invoice FV/2025/01/001: 1000.00 EUR not paid yet"}, note("2026-10", "2026-10-01"), "more than three months ahead")
	assert.Equal(t, []string{"invoice FV/2025/01/001: 1000.00 EUR not paid yet",
		"kasowy PIT: what was unpaid of FV/2025/01/001 on 2027-02-03, two years after the invoice, is revenue of 2027-02: close the months up to it"}, note("2026-11", "2027-02-10"))
}

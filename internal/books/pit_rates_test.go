package books

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var oct26 = NewMonth(2026, time.October)

// rateLedger is pitLedger with register lines at given rates in October
func rateLedger(lines map[string]string, zus ...ZUSPayment) *Ledger {
	l := pitLedger(nil, zus...)
	for r, amount := range lines {
		l.Register[2026] = append(l.Register[2026], RegisterEntry{RevenueDate: mustDate("2026-10-31"), Rate: rate(r), Amount: NewMoney(dec(amount))})
	}
	l.Open = []Month{oct26}
	return l
}

func pitRates(p PITMonth) []string {
	out := make([]string, len(p.ByRate))
	for i, r := range p.ByRate {
		out[i] = r.Rate.String() + " rev " + r.Revenue.StringFixed(2) + " carry " + r.CarryIn.StringFixed(2) + " social " + r.Social.StringFixed(2) +
			" health " + r.Health.StringFixed(2) + " base " + r.Base.StringFixed(0) + " tax " + r.Tax.String()
	}
	return out
}

func TestPIT_SingleRateHasOneEntry(t *testing.T) {
	l := pitLedger(map[string]string{"2026-09-30": "21014.50"}, zusPaid("2026-09-18", "1600.32", "830.15"))
	got := l.PIT(september)
	assert.Equal(t, PITOK, got.Status)
	assert.Equal(t, "0.12", got.Rate.String())
	assert.Equal(t, []string{"0.12 rev 21014.50 carry 0.00 social 1600.32 health 415.08 base 18999 tax 2279.88"}, pitRates(got))
	assert.Equal(t, "2280", got.Tax.StringFixed(0))

	empty := pitLedger(nil).PIT(september)
	assert.Equal(t, "0.12", empty.Rate.String(), "a month without revenue keeps the settings rate")
	require.Len(t, empty.ByRate, 1)
}

func TestPIT_TwoRatesSplitDeductionsByRevenueShare(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "20000.00", "0.085": "10000.00"}, zusPaid("2026-10-18", "1500.00", "1000.00"))
	got := l.PIT(oct26)
	assert.Equal(t, PITOK, got.Status)
	assert.True(t, got.Rate.IsZero(), "no single rate")
	assert.Equal(t, []string{
		"0.12 rev 20000.00 carry 0.00 social 1000.00 health 333.33 base 18667 tax 2240.04",
		"0.085 rev 10000.00 carry 0.00 social 500.00 health 166.67 base 9333 tax 793.305",
	}, pitRates(got))
	assert.Equal(t, "28000", got.Base.StringFixed(0))
	assert.Equal(t, "3033", got.Tax.StringFixed(0), "2240.04 + 793.305 = 3033.345, rounded once")
	assert.True(t, got.CarryOut.IsZero())

	data, err := json.Marshal(got.ByRate[1])
	require.NoError(t, err)
	assert.Contains(t, string(data), `"tax":"793.305"`)
	data, err = json.Marshal(got.ByRate[0])
	require.NoError(t, err)
	assert.Contains(t, string(data), `"tax":"2240.04"`)
}

func TestPIT_TwoRatesDeductionsAboveRevenue(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "1000.00", "0.085": "500.00"}, zusPaid("2026-10-18", "1600.00", "800.00"))
	got := l.PIT(oct26)
	// 1600 + 400 = 2000 available, 1500 applied: social takes all of it
	assert.Equal(t, []string{
		"0.12 rev 1000.00 carry 0.00 social 1000.00 health 0.00 base 0 tax 0.00",
		"0.085 rev 500.00 carry 0.00 social 500.00 health 0.00 base 0 tax 0.00",
	}, pitRates(got))
	assert.Equal(t, "500.00", got.CarryOut.StringFixed(2))
	assert.Equal(t, "0", got.Tax.StringFixed(0))
}

func TestPIT_TwoRatesWithCarryAndRounding(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "100.00", "0.085": "200.00", "0.03": "0.01"}, zusPaid("2026-10-18", "0.00", "0.02"))
	l.Register[2026] = append(l.Register[2026], RegisterEntry{RevenueDate: mustDate("2026-09-30"), Rate: rate("0.12"), Amount: NewMoney(dec("0.00"))})
	got := l.pitMonth(oct26, dec("300.00"))
	// 300.00 carry + 0.01 health applied = 300.01, all of the revenue
	for _, r := range got.ByRate {
		assert.True(t, r.Base.IsZero(), "%s: deductions equal the revenue exactly", r.Rate)
	}
	assert.Equal(t, "0.00", got.CarryOut.StringFixed(2))
}

func TestPIT_ExchangeLossInsideAPositiveRateTotal(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "1000.00", "0.085": "500.00"})
	l.Register[2026] = append(l.Register[2026], RegisterEntry{RevenueDate: mustDate("2026-10-14"), Rate: rate("0.12"), Amount: NewMoney(dec("-10.00"))})
	l.checkRateRevenue()
	assert.Empty(t, l.Problems)
	got := l.PIT(oct26)
	assert.Equal(t, PITOK, got.Status)
	assert.Equal(t, "990.00", got.ByRate[0].Revenue.StringFixed(2))
}

func TestPIT_NegativeRevenueAtOneOfSeveralRates(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "1000.00", "0.085": "-50.00"}, zusPaid("2026-10-18", "100.00", "40.00"))
	got := l.pitMonth(oct26, dec("10.00"))
	assert.Equal(t, PITUnavailable, got.Status)
	assert.Equal(t, "0", got.Tax.StringFixed(0))
	assert.Equal(t, "130.00", got.CarryOut.StringFixed(2), "10 + 100 + 20 wait for a later month")

	l.checkRateRevenue()
	require.Len(t, l.Problems, 1)
	assert.Equal(t, KindNegativeRateRevenue, l.Problems[0].Kind)
	assert.Equal(t, "2026-10", l.Problems[0].Period)
	assert.Contains(t, ProblemText(l.Problems[0]), "the revenue at 8.5% is -50.00 in a year with several ryczałt rates")
}

func TestPIT_SingleRateNegativeMonthStillCarries(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "-250.00"}, zusPaid("2026-10-18", "100.00", "40.00"))
	l.checkRateRevenue()
	assert.Empty(t, l.Problems, "single-rate books keep today's behaviour")
	got := l.PIT(oct26)
	assert.Equal(t, PITOK, got.Status)
	assert.Equal(t, "370.00", got.CarryOut.StringFixed(2), "250 + 100 + 20, as today")
}

func TestPIT_UnavailableMonthBlocksClosingAndShowsNoTax(t *testing.T) {
	in := closableInputs(t)
	r, err := ResolveRates(in.Sales[0].Invoice, *in.Settings, RateChoice{Items: map[int]Fraction{2: rate("0.085")}}, nil)
	require.NoError(t, err)
	in.Sales[0].Rates = &r
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))

	_, err = l.Close(october)
	assert.ErrorContains(t, err, "the revenue at 12% is -6.40 in a year with several ryczałt rates")

	e := l.Export(october)
	assert.Equal(t, PITUnavailable, e.PIT.Status)
	var out bytes.Buffer
	WriteSummary(&out, e)
	assert.Contains(t, out.String(), "unavailable (see the problems)")

	reg := l.RegisterYear(2026, EntryDateImport).Months[1].PIT
	assert.Equal(t, PITUnavailable, reg.Status)
	assert.Nil(t, reg.TaxDue)
	assert.Nil(t, reg.Base)
	out.Reset()
	WriteRegister(&out, l.RegisterYear(2026, EntryDateImport))
	assert.Contains(t, out.String(), "PPE: unavailable")
}

func TestPIT_SummaryPrintsEachRate(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "20000.00", "0.085": "10000.00"}, zusPaid("2026-10-18", "1500.00", "1000.00"))
	var out bytes.Buffer
	WriteSummary(&out, PeriodExport{Period: oct26, PIT: l.PIT(oct26)})
	assert.Contains(t, out.String(), "base 8.5%")
	assert.Contains(t, out.String(), "793.305")
	assert.Contains(t, out.String(), "tax due")
}

func TestRegisterPIT_OldSnapshotWithoutByRate(t *testing.T) {
	in := closableInputs(t)
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	sep.PIT.ByRate, sep.PIT.Status = nil, ""
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	p := l.RegisterYear(2026, EntryDateImport).Months[0].PIT
	require.Len(t, p.ByRate, 1)
	assert.Equal(t, "0.12", p.ByRate[0].Rate.String())
	assert.Equal(t, "2521.80", p.ByRate[0].Tax.StringFixed(2))
	assert.Equal(t, PITFiled, p.Status)
}

func TestPIT_LossAtOneRateInAMultiRateYear(t *testing.T) {
	// September had revenue at 12% and 8.5%; October has only an exchange
	// loss at 8.5%
	l := rateLedger(map[string]string{"0.085": "-1.60"}, zusPaid("2026-10-18", "100.00", "40.00"))
	l.Register[2026] = append(l.Register[2026],
		RegisterEntry{RevenueDate: mustDate("2026-09-30"), Rate: rate("0.12"), Amount: NewMoney(dec("4000.00"))},
		RegisterEntry{RevenueDate: mustDate("2026-09-30"), Rate: rate("0.085"), Amount: NewMoney(dec("1000.00"))})
	got := l.pitMonth(oct26, dec("0"))
	assert.Equal(t, PITUnavailable, got.Status, "carrying the loss with the deductions would take it off 12% revenue later")
	assert.Equal(t, "120.00", got.CarryOut.StringFixed(2), "only the deductions wait; the loss stays in the register")
	l.checkRateRevenue()
	require.Len(t, l.Problems, 1)
	assert.Contains(t, ProblemText(l.Problems[0]), "the revenue at 8.5% is -1.60 in a year with several ryczałt rates")

	// only exchange losses, at both rates
	l = rateLedger(map[string]string{"0.12": "-6.40", "0.085": "-1.60"})
	assert.Equal(t, PITUnavailable, l.pitMonth(oct26, dec("0")).Status)
}

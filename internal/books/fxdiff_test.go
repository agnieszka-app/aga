package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eurAutumn2026 gives day D the rate 4.2000 + D/10000: revenue 2026-09-30 uses
// 4.2029 (29 Sep), a payment on 2026-10-14 uses 4.2013 (13 Oct)

func TestFXDifference_OnePayment(t *testing.T) {
	in := testInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}

	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, l.Problems)
	diffs := l.Sales[0].FXDifferences
	require.Len(t, diffs, 1)
	assert.Equal(t, "2026-10-13", diffs[0].Rate.EffectiveDate.String())
	assert.Equal(t, "21006.50", diffs[0].PLN.StringFixed(2))
	assert.Equal(t, "-8.00", diffs[0].Difference.StringFixed(2), "5000 × (4.2013 - 4.2029)")

	oct := l.Export(october)
	require.Len(t, oct.Register, 1)
	assert.Equal(t, "2026-10-14", oct.Register[0].RevenueDate.String())
	assert.Equal(t, "różnice kursowe FV/2026/09/001 (wpłata 2026-10-14)", oct.Register[0].Notes)
	assert.Equal(t, 2, oct.Register[0].LP)
	assert.Equal(t, "-8.00", oct.PIT.Revenue.StringFixed(2), "the difference is October revenue")
	assert.Len(t, oct.Sales, 1, "the invoice is listed in the month of its difference")
	assert.Equal(t, []string{"fx_difference"}, oct.FX[0].UsedFor)

	sep := l.Export(september)
	assert.Equal(t, "21014.50", sep.PIT.Revenue.StringFixed(2), "September keeps the invoice-date amount")
	vat, _ := l.VAT(september)
	assert.Equal(t, "21014.50", vat.Rows[0].K11.StringFixed(2), "VAT is not affected")
}

func TestFXDifference_PartialPaymentsAndOverpayment(t *testing.T) {
	in := testInputs(t)
	in.Payments = []Payment{
		pay("FV/2026/09/001", "2026-10-14", "2000", 1), // 4.2013
		pay("FV/2026/09/001", "2026-11-12", "4000", 1), // 4.2010, only 3000 left
	}

	l := Replay(in, nil, nil)
	diffs := l.Sales[0].FXDifferences
	require.Len(t, diffs, 2)
	assert.Equal(t, "-3.20", diffs[0].Difference.StringFixed(2), "2000 × -0.0016")
	assert.Equal(t, "3000.00", diffs[1].Amount.StringFixed(2), "an overpayment counts only up to the invoice total")
	assert.Equal(t, "-5.70", diffs[1].Difference.StringFixed(2), "3000 × -0.0019")

	// each difference is booked on its own internal document
	oct, nov := l.Export(october).Register, l.Export(november).Register
	require.Len(t, oct, 1)
	require.Len(t, nov, 1)
	assert.Equal(t, "DW/RK/P/FV/2026/09/001", oct[0].Document)
	assert.Equal(t, "DW/RK/P/FV/2026/09/001/2", nov[0].Document)
	assert.Equal(t, "FV/2026/09/001", nov[0].Invoice)
}

func TestFXDifference_PositiveAndPLN(t *testing.T) {
	in := testInputs(t)
	// a rate above 4.2029: pretend NBP published 4.3000 on 13 October
	for i, r := range in.FX[0].Rates {
		if r.EffectiveDate.String() == "2026-10-13" {
			in.FX[0].Rates[i].Rate = NewRate(dec("4.3000"))
		}
	}
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}
	l := Replay(in, nil, nil)
	assert.Equal(t, "485.50", l.Sales[0].FXDifferences[0].Difference.StringFixed(2))

	pln := testInputs(t)
	pln.Sales[0].Invoice.Currency = "PLN"
	pln.Payments = []Payment{{Schema: SchemaPayment, Invoice: "FV/2026/09/001", Date: mustDate("2026-10-14"), Amount: NewMoney(dec("5000")), Currency: "PLN", Seq: 1}}
	assert.Empty(t, Replay(pln, nil, nil).Sales[0].FXDifferences, "no difference without a foreign currency")
}

func TestFXDifference_MissingRateIsAProblemNotACorrection(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	in.Payments = []Payment{pay("FV/2026/09/001", "2026-12-14", "5000", 1)} // no December rates
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	var kinds []string
	for _, p := range l.Problems {
		kinds = append(kinds, p.Kind+"@"+p.Period)
	}
	assert.Equal(t, []string{"fx_missing@2026-12"}, kinds)
	assert.Empty(t, l.diffs)
}

func TestFXDifference_ClosedMonthsStayStable(t *testing.T) {
	in := closableInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}
	sep := closeMonth(t, Replay(storedFX(in), nil, nil), september, "c1")
	l := Replay(storedFX(in), nil, ClosedFrom([]PeriodExport{sep}))
	oct := closeMonth(t, l, october, "c2")

	require.Len(t, oct.Register, 1)
	assert.Equal(t, "-8.00", oct.Register[0].Amount.StringFixed(2))

	after := Replay(storedFX(in), nil, ClosedFrom([]PeriodExport{sep, oct}))
	assert.Empty(t, after.diffs, "a frozen exchange difference is not a correction")
	assert.Empty(t, after.Problems)
	assert.Equal(t, Change{Period: october}, ClassifyChange(oct, after, l))

	// a snapshot closed before internal documents named the invoice in document
	legacy := oct
	legacy.Register = append([]RegisterEntry(nil), oct.Register...)
	legacy.Register[0].Document, legacy.Register[0].Invoice = "FV/2026/09/001", ""
	assert.Empty(t, Replay(storedFX(in), nil, ClosedFrom([]PeriodExport{sep, legacy})).diffs, "legacy lines are keyed by document")

	// the payment date was wrong: the difference now belongs to November
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-11-12", "5000", 1)}
	moved := Replay(storedFX(in), nil, ClosedFrom([]PeriodExport{sep, oct}))
	require.Len(t, moved.diffs, 1)
	assert.Equal(t, october, moved.diffs[0].Period)
	assert.Equal(t, "-8.00", NewMoney(moved.diffs[0].FiledPIT.total()).StringFixed(2))
	assert.True(t, moved.diffs[0].CurrentPIT.isZero())
}

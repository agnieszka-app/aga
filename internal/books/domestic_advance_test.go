package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// FV/2026/10/007 of accrualDomestic is issued on 2026-11-02 for October;
// gross 1875.00

const wholeOctober = "23:1000.00/230.00 8:500.00/40.00 5:100.00/5.00"

func noProblemOf(t *testing.T, l *Ledger) {
	t.Helper()
	assert.NotContains(t, strings.ToLower(problemTexts(l)), "fv/2026/10/007")
}

// paid after the services ended, before the invoice: no advance. On accrual
// the VAT stays at completion; under the cash method the payment is its tax
// point
func TestAdvance_PaidAfterTheServicesEnded(t *testing.T) {
	pay := plnPay("FV/2026/10/007", "2026-11-01", "1875.00", 1)
	in := accrualDomestic(t)
	in.Payments = []Payment{pay}
	l := Replay(in, nil, nil)
	noProblemOf(t, l)
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, []string{"2026-10-31 completion 1600.00 " + wholeOctober}, portions(s))
	assert.Equal(t, "1875.00", s.Paid.StringFixed(2), "paid in full")

	l = Replay(cashDomestic(t, BuyerActive, pay), nil, nil)
	noProblemOf(t, l)
	assert.Equal(t, []string{"2026-11-01 payment 1600.00 " + wholeOctober}, portions(saleOf(t, l, "FV/2026/10/007")))
}

// paid before the services ended, in the month they end, before the
// invoice: no advance invoice was needed (art. 106b ust. 1a). On accrual it
// is part of the rest at completion, one row; under the cash method a
// portion on its own date
func TestAdvance_PaidInTheMonthTheServicesEnd(t *testing.T) {
	pay := plnPay("FV/2026/10/007", "2026-10-20", "1875.00", 1)
	in := accrualDomestic(t)
	in.Payments = []Payment{pay}
	l := Replay(in, nil, nil)
	noProblemOf(t, l)
	assert.Equal(t, []string{"2026-10-31 completion 1600.00 " + wholeOctober}, portions(saleOf(t, l, "FV/2026/10/007")))

	l = Replay(cashDomestic(t, BuyerActive, pay), nil, nil)
	noProblemOf(t, l)
	assert.Equal(t, []string{"2026-10-20 payment 1600.00 " + wholeOctober}, portions(saleOf(t, l, "FV/2026/10/007")))
	oct, _ := l.VAT(october)
	require.Len(t, oct.Rows, 1, "October's row, before the invoice exists")
	assert.Equal(t, "2026-11-02", oct.Rows[0].IssueDate.String(), "with the invoice's own dates")
}

// a real advance: paid in a month before the services end, before the
// invoice; refused under both methods, the sale unpaid for it
func TestAdvance_Refused(t *testing.T) {
	want := "the payment of 2026-10-20 is before the invoice was issued on 2026-10-25, in a month before its services end on 2026-11-30: an advance, which needed an advance invoice; aga does not book advances yet (Not in phase 1), so the books keep the sale unpaid for this amount"
	in := earlyDomestic(t, plnPay("FV/2026/10/007", "2026-10-20", "500.00", 1))
	l := Replay(in, nil, nil)
	assert.Contains(t, problemTexts(l), want)
	assert.True(t, saleOf(t, l, "FV/2026/10/007").Paid.IsZero())

	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATCash
	}
	in.Sales[1].Invoice.CashMethod = true
	l = Replay(in, nil, nil)
	assert.Contains(t, problemTexts(l), want)
	assert.Empty(t, saleOf(t, l, "FV/2026/10/007").VAT, "nothing paid, nothing taxed")

	assert.False(t, Advance(in.Sales[0].Invoice, mustDate("2026-01-01")), "an np sale is never an advance here")
}

// kasowy PIT takes a payment before the invoice on its own date
func TestAdvance_KasowyPIT(t *testing.T) {
	in := accrualDomestic(t)
	in.Payments = []Payment{plnPay("FV/2026/10/007", "2026-10-20", "1875.00", 1)}
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
	l := Replay(in, nil, nil)
	noProblemOf(t, l)
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.PITPortions, 1)
	assert.Equal(t, "2026-10 1600.00", s.PITPortions[0].Period.String()+" "+s.PITPortions[0].Amount.StringFixed(2))
}

// under the cash method a payment before the invoice already taxed part of
// its VAT: a correction of its amounts after it is refused
func TestAdvance_CorrectionAfterAnEarlyPayment(t *testing.T) {
	l := Replay(cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-10-20", "500.00", 1)), nil, nil)
	assert.Equal(t, BookedPart, l.CorrectionBooking("FV/2026/10/007", mustDate("2026-11-20")))
}

// the sale booked after its payment's month closed: that month's korekta
func TestAdvance_IntoAClosedMonth(t *testing.T) {
	in := cashDomestic(t, BuyerActive)
	sale, ksef := in.Sales[1], in.KSeF
	in.Sales, in.KSeF = in.Sales[:1], in.KSeF[:1]
	l := Replay(in, nil, nil)
	sept := closeMonth(t, l, september, "c1")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sept})), october, "c2")
	closed := ClosedFrom([]PeriodExport{sept, oct})

	in.Sales, in.KSeF = append(in.Sales, sale), ksef
	in.Payments = []Payment{plnPay("FV/2026/10/007", "2026-10-20", "1875.00", 1)}
	l = Replay(in, nil, closed)
	require.Len(t, l.diffs, 1)
	assert.Equal(t, october, l.diffs[0].Period)
	assert.Contains(t, problemTexts(l), "its VAT is corrected in 2026-10 itself, by a JPK korekta")
}

// paid on 31 December for December's services, the invoice issued in
// January: under the cash method the VAT is December's; the PIT method is
// the issue year's (art. 14c ust. 8-9)
func TestAdvance_PaidOnNewYearsEve(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-12-31", "1875.00", 1))
	inv := &in.Sales[1].Invoice
	inv.IssueDate, inv.ServicePeriod = mustDate("2027-01-05"), Period{From: mustDate("2026-12-01"), To: mustDate("2026-12-31")}
	in.KSeF = in.KSeF[:1]
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")},
		{Schema: SchemaPITMethod, Year: 2027, Method: PITAccrual, RecordedOn: mustDate("2027-01-10")}}
	l := Replay(in, nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, []string{"2026-12-31 payment 1600.00 " + wholeOctober}, portions(s))
	assert.Empty(t, s.PITPortions, "the issue year's method, accrual, not 2026's kasowy PIT")
	assert.Equal(t, "2026-12", s.PITPeriod.String(), "revenue at the service end")
	assert.NotContains(t, problemTexts(l), "an advance")
}

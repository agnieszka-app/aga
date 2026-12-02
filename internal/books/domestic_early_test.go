package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// earlyDomestic is accrualDomestic with FV/2026/10/007 issued on 2026-10-25
// for services from October to 30 November, and payments
func earlyDomestic(t *testing.T, payments ...Payment) Inputs {
	t.Helper()
	in := accrualDomestic(t)
	inv := &in.Sales[1].Invoice
	inv.IssueDate = mustDate("2026-10-25")
	inv.ServicePeriod = Period{From: mustDate("2026-10-01"), To: mustDate("2026-11-30")}
	in.Payments = payments
	return in
}

func portionText(p VATPortion) string {
	var rates []string
	for _, r := range p.Rates {
		rates = append(rates, r.Rate+":"+r.Net.StringFixed(2)+"/"+r.VAT.StringFixed(2))
	}
	return p.TaxPoint.String() + " " + p.Cause + " " + p.Amount.StringFixed(2) + " " + strings.Join(rates, " ")
}

// a payment in a month before the service ends is taxed on receipt for its
// share of the gross, the rest at completion; both sum to the invoice
func TestDomesticEarly_PaymentBeforeCompletion(t *testing.T) {
	l := Replay(earlyDomestic(t, plnPay("FV/2026/10/007", "2026-10-28", "1000.00", 1)), nil, nil)
	require.Empty(t, problemTexts(l))
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.VAT, 2)
	assert.Equal(t, "2026-10-28 payment 853.33 23:533.33/122.67 8:266.67/21.33 5:53.33/2.67", portionText(s.VAT[0]), "1000 of 1875, each field rounded")
	assert.Equal(t, "2026-11-30 completion 746.67 23:466.67/107.33 8:233.33/18.67 5:46.67/2.33", portionText(s.VAT[1]), "the exact rest")

	oct, _ := l.VAT(october)
	require.Len(t, oct.Rows, 1)
	assert.Equal(t, "payment 2026-10-28", oct.Rows[0].Cause+" "+oct.Rows[0].TaxPoint.String())
	assert.Equal(t, "2026-11-30", oct.Rows[0].SaleDate.String(), "the invoice's own sale date, the service end")
	require.Len(t, oct.Pending, 1, "the rest is pending at the end of October")
	assert.Equal(t, "FV/2026/10/007 746.67 2026-11-30 completion", oct.Pending[0].Invoice+" "+oct.Pending[0].Amount.StringFixed(2)+" "+oct.Pending[0].TaxPoint.String()+" "+oct.Pending[0].Cause)
	nov, _ := l.VAT(NewMonth(2026, 11))
	require.Len(t, nov.Rows, 1)
	assert.Empty(t, nov.Pending)
	total := oct.Rows[0].domestic().add(nov.Rows[0].domestic())
	assert.True(t, total.Equal(domesticOf(s.Invoice.VAT)), "the rows sum to the printed figures")
	assert.Equal(t, "123", oct.P20.StringFixed(0))
}

// a payment in the month the service ends changes nothing: one row at
// completion
func TestDomesticEarly_SameMonth(t *testing.T) {
	l := Replay(earlyDomestic(t, plnPay("FV/2026/10/007", "2026-11-10", "1000.00", 1)), nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.VAT, 1)
	assert.Equal(t, "2026-11-30 completion 1600.00 23:1000.00/230.00 8:500.00/40.00 5:100.00/5.00", portionText(s.VAT[0]))
	oct, _ := l.VAT(october)
	require.Len(t, oct.Pending, 1, "issued in October, taxable in November")
}

// paid in full and more before completion: all in the payment's month, the
// excess adds nothing
func TestDomesticEarly_Overpaid(t *testing.T) {
	l := Replay(earlyDomestic(t, plnPay("FV/2026/10/007", "2026-10-28", "1500.00", 1), plnPay("FV/2026/10/007", "2026-10-29", "500.00", 2)), nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.VAT, 2)
	assert.Equal(t, "2026-10-29 payment 320.00 23:200.00/46.00 8:100.00/8.00 5:20.00/1.00", portionText(s.VAT[1]), "capped at the gross")
	assert.Contains(t, problemTexts(l), "paid 2000.00, invoice total 1875.00")
}

// a payment before the invoice exists is an advance, which aga does not book
func TestDomesticEarly_BeforeIssue(t *testing.T) {
	l := Replay(earlyDomestic(t, plnPay("FV/2026/10/007", "2026-10-20", "500.00", 1)), nil, nil)
	assert.Contains(t, problemTexts(l), "the payment of 2026-10-20 is before the invoice was issued on 2026-10-25, in a month before its services end on 2026-11-30: an advance")
	assert.Len(t, saleOf(t, l, "FV/2026/10/007").VAT, 1, "not booked as a payment")
}

// a payment recorded later into a closed month changes that month's domestic
// figures: a difference for its JPK korekta
func TestDomesticEarly_IntoAClosedMonth(t *testing.T) {
	in := earlyDomestic(t)
	l := Replay(in, nil, nil)
	sept := closeMonth(t, l, september, "c1")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sept})), october, "c2")
	closed := ClosedFrom([]PeriodExport{sept, oct})
	require.Empty(t, Replay(in, nil, closed).diffs)

	in.Payments = []Payment{plnPay("FV/2026/10/007", "2026-10-28", "1000.00", 1)}
	l = Replay(in, nil, closed)
	require.Len(t, l.diffs, 1)
	assert.Equal(t, october, l.diffs[0].Period)
	assert.Contains(t, problemTexts(l), "its VAT is corrected in 2026-10 itself, by a JPK korekta")
}

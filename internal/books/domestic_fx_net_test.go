package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func kasowy(in *Inputs) {
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
}

func pitAmountsOf(s Sale) []string {
	var out []string
	for _, p := range s.PITPortions {
		out = append(out, p.Date.String()+" "+p.Amount.StringFixed(2))
	}
	return out
}

func problemsOfKindText(l *Ledger, kind string) string {
	var out []string
	for _, p := range l.Problems {
		if p.Kind == kind {
			out = append(out, ProblemText(p))
		}
	}
	return strings.Join(out, "\n")
}

// with its VAT payable in PLN a payment in EUR is net first: the 1600.00 EUR
// paid in November is all revenue, the VAT paid in PLN in December none
func TestForeignCurrencyNet_FlaggedNetFirst(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1600.00", 1), vatPay("2026-12-04", "1155.83", 1))
	in.Sales[1].Invoice.VATInPLN = true
	kasowy(&in)
	s := saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.Equal(t, []string{"2026-11-10 1600.00"}, pitAmountsOf(s))

	// two gross instalments and no PLN: net first, 937.50 then 662.50,
	// where a proportional split would give 800.00 twice
	in.Payments = []Payment{eurPay("2026-11-10", "937.50", 1), eurPay("2026-12-04", "937.50", 1)}
	s = saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.Equal(t, []string{"2026-11-10 937.50", "2026-12-04 662.50"}, pitAmountsOf(s))
	assert.Equal(t, eurFigures, portionSum(s).String(), "the VAT rows are each payment's share of the gross, flag or not")
}

// without it each payment's net is its share of what is payable in EUR: the
// VAT paid in PLN later re-splits the earlier payment
func TestForeignCurrencyNet_ProportionalResplit(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1600.00", 1))
	kasowy(&in)
	s := saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.Equal(t, []string{"2026-11-10 1365.33"}, pitAmountsOf(s), "1600 × 1600 / 1875 while no VAT is paid in PLN")

	in.Payments = append(in.Payments, vatPay("2026-12-04", "1155.83", 1))
	s = saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.Equal(t, []string{"2026-11-10 1600.00"}, pitAmountsOf(s), "the VAT in PLN paid: all of it was net")

	// EUR 1875.00, then the VAT in PLN as well: an overpayment, and never a
	// net above the net
	in.Payments = []Payment{eurPay("2026-11-10", "1875.00", 1), vatPay("2026-12-04", "1155.83", 1)}
	l := Replay(in, nil, nil)
	s = saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, []string{"2026-11-10 1600.00"}, pitAmountsOf(s))
	assert.Contains(t, problemsOfKindText(l, KindOverpayment), "more than the invoice total 1875.00 EUR")
}

// a re-split that reaches a closed month waits for a decision, which names
// the payment that caused it; either target settles it
func TestForeignCurrencyNet_ResplitInAClosedMonth(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1600.00", 1))
	kasowy(&in)
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-12-10"), ForMonth: NewMonth(2026, 11), Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))})
	var closed []PeriodExport
	for _, m := range []Month{september, october, NewMonth(2026, 11)} {
		closed = append(closed, closeMonth(t, Replay(in, nil, ClosedFrom(closed)), m, "c"+m.String()))
	}
	in.Payments = append(in.Payments, vatPay("2026-12-04", "1155.83", 1))
	l := Replay(in, nil, ClosedFrom(closed))
	text := problemsOfKindText(l, KindUnresolvedCorrection)
	assert.Contains(t, text, "the VAT paid in PLN on 2026-12-04 re-split the invoice's payments, so a payment in 2026-11 is more of its net than the books said then")
	assert.Contains(t, text, "aga books correct FV/2026/10/007 --period 2026-11 --target original|current")

	for _, target := range []string{CorrectOriginal, CorrectCurrent} {
		t.Run(target, func(t *testing.T) {
			decided := in
			decided.Corrections = []Correction{{Schema: SchemaCorrection, Invoice: "FV/2026/10/007", Period: NewMonth(2026, 11), Target: target, DecidedOn: mustDate("2026-12-05"), Reason: "the VAT came in PLN"}}
			assert.Empty(t, problemsOfKindText(Replay(decided, nil, ClosedFrom(closed)), KindUnresolvedCorrection))
		})
	}
}

// on accrual PIT the exchange difference is of each payment's net; a
// re-split in an open month makes the stored one stale, as fx-fetch cures
func TestForeignCurrencyNet_ExchangeDifferences(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1000.00", 1), eurPay("2026-11-20", "875.00", 2))
	in.Sales[1].Invoice.VATInPLN = true
	s := saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	require.Len(t, s.FXDifferences, 2)
	assert.Equal(t, "1000.00 600.00", s.FXDifferences[0].Amount.StringFixed(2)+" "+s.FXDifferences[1].Amount.StringFixed(2), "net first: 275.00 of the second is VAT paid in EUR")

	in = cashEUR(t, eurPay("2026-11-10", "1600.00", 1))
	l := Replay(in, nil, nil)
	stored, ok := l.ComputedFXDifference(in.FX, "FV/2026/10/007", in.Payments[0])
	require.True(t, ok)
	assert.Equal(t, "1365.33", saleOf(t, l, "FV/2026/10/007").FXDifferences[0].Amount.StringFixed(2))
	in.Payments[0].FXDifference = &stored
	in.Payments = append(in.Payments, vatPay("2026-12-04", "1155.83", 1))
	l = Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindFXStale), "exchange difference of the payment of 2026-11-10 is stored as")
	assert.Equal(t, "1600.00", saleOf(t, l, "FV/2026/10/007").FXDifferences[0].Amount.StringFixed(2))
}

// a split-payment invoice paid in full in EUR: what is beyond the net is VAT
// paid in EUR, a note that never blocks, and the VAT is taxed as paid
func TestForeignCurrencyNet_MPPPaidInEUR(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1875.00", 1))
	in.Sales[1].Invoice.SplitPayment = true
	l := Replay(in, nil, nil)
	notes := problemsOfKindText(l, KindVATInCurrencyNote)
	assert.Contains(t, notes, "its payments in EUR are 275.00 beyond its net, though its VAT is payable in PLN: the books count them as its VAT paid in EUR; the VAT in PLN still unpaid is 0.00 PLN")
	assert.True(t, IsNote(KindVATInCurrencyNote))
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, eurFigures, portionSum(s).String())
	assert.Contains(t, strings.Join(l.cashMarkerNotes(NewMonth(2026, 11)), "\n"), "beyond its net")
}

// what books pay --no-fx-difference asks: whether a new payment would have
// a net of its own
func TestForeignCurrencyNet_NewPaymentNet(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1600.00", 1))
	in.Sales[1].Invoice.VATInPLN = true
	l := Replay(in, nil, nil)
	net, ok := l.NewPaymentNet("FV/2026/10/007", mustDate("2026-11-20"), dec("275.00"))
	require.True(t, ok)
	assert.True(t, net.IsZero(), "beyond the net: VAT paid in EUR")

	in.Sales[1].Invoice.VATInPLN = false
	l = Replay(in, nil, nil)
	net, _ = l.NewPaymentNet("FV/2026/10/007", mustDate("2026-11-20"), dec("275.00"))
	assert.Equal(t, "234.67", NewMoney(net).StringFixed(2), "the proportional split: 1600.00 in all, 1365.33 of it the first payment's")

	_, ok = l.NewPaymentNet("FV/2026/09/001", mustDate("2026-11-20"), dec("100"))
	assert.False(t, ok, "an np sale keeps its own check")
}

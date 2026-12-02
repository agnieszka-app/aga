package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rv(rate, net, vat string) RateVAT {
	return RateVAT{Rate: rate, Net: NewMoney(dec(net)), VAT: NewMoney(dec(vat))}
}

// theFigures are FV/2026/10/007's: 1000 at 23%, 500 at 8%, 100 at 5%
func theFigures() []RateVAT {
	return []RateVAT{rv("23", "1000.00", "230.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")}
}

// domesticKOR is a correction of FV/2026/10/007 issued on issued
func domesticKOR(number, issued, cause string, items []CorrectionItem, after []RateVAT) SaleCorrection {
	return SaleCorrection{Schema: SchemaSaleCorrection, Number: number, IssueDate: mustDate(issued), BookedOn: mustDate(issued),
		KSeFNumber: "5555555555-20261120-0A1B2C3D4E5F-09",
		Corrects:   CorrectedSale{Number: "FV/2026/10/007", IssueDate: mustDate("2026-11-02"), KSeFNumber: "5555555555-20261102-0A1B2C3D4E5F-02", Period: october},
		Cause:      cause, Reason: "x", Currency: "PLN", Items: items, VATBefore: theFigures(), VATAfter: after,
		Source: Source{File: "KOR.xml", SHA256: testSHA}}
}

// item 1 at 23% was meant to be 8%: the base stays, the VAT falls
func wrongRate(issued string) SaleCorrection {
	return domesticKOR("KOR/1", issued, CauseMistake,
		[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("1000.00")), VATRateBefore: "23", VATRateAfter: "8"}},
		[]RateVAT{rv("8", "1500.00", "120.00"), rv("5", "100.00", "5.00")})
}

func correctionOf(t *testing.T, l *Ledger, number string) BookedCorrection {
	t.Helper()
	_, b, ok := l.correctionByNumber(number)
	require.True(t, ok, "correction %s booked", number)
	return b
}

// a mistake that lowers the VAT goes into the correction's month for VAT,
// whatever its cause, and into the original's month for PIT
func TestDomesticCorrection_WrongRate(t *testing.T) {
	in := accrualDomestic(t)
	in.SaleCorrections = []SaleCorrection{wrongRate("2026-11-20")}
	l := Replay(in, nil, nil)
	assert.NotContains(t, problemTexts(l), "KOR/1")
	b := correctionOf(t, l, "KOR/1")
	require.NotNil(t, b.VAT)
	assert.Equal(t, "2026-11", b.VAT.Period.String(), "a decrease: the correction's month")
	require.NotNil(t, b.PIT)
	assert.Equal(t, "2026-10", b.PIT.Period.String(), "PIT by today's rule: a mistake in the original's month")

	nov, _ := l.VAT(NewMonth(2026, 11))
	require.Len(t, nov.Rows, 1)
	r := nov.Rows[0]
	assert.Equal(t, "KOR/1 FV/2026/10/007 correction", r.Invoice+" "+r.Corrects+" "+r.Cause)
	assert.Equal(t, "K_17 1000.00, K_18 80.00, K_19 -1000.00, K_20 -230.00", r.domestic().String())
	assert.Equal(t, "-150", nov.P38.StringFixed(0))
	assert.Equal(t, "1725.00", saleOf(t, l, "FV/2026/10/007").CorrectedGross().StringFixed(2), "what the buyer owes after it")
}

// a later discount lowers both in the correction's month
func TestDomesticCorrection_LaterDiscount(t *testing.T) {
	in := accrualDomestic(t)
	in.SaleCorrections = []SaleCorrection{domesticKOR("KOR/1", "2026-12-03", CauseLater,
		[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("900.00")), VATRateBefore: "23", VATRateAfter: "23"}},
		[]RateVAT{rv("23", "900.00", "207.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")})}
	l := Replay(in, nil, nil)
	b := correctionOf(t, l, "KOR/1")
	assert.Equal(t, "2026-12 2026-12", b.VAT.Period.String()+" "+b.PIT.Period.String())
	assert.Equal(t, []RateVAT{rv("23", "-100.00", "-23.00")}, b.VAT.Rates)
}

// a mistake raising the price goes where it arose: the original's month,
// which, closed, a correction invoice explains by itself
func TestDomesticCorrection_MistakeRaises(t *testing.T) {
	in := accrualDomestic(t)
	l := Replay(in, nil, nil)
	sept := closeMonth(t, l, september, "c1")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sept})), october, "c2")
	in.SaleCorrections = []SaleCorrection{domesticKOR("KOR/1", "2026-11-20", CauseMistake,
		[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("1100.00")), VATRateBefore: "23", VATRateAfter: "23"}},
		[]RateVAT{rv("23", "1100.00", "253.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")})}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sept, oct}))
	b := correctionOf(t, l, "KOR/1")
	assert.Equal(t, october, b.VAT.Period, "an increase by mistake: the original's month")
	require.Len(t, l.diffs, 1)
	d := l.diffs[0]
	assert.True(t, d.explainedOnly(), "the correction invoice explains October's change")
	assert.Equal(t, "K_19 100.00, K_20 23.00", d.ExplainedDomestic.String())
	k := l.korekty()
	require.Len(t, k, 1)
	assert.Equal(t, []string{DeclPPE, DeclJPK}, k[0].Declarations, "October's PIT and JPK, never VAT-UE")
}

// paid in part before completion, completed, then corrected: all of its VAT
// is booked, so the class rule applies
func TestDomesticCorrection_AfterAnEarlyPayment(t *testing.T) {
	in := earlyDomestic(t, plnPay("FV/2026/10/007", "2026-10-28", "1000.00", 1))
	in.Sales[1].Invoice.ServicePeriod.To = mustDate("2026-11-30")
	c := wrongRate("2026-12-03")
	c.Corrects.IssueDate, c.Corrects.Period = mustDate("2026-10-25"), NewMonth(2026, 11)
	in.SaleCorrections = []SaleCorrection{c}
	l := Replay(in, nil, nil)
	assert.NotContains(t, problemTexts(l), "KOR/1")
	assert.Equal(t, "2026-12", correctionOf(t, l, "KOR/1").VAT.Period.String())
}

// corrected before its service ends and before any payment: no row of its
// own, and the portions share the corrected figures
func TestDomesticCorrection_BeforeAnythingIsBooked(t *testing.T) {
	in := earlyDomestic(t)
	c := wrongRate("2026-10-27")
	c.Corrects.IssueDate, c.Corrects.Period = mustDate("2026-10-25"), NewMonth(2026, 11)
	in.SaleCorrections = []SaleCorrection{c}
	l := Replay(in, nil, nil)
	assert.NotContains(t, problemTexts(l), "KOR/1")
	assert.Nil(t, correctionOf(t, l, "KOR/1").VAT, "no row of its own")
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, []string{"2026-11-30 completion 1600.00 8:1500.00/120.00 5:100.00/5.00"}, portions(s), "completion takes the corrected figures")
	assert.Equal(t, "1725.00", s.CorrectedGross().StringFixed(2))
}

// under the cash method a correction before any payment changes what later
// payments are shared against
func TestDomesticCorrection_CashBeforePayment(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-25", "1725.00", 1))
	in.SaleCorrections = []SaleCorrection{wrongRate("2026-11-20")}
	l := Replay(in, nil, nil)
	assert.NotContains(t, problemTexts(l), "KOR/1")
	assert.Equal(t, []string{"2026-11-25 payment 1600.00 8:1500.00/120.00 5:100.00/5.00"}, portions(saleOf(t, l, "FV/2026/10/007")), "paid in full against the corrected gross")
}

func TestDomesticCorrection_Refused(t *testing.T) {
	t.Run("opposite signs", func(t *testing.T) {
		in := accrualDomestic(t)
		in.SaleCorrections = []SaleCorrection{domesticKOR("KOR/1", "2026-11-20", CauseMistake,
			[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("1100.00")), VATRateBefore: "23", VATRateAfter: "5"}},
			[]RateVAT{rv("8", "500.00", "40.00"), rv("5", "1200.00", "60.00")})}
		l := Replay(in, nil, nil)
		assert.Contains(t, problemTexts(l), "raises the base and lowers the VAT, or the reverse")
		assert.Nil(t, correctionOf(t, l, "KOR/1").VAT)
	})
	t.Run("figures other than the books'", func(t *testing.T) {
		in := accrualDomestic(t)
		c := wrongRate("2026-11-20")
		c.VATBefore[0] = rv("23", "1000.00", "229.00")
		c.Items[0].VATRateBefore = "8"
		in.SaleCorrections = []SaleCorrection{c}
		text := problemTexts(Replay(in, nil, nil))
		assert.Contains(t, text, "vat_before is K_15 100.00, K_16 5.00, K_17 500.00, K_18 40.00, K_19 1000.00, K_20 229.00; the books have")
		assert.Contains(t, text, "item 1 was at 8% before the correction; the books have 23%")
	})
	t.Run("after figures that do not match the items", func(t *testing.T) {
		in := accrualDomestic(t)
		c := wrongRate("2026-11-20")
		c.VATAfter[0] = rv("8", "1400.00", "112.00")
		in.SaleCorrections = []SaleCorrection{c}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "vat_after at 8%: net 1400.00 does not match the items after the correction (1500.00)")
	})
	t.Run("cash method after a payment", func(t *testing.T) {
		in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "100.00", 1))
		in.SaleCorrections = []SaleCorrection{wrongRate("2026-11-20")}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "after part of its VAT was taxed (a payment, or day 180): aga does not book that yet (Not in phase 1)")
	})
	t.Run("accrual paid before completion, not yet completed", func(t *testing.T) {
		in := earlyDomestic(t, plnPay("FV/2026/10/007", "2026-10-28", "100.00", 1))
		c := wrongRate("2026-11-05")
		c.Corrects.IssueDate, c.Corrects.Period = mustDate("2026-10-25"), NewMonth(2026, 11)
		in.SaleCorrections = []SaleCorrection{c}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "after part of its VAT was taxed")
	})
	t.Run("amounts without the figures", func(t *testing.T) {
		in := accrualDomestic(t)
		c := wrongRate("2026-11-20")
		c.VATBefore, c.VATAfter = nil, nil
		c.Items[0].VATRateBefore, c.Items[0].VATRateAfter = "", ""
		c.Items[0].NetAfter = NewMoney(dec("900.00"))
		in.SaleCorrections = []SaleCorrection{c}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "corrects the amounts of domestic sale FV/2026/10/007 without vat_before and vat_after")
	})
}

// on its own a domestic correction needs both sides, valid rates, PLN
func TestDomesticCorrection_Validate(t *testing.T) {
	c := wrongRate("2026-11-20")
	assert.Empty(t, c.Validate())
	c.Currency, c.VATAfter = "EUR", nil
	text := joinProblems(c.Validate())
	assert.Contains(t, text, "a correction of an invoice in EUR gives the rate of the invoice it corrects (exchange_rate, art. 31b ust. 1)")
	assert.Contains(t, text, "a domestic correction gives both vat_before and vat_after")
	c = wrongRate("2026-11-20")
	c.Items[0].VATRateAfter = "7"
	assert.Contains(t, joinProblems(c.Validate()), "items[0]: a domestic correction gives vat_rate_before and vat_rate_after, each 23, 8 or 5")
}

// what invoice correct asks before it makes a correction of a domestic sale
func TestCorrectionBooking(t *testing.T) {
	l := Replay(accrualDomestic(t), nil, nil)
	assert.Equal(t, BookedAll, l.CorrectionBooking("FV/2026/10/007", mustDate("2026-11-20")), "after completion on accrual")
	assert.Equal(t, "", l.CorrectionBooking("FV/2026/09/001", mustDate("2026-11-20")), "an np sale")
	cash := Replay(cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "100.00", 1)), nil, nil)
	assert.Equal(t, BookedNone, cash.CorrectionBooking("FV/2026/10/007", mustDate("2026-11-05")), "cash, before any payment")
	assert.Equal(t, BookedPart, cash.CorrectionBooking("FV/2026/10/007", mustDate("2026-11-20")), "cash, after a payment")
}

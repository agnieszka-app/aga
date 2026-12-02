package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eurKOR turns domestic correction c into one of FV/2026/10/007 in EUR at
// rate: the invoice's printed VAT in PLN before (from in), aga's after
func eurKOR(in Inputs, c SaleCorrection, rate string) SaleCorrection {
	r := NewRate(dec(rate))
	c.Currency, c.ExchangeRate = "EUR", &r
	printed := map[string]*Money{}
	for _, v := range in.Sales[1].Invoice.VAT {
		printed[v.Rate] = v.VATPLN
	}
	c.VATBefore = append([]RateVAT(nil), c.VATBefore...)
	for i := range c.VATBefore {
		c.VATBefore[i].VATPLN = printed[c.VATBefore[i].Rate]
	}
	c.VATAfter = append([]RateVAT(nil), c.VATAfter...)
	for i := range c.VATAfter {
		v := NewMoney(RoundGrosze(c.VATAfter[i].VAT.Mul(r.Decimal)))
		c.VATAfter[i].VATPLN = &v
	}
	return c
}

func accrualEUR(t *testing.T) Inputs {
	t.Helper()
	in := accrualDomestic(t)
	inEUR(&in, nbpOctober30)
	return in
}

// a later discount in EUR: the PLN VAT is the after's at the invoice's rate
// less the before's as printed, the base the same; a decrease, in the
// correction's month
func TestForeignCurrencyCorrection_LaterDiscount(t *testing.T) {
	in := accrualEUR(t)
	in.SaleCorrections = []SaleCorrection{eurKOR(in, domesticKOR("KOR/1", "2026-12-03", CauseLater,
		[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("900.00")), VATRateBefore: "23", VATRateAfter: "23"}},
		[]RateVAT{rv("23", "900.00", "207.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")}), nbpOctober30)}
	require.Empty(t, in.SaleCorrections[0].Validate())
	l := Replay(in, nil, nil)
	assert.NotContains(t, problemTexts(l), "KOR/1")
	b := correctionOf(t, l, "KOR/1")
	require.NotNil(t, b.VAT)
	assert.Equal(t, "2026-12", b.VAT.Period.String())
	assert.Equal(t, "K_19 -420.30, K_20 -96.67", domesticOf(b.VAT.Rates).String(), "3782.70 − 4203.00 and 870.02 − 966.69")
	assert.Equal(t, "PLN", b.VAT.Rate.Table)
	assert.Equal(t, "1752.00", saleOf(t, l, "FV/2026/10/007").CorrectedGross().StringFixed(2), "what the buyer owes stays in EUR")
}

// a mistake raising the price: in the original's month
func TestForeignCurrencyCorrection_MistakeRaises(t *testing.T) {
	in := accrualEUR(t)
	in.SaleCorrections = []SaleCorrection{eurKOR(in, domesticKOR("KOR/1", "2026-11-20", CauseMistake,
		[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("1100.00")), VATRateBefore: "23", VATRateAfter: "23"}},
		[]RateVAT{rv("23", "1100.00", "253.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")}), nbpOctober30)}
	b := correctionOf(t, Replay(in, nil, nil), "KOR/1")
	require.NotNil(t, b.VAT)
	assert.Equal(t, "2026-10", b.VAT.Period.String())
	assert.Equal(t, "K_19 420.30, K_20 96.67", domesticOf(b.VAT.Rates).String())
}

// a correction to zero takes the VAT in PLN as printed, whichever formula
// its issuer used, so nothing is left; a payment of VAT in PLN after it is
// an overpayment, and nothing divides by zero
func TestForeignCurrencyCorrection_ToZero(t *testing.T) {
	in := accrualEUR(t)
	pln23 := NewMoney(dec("966.70")) // the base taxed: within a grosz of the rate
	in.Sales[1].Invoice.VAT[0].VATPLN = &pln23
	items := []CorrectionItem{
		{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("0")), VATRateBefore: "23", VATRateAfter: "23"},
		{Item: 2, NetBefore: NewMoney(dec("500.00")), NetAfter: NewMoney(dec("0")), VATRateBefore: "8", VATRateAfter: "8"},
		{Item: 3, NetBefore: NewMoney(dec("100.00")), NetAfter: NewMoney(dec("0")), VATRateBefore: "5", VATRateAfter: "5"},
	}
	in.SaleCorrections = []SaleCorrection{eurKOR(in, domesticKOR("KOR/1", "2026-11-20", CauseMistake, items,
		[]RateVAT{rv("23", "0.00", "0.00"), rv("8", "0.00", "0.00"), rv("5", "0.00", "0.00")}), nbpOctober30)}
	l := Replay(in, nil, nil)
	b := correctionOf(t, l, "KOR/1")
	require.NotNil(t, b.VAT)
	s := saleOf(t, l, "FV/2026/10/007")
	assert.True(t, portionSum(s).add(domesticOf(b.VAT.Rates)).IsZero(), "the correction takes back every grosz: %s", domesticOf(b.VAT.Rates))

	n, v, w := s.figuresOn(mustDate("2026-11-19"))
	assert.Equal(t, "1600.00 275.00 1155.84", NewMoney(n).StringFixed(2)+" "+NewMoney(v).StringFixed(2)+" "+NewMoney(w).StringFixed(2), "the day before it")
	n, v, w = s.figuresOn(mustDate("2026-11-20"))
	assert.True(t, n.IsZero() && v.IsZero() && w.IsZero(), "from its day")

	in.Payments = []Payment{vatPay("2026-11-25", "10.00", 1)}
	l = Replay(in, nil, nil)
	assert.Contains(t, problemTexts(l), "more than the invoice total")
	s = saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, "0.00", s.vatPLNCap().StringFixed(2))
	assert.Equal(t, []string{"0.00"}, moneyTexts(s.vatEquivalents()))
}

// before any of its VAT is booked a correction changes the figures and
// makes no row
func TestForeignCurrencyCorrection_BeforeBooking(t *testing.T) {
	in := earlyDomestic(t)
	inEUR(&in, nbpOctober30)
	c := eurKOR(in, domesticKOR("KOR/1", "2026-11-20", CauseLater,
		[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("900.00")), VATRateBefore: "23", VATRateAfter: "23"}},
		[]RateVAT{rv("23", "900.00", "207.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")}), nbpOctober30)
	c.Corrects.IssueDate, c.Corrects.Period = mustDate("2026-10-25"), NewMonth(2026, 11)
	in.SaleCorrections = []SaleCorrection{c}
	l := Replay(in, nil, nil)
	b := correctionOf(t, l, "KOR/1")
	assert.Nil(t, b.VAT, "no row of its own")
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, "K_15 420.30, K_16 21.02, K_17 2101.50, K_18 168.12, K_19 3782.70, K_20 870.02", portionSum(s).String(), "completion books the corrected figures")
}

func TestForeignCurrencyCorrection_Refusals(t *testing.T) {
	discount := func(in Inputs, rate string) SaleCorrection {
		return eurKOR(in, domesticKOR("KOR/1", "2026-12-03", CauseLater,
			[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("900.00")), VATRateBefore: "23", VATRateAfter: "23"}},
			[]RateVAT{rv("23", "900.00", "207.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")}), rate)
	}
	t.Run("another rate", func(t *testing.T) {
		in := accrualEUR(t)
		c := discount(in, "4.2100")
		require.Empty(t, c.Validate())
		in.SaleCorrections = []SaleCorrection{c}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "converts at 4.2100, and the invoice it corrects at 4.2030: a correction takes the corrected invoice's rate (art. 31b ust. 1)")
	})
	t.Run("the rate alone", func(t *testing.T) {
		in := accrualEUR(t)
		c := eurKOR(in, domesticKOR("KOR/1", "2026-12-03", CauseMistake, nil, theFigures()), "4.2100")
		assert.Contains(t, problemList(c.Validate()), "the correction changes the VAT in PLN alone, as at another rate: aga does not correct the rate of an invoice (Not in phase 1)")
	})
	t.Run("no rate on the invoice", func(t *testing.T) {
		in := accrualEUR(t)
		in.Sales[1].Invoice.ExchangeRate = nil
		in.SaleCorrections = []SaleCorrection{discount(in, nbpOctober30)}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "corrects FV/2026/10/007, which prints no exchange rate: aga does not correct such an invoice (Not in phase 1)")
	})
	t.Run("no rate on the correction", func(t *testing.T) {
		c := discount(accrualEUR(t), nbpOctober30)
		c.ExchangeRate = nil
		assert.Contains(t, problemList(c.Validate()), "a correction of an invoice in EUR gives the rate of the invoice it corrects")
	})
	t.Run("a VAT in PLN that does not follow from the rate", func(t *testing.T) {
		c := discount(accrualEUR(t), nbpOctober30)
		c.VATAfter[0].VATPLN = pln("880.00")
		assert.Contains(t, problemList(c.Validate()), "vat_after at 23%: vat_pln 880.00 does not follow from the rate 4.2030")
	})
	t.Run("cash method, after a payment of VAT in PLN", func(t *testing.T) {
		in := cashEUR(t, vatPay("2026-11-10", "100.00", 1))
		in.SaleCorrections = []SaleCorrection{discount(in, nbpOctober30)}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "after part of its VAT was taxed (a payment, or day 180)")
	})
}

// a decrease after the net was paid is not VAT paid in the currency: the
// payment was net on its day, and the VAT in PLN still unpaid is the whole
// new one
func TestForeignCurrencyCorrection_DecreaseAfterTheNetWasPaid(t *testing.T) {
	in := accrualEUR(t)
	in.Sales[1].Invoice.VATInPLN = true
	in.Payments = []Payment{eurPay("2026-11-10", "1600.00", 1)}
	in.SaleCorrections = []SaleCorrection{eurKOR(in, domesticKOR("KOR/1", "2026-12-03", CauseLater,
		[]CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("1000.00")), NetAfter: NewMoney(dec("900.00")), VATRateBefore: "23", VATRateAfter: "23"}},
		[]RateVAT{rv("23", "900.00", "207.00"), rv("8", "500.00", "40.00"), rv("5", "100.00", "5.00")}), nbpOctober30)}
	l := Replay(in, nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	assert.True(t, s.vatPaidInCurrency().IsZero())
	assert.Equal(t, "1059.16", s.vatPLNCap().StringFixed(2), "870.02 + 168.12 + 21.02, the VAT in PLN after the correction")
	assert.NotContains(t, problemTexts(l), "more than the invoice total", "the gross is not passed: the buyer paid 100.00 EUR of net too much, against VAT still to pay")
}

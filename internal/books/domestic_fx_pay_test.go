package books

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func eurPay(date, amount string, seq int) Payment {
	return Payment{Schema: SchemaPayment, Invoice: "FV/2026/10/007", Date: mustDate(date), Amount: NewMoney(dec(amount)), Currency: "EUR", Seq: seq}
}

func vatPay(date, amount string, seq int) Payment {
	return Payment{Schema: SchemaPayment, Invoice: "FV/2026/10/007", Date: mustDate(date), Amount: NewMoney(dec(amount)), Currency: "PLN", Seq: seq, Part: PaymentPartVAT}
}

// cashEUR is the cash-method FV/2026/10/007 in EUR at 4.2030: net 1600.00,
// VAT 275.00, gross 1875.00 EUR, its VAT in PLN 1155.83
func cashEUR(t *testing.T, payments ...Payment) Inputs {
	t.Helper()
	in := cashDomestic(t, BuyerActive, payments...)
	inEUR(&in, nbpOctober30)
	return in
}

// the sum of the rows of a sale's portions
func portionSum(s Sale) DomesticVAT {
	var sum DomesticVAT
	for _, p := range s.VAT {
		sum = sum.add(domesticOf(p.Rates))
	}
	return sum
}

const eurFigures = "K_15 420.30, K_16 21.02, K_17 2101.50, K_18 168.12, K_19 4203.00, K_20 966.69"

// under the cash method each payment taxes its share of the gross, a PLN VAT
// payment the share its VAT in PLN pays (275.00 of 1875.00 EUR here); the
// rows add up to the figures in either order
func TestForeignCurrencyCash_VATPaidInPLN(t *testing.T) {
	for name, payments := range map[string][]Payment{
		"the net in EUR, then the VAT in PLN": {eurPay("2026-11-10", "1600.00", 1), vatPay("2026-12-04", "1155.83", 1)},
		"the VAT in PLN, then the net in EUR": {vatPay("2026-11-10", "1155.83", 1), eurPay("2026-12-04", "1600.00", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			l := Replay(cashEUR(t, payments...), nil, nil)
			s := saleOf(t, l, "FV/2026/10/007")
			require.Len(t, s.VAT, 2)
			assert.Equal(t, eurFigures, portionSum(s).String())
			assert.Equal(t, "1600.00", s.Paid.StringFixed(2))
			assert.Equal(t, "1155.83", s.PaidVATPLN.StringFixed(2))
			assert.Len(t, s.Payments, 1, "the PLN VAT payment is not among the payments in EUR")
			require.Len(t, s.VATPayments, 1)
			assert.Equal(t, []string{"275.00"}, moneyTexts(s.vatEquivalents()))
			for _, p := range s.VAT {
				if p.TaxPoint == s.VATPayments[0].Date {
					// 275/1875 of the PLN figures, the rest of the first
					// payment's share or the share itself, within a grosz
					assert.InDelta(t, 6724.80*275/1875, p.Amount.InexactFloat64(), 0.05)
				}
			}
			assert.Equal(t, "0.00 EUR, 0.00 PLN", owedText(s.Owed()), "paid in full")
			assert.NotContains(t, problemTexts(l), "overpa")
		})
	}
}

// the gross in EUR in one payment is all of it; nothing is left in PLN
func TestForeignCurrencyCash_GrossInEUR(t *testing.T) {
	l := Replay(cashEUR(t, eurPay("2026-11-10", "1875.00", 1)), nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.VAT, 1)
	assert.Equal(t, eurFigures, portionSum(s).String())
	assert.Equal(t, "0.00", s.vatPLNCap().StringFixed(2))
}

// on accrual a payment in a month before the completion month, after the
// invoice was issued, taxes its share then, the rest at completion
func TestForeignCurrencyAccrual_PaymentBeforeCompletion(t *testing.T) {
	in := earlyDomestic(t, eurPay("2026-10-28", "1000.00", 1))
	inEUR(&in, nbpOctober30)
	l := Replay(in, nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.VAT, 2)
	assert.Equal(t, "2026-10-28 payment", s.VAT[0].TaxPoint.String()+" "+s.VAT[0].Cause)
	assert.Equal(t, "2026-11-30 completion", s.VAT[1].TaxPoint.String()+" "+s.VAT[1].Cause)
	assert.InDelta(t, 6724.80*1000/1875, s.VAT[0].Amount.InexactFloat64(), 0.05)
	assert.Equal(t, eurFigures, portionSum(s).String())
}

// the PLN payments of the VAT pay their shares cumulatively: three of 326.67
// of 980.01 PLN pay 230.00 EUR, not 230.01
func TestForeignCurrency_VATEquivalentsCumulative(t *testing.T) {
	s := Sale{Invoice: validEURDomestic(t)}
	s.Invoice.VAT = s.Invoice.VAT[:1]
	s.Invoice.VAT[0].VATPLN = pln("980.01")
	for i, d := range []string{"2026-11-10", "2026-11-11", "2026-11-12"} {
		s.VATPayments = append(s.VATPayments, VATPayment{Date: mustDate(d), Seq: i + 1, AmountPLN: NewMoney(dec("326.67"))})
	}
	s.PaidVATPLN = NewMoney(dec("980.01"))
	eq := s.vatEquivalents()
	assert.Equal(t, []string{"76.67", "76.66", "76.67"}, moneyTexts(eq))
	assert.Equal(t, "0.00", s.vatPLNCap().StringFixed(2))
}

// what the buyer still owes: with the VAT payable in PLN the net in EUR and
// the VAT in PLN; without it the gross in EUR, the VAT in PLN its other way
func TestForeignCurrency_Owed(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1000.00", 1))
	s := saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.Equal(t, "875.00 EUR, 1155.83 PLN", owedText(s.Owed()), "without the term: the gross unpaid, and its VAT may still come in PLN")

	in.Sales[1].Invoice.VATInPLN = true
	s = saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.Equal(t, "600.00 EUR, 1155.83 PLN", owedText(s.Owed()), "with it: the net unpaid in EUR and the VAT in PLN")

	in.Payments = append(in.Payments, eurPay("2026-11-20", "700.00", 2))
	s = saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.Equal(t, "0.00 EUR, 735.53 PLN", owedText(s.Owed()), "EUR 100.00 above the net is VAT paid in EUR: 1155.83 less 1155.83 × 100/275 (420.30)")
}

func owedText(o Owed) string {
	return o.Currency.StringFixed(2) + " EUR, " + o.VATPLN.StringFixed(2) + " PLN"
}

func moneyTexts(ds []decimal.Decimal) []string {
	var out []string
	for _, d := range ds {
		out = append(out, NewMoney(d).StringFixed(2))
	}
	return out
}

// a payment before the issue date that is a tax point of its own is refused:
// under the cash method any; on accrual one in a month before the services
// end (an advance); on accrual one after the services end is booked
func TestForeignCurrency_PaymentsBeforeTheInvoice(t *testing.T) {
	cash := cashEUR(t, eurPay("2026-11-01", "1875.00", 1)) // issued 2026-11-02
	l := Replay(cash, nil, nil)
	assert.Contains(t, problemTexts(l), "the payment of 2026-11-01 is before the invoice was issued on 2026-11-02: under the cash method it is a VAT tax point of its own")
	assert.Empty(t, saleOf(t, l, "FV/2026/10/007").Payments)
	assert.Error(t, l.PaymentBeforeInvoice(cash.Sales[1].Invoice, mustDate("2026-11-01")))

	cash.Payments = []Payment{vatPay("2026-11-01", "100.00", 1)}
	assert.Contains(t, problemTexts(Replay(cash, nil, nil)), "under the cash method it is a VAT tax point of its own", "a PLN VAT payment the same")

	early := earlyDomestic(t, eurPay("2026-10-20", "500.00", 1)) // issued 2026-10-25, services to 2026-11-30
	inEUR(&early, nbpOctober30)
	assert.Contains(t, problemTexts(Replay(early, nil, nil)), "an advance, which needed an advance invoice")

	after := accrualDomestic(t)
	inEUR(&after, nbpOctober30)
	after.Payments = []Payment{eurPay("2026-11-01", "1875.00", 1)} // after the services end, before the issue
	l = Replay(after, nil, nil)
	assert.NotContains(t, problemTexts(l), "before the invoice was issued")
	assert.Len(t, saleOf(t, l, "FV/2026/10/007").Payments, 1)

	pln := cashDomestic(t, BuyerActive)
	assert.NoError(t, Replay(pln, nil, nil).PaymentBeforeInvoice(pln.Sales[1].Invoice, mustDate("2026-11-01")), "a PLN sale keeps Advance alone")
}

func TestForeignCurrency_PaymentRefusals(t *testing.T) {
	t.Run("PLN without part vat", func(t *testing.T) {
		in := cashEUR(t, plnPay("FV/2026/10/007", "2026-11-10", "1155.83", 1))
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "payment of 2026-11-10 is in PLN, the invoice in EUR")
	})
	t.Run("part vat on a PLN sale", func(t *testing.T) {
		in := cashDomestic(t, BuyerActive, vatPay("2026-11-10", "275.00", 1))
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "payment of 2026-11-10 is VAT in PLN (part vat), which only a Polish invoice in another currency than PLN takes")
	})
	t.Run("part vat on an np sale", func(t *testing.T) {
		in := testInputs(t)
		p := vatPay("2026-10-10", "100.00", 1)
		p.Invoice = in.Sales[0].Invoice.Number
		in.Payments = []Payment{p}
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "which only a Polish invoice in another currency than PLN takes")
	})
	t.Run("the gross in EUR and the VAT in PLN as well", func(t *testing.T) {
		in := cashEUR(t, eurPay("2026-11-10", "1875.00", 1), vatPay("2026-11-12", "100.00", 1))
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "paid 1875.00 EUR and 100.00 PLN of its VAT, more than the invoice total 1875.00 EUR")
	})
	t.Run("more VAT in PLN than it is", func(t *testing.T) {
		in := cashEUR(t, vatPay("2026-11-12", "1155.84", 1))
		assert.Contains(t, problemTexts(Replay(in, nil, nil)), "more than the invoice total")
	})
	t.Run("payment/v1's part", func(t *testing.T) {
		p := vatPay("2026-11-12", "10.00", 1)
		assert.Empty(t, p.Validate())
		p.Currency = "EUR"
		assert.Contains(t, problemList(p.Validate()), "part vat is a sale's VAT paid in PLN: currency PLN, no purchase, no fx_difference")
		p.Currency, p.Part = "PLN", "net"
		assert.Contains(t, problemList(p.Validate()), `part "net" is not supported, expected "vat" or none`)
	})
}

// a PLN VAT payment alone in a month opens that month's activity, and
// changes what a correction finds booked
func TestForeignCurrency_VATPaymentCounts(t *testing.T) {
	l := Replay(cashEUR(t, vatPay("2026-12-04", "100.00", 1)), nil, nil)
	assert.Contains(t, l.Open, NewMonth(2026, 12))
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, BookedPart, l.correctionState(s, SaleCorrection{IssueDate: mustDate("2026-12-10")}))
	assert.True(t, strings.Contains(strings.Join(portions(s), "\n"), "2026-12-04 payment"))
}

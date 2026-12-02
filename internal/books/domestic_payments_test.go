package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// plnPay is a payment in PLN, as a Polish buyer pays a domestic invoice
func plnPay(number, date, amount string, seq int) Payment {
	return Payment{Schema: SchemaPayment, Invoice: number, Date: mustDate(date), Amount: NewMoney(dec(amount)), Currency: "PLN", Seq: seq}
}

// domesticSaleInputs are testInputs with the domestic FV/2026/10/007 (net
// 1600.00, gross 1875.00, October 2026) beside the np sale, and payments
func domesticSaleInputs(t *testing.T, payments ...Payment) Inputs {
	t.Helper()
	in := testInputs(t)
	inv := validDomestic(t)
	in.Sales = append(in.Sales, StoredSale{Invoice: inv, Meta: ImportMeta{Schema: SchemaImportMeta, Invoice: inv.Number, ImportedOn: mustDate("2026-11-03"), SourceFile: "FV.xml"}})
	in.Payments = payments
	return in
}

func saleOf(t *testing.T, l *Ledger, number string) Sale {
	t.Helper()
	for _, s := range l.Sales {
		if s.Invoice.Number == number {
			return s
		}
	}
	t.Fatalf("no sale %s", number)
	return Sale{}
}

// under kasowy PIT a domestic payment is revenue for its share of the net:
// the gross is what the buyer pays, the net what is revenue
func TestCashPortions_DomesticNetShare(t *testing.T) {
	in := domesticSaleInputs(t, plnPay("FV/2026/10/007", "2026-11-10", "1000.00", 1), plnPay("FV/2026/10/007", "2026-12-04", "875.00", 2))
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
	l := Replay(in, nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.PITPortions, 2)
	assert.Equal(t, "853.33", s.PITPortions[0].Amount.StringFixed(2), "1000 of the 1875 gross: 1600 × 1000 / 1875")
	assert.Equal(t, "746.67", s.PITPortions[1].Amount.StringFixed(2), "the last payment takes the exact rest of the net")
	assert.Equal(t, "853.33", s.PITPortions[0].PLN.StringFixed(2), "PLN at rate 1")
	var lines []string
	for _, e := range l.Register[2026] {
		if strings.Contains(e.Document, "FV/2026/10/007") {
			lines = append(lines, e.RevenueDate.String()+" "+e.Amount.StringFixed(2))
		}
	}
	assert.Equal(t, []string{"2026-11-10 853.33", "2026-12-04 746.67"}, lines)
	assert.Empty(t, s.FXDifferences, "a PLN invoice has no exchange difference")
}

// a payment beyond the gross is no revenue, and the shares of one paid in
// three parts still add up to the net
func TestCashPortions_DomesticSharesAddUp(t *testing.T) {
	in := domesticSaleInputs(t,
		plnPay("FV/2026/10/007", "2026-11-10", "333.33", 1),
		plnPay("FV/2026/10/007", "2026-11-11", "333.33", 2),
		plnPay("FV/2026/10/007", "2026-11-12", "1300.00", 3))
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
	l := Replay(in, nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.PITPortions, 3)
	total := dec("0")
	for _, p := range s.PITPortions {
		total = total.Add(p.Amount.Decimal)
	}
	assert.Equal(t, "284.44 284.44 1031.12", s.PITPortions[0].Amount.StringFixed(2)+" "+s.PITPortions[1].Amount.StringFixed(2)+" "+s.PITPortions[2].Amount.StringFixed(2))
	assert.Equal(t, "1600.00", NewMoney(total).StringFixed(2))
	assert.Contains(t, problemTexts(l), "paid 1966.66, invoice total 1875.00", "beyond the gross is an overpayment")
}

// payments count against the gross: paid in full at 1875.00, not
// overpaid by the VAT
func TestDomesticPayments_AgainstTheGross(t *testing.T) {
	l := Replay(domesticSaleInputs(t, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1)), nil, nil)
	assert.NotContains(t, problemTexts(l), "invoice total")
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, "1875.00", s.CorrectedGross().StringFixed(2))
	assert.Equal(t, "1600.00", s.CorrectedTotal().StringFixed(2), "the corrected total stays the net, for PIT")
	step, ok := l.paymentsStep(mustDate("2026-11-20"))
	assert.False(t, ok && strings.Contains(strings.Join(step.Why, "\n"), "FV/2026/10/007"), "paid in full")
}

// what aga next asks to record is the gross still owed
func TestDomesticPayments_NextAsksForTheGross(t *testing.T) {
	l := Replay(domesticSaleInputs(t), nil, nil)
	step, ok := l.paymentsStep(mustDate("2026-11-20"))
	require.True(t, ok)
	assert.Contains(t, strings.Join(step.Why, "\n"), "invoice FV/2026/10/007: 1875.00 PLN not paid yet")
	assert.Contains(t, strings.Join(step.Commands, "\n"), "aga books pay FV/2026/10/007 --date YYYY-MM-DD --amount 1875.00")

	l = Replay(domesticSaleInputs(t, plnPay("FV/2026/10/007", "2026-11-10", "1000.00", 1)), nil, nil)
	step, _ = l.paymentsStep(mustDate("2026-11-20"))
	assert.Contains(t, strings.Join(step.Why, "\n"), "invoice FV/2026/10/007: 875.00 PLN not paid yet")
}

func problemTexts(l *Ledger) string {
	var out []string
	for _, p := range l.Problems {
		out = append(out, p.Message)
	}
	return strings.Join(out, "\n")
}

// near its two-year deadline, a domestic kasowy PIT invoice's note says that
// the net of what is unpaid becomes revenue, not the gross
func TestDomesticPayments_DeadlineNoteNamesTheNet(t *testing.T) {
	in := domesticSaleInputs(t)
	in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
	l := Replay(in, nil, nil)
	step, ok := l.paymentsStep(mustDate("2028-09-15"))
	require.True(t, ok)
	assert.Contains(t, strings.Join(step.Why, "\n"), "kasowy PIT: the net of the 1875.00 PLN still unpaid on 2028-11-02, two years after the invoice, becomes revenue then")
}

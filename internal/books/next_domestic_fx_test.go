package books

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func paymentsStepOf(t *testing.T, l *Ledger) Step {
	t.Helper()
	s, _ := l.paymentsStep(mustDate("2026-11-25"))
	return s
}

// aga next names what a Polish sale in EUR is still owed: with its VAT
// payable in PLN the net in EUR and the VAT in PLN, each with its command;
// without it the gross in EUR, the VAT in PLN its other way
func TestNext_ForeignCurrencyPayments(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1000.00", 1))
	in.Sales[1].Invoice.VATInPLN = true
	s := paymentsStepOf(t, Replay(in, nil, nil))
	assert.Contains(t, strings.Join(s.Why, "\n"), "invoice FV/2026/10/007: 600.00 EUR and 1155.83 PLN (VAT) not paid yet")
	assert.Contains(t, s.Commands, "aga books pay FV/2026/10/007 --date YYYY-MM-DD --amount 600.00")
	assert.Contains(t, s.Commands, "aga books pay FV/2026/10/007 --date YYYY-MM-DD --vat-pln 1155.83")

	in.Sales[1].Invoice.VATInPLN = false
	s = paymentsStepOf(t, Replay(in, nil, nil))
	assert.Contains(t, strings.Join(s.Why, "\n"), "invoice FV/2026/10/007: 875.00 EUR not paid yet; its VAT may come in PLN instead, up to 1155.83 PLN (books pay --vat-pln)")
	assert.Contains(t, s.Commands, "aga books pay FV/2026/10/007 --date YYYY-MM-DD --amount 875.00")
	for _, c := range s.Commands {
		assert.NotContains(t, c, "--vat-pln", "the invoice is payable in EUR")
	}
}

// paid in full, in EUR and in PLN: nothing to pay, and the buyer's status is
// not asked for (its VAT was due as paid)
func TestNext_ForeignCurrencyPaidInFull(t *testing.T) {
	in := cashDomestic(t, "", eurPay("2026-11-10", "1600.00", 1), vatPay("2026-11-12", "1155.83", 1))
	inEUR(&in, nbpOctober30)
	in.Sales[1].Invoice.VATInPLN = true
	l := Replay(in, nil, nil)
	s := saleOf(t, l, "FV/2026/10/007")
	assert.True(t, s.PaidInFull())
	assert.NotContains(t, strings.Join(paymentsStepOf(t, l).Why, "\n"), "FV/2026/10/007")
	status, _ := l.buyerStatusStep(mustDate("2026-11-25"))
	assert.NotContains(t, strings.Join(status.Why, "\n"), "FV/2026/10/007")

	in.Payments = in.Payments[:1] // the VAT in PLN not paid yet
	s = saleOf(t, Replay(in, nil, nil), "FV/2026/10/007")
	assert.False(t, s.PaidInFull())
}

// period show names how a row of a sale in EUR got its PLN
func TestPeriodShow_ForeignCurrencyRow(t *testing.T) {
	l := Replay(accrualEUR(t), nil, nil)
	var b bytes.Buffer
	WriteSummary(&b, l.Export(october))
	assert.Contains(t, b.String(), "K_19 4203.00, K_20 966.69  (EUR at 4.2030: the VAT in PLN as printed)")

	in := accrualEUR(t)
	in.Sales[1].Invoice.ExchangeRate = nil
	l = Replay(in, nil, nil)
	b.Reset()
	WriteSummary(&b, l.Export(october))
	assert.Contains(t, b.String(), "(EUR: the VAT in PLN as printed, no rate printed)")
	assert.Contains(t, b.String(), "\nNOTES\n", "the note of the rate under NOTES")

	b.Reset()
	WriteSummary(&b, Replay(accrualDomestic(t), nil, nil).Export(october))
	assert.NotContains(t, b.String(), "as printed)", "a PLN sale's row as before")
}

// the balance the invoice list reads
func TestForeignCurrency_Balance(t *testing.T) {
	in := cashEUR(t, eurPay("2026-11-10", "1000.00", 1))
	in.Sales[1].Invoice.VATInPLN = true
	b := saleOf(t, Replay(in, nil, nil), "FV/2026/10/007").Balance()
	assert.Equal(t, "1600.00 1000.00 1155.83 false", b.Total.StringFixed(2)+" "+b.Paid.StringFixed(2)+" "+b.OwedVATPLN.StringFixed(2)+" "+boolText(b.Overpaid))

	in.Sales[1].Invoice.VATInPLN = false
	in.Payments = append(in.Payments, vatPay("2026-11-12", "1155.83", 1))
	b = saleOf(t, Replay(in, nil, nil), "FV/2026/10/007").Balance()
	assert.Equal(t, "1875.00 1275.00 0.00 false", b.Total.StringFixed(2)+" "+b.Paid.StringFixed(2)+" "+b.OwedVATPLN.StringFixed(2)+" "+boolText(b.Overpaid))
	require.Len(t, saleOf(t, Replay(in, nil, nil), "FV/2026/10/007").PaymentsShown(), 2)
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

package cmd

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// books pay --vat-pln records the VAT in PLN of a Polish invoice in another
// currency: a payment in PLN marked part vat, up to the VAT in PLN unpaid
func TestBooksPay_VATPLN(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, usdDomesticJSON()), "--yes")
	require.NoError(t, err)

	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-05", "--vat-pln", "500"))
	p := readPayment(t, r, "2026-11-05", "FV/2026/10/007", 1)
	assert.Equal(t, "PLN", p.Currency)
	assert.Equal(t, books.PaymentPartVAT, p.Part)
	assert.Equal(t, "500.00", p.Amount.StringFixed(2))
	assert.Nil(t, p.FXDifference)

	assert.ErrorContains(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-06", "--vat-pln", "420.01"),
		"the VAT in PLN still unpaid on invoice FV/2026/10/007 is 420.00 PLN; --vat-pln 420.01 is more")
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-06", "--vat-pln", "420"))
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-06", "--amount", "1000"), "the net in USD beside it")
	assert.Equal(t, "USD", readPayment(t, r, "2026-11-06", "FV/2026/10/007", 2).Currency)
	assert.ErrorContains(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-07", "--vat-pln", "0.01"),
		"the VAT in PLN still unpaid on invoice FV/2026/10/007 is 0.00 PLN")
}

func TestBooksPay_VATPLNRefused(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, usdDomesticJSON()), "--yes")
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/10/009", "2026-10-31", "2026-10-31", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)

	tests := []struct {
		name   string
		number string
		args   []string
		want   string
	}{
		{"on a PLN sale", "FV/2026/10/009", []string{"--vat-pln", "100"}, "--vat-pln is for a Polish invoice in another currency than PLN; FV/2026/10/009 is not one"},
		{"in another currency", "FV/2026/10/007", []string{"--vat-pln", "100", "--currency", "USD"}, "--vat-pln is a payment in PLN, not in USD"},
		{"with no exchange difference", "FV/2026/10/007", []string{"--vat-pln", "100", "--no-fx-difference", "--reason", "x"}, "--no-fx-difference does not go with it"},
		{"with an amount", "FV/2026/10/007", []string{"--vat-pln", "100", "--amount", "100"}, "give one of --amount and --vat-pln"},
		{"with neither", "FV/2026/10/007", nil, "give one of --amount and --vat-pln"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--date", "2026-11-05"}, tt.args...)
			assert.ErrorContains(t, runPay(t, r, tt.number, args...), tt.want)
		})
	}
}

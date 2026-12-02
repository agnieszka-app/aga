package cmd

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeTableA is NBP's table A of 2026-11-20, or err
func fakeTableA(err error) tableA {
	return func(context.Context) (map[string]bool, error) {
		if err != nil {
			return nil, err
		}
		codes := map[string]bool{}
		for _, c := range []string{"THB", "USD", "AUD", "HKD", "CAD", "NZD", "SGD", "EUR", "HUF", "CHF", "GBP", "UAH", "JPY", "CZK", "DKK", "ISK",
			"NOK", "SEK", "RON", "TRY", "ILS", "CLP", "PHP", "MXN", "ZAR", "BRL", "MYR", "IDR", "INR", "KRW", "CNY", "XDR"} {
			codes[c] = true
		}
		return codes, nil
	}
}

func TestCheckCurrency(t *testing.T) {
	ctx := context.Background()
	for _, code := range []string{"USD", "GBP", "CHF", "JPY", "EUR"} {
		warning, err := checkCurrency(ctx, code, fakeTableA(nil))
		require.NoError(t, err, code)
		assert.Empty(t, warning, code)
	}

	// NBP not answering: a warning, never a refusal
	warning, err := checkCurrency(ctx, "USD", fakeTableA(errors.New("connection refused")))
	require.NoError(t, err)
	assert.Equal(t, "aga could not ask NBP whether it publishes USD in table A (connection refused); the books need its rates, so check it at nbp.pl", warning)
}

func TestCheckCurrency_Refused(t *testing.T) {
	ctx := context.Background()
	tests := []struct{ code, want string }{
		{"XDR", "currency XDR is the IMF's special drawing right, which no invoice is paid in"},
		{"ABC", `currency "ABC" is not a code FA(3) knows`},
		{"usd", `currency "usd" is not a code FA(3) knows`},
		{"BGN", "currency BGN is not in NBP's table A: the books convert at its table A rates, which NBP does not publish for BGN"},
		{"XAU", "currency XAU is not in NBP's table A"},
	}
	for _, tt := range tests {
		_, err := checkCurrency(ctx, tt.code, fakeTableA(nil))
		assert.ErrorContains(t, err, tt.want, tt.code)
	}
	// FA(3)'s refusals need no network
	_, err := checkCurrency(ctx, "XDR", fakeTableA(errors.New("down")))
	assert.ErrorContains(t, err, "special drawing right")
}

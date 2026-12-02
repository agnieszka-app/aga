package fa3

import (
	"regexp"
	"testing"

	fa3schema "github.com/agnieszka-app/aga/schemas/fa3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Currencies is TKodWaluty as schemat.xsd lists it, no code more or less
func TestCurrencies_MatchTheSchema(t *testing.T) {
	x, err := fa3schema.FS.ReadFile(fa3schema.RootFile)
	require.NoError(t, err)
	block := regexp.MustCompile(`(?s)<xsd:simpleType name="TKodWaluty">.*?</xsd:simpleType>`).Find(x)
	require.NotNil(t, block)
	want := map[string]bool{}
	for _, m := range regexp.MustCompile(`enumeration value="([A-Z]+)"`).FindAllSubmatch(block, -1) {
		want[string(m[1])] = true
	}
	assert.Equal(t, want, Currencies)
}

// every code of NBP's table A on 2026-11-20 is one FA(3) knows
func TestCurrencies_HaveNBPTableA(t *testing.T) {
	for _, code := range []string{"THB", "USD", "AUD", "HKD", "CAD", "NZD", "SGD", "EUR", "HUF", "CHF", "GBP", "UAH", "JPY", "CZK", "DKK", "ISK",
		"NOK", "SEK", "RON", "TRY", "ILS", "CLP", "PHP", "MXN", "ZAR", "BRL", "MYR", "IDR", "INR", "KRW", "CNY", "XDR"} {
		assert.True(t, Currencies[code], code)
	}
}

func TestCurrencyProblem(t *testing.T) {
	for _, code := range []string{"EUR", "USD", "GBP", "CHF", "JPY", "PLN", "BGN"} {
		_, bad := CurrencyProblem(code)
		assert.False(t, bad, code)
	}
	for code, want := range map[string]string{
		"XDR": "currency XDR is the IMF's special drawing right",
		"usd": `currency "usd" is not a code FA(3) knows`,
		"ABC": `currency "ABC" is not a code FA(3) knows`,
		"":    `currency "" is not a code FA(3) knows`,
	} {
		msg, bad := CurrencyProblem(code)
		assert.True(t, bad, code)
		assert.Contains(t, msg.English(), want)
	}
}

// Countries is TKodKraju as KodyKrajow_v10-0E.xsd lists it: Greece as GR,
// Northern Ireland as XI, no EL
func TestCountries_MatchTheSchema(t *testing.T) {
	x, err := fa3schema.FS.ReadFile("KodyKrajow_v10-0E.xsd")
	require.NoError(t, err)
	block := regexp.MustCompile(`(?s)<xsd:simpleType name="TKodKraju">.*?</xsd:simpleType>`).Find(x)
	require.NotNil(t, block)
	want := map[string]bool{}
	for _, m := range regexp.MustCompile(`enumeration value="([A-Z]+)"`).FindAllSubmatch(block, -1) {
		want[string(m[1])] = true
	}
	assert.Equal(t, want, Countries)
	assert.True(t, Countries["XI"] && Countries["GR"] && Countries["US"] && Countries["CH"])
	assert.False(t, Countries["EL"])
}

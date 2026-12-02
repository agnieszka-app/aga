package fa3

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func money(s string) books.Money { return books.NewMoney(decimal.RequireFromString(s)) }

func TestViewDomesticFX(t *testing.T) {
	xml := []byte(golden(t, "domestic-eur-vat-in-pln"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewAllowDraft)
	require.NoError(t, err)
	require.NotNil(t, v.ExchangeRate)
	assert.Equal(t, "4.2567", v.ExchangeRate.Text())
	require.NotNil(t, v.VATPLN)
	assert.Equal(t, "979.04", v.VATPLN.StringFixed(2))
	assert.True(t, v.VATPayableInPLN)
	require.NotNil(t, v.Payment.VATAccount)
	assert.Equal(t, vatAccount.BankAccount, v.Payment.VATAccount.BankAccount)
	require.Len(t, v.RateSummary, 1)
	assert.Equal(t, "979.04", v.RateSummary[0].VATPLN.StringFixed(2))
	assert.Equal(t, "1230.00", v.AmountDue.StringFixed(2), "the gross in EUR, as P_15 prints it")

	plain, err := View([]byte(golden(t, "domestic-eur")), "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.False(t, plain.VATPayableInPLN)
	assert.Nil(t, plain.Payment.VATAccount)
	assert.Equal(t, "1149.31", plain.VATPLN.StringFixed(2), "979.04 + 170.27")

	pln, err := View([]byte(golden(t, "domestic-three-rates")), "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Nil(t, pln.ExchangeRate)
	assert.Nil(t, pln.VATPLN)
}

// with the VAT payable in PLN what is paid and left is the net's, and the
// VAT in PLN still unpaid stands beside it; paid in full, both are zero
func TestViewWithBooks_VATPayableInPLN(t *testing.T) {
	v, err := View([]byte(golden(t, "domestic-eur-vat-in-pln")), "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	owed := money("979.04")
	part := v.WithBooks("Jan Kowalski", money("400.00"), &owed)
	assert.Equal(t, "600.00 979.04", part.Outstanding.StringFixed(2)+" "+part.OutstandingVATPLN.StringFixed(2))
	none := money("0")
	full := v.WithBooks("Jan Kowalski", money("1000.00"), &none)
	assert.Equal(t, "0.00 0.00", full.Outstanding.StringFixed(2)+" "+full.OutstandingVATPLN.StringFixed(2))
}

func TestRenderHTMLDomesticFXGoldens(t *testing.T) {
	owed := money("579.04")
	for name, tt := range map[string]struct {
		golden string
		paid   books.Money
		owed   *books.Money
	}{
		"print-domestic-eur":            {"domestic-eur", money("0"), nil},
		"print-domestic-eur-vat-in-pln": {"domestic-eur-vat-in-pln", money("1000.00"), &owed},
	} {
		t.Run(name, func(t *testing.T) {
			xml := []byte(golden(t, tt.golden))
			v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewAllowDraft)
			require.NoError(t, err)
			got, err := RenderHTML(v.WithBooks("Jan Kowalski", tt.paid, tt.owed))
			require.NoError(t, err)
			path := filepath.Join("testdata", name+".html")
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))
			html := string(got)
			assert.Contains(t, html, "Kurs waluty")
			assert.Contains(t, html, "4.2567 PLN/EUR")
			assert.Contains(t, html, "979,04 PLN")
		})
	}
	html, err := os.ReadFile(filepath.Join("testdata", "print-domestic-eur-vat-in-pln.html"))
	require.NoError(t, err)
	assert.Contains(t, string(html), "Rachunek na VAT w PLN")
	assert.Contains(t, string(html), "Do zapłaty w PLN (VAT)")
	assert.Contains(t, string(html), "Pozostało do zapłaty w PLN (VAT)")
}

// a correction's copy shows the rate and the VAT in PLN of its difference
func TestViewDomesticFXCorrection(t *testing.T) {
	v, err := View([]byte(golden(t, "correction-domestic-eur")), "kor.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	require.NotNil(t, v.ExchangeRate)
	require.NotNil(t, v.VATPLN)
	assert.Equal(t, "-97.90", v.VATPLN.StringFixed(2))
	_, err = RenderHTML(v.WithBooks("Jan Kowalski", money("0"), nil))
	require.NoError(t, err)
}

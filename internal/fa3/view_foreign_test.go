package fa3

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestViewNPI(t *testing.T) {
	xml := []byte(golden(t, "np-i-usd"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, ViewParty{Name: "Example Inc.", TaxID: "12-3456789", Country: "US",
		Address: []string{"1 Market Street", "San Francisco, CA 94105"}}, v.Buyer)
	assert.Equal(t, "USD", v.Currency)
	assert.Equal(t, []string{noteReverseCharge, noteNotTaxedNPI}, v.Notes, "art. 28b, not art. 100 ust. 1 pkt 4")
	assert.Equal(t, "np", v.Items[0].VATRate)
	require.NotNil(t, v.AmountDueWords)
	assert.Equal(t, "osiem tysięcy USD 0/100", v.AmountDueWords.PL)

	xml = []byte(golden(t, "np-i-no-tax-id"))
	v, err = View(xml, "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Empty(t, v.Buyer.TaxID+v.Buyer.VATID+v.Buyer.NIP, "a buyer without a number")

	xml = []byte(golden(t, "np-ii-gbp"))
	v, err = View(xml, "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, []string{noteReverseCharge, noteNotTaxed}, v.Notes)
	assert.Equal(t, "osiem tysięcy GBP 0/100", v.AmountDueWords.PL)

	xml = []byte(golden(t, "correction-np-i"))
	v, err = View(xml, "kor.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, []string{noteReverseCharge, noteNotTaxedNPI}, v.Notes)
	assert.Equal(t, "12-3456789", v.Buyer.TaxID)
}

// an amount in JPY: whole yen in words, "0/100" as every currency's
func TestViewAmountInJPY(t *testing.T) {
	words, err := InWords(books.NewMoney(decimal.RequireFromString("1250000")), "JPY")
	require.NoError(t, err)
	assert.Equal(t, "milion dwieście pięćdziesiąt tysięcy JPY 0/100", words.PL)
	assert.Equal(t, "One million two hundred and fifty thousand JPY 0/100", words.EN)

	_, err = InWords(books.NewMoney(decimal.RequireFromString("1000000000000")), "IDR")
	assert.ErrorContains(t, err, "amount 1000000000000.00 cannot be written in words")
}

// the print of np I invoices: the buyer's tax ID, or no number line without
// one, and np I's note
func TestRenderHTMLGoldenNPI(t *testing.T) {
	for _, name := range []string{"np-i-usd", "np-i-no-tax-id"} {
		t.Run(name, func(t *testing.T) {
			xml := []byte(golden(t, name))
			v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewAllowDraft)
			require.NoError(t, err)
			got, err := RenderHTML(v)
			require.NoError(t, err)
			path := filepath.Join("testdata", "print-"+name+".html")
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))
		})
	}
	usd := string(must(RenderHTML(mustView(t, "np-i-usd"))))
	assert.Contains(t, usd, `<span class="label">Numer podatkowy<span class="en">/Tax ID</span>:</span> 12-3456789`)
	assert.NotContains(t, usd, "/VAT Code</span>:</span> \n")
	assert.Contains(t, usd, "art. 28b")
	none := string(must(RenderHTML(mustView(t, "np-i-no-tax-id"))))
	assert.NotContains(t, none, "Tax ID")
	assert.Equal(t, 1, strings.Count(none, "/VAT Code"), "the seller's NIP only")
}

func mustView(t *testing.T, name string) InvoiceView {
	t.Helper()
	xml := []byte(golden(t, name))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewAllowDraft)
	require.NoError(t, err)
	return v
}

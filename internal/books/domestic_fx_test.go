package books

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// validEURDomesticJSON is an invoice in EUR to a Polish business at 23% and
// 8%, its VAT in PLN as aga writes it: the VAT in EUR × 4.2567, rounded
const validEURDomesticJSON = `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/10/008",
  "issue_date": "2026-11-02",
  "service_period": {"from": "2026-10-01", "to": "2026-10-31"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "ACME Sp. z o.o.", "country": "PL", "nip": "5260250274"},
  "items": [
    {"name": "Software development", "quantity": "1", "unit": "service", "net_price": "1000.00", "vat_rate": "23"},
    {"name": "Training", "quantity": "2", "unit": "h", "net_price": "250.00", "vat_rate": "8"}
  ],
  "net_total": "1500.00",
  "vat": [
    {"rate": "23", "net": "1000.00", "vat": "230.00", "vat_pln": "979.04"},
    {"rate": "8", "net": "500.00", "vat": "40.00", "vat_pln": "170.27"}
  ],
  "gross_total": "1770.00",
  "vat_treatment": "domestic",
  "exchange_rate": "4.2567",
  "source": {"file": "FV_2026_10_008.xml", "sha256": "` + testSHA + `"}
}`

func validEURDomestic(t *testing.T) SaleInvoice {
	t.Helper()
	inv, err := Decode[SaleInvoice]([]byte(validEURDomesticJSON))
	require.NoError(t, err)
	return inv
}

func pln(s string) *Money {
	m := NewMoney(dec(s))
	return &m
}

func TestForeignCurrencyDomestic_Valid(t *testing.T) {
	inv := validEURDomestic(t)
	assert.Empty(t, inv.Validate())
	assert.True(t, inv.ForeignCurrency())
	assert.False(t, inv.VATPayableInPLN())
	assert.Equal(t, "4.2567", inv.ExchangeRate.Text())

	out, err := MarshalDocument(inv)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"vat_pln": "979.04"`)
	assert.Contains(t, string(out), `"exchange_rate": "4.2567"`)
	again, err := Decode[SaleInvoice](out)
	require.NoError(t, err)
	assert.Equal(t, inv, again)
}

// a program may print the VAT in PLN by either formula: the VAT in the
// currency converted (aga's), or the converted net taxed; one line of 100.02
// EUR at 4.2567 gives 97.90 by the first and 97.92 by the second
func TestForeignCurrencyDomestic_BothFormulas(t *testing.T) {
	for name, vatPLN := range map[string]string{"the VAT converted": "97.90", "the base taxed": "97.92"} {
		t.Run(name, func(t *testing.T) {
			inv := validEURDomestic(t)
			inv.Items = inv.Items[:1]
			inv.Items[0].NetPrice = NewMoney(dec("100.02"))
			inv.NetTotal = NewMoney(dec("100.02"))
			inv.VAT = []RateVAT{{Rate: "23", Net: NewMoney(dec("100.02")), VAT: NewMoney(dec("23.00")), VATPLN: pln(vatPLN)}}
			gross := NewMoney(dec("123.02"))
			inv.GrossTotal = &gross
			assert.Empty(t, inv.Validate())
			assert.True(t, vatPLNFits(inv.VAT[0], inv.ExchangeRate.Decimal, 1))
		})
	}
}

// the PLN VAT is what the invoice must carry: a printed rate that does not
// give it, or no rate at all, is no reason to refuse the invoice
func TestForeignCurrencyDomestic_PLNVATWins(t *testing.T) {
	t.Run("a rate outside both bounds", func(t *testing.T) {
		inv := validEURDomestic(t)
		inv.VAT[0].VATPLN = pln("979.50")
		assert.Empty(t, inv.Validate())
		assert.False(t, vatPLNFits(inv.VAT[0], inv.ExchangeRate.Decimal, 1))
	})
	t.Run("no exchange rate", func(t *testing.T) {
		inv := validEURDomestic(t)
		inv.ExchangeRate = nil
		assert.Empty(t, inv.Validate())
	})
}

// the term is written once: split payment implies it, so vat_in_pln is
// written only without split_payment, and a redundant one is still read
func TestForeignCurrencyDomestic_VATPayableInPLN(t *testing.T) {
	inv := validEURDomestic(t)
	inv.SetVATPayableInPLN(true)
	assert.True(t, inv.VATInPLN)
	assert.True(t, inv.VATPayableInPLN())
	assert.Empty(t, inv.Validate())
	out, err := MarshalDocument(inv)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"vat_in_pln": true`)

	inv.VATInPLN = false
	inv.SplitPayment = true
	inv.SetVATPayableInPLN(true)
	assert.False(t, inv.VATInPLN, "split payment implies it")
	assert.True(t, inv.VATPayableInPLN())
	out, err = MarshalDocument(inv)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "vat_in_pln")

	inv.VATInPLN = true
	assert.Empty(t, inv.Validate(), "a redundant vat_in_pln beside split_payment is accepted, as a redundant np is")
}

func TestForeignCurrencyDomestic_Failures(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*SaleInvoice)
		want   string
	}{
		{"vat_pln missing", func(i *SaleInvoice) { i.VAT[1].VATPLN = nil }, "vat at 8%: vat_pln, the VAT in PLN as printed (P_14_xW), is required on an invoice in EUR"},
		{"vat_pln negative", func(i *SaleInvoice) { i.VAT[0].VATPLN = pln("-1.00") }, "vat at 23%: vat_pln -1.00 must not be negative"},
		{"zero VAT, no rate", func(i *SaleInvoice) {
			i.Items, i.NetTotal = i.Items[:1], NewMoney(dec("0.02"))
			i.Items[0].NetPrice = NewMoney(dec("0.02"))
			i.VAT = []RateVAT{{Rate: "23", Net: NewMoney(dec("0.02")), VAT: NewMoney(dec("0.00")), VATPLN: pln("0.00")}}
			g := NewMoney(dec("0.02"))
			i.GrossTotal, i.ExchangeRate = &g, nil
		}, "vat at 23%: the VAT is 0.00 on a net of 0.02, so its base in PLN cannot follow from the VAT in PLN; the invoice needs its exchange_rate"},
		{"zero VAT, a rate that does not give the PLN VAT", func(i *SaleInvoice) {
			i.Items, i.NetTotal = i.Items[:1], NewMoney(dec("0.02"))
			i.Items[0].NetPrice = NewMoney(dec("0.02"))
			i.VAT = []RateVAT{{Rate: "23", Net: NewMoney(dec("0.02")), VAT: NewMoney(dec("0.00")), VATPLN: pln("0.05")}}
			g := NewMoney(dec("0.02"))
			i.GrossTotal = &g
		}, "the invoice needs its exchange_rate"},
		{"a rate not positive", func(i *SaleInvoice) { r := NewRate(dec("0")); i.ExchangeRate = &r }, "exchange_rate 0.0000 must be positive"},
		{"XDR", func(i *SaleInvoice) { i.Currency = "XDR" }, "currency XDR: NBP's special drawing rights are not a currency an invoice is paid in"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inv := validEURDomestic(t)
			c.mutate(&inv)
			assert.Contains(t, problemList(inv.Validate()), c.want)
		})
	}
}

// what an invoice in another currency adds is refused on a PLN invoice and
// on an np one
func TestForeignCurrencyDomestic_FieldsElsewhere(t *testing.T) {
	t.Run("vat_pln on a PLN invoice", func(t *testing.T) {
		inv := validDomestic(t)
		inv.VAT[0].VATPLN = pln("230.00")
		assert.Contains(t, problemList(inv.Validate()), "vat at 23%: vat_pln is for an invoice in another currency than PLN")
	})
	t.Run("exchange_rate and vat_in_pln on a PLN invoice", func(t *testing.T) {
		inv := validDomestic(t)
		r := NewRate(dec("1"))
		inv.ExchangeRate, inv.VATInPLN = &r, true
		assert.Contains(t, problemList(inv.Validate()), "exchange_rate and vat_in_pln are only on a domestic invoice in another currency than PLN")
	})
	t.Run("on an np invoice", func(t *testing.T) {
		inv := validInvoice(t)
		r := NewRate(dec("4.2567"))
		inv.ExchangeRate, inv.VATInPLN = &r, true
		assert.Contains(t, problemList(inv.Validate()), "exchange_rate and vat_in_pln are only on a domestic invoice in another currency than PLN")
	})
}

// problemList joins the messages of probs, one per line
func problemList(probs []Problem) string {
	var out []string
	for _, p := range probs {
		out = append(out, ProblemText(p))
	}
	return strings.Join(out, "\n")
}

// the example of a Polish sale in EUR in schemas/examples is a valid input
func TestForeignCurrencyDomestic_SchemaExample(t *testing.T) {
	data, err := os.ReadFile("../../schemas/examples/sale-invoice-domestic-eur.json")
	require.NoError(t, err)
	inv, err := Decode[SaleInvoice](data)
	require.NoError(t, err)
	assert.Empty(t, inv.Validate())
	assert.True(t, inv.VATPayableInPLN())
}

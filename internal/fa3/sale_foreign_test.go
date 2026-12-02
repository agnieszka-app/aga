package fa3

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func saleFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".xml"))
	require.NoError(t, err)
	return string(data)
}

func TestReadSale_NPI(t *testing.T) {
	// np I in USD to a US buyer with its tax ID, P_18 2 as another program
	// writes it for a US buyer
	got, err := ReadSale([]byte(saleFixture(t, "sale-np-i-usd")), "fv.xml")
	require.NoError(t, err)
	inv := got.Invoice
	assert.Equal(t, books.Buyer{Name: "Example Inc.", Country: "US", TaxID: "12-3456789", Address: "1 Market Street, San Francisco, CA 94105"}, inv.Buyer)
	assert.Equal(t, "USD", inv.Currency)
	assert.Empty(t, inv.NP, "np I to a buyer outside the EU is its country's kind")
	assert.Equal(t, books.NPI, inv.NPKind())
	assert.Equal(t, "8000.00", inv.NetTotal.StringFixed(2))
	assert.False(t, got.Domestic)
	assert.Empty(t, inv.Validate())

	// without a tax ID: the country is its address's
	got, err = ReadSale([]byte(saleFixture(t, "sale-np-i-no-tax-id")), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "US", got.Invoice.Buyer.Country)
	assert.Empty(t, got.Invoice.Buyer.TaxID)
	assert.Equal(t, books.NPI, got.Invoice.NPKind())

	// np I to an EU VAT ID, as the invoice prints it: booked np I, out of VAT-UE
	got, err = ReadSale([]byte(saleFixture(t, "sale-np-i-eu-vat-id")), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "DE DE123456789 I", got.Invoice.Buyer.Country+" "+got.Invoice.Buyer.VATID+" "+got.Invoice.NP)
	assert.Equal(t, books.NPI, got.Invoice.NPKind())
	assert.Empty(t, got.Invoice.Validate())

	// what aga writes reads the same
	got, err = ReadSale([]byte(golden(t, "np-i-usd")), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "12-3456789", got.Invoice.Buyer.TaxID)
	assert.Empty(t, got.Invoice.NP)
	got, err = ReadSale([]byte(golden(t, "np-ii-gbp")), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "GBP II", got.Invoice.Currency+" "+got.Invoice.NPKind())
}

func TestReadSale_NPIRefusals(t *testing.T) {
	usd := saleFixture(t, "sale-np-i-usd")
	none := saleFixture(t, "sale-np-i-no-tax-id")
	xi := saleFixture(t, "sale-xi-vat-id")
	tests := []struct {
		name, xml, old, new, want string
		skipOnly                  bool
	}{
		{"np II to a buyer without a number", none, "<tns:P_13_8>8000</tns:P_13_8>", "<tns:P_13_9>8000</tns:P_13_9>", "Podmiot2/DaneIdentyfikacyjne/BrakID: the buyer has no EU VAT ID", false},
		{"np II to a tax ID", usd, "<tns:P_13_8>8000</tns:P_13_8>", "<tns:P_13_9>8000</tns:P_13_9>", "Podmiot2/DaneIdentyfikacyjne/NrID: the buyer has no EU VAT ID", false},
		{"both np I and np II", usd, "<tns:P_13_8>8000</tns:P_13_8>", "<tns:P_13_8>8000</tns:P_13_8><tns:P_13_9>8000</tns:P_13_9>", "Fa/P_13_8: it has amounts outside services of art. 100 ust. 1 pkt 4", false},
		{"XDR", usd, "<tns:KodWaluty>USD</tns:KodWaluty>", "<tns:KodWaluty>XDR</tns:KodWaluty>", "Fa/KodWaluty: currency XDR is the IMF's special drawing right", false},
		{"an np II line on np I", usd, "<tns:P_12>np I</tns:P_12>", "<tns:P_12>np II</tns:P_12>", `line 1 has VAT rate "np II"; its invoice is np I, so aga books it at "np I"`, false},
		{"XI with np I", xi, "", "", "the buyer's VAT prefix is XI; aga books services to the EU without Poland and Greece (XI covers goods only)", false},
		{"XI with np II", xi, "<tns:P_13_8>8000</tns:P_13_8>", "<tns:P_13_9>8000</tns:P_13_9>", "the buyer's VAT prefix is XI", false},
		{"EL with np I", xi, "<tns:KodUE>XI</tns:KodUE>", "<tns:KodUE>EL</tns:KodUE>", "the buyer's VAT prefix is EL", false},
		{"np I to a NIP", usd, "<tns:KodKraju>US</tns:KodKraju><tns:NrID>12-3456789</tns:NrID>", "<tns:NIP>5260250274</tns:NIP>", "np I to a buyer identified by a Polish NIP", true},
		{"a tax ID of another country than the address", usd, "<tns:KodKraju>US</tns:KodKraju><tns:NrID>", "<tns:KodKraju>CA</tns:KodKraju><tns:NrID>", "the buyer's tax ID is of CA and its address in US", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			xml := tt.xml
			if tt.old != "" {
				xml = strings.Replace(tt.xml, tt.old, tt.new, 1)
				require.NotEqual(t, tt.xml, xml, "the edit applies")
			}
			_, err := ReadSale([]byte(xml), "fv.xml")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			var refusal *SaleRefusal
			require.True(t, errors.As(err, &refusal))
			assert.Equal(t, tt.skipOnly, refusal.SkipOnly)
		})
	}
}

// a Polish buyer in USD needs its VAT in PLN (plan 3b): a PLN invoice
// relabelled USD has none
func TestReadSale_PolishBuyerInUSDWithoutItsVATInPLN(t *testing.T) {
	xml := string(must(Build(domesticDraft(domesticItem("1000.00", "23")), generatedAt, "inFakt")))
	_, err := ReadSale([]byte(strings.Replace(xml, "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>USD</KodWaluty>", 1)), "fv.xml")
	assert.ErrorContains(t, err, "Fa/P_14_1W is missing")
}

func TestPeekSale_Buyer(t *testing.T) {
	for name, want := range map[string]string{
		"sale-np-i-usd": "US 12-3456789", "sale-np-i-no-tax-id": "US ", "sale-np-i-eu-vat-id": "DE 123456789",
	} {
		peek, err := PeekSale([]byte(saleFixture(t, name)))
		require.NoError(t, err)
		assert.Equal(t, want, peek.BuyerCountry+" "+peek.BuyerNumber, name)
	}
	peek, err := PeekSale(must(Build(domesticDraft(domesticItem("1000.00", "23")), generatedAt, "inFakt")))
	require.NoError(t, err)
	assert.Equal(t, "PL 5260250274", peek.BuyerCountry+" "+peek.BuyerNumber)
}

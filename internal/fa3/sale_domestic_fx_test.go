package fa3

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eurElsewhere is the MF-shaped Polish sale (sale-domestic-mf-shape.xml) as
// another program writes it in EUR at 4.2567: KursWaluty on every line and
// the VAT in PLN, 368.00 × 4.2567; edits change it further
func eurElsewhere(t *testing.T, edits ...[2]string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "sale-domestic-mf-shape.xml"))
	require.NoError(t, err)
	xml := strings.Replace(string(data), "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>", 1)
	xml = strings.Replace(xml, "<P_14_1>368.00</P_14_1>", "<P_14_1>368.00</P_14_1>\n    <P_14_1W>1566.47</P_14_1W>", 1)
	xml = strings.ReplaceAll(xml, "<P_12>23</P_12>", "<P_12>23</P_12>\n      <KursWaluty>4.2567</KursWaluty>")
	for _, e := range edits {
		require.Contains(t, xml, e[0])
		xml = strings.Replace(xml, e[0], e[1], 1)
	}
	return []byte(xml)
}

func TestReadSale_DomesticInEUR(t *testing.T) {
	s, err := ReadSale(eurElsewhere(t), "fv.xml")
	require.NoError(t, err)
	inv := s.Invoice
	assert.Equal(t, "EUR", inv.Currency)
	require.NotNil(t, inv.ExchangeRate)
	assert.Equal(t, "4.2567", inv.ExchangeRate.Text())
	require.Len(t, inv.VAT, 1)
	assert.Equal(t, "1566.47", inv.VAT[0].VATPLN.StringFixed(2))
	assert.False(t, inv.VATPayableInPLN(), "an invoice issued elsewhere says nothing of it")
	assert.Empty(t, inv.ValidateFacts())

	// no KursWaluty at all: the base follows from the VAT in PLN
	noRate, err := ReadSale([]byte(strings.ReplaceAll(string(eurElsewhere(t)), "\n      <KursWaluty>4.2567</KursWaluty>", "")), "fv.xml")
	require.NoError(t, err)
	assert.Nil(t, noRate.Invoice.ExchangeRate)
	assert.Empty(t, noRate.Invoice.ValidateFacts())

	// lines without the rate take it from the one that has it
	some, err := ReadSale([]byte(strings.Replace(string(eurElsewhere(t)), "\n      <KursWaluty>4.2567</KursWaluty>", "", 2)), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "4.2567", some.Invoice.ExchangeRate.Text())

	// a VAT in PLN the rate does not give is read as printed
	full, err := ReadSale(eurElsewhere(t, [2]string{"<P_14_1W>1566.47</P_14_1W>", "<P_14_1W>1566.60</P_14_1W>"}), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "1566.60", full.Invoice.VAT[0].VATPLN.StringFixed(2))
	assert.Empty(t, full.Invoice.ValidateFacts())
}

// split payment on an invoice in EUR is judged at its rate: 4,920.00 EUR at
// 4.2567 is above 15,000 PLN, so the mark agrees; the term follows from it
func TestReadSale_DomesticInEURSplitPayment(t *testing.T) {
	s, err := ReadSale([]byte(golden(t, "domestic-eur-mpp")), "fv.xml")
	require.NoError(t, err)
	assert.False(t, s.SplitPaymentDisagrees)
	assert.True(t, s.Invoice.SplitPayment)
	assert.True(t, s.Invoice.VATPayableInPLN())
}

func TestReadSale_DomesticInEURRefusals(t *testing.T) {
	tests := []struct {
		name string
		xml  []byte
		want string
	}{
		{"no VAT in PLN", eurElsewhere(t, [2]string{"\n    <P_14_1W>1566.47</P_14_1W>", ""}), "Fa/P_14_1W is missing"},
		{"lines at two rates", eurElsewhere(t, [2]string{"<KursWaluty>4.2567</KursWaluty>", "<KursWaluty>4.2600</KursWaluty>"}),
			"Fa/FaWiersz[2]/KursWaluty is 4.2567, another line's 4.2600: an invoice whose lines convert at different rates, which aga does not book (Not in phase 1)"},
		{"XDR", eurElsewhere(t, [2]string{"<KodWaluty>EUR</KodWaluty>", "<KodWaluty>XDR</KodWaluty>"}), "Fa/KodWaluty"},
		{"a rate on a PLN invoice", []byte(strings.Replace(golden(t, "sale-domestic-mf-shape"), "<P_12>23</P_12>", "<P_12>23</P_12>\n      <KursWaluty>4.2567</KursWaluty>", 1)),
			"Fa/FaWiersz[1]/KursWaluty is on an invoice in PLN, whose VAT is in PLN already"},
		{"an advance's rate", eurElsewhere(t, [2]string{"<P_15>1968.00</P_15>", "<P_15>1968.00</P_15>\n    <KursWalutyZ>4.2567</KursWalutyZ>"}), "KursWalutyZ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadSale(tt.xml, "fv.xml")
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

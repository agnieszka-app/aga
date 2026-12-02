package fa3

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exemptElsewhere is an exempt invoice as another program writes it: its
// P_19A in its own words and its SystemInfo
func exemptElsewhere(t *testing.T) string {
	t.Helper()
	xml := buildExempt(t, exemptDraft())
	xml = replaceOnce(t, xml, "<P_19A>art. 113 ust. 1 ustawy o VAT</P_19A>", "<P_19A>Art. 113 ust. 1 ustawy z dnia 11 marca 2004 r. o podatku od towarów i usług</P_19A>")
	return replaceOnce(t, xml, "<SystemInfo>aga test</SystemInfo>", "<SystemInfo>inFakt</SystemInfo>")
}

func TestReadSale_Exempt(t *testing.T) {
	s, err := ReadSale([]byte(exemptElsewhere(t)), "fv.xml")
	require.NoError(t, err)
	inv := s.Invoice
	assert.Equal(t, books.VATExempt, inv.VATTreatment)
	assert.Equal(t, "5260250274", inv.Buyer.NIP)
	assert.Equal(t, "1600.00", inv.NetTotal.StringFixed(2))
	assert.Empty(t, inv.VAT)
	for _, item := range inv.Items {
		assert.Empty(t, item.VATRate)
	}
	assert.Empty(t, inv.Validate())

	ust9 := replaceOnce(t, exemptElsewhere(t), "Art. 113 ust. 1 ustawy", "art. 113 ust. 9 ustawy")
	_, err = ReadSale([]byte(ust9), "fv.xml")
	assert.NoError(t, err, "ust. 1 and ust. 9 are not compared")
}

func TestReadSale_ExemptRefusals(t *testing.T) {
	tests := []struct{ name, old, new, want string }{
		{"art. 43", "Art. 113 ust. 1 ustawy z dnia", "art. 43 ust. 1 pkt 37 ustawy z dnia",
			"Fa/Adnotacje/Zwolnienie/P_19A is \"art. 43 ust. 1 pkt 37 ustawy z dnia 11 marca 2004 r. o podatku od towarów i usług\": it is exempt on another basis than art. 113"},
		{"the directive", "<P_19A>Art. 113 ust. 1 ustawy z dnia 11 marca 2004 r. o podatku od towarów i usług</P_19A>", "<P_19B>art. 284 dyrektywy 2006/112/WE</P_19B>",
			"Fa/Adnotacje/Zwolnienie/P_19B: it is exempt on another basis than art. 113 (P_19B, P_19C), which aga does not book as a sale"},
		{"metoda kasowa", "<P_16>2</P_16>", "<P_16>1</P_16>", "Fa/Adnotacje/P_16 is 1: metoda kasowa on an invoice exempt from VAT"},
		{"a taxed line", "<P_12>zw</P_12>\n    </FaWiersz>\n    <FaWiersz>", "<P_12>23</P_12>\n    </FaWiersz>\n    <FaWiersz>",
			`line 1 has VAT rate "23"; its invoice is zw, so aga books it at "zw"`},
		{"an EU buyer", "<NIP>5260250274</NIP>", "<KodUE>LT</KodUE><NrVatUE>123456789012</NrVatUE>",
			"Podmiot2/DaneIdentyfikacyjne/KodUE: Polish VAT to a buyer identified by an EU VAT ID"},
		{"P_13_7 beside the rates", "<P_15>", "<P_13_1>1.00</P_13_1><P_14_1>0.23</P_14_1><P_15>", "Fa/P_13_7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadSale([]byte(replaceOnce(t, exemptElsewhere(t), tt.old, tt.new)), "fv.xml")
			ref := refusalOf(t, err)
			assert.Contains(t, strings.Join(ref.Problems, "\n"), tt.want)
		})
	}
}

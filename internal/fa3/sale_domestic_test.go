package fa3

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// domesticSale is aga's own domestic golden, read as a sale issued elsewhere
func domesticSale(t *testing.T) string {
	t.Helper()
	return golden(t, "domestic-three-rates")
}

// readDomesticRefusal reads xml and returns its refusal, which must be one
func readDomesticRefusal(t *testing.T, xml string) *SaleRefusal {
	t.Helper()
	_, err := ReadSale([]byte(xml), "fv.xml")
	return refusalOf(t, err)
}

// a domestic sale reads with its buyer by NIP, the VAT per rate as printed,
// the gross; without an address the buyer is seated in Poland
func TestReadSale_DomesticKindAndBuyer(t *testing.T) {
	got, err := ReadSale([]byte(domesticSale(t)), "fv.xml")
	require.NoError(t, err)
	assert.True(t, got.Domestic)
	inv := got.Invoice
	assert.Equal(t, books.VATDomestic, inv.VATTreatment)
	assert.Equal(t, "5260250274 PL", inv.Buyer.NIP+" "+inv.Buyer.Country)
	assert.Equal(t, "1600.00 1875.00", inv.NetTotal.StringFixed(2)+" "+inv.Gross().StringFixed(2))
	assert.Empty(t, inv.Validate())

	noAddress := replaceOnce(t, domesticSale(t), "    <Adres>\n      <KodKraju>PL</KodKraju>\n      <AdresL1>ul. Świętokrzyska 12</AdresL1>\n      <AdresL2>00-916 Warszawa</AdresL2>\n    </Adres>\n    <JST>", "    <JST>")
	got, err = ReadSale([]byte(noAddress), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "PL", got.Invoice.Buyer.Country, "no address: seated in Poland")
}

// invoices as other programs write them: MF's shape, line VAT, VAT summed
// from the lines
func TestReadSale_DomesticFixtures(t *testing.T) {
	tests := []struct {
		name, gross string
		vat         []string
		cash, split bool
		ignored     []string
	}{
		{"sale-domestic-mf-shape", "1968.00", []string{"23 1600.00 368.00"}, false, false, []string{"Fa/Platnosc/Zaplacono", "Fa/Platnosc/DataZaplaty"}},
		{"sale-domestic-line-vat", "1875.00", []string{"23 1000.00 230.00", "8 500.00 40.00", "5 100.00 5.00"}, false, false, nil},
		{"sale-domestic-per-line", "24.68", []string{"23 20.06 4.62"}, false, false, nil},
		{"domestic-split-payment", "15990.00", []string{"23 13000.00 2990.00"}, true, true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ReadSale([]byte(golden(t, tt.name)), tt.name+".xml")
			require.NoError(t, err)
			inv := got.Invoice
			var vat []string
			for _, r := range inv.VAT {
				vat = append(vat, r.Rate+" "+r.Net.StringFixed(2)+" "+r.VAT.StringFixed(2))
			}
			assert.Equal(t, tt.vat, vat, "the VAT per rate as printed")
			assert.Equal(t, tt.gross, inv.Gross().StringFixed(2))
			assert.Equal(t, tt.cash, inv.CashMethod)
			assert.Equal(t, tt.split, inv.SplitPayment)
			assert.False(t, got.SplitPaymentDisagrees)
			for _, el := range tt.ignored {
				assert.Contains(t, got.Ignored, el)
			}
			assert.Empty(t, inv.Validate(), "the books take it")
		})
	}
}

// split payment as printed, with the disagreement said
func TestReadSale_SplitPaymentDisagrees(t *testing.T) {
	marked := replaceOnce(t, domesticSale(t), "<P_18A>2</P_18A>", "<P_18A>1</P_18A>")
	got, err := ReadSale([]byte(marked), "fv.xml")
	require.NoError(t, err)
	assert.True(t, got.Invoice.SplitPayment, "as printed")
	assert.True(t, got.SplitPaymentDisagrees, "no annex 15 line and a gross below 15,000")

	unmarked := replaceOnce(t, golden(t, "domestic-split-payment"), "<P_18A>1</P_18A>", "<P_18A>2</P_18A>")
	got, err = ReadSale([]byte(unmarked), "fv.xml")
	require.NoError(t, err)
	assert.False(t, got.Invoice.SplitPayment)
	assert.True(t, got.SplitPaymentDisagrees, "an annex 15 line above 15,000 without it")
}

func TestReadSale_DomesticLineRefusals(t *testing.T) {
	first := "<P_11>1000.00</P_11>\n      <P_12>23</P_12>"
	tests := []struct{ name, old, new, want string }{
		{"rate 22", first, "<P_11>1000.00</P_11>\n      <P_12>22</P_12>", `line 1 has VAT rate "22"; aga books a sale at Polish VAT at 23, 8 or 5%`},
		{"exempt", first, "<P_11>1000.00</P_11>\n      <P_12>zw</P_12>", `line 1 has VAT rate "zw"`},
		{"domestic reverse charge", "<P_18>2</P_18>", "<P_18>1</P_18>", "Fa/Adnotacje/P_18 is 1: the domestic reverse charge"},
		{"line VAT off", first, "<P_11>1000.00</P_11>\n      <P_11Vat>230.02</P_11Vat>\n      <P_12>23</P_12>", "line 1: its VAT P_11Vat 230.02 is not 23% of its net 1000.00 (230.00, within a grosz)"},
		{"rate VAT off", "<P_14_1>230.00</P_14_1>", "<P_14_1>230.02</P_14_1>", "Fa/P_14_1 230.02 is not 23% of 1000.00 (230.00), within a grosz per line"},
		{"rate net off", "<P_13_1>1000.00</P_13_1>", "<P_13_1>999.00</P_13_1>", "Fa/P_13_1 999.00 is not the sum of the lines at 23% 1000.00"},
		{"gross off", "<P_15>1875.00</P_15>", "<P_15>1876.00</P_15>", "Fa/P_15 1876.00 is not the net 1600.00 plus the VAT 275.00"},
		{"priced from the gross", first, "<P_11>1000.00</P_11>\n      <P_11A>1230.00</P_11A>\n      <P_12>23</P_12>", "Fa/FaWiersz/P_11A: it is priced from the gross (P_9B, P_11A), which aga does not read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := readDomesticRefusal(t, replaceOnce(t, domesticSale(t), tt.old, tt.new))
			assert.Contains(t, strings.Join(ref.Problems, "\n"), tt.want)
		})
	}
}

// every schema path has a label on a domestic sale too, and the overrides
// name only schema paths
func TestSaleLabelsCoverTheSchema_BothKinds(t *testing.T) {
	paths := schemaPaths(t)
	for p := range paths {
		_, ok := saleLabelOfKind(p, saleDomestic)
		assert.True(t, ok, "%s has no label on a domestic sale", p)
	}
	for kind, labels := range kindLabels {
		for p := range labels {
			assert.True(t, paths[p], "kind %d overrides %s, which the schema lacks", kind, p)
		}
	}
}

// the cells that differ by kind, each element put on the other kind's
// invoice with its exact refusal
func TestReadSale_KindTable(t *testing.T) {
	const npLine = "<tns:P_12>np II</tns:P_12>"
	np := []struct{ name, old, new, want string }{
		{"a NIP on np II", "<tns:KodUE>LT</tns:KodUE><tns:NrVatUE>123456789012</tns:NrVatUE>", "<tns:NIP>1234563218</tns:NIP>",
			"Podmiot2/DaneIdentyfikacyjne/NIP: np II to a buyer identified by a Polish NIP: a buyer seated abroad with a Polish NIP, which aga does not book yet (Not in phase 1)"},
		{"P_11Vat on np II", npLine, npLine + "<tns:P_11Vat>0.00</tns:P_11Vat>", "Fa/FaWiersz/P_11Vat: it shows VAT on a line (P_11Vat)"},
		{"P_12_Zal_15 on np II", npLine, npLine + "<tns:P_12_Zal_15>1</tns:P_12_Zal_15>", "Fa/FaWiersz/P_12_Zal_15: it has goods of annex 15"},
		{"P_13_1 beside P_13_9", "<tns:P_15>", "<tns:P_13_1>1.00</tns:P_13_1><tns:P_15>", "Fa/P_13_1: it has amounts outside services of art. 100 ust. 1 pkt 4"},
	}
	for _, tt := range np {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadSale([]byte(replaceOnce(t, infakt(t), tt.old, tt.new)), "fv.xml")
			ref := refusalOf(t, err)
			assert.False(t, ref.Domestic)
			assert.Contains(t, strings.Join(ref.Problems, "\n"), tt.want)
		})
	}
	t.Run("CN ignored on np II", func(t *testing.T) {
		_, err := ReadSale([]byte(replaceOnce(t, infakt(t), npLine, npLine+"<tns:CN>8471</tns:CN>")), "fv.xml")
		assert.NoError(t, err, "silent on np II, as before")
	})

	dom := []struct {
		name, old, new, want string
		skipOnly             bool
	}{
		{"an EU VAT ID on a domestic sale", "<NIP>5260250274</NIP>", "<KodUE>LT</KodUE><NrVatUE>123456789012</NrVatUE>",
			"Podmiot2/DaneIdentyfikacyjne/KodUE: Polish VAT to a buyer identified by an EU VAT ID: a fixed establishment in Poland, which aga does not book yet (Not in phase 1)", true},
		{"KodUE PL", "<NIP>5260250274</NIP>", "<KodUE>PL</KodUE><NrVatUE>5260250274</NrVatUE>",
			"the buyer's VAT prefix is PL: a Polish buyer is identified by its NIP", false},
		{"no identifier", "<NIP>5260250274</NIP>", "<BrakID>1</BrakID>",
			"Podmiot2/DaneIdentyfikacyjne/BrakID: the buyer of a sale at Polish VAT has no NIP", false},
		// both kinds: judged as np II, whose buyer by NIP is then the crossed case
		{"P_13_9 beside P_13_1", "<P_15>", "<P_13_9>1.00</P_13_9><P_15>", "Fa/P_13_1: it has amounts outside services", true},
		{"CN on a domestic line", "<P_12>23</P_12>\n    </FaWiersz>\n    <FaWiersz>\n      <NrWierszaFa>2</NrWierszaFa>",
			"<P_12>23</P_12>\n      <CN>8471</CN>\n    </FaWiersz>\n    <FaWiersz>\n      <NrWierszaFa>2</NrWierszaFa>",
			"Fa/FaWiersz/CN: a line with a CN code is goods, and aga books services only (Not in phase 1)", true},
	}
	for _, tt := range dom {
		t.Run(tt.name, func(t *testing.T) {
			ref := readDomesticRefusal(t, replaceOnce(t, domesticSale(t), tt.old, tt.new))
			assert.Contains(t, strings.Join(ref.Problems, "\n"), tt.want)
			assert.Equal(t, tt.skipOnly, ref.SkipOnly, "skip only")
		})
	}
}

func TestReadSale_DomesticRefusals(t *testing.T) {
	tests := []struct {
		name, old, new, want string
		skipOnly             bool
	}{
		{"a foreign address", "<KodKraju>PL</KodKraju>\n      <AdresL1>ul. Świętokrzyska", "<KodKraju>DE</KodKraju>\n      <AdresL1>ul. Świętokrzyska",
			"the buyer is identified by a Polish NIP and has an address in DE", true},
		{"JST", "<JST>2</JST>", "<JST>1</JST>", "Podmiot2/JST is 1: the buyer is a local government unit (JST)", false},
		{"GV", "<GV>2</GV>", "<GV>1</GV>", "Podmiot2/GV is 1: the buyer is a member of a VAT group (GV)", false},
		{"another currency without its VAT in PLN", "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>",
			"Fa/P_14_1W is missing", false},
		{"a NIP that is not one", "<NIP>5260250274</NIP>", "<NIP>5260250275</NIP>", `Podmiot2/DaneIdentyfikacyjne/NIP "5260250275" is not a NIP`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := readDomesticRefusal(t, replaceOnce(t, domesticSale(t), tt.old, tt.new))
			assert.True(t, ref.Domestic)
			assert.Contains(t, strings.Join(ref.Problems, "\n"), tt.want)
			assert.Equal(t, tt.skipOnly, ref.SkipOnly, "skip only")
		})
	}

	// only another kind of amount: judged as np II, as before
	np := replaceOnce(t, infakt(t), "<tns:P_13_9>", "<tns:P_13_7>1.00</tns:P_13_7><tns:P_13_9>")
	_, err := ReadSale([]byte(np), "fv.xml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Fa/P_13_7: it has amounts outside services")
}

// a domestic draft made from its XML carries its figures, as every draft
// writer computes them: a takeover rebuilds one that validates
func TestToDraft_DomesticFigures(t *testing.T) {
	d, skipped, err := ToDraft([]byte(golden(t, "domestic-split-payment")))
	require.NoError(t, err)
	assert.Empty(t, skipped)
	require.Len(t, d.VAT, 1)
	assert.Equal(t, "13000.00 2990.00 15990.00", d.VAT[0].Net.StringFixed(2)+" "+d.VAT[0].VAT.StringFixed(2)+" "+d.GrossTotal.StringFixed(2))
	assert.True(t, d.SplitPayment)
	assert.Empty(t, d.Validate())
}

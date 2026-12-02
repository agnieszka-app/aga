package fa3

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// domesticGoldens are the drafts behind testdata/domestic-*.xml: three rates,
// and an annex 15 line on an invoice above 15,000 PLN gross, under the
// cash method
func domesticGoldens() map[string]Draft {
	rates := domesticDraft(domesticItem("1000.00", "23"), domesticItem("500.00", "8"), domesticItem("100.00", "5"))
	annex := domesticItem("2000.00", "23")
	annex.Annex15, annex.Name = true, "Roboty budowlane"
	split := domesticDraft(annex, domesticItem("11000.00", "23"))
	split.Number = "FV/2026/10/008"
	cash := true
	split.CashAccounting = &cash
	return map[string]Draft{"domestic-three-rates": rates, "domestic-split-payment": split}
}

func TestBuildGoldenDomestic(t *testing.T) {
	for name, d := range domesticGoldens() {
		t.Run(name, func(t *testing.T) {
			got, err := Build(d, generatedAt, "Agnieszka (aga) test")
			require.NoError(t, err)
			path := filepath.Join("testdata", name+".xml")
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))

			// what Build writes Parse reads back as the draft's sale invoice
			inv, err := Parse(got, name+".xml")
			require.NoError(t, err)
			wantInv := d.SaleInvoice()
			inv.Source, wantInv.Source = books.Source{}, books.Source{}
			assert.Equal(t, wantInv, inv)
			assert.Empty(t, inv.ValidateFacts())
		})
	}
}

func TestBuildDomesticContents(t *testing.T) {
	out, err := Build(domesticGoldens()["domestic-split-payment"], generatedAt, "test")
	require.NoError(t, err)
	xml := string(out)
	for _, want := range []string{
		"<NIP>5260250274</NIP>",
		"<P_13_1>13000.00</P_13_1>", "<P_14_1>2990.00</P_14_1>", "<P_15>15990.00</P_15>",
		"<P_16>1</P_16>", "<P_18>2</P_18>", "<P_18A>1</P_18A>",
		"<P_12>23</P_12>\n      <P_12_Zal_15>1</P_12_Zal_15>",
	} {
		assert.Contains(t, xml, want)
	}
	for _, absent := range []string{"<KodUE>", "<NrVatUE>", "<P_13_9>", "np II"} {
		assert.NotContains(t, xml, absent)
	}
	out, err = Build(domesticGoldens()["domestic-three-rates"], generatedAt, "test")
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(out), "<P_13_3>100.00</P_13_3>"))
	assert.Contains(t, string(out), "<P_18A>2</P_18A>")
}

func TestParseDomesticRefusals(t *testing.T) {
	good, err := Build(domesticGoldens()["domestic-three-rates"], generatedAt, "test")
	require.NoError(t, err)
	for name, tt := range map[string][2]string{
		"a rate aga does not write": {"<P_12>5</P_12>", "<P_12>0 KR</P_12>"},
		"P_15 not the sum":          {"<P_15>1875.00</P_15>", "<P_15>1876.00</P_15>"},
		"P_18 yes":                  {"<P_18>2</P_18>", "<P_18>1</P_18>"},
		"VAT rounded otherwise":     {"<P_14_1>230.00</P_14_1>", "<P_14_1>230.01</P_14_1>"},
		"EUR":                       {"<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>"},
	} {
		t.Run(name, func(t *testing.T) {
			bad := strings.Replace(string(good), tt[0], tt[1], 1)
			require.NotEqual(t, string(good), bad, "the replacement applies")
			_, err := Parse([]byte(bad), "x.xml")
			assert.Error(t, err)
		})
	}
}

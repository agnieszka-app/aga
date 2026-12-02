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

// usBuyer is a buyer outside the EU with its own tax ID
var usBuyer = Buyer{Name: "Example Inc.", Country: "US", TaxID: "12-3456789",
	Address: Address{Line1: "1 Market Street", Line2: "San Francisco, CA 94105"}}

// foreignGoldens are the drafts behind testdata/np-*.xml: np I in USD to a US
// buyer with its tax ID and to one without, np II in GBP to an EU buyer, and
// a correction of the first
func foreignGoldens(t *testing.T) map[string]Draft {
	t.Helper()
	usd := exampleDraft(t)
	usd.Number, usd.Currency, usd.Buyer = "FV/2026/10/010", "USD", usBuyer

	none := usd
	none.Number = "FV/2026/10/011"
	none.Buyer.TaxID = ""

	gbp := exampleDraft(t)
	gbp.Number, gbp.Currency = "FV/2026/10/012", "GBP"

	corr := correctionDraft(t, books.CauseMistake, "7500")
	corr.Currency, corr.Buyer = "USD", usBuyer
	return map[string]Draft{"np-i-usd": usd, "np-i-no-tax-id": none, "np-ii-gbp": gbp, "correction-np-i": corr}
}

func TestBuildGoldenForeign(t *testing.T) {
	for name, d := range foreignGoldens(t) {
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
		})
	}
}

func TestBuildForeignContents(t *testing.T) {
	drafts := foreignGoldens(t)
	build := func(name string) string {
		return string(must(Build(drafts[name], generatedAt, "Agnieszka (aga) test")))
	}

	usd := build("np-i-usd")
	assertInOrder(t, usd, "<KodKraju>US</KodKraju>", "<NrID>12-3456789</NrID>", "<Nazwa>Example Inc.</Nazwa>")
	assert.NotContains(t, usd, "<KodUE>")
	assert.Contains(t, usd, "<KodWaluty>USD</KodWaluty>")
	assertInOrder(t, usd, "<P_13_8>8000.00</P_13_8>", "<P_15>8000.00</P_15>")
	assert.NotContains(t, usd, "<P_13_9>")
	assert.Contains(t, usd, "<P_12>np I</P_12>")
	assert.Contains(t, usd, "<P_18>1</P_18>", "odwrotne obciążenie on np I too")
	assert.NotContains(t, usd, "KursWaluty", "no Polish VAT, no rate on the invoice")

	none := build("np-i-no-tax-id")
	assert.Contains(t, none, "<BrakID>1</BrakID>")
	assert.NotContains(t, none, "<NrID>")

	gbp := build("np-ii-gbp")
	assert.Contains(t, gbp, "<KodWaluty>GBP</KodWaluty>")
	assert.Contains(t, gbp, "<P_13_9>8000.00</P_13_9>")
	assert.Contains(t, gbp, "<P_12>np II</P_12>")

	corr := build("correction-np-i")
	assert.Contains(t, corr, "<P_13_8>-500.00</P_13_8>")
	assert.Contains(t, corr, "<TypKorekty>1</TypKorekty>")
	assert.Equal(t, 2, strings.Count(corr, "<P_12>np I</P_12>"), "the row before and after")
}

// what Build writes, every reader reads back the same: Parse as the
// draft's sale invoice, ParseCorrection and MatchesCorrection, ToDraft and
// Differences with nothing to name
func TestForeignRoundTrips(t *testing.T) {
	for name, d := range foreignGoldens(t) {
		t.Run(name, func(t *testing.T) {
			xml := must(Build(d, generatedAt, "Agnieszka (aga) test"))
			diffs, err := d.Differences(xml)
			require.NoError(t, err)
			assert.Empty(t, diffs)
			if d.IsCorrection() {
				p, err := ParseCorrection(xml, name+".xml")
				require.NoError(t, err)
				assert.NoError(t, d.MatchesCorrection(p))
				assert.Equal(t, d.Buyer, p.Buyer)
				return
			}
			inv, err := Parse(xml, name+".xml")
			require.NoError(t, err)
			want := d.SaleInvoice()
			inv.Source, want.Source = books.Source{}, books.Source{}
			assert.Equal(t, want, inv)
			assert.Empty(t, inv.NP, "np is written only when it differs from the buyer's country's kind")
			assert.Empty(t, inv.ValidateFacts())

			back, _, err := ToDraft(xml)
			require.NoError(t, err)
			assert.Equal(t, d.Buyer, back.Buyer)
			assert.Equal(t, d.Currency, back.Currency)
			assert.Equal(t, d.NPKind(), back.NPKind())
		})
	}
	assert.Equal(t, books.NPI, foreignGoldens(t)["np-i-usd"].NPKind())
	assert.Equal(t, books.NPII, foreignGoldens(t)["np-ii-gbp"].NPKind())
}

// Differences names what an XML says otherwise, field by field
func TestForeignDifferences(t *testing.T) {
	d := foreignGoldens(t)["np-i-usd"]
	xml := string(must(Build(d, generatedAt, "Agnieszka (aga) test")))
	for field, edit := range map[string][2]string{
		"buyer":    {"<NrID>12-3456789</NrID>", "<NrID>98-7654321</NrID>"},
		"currency": {"<KodWaluty>USD</KodWaluty>", "<KodWaluty>CAD</KodWaluty>"},
	} {
		diffs, err := d.Differences([]byte(strings.Replace(xml, edit[0], edit[1], 1)))
		require.NoError(t, err, field)
		assert.Equal(t, []string{field}, diffs)
	}
}

func TestParseForeignRefusals(t *testing.T) {
	usd := string(must(Build(foreignGoldens(t)["np-i-usd"], generatedAt, "Agnieszka (aga) test")))
	gbp := string(must(Build(foreignGoldens(t)["np-ii-gbp"], generatedAt, "Agnieszka (aga) test")))
	tests := []struct {
		name, xml, old, new, want string
	}{
		{"np II's net on np I", usd, "<P_13_8>8000.00</P_13_8>", "<P_13_9>8000.00</P_13_9>", "Fa/P_13_8 is missing"},
		{"np I's net on np II", gbp, "<P_13_9>8000.00</P_13_9>", "<P_13_8>8000.00</P_13_8>", "Fa/P_13_9 is missing"},
		{"an np II line on np I", usd, "<P_12>np I</P_12>", "<P_12>np II</P_12>", `Fa/FaWiersz[1]/P_12 is "np II", aga reads only "np I"`},
		{"the tax ID of another country", usd, "<KodKraju>US</KodKraju>\n      <NrID>", "<KodKraju>CA</KodKraju>\n      <NrID>", "Podmiot2/DaneIdentyfikacyjne/KodKraju CA differs from Podmiot2/Adres/KodKraju US"},
		{"XDR", usd, "<KodWaluty>USD</KodWaluty>", "<KodWaluty>XDR</KodWaluty>", "special drawing right"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edited := strings.Replace(tt.xml, tt.old, tt.new, 1)
			require.NotEqual(t, tt.xml, edited, "the edit applies")
			_, err := Parse([]byte(edited), "x.xml")
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

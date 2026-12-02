package fa3

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDraftForeign_Valid(t *testing.T) {
	tests := []struct {
		name     string
		currency string
		buyer    Buyer
		kind     string
	}{
		{"US buyer with its tax ID in USD", "USD", usBuyer, books.NPI},
		{"US buyer without one", "USD", Buyer{Name: "Example Inc.", Country: "US", Address: Address{Line1: "1 Market Street"}}, books.NPI},
		{"UK buyer in GBP", "GBP", Buyer{Name: "Example Ltd", Country: "GB", TaxID: "GB123456789", Address: Address{Line1: "1 High Street, London"}}, books.NPI},
		{"Northern Ireland buyer", "GBP", Buyer{Name: "Example NI Ltd", Country: "XI", TaxID: "XI123456789", Address: Address{Line1: "1 Main Street, Belfast"}}, books.NPI},
		{"Swiss buyer in CHF", "CHF", Buyer{Name: "Beispiel AG", Country: "CH", TaxID: "CHE-123.456.789 MWST", Address: Address{Line1: "Bahnhofstrasse 1, 8001 Zürich"}}, books.NPI},
		{"Japanese buyer in JPY", "JPY", Buyer{Name: "Example KK", Country: "JP", Address: Address{Line1: "1-1 Marunouchi, Tokyo"}}, books.NPI},
		{"EU buyer in USD", "USD", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789", Address: Address{Line1: "Gedimino pr. 1, Vilnius"}}, books.NPII},
		{"EU buyer in PLN", "PLN", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789", Address: Address{Line1: "Gedimino pr. 1, Vilnius"}}, books.NPII},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := exampleDraft(t)
			d.Currency, d.Buyer = tt.currency, tt.buyer
			assert.Empty(t, messages(d.Validate()))
			assert.Equal(t, tt.kind, d.NPKind())
			_, err := Build(d, generatedAt, "Agnieszka (aga) test")
			assert.NoError(t, err)
		})
	}
}

func TestDraftForeign_Refused(t *testing.T) {
	tests := []struct {
		name string
		edit func(d *Draft)
		want string
	}{
		{"Greece as GR", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "GR", "GR123456789" }, "buyer.country GR is not supported: Greek VAT IDs start with EL"},
		{"Greece as EL", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "EL", "EL123456789" }, "buyer.country EL: aga does not invoice a buyer in Greece yet"},
		{"Greece without a VAT ID", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "EL", "" }, "aga does not invoice a buyer in Greece yet"},
		{"a VAT ID outside the EU", func(d *Draft) { d.Buyer = usBuyer; d.Buyer.TaxID, d.Buyer.VATID = "", "US123" }, "a buyer outside the EU has buyer.tax_id"},
		{"np I to an EU buyer: aga's drafts never write it", func(d *Draft) { d.Buyer.VATID = "" }, `buyer.vat_id "" must start with the country code LT`},
		{"a country FA(3) does not know", func(d *Draft) { d.Buyer = usBuyer; d.Buyer.Country = "ZZ" }, `buyer.country "ZZ" is not a country code FA(3) knows`},
		{"a tax ID too long", func(d *Draft) { d.Buyer = usBuyer; d.Buyer.TaxID = strings.Repeat("9", 51) }, "expected 1 to 50 characters"},
		{"XDR", func(d *Draft) { d.Currency = "XDR" }, "special drawing right"},
		{"a code FA(3) does not know", func(d *Draft) { d.Currency = "usd" }, `currency "usd" is not a code FA(3) knows`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := exampleDraft(t)
			tt.edit(&d)
			assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), tt.want)
		})
	}
}

// a PLN invoice's XML relabelled USD is not one aga writes: a Polish invoice
// in another currency prints its rate on every line and its VAT in PLN, so
// Parse and ParseCorrection name what is missing; the draft without a rate
// is refused the same way
func TestPolishBuyerInUSDWithoutItsRate(t *testing.T) {
	d := domesticDraft(domesticItem("1000.00", "23"))
	pln := string(must(Build(d, generatedAt, "Agnieszka (aga) test")))
	d.Currency = "USD"
	text := strings.Join(messages(d.Validate()), "\n")
	assert.Contains(t, text, "vat at 23%: vat_pln, the VAT in PLN as printed (P_14_xW), is required on an invoice in USD")
	assert.Contains(t, text, "exchange_rate is required on a draft in USD")

	usd := []byte(strings.Replace(pln, "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>USD</KodWaluty>", 1))
	_, err := Parse(usd, "x.xml")
	assert.ErrorContains(t, err, "Fa/FaWiersz[1]/KursWaluty is missing")
	assert.ErrorContains(t, err, "Fa/P_14_1W is missing")
	back, _, err := ToDraft(usd)
	require.NoError(t, err)
	assert.Contains(t, strings.Join(messages(back.Validate()), "\n"), "exchange_rate is required on a draft in USD")

	c := domesticDraft(domesticItem("900.00", "23"))
	c.Number, c.IssueDate = "KOR/2026/11/007", books.NewDate(2026, 11, 4)
	c.Correction = &Correction{Cause: books.CauseMistake, Reason: "900, not 1000",
		Corrects:    Corrected{Number: "FV/2026/10/007", IssueDate: books.NewDate(2026, 11, 2), KSeFNumber: exampleKSeF},
		ItemsBefore: []books.InvoiceItem{domesticItem("1000.00", "23")}}
	before, _, _ := domesticFigures(c.Correction.ItemsBefore, nil)
	c.Correction.VATBefore = before
	kor := string(must(Build(c, generatedAt, "Agnieszka (aga) test")))
	_, err = ParseCorrection([]byte(strings.Replace(kor, "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>USD</KodWaluty>", 1)), "k.xml")
	assert.ErrorContains(t, err, "Fa/P_14_1W is missing")
}

// an invoice another program wrote np I to an EU VAT ID is no draft of
// aga's: its lines are np I where an EU buyer's are np II
func TestToDraft_NPIToAnEUVATIDRefused(t *testing.T) {
	gbp := string(must(Build(foreignGoldens(t)["np-ii-gbp"], generatedAt, "Agnieszka (aga) test")))
	crossed := strings.Replace(strings.Replace(gbp, "<P_13_9>", "<P_13_8>", 1), "</P_13_9>", "</P_13_8>", 1)
	crossed = strings.Replace(crossed, "<P_12>np II</P_12>", "<P_12>np I</P_12>", 1)
	_, _, err := ToDraft([]byte(crossed))
	assert.ErrorContains(t, err, `Fa/FaWiersz[1]/P_12 is "np I", aga reads only "np II"`)
	_, err = Parse([]byte(crossed), "x.xml")
	assert.ErrorContains(t, err, "Fa/P_13_8 is on an invoice aga writes with Fa/P_13_9: np II to this buyer")
}

// a correction cannot change the buyer's tax ID, as it cannot its VAT ID
func TestCorrectionForeign_BuyerBefore(t *testing.T) {
	d := foreignGoldens(t)["correction-np-i"]
	before := d.Buyer
	before.TaxID = "98-7654321"
	d.Correction.BuyerBefore = &before
	assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), "a correction cannot change the buyer's VAT ID, NIP, tax ID or country")

	d = foreignGoldens(t)["correction-np-i"]
	renamed := d.Buyer
	renamed.Name = "Example Corp."
	d.Correction.BuyerBefore = &renamed
	xml := must(Build(d, generatedAt, "Agnieszka (aga) test"))
	assert.Contains(t, string(xml), "<Podmiot2K>")
	p, err := ParseCorrection(xml, "k.xml")
	require.NoError(t, err)
	require.NotNil(t, p.BuyerBefore)
	assert.Equal(t, "12-3456789", p.BuyerBefore.TaxID)
	assert.NoError(t, d.MatchesCorrection(p))
}

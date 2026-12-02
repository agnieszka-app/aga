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

// vatAccount is the PLN account a draft prints for its VAT
var vatAccount = Account{BankAccount: "PL27114020040000300201355387", BankName: "mBank"}

// eurDraft is a domestic draft of items in EUR at 4.2567, its VAT in PLN
// computed as every draft writer computes it
func eurDraft(items ...books.InvoiceItem) Draft {
	d := domesticDraft(items...)
	d.Currency = "EUR"
	r := books.NewRate(decimal.RequireFromString("4.2567"))
	d.ExchangeRate = &r
	d.ComputeDomestic()
	return d
}

// fxGoldens are the drafts behind testdata/domestic-eur*.xml: two rates; the
// VAT payable in PLN; split payment, an annex 15 line above 15,000 PLN at the
// rate, which implies it
func fxGoldens() map[string]Draft {
	two := eurDraft(domesticItem("1000.00", "23"), domesticItem("500.00", "8"))
	inPLN := eurDraft(domesticItem("1000.00", "23"))
	inPLN.Number, inPLN.VATInPLN = "FV/2026/10/009", true
	a := vatAccount
	inPLN.Payment.VATAccount = &a
	annex := domesticItem("4000.00", "23")
	annex.Annex15, annex.Name = true, "Roboty budowlane"
	mpp := eurDraft(annex)
	mpp.Number = "FV/2026/10/010"
	b := vatAccount
	mpp.Payment.VATAccount = &b
	return map[string]Draft{"domestic-eur": two, "domestic-eur-vat-in-pln": inPLN, "domestic-eur-mpp": mpp}
}

// fxCorrection lowers the 23% line of domestic-eur from 1000.00 to 900.00
func fxCorrection() Draft {
	before := fxGoldens()["domestic-eur"]
	c := eurDraft(domesticItem("900.00", "23"), domesticItem("500.00", "8"))
	c.Number, c.IssueDate = "KOR/2026/11/008", books.NewDate(2026, 11, 20)
	c.Correction = &Correction{Cause: books.CauseLater, Reason: "rabat",
		Corrects:    Corrected{Number: before.Number, IssueDate: before.IssueDate, KSeFNumber: exampleKSeF},
		ItemsBefore: before.Items, VATBefore: before.VAT}
	return c
}

func TestComputeDomestic_InEUR(t *testing.T) {
	d := fxGoldens()["domestic-eur"]
	require.Len(t, d.VAT, 2)
	assert.Equal(t, "979.04 170.27", d.VAT[0].VATPLN.StringFixed(2)+" "+d.VAT[1].VATPLN.StringFixed(2), "230.00 and 40.00 EUR × 4.2567")
	assert.Equal(t, "1770.00", d.GrossTotal.StringFixed(2))
	assert.Empty(t, messages(d.Validate()))
	assert.False(t, d.SplitPayment)

	mpp := fxGoldens()["domestic-eur-mpp"]
	assert.True(t, mpp.SplitPayment, "4920.00 EUR × 4.2567 = 20942.96 PLN, above 15,000")
	assert.True(t, mpp.VATPayableInPLN())
	assert.False(t, mpp.SaleInvoice().VATInPLN, "split payment implies it, so it is not written")
	assert.True(t, mpp.SaleInvoice().VATPayableInPLN())

	small := eurDraft(func() books.InvoiceItem { i := domesticItem("2500.00", "23"); i.Annex15 = true; return i }())
	assert.False(t, small.SplitPayment, "3075.00 EUR is 13089.35 PLN: not above 15,000")
}

func TestBuildGoldenDomesticFX(t *testing.T) {
	for name, d := range fxGoldens() {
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

			inv, err := Parse(got, name+".xml")
			require.NoError(t, err)
			wantInv := d.SaleInvoice()
			inv.Source, wantInv.Source = books.Source{}, books.Source{}
			assert.Equal(t, wantInv, inv)
			assert.Empty(t, inv.ValidateFacts())

			back, skipped, err := ToDraft(got)
			require.NoError(t, err)
			assert.Empty(t, skipped)
			assert.Empty(t, d.invoiceDiffs(back), "ToDraft reads what Build writes")
			diffs, err := d.Differences(got)
			require.NoError(t, err)
			assert.Empty(t, diffs)
		})
	}
}

func TestBuildDomesticFXContents(t *testing.T) {
	xml := string(must(Build(fxGoldens()["domestic-eur-vat-in-pln"], generatedAt, "test")))
	for _, want := range []string{
		"<KodWaluty>EUR</KodWaluty>", "<P_14_1>230.00</P_14_1>", "<P_14_1W>979.04</P_14_1W>",
		"<KursWaluty>4.2567</KursWaluty>", "<OpisRachunku>VAT w PLN</OpisRachunku>", "<NrRB>PL27114020040000300201355387</NrRB>",
	} {
		assert.Contains(t, xml, want)
	}
	assert.Equal(t, 2, strings.Count(xml, "<RachunekBankowy>"))
	assert.Equal(t, 1, strings.Count(xml, "<OpisRachunku>"), "only the PLN account is described")

	plain := string(must(Build(fxGoldens()["domestic-eur"], generatedAt, "test")))
	assert.Equal(t, 1, strings.Count(plain, "<RachunekBankowy>"), "payable in EUR: one account")
}

// a correction prints the VAT in PLN of each rate's difference: the after's
// at the rate less the before's as printed
func TestBuildGoldenCorrectionFX(t *testing.T) {
	c := fxCorrection()
	require.Empty(t, messages(c.Validate()))
	got, err := Build(c, generatedAt, "Agnieszka (aga) test")
	require.NoError(t, err)
	path := filepath.Join("testdata", "correction-domestic-eur.xml")
	if *update {
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
	assert.Contains(t, string(got), "<P_14_1W>-97.90</P_14_1W>", "881.14 − 979.04")
	assert.Equal(t, 2, strings.Count(string(got), "<KursWaluty>4.2567</KursWaluty>"), "the changed line's two rows, before and after")

	p, err := ParseCorrection(got, "kor.xml")
	require.NoError(t, err)
	assert.NoError(t, c.MatchesCorrection(p))
	require.NotNil(t, p.ExchangeRate)
	assert.Equal(t, "4.2567", p.ExchangeRate.Text())
}

func TestParseDomesticFX_Refusals(t *testing.T) {
	xml := string(must(Build(fxGoldens()["domestic-eur-vat-in-pln"], generatedAt, "test")))
	tests := []struct {
		name, from, to, want string
	}{
		{"the description on the first account", "<NrRB>" + fxGoldens()["domestic-eur"].Payment.BankAccount + "</NrRB>",
			"<NrRB>" + fxGoldens()["domestic-eur"].Payment.BankAccount + "</NrRB><OpisRachunku>x</OpisRachunku>", "is on the invoice's own account"},
		{"another wording", "<OpisRachunku>VAT w PLN</OpisRachunku>", "<OpisRachunku>na VAT</OpisRachunku>", `is "na VAT", not one aga writes for the PLN account of the VAT`},
		{"a third account", "</RachunekBankowy>\n    </Platnosc>", "</RachunekBankowy>\n      <RachunekBankowy>\n        <NrRB>PL61109010140000071219812874</NrRB>\n      </RachunekBankowy>\n    </Platnosc>", "Fa/Platnosc/RachunekBankowy"},
		{"a VAT in PLN aga does not write", "<P_14_1W>979.04</P_14_1W>", "<P_14_1W>979.10</P_14_1W>", "Fa/P_14_1W 979.10 is not 230.00 × 4.2567 rounded (979.04)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edited := strings.Replace(xml, tt.from, tt.to, 1)
			require.NotEqual(t, xml, edited, "the edit applies")
			_, err := Parse([]byte(edited), "x.xml")
			assert.ErrorContains(t, err, tt.want)
		})
	}

	two := string(must(Build(fxGoldens()["domestic-eur"], generatedAt, "test")))
	lines := strings.Replace(two, "<KursWaluty>4.2567</KursWaluty>", "<KursWaluty>4.2600</KursWaluty>", 1)
	_, err := Parse([]byte(lines), "x.xml")
	assert.ErrorContains(t, err, "Fa/FaWiersz[2]/KursWaluty is 4.2567, the first line's 4.2600: aga writes one rate on every line")

	// one account with aga's wording: the PLN account alone is not what aga
	// writes
	single := strings.Replace(string(must(Build(fxGoldens()["domestic-eur"], generatedAt, "test"))),
		"</RachunekBankowy>", "<OpisRachunku>VAT w PLN</OpisRachunku></RachunekBankowy>", 1)
	_, err = Parse([]byte(single), "x.xml")
	assert.ErrorContains(t, err, "is on the invoice's own account")
}

func TestDraftDomesticFX_Refusals(t *testing.T) {
	t.Run("XDR", func(t *testing.T) {
		d := fxGoldens()["domestic-eur"]
		d.Currency = "XDR"
		assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), "XDR")
	})
	t.Run("a rate with 8 decimals", func(t *testing.T) {
		d := eurDraft(domesticItem("1000.00", "23"))
		d.Currency = "IDR"
		r := books.NewRate(decimal.RequireFromString("0.00022236"))
		d.ExchangeRate = &r
		d.ComputeDomestic()
		assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), "exchange_rate 0.00022236 has more decimals than the 6 FA(3) KursWaluty holds: aga does not issue a Polish invoice in IDR (Not in phase 1)")
	})
	t.Run("the VAT payable in PLN without its account", func(t *testing.T) {
		d := fxGoldens()["domestic-eur-vat-in-pln"]
		d.Payment.VATAccount = nil
		assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), "payment.vat_account, the PLN account for the VAT, is required when the VAT is payable in PLN")
	})
	t.Run("an account for the VAT not payable in PLN", func(t *testing.T) {
		d := fxGoldens()["domestic-eur"]
		a := vatAccount
		d.Payment.VATAccount = &a
		assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), "payment.vat_account is printed only when the VAT is payable in PLN")
	})
	t.Run("on a PLN draft", func(t *testing.T) {
		d := domesticDraft(domesticItem("1000.00", "23"))
		d.VATInPLN = true
		assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), "exchange_rate, vat_in_pln and payment.vat_account are only on a draft to a Polish buyer in another currency than PLN")
	})
	t.Run("a VAT in PLN that does not follow from the rate", func(t *testing.T) {
		d := fxGoldens()["domestic-eur"]
		v := books.NewMoney(decimal.RequireFromString("979.10"))
		d.VAT[0].VATPLN = &v
		assert.Contains(t, strings.Join(messages(d.Validate()), "\n"), "vat at 23% does not follow from the items")
	})
}

// the books' correction of an invoice in EUR keeps the corrected invoice's
// rate and the VAT in PLN before and after
func TestSaleCorrection_DomesticFX(t *testing.T) {
	c := fxCorrection().SaleCorrection("5555555555-20261120-0A1B2C3D4E5F-09", books.NewDate(2026, 11, 20), books.Source{File: "kor.xml", SHA256: strings.Repeat("0", 64)})
	require.NotNil(t, c.ExchangeRate)
	assert.Equal(t, "4.2567", c.ExchangeRate.Text())
	require.NotEmpty(t, c.VATAfter)
	assert.Equal(t, "881.14", c.VATAfter[0].VATPLN.StringFixed(2))
	assert.Equal(t, "979.04", c.VATBefore[0].VATPLN.StringFixed(2))
	assert.Empty(t, c.Validate())
}

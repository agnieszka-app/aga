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

func TestViewDomestic(t *testing.T) {
	xml := []byte(golden(t, "domestic-split-payment"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, books.VATDomestic, v.VATTreatment)
	assert.Equal(t, "13000.00 15990.00", v.NetTotal.StringFixed(2)+" "+v.AmountDue.StringFixed(2), "the gross is what the buyer pays")
	assert.Equal(t, "5260250274", v.Buyer.NIP)
	assert.Equal(t, []string{noteSplitPayment, noteCash}, v.Notes, "no reverse charge, split payment in its own words")
	require.Len(t, v.RateSummary, 1)
	assert.Equal(t, "23 13000.00 2990.00 15990.00", v.RateSummary[0].VATRate+" "+v.RateSummary[0].Net.StringFixed(2)+" "+v.RateSummary[0].VAT.StringFixed(2)+" "+v.RateSummary[0].Gross.StringFixed(2))
	require.Len(t, v.Items, 2)
	assert.Equal(t, "23 460.00 2460.00", v.Items[0].VATRate+" "+v.Items[0].VATAmount.StringFixed(2)+" "+v.Items[0].GrossAmount.StringFixed(2))
	require.NotNil(t, v.AmountDueWords)
	assert.Contains(t, v.AmountDueWords.PL, "piętnaście tysięcy dziewięćset dziewięćdziesiąt")

	three, err := View([]byte(golden(t, "domestic-three-rates")), "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Empty(t, three.Notes, "no annotation without split payment or the cash method")
	assert.NotNil(t, three.Notes, "an empty list, as the schema wants")
	assert.Len(t, three.RateSummary, 3)
}

func TestRenderHTMLDomesticGolden(t *testing.T) {
	xml := []byte(golden(t, "domestic-split-payment"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewAllowDraft)
	require.NoError(t, err)
	got, err := RenderHTML(v.WithBooks("Jan Kowalski", books.NewMoney(decimal.Zero), nil))
	require.NoError(t, err)
	path := filepath.Join("testdata", "print-domestic.html")
	if *update {
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
	html := string(got)
	for _, part := range []string{"mechanizm podzielonej płatności", "metoda kasowa", "5260250274", "23%", "990,00 PLN"} {
		assert.Contains(t, html, part)
	}
	assert.NotContains(t, html, "Odwrotne obciążenie")
	assert.NotContains(t, html, "np./na.")
}

func TestViewDomesticCorrection(t *testing.T) {
	xml := []byte(golden(t, "correction-domestic-wrong-rate"))
	v, err := View(xml, "kor.xml", acceptedSubmission(xml), ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, books.VATDomestic, v.VATTreatment)
	assert.Equal(t, "0.00 -150.00", v.NetTotal.StringFixed(2)+" "+v.AmountDue.StringFixed(2))
	require.Len(t, v.RateSummary, 3)
	assert.Equal(t, "23 -230.00", v.RateSummary[0].VATRate+" "+v.RateSummary[0].VAT.StringFixed(2))
	require.NotNil(t, v.Correction)
	assert.Contains(t, v.Correction.DifferenceWords.PL, "sto pięćdziesiąt")
}

// takeover compares a domestic draft with the XML in KSeF field by field
func TestDifferencesDomestic(t *testing.T) {
	d := domesticGoldens()["domestic-three-rates"]
	xml, err := Build(d, generatedAt, "test")
	require.NoError(t, err)
	diffs, err := d.Differences(xml)
	require.NoError(t, err)
	assert.Empty(t, diffs)

	for name, edit := range map[string]func(*Draft){
		"buyer":   func(x *Draft) { x.Buyer.NIP = "1111111111" },
		"items":   func(x *Draft) { x.Items[0].VATRate = "8"; x.ComputeDomestic() },
		"payment": func(x *Draft) { x.Payment.BankAccount = "PL61109010140000071219812874" },
	} {
		t.Run(name, func(t *testing.T) {
			x := domesticGoldens()["domestic-three-rates"]
			x.Items = append([]books.InvoiceItem(nil), x.Items...)
			edit(&x)
			diffs, err := x.Differences(xml)
			require.NoError(t, err)
			assert.Contains(t, strings.Join(diffs, ","), name)
		})
	}
	annex := domesticGoldens()["domestic-three-rates"]
	annex.Items = append([]books.InvoiceItem(nil), annex.Items...)
	annex.Items[0].Annex15 = true
	diffs, err = annex.Differences(xml)
	require.NoError(t, err)
	assert.Contains(t, diffs, "items", "an annex 15 mark is part of the item")
}

// three rates print their VAT together in the total row and apart below it
func TestRenderHTMLDomesticThreeRates(t *testing.T) {
	v, err := View([]byte(golden(t, "domestic-three-rates")), "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	html, err := RenderHTML(v.WithBooks("Jan Kowalski", books.NewMoney(decimal.Zero), nil))
	require.NoError(t, err)
	var total decimal.Decimal
	for _, r := range v.RateSummary {
		total = total.Add(r.VAT.Decimal)
		assert.Contains(t, string(html), `<td class="num">`+r.VATRate+`%</td>`)
	}
	assert.Contains(t, string(html), `<td class="num">`+plMoney(books.NewMoney(total))+`</td>`)
}

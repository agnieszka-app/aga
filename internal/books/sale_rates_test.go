package books

import (
	"testing"
	"testing/fstest"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rate(s string) Fraction { return NewFraction(dec(s)) }

func ratesOf(r SaleRates) []string {
	out := make([]string, len(r.Items))
	for i, it := range r.Items {
		out[i] = it.Rate.String() + " " + it.Source
	}
	return out
}

func TestResolveRates(t *testing.T) {
	inv := validInvoice(t) // items: Software development, Consulting
	settings := Settings{RyczaltRate: rate("0.12"), RateRules: []RateRule{{ID: "consult", NameContains: "consult", Rate: rate("0.085")}}}

	r, err := ResolveRates(inv, settings, RateChoice{}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"0.12 default", "0.085 rule:consult"}, ratesOf(r))
	assert.Equal(t, SchemaSaleRates, r.Schema)
	assert.Equal(t, "FV/2026/09/001", r.Invoice)
	assert.Equal(t, 2, r.Items[1].Item, "items are numbered from 1")
	assert.Empty(t, r.Validate())
	assert.True(t, r.matchesInvoice(inv))

	whole := rate("0.15")
	r, err = ResolveRates(inv, settings, RateChoice{Invoice: &whole, Items: map[int]Fraction{2: rate("0.03")}}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"0.15 invoice", "0.03 item"}, ratesOf(r), "an item choice beats the invoice choice, which beats the rules")

	_, err = ResolveRates(inv, settings, RateChoice{Items: map[int]Fraction{3: rate("0.12")}}, nil)
	assert.ErrorContains(t, err, "invoice FV/2026/09/001 has no item 3 (items are numbered 1 to 2)")
}

func TestResolveRates_RuleConflict(t *testing.T) {
	inv := validInvoice(t)
	settings := Settings{RyczaltRate: rate("0.12"), RateRules: []RateRule{
		{ID: "a", NameContains: "consult", Rate: rate("0.085")},
		{ID: "b", NameContains: "consulting", Rate: rate("0.15")},
	}}
	_, err := ResolveRates(inv, settings, RateChoice{}, nil)
	assert.ErrorContains(t, err, "matches rate rules with different rates (a, b); give its rate with --item-rate 2=<rate> or --rate")

	whole := rate("0.12")
	_, err = ResolveRates(inv, settings, RateChoice{Invoice: &whole}, nil)
	assert.NoError(t, err, "items that do not reach the rules cannot conflict")
	_, err = ResolveRates(inv, settings, RateChoice{Items: map[int]Fraction{2: rate("0.12")}}, nil)
	assert.NoError(t, err)
}

func TestResolveRates_KeepsPinsOfUnchangedItems(t *testing.T) {
	inv := validInvoice(t)
	settings := Settings{RyczaltRate: rate("0.12")}
	previous, err := ResolveRates(inv, settings, RateChoice{Items: map[int]Fraction{2: rate("0.085")}}, nil)
	require.NoError(t, err)

	// the replacement swaps the items and changes the first one's price
	inv.Items[0], inv.Items[1] = inv.Items[1], inv.Items[0]
	inv.Items[1].NetPrice = NewMoney(dec("4100.00"))
	r, err := ResolveRates(inv, settings, RateChoice{}, &previous)
	require.NoError(t, err)
	assert.Equal(t, []string{"0.085 item", "0.12 default"}, ratesOf(r), "the pin follows its unchanged item")

	inv.Items[0].NetPrice = NewMoney(dec("450"))
	r, err = ResolveRates(inv, settings, RateChoice{}, &previous)
	require.NoError(t, err)
	assert.Equal(t, []string{"0.12 default", "0.12 default"}, ratesOf(r), "a changed item loses its pin")
}

func TestSaleRates_Validate(t *testing.T) {
	r := SaleRates{Schema: SchemaSaleRates, Items: []ItemRate{
		{Item: 2, Name: "x", Rate: rate("0.2"), Source: "manual"},
	}}
	text := joinProblems(r.Validate())
	assert.Contains(t, text, "invoice is required")
	assert.Contains(t, text, "items must be numbered 1, 2, … in order; found 2 at position 1")
	assert.Contains(t, text, "item 2: rate 0.2 is not a supported ryczałt rate")
	assert.Contains(t, text, `item 2: source "manual" must be default, invoice, item or rule:<id>`)
}

const validRatesJSON = `{"schema":"sale-rates/v1","invoice":"FV/2026/09/001","items":[
 {"item":1,"name":"Software development","quantity":"1","net_price":"4000.00","rate":"0.12","source":"default"},
 {"item":2,"name":"Consulting","quantity":"2.5","net_price":"400","rate":"0.085","source":"item"}]}`

func TestLoadInputs_SaleRates(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/sales/2026/FV-2026-09-001.rates.json"] = &fstest.MapFile{Data: []byte(validRatesJSON)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.NotNil(t, in.Sales[0].Rates)
	assert.Equal(t, "0.085", in.Sales[0].Rates.Items[1].Rate.String())

	l := Replay(in, nil, nil)
	assert.Equal(t, "0.085", l.itemRates(l.Sales[0])[1].Rate.String())

	// the invoice was replaced by hand with another price
	fsys["inputs/sales/2026/FV-2026-09-001.rates.json"] = &fstest.MapFile{Data: []byte(
		`{"schema":"sale-rates/v1","invoice":"FV/2026/09/001","items":[{"item":1,"name":"Software development","quantity":"1","net_price":"4100.00","rate":"0.12","source":"default"},{"item":2,"name":"Consulting","quantity":"2.5","net_price":"400","rate":"0.085","source":"item"}]}`)}
	in, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	assert.Contains(t, joinProblems(probs), "the rates do not match the items of invoice FV/2026/09/001 (run: aga books set-rate)")
	assert.Nil(t, in.Sales[0].Rates)

	delete(fsys, "inputs/sales/2026/FV-2026-09-001.json")
	delete(fsys, "inputs/sales/2026/FV-2026-09-001.meta.json")
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	assert.Contains(t, joinProblems(probs), "rates without an invoice")
}

func TestItemRates_LegacySale(t *testing.T) {
	in := testInputs(t)
	l := Replay(in, nil, nil)
	rates := l.itemRates(l.Sales[0])
	require.Len(t, rates, len(l.Sales[0].Invoice.Items))
	assert.Equal(t, "0.12", rates[0].Rate.String(), "an open month follows the settings")
	assert.Equal(t, RateSourceDefault, rates[0].Source)

	// September was filed at 12%; then the settings rate changed to 8.5%
	frozen := []RegisterEntry{{LP: 1, EntryDate: mustDate("2026-10-06"), RevenueDate: mustDate("2026-09-30"), Document: "FV/2026/09/001", Rate: rate("0.12"), Amount: NewMoney(dec("21014.50"))}}
	in.Settings.RyczaltRate = rate("0.085")
	l = Replay(in, nil, []Closed{{Month: september, Register: frozen}})
	assert.Equal(t, "0.12", l.itemRates(l.Sales[0])[0].Rate.String(), "a closed month keeps its filed rate")

	l = Replay(in, nil, nil)
	assert.Equal(t, "0.085", l.itemRates(l.Sales[0])[0].Rate.String())
}

func TestRateSourceName(t *testing.T) {
	assert.Equal(t, []string{"default", "invoice", "item", "rule:rental"}, []string{RateSourceName(RateSourceDefault),
		RateSourceName(RateSourceInvoice), RateSourceName(RateSourceItem), RateSourceName("rule:rental")})
	setLang(t, i18n.PL)
	assert.Equal(t, []string{"domyślnie", "faktura", "pozycja", "reguła:rental"}, []string{RateSourceName(RateSourceDefault),
		RateSourceName(RateSourceInvoice), RateSourceName(RateSourceItem), RateSourceName("rule:rental")})
}

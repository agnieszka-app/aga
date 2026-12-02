package invoices

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// usClient is a client outside the EU, invoiced in USD
func usClient(taxID string) Client {
	return Client{Schema: SchemaClient, ID: "example-inc", Name: "Example Inc.", Country: "US", TaxID: taxID, Currency: "USD",
		Address: fa3.Address{Line1: "1 Market Street"}, Items: []books.InvoiceItem{{Name: "Services",
			Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: books.NewMoney(decimal.NewFromInt(9000))}}}
}

func clientMessages(c Client) string {
	var out []string
	for _, p := range c.Validate() {
		out = append(out, p.Message)
	}
	return strings.Join(out, "\n")
}

func TestClient_OutsideTheEU(t *testing.T) {
	for name, c := range map[string]Client{
		"US with a tax ID": usClient("12-3456789"),
		"US without one":   usClient(""),
	} {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, clientMessages(c))
			d := sampleDraft(sampleProfile, c)
			assert.Equal(t, "USD", d.Currency, "the sample draft is in the client's currency")
			assert.Equal(t, books.NPI, d.NPKind())
		})
	}
	uk := usClient("GB123456789")
	uk.Country, uk.Currency = "GB", "GBP"
	assert.Empty(t, clientMessages(uk))
	ch := usClient("CHE-123.456.789 MWST")
	ch.Country, ch.Currency = "CH", "CHF"
	assert.Empty(t, clientMessages(ch))
	assert.Equal(t, "CHE-123.456.789 MWST", ch.Identifier())

	us := usClient("")
	us.VATID = "US123"
	assert.Contains(t, clientMessages(us), "a buyer outside the EU has buyer.tax_id")
	us = usClient("")
	us.Currency = "XDR"
	assert.Contains(t, clientMessages(us), "special drawing right")
	pl := Client{Schema: SchemaClient, ID: "acme", Name: "ACME", Country: "PL", NIP: "5260250274", Currency: "USD", TaxID: "1",
		Address: fa3.Address{Line1: "ul. Prosta 1"}, Items: []books.InvoiceItem{{Name: "Usługi", VATRate: "23",
			Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: books.NewMoney(decimal.NewFromInt(1))}}}
	msgs := clientMessages(pl)
	assert.Contains(t, msgs, "vat_in_pln is required on a Polish client in USD: true when the VAT of its invoices is payable in PLN, false when in USD", "plan 3b")
	assert.Contains(t, msgs, "tax_id is for a client outside the EU")
}

// the invoices of a client are found by its buyer: a client with a tax ID
// and a sale of it issued elsewhere without one (BrakID), booked, by name
// and country; a GB sale with a vat_id and a client with its number as a
// tax ID; two US buyers without a tax ID kept apart
func TestForClient_ByTheBuyer(t *testing.T) {
	c := usClient("12-3456789")
	sale := func(b books.Buyer) Existing {
		return Existing{Number: "FV/b", Buyer: b.Ref(), ServicePeriod: period(t, "2026-09")}
	}
	assert.True(t, forClient(sale(books.Buyer{Name: "Example, Inc.", Country: "US"}), c), "a sale without the buyer's number")
	assert.True(t, forClient(sale(books.Buyer{Name: "Example Incorporated", Country: "US", TaxID: "12-3456789"}), c), "one number")
	assert.False(t, forClient(sale(books.Buyer{Name: "Other Inc.", Country: "US"}), c))
	assert.False(t, forClient(sale(books.Buyer{Name: "Example Inc.", Country: "CA", TaxID: "12-3456789"}), c), "another country")

	gb := Client{ID: "example-ltd", Name: "Example Ltd", Country: "GB", TaxID: "123"}
	assert.True(t, forClient(sale(books.Buyer{Name: "Example Ltd", Country: "GB", VATID: "GB123"}), gb))

	first, ok := DueMonth(c, []Existing{sale(books.Buyer{Name: "Example Inc", Country: "US"})}, books.NewDate(2026, 10, 25))
	require.True(t, ok)
	assert.False(t, first.First, "the booked sale counts: October is due, not a first invoice")
	assert.Equal(t, "2026-10", first.Month.String())

	// a fetch record kept before the books knew the buyer's country: its
	// identifier, as before
	assert.True(t, forClient(Existing{Number: "INF/1", BuyerTaxID: "12-3456789"}, c))
	assert.False(t, forClient(Existing{Number: "INF/1"}, c), "neither a country nor an identifier")

	a, b := usClient(""), usClient("")
	b.ID, b.Name = "other-inc", "Other Inc."
	assert.Equal(t, "example-inc", matchClient([]Client{a, b}, fa3.Buyer{Name: "Example Inc.", Country: "US"}))
	assert.Equal(t, "other-inc", matchClient([]Client{a, b}, fa3.Buyer{Name: "OTHER INC", Country: "US"}))
	twin := a
	twin.ID = "example-inc-2"
	assert.Empty(t, matchClient([]Client{a, twin}, fa3.Buyer{Name: "Example Inc.", Country: "US"}), "two clients are the buyer: none")
}

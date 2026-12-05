package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func polishClient(id, nip string) Client {
	return Client{Schema: SchemaClient, ID: id, Name: "ACME", Country: "PL", NIP: nip, Currency: "PLN",
		Address: fa3.Address{Line1: "ul. Prosta 1", Line2: "00-001 Warszawa"},
		Items:   []books.InvoiceItem{{Name: "Usługi", Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: books.NewMoney(decimal.NewFromInt(100)), VATRate: "23"}}}
}

// a Polish client is matched by its NIP: with two of them an empty VAT ID
// must not match either
func TestMatchClient_ByNIP(t *testing.T) {
	clients := []Client{polishClient("acme", "5260250274"), polishClient("nowak", "1111111111"), sampleClient}
	assert.Equal(t, "nowak", matchClient(clients, fa3.Buyer{Country: "PL", NIP: "1111111111"}))
	assert.Empty(t, matchClient(clients, fa3.Buyer{Country: "PL", NIP: "5555555555"}), "no client has it")
	assert.Equal(t, "sample", matchClient(clients, fa3.Buyer{Country: "LT", VATID: "LT123456789"}))
	assert.Empty(t, matchClient(clients, fa3.Buyer{Country: "DE"}), "a buyer without a tax ID matches none")
}

func TestClient_PolishValidate(t *testing.T) {
	c := polishClient("acme", "5260250274")
	assert.Empty(t, c.Validate())
	assert.True(t, c.Polish())
	assert.Equal(t, "5260250274", c.Identifier())
	assert.Equal(t, "PLN", c.CurrencyOf())
	tests := map[string]struct {
		edit func(*Client)
		want string
	}{
		"eur":        {func(c *Client) { c.Currency = "EUR" }, "vat_in_pln is required on a Polish client in EUR: true when the VAT of its invoices is payable in PLN, false when in EUR"},
		"no rate":    {func(c *Client) { c.Items[0].VATRate = "" }, `items[0].vat_rate "": an item of a Polish client carries 23, 8 or 5`},
		"vat id":     {func(c *Client) { c.VATID = "PL5260250274" }, "vat_id is for a client outside Poland"},
		"bad nip":    {func(c *Client) { c.NIP = "5260250275" }, "nip:"},
		"not PL":     {func(c *Client) { c.Country = "DE" }, `country "DE": a client with a NIP is seated in Poland (PL)`},
		"white list": {func(c *Client) { c.WhiteList = &ClientWhiteList{Status: "czynny"} }, `white_list.status "czynny"`},
		"no address": {func(c *Client) { c.Address = fa3.Address{} }, "address.line1 is required"},
		"zero price": {func(c *Client) { c.Items[0].NetPrice = books.NewMoney(decimal.Zero) }, "items[0] needs a name, a positive quantity and a positive net price"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c := polishClient("acme", "5260250274")
			c.Items = append([]books.InvoiceItem(nil), c.Items...)
			tt.edit(&c)
			var texts []string
			for _, p := range c.Validate() {
				texts = append(texts, p.Message)
			}
			assert.Contains(t, joinTexts(texts), tt.want)
		})
	}
	// a client outside Poland in any currency FA(3) knows (NBP's table A is
	// asked when it is added); XDR is none
	eu := sampleClient
	eu.Currency = "USD"
	assert.Empty(t, eu.Validate())
	eu.Currency = "XDR"
	var texts []string
	for _, p := range eu.Validate() {
		texts = append(texts, p.Message)
	}
	assert.Contains(t, joinTexts(texts), "currency XDR is the IMF's special drawing right")
}

func joinTexts(texts []string) string {
	out := ""
	for _, t := range texts {
		out += t + "\n"
	}
	return out
}

// every client that is the buyer, for a command that names them all
func TestMatchClients(t *testing.T) {
	twin := polishClient("acme-2", "5260250274")
	clients := []Client{polishClient("acme", "5260250274"), polishClient("nowak", "1111111111"), twin}
	assert.Empty(t, MatchClients(clients, fa3.Buyer{Country: "PL", NIP: "5555555555"}))
	assert.Equal(t, []string{"nowak"}, MatchClients(clients, fa3.Buyer{Country: "PL", NIP: "1111111111"}))
	assert.Equal(t, []string{"acme", "acme-2"}, MatchClients(clients, fa3.Buyer{Country: "PL", NIP: "5260250274"}))
	assert.Empty(t, matchClient(clients, fa3.Buyer{Country: "PL", NIP: "5260250274"}), "two clients: none is the one")
}

package cmd

import (
	"context"
	"errors"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runClientAddTable runs invoice client add asking table for NBP's table A
func runClientAddTable(t *testing.T, r *repo.Repo, table tableA, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceClientAddOptions{table: table}
	o.visit(parseOpts(t, o, args...))
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), errOut.String(), err
}

func runClientSetTable(t *testing.T, r *repo.Repo, table tableA, id string, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceClientSetOptions{id: id, table: table}
	o.visit(parseOpts(t, o, args...))
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), errOut.String(), err
}

var usClient = []string{"--name", "Example Inc.", "--country", "us", "--tax-id", "12-3456789", "--currency", "usd",
	"--address-line1", "1 Market Street", "--address-line2", "San Francisco, CA 94105",
	"--item-name", "Software development services", "--item-price", "9000"}

func TestInvoiceClientAdd_OutsideTheEU(t *testing.T) {
	r := setupBooks(t)
	out, errOut, err := runClientAddTable(t, r, fakeTableA(nil), usClient...)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, out, "Tax ID:       12-3456789\n")
	assert.Contains(t, out, "Currency:     USD\n")
	assert.Contains(t, out, "Software development services: 1 × 9000.00 USD")
	c, err := invoices.LoadClient(r.FS(), "example-inc")
	require.NoError(t, err)
	assert.Equal(t, "US USD 12-3456789", c.Country+" "+c.Currency+" "+c.TaxID)
	assert.Empty(t, c.VATID)
	assert.Contains(t, runClientList(t, r, formatCSV), "example-inc,Example Inc.,12-3456789,")

	// without a tax ID; in GBP; in CHF, whose table A lookup fails: a warning
	_, _, err = runClientAddTable(t, r, fakeTableA(nil), "--name", "Example Corp", "--country", "US", "--currency", "USD",
		"--address-line1", "2 Market Street", "--item-name", "Support", "--item-price", "100")
	require.NoError(t, err)
	_, _, err = runClientAddTable(t, r, fakeTableA(nil), "--name", "Example Ltd", "--country", "GB", "--tax-id", "GB123456789", "--currency", "GBP",
		"--address-line1", "1 High Street, London", "--item-name", "Support", "--item-price", "100")
	require.NoError(t, err)
	_, errOut, err = runClientAddTable(t, r, fakeTableA(errors.New("timeout")), "--name", "Beispiel AG", "--country", "CH",
		"--tax-id", "CHE-123.456.789 MWST", "--currency", "CHF", "--address-line1", "Bahnhofstrasse 1, 8001 Zürich", "--item-name", "Support", "--item-price", "100")
	require.NoError(t, err)
	assert.Contains(t, errOut, "aga could not ask NBP whether it publishes CHF in table A (timeout)")
	ch, err := invoices.LoadClient(r.FS(), "beispiel-ag")
	require.NoError(t, err)
	assert.Equal(t, "CHE-123.456.789 MWST", ch.TaxID)

	// a currency changes; EUR is written as none
	_, _, err = runClientSetTable(t, r, fakeTableA(nil), "example-corp", "--currency", "cad")
	require.NoError(t, err)
	c, err = invoices.LoadClient(r.FS(), "example-corp")
	require.NoError(t, err)
	assert.Equal(t, "CAD", c.Currency)
	_, _, err = runClientSetTable(t, r, fakeTableA(nil), "example-corp", "--currency", "EUR")
	require.NoError(t, err)
	c, err = invoices.LoadClient(r.FS(), "example-corp")
	require.NoError(t, err)
	assert.Empty(t, c.Currency)
}

func TestInvoiceClientAdd_OutsideTheEURefusals(t *testing.T) {
	r := setupBooks(t)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"a currency NBP does not publish", []string{"--currency", "BGN"}, "currency BGN is not in NBP's table A"},
		{"XDR", []string{"--currency", "XDR"}, "special drawing right"},
		{"a VAT ID outside the EU", []string{"--vat-id", "US123", "--country", "US", "--tax-id", ""}, "a buyer outside the EU has buyer.tax_id"},
		{"two numbers", []string{"--vat-id", "LT123456789"}, "a buyer has one number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := runClientAddTable(t, r, fakeTableA(nil), append(append([]string{}, usClient...), tt.args...)...)
			assert.ErrorContains(t, err, tt.want)
		})
	}
	assert.False(t, r.Exists(invoices.ClientPath("example-inc")))
}

// a Polish client in USD (plan 3b) says where its VAT is paid: without the
// choice --yes refuses it, with it the client is added; set to USD the same
func TestInvoiceClient_PolishInUSD(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))
	_, _, err := runClientAddTable(t, r, fakeTableA(nil), append([]string{"--nip", "5260250274", "--id", "acme", "--yes", "--currency", "USD"}, polishItem...)...)
	assert.ErrorContains(t, err, "a Polish client in USD needs --vat-in-pln (its VAT payable in PLN, to your PLN account) or --no-vat-in-pln (all of it in USD)")
	_, _, err = runClientAddTable(t, r, fakeTableA(nil), append([]string{"--nip", "5260250274", "--id", "acme", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	_, _, err = runClientSetTable(t, r, fakeTableA(nil), "acme", "--currency", "USD")
	assert.ErrorContains(t, err, "a Polish client in USD needs --vat-in-pln")
	_, _, err = runClientSetTable(t, r, fakeTableA(nil), "acme", "--currency", "USD", "--no-vat-in-pln")
	require.NoError(t, err)
	_, _, err = runClientSetTable(t, r, fakeTableA(nil), "acme", "--tax-id", "123")
	assert.ErrorContains(t, err, "client acme is a Polish business, known by its NIP")
}

// setup from an np I invoice in USD: the profile's account is USD's, the
// client has the currency and the tax ID
func TestInvoiceSetup_FromAnNPIInvoiceInUSD(t *testing.T) {
	r := newTestBooks(t)
	o := &invoiceSetupOptions{table: fakeTableA(nil)}
	cmd := parseOpts(t, o, "--from", "../internal/fa3/testdata/np-i-usd.xml")
	require.NoError(t, o.parse(cmd))
	s, out, _ := testStreams("")
	require.NoError(t, o.run(context.Background(), r, s))
	assert.Contains(t, out.String(), "\nClient example-inc: Example Inc., 12-3456789\n")

	p, err := invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Empty(t, p.Payment.BankAccount, "no EUR account")
	acc, ok := p.Payment.AccountFor("USD")
	require.True(t, ok)
	assert.Equal(t, "PL61109010140000071219812874", acc.BankAccount)
	c, err := invoices.LoadClient(r.FS(), "example-inc")
	require.NoError(t, err)
	assert.Equal(t, "US USD 12-3456789", c.Country+" "+c.Currency+" "+c.TaxID)
}

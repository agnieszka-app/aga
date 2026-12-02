package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/whitelist/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// polishEntries puts the tests' Polish buyers into the fake white list
func polishEntries(f *fake.Server) {
	f.Add("5260250274", fake.Entry{Name: "ACME SPÓŁKA Z OGRANICZONĄ ODPOWIEDZIALNOŚCIĄ", Status: fake.Active, ResidenceAddress: "ŚWIĘTOKRZYSKA 12, 00-916 WARSZAWA"})
	f.Add("1111111111", fake.Entry{Name: "JAN NOWAK", Status: fake.Exempt, WorkingAddress: "UL. DŁUGA 1, 31-147 KRAKÓW"})
	f.Add("1234563218", fake.Entry{Name: "FOREIGN CO", Status: fake.Active, ResidenceAddress: "RUA AUGUSTA 1, 1000-205 LISBOA"})
	f.Add("7251801126", fake.Entry{Name: "NO ADDRESS", Status: fake.Active})
}

func runClientAddStreams(t *testing.T, r *repo.Repo, stdin string, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceClientAddOptions{}
	o.visit(parseOpts(t, o, args...))
	s, out, errOut := testStreams(stdin)
	err := o.run(context.Background(), r, s)
	return out.String(), errOut.String(), err
}

var polishItem = []string{"--item-name", "Usługi programistyczne", "--item-price", "12000", "--item-vat-rate", "23"}

func TestInvoiceClientAdd_NIP(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))

	out, _, err := runClientAddStreams(t, r, "", append([]string{"--nip", "526-025-02-74", "--id", "acme", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	assert.Contains(t, out, "NIP:          5260250274\n")
	assert.Contains(t, out, "White list:   active on 2026-10-06 (request fake-")
	assert.Contains(t, out, "Usługi programistyczne: 1 × 12000.00 PLN + 23% VAT")
	c, err := invoices.LoadClient(r.FS(), "acme")
	require.NoError(t, err)
	assert.Equal(t, "ACME SPÓŁKA Z OGRANICZONĄ ODPOWIEDZIALNOŚCIĄ", c.Name, "the register's name")
	assert.Equal(t, "ŚWIĘTOKRZYSKA 12 | 00-916 WARSZAWA", c.Address.Line1+" | "+c.Address.Line2)
	assert.Equal(t, "PL PLN 5260250274", c.Country+" "+c.Currency+" "+c.NIP)
	assert.Empty(t, c.VATID)
	require.NotNil(t, c.WhiteList)
	assert.Equal(t, "active 2026-10-06", c.WhiteList.Status+" "+c.WhiteList.ForDate.String())
	assert.NotEmpty(t, c.WhiteList.RequestID)
	data, err := os.ReadFile(filepath.Join(r.Dir(), invoices.ClientPath("acme")))
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"vat_id"`)

	// flags over the register; an exempt payer is added, its state shown
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "1111111111", "--name", "Jan Nowak IT", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	c, err = invoices.LoadClient(r.FS(), "jan-nowak-it")
	require.NoError(t, err)
	assert.Equal(t, "exempt", c.WhiteList.Status)
	assert.Equal(t, "UL. DŁUGA 1", c.Address.Line1)

	assert.Contains(t, runClientList(t, r, formatTable), "5260250274")
}

func TestInvoiceClientAdd_NIPConfirmation(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))
	before := head(t, r)
	out, _, err := runClientAddStreams(t, r, "n\n", append([]string{"--nip", "5260250274"}, polishItem...)...)
	assert.EqualError(t, err, "nothing added")
	assert.Contains(t, out, "Add this client? [y/N] ")
	assert.Equal(t, before, head(t, r))
	_, _, err = runClientAddStreams(t, r, "y\n", append([]string{"--nip", "5260250274"}, polishItem...)...)
	require.NoError(t, err)
}

// not on the list, or no answer: by hand with --name and --address-line1
func TestInvoiceClientAdd_NIPByHand(t *testing.T) {
	r := setupBooks(t)
	f := fakeWhiteList(t)
	byHand := []string{"--name", "ACME Sp. z o.o.", "--address-line1", "ul. Świętokrzyska 12", "--address-line2", "00-916 Warszawa", "--yes"}

	_, _, err := runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--yes"}, polishItem...)...)
	assert.ErrorContains(t, err, "NIP 5260250274 is not on the MF white list (wykaz podatników VAT) for 2026-10-06, where a business never registered for VAT is not; add it by hand with --name and --address-line1")
	_, _, err = runClientAddStreams(t, r, "", append(append([]string{"--nip", "5260250274", "--id", "acme"}, byHand...), polishItem...)...)
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "acme")
	require.NoError(t, err)
	assert.Equal(t, "not_found", c.WhiteList.Status)

	f.Limit()
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "1111111111", "--yes"}, polishItem...)...)
	assert.ErrorContains(t, err, "the MF white list did not answer about NIP 1111111111; add the client without it with --name and --address-line1")
	_, errOut, err := runClientAddStreams(t, r, "", append(append([]string{"--nip", "1111111111", "--id", "nowak"}, byHand...), polishItem...)...)
	require.NoError(t, err)
	assert.Contains(t, errOut, "the MF white list did not answer about NIP 1111111111")
	c, err = invoices.LoadClient(r.FS(), "nowak")
	require.NoError(t, err)
	assert.Equal(t, invoices.WhiteListNotChecked, c.WhiteList.Status)
}

// an address without a Polish postcode needs --seat PL: a foreign company
// with a Polish NIP is added by its EU VAT ID
func TestInvoiceClientAdd_Seat(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))
	_, _, err := runClientAddStreams(t, r, "", append([]string{"--nip", "1234563218", "--yes"}, polishItem...)...)
	assert.ErrorContains(t, err, `the address of NIP 1234563218, "RUA AUGUSTA 1, 1000-205 LISBOA", shows no Polish postcode: if the buyer is seated in Poland`, "a Portuguese postcode is no Polish one")
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "7251801126", "--name", "X", "--yes"}, polishItem...)...)
	assert.ErrorContains(t, err, `the address of NIP 7251801126, "", shows no Polish postcode`, "no address at all")
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "1234563218", "--seat", "PT", "--yes"}, polishItem...)...)
	assert.ErrorContains(t, err, "--seat takes PL")
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "1234563218", "--seat", "pl", "--yes"}, polishItem...)...)
	require.NoError(t, err, "the service is for its fixed establishment in Poland")
}

func TestInvoiceClientAdd_NIPRefusals(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))
	before := head(t, r)
	_, _, err := runClientAddStreams(t, r, "", append([]string{"--nip", "5260250275", "--yes"}, polishItem...)...)
	assert.ErrorContains(t, err, "is not a valid Polish NIP")
	_, _, err = runClientAddStreams(t, r, "", "--nip", "5260250274", "--item-name", "x", "--item-price", "1", "--yes")
	assert.ErrorContains(t, err, `items[0].vat_rate "": an item of a Polish client carries 23, 8 or 5`)
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--vat-id", "DE123456789", "--yes"}, polishItem...)...)
	assert.ErrorContains(t, err, "--nip is for a business seated in Poland, --vat-id for one seated in another EU country")
	_, _, err = runClientAddStreams(t, r, "", "--nip", "5260250274", "--item-name", "x", "--item-price", "1", "--item-vat-rate", "7", "--yes")
	assert.ErrorContains(t, err, `--item-vat-rate "7": a Polish client's item is at 23, 8 or 5`)
	_, _, err = runClientAddStreams(t, r, "", "--name", "Acme", "--vat-id", "DE123456789", "--address-line1", "x", "--item-name", "a", "--item-price", "1", "--item-vat-rate", "23")
	assert.ErrorContains(t, err, "items[0]: a Polish VAT rate or annex 15 is only for a Polish client")
	assert.Equal(t, before, head(t, r), "nothing committed")
}

func TestInvoiceClientSet_Polish(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))
	_, _, err := runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--id", "acme", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	_, err = runClientSet(t, r, "acme", "--item-vat-rate", "8", "--item-annex-15")
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "acme")
	require.NoError(t, err)
	assert.Equal(t, "8", c.Items[0].VATRate)
	assert.True(t, c.Items[0].Annex15)
	_, err = runClientSet(t, r, "acme", "--vat-id", "DE123456789")
	assert.ErrorContains(t, err, "client acme is a Polish business, known by its NIP")
	_, err = runClientSet(t, r, "acme", "--nip", "1111111111")
	assert.ErrorContains(t, err, "the NIP of a client does not change")
}

// polishInvoiceXML is the inFakt invoice made out to a Polish buyer in PLN at
// 23%, outside the books
func polishInvoiceXML(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(infaktXML)
	require.NoError(t, err)
	xml := string(data)
	for _, rep := range [][2]string{
		{"<tns:KodUE>LT</tns:KodUE><tns:NrVatUE>123456789012</tns:NrVatUE><tns:Nazwa>UAB Example</tns:Nazwa>", "<tns:NIP>5260250274</tns:NIP><tns:Nazwa>ACME Sp. z o.o.</tns:Nazwa>"},
		{"<tns:KodKraju>LT</tns:KodKraju><tns:AdresL1>Gedimino pr. 1, LT-01103 Vilnius</tns:AdresL1>", "<tns:KodKraju>PL</tns:KodKraju><tns:AdresL1>ul. Świętokrzyska 12, 00-916 Warszawa</tns:AdresL1>"},
		{"<tns:KodWaluty>EUR</tns:KodWaluty>", "<tns:KodWaluty>PLN</tns:KodWaluty>"},
		{"<tns:P_13_9>8000</tns:P_13_9><tns:P_15>8000</tns:P_15>", "<tns:P_13_1>8000</tns:P_13_1><tns:P_14_1>1840</tns:P_14_1><tns:P_15>9840</tns:P_15>"},
		{"<tns:P_18>1</tns:P_18>", "<tns:P_18>2</tns:P_18>"},
		{"<tns:P_12>np II</tns:P_12><tns:KursWaluty>4.3745</tns:KursWaluty>", "<tns:P_12>23</tns:P_12>"},
	} {
		require.Contains(t, xml, rep[0])
		xml = strings.Replace(xml, rep[0], rep[1], 1)
	}
	path := filepath.Join(t.TempDir(), "fv-acme.xml")
	require.NoError(t, os.WriteFile(path, []byte(xml), 0o600))
	return path
}

func TestInvoiceClientAdd_FromPolishInvoice(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))
	_, _, err := runClientAddStreams(t, r, "", "--from", polishInvoiceXML(t), "--id", "acme", "--yes")
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "acme")
	require.NoError(t, err)
	assert.Equal(t, "ACME Sp. z o.o.", c.Name, "the invoice's name, not the register's")
	assert.Equal(t, "5260250274 PLN active", c.NIP+" "+c.Currency+" "+c.WhiteList.Status)
	require.Len(t, c.Items, 1)
	assert.Equal(t, "23", c.Items[0].VATRate)
}

// setup from a PLN invoice to a Polish buyer: its account is the PLN one
func TestInvoiceSetup_FromPolishInvoice(t *testing.T) {
	r := newTestBooks(t)
	_, errOut, err := runInvoiceSetup(t, r, "--from", polishInvoiceXML(t), "--client-id", "acme")
	require.NoError(t, err)
	assert.NotContains(t, errOut, "art. 28b", "the np warning is not for a domestic source")
	p, err := invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Empty(t, p.Payment.BankAccount, "no account for EUR invoices")
	a, ok := p.Payment.AccountFor("PLN")
	require.True(t, ok)
	assert.Equal(t, "61109010140000071219812874", a.BankAccount)
	assert.Empty(t, p.Validate())
	c, err := invoices.LoadClient(r.FS(), "acme")
	require.NoError(t, err)
	assert.Equal(t, "PL 5260250274 PLN 23", c.Country+" "+c.NIP+" "+c.Currency+" "+c.Items[0].VATRate)
}

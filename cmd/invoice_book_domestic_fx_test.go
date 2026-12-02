package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eurElsewhereXML is fa3's MF-shaped Polish sale as another program writes
// it in EUR at 4.2567, as fa3's eurElsewhere makes it
func eurElsewhereXML(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "internal", "fa3", "testdata", "sale-domestic-mf-shape.xml"))
	require.NoError(t, err)
	xml := strings.Replace(string(data), "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>", 1)
	xml = strings.Replace(xml, "<P_14_1>368.00</P_14_1>", "<P_14_1>368.00</P_14_1>\n    <P_14_1W>1566.47</P_14_1W>", 1)
	return []byte(strings.ReplaceAll(xml, "<P_12>23</P_12>", "<P_12>23</P_12>\n      <KursWaluty>4.2567</KursWaluty>"))
}

func eurElsewhereBooks(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, "--from", "2026-01")
	f := withFakeKSeF(t, "prod")
	booksToday = func() books.Date { return books.NewDate(2026, 11, 10) }
	f.AddSale(fake.Sale{KSeFNumber: polishElsewhereKSeF, InvoiceNumber: "FV/2026/10/007", BuyerName: "ACME Sp. z o.o.", BuyerID: "5260250274",
		BuyerIDType: "Nip", Currency: "EUR", IssueDate: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Net: "1600.00", Gross: "1968.00", XML: eurElsewhereXML(t)})
	_, _, err := runFetch(t, r, "--from", "2026-11-01", "--to", "2026-11-10")
	require.NoError(t, err)
	return r
}

func bookedFXSale(t *testing.T, r *repo.Repo, number string) books.SaleInvoice {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	sale, ok := state.findSale(number)
	require.True(t, ok)
	return sale.Invoice
}

// a Polish sale in EUR issued elsewhere is booked with its rate and VAT in
// PLN; its term is the user's word, as its XML cannot say it
func TestInvoiceBook_PolishElsewhereInEUR(t *testing.T) {
	r := eurElsewhereBooks(t)
	out, err := runBook(t, r, "FV/2026/10/007", "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Payments: payable in EUR; each payment is its share of the net and the VAT (aga invoice book --vat-in-pln if its VAT is payable in PLN)")
	inv := bookedFXSale(t, r, "FV/2026/10/007")
	assert.Equal(t, "4.2567", inv.ExchangeRate.Text())
	assert.False(t, inv.VATPayableInPLN())

	r = eurElsewhereBooks(t)
	out, err = runBook(t, r, "FV/2026/10/007", "", "--yes", "--vat-in-pln")
	require.NoError(t, err)
	assert.Contains(t, out, "Payments: its VAT is payable in PLN, so its payments in EUR are net first")
	assert.True(t, bookedFXSale(t, r, "FV/2026/10/007").VATPayableInPLN())
}

func TestInvoiceBook_VATInPLNRefused(t *testing.T) {
	r, _ := polishElsewhereBooks(t, polishElsewhereXML(t))
	_, _, err := runFetch(t, r, "--from", "2026-11-01", "--to", "2026-11-10")
	require.NoError(t, err)
	_, err = runBook(t, r, "FV/2026/10/007", "", "--yes", "--vat-in-pln")
	assert.ErrorContains(t, err, "--vat-in-pln is for a Polish invoice in another currency than PLN; FV/2026/10/007 is not one")

	_, err = runImport(t, newTestBooks(t), "", writeInvoice(t, usdDomesticJSON()), "--yes", "--vat-in-pln")
	assert.ErrorContains(t, err, "a sale-invoice/v1 JSON says it itself (vat_in_pln)")
}

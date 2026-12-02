package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const polishElsewhereKSeF = "5555555555-20261102-5FDCC580000A-B7"

// polishElsewhereXML is fa3's fixture of a Polish sale in the shape of MF's
// samples, edited by edit
func polishElsewhereXML(t *testing.T, edits ...[2]string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "internal", "fa3", "testdata", "sale-domestic-mf-shape.xml"))
	require.NoError(t, err)
	xml := string(data)
	for _, e := range edits {
		require.Equal(t, 1, strings.Count(xml, e[0]), e[0])
		xml = strings.Replace(xml, e[0], e[1], 1)
	}
	return []byte(xml)
}

// polishElsewhereBooks are books with the fake KSeF holding a Polish sale
// issued in another program, FV/2026/10/007 for October, on 2026-11-10
func polishElsewhereBooks(t *testing.T, xml []byte, initArgs ...string) (*repo.Repo, *fake.Server) {
	t.Helper()
	r := newTestBooksWith(t, append([]string{"--from", "2026-01"}, initArgs...)...)
	f := withFakeKSeF(t, "prod")
	booksToday = func() books.Date { return books.NewDate(2026, 11, 10) }
	f.AddSale(fake.Sale{KSeFNumber: polishElsewhereKSeF, InvoiceNumber: "FV/2026/10/007", BuyerName: "ACME Sp. z o.o.", BuyerID: "5260250274",
		BuyerIDType: "Nip", Currency: "PLN", IssueDate: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Net: "1600.00", Gross: "1968.00", XML: xml})
	return r, f
}

func TestInvoiceBook_PolishElsewhere(t *testing.T) {
	r, _ := polishElsewhereBooks(t, polishElsewhereXML(t))
	out, _, err := runFetch(t, r, "--from", "2026-11-01", "--to", "2026-11-10")
	require.NoError(t, err)
	assert.Contains(t, out, "sale FV/2026/10/007 to ACME Sp. z o.o. (NIP 5260250274), 1968.00 PLN gross, issued elsewhere: book it with aga invoice book FV/2026/10/007")
	assert.Contains(t, runList(t, r), "1968.00 PLN", "invoice list gives the gross")

	out, err = runBook(t, r, "FV/2026/10/007", "", "--yes")
	require.NoError(t, err)
	for _, want := range []string{"ACME Sp. z o.o. (5260250274)", "1600.00 PLN, VAT 23% 368.00, gross 1968.00 PLN (VAT krajowy)",
		"Note: aga books every sale as a service", "Not in the books: Fa/Platnosc/Zaplacono"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "metoda kasowa", "accrual books, an invoice not marked")
	requireClean(t, r)
	requireVerified(t, r)

	state, err := loadBooks(r)
	require.NoError(t, err)
	v, _ := state.ledger.VAT(books.NewMonth(2026, 10))
	require.Len(t, v.Rows, 1)
	assert.True(t, v.Rows[0].Domestic())
	assert.Equal(t, "1600.00 368.00", v.Rows[0].K19.StringFixed(2)+" "+v.Rows[0].K20.StringFixed(2))
	assert.Contains(t, runNext(t), "FV/2026/10/007: 1968.00 PLN not paid yet")
}

// the cash method: the invoice not marked is warned of; aga next asks for the
// buyer's status, as no white list was asked at booking
func TestInvoiceBook_PolishElsewhereCash(t *testing.T) {
	r, _ := polishElsewhereBooks(t, polishElsewhereXML(t), "--vat-method", "cash")
	_, _, err := runFetch(t, r, "--from", "2026-11-01", "--to", "2026-11-10")
	require.NoError(t, err)
	out, err := runBook(t, r, "FV/2026/10/007", "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "the books' settings of 2026-10 are the cash method and the invoice is not marked metoda kasowa (P_16)")
	assert.Contains(t, runNext(t), "aga books buyer-status FV/2026/10/007")
	requireVerified(t, r)
}

// split payment, an annex 15 line: as printed, with the notes
func TestInvoiceBook_PolishElsewhereSplitPayment(t *testing.T) {
	xml := polishElsewhereXML(t, [2]string{"<P_18A>2</P_18A>", "<P_18A>1</P_18A>"},
		[2]string{"<P_12>23</P_12>\n    </FaWiersz>\n    <FaWiersz>\n      <NrWierszaFa>2</NrWierszaFa>", "<P_12>23</P_12>\n      <P_12_Zal_15>1</P_12_Zal_15>\n    </FaWiersz>\n    <FaWiersz>\n      <NrWierszaFa>2</NrWierszaFa>"})
	r, _ := polishElsewhereBooks(t, xml)
	_, _, err := runFetch(t, r, "--from", "2026-11-01", "--to", "2026-11-10")
	require.NoError(t, err)
	out, err := runBook(t, r, "FV/2026/10/007", "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Notes:     mechanizm podzielonej płatności")
	assert.Contains(t, out, "is not what its annex 15 lines and its gross call for", "below 15,000")
	assert.Contains(t, out, "a line is marked annex 15 (P_12_Zal_15), which lists mostly goods")
}

// a sale the books cannot hold: its lines say so, it is skipped, and its
// month's close says what the figures miss
func TestInvoiceBook_PolishElsewhereCannotBeHeld(t *testing.T) {
	xml := polishElsewhereXML(t, [2]string{"<KodKraju>PL</KodKraju>\n      <AdresL1>ul. Świętokrzyska", "<KodKraju>DE</KodKraju>\n      <AdresL1>ul. Świętokrzyska"})
	r, _ := polishElsewhereBooks(t, xml)
	out, _, err := runFetch(t, r, "--from", "2026-11-01", "--to", "2026-11-10")
	require.NoError(t, err)
	assert.Contains(t, out, "sale FV/2026/10/007 to ACME Sp. z o.o. (NIP 5260250274), net 1600.00 PLN, issued elsewhere, cannot be booked by aga from its XML")
	assert.Contains(t, out, "the books cannot hold this sale, so aga's JPK, PIT and JPK_EWP figures of its month will miss it")
	assert.NotContains(t, out, "books import", "the JSON route cannot hold it either")
	assert.Contains(t, runList(t, r), `aga invoice skip FV/2026/10/007 --reason "…"`)
	var show strings.Builder
	require.NoError(t, showInvoice(r, "FV/2026/10/007", &show))
	assert.Contains(t, show.String(), "1600.00 PLN (net)")

	_, err = runBook(t, r, "FV/2026/10/007", "", "--yes")
	assert.ErrorContains(t, err, "the books cannot hold this sale")
	require.NoError(t, runSkip(t, r, "FV/2026/10/007", "--reason", "a German branch"))
	notes, err := skippedSaleNotes(r)
	require.NoError(t, err)
	assert.Equal(t, []string{"sale FV/2026/10/007 to ACME Sp. z o.o. is skipped, as the books cannot hold it: aga's JPK, PIT and JPK_EWP figures of 2026-10 miss it; file the month from other bookkeeping, or add the sale there by hand"},
		notes[books.NewMonth(2026, 10)])
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.KSeFSales, 1)
	assert.NotNil(t, recs.KSeFSales[0].Skip)
}

// exemptElsewhereXML is an invoice exempt under art. 113 as another program
// writes it, FV/2026/10/007 for October, its provision in its own words
func exemptElsewhereXML(t *testing.T) []byte {
	t.Helper()
	no := false
	d := fa3.Draft{
		Schema: fa3.SchemaDraft, Number: "FV/2026/10/007", IssueDate: books.NewDate(2026, 11, 2),
		ServicePeriod: books.Period{From: books.NewDate(2026, 10, 1), To: books.NewDate(2026, 10, 31)},
		Currency:      "PLN",
		Seller:        fa3.Seller{Name: "Jan Kowalski", NIP: "5555555555", Address: fa3.Address{Line1: "ul. Prosta 1", Line2: "00-001 Warszawa"}},
		Buyer:         fa3.Buyer{Name: "ACME Sp. z o.o.", Country: "PL", NIP: "5260250274", Address: fa3.Address{Line1: "ul. Świętokrzyska 12", Line2: "00-916 Warszawa"}},
		Items:         []books.InvoiceItem{{Name: "Usługi", Quantity: books.NewFraction(decimal.NewFromInt(1)), Unit: "usł.", NetPrice: books.NewMoney(decimal.RequireFromString("1600.00"))}},
		VATTreatment:  books.VATExempt, CashAccounting: &no,
		Payment: fa3.Payment{DueDate: books.NewDate(2026, 11, 16), BankAccount: "PL27114020040000300201355387"},
	}
	xml, err := fa3.Build(d, time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), "inFakt")
	require.NoError(t, err)
	return []byte(strings.Replace(string(xml), "<P_19A>art. 113 ust. 1 ustawy o VAT</P_19A>", "<P_19A>Art. 113 ust. 1 ustawy o podatku od towarów i usług</P_19A>", 1))
}

// an exempt sale issued elsewhere books on a day of the exemption, with no
// JPK row, and on an active day the books say what is wrong
func TestInvoiceBook_ExemptElsewhere(t *testing.T) {
	book := func(t *testing.T, initArgs ...string) (*repo.Repo, string) {
		r, _ := polishElsewhereBooks(t, exemptElsewhereXML(t), initArgs...)
		_, _, err := runFetch(t, r, "--from", "2026-11-01", "--to", "2026-11-10")
		require.NoError(t, err)
		out, err := runBook(t, r, "FV/2026/10/007", "", "--yes")
		require.NoError(t, err)
		return r, out
	}
	r, out := book(t, "--vat-status", "exempt", "--no-excluded-services")
	assert.Contains(t, out, "1600.00 PLN (zwolnienie z VAT, art. 113)")
	assert.Contains(t, out, "Limit:     238400.00 PLN left in 2026 once it is booked (art. 113; aga books vat-limit)")
	requireVerified(t, r)
	state, err := loadBooks(r)
	require.NoError(t, err)
	v, _ := state.ledger.VAT(books.NewMonth(2026, 10))
	assert.True(t, v.Exempt)
	assert.Empty(t, v.Rows)

	r, _ = book(t)
	state, err = loadBooks(r)
	require.NoError(t, err)
	assert.Contains(t, problemsText(state.ledger.Problems), "exempt under art. 113, but 2026-10-31, the day its services end, is not a day of the exemption (active: no VAT status is recorded)")
}

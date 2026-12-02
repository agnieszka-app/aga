package cmd

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const npIKSeF = "5555555555-20261005-5FDCC580000B-B5"

func npISaleXML(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../internal/fa3/testdata/" + name + ".xml")
	require.NoError(t, err)
	return data
}

// a sale issued elsewhere to a US buyer in USD, np I: fetched, its record
// keeping the buyer's country and number from the XML, booked as np I
func TestInvoiceFetch_NPISale(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.AddSale(fake.Sale{KSeFNumber: npIKSeF, InvoiceNumber: "002/092026/1", BuyerName: "Example Inc.", BuyerID: "12-3456789", BuyerIDType: "Other",
		Currency: "USD", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "8000.00", Gross: "8000.00", XML: npISaleXML(t, "sale-np-i-usd")})
	out, _, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "sale 002/092026/1 to Example Inc. (12-3456789), 8000.00 USD, np I, issued elsewhere: book it with aga invoice book 002/092026/1")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.Len(t, recs.KSeFSales, 1)
	k := recs.KSeFSales[0]
	assert.Equal(t, "US 12-3456789", k.Buyer.Country+" "+k.Buyer.Number)

	_, err = runBook(t, r, "002/092026/1", "", "--yes")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	var booked *books.Sale
	for i := range state.ledger.Sales {
		if state.ledger.Sales[i].Invoice.Number == "002/092026/1" {
			booked = &state.ledger.Sales[i]
		}
	}
	require.NotNil(t, booked)
	assert.Equal(t, books.NPI, booked.Invoice.NPKind())
	assert.Equal(t, "US 12-3456789 USD", booked.Invoice.Buyer.Country+" "+booked.Invoice.Buyer.TaxID+" "+booked.Invoice.Currency)
	requireClean(t, r)
}

// a sale issued elsewhere without the buyer's number, fetched and not yet
// booked, is its client's, by name and country: the client is not asked for
// a first invoice
func TestInvoiceFetch_NPISaleWithoutANumberFindsItsClient(t *testing.T) {
	r, f := issueBooks(t, "prod")
	_, _, err := runClientAddTable(t, r, fakeTableA(nil), "--name", "Example Inc.", "--country", "US", "--currency", "USD",
		"--address-line1", "1 Market Street", "--item-name", "Services", "--item-price", "8000")
	require.NoError(t, err)
	f.AddSale(fake.Sale{KSeFNumber: npIKSeF, InvoiceNumber: "003/092026/1", BuyerName: "Example Inc.", BuyerIDType: "None",
		Currency: "USD", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "8000.00", Gross: "8000.00", XML: npISaleXML(t, "sale-np-i-no-tax-id")})
	_, _, err = runFetch(t, r)
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "example-inc")
	require.NoError(t, err)
	due, ok := invoices.DueMonth(c, existingSales(recs, state.ledger, ""), books.NewDate(2026, 10, 6))
	assert.False(t, ok && due.First, "the fetched sale is the client's: no first invoice")
}

// a record made before the books kept the buyer's country learns it from its
// XML at the next fetch
func TestInvoiceFetch_OlderRecordLearnsItsBuyer(t *testing.T) {
	r, f := issueBooks(t, "prod")
	f.AddSale(fake.Sale{KSeFNumber: npIKSeF, InvoiceNumber: "002/092026/1", BuyerName: "Example Inc.", BuyerID: "12-3456789", BuyerIDType: "Other",
		Currency: "USD", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Net: "8000.00", Gross: "8000.00", XML: npISaleXML(t, "sale-np-i-usd")})
	_, _, err := runFetch(t, r)
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	k := recs.KSeFSales[0]
	k.Buyer.Country, k.Buyer.Number = "", ""
	require.NoError(t, writeRecord(r, k.Path(), k))
	_, err = r.Commit(context.Background(), "test: a record of before")
	require.NoError(t, err)

	out, _, err := runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice 002/092026/1: aga recorded its buyer's country and number from its XML")
	recs, err = invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	assert.Equal(t, "US 12-3456789", recs.KSeFSales[0].Buyer.Country+" "+recs.KSeFSales[0].Buyer.Number)
	requireClean(t, r)
}

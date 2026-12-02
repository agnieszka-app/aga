package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listBooks hold one invoice in each common state: a draft, an issued and
// booked invoice, a sale imported from its PDF, a fetched purchase and a sale
// issued elsewhere
func listBooks(t *testing.T) *repo.Repo {
	t.Helper()
	r, f := issueBooks(t, "prod")
	_, err := runNew(t, r, "--client", "uab-example", "--again")
	require.NoError(t, err)
	_, _, err = runIssue(t, r, "", "--yes")
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/009", "2026-09-30", "1500.00")), "--yes", "--ksef-number", "5555555555-20261001-0A1B2C3D4E5F-09")
	require.NoError(t, err)
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))
	seedElsewhereSale(t, f)
	_, _, err = runFetch(t, r)
	require.NoError(t, err)
	return r
}

func runList(t *testing.T, r *repo.Repo, args ...string) string {
	t.Helper()
	o := &invoiceListOptions{}
	parseOpts(t, o, args...)
	require.NoError(t, o.parse())
	s, out, _ := testStreams("")
	require.NoError(t, o.run(r, s))
	return out.String()
}

func listJSON(t *testing.T, r *repo.Repo, args ...string) map[string]invoiceRow {
	t.Helper()
	var rows []invoiceRow
	require.NoError(t, json.Unmarshal([]byte(runList(t, r, append(args, "--format", "json")...)), &rows))
	byKey := map[string]invoiceRow{}
	for _, row := range rows {
		byKey[row.key()] = row
	}
	return byKey
}

func TestInvoiceList(t *testing.T) {
	r := listBooks(t)
	rows := listJSON(t, r)
	require.Len(t, rows, 5)

	assert.Equal(t, invoices.StateDraft, rows["FV/2026/10/002"].State)
	assert.Equal(t, "aga invoice issue FV/2026/10/002", rows["FV/2026/10/002"].Next)

	issuedRow := rows["FV/2026/10/001"]
	assert.Equal(t, invoices.StateOutstanding, issuedRow.State)
	assert.NotEmpty(t, issuedRow.KSeFNumber)
	assert.Equal(t, "aga books pay FV/2026/10/001 --date YYYY-MM-DD --amount 8000.00", issuedRow.Next)
	require.NotNil(t, issuedRow.Outstanding)

	imported := rows["FV/2026/09/009"]
	assert.Equal(t, invoices.StateOutstanding, imported.State, "a parser import, from the books")
	assert.Equal(t, "5555555555-20261001-0A1B2C3D4E5F-09", imported.KSeFNumber)
	assert.Equal(t, "2026-09", imported.Period.String())

	elsewhere := rows["123/092026/5"]
	assert.Equal(t, invoices.StateInKSeF, elsewhere.State)
	assert.Equal(t, "aga invoice book 123/092026/5", elsewhere.Next)

	purchase := rows[purchaseID]
	assert.Equal(t, kindPurchase, purchase.Kind)
	assert.Equal(t, invoices.StateFetched, purchase.State)
	assert.Equal(t, "aga invoice book "+purchaseID, purchase.Next)
	assert.Equal(t, "977.99", purchase.Amount.StringFixed(2))

	table := runList(t, r)
	assert.Contains(t, table, "FV/2026/10/002")
	assert.Contains(t, table, "not paid yet (8000.00)")
	assert.Contains(t, table, "fetched, not booked")
	assert.Contains(t, table, "in KSeF, issued elsewhere")

	csv := runList(t, r, "--format", "csv")
	assert.Contains(t, csv, "Number,Counterparty,Issued,Amount,State,Next\n")
}

func TestInvoiceList_Filters(t *testing.T) {
	r := listBooks(t)
	assert.Len(t, listJSON(t, r, "--sales"), 4)
	assert.Len(t, listJSON(t, r, "--purchases"), 1)
	sept := listJSON(t, r, "--month", "2026-09")
	assert.Contains(t, sept, "FV/2026/09/009", "by its service month")
	assert.NotContains(t, sept, "FV/2026/10/001")
	assert.Len(t, listJSON(t, r, "--year", "2025"), 0)
	assert.Len(t, listJSON(t, r, "--year", "2026"), 5)

	// a paid invoice and a booked purchase wait for nothing
	pay := &booksPayOptions{}
	parseOpts(t, pay, "--date", "2026-10-14", "--amount", "1500")
	pay.invoice = "FV/2026/09/009"
	s, _, _ := testStreams("")
	require.NoError(t, pay.run(context.Background(), r, s))
	_, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	todo := listJSON(t, r, "--todo")
	assert.NotContains(t, todo, "FV/2026/09/009")
	assert.NotContains(t, todo, purchaseID)
	assert.Contains(t, todo, "FV/2026/10/002")
	assert.Equal(t, invoices.StatePaid, listJSON(t, r)["FV/2026/09/009"].State)
	assert.Equal(t, invoices.StateBooked, listJSON(t, r)[purchaseID].State)

	o := &invoiceListOptions{}
	parseOpts(t, o, "--month", "2026-13")
	assert.ErrorContains(t, o.parse(), "--month")
	o = &invoiceListOptions{}
	parseOpts(t, o, "--format", "xml")
	assert.Error(t, o.parse())
}

func TestInvoiceList_Empty(t *testing.T) {
	r := newTestBooks(t)
	assert.Equal(t, "No invoices.\n", runList(t, r))
	assert.Equal(t, "No invoice waits for you.\n", runList(t, r, "--todo"))
	assert.Equal(t, "[]\n", runList(t, r, "--format", "json"))
}

func TestInvoiceShow(t *testing.T) {
	r := listBooks(t)
	var out bytes.Buffer
	require.NoError(t, showInvoice(r, "FV/2026/10/001", &out))
	text := out.String()
	assert.Contains(t, text, "Sale:")
	assert.Contains(t, text, "FV/2026/10/001")
	assert.Contains(t, text, "State:")
	assert.Contains(t, text, "not paid yet")
	assert.Contains(t, text, "documents/sales/2026/FV-2026-10-001.xml")
	assert.Contains(t, text, "KSeF record:")
	assert.Contains(t, text, "Next:")

	out.Reset()
	require.NoError(t, showInvoice(r, purchaseKSeF, &out), "by its KSeF number")
	assert.Contains(t, out.String(), "Purchase:")
	assert.Contains(t, out.String(), "documents/purchases/2026/"+purchaseID+".xml")

	assert.ErrorContains(t, showInvoice(r, "FV/9", &out), "there is no invoice FV/9")
}

// a sale issued elsewhere whose XML fetch stored: booked with invoice book
// when aga reads it, else by the way its refusal leaves
func TestInvoiceList_FetchedSales(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	xml := infaktSale(t)
	storeFetchedSale(t, r, "001/092026/1", xml)
	row := listJSON(t, r)["001/092026/1"]
	assert.Equal(t, invoices.StateInKSeF, row.State)
	assert.Equal(t, "aga invoice book 001/092026/1", row.Next)

	tests := []struct {
		name, xml string
		state     invoices.State
		detail    string
		next      string
	}{
		{"a JPK marker", strings.Replace(xml, "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>", 1),
			invoices.StateCannotBook, "Fa/FaWiersz/GTU: it carries a JPK_V7M marker", "aga books import <invoice.json> --ksef-number " + infaktKSeF},
		{"a correction", strings.Replace(xml, "<tns:RodzajFaktury>VAT</tns:RodzajFaktury>", "<tns:RodzajFaktury>KOR</tns:RodzajFaktury>", 1),
			invoices.StateCannotBook, "corrections of invoices issued elsewhere are not in phase 1", `aga invoice skip 001/092026/1 --reason "…"`},
		{"written by aga", strings.Replace(xml, "<tns:SystemInfo>inFakt</tns:SystemInfo>", "<tns:SystemInfo>Agnieszka (aga) 1.0.0</tns:SystemInfo>", 1),
			invoices.StateInKSeF, "written by aga; its draft and send record are not in the books", "aga invoice book 001/092026/1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := issueBooks(t, "prod")
			storeFetchedSale(t, r, "001/092026/1", tt.xml)
			row := listJSON(t, r)["001/092026/1"]
			assert.Equal(t, tt.state, row.State)
			assert.Contains(t, row.Detail, tt.detail)
			assert.Equal(t, tt.next, row.Next)
		})
	}

	_, err := runBook(t, r, "001/092026/1", "", "--yes")
	require.NoError(t, err)
	row = listJSON(t, r)["001/092026/1"]
	assert.Equal(t, invoices.StateOutstanding, row.State, "shown from the books once booked")
}

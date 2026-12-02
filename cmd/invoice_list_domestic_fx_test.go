package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// invoice list and show of a Polish invoice in USD whose VAT is payable in
// PLN: the net still owed in USD and the VAT in PLN beside it, each payment
// with its currency, and paid once both are
func TestInvoiceList_VATPayableInPLN(t *testing.T) {
	r := newTestBooks(t)
	json := strings.Replace(usdDomesticJSON(), `"exchange_rate": "4.0000",`, `"exchange_rate": "4.0000", "vat_in_pln": true,`, 1)
	_, err := runImport(t, r, "", writeInvoice(t, json), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-05", "--amount", "400"))

	row := listJSON(t, r)["FV/2026/10/007"]
	require.NotNil(t, row.Outstanding)
	assert.Equal(t, "600.00", row.Outstanding.StringFixed(2), "the net still owed in USD")
	require.NotNil(t, row.OutstandingVATPLN)
	assert.Equal(t, "920.00", row.OutstandingVATPLN.StringFixed(2))
	assert.Contains(t, runList(t, r), "(600.00 + 920.00 PLN (VAT))")

	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-06", "--amount", "600"))
	row = listJSON(t, r)["FV/2026/10/007"]
	assert.Equal(t, "0.00", row.Outstanding.StringFixed(2))
	assert.Equal(t, "aga books pay FV/2026/10/007 --date YYYY-MM-DD --vat-pln 920.00", row.Next, "only the VAT in PLN is left")

	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-07", "--vat-pln", "920"))
	row = listJSON(t, r)["FV/2026/10/007"]
	assert.Equal(t, "paid", string(row.State))
	assert.Nil(t, row.OutstandingVATPLN)

	var out bytes.Buffer
	require.NoError(t, showInvoice(r, "FV/2026/10/007", &out))
	assert.Contains(t, out.String(), "2026-11-05 400.00 USD")
	assert.Contains(t, out.String(), "2026-11-07 920.00 PLN (VAT)")
}

// without the term a Polish invoice in USD is owed its gross in USD, its VAT
// in PLN counting for the share it pays
func TestInvoiceList_VATNotPayableInPLN(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, usdDomesticJSON()), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-05", "--amount", "1000"))
	row := listJSON(t, r)["FV/2026/10/007"]
	require.NotNil(t, row.Outstanding)
	assert.Equal(t, "230.00", row.Outstanding.StringFixed(2))
	assert.Nil(t, row.OutstandingVATPLN)

	require.NoError(t, runPay(t, r, "FV/2026/10/007", "--date", "2026-11-06", "--vat-pln", "920"))
	assert.Equal(t, "paid", string(listJSON(t, r)["FV/2026/10/007"].State), "the VAT in PLN paid the rest of the gross")
}

// a PLN sale lists as before
func TestInvoiceList_PLNSaleUnchanged(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/10/009", "2026-10-31", "2026-10-31", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)
	require.NoError(t, runPay(t, r, "FV/2026/10/009", "--date", "2026-11-05", "--amount", "1000"))
	row := listJSON(t, r)["FV/2026/10/009"]
	assert.Equal(t, "230.00", row.Outstanding.StringFixed(2))
	assert.Nil(t, row.OutstandingVATPLN)
	assert.Contains(t, runList(t, r), "(230.00)")
}

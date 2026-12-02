package ksef

import (
	"context"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetInvoices(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for i, d := range []time.Time{day(1, 1), day(4, 10), day(9, 30), day(10, 1)} {
		f.AddPurchase(fake.Purchase{KSeFNumber: "9876543210-" + d.Format("20060102") + "-0000000000AB-0" + string(rune('1'+i)),
			InvoiceNumber: "P/" + d.Format("01-02"), SellerNIP: "9876543210", SellerName: "Supplier Sp. z o.o.",
			Currency: "PLN", IssueDate: d, Net: "1000.00", VAT: "230.00", Gross: "1230.00"})
	}
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})

	got, err := api.GetInvoices(context.Background(), day(1, 1), day(9, 30))
	require.NoError(t, err)
	require.Len(t, got, 3, "the 1 October invoice is outside the range; both ends are included")
	assert.Equal(t, 3, f.Count("POST /invoices/query/metadata"), "273 days in windows of 100")

	inv := got[1]
	assert.Equal(t, "P/04-10", inv.InvoiceNumber)
	assert.Equal(t, day(4, 10), inv.IssueDate)
	assert.Equal(t, "9876543210", inv.SellerNIP)
	assert.Equal(t, "Supplier Sp. z o.o.", inv.SellerName)
	assert.Equal(t, testNIP, inv.BuyerNIP)
	assert.Equal(t, "1230", inv.GrossAmount.String())
	assert.Equal(t, "230", inv.VATAmount.String())
	assert.Equal(t, "PLN", inv.Currency)
	assert.Equal(t, "Vat", inv.InvoiceType)
	assert.Contains(t, inv.KSeFReferenceNumber, "9876543210-20260410-")

	_, err = api.GetInvoices(context.Background(), day(9, 30), day(1, 1))
	assert.ErrorContains(t, err, "the range ends (2026-01-01) before it starts (2026-09-30)")
}

package ksef

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func base64Hash(xml []byte) string {
	sum := sha256.Sum256(xml)
	return base64.StdEncoding.EncodeToString(sum[:])
}

func TestDownloadInvoice(t *testing.T) {
	f, api, j := newSendTest(t)
	ctx := context.Background()

	// an invoice aga sent
	xml := testXML("FV/2026/10/001")
	sub := NewSubmission(EnvTest, testNIP, "FV/2026/10/001", xml)
	require.NoError(t, api.Send(ctx, xml, sub, j, sendWait))
	got, err := api.DownloadInvoice(ctx, sub.KSeFNumber, base64Hash(xml))
	require.NoError(t, err)
	assert.Equal(t, xml, got, "the exact bytes")

	// a purchase another seller issued
	purchase := []byte("<Faktura>purchase</Faktura>")
	f.AddPurchase(fake.Purchase{KSeFNumber: "9876543210-20261005-0000000000AB-01", InvoiceNumber: "FV/10/1",
		SellerNIP: "9876543210", SellerName: "Supplier", Currency: "PLN", IssueDate: testNow, Net: "100.00", VAT: "23.00", Gross: "123.00", XML: purchase})
	got, err = api.DownloadInvoice(ctx, "9876543210-20261005-0000000000AB-01", base64Hash(purchase))
	require.NoError(t, err)
	assert.Equal(t, purchase, got)
	assert.Equal(t, 2, f.Downloads())
}

func TestDownloadInvoiceRefusals(t *testing.T) {
	f, api, _ := newSendTest(t)
	ctx := context.Background()
	xml := []byte("<Faktura>purchase</Faktura>")
	f.AddPurchase(fake.Purchase{KSeFNumber: "9876543210-20261005-0000000000AB-01", InvoiceNumber: "FV/10/1",
		SellerNIP: "9876543210", SellerName: "Supplier", Currency: "PLN", IssueDate: testNow, XML: xml})

	_, err := api.DownloadInvoice(ctx, "9876543210-20261005-0000000000AB-01", base64Hash([]byte("other")))
	assert.ErrorContains(t, err, "the XML KSeF gave for invoice 9876543210-20261005-0000000000AB-01 has SHA-256")

	_, err = api.DownloadInvoice(ctx, "9876543210-20261005-0000000000AB-01", "")
	assert.ErrorContains(t, err, "KSeF gave no hash")

	_, err = api.DownloadInvoice(ctx, "9876543210-20261005-0000000000FF-01", "x")
	require.Error(t, err)
	assert.Equal(t, 404, statusOf(err))
	assert.False(t, TooManyRequests(err))

	f.DownloadsBefore429 = f.Downloads() + 1 // one more, then 429
	_, err = api.DownloadInvoice(ctx, "9876543210-20261005-0000000000AB-01", base64Hash(xml))
	require.NoError(t, err)
	_, err = api.DownloadInvoice(ctx, "9876543210-20261005-0000000000AB-01", base64Hash(xml))
	require.Error(t, err)
	assert.True(t, TooManyRequests(err), "%v", err)
}

func TestInvoicesOfEitherSubject(t *testing.T) {
	f, api, j := newSendTest(t)
	ctx := context.Background()
	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	// purchases in two query windows: by the date KSeF assigned the number
	for i, accepted := range []time.Time{day, day.AddDate(0, 0, 150)} {
		f.AddPurchase(fake.Purchase{KSeFNumber: fmt.Sprintf("9876543210-2026%04d-0000000000AB-0%d", i, i), InvoiceNumber: fmt.Sprintf("P/%d", i),
			SellerNIP: "9876543210", SellerName: "Supplier", Currency: "PLN", IssueDate: day.AddDate(0, -2, 0), Invoicing: accepted,
			XML: []byte(fmt.Sprintf("<p%d/>", i))})
	}
	got, err := api.Invoices(ctx, SubjectBuyer, day, day.AddDate(0, 0, 160))
	require.NoError(t, err)
	require.Len(t, got, 2, "issued months earlier, found by when KSeF accepted them")
	assert.Equal(t, base64Hash([]byte("<p0/>")), got[0].InvoiceHash)
	assert.Equal(t, 2, f.Count("POST /invoices/query/metadata"), "two windows of 100 days")

	// the seller side: invoices sent through aga and issued elsewhere
	xml := testXML("FV/2026/10/001")
	require.NoError(t, api.Send(ctx, xml, NewSubmission(EnvTest, testNIP, "FV/2026/10/001", xml), j, sendWait))
	f.AddSale(fake.Sale{KSeFNumber: testNIP + "-20261005-5FDCC580000A-A4", InvoiceNumber: "123/092026/5", BuyerName: "UAB Example",
		BuyerID: "LT111111111111", Currency: "EUR", IssueDate: testNow, Net: "5000.00", Gross: "5000.00"})
	got, err = api.Invoices(ctx, SubjectSeller, testNow.AddDate(0, 0, -1), testNow.AddDate(0, 0, 1))
	require.NoError(t, err)
	var numbers []string
	for _, m := range got {
		numbers = append(numbers, m.InvoiceNumber)
	}
	assert.ElementsMatch(t, []string{"FV/2026/10/001", "123/092026/5"}, numbers)

	_, err = api.Invoices(ctx, SubjectBuyer, day, day.AddDate(0, 0, -1))
	assert.ErrorContains(t, err, "before it starts")
}

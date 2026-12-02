package ksef

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQueryMetadataPages(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	day := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 260; i++ {
		f.AddPurchase(fake.Purchase{KSeFNumber: fmt.Sprintf("9876543210-20261005-%012X-01", i), InvoiceNumber: fmt.Sprintf("P/%d", i),
			SellerNIP: "9876543210", SellerName: "Supplier", Currency: "PLN", IssueDate: day, Net: "100.00", VAT: "23.00", Gross: "123.00"})
	}
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})

	got, err := api.QueryMetadata(context.Background(), MetadataFilter{SubjectType: SubjectBuyer, DateType: "Issue",
		From: day.AddDate(0, 0, -1), To: day.AddDate(0, 0, 1)})
	require.NoError(t, err)
	require.Len(t, got, 260)
	assert.Equal(t, "P/260", got[259].InvoiceNumber)
	assert.Equal(t, "123", got[0].GrossAmount.String())
	assert.Equal(t, "9876543210", got[0].Seller.NIP)
	assert.Equal(t, 2, f.Count("POST /invoices/query/metadata"), "two pages of 250")
}

func TestQueryMetadataRangeLimit(t *testing.T) {
	api := NewAPI(EnvTest, nil)
	_, err := api.QueryMetadata(context.Background(), MetadataFilter{From: testNow.AddDate(0, 0, -101), To: testNow})
	assert.ErrorContains(t, err, "a KSeF query covers at most 100 days")
}

func TestKSeFNumberDate(t *testing.T) {
	d, ok := ksefNumberDate("5555555555-20261005-5FDCC580000A-A4")
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), d)
	_, ok = ksefNumberDate("short")
	assert.False(t, ok)
}

func TestFindPurchase(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	issued := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	// accepted at 00:30 Warsaw time on the 6th, which is still the 5th in UTC
	f.AddPurchase(fake.Purchase{KSeFNumber: "9876543210-20261006-0000000000AB-01", InvoiceNumber: "FV/10/1",
		SellerNIP: "9876543210", SellerName: "Supplier", Currency: "PLN", IssueDate: issued,
		Invoicing: time.Date(2026, 10, 5, 22, 30, 0, 0, time.UTC), Net: "100.00", VAT: "23.00", Gross: "123.00"})
	// accepted two days after the date in its number
	f.AddPurchase(fake.Purchase{KSeFNumber: "9876543210-20261006-0000000000CD-02", InvoiceNumber: "FV/10/2",
		SellerNIP: "9876543210", SellerName: "Supplier", Currency: "PLN", IssueDate: issued,
		Invoicing: time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC), Net: "10.00", VAT: "2.30", Gross: "12.30"})
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})
	ctx := context.Background()

	inv, ok, err := api.FindPurchase(ctx, "9876543210-20261006-0000000000AB-01")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "FV/10/1", inv.InvoiceNumber)
	assert.Equal(t, "Supplier", inv.SellerName)
	assert.Equal(t, "123", inv.GrossAmount.String())
	assert.Equal(t, issued, inv.IssueDate)

	inv, ok, err = api.FindPurchase(ctx, "9876543210-20261006-0000000000CD-02")
	require.NoError(t, err)
	require.True(t, ok, "a day after the number's date is still searched")
	assert.Equal(t, "FV/10/2", inv.InvoiceNumber)

	_, ok, err = api.FindPurchase(ctx, "9876543210-20261006-0000000000EF-03")
	require.NoError(t, err)
	assert.False(t, ok)

	_, _, err = api.FindPurchase(ctx, "FV/10/1")
	assert.EqualError(t, err, "FV/10/1 is not a KSeF number (NIP-YYYYMMDD-XXXXXXXXXXXX-XX)")
}

func TestFindSale(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	f.AddSale(fake.Sale{KSeFNumber: testNIP + "-20261005-5FDCC580000A-A4", InvoiceNumber: "001/092026/1", BuyerName: "UAB Example",
		BuyerID: "LT123456789", Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC),
		Net: "8000.00", Gross: "8000.00", XML: []byte("<Faktura/>")})
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})
	ctx := context.Background()

	m, ok, err := api.FindSale(ctx, testNIP+"-20261005-5FDCC580000A-A4")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "001/092026/1", m.InvoiceNumber)
	assert.NotEmpty(t, m.InvoiceHash, "the hash comes with the metadata, to check the download")

	_, ok, err = api.FindSale(ctx, testNIP+"-20261005-000000000000-00")
	require.NoError(t, err)
	assert.False(t, ok)

	_, _, err = api.FindSale(ctx, "001/092026/1")
	assert.EqualError(t, err, "001/092026/1 is not a KSeF number (NIP-YYYYMMDD-XXXXXXXXXXXX-XX)")
}

// issuedXML is enough of an invoice for the fake to read its number, issue
// date and kind
func issuedXML(number, issued, kind string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/"><Podmiot1><DaneIdentyfikacyjne><NIP>` + testNIP +
		`</NIP></DaneIdentyfikacyjne></Podmiot1><Fa><P_1>` + issued + `</P_1><P_2>` + number + `</P_2><RodzajFaktury>` + kind + `</RodzajFaktury></Fa></Faktura>
`)
}

func TestFindIssued(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	day := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	f.AddSale(fake.Sale{KSeFNumber: "5555555555-20261031-0000000000A1-A1", InvoiceNumber: "FV/2026/10/001", Currency: "EUR", IssueDate: day, Net: "8000.00", Gross: "8000.00"})
	f.AddSale(fake.Sale{KSeFNumber: "5555555555-20261031-0000000000A2-A2", InvoiceNumber: "FV/2026/10/0011", Currency: "EUR", IssueDate: day, Net: "1.00", Gross: "1.00"})
	f.AddSale(fake.Sale{KSeFNumber: "5555555555-20261104-0000000000B1-B1", InvoiceNumber: "KOR/2026/11/001", Type: "Kor", Currency: "EUR",
		IssueDate: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), Net: "-500.00", Gross: "-500.00"})
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})
	ctx := context.Background()

	m, err := api.FindIssued(ctx, "FV/2026/10/001", day, false)
	require.NoError(t, err)
	require.NotNil(t, m)
	assert.Equal(t, "5555555555-20261031-0000000000A1-A1", m.KSeFNumber, "the exact number only")

	m, err = api.FindIssued(ctx, "KOR/2026/11/001", time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), true)
	require.NoError(t, err)
	require.NotNil(t, m)
	assert.Equal(t, "5555555555-20261104-0000000000B1-B1", m.KSeFNumber)

	for name, find := range map[string]func() (*InvoiceMetadata, error){
		"the other kind": func() (*InvoiceMetadata, error) { return api.FindIssued(ctx, "FV/2026/10/001", day, true) },
		"another date": func() (*InvoiceMetadata, error) {
			return api.FindIssued(ctx, "FV/2026/10/001", day.AddDate(0, 0, -10), false)
		},
		"another number": func() (*InvoiceMetadata, error) { return api.FindIssued(ctx, "FV/2026/10/009", day, false) },
		"a correction kind": func() (*InvoiceMetadata, error) {
			return api.FindIssued(ctx, "KOR/2026/11/001", day.AddDate(0, 0, 4), false)
		},
	} {
		m, err := find()
		require.NoError(t, err, name)
		assert.Nil(t, m, name)
	}

	// KSeF has not indexed it yet
	f.MetadataDelay = 1
	m, err = api.FindIssued(ctx, "FV/2026/10/001", day, false)
	require.NoError(t, err)
	assert.Nil(t, m)
	m, err = api.FindIssued(ctx, "FV/2026/10/001", day, false)
	require.NoError(t, err)
	assert.NotNil(t, m)
}

// the fake gives a sent invoice the issue date and kind its XML says
func TestFindIssued_Sent(t *testing.T) {
	f, api, j := newSendTest(t)
	ctx := context.Background()
	invoice := issuedXML("FV/2026/10/001", "2026-10-29", "VAT")
	correction := issuedXML("KOR/2026/11/001", "2026-11-04", "KOR")
	require.NoError(t, api.Send(ctx, invoice, NewSubmission(EnvTest, testNIP, "FV/2026/10/001", invoice), j, sendWait))
	require.NoError(t, api.Send(ctx, correction, NewSubmission(EnvTest, testNIP, "KOR/2026/11/001", correction), j, sendWait))
	invs := f.Invoices()
	require.Len(t, invs, 2)

	m, err := api.FindIssued(ctx, "FV/2026/10/001", time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC), false)
	require.NoError(t, err)
	require.NotNil(t, m)
	assert.Equal(t, invs[0].KSeFNumber, m.KSeFNumber)
	assert.Equal(t, "2026-10-29", m.IssueDate)
	assert.Equal(t, "Vat", m.InvoiceType)

	m, err = api.FindIssued(ctx, "KOR/2026/11/001", time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), true)
	require.NoError(t, err)
	require.NotNil(t, m)
	assert.Equal(t, invs[1].KSeFNumber, m.KSeFNumber)
	assert.Equal(t, "Kor", m.InvoiceType)
}

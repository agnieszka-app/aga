package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShortName(t *testing.T) {
	long := "Spółdzielnia Mieszkaniowa Śródmieście"

	got := shortName(long)

	assert.True(t, utf8.ValidString(got), "byte slicing used to cut ó in half: %q", got)
	assert.Equal(t, 25, utf8.RuneCountInString(got))
	assert.Equal(t, "Spółdzielnia Mieszkani...", got)

	assert.Equal(t, "Firma Sp. z o.o.", shortName("Firma Sp. z o.o."), "short names are unchanged")
}

func TestDefaultListRange(t *testing.T) {
	now := time.Date(2026, 9, 28, 23, 30, 0, 0, time.UTC)

	from, to := defaultListRange(now)

	assert.Equal(t, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), from)
	assert.Equal(t, time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC), to)
}

// ksef list --mock with no dates must always find the mock invoice
func TestDefaultListRange_IncludesMockInvoice(t *testing.T) {
	for _, now := range []time.Time{
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),   // first day of month
		time.Date(2026, 9, 28, 18, 0, 0, 0, time.UTC), // mid-month
		time.Date(2027, 2, 28, 23, 59, 0, 0, time.UTC),
		time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC),
	} {
		from, to := defaultListRange(now)

		invoices, err := ksef.NewMockClient(now).GetInvoices(context.Background(), from, to)

		require.NoError(t, err)
		assert.Len(t, invoices, 1, "now=%s", now)
	}
}

var listNow = time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)

// withKSeFPurchases serves two invoices issued to you in September 2026, one
// in PLN and one in EUR
func withKSeFPurchases(t *testing.T) {
	t.Helper()
	f := withFakeKSeF(t, "test")
	f.AddPurchase(fake.Purchase{KSeFNumber: "9876543210-20260915-0000000000AB-01", InvoiceNumber: "FV/9/2026",
		SellerNIP: "9876543210", SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN",
		IssueDate: time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC), Net: "100.00", VAT: "23.00", Gross: "123.00"})
	f.AddPurchase(fake.Purchase{KSeFNumber: "1234563218-20260920-0000000000CD-02", InvoiceNumber: "INV-77",
		SellerNIP: "1234563218", SellerName: "Hosting", Currency: "EUR",
		IssueDate: time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC), Net: "50.00", VAT: "0.00", Gross: "50.00"})
}

// runKSeFList parses args like the CLI would and runs ksef list at listNow
func runKSeFList(t *testing.T, args ...string) (out, errOut string, err error) {
	t.Helper()
	o := &ksefListOptions{}
	parseOpts(t, o, args...)
	format, err := parseOutputFormat(o.format)
	if err != nil {
		return "", "", err
	}
	s, stdout, stderr := testStreams("")
	err = o.run(context.Background(), format, listNow, s)
	return stdout.String(), stderr.String(), err
}

func TestKSeFList_Table(t *testing.T) {
	withKSeFPurchases(t)

	out, errOut, err := runKSeFList(t)
	require.NoError(t, err)
	assert.Contains(t, out, "KSeF Invoices (2 total)\n\n")
	assert.Contains(t, out, "9876543210-20260915-0000000000AB-01")
	assert.Contains(t, out, "Biuro Rachunkowe Sp. z...")
	assert.Contains(t, out, "50.00 EUR")
	assert.Contains(t, out, "Total Gross: 123.00 PLN, 50.00 EUR\n")
	assert.NotContains(t, out, "\x1b", "no colour in a buffer")
	assert.Contains(t, errOut, "Environment: test\n", "progress goes to stderr")
	assert.NotContains(t, out, "Environment")
}

func TestKSeFList_JSONAndCSV(t *testing.T) {
	withKSeFPurchases(t)

	out, _, err := runKSeFList(t, "-f", "json")
	require.NoError(t, err)
	var got []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got), "stdout is pure JSON: %s", out)
	require.Len(t, got, 2)
	assert.Equal(t, "FV/9/2026", got[0]["invoice_number"])

	out, _, err = runKSeFList(t, "-f", "csv")
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.Len(t, lines, 3)
	assert.Equal(t, "KSeF Reference,Invoice Number,Issue Date,Seller NIP,Seller Name,Buyer NIP,Net,VAT,Gross,Type", lines[0])
	assert.Equal(t, "1234563218-20260920-0000000000CD-02,INV-77,2026-09-20,1234563218,Hosting,5555555555,50.00,0.00,50.00,Vat", lines[2])
}

func TestKSeFList_Range(t *testing.T) {
	withKSeFPurchases(t)

	out, _, err := runKSeFList(t, "--from", "2026-09-16", "--to", "2026-09-30")
	require.NoError(t, err)
	assert.Contains(t, out, "KSeF Invoices (1 total)\n\n")
	assert.Contains(t, out, "INV-77")

	out, _, err = runKSeFList(t, "--from", "2026-08-01", "--to", "2026-08-31")
	require.NoError(t, err)
	assert.Equal(t, "No invoices issued to you in KSeF from 2026-08-01 to 2026-08-31\n", out)

	out, _, err = runKSeFList(t, "--from", "2026-08-01", "--to", "2026-08-31", "-f", "json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", out)
}

func TestKSeFList_Mock(t *testing.T) {
	out, errOut, err := runKSeFList(t, "--mock")
	require.NoError(t, err)
	assert.Contains(t, out, "9876543210-20260901-ABCD1234-EF")
	assert.Contains(t, errOut, "Warning: Using mock data (--mock flag)\n")
}

func TestKSeFList_NoCredentials(t *testing.T) {
	r := newTestBooks(t)
	out, errOut, err := runKSeFList(t)
	assert.EqualError(t, err, "failed to load credentials: no KSeF credentials for the books in "+r.Dir()+": run aga ksef config --token <token> there")
	assert.Empty(t, out)
	assert.Contains(t, errOut, "Configure KSeF credentials first:\n  aga ksef config --token <token>\n")
	assert.Contains(t, errOut, "Or use --mock flag for testing:\n  aga ksef list --mock\n")

	// outside books: the books' NIP and credentials are missing, --mock is not
	t.Setenv(booksDirEnv, t.TempDir())
	_, errOut, err = runKSeFList(t)
	assert.ErrorIs(t, err, repo.ErrNotBooks)
	assert.Contains(t, errOut, "Or use --mock flag for testing")
	_, _, err = runKSeFList(t, "--mock")
	assert.NoError(t, err)
}

func TestKSeFList_Errors(t *testing.T) {
	_, _, err := runKSeFList(t, "-f", "pdf")
	assert.ErrorContains(t, err, `unknown format "pdf"`)

	_, _, err = runKSeFList(t, "--mock", "--from", "March")
	assert.ErrorContains(t, err, "invalid from date")

	_, _, err = runKSeFList(t, "--mock", "--to", "2026/03/31")
	assert.ErrorContains(t, err, "invalid to date")
}

func TestKSeF_Translated(t *testing.T) {
	withLanguage(t)
	withKSeFPurchases(t)

	i18n.Set(i18n.PL)
	out, err := runKSeFShow(t, "9876543210-20260915-0000000000AB-01")
	require.NoError(t, err)
	assert.Contains(t, out, "║  FAKTURA KSeF\n")
	assert.Contains(t, out, "Numer referencyjny KSeF: 9876543210-20260915-0000000000AB-01\n")

	out, _, err = runKSeFList(t)
	require.NoError(t, err)
	assert.Contains(t, out, "Faktury KSeF (")
	assert.Contains(t, out, "NUMER REFERENCYJNY KSEF", "table headers are upper-cased by the table")
}

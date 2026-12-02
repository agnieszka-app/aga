package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runNew(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &invoiceNewOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", err
	}
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func loadSale(t *testing.T, r *repo.Repo, number string) invoices.SaleRecord {
	t.Helper()
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	rec, ok := recs.Sale(number)
	require.True(t, ok, "no record of %s", number)
	return rec
}

func TestInvoiceNew(t *testing.T) {
	r := setupBooks(t)
	out, err := runNew(t, r, "--client", "uab-example", "--price", "5000")
	require.NoError(t, err)
	assert.Equal(t, "invoice: draft FV/2026/10/001", lastCommitMessage(t, r))
	assert.Contains(t, out, "Draft FV/2026/10/001 for UAB Example (uab-example)\n")
	assert.Contains(t, out, "  Net total:      5000.00 EUR\n")
	assert.Contains(t, out, "Next: aga invoice issue FV/2026/10/001\n")

	rec := loadSale(t, r, "FV/2026/10/001")
	assert.Equal(t, "uab-example", rec.Client)
	d := rec.Draft
	assert.Equal(t, books.NewDate(2026, 10, 6), d.IssueDate, "today")
	assert.Equal(t, books.NewDate(2026, 10, 31), d.ServicePeriod.To, "the first invoice is for the issue month")
	assert.Equal(t, books.NewDate(2026, 10, 20), d.Payment.DueDate, "the profile's 14 days, from the inFakt invoice")
	assert.Equal(t, "5555555555", d.Seller.NIP)
	assert.Equal(t, "5000.00", d.Items[0].NetPrice.StringFixed(2))
	assert.True(t, r.Exists("invoices/sales/2026/FV-2026-10-001.json"))

	// the same client and month again needs --again; the number goes on
	_, err = runNew(t, r, "--client", "uab-example")
	assert.ErrorContains(t, err, "UAB Example already has invoice FV/2026/10/001 for 2026-10; add --again for a second one")
	_, err = runNew(t, r, "--client", "uab-example", "--again", "--rate", "8.5", "--pit", "cash")
	require.NoError(t, err)
	rec = loadSale(t, r, "FV/2026/10/002")
	assert.Equal(t, invoices.Booking{Rate: "8.5", PIT: "cash"}, rec.Booking)

	// November's invoice issued early in November is for October; the month
	// after the latest is next
	_, err = runNew(t, r, "--client", "uab-example", "--issue-date", "2026-11-30")
	require.NoError(t, err)
	rec = loadSale(t, r, "FV/2026/11/001")
	assert.Equal(t, books.NewDate(2026, 11, 30), rec.Draft.ServicePeriod.To)
}

func TestInvoiceNew_NumbersOfTheBooks(t *testing.T) {
	r := setupBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/10/001", "2026-10-31", "100.00")), "--yes")
	require.NoError(t, err)
	_, err = runNew(t, r, "--client", "uab-example")
	require.NoError(t, err)
	loadSale(t, r, "FV/2026/10/002")

	_, err = runNew(t, r, "--client", "uab-example", "--again", "--number", "FV/2026/10/001")
	assert.ErrorContains(t, err, "invoice number FV/2026/10/001 is already used")
}

func TestInvoiceNew_OneOff(t *testing.T) {
	r := setupBooks(t)
	_, err := runNew(t, r, "--from", "../schemas/examples/invoice-draft.json", "--period", "2026-09")
	require.NoError(t, err)
	rec := loadSale(t, r, "FV/2026/10/001")
	assert.Empty(t, rec.Client, "a one-off has no client")
	assert.Equal(t, "LT123456789", rec.Draft.Buyer.VATID)
	assert.Equal(t, books.NewDate(2026, 9, 30), rec.Draft.ServicePeriod.To)
	assert.Equal(t, "Software development services, October 2026", rec.Draft.Items[0].Name)
}

func TestInvoiceNew_Replace(t *testing.T) {
	r := setupBooks(t)
	_, err := runNew(t, r, "--client", "uab-example", "--price", "5000")
	require.NoError(t, err)

	out, err := runNew(t, r, "--replace", "FV/2026/10/001", "--price", "7480")
	require.NoError(t, err)
	assert.Equal(t, "invoice: replace FV/2026/10/001", lastCommitMessage(t, r))
	assert.Contains(t, out, "7480.00 EUR")
	rec := loadSale(t, r, "FV/2026/10/001")
	assert.Equal(t, "7480.00", rec.Draft.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "uab-example", rec.Client)

	// a new number moves the record
	_, err = runNew(t, r, "--replace", "FV/2026/10/001", "--number", "FV/2026/10/007")
	require.NoError(t, err)
	assert.False(t, r.Exists("invoices/sales/2026/FV-2026-10-001.json"))
	loadSale(t, r, "FV/2026/10/007")

	_, err = runNew(t, r, "--replace", "FV/2026/10/099")
	assert.ErrorContains(t, err, "there is no draft FV/2026/10/099")

	// a client's pattern of the issue day: another day renumbers the draft
	_, err = runClientSet(t, r, "uab-example", "--numbering", "123/{mm:service}{yyyy:service}/{d}")
	require.NoError(t, err)
	_, err = runNew(t, r, "--client", "uab-example", "--period", "2026-10", "--issue-date", "2026-11-05", "--again")
	require.NoError(t, err)
	out, err = runNew(t, r, "--replace", "123/102026/5", "--issue-date", "2026-11-06", "--again")
	require.NoError(t, err)
	assert.Contains(t, out, "Draft 123/102026/6 for UAB Example (uab-example)\n")
	assert.Contains(t, out, "Renumbered from 123/102026/5: its dates changed\n")
	loadSale(t, r, "123/102026/6")
	assert.False(t, r.Exists("invoices/sales/2026/123-102026-5.json"))
}

func TestInvoiceNew_ReplaceAfterKSeF(t *testing.T) {
	r := setupBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	_, err := runNew(t, r, "--client", "uab-example")
	require.NoError(t, err)
	xml, journal := "documents/sales/2026/FV-2026-10-001.xml", "documents/sales/2026/FV-2026-10-001.ksef.json"
	sent := func(status string) {
		require.NoError(t, r.WriteFile(xml, []byte("<Faktura/>\n")))
		require.NoError(t, r.WriteFile(journal, []byte(`{"schema": "ksef-submission/v1", "environment": "test",
  "seller_nip": "5555555555", "invoice_number": "FV/2026/10/001", "xml_sha256": "`+sha64+`", "status": "`+status+`"}`)))
		require.NoError(t, commitBooks(ctx, r, s, "sent", ""))
	}

	sent("pending")
	_, err = runNew(t, r, "--replace", "FV/2026/10/001", "--price", "1")
	assert.ErrorContains(t, err, "invoice FV/2026/10/001 was sent to KSeF and is pending there; finish it with aga invoice issue FV/2026/10/001")
	assert.ErrorContains(t, deleteDraft(ctx, r, s, "FV/2026/10/001"), "is pending there")

	// KSeF rejected it: the number is free in KSeF, the draft changes and the
	// rejected send goes
	sent("rejected")
	_, err = runNew(t, r, "--replace", "FV/2026/10/001", "--price", "1")
	require.NoError(t, err)
	assert.False(t, r.Exists(xml))
	assert.False(t, r.Exists(journal))
	assert.True(t, r.Exists("invoices/sales/2026/FV-2026-10-001.json"))
}

const sha64 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestInvoiceDelete(t *testing.T) {
	r := setupBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	_, err := runNew(t, r, "--client", "uab-example")
	require.NoError(t, err)

	require.NoError(t, deleteDraft(ctx, r, s, "FV/2026/10/001"))
	assert.Equal(t, "invoice: delete FV/2026/10/001", lastCommitMessage(t, r))
	assert.False(t, r.Exists("invoices/sales/2026/FV-2026-10-001.json"))

	_, err = runNew(t, r, "--client", "uab-example")
	require.NoError(t, err)
	loadSale(t, r, "FV/2026/10/001") // the number is free again

	assert.ErrorContains(t, deleteDraft(ctx, r, s, "FV/2026/10/002"), "there is no draft FV/2026/10/002")
}

func TestInvoiceNew_ParseErrors(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{nil, "give --client, or --replace a draft"},
		{[]string{"--client", "x", "--pit", "kasowy"}, `--pit "kasowy": use accrual or cash`},
		{[]string{"--client", "x", "--item-rate", "2=8.5", "--item-rate", "2=12"}, "--item-rate gives item 2 twice"},
		{[]string{"--client", "x", "--item-rate", "8.5"}, "use N=RATE"},
		{[]string{"--client", "x", "--rate", "13"}, "13"},
		{[]string{"--client", "x", "--price", "eight"}, `--price "eight" is not an amount`},
		{[]string{"--client", "x", "--period", "2026-13"}, "--period"},
		{[]string{"--client", "x", "--issue-date", "31.10.2026"}, "--issue-date"},
		{[]string{"--replace", "FV/1", "--from", "x.json", "--client", "x"}, "leave out --client"},
	}
	for _, tt := range tests {
		o := &invoiceNewOptions{}
		parseOpts(t, o, tt.args...)
		assert.ErrorContains(t, o.parse(), tt.want, "%v", tt.args)
	}
}

func TestInvoiceNew_NeedsProfileAndClient(t *testing.T) {
	r := newTestBooks(t)
	_, err := runNew(t, r, "--client", "uab-example")
	assert.ErrorContains(t, err, "create it with aga invoice setup")

	r = setupBooks(t)
	_, err = runNew(t, r, "--client", "acme")
	assert.ErrorContains(t, err, "no client acme")
}

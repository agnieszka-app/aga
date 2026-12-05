package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sendingJournal is the journal of a send of number that stopped in its
// session
func sendingJournal(number string) string {
	return `{"schema": "ksef-submission/v1", "environment": "test", "seller_nip": "5555555555",
  "invoice_number": "` + number + `", "xml_sha256": "` + strings.Repeat("a", 64) + `", "status": "sending"}`
}

func TestRecordBooksChange_AllowDirtyAndPrefix(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, r.WriteFile("documents/sales/2026/FV-2026-10-001.xml", []byte("<Faktura/>\n")))
	noop := func() error { return nil }

	var dirty *repo.DirtyError
	err := recordBooksChange(ctx, r, s, booksChange{subject: "x", write: noop})
	require.ErrorAs(t, err, &dirty, "a dirty path the change does not accept blocks it")
	assert.Equal(t, []string{"documents/sales/2026/FV-2026-10-001.xml"}, dirty.Paths)

	documents := func(p string) bool { return strings.HasPrefix(p, "documents/sales/2026/FV-2026-10-001") }
	require.NoError(t, recordBooksChange(ctx, r, s, booksChange{prefix: invoicePrefix, subject: "issue FV/2026/10/001",
		allowDirty: documents, write: noop}))
	assert.Equal(t, "invoice: issue FV/2026/10/001", lastCommitMessage(t, r))
	status, err := r.Status(ctx)
	require.NoError(t, err)
	assert.Empty(t, status, "the accepted path is committed with the change")

	require.NoError(t, recordBooksChange(ctx, r, s, booksChange{subject: "params", write: func() error {
		return r.WriteFile("notes/x.txt", []byte("x"))
	}}))
	assert.Equal(t, "books: params", lastCommitMessage(t, r), "books: by default")
}

func TestBooksReplay_InvoiceFiles(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	o := &booksReplayOptions{}
	s, _, _ := testStreams("")

	client, err := os.ReadFile("../schemas/examples/client.json")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("invoices/clients/uab-example.json", client))
	require.NoError(t, o.run(ctx, r, s), "a hand-edited client needs no reason")
	assert.Equal(t, "books: replay", lastCommitMessage(t, r))

	bad := strings.Replace(string(client), `"LT123456789"`, `"DE123456789"`, 1)
	require.NoError(t, r.WriteFile("invoices/clients/uab-example.json", []byte(bad)))
	err = o.run(ctx, r, s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `client uab-example: buyer.vat_id "DE123456789" must start with the country code LT`)
	status, err := r.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"invoices/clients/uab-example.json"}, status, "nothing is committed")

	// a broken numbering of its own
	bad = strings.Replace(string(client), `"schema": "client/v1",`, `"schema": "client/v1", "numbering": "{n}/{mm}",`, 1)
	require.NoError(t, r.WriteFile("invoices/clients/uab-example.json", []byte(bad)))
	err = o.run(ctx, r, s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `client uab-example: numbering "{n}/{mm}" has no year`)

	require.NoError(t, r.WriteFile("invoices/clients/uab-example.json", client))
	require.NoError(t, r.WriteFile("invoices/clients/other.json", client))
	err = o.run(ctx, r, s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `invoices/clients/other.json holds client "uab-example"`)
}

func TestInvoiceBooks(t *testing.T) {
	r := septemberBooks(t)
	state, err := loadBooks(r)
	require.NoError(t, err)
	b := invoiceBooks{state.ledger}

	sale, ok := b.Sale("FV/2026/09/001", "")
	require.True(t, ok)
	assert.Equal(t, "5000.00", sale.Total.StringFixed(2))
	assert.True(t, sale.Paid.IsZero())
	sale, ok = b.Sale("123/092026/5", "K-1")
	require.True(t, ok, "found by its KSeF number")
	assert.Equal(t, "FV/2026/09/001", sale.Number)
	_, ok = b.Sale("FV/2026/09/002", "")
	assert.False(t, ok)
	_, ok = b.Sale("FV/2026/09/002", "K-2")
	assert.False(t, ok)

	assert.False(t, b.Purchase("biuro--FV-1", "K-1"), "a sale's KSeF number is no purchase")
}

func TestUnfinishedSend(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "documents/sales/2026/FV-2026-10-001.ksef.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(journal), 0o700))
	require.NoError(t, os.WriteFile(journal, []byte(sendingJournal("FV/2026/10/001")), 0o600))

	paths := []string{"documents/sales/2026/FV-2026-10-001.ksef.json", "documents/sales/2026/FV-2026-10-001.xml"}
	number, ok := unfinishedSend(dir, paths)
	require.True(t, ok)
	assert.Equal(t, "FV/2026/10/001", number)

	_, ok = unfinishedSend(dir, []string{"documents/sales/2026/FV-2026-10-001.xml", "inputs/settings.json"})
	assert.False(t, ok, "no journal among the paths")
	_, ok = unfinishedSend(t.TempDir(), paths)
	assert.False(t, ok, "a journal that cannot be read")

	var out bytes.Buffer
	reportError(&out, &cobra.Command{Use: "issue"}, runError{&repo.DirtyError{Dir: dir, Paths: paths}})
	assert.Contains(t, out.String(), "The send of invoice FV/2026/10/001 stopped before it was committed; finish it with: aga invoice issue FV/2026/10/001\n")

	out.Reset()
	reportError(&out, &cobra.Command{Use: "issue"}, runError{&repo.DirtyError{Dir: dir, Paths: []string{"inputs/settings.json"}}})
	assert.NotContains(t, out.String(), "aga invoice issue")
}

func TestNext_UnfinishedSend(t *testing.T) {
	r := newTestBooks(t)
	require.NoError(t, r.WriteFile("documents/sales/2026/FV-2026-10-001.xml", []byte("<Faktura/>\n")))
	require.NoError(t, r.WriteFile("documents/sales/2026/FV-2026-10-001.ksef.json", []byte(sendingJournal("FV/2026/10/001"))))
	out := runNext(t)
	assert.Contains(t, out, "1. Finish sending an invoice\n   the send of invoice FV/2026/10/001 stopped before it was committed")
	assert.Contains(t, out, "$ aga invoice issue FV/2026/10/001\n")
	assert.NotContains(t, out, "books replay")
}

func TestExistingSales_IssuedElsewhere(t *testing.T) {
	issued := books.NewDate(2026, 10, 31)
	recs := invoices.Records{KSeFSales: []invoices.KSeFSaleRecord{
		{Number: "INF/1", IssueDate: issued, Buyer: invoices.KSeFSaleBuyer{Identifier: "LT123456789012"}},
		{Number: "INF/2", IssueDate: issued, Buyer: invoices.KSeFSaleBuyer{Identifier: "LT123456789012"}, Skip: &invoices.Skip{Reason: "a correction"}},
	}}
	got := existingSales(recs, &books.Ledger{}, "")
	assert.Equal(t, []invoices.Existing{
		{Number: "INF/1", BuyerTaxID: "LT123456789012", IssueDate: issued},
		{Number: "INF/2", BuyerTaxID: "LT123456789012"},
	}, got, "a skipped sale keeps its number but tells no month")
}

// an invoice for a sale issued elsewhere is numbered as if it were issued
// then: without the compared sale and those issued after it
func TestLaterSales(t *testing.T) {
	at := func(h int) *time.Time { v := time.Date(2026, 10, 31, h, 0, 0, 0, time.UTC); return &v }
	oct31, nov3 := books.NewDate(2026, 10, 31), books.NewDate(2026, 11, 3)
	buyer := invoices.KSeFSaleBuyer{Identifier: "NL123456789B01"}
	k := invoices.KSeFSaleRecord{Number: "2/10/2026", IssueDate: oct31, Buyer: buyer, AcceptedAt: at(10)}
	recs := invoices.Records{
		KSeFSales: []invoices.KSeFSaleRecord{
			{Number: "1/10/2026", IssueDate: oct31, Buyer: buyer, AcceptedAt: at(9)},
			k,
			{Number: "3/10/2026", IssueDate: oct31, Buyer: buyer, AcceptedAt: at(11)},
			{Number: "4/10/2026", IssueDate: oct31, Buyer: buyer},
			{Number: "1/11/2026", IssueDate: nov3, Buyer: buyer},
		},
		Sales: []invoices.SaleRecord{{Draft: fa3.Draft{Number: "FV/2026/11/001", IssueDate: nov3}}},
	}
	l := &books.Ledger{Sales: []books.Sale{
		{Invoice: books.SaleInvoice{Number: "0/10/2026", IssueDate: books.NewDate(2026, 10, 1)}},
		{Invoice: books.SaleInvoice{Number: "1/11/2026", IssueDate: nov3}},
	}}
	got := laterSales(recs, l, k)
	assert.Equal(t, []string{"2/10/2026", "FV/2026/11/001", "1/11/2026", "3/10/2026"}, got,
		"the compared one, one accepted later the same day and those issued later; one accepted earlier, one without an acceptance time and earlier days are kept")

	// the 2nd invoice of October numbered as the 2nd, though the 3rd is booked
	pattern, err := invoices.ParsePattern("{n}/{mm}/{yyyy}")
	require.NoError(t, err)
	var numbers []string
	for _, e := range existingSales(recs, &books.Ledger{}, got...) {
		numbers = append(numbers, e.Number)
	}
	assert.NotContains(t, numbers, "3/10/2026")
	recs.KSeFSales = recs.KSeFSales[:3]
	numbers = nil
	for _, e := range existingSales(recs, &books.Ledger{}, laterSales(recs, &books.Ledger{}, k)...) {
		numbers = append(numbers, e.Number)
	}
	assert.Equal(t, "2/10/2026", pattern.Next(oct31, oct31.Month(), numbers))

	// without k's acceptance time a sale the same day counts as earlier
	k.AcceptedAt = nil
	assert.Equal(t, []string{"2/10/2026", "FV/2026/11/001"}, laterSales(recs, &books.Ledger{}, k))
}

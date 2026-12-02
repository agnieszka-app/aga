package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// booksWithIssuedInvoice is books with one invoice imported from FA(3) XML
func booksWithIssuedInvoice(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooks(t)
	_, err := runImport(t, r, "", sentInvoice(t, "test", nil), "--yes")
	require.NoError(t, err)
	return r
}

func runVerify(t *testing.T, r *repo.Repo) (string, error) {
	t.Helper()
	s, out, _ := testStreams("")
	err := verifyBooks(context.Background(), r, s)
	return out.String(), err
}

// change edits the books and commits, as a hand edit would
func change(t *testing.T, r *repo.Repo, edit func()) {
	t.Helper()
	edit()
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}, "hand edit", ""))
}

func TestVerifyDocuments_Clean(t *testing.T) {
	r := booksWithIssuedInvoice(t)
	out, err := runVerify(t, r)
	require.NoError(t, err, out)
	assert.Contains(t, out, "✓ books verify")
}

func TestVerifyDocuments_Problems(t *testing.T) {
	xmlPath := books.DocumentPath(2026, issuedNumber, ".xml")
	recordPath := books.DocumentPath(2026, issuedNumber, ".ksef.json")
	upoPath := books.DocumentPath(2026, issuedNumber, ".upo.xml")
	tests := []struct {
		name string
		edit func(r *repo.Repo)
		want string
	}{
		{"modified XML", func(r *repo.Repo) {
			data, err := r.ReadFile(xmlPath)
			require.NoError(t, err)
			require.NoError(t, r.WriteFile(xmlPath, append(data, '\n')))
		}, "is not the XML the invoice was imported from"},
		{"missing XML", func(r *repo.Repo) { require.NoError(t, r.RemoveFile(xmlPath)) }, "its FA(3) XML " + xmlPath + " is missing"},
		{"missing record", func(r *repo.Repo) { require.NoError(t, r.RemoveFile(recordPath)) }, "its KSeF record " + recordPath + " is missing"},
		{"missing UPO", func(r *repo.Repo) { require.NoError(t, r.RemoveFile(upoPath)) }, "its UPO " + upoPath + " is missing"},
		{"KSeF number changed by hand", func(r *repo.Repo) {
			k := books.KSeFNumber{Schema: books.SchemaKSeFNumber, Invoice: issuedNumber, KSeFNumber: "5555555555-20261031-000000000000-00", RecordedOn: booksToday()}
			require.NoError(t, writeDocument(r, books.KSeFPath(issuedNumber), k, k.Validate()))
		}, `the books record KSeF number "5555555555-20261031-000000000000-00"`},
		{"orphaned document", func(r *repo.Repo) {
			require.NoError(t, r.WriteFile("documents/sales/2026/FV-2026-10-999.xml", []byte("<x/>")))
		}, "documents/sales/2026/FV-2026-10-999.xml belongs to no invoice in the books"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := booksWithIssuedInvoice(t)
			change(t, r, func() { tt.edit(r) })
			out, err := runVerify(t, r)
			require.Error(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// invoices imported from parser JSON have no documents and verify as before
func TestVerifyDocuments_ParserInvoices(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	out, err := runVerify(t, r)
	require.NoError(t, err, out)
	assert.Contains(t, out, "✓ books verify")
}

// a sale booked from the XML fetch stored is checked against its ksef-sale
// record, not against a KSeF record of a send
func TestVerifyDocuments_FetchedSale(t *testing.T) {
	booked := func(t *testing.T) (*repo.Repo, invoices.KSeFSaleRecord) {
		t.Helper()
		r, _ := issueBooks(t, "prod")
		k := storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
		_, err := runBook(t, r, "001/092026/1", "", "--yes")
		require.NoError(t, err)
		return r, k
	}
	r, _ := booked(t)
	out, err := runVerify(t, r)
	require.NoError(t, err, out)
	assert.Contains(t, out, "✓ books verify")

	tests := []struct {
		name string
		edit func(r *repo.Repo, k invoices.KSeFSaleRecord)
		want string
	}{
		{"XML changed", func(r *repo.Repo, k invoices.KSeFSaleRecord) {
			require.NoError(t, r.WriteFile(k.XMLPath(), []byte(strings.Replace(infaktSale(t), "Jan Kowalski", "Jan Nowak", 1))))
		}, "is not the XML KSeF gave (its SHA-256 differs from the record of invoice fetch)"},
		{"input naming other bytes", func(r *repo.Repo, k invoices.KSeFSaleRecord) {
			p := "inputs/sales/2026/001-092026-1.json"
			data, err := r.ReadFile(p)
			require.NoError(t, err)
			require.NoError(t, r.WriteFile(p, []byte(strings.Replace(string(data), k.XMLSHA256, strings.Repeat("e", 64), 1))))
		}, "is not the XML the invoice was imported from (SHA-256 differs)"},
		{"record without XML", func(r *repo.Repo, k invoices.KSeFSaleRecord) {
			k.XMLSHA256, k.ServiceEnd = "", nil
			require.NoError(t, writeRecord(r, k.Path(), k))
		}, "the record of invoice fetch keeps no XML for it"},
		{"another service year in the record", func(r *repo.Repo, k invoices.KSeFSaleRecord) {
			end := books.NewDate(2025, 12, 31)
			k.ServiceEnd = &end
			require.NoError(t, writeRecord(r, k.Path(), k))
		}, "the record of invoice fetch files its XML at documents/sales/2025/001-092026-1.xml, the books at documents/sales/2026/001-092026-1.xml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, k := booked(t)
			change(t, r, func() { tt.edit(r, k) })
			out, err := runVerify(t, r)
			require.Error(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// a sale of ksef send keeps the checks of aga's sends, also when invoice
// fetch recorded it before its import; a sale booked from its PDF whose XML
// fetch stored, or recorded without XML, is no issue
func TestVerifyDocuments_SalesBesideFetchRecords(t *testing.T) {
	r := booksWithIssuedInvoice(t)
	state, err := loadBooks(r)
	require.NoError(t, err)
	number := state.ksefNumberOf(issuedNumber)
	require.NotEmpty(t, number)
	k := invoices.KSeFSaleRecord{Schema: invoices.SchemaKSeFSale, KSeFNumber: number, Environment: "test", Number: issuedNumber,
		IssueDate: books.NewDate(2026, 10, 5), Currency: "EUR"}
	change(t, r, func() { require.NoError(t, writeRecord(r, k.Path(), k)) })
	out, err := runVerify(t, r)
	require.NoError(t, err, out)
	change(t, r, func() { require.NoError(t, r.RemoveFile(books.DocumentPath(2026, issuedNumber, ".ksef.json"))) })
	out, err = runVerify(t, r)
	require.Error(t, err)
	assert.Contains(t, out, "the record of invoice fetch keeps no XML for it", "the record speaks for it now")

	// booked from its PDF, the XML fetch stored beside it
	r, _ = issueBooks(t, "prod")
	storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
	read, err := fa3.ReadSale([]byte(infaktSale(t)), "fv.pdf")
	require.NoError(t, err)
	inv := read.Invoice
	inv.Source.SHA256 = strings.Repeat("c", 64)
	pdfJSON, err := json.Marshal(inv)
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, string(pdfJSON)), "--yes", "--ksef-number", infaktKSeF)
	require.NoError(t, err)
	out, err = runVerify(t, r)
	require.NoError(t, err, out)

	// booked from its PDF, recorded by an older fetch without XML
	r, _ = issueBooks(t, "prod")
	addKSeFSale(t, r, "123/092026/5", "2026-10-05")
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("123/092026/5", "2026-09-30", "5000.00")), "--yes", "--ksef-number", elsewhereKSeF)
	require.NoError(t, err)
	out, err = runVerify(t, r)
	require.NoError(t, err, out)
}

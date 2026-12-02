package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const issuedNumber = "FV/2026/10/001"

// sentInvoice writes the example invoice as XML and sends it to a fake KSeF
// in env; it returns the XML's path, next to which the record and UPO are
func sentInvoice(t *testing.T, env string, transform func([]byte) []byte) string {
	t.Helper()
	withFakeKSeF(t, env)
	path := writeInvoiceXML(t)
	if transform != nil {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, transform(data), 0o600))
	}
	_, _, err := runKSeFSend(t, path, "", "--yes")
	require.NoError(t, err)
	return path
}

func gitShow(t *testing.T, r *repo.Repo, rel string) []byte {
	t.Helper()
	out, err := exec.Command("git", "-C", r.Dir(), "show", "HEAD:"+rel).Output()
	require.NoError(t, err)
	return out
}

func TestBooksImportFA3(t *testing.T) {
	r := newTestBooks(t)
	path := sentInvoice(t, "test", nil)
	sub, err := ksef.LoadSubmission(ksef.SubmissionPath(path))
	require.NoError(t, err)

	out, err := runImport(t, r, "", path, "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "KSeF:      "+sub.KSeFNumber)
	assert.Contains(t, out, "sent to the KSeF test environment, not production")
	require.NoError(t, r.RequireClean(context.Background()), "everything is committed")

	// the facts as a sale invoice, the source being the stored XML
	data, err := r.ReadFile(books.SalePath(2026, issuedNumber))
	require.NoError(t, err)
	inv, err := books.Decode[books.SaleInvoice](data)
	require.NoError(t, err)
	xml, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, books.Source{File: "FV-2026-10-001.xml", SHA256: ksef.SHA256Hex(xml)}, inv.Source)
	assert.Equal(t, "8000.00", inv.NetTotal.StringFixed(2))

	// the KSeF number as the books record it
	k, err := r.ReadFile(books.KSeFPath(issuedNumber))
	require.NoError(t, err)
	assert.Contains(t, string(k), sub.KSeFNumber)

	// the documents, byte for byte
	record, err := os.ReadFile(ksef.SubmissionPath(path))
	require.NoError(t, err)
	upo, err := os.ReadFile(ksef.UPOPath(path))
	require.NoError(t, err)
	assert.Equal(t, xml, gitShow(t, r, books.DocumentPath(2026, issuedNumber, ".xml")))
	assert.Equal(t, record, gitShow(t, r, books.DocumentPath(2026, issuedNumber, ".ksef.json")))
	assert.Equal(t, upo, gitShow(t, r, books.DocumentPath(2026, issuedNumber, ".upo.xml")))
	assert.Contains(t, string(gitShow(t, r, ".gitattributes")), repo.DocumentsAttribute)

	// importing the same XML again does nothing
	out, err = runImport(t, r, "", path, "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "already imported")
}

// a CRLF XML keeps its bytes through commit and a fresh checkout, so its hash
// still matches
func TestBooksImportFA3KeepsCRLF(t *testing.T) {
	r := newTestBooks(t)
	path := sentInvoice(t, "test", func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n")) })
	xml, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(xml), "\r\n")

	_, err = runImport(t, r, "", path, "--yes")
	require.NoError(t, err)
	rel := books.DocumentPath(2026, issuedNumber, ".xml")
	assert.Equal(t, xml, gitShow(t, r, rel))

	clone := filepath.Join(t.TempDir(), "clone")
	require.NoError(t, exec.Command("git", "clone", "--quiet", r.Dir(), clone).Run())
	checkedOut, err := os.ReadFile(filepath.Join(clone, filepath.FromSlash(rel)))
	require.NoError(t, err)
	assert.Equal(t, ksef.SHA256Hex(xml), ksef.SHA256Hex(checkedOut))
}

// books made before the attribute existed get it with their first FA(3)
// import
func TestBooksImportFA3AddsAttribute(t *testing.T) {
	r := newTestBooks(t)
	require.NoError(t, r.WriteFile(".gitattributes", []byte("* text eol=lf\n")))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}, "old attributes", ""))

	path := sentInvoice(t, "test", nil)
	_, err := runImport(t, r, "", path, "--yes")
	require.NoError(t, err)
	assert.Equal(t, "* text eol=lf\n"+repo.DocumentsAttribute+"\n", string(gitShow(t, r, ".gitattributes")))
}

func TestBooksImportFA3Refusals(t *testing.T) {
	r := newTestBooks(t)
	path := sentInvoice(t, "test", nil)

	// books on prod take no invoice from the test environment
	storeKSeF(t, r, "prod", &types.KSeFCredentials{Token: sendToken})
	_, err := runImport(t, r, "", path, "--yes")
	assert.ErrorContains(t, err, "was sent to the KSeF test environment, but these books use KSeF prod")
	storeKSeF(t, r, "test", &types.KSeFCredentials{Token: sendToken})

	_, err = runImport(t, r, "", path, "--yes", "--ksef-number", "5555555555-20261031-000000000000-00")
	assert.ErrorContains(t, err, "differs from the KSeF number")

	xml, err := os.ReadFile(path)
	require.NoError(t, err)
	_, err = runImport(t, r, string(xml), "-", "--yes")
	assert.ErrorContains(t, err, "imported from its file")

	// no record next to the XML
	lone := filepath.Join(t.TempDir(), "lone.xml")
	require.NoError(t, os.WriteFile(lone, xml, 0o600))
	_, err = runImport(t, r, "", lone, "--yes")
	assert.ErrorContains(t, err, "has no KSeF record")

	// a record that is not accepted
	pending := filepath.Join(t.TempDir(), "pending.xml")
	require.NoError(t, os.WriteFile(pending, xml, 0o600))
	sub := ksef.NewSubmission(ksef.EnvTest, "5555555555", issuedNumber, xml)
	sub.Status, sub.SessionReference, sub.InvoiceReference = ksef.StatusPending, "S", "I"
	require.NoError(t, ksef.FileJournal{XMLPath: pending}.Save(sub))
	_, err = runImport(t, r, "", pending, "--yes")
	assert.ErrorContains(t, err, "is pending in KSeF, not accepted")

	// the XML changed after it was sent
	require.NoError(t, os.WriteFile(path, append(xml, '\n'), 0o600))
	_, err = runImport(t, r, "", path, "--yes")
	assert.ErrorContains(t, err, "the XML changed after it was sent")
	require.NoError(t, os.WriteFile(path, xml, 0o600))

	// another taxpayer's books
	other := newTestBooksWith(t, "--from", "2026-01", "--nip", "1234563218")
	storeKSeF(t, other, "test", &types.KSeFCredentials{Token: sendToken})
	_, err = runImport(t, other, "", path, "--yes")
	assert.ErrorContains(t, err, "is not your NIP")
}

func TestBooksImportFA3Replace(t *testing.T) {
	r := newTestBooks(t)
	path := sentInvoice(t, "test", nil)
	xml, err := os.ReadFile(path)
	require.NoError(t, err)

	// the same invoice parsed from a PDF first
	inv, err := fa3.Parse(xml, "fv.pdf")
	require.NoError(t, err)
	inv.Source.SHA256 = strings.Repeat("a", 64)
	pdfJSON, err := json.Marshal(inv)
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, string(pdfJSON)), "--yes")
	require.NoError(t, err)

	// a PDF-imported sale is replaced by its FA(3) XML
	_, err = runImport(t, r, "", path, "--yes", "--replace", issuedNumber, "--reason", "issued in KSeF")
	require.NoError(t, err)
	assert.True(t, r.Exists(books.DocumentPath(2026, issuedNumber, ".xml")))

	// an invoice issued through KSeF is not replaced
	_, err = runImport(t, r, "", writeInvoice(t, string(pdfJSON)), "--yes", "--replace", issuedNumber, "--reason", "x")
	assert.ErrorContains(t, err, "was issued through KSeF: it cannot be replaced")

	// nor is its KSeF number set by hand
	o := &booksSetKSeFOptions{invoice: issuedNumber, ksefNumber: "5555555555-20261031-000000000000-00", reason: "x"}
	s, _, _ := testStreams("")
	err = o.run(context.Background(), r, s)
	assert.ErrorContains(t, err, "its KSeF number comes from its KSeF record")
}

// a sale booked from the XML fetch stored is in KSeF: it is not replaced and
// its KSeF number not set by hand; a sale booked from its PDF whose XML fetch
// stored later still is replaced
func TestBooksImportReplaceFetchedSale(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
	_, err := runBook(t, r, "001/092026/1", "", "--yes")
	require.NoError(t, err)

	read, err := fa3.ReadSale([]byte(infaktSale(t)), "fv.pdf")
	require.NoError(t, err)
	inv := read.Invoice
	inv.Source.SHA256 = strings.Repeat("b", 64)
	pdfJSON, err := json.Marshal(inv)
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, string(pdfJSON)), "--yes", "--replace", "001/092026/1", "--reason", "x")
	assert.ErrorContains(t, err, "invoice 001/092026/1 was issued elsewhere and booked from its KSeF XML: it cannot be replaced")
	assert.ErrorContains(t, err, "aga books set-rate, set-pit or set-entered")

	o := &booksSetKSeFOptions{invoice: "001/092026/1", ksefNumber: "5555555555-20261031-000000000000-00", reason: "x"}
	s, _, _ := testStreams("")
	err = o.run(context.Background(), r, s)
	assert.ErrorContains(t, err, "invoice 001/092026/1 was booked from its KSeF XML: its KSeF number comes from the record of invoice fetch")

	// booked from its PDF, the fetched XML next to it
	r, _ = issueBooks(t, "prod")
	storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
	inv.Source.SHA256 = strings.Repeat("c", 64)
	pdfJSON, err = json.Marshal(inv)
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, string(pdfJSON)), "--yes", "--ksef-number", infaktKSeF)
	require.NoError(t, err)
	inv.Items[0].Name = "Software development"
	inv.Source.SHA256 = strings.Repeat("d", 64)
	fixed, err := json.Marshal(inv)
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, string(fixed)), "--yes", "--replace", "001/092026/1", "--reason", "item name misread")
	assert.NoError(t, err, "the fetched XML in documents/ does not make a PDF import an XML one")
}

// books import of an XML another program wrote points to invoice fetch and
// invoice book, whether aga can book it from the XML or not
func TestBooksImportXMLIssuedElsewhere(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	for _, xml := range []string{infaktSale(t),
		strings.Replace(infaktSale(t), "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>", 1)} {
		path := filepath.Join(t.TempDir(), "001-092026-1.xml")
		require.NoError(t, os.WriteFile(path, []byte(xml), 0o600))
		_, err := runImport(t, r, "", path, "--yes")
		assert.ErrorContains(t, err, "001-092026-1.xml is a sale issued elsewhere, not one aga sent: download it from KSeF with aga invoice fetch and book it with aga invoice book <number>")
	}

	// another taxpayer's invoice keeps the error of the strict reader
	path := filepath.Join(t.TempDir(), "other.xml")
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(infaktSale(t), "<tns:NIP>5555555555</tns:NIP>", "<tns:NIP>1234563218</tns:NIP>", 1)), 0o600))
	_, err := runImport(t, r, "", path, "--yes")
	assert.ErrorContains(t, err, "unexpected attribute schemaLocation")
}

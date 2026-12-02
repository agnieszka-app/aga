package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runPrint(t *testing.T, r *repo.Repo, number string, args ...string) (string, string, error) {
	t.Helper()
	o := &invoicePrintOptions{}
	parseOpts(t, o, args...)
	s, out, errOut := testStreams("")
	err := o.run(r, number, s)
	return out.String(), errOut.String(), err
}

func TestInvoicePrint_Draft(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	before := head(t, r)
	out, _, err := runPrint(t, r, issued)
	require.NoError(t, err)
	assert.Contains(t, out, "<title>Faktura FV/2026/10/001</title>")
	assert.Contains(t, out, "PROJEKT / DRAFT")
	assert.Contains(t, out, "This is a preview, not an invoice.")
	assert.Contains(t, out, "Zapłacono<span class=\"en\">/Paid</span>:</td><td>0,00 EUR</td>")
	assert.Contains(t, out, "<div class=\"who\">Jan Kowalski</div>", "no issuer in the profile or the settings: the seller")
	assert.Equal(t, before, head(t, r))
	requireClean(t, r)
}

func TestInvoicePrint_Output(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	path := filepath.Join(t.TempDir(), "fv.html")
	_, errOut, err := runPrint(t, r, issued, "-o", path)
	require.NoError(t, err)
	assert.Contains(t, errOut, "The draft copy of invoice FV/2026/10/001 written to "+path)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "PROJEKT / DRAFT")

	inBooks := filepath.Join(r.Dir(), "fv.html")
	_, _, err = runPrint(t, r, issued, "-o", inBooks)
	assert.EqualError(t, err, inBooks+" is inside the books ("+r.Dir()+"): write it elsewhere, it is not part of the books")
	assert.False(t, r.Exists("fv.html"))
	_, _, err = runPrint(t, r, issued, "-o", filepath.Join(r.Dir(), "documents", "fv.html"))
	assert.ErrorContains(t, err, "is inside the books")
	requireClean(t, r)
}

func TestInvoicePrint_PendingAcceptedAndPaid(t *testing.T) {
	r, f := issueBooks(t, "prod")
	_, err := runProfileSet(t, r, "--issuer", "Jan Kowalski-Nowak", "--phone", "123456789")
	require.NoError(t, err)
	_, err = runNew(t, r, "--replace", issued) // the draft takes the phone
	require.NoError(t, err)

	f.InvoicePolls = 1000
	_, _, err = runIssue(t, r, "", "--yes", "--wait", "5s")
	require.ErrorIs(t, err, ksef.ErrPending)
	out, _, err := runPrint(t, r, issued)
	require.NoError(t, err)
	assert.Contains(t, out, "<div class=\"code-label\">OFFLINE</div>")
	assert.NotContains(t, out, "PROJEKT")

	f.FinishProcessing()
	_, _, err = runIssue(t, r, "")
	require.NoError(t, err)
	pay := &booksPayOptions{}
	parseOpts(t, pay, "--date", "2026-10-14", "--amount", "3000")
	pay.invoice = issued
	s, _, _ := testStreams("")
	require.NoError(t, pay.run(context.Background(), r, s))

	out, _, err = runPrint(t, r, issued)
	require.NoError(t, err)
	number := f.Invoices()[0].KSeFNumber
	assert.Contains(t, out, "<strong>"+number+"</strong>")
	assert.Contains(t, out, "<svg")
	assert.Contains(t, out, "Numer telefonu<span class=\"en\">/Phone number</span>:</span> 123456789")
	assert.Contains(t, out, "Zapłacono<span class=\"en\">/Paid</span>:</td><td>3 000,00 EUR</td>")
	assert.Contains(t, out, "Pozostało do zapłaty<span class=\"en\">/Outstanding</span>:</td><td>5 000,00 EUR</td>")
	assert.Contains(t, out, "<div class=\"who\">Jan Kowalski-Nowak</div>")
}

func TestInvoicePrint_IssuerFromTheSettings(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--first-name", "Jan", "--surname", "Kowalski")
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	_, err = runNew(t, r, "--client", "uab-example")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	name, err := issuerName(r, state)
	require.NoError(t, err)
	assert.Equal(t, "Jan Kowalski", name)
}

func TestInvoicePrint_Refusals(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	_, _, err := runPrint(t, r, "FV/9")
	assert.ErrorContains(t, err, "there is no invoice FV/9 that aga issues")

	data, err := os.ReadFile("../schemas/examples/ksef-sale.json")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(invoices.KSeFSalePath(2026, "123/092026/5"), data))
	purchase, err := os.ReadFile("../schemas/examples/invoice-purchase.json")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(invoices.PurchasePath(2026, "biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026"), purchase))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "fetched", ""))

	_, _, err = runPrint(t, r, "123/092026/5")
	assert.ErrorContains(t, err, "invoice 123/092026/5 was issued elsewhere; print it there")
	_, _, err = runPrint(t, r, "FV/0412/09/2026")
	assert.ErrorContains(t, err, "FV/0412/09/2026 is a purchase; aga prints the invoices it issues")
}

func TestInvoicePrint_Correction(t *testing.T) {
	r, _ := issuedSale(t, "prod")
	_, err := runCorrect(t, r, issued, "--cause", "later", "--qty", "0.5", "--reason", "half the month")
	require.NoError(t, err)

	out, _, err := runPrint(t, r, corrected)
	require.NoError(t, err)
	assert.Contains(t, out, "<title>Faktura korygująca KOR/2026/10/001</title>")
	assert.Contains(t, out, "PROJEKT / DRAFT")
	assert.Contains(t, out, "Do zwrotu<span class=\"en\">/To be refunded</span>")
	assert.NotContains(t, out, "Zapłacono", "a correction is not paid")

	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	out, _, err = runPrint(t, r, corrected)
	require.NoError(t, err)
	assert.NotContains(t, out, "PROJEKT / DRAFT")
	assert.Contains(t, out, "Dotyczy faktury<span class=\"en\">/Corrects invoice</span> <strong>FV/2026/10/001</strong>")
	assert.Contains(t, out, "<svg")
}

func TestFaView_Correction(t *testing.T) {
	out, _, err := runFaView(t, "../internal/fa3/testdata/correction-decrease.xml", "--draft")
	require.NoError(t, err)
	var view map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &view))
	c, ok := view["correction"].(map[string]any)
	require.True(t, ok, out)
	assert.Equal(t, "FV/2026/10/001", c["corrects"])
	assert.Equal(t, "-500.00", view["amount_due"])
}

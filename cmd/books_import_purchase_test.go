package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// purchaseJSON returns a parser document for a service bought from supplier
// in country; payments is the JSON of its payments array, empty for none
func purchaseJSON(number, supplier, country, vatID, net, payments string) string {
	sum := sha256.Sum256([]byte(number + supplier + net + payments))
	paid := ""
	if payments != "" {
		paid = fmt.Sprintf(`"payments": %s,`, payments)
	}
	return fmt.Sprintf(`{
  "schema": "purchase-invoice/v1",
  "number": %q,
  "issue_date": "2026-09-03",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "USD",
  "supplier": {"name": %q, "country": %q, "vat_id": %q},
  "items": [{"name": "Pro plan", "quantity": "1", "unit": "service", "net_price": %q}],
  "net_total": %q,
  "vat_treatment": "reverse_charge",
  %s
  "source": {"file": "receipt.pdf", "sha256": %q}
}`, number, supplier, country, vatID, net, net, paid, hex.EncodeToString(sum[:]))
}

func runImportPurchase(t *testing.T, r *repo.Repo, input, source string, args ...string) (string, error) {
	t.Helper()
	o := &booksImportPurchaseOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", err
	}
	s, out, _ := testStreams(input)
	err := o.run(context.Background(), r, source, s)
	return out.String(), err
}

const acmePaid = `[{"date": "2026-09-03", "amount": "199.00"}]`

func TestBooksImportPurchase(t *testing.T) {
	r := newTestBooks(t)

	out, err := runImportPurchase(t, r, "y\n", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", acmePaid)))
	require.NoError(t, err)
	assert.Contains(t, out, "Purchase:  INV-1, issued 2026-09-03, received 2026-09-03\n")
	assert.Contains(t, out, "Supplier:  Acme Software Inc. (US)\n")
	assert.Contains(t, out, "VAT:       23%, deducted in the same month\n")
	assert.Contains(t, out, "Paid:      199.00 USD on 2026-09-03\n")
	assert.Contains(t, out, "Tax point: 2026-09-03, payment of 199.00 USD\n")
	assert.Contains(t, out, "Import this purchase? [y/N] ")
	assert.Contains(t, out, "✓ import-purchase acme-software-inc--INV-1 (commit ")
	assert.Contains(t, out, "not fetched yet", "the missing rate is reported right away")
	assert.Equal(t, "books: import-purchase acme-software-inc--INV-1", lastCommitMessage(t, r))

	assert.True(t, r.Exists("inputs/purchases/2026/acme-software-inc--INV-1.json"))
	meta, err := r.ReadFile("inputs/purchases/2026/acme-software-inc--INV-1.meta.json")
	require.NoError(t, err)
	assert.Contains(t, string(meta), `"invoice": "INV-1"`)
	assert.Contains(t, string(meta), `"source_file": "invoice.json"`)
	assert.NoError(t, r.RequireClean(context.Background()))
}

func TestBooksImportPurchase_Rules(t *testing.T) {
	r := newTestBooks(t)
	original := purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", acmePaid)
	_, err := runImportPurchase(t, r, "", writeInvoice(t, original), "--yes")
	require.NoError(t, err)
	before := head(t, r)

	t.Run("same document again is a no-op", func(t *testing.T) {
		out, err := runImportPurchase(t, r, "", writeInvoice(t, original), "--yes")
		require.NoError(t, err)
		assert.Contains(t, out, "already imported: this document is purchase acme-software-inc--INV-1")
		assert.Equal(t, before, head(t, r))
	})

	t.Run("same purchase, other document", func(t *testing.T) {
		_, err := runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "99.00", "")), "--yes")
		assert.ErrorContains(t, err, "purchase INV-1 from Acme Software Inc. is already imported; to fix it use --replace acme-software-inc--INV-1")
	})

	t.Run("another supplier spelled to the same file name", func(t *testing.T) {
		_, err := runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-1", "ACME Software, Inc", "US", "", "99.00", "")), "--yes")
		assert.ErrorContains(t, err, "would be stored as acme-software-inc--INV-1, already used by INV-1 from Acme Software Inc.")
	})

	t.Run("invalid document", func(t *testing.T) {
		_, err := runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("PL-1", "Polska Sp. z o.o.", "PL", "", "1.00", "")), "--yes")
		assert.ErrorContains(t, err, "is a domestic-purchase/v1 document")
		assert.Equal(t, before, head(t, r))
	})

	t.Run("stdin needs --yes", func(t *testing.T) {
		_, err := runImportPurchase(t, r, original, "-")
		assert.ErrorContains(t, err, "add --yes")
	})

	t.Run("cancelled", func(t *testing.T) {
		_, err := runImportPurchase(t, r, "n\n", writeInvoice(t, purchaseJSON("INV-2", "Acme Software Inc.", "US", "", "5.00", "")))
		assert.EqualError(t, err, "import cancelled")
		assert.Equal(t, before, head(t, r))
	})

	t.Run("replace unknown", func(t *testing.T) {
		_, err := runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-9", "Acme Software Inc.", "US", "", "5.00", "")), "--yes", "--replace", "INV-8", "--reason", "x")
		assert.ErrorContains(t, err, "--replace INV-8: no such purchase in the books")
	})
}

func TestBooksImportPurchase_ReplaceAndStdin(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImportPurchase(t, r, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", ""), "-", "--yes")
	require.NoError(t, err)
	meta, err := r.ReadFile("inputs/purchases/2026/acme-software-inc--INV-1.meta.json")
	require.NoError(t, err)
	assert.Contains(t, string(meta), `"source_file": "receipt.pdf"`, "stdin keeps the parser's source file")

	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-01", "Acme Software Inc.", "US", "", "189.00", "")), "--yes",
		"--replace", "INV-1", "--reason", "number and amount misread")
	require.NoError(t, err)
	assert.False(t, r.Exists("inputs/purchases/2026/acme-software-inc--INV-1.json"))
	assert.False(t, r.Exists("inputs/purchases/2026/acme-software-inc--INV-1.meta.json"))
	meta, err = r.ReadFile("inputs/purchases/2026/acme-software-inc--INV-01.meta.json")
	require.NoError(t, err)
	assert.Contains(t, string(meta), `"replaces": "acme-software-inc--INV-1"`)
	assert.Equal(t, "books: import-purchase acme-software-inc--INV-01 replacing acme-software-inc--INV-1\n\nReason: number and amount misread", lastCommitMessage(t, r))
}

func TestBooksImportPurchase_BeforeTheBooksStart(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-10")
	out, err := runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", acmePaid)), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Note: every tax point is before the books start (2026-10): no JPK_V7M rows.")
}

func runPay(t *testing.T, r *repo.Repo, number string, args ...string) error {
	t.Helper()
	o := &booksPayOptions{}
	parseOpts(t, o, args...)
	o.invoice = number
	s, _, _ := testStreams("")
	return o.run(context.Background(), r, s)
}

func TestBooksPay_Purchases(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("INV-1", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	for _, doc := range []string{
		purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", ""),
		purchaseJSON("INV-1", "Cloud Ireland Ltd", "IE", "IE1234567T", "20.00", ""),
		purchaseJSON("CARD-7", "Acme Software Inc.", "US", "", "10.00", `[{"date": "2026-09-03", "amount": "10.00"}]`),
		purchaseJSON("IE-5501", "Cloud Ireland Ltd", "IE", "IE1234567T", "20.00", ""),
	} {
		_, err := runImportPurchase(t, r, "", writeInvoice(t, doc), "--yes")
		require.NoError(t, err)
	}
	when := []string{"--date", "2026-09-25", "--amount", "20"}

	assert.EqualError(t, runPay(t, r, "INV-1", when...), "INV-1 is both a sale invoice and a purchase; add --sale or --purchase")
	assert.EqualError(t, runPay(t, r, "INV-1", append(when, "--purchase")...),
		"several purchases have number INV-1 (acme-software-inc--INV-1, cloud-ireland-ltd--INV-1); add --supplier")
	assert.ErrorContains(t, runPay(t, r, "CARD-7", when...), "purchase CARD-7 from Acme Software Inc. lists its payments on the document")

	require.NoError(t, runPay(t, r, "INV-1", append(when, "--sale")...))
	assert.Equal(t, "books: pay INV-1 20.00 EUR on 2026-09-25", lastCommitMessage(t, r), "the sale stays payable")

	require.NoError(t, runPay(t, r, "INV-1", append(when, "--supplier", "cloud ireland ltd")...))
	assert.Equal(t, "books: pay purchase cloud-ireland-ltd--INV-1 20.00 USD on 2026-09-25", lastCommitMessage(t, r))
	path := books.PurchasePaymentPath(books.NewDate(2026, 9, 25), "cloud-ireland-ltd--INV-1", 1)
	data, err := r.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"document": "purchase"`)
	assert.Contains(t, string(data), `"supplier": "cloud-ireland-ltd"`)

	require.NoError(t, runPay(t, r, "IE-5501", when...), "a number only a purchase has needs no flag")
	assert.True(t, r.Exists(books.PurchasePaymentPath(books.NewDate(2026, 9, 25), "cloud-ireland-ltd--IE-5501", 1)))
	assert.EqualError(t, runPay(t, r, "NOPE", when...), "invoice NOPE is not in the books")

	state, err := loadBooks(r)
	require.NoError(t, err)
	for _, p := range state.ledger.Problems {
		assert.NotContains(t, p.String(), "unknown purchase")
		assert.False(t, strings.Contains(p.String(), "already lists its payments"), p.String())
	}
}

func TestBooksImportPurchase_Polish(t *testing.T) {
	r := newTestBooks(t)
	withLanguage(t)
	i18n.Set(i18n.PL)

	out, err := runImportPurchase(t, r, "t\n", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", acmePaid)))
	require.NoError(t, err)
	assert.Contains(t, out, "Zakup:      INV-1, wystawiony 2026-09-03, otrzymany 2026-09-03\n")
	assert.Contains(t, out, "VAT:        23%, odliczany w tym samym miesiącu\n")
	assert.Contains(t, out, "Obowiązek:  2026-09-03, zapłata 199.00 USD\n")
	assert.Contains(t, out, "Zaimportować ten zakup? [t/N] ")

	err = runPay(t, r, "INV-1", "--date", "2026-09-04", "--amount", "1")
	assert.Equal(t, "zakup INV-1 od Acme Software Inc. podaje płatności na dokumencie; aby je zmienić, zaimportuj go ponownie z --replace", i18n.Localize(err))
}

// domesticDoc is a Polish invoice with a fixed asset, fuel at half and an
// exempt line; sha distinguishes documents
func domesticDoc(number, sha string) string {
	return `{"schema":"domestic-purchase/v1","number":"` + number + `","issue_date":"2026-09-30",
  "ksef_number":"1234563218-20261001-ABCDEF123456-01",
  "currency":"PLN","supplier":{"name":"Biuro Rachunkowe Sp. z o.o.","nip":"1234563218"},
  "lines":[
    {"name":"Accounting","net":"400.00","vat_rate":"23","vat":"92.00"},
    {"name":"Fuel","net":"200.00","vat_rate":"23","vat":"46.00","deduction":"half"},
    {"name":"Workstation","net":"12000.00","vat_rate":"23","vat":"2760.00","fixed_asset":true},
    {"name":"Training","net":"100.00","vat_rate":"zw","vat":"0.00"}],
  "net_total":"12700.00","vat_total":"2898.00","gross_total":"15598.00",
  "source":{"file":"FV.pdf","sha256":"` + strings.Repeat(sha, 64) + `"}}`
}

func TestBooksImportPurchase_Domestic(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "accrual")

	out, err := runImportPurchase(t, r, "y\n", writeInvoice(t, domesticDoc("FV/0412/09/2026", "a")))
	require.NoError(t, err)
	for _, want := range []string{
		"Purchase:  FV/0412/09/2026, issued 2026-09-30, received 2026-10-01\n",
		"Delivered: 2026-09-30\n",
		"Supplier:  Biuro Rachunkowe Sp. z o.o. (NIP 1234563218)\n",
		"KSeF:      1234563218-20261001-ABCDEF123456-01\n",
		"  2. Fuel: net 200.00, VAT 46.00 at 23, half deducted (art. 86a)\n",
		"  3. Workstation: net 12000.00, VAT 2760.00 at 23, fixed asset (K_40/K_41)\n",
		"  4. Training: net 100.00, VAT 0.00 at zw\n",
		"Totals:    net 12700.00, VAT 2898.00, gross 15598.00 PLN\n",
		"Deduction: 2875.00 PLN in 2026-10\n",
		"✓ import-purchase biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026 (commit ",
	} {
		assert.Contains(t, out, want)
	}
	assert.True(t, r.Exists("inputs/purchases/2026/biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026.json"))

	out, err = runImportPurchase(t, r, "", writeInvoice(t, domesticDoc("FV/0412/09/2026", "a")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "already imported: this document is purchase biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026")

	correction := strings.NewReplacer(`"number":"KOR/1"`, `"number":"KOR/1","corrects":{"number":"FV/0412/09/2026","issue_date":"2026-09-30"}`,
		`"ksef_number":"1234563218-20261001-ABCDEF123456-01",`, "").Replace(`{"schema":"domestic-purchase/v1","number":"KOR/1","issue_date":"2026-10-12",
  "ksef_number":"1234563218-20261001-ABCDEF123456-01",
  "currency":"PLN","supplier":{"name":"Biuro Rachunkowe Sp. z o.o.","nip":"1234563218"},
  "lines":[{"name":"Accounting","net":"-100.00","vat_rate":"23","vat":"-23.00"}],
  "net_total":"-100.00","vat_total":"-23.00","gross_total":"-123.00",
  "source":{"file":"KOR.pdf","sha256":"` + strings.Repeat("b", 64) + `"}}`)
	out, err = runImportPurchase(t, r, correction, "-", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Corrects:  FV/0412/09/2026 of 2026-09-30\n")
	assert.Contains(t, out, "KSeF:      none (BFK)\n")
	assert.Contains(t, out, "Deduction: lowered by 23.00 PLN in 2026-10, the month it was received\n")

	_, err = runImportPurchase(t, r, "", writeInvoice(t, domesticDoc("FV/0412/09/2026", "c")), "--yes",
		"--replace", "FV/0412/09/2026", "--reason", "re-parsed")
	require.NoError(t, err)
	assert.Equal(t, "books: import-purchase biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026 replacing biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026\n\nReason: re-parsed", lastCommitMessage(t, r))
	assert.NoError(t, r.RequireClean(context.Background()))
}

func TestBooksImportPurchase_DomesticCashMethodAndPay(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "cash")
	out, err := runImportPurchase(t, r, "", writeInvoice(t, domesticDoc("FV/0412/09/2026", "a")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Deduction: 2875.00 PLN as paid (cash method), not before 2026-10-01 (aga books pay)\n")

	require.NoError(t, runPay(t, r, "FV/0412/09/2026", "--date", "2026-10-03", "--amount", "15598.00"))
	assert.Equal(t, "books: pay purchase biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026 15598.00 PLN on 2026-10-03", lastCommitMessage(t, r))
	state, err := loadBooks(r)
	require.NoError(t, err)
	v, _ := state.ledger.VAT(books.NewMonth(2026, 10))
	assert.Equal(t, "2760 115", v.P41.StringFixed(0)+" "+v.P43.StringFixed(0), "deducted when paid")
}

func TestBooksImportPurchase_DomesticPolish(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "accrual")
	withLanguage(t)
	i18n.Set(i18n.PL)
	out, err := runImportPurchase(t, r, "t\n", writeInvoice(t, domesticDoc("FV/0412/09/2026", "a")))
	require.NoError(t, err)
	assert.Contains(t, out, "Dostawca:   Biuro Rachunkowe Sp. z o.o. (NIP 1234563218)\n")
	assert.Contains(t, out, "  2. Fuel: netto 200.00, VAT 46.00 według 23, odliczenie 50% (art. 86a)\n")
	assert.Contains(t, out, "Odliczenie: 2875.00 PLN w 2026-10\n")
}

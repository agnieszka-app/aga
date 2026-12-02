package cmd

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/shopspring/decimal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runBook(t *testing.T, r *repo.Repo, arg, input string, args ...string) (string, error) {
	t.Helper()
	o := &invoiceBookOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", err
	}
	s, out, _ := testStreams(input)
	err := o.run(context.Background(), r, arg, s)
	return out.String(), err
}

func runSkip(t *testing.T, r *repo.Repo, arg string, args ...string) error {
	t.Helper()
	o := &invoiceSkipOptions{}
	parseOpts(t, o, args...)
	s, _, _ := testStreams("")
	return o.run(context.Background(), r, arg, s)
}

// fetchedBooks are issue books with the purchase of the fixture and a sale
// issued elsewhere fetched from KSeF
func fetchedBooks(t *testing.T, xml string) *repo.Repo {
	t.Helper()
	r, f := issueBooks(t, "prod")
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", []byte(xml))
	seedElsewhereSale(t, f)
	_, _, err := runFetch(t, r)
	require.NoError(t, err)
	return r
}

func bookedPurchase(t *testing.T, r *repo.Repo) books.DomesticPurchase {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	for _, p := range state.inputs.DomesticPurchases {
		if p.Invoice.KSeFNumber == purchaseKSeF {
			return p.Invoice
		}
	}
	t.Fatal("the purchase is not in the books")
	return books.DomesticPurchase{}
}

func TestInvoiceBook_Purchase(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	out, err := runBook(t, r, purchaseID, "y\n")
	require.NoError(t, err)
	assert.Contains(t, out, "FV/0412/09/2026")
	assert.Equal(t, "invoice: book "+purchaseID, lastCommitMessage(t, r))
	requireClean(t, r)

	p := bookedPurchase(t, r)
	assert.Equal(t, "Biuro Rachunkowe Sp. z o.o.", p.Supplier.Name)
	assert.Len(t, p.Lines, 4)
	assert.Equal(t, books.DeductFull, p.Lines[0].Deduct())
	assert.Equal(t, purchaseID+".xml", p.Source.File)
	assert.True(t, r.Exists("inputs/purchases/2026/"+purchaseID+".json"))

	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Equal(t, invoices.StateBooked, invoices.PurchaseStatus(recs.Purchases[0], "", invoiceBooks{state.ledger}).State)
	requireVerified(t, r)

	_, err = runBook(t, r, purchaseID, "", "--yes")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" is in the books already; to book it with other choices: aga invoice book "+purchaseID+" --replace --reason")
	assert.Equal(t, "invoice: book "+purchaseID, lastCommitMessage(t, r))
	assert.ErrorContains(t, runSkip(t, r, purchaseID, "--reason", "x"), "is in the books; to take it out of them: aga invoice skip "+purchaseID+" --replace")
}

func TestInvoiceBook_PurchaseChoices(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	_, err := runBook(t, r, "FV/0412/09/2026", "", "--yes", "--line", "2=half", "--line", "1=full", "--fixed-asset", "1", "--deduct-in", "2026-11")
	require.NoError(t, err)
	p := bookedPurchase(t, r)
	assert.True(t, p.Lines[0].FixedAsset)
	assert.Equal(t, books.DeductFull, p.Lines[0].Deduct())
	assert.Equal(t, books.DeductHalf, p.Lines[1].Deduct())
	require.NotNil(t, p.DeductIn)
	assert.Equal(t, "2026-11", p.DeductIn.String())
}

func TestInvoiceBook_Sales(t *testing.T) {
	r, f := issueBooks(t, "prod")
	_, _, err := runIssue(t, r, "", "--yes", "--no-book")
	require.NoError(t, err)
	_, err = runBook(t, r, issued, "")
	require.NoError(t, err)
	number := f.Invoices()[0].KSeFNumber
	assert.Equal(t, "invoice: book FV/2026/10/001 (KSeF "+number+")", lastCommitMessage(t, r))
	assert.Equal(t, invoices.StateOutstanding, issueState(t, r))
	_, err = runBook(t, r, issued, "")
	assert.ErrorContains(t, err, "is in the books already")

	r = fetchedBooks(t, string(purchaseFixture(t)))
	_, err = runBook(t, r, "123/092026/5", "y\n")
	require.NoError(t, err, "a sale issued elsewhere books from the XML fetch stored")
	assert.Equal(t, "invoice: book 123/092026/5 (KSeF "+elsewhereKSeF+")", lastCommitMessage(t, r))
	_, err = runBook(t, r, issued, "")
	assert.ErrorContains(t, err, "was not sent; send and book it with aga invoice issue FV/2026/10/001")
}

func TestInvoiceBook_Refusals(t *testing.T) {
	zal := strings.Replace(string(purchaseFixture(t)), "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>ZAL</RodzajFaktury>", 1)
	r := fetchedBooks(t, zal)
	_, err := runBook(t, r, purchaseID, "", "--yes")
	assert.ErrorContains(t, err, "aga cannot book purchase "+purchaseID+": it is a ZAL invoice")
	assert.ErrorContains(t, err, "aga invoice skip "+purchaseID)

	r = fetchedBooks(t, string(purchaseFixture(t)))
	_, err = runBook(t, r, purchaseID, "", "--yes", "--line", "9=half")
	assert.ErrorContains(t, err, "has no line 9; it has 4")
	_, err = runBook(t, r, purchaseID, "", "--yes", "--line", "1=some")
	assert.ErrorContains(t, err, `--line: "1=some": use N=full, N=half or N=none for the deduction and N=asset or N=noasset`)
	_, err = runBook(t, r, purchaseID, "", "--yes", "--line", "4=half")
	assert.ErrorContains(t, err, "has no VAT to deduct", "an exempt line")
	_, err = runBook(t, r, purchaseID, "n\n")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" is not booked")
	_, err = runBook(t, r, "FV/9", "")
	assert.ErrorContains(t, err, "there is no invoice FV/9 to book")

	// a record from the test environment
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	rec := recs.Purchases[0]
	rec.Environment = "test"
	require.NoError(t, writeRecord(r, rec.Path(), rec))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "test record", ""))
	_, err = runBook(t, r, purchaseID, "", "--yes")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" came from the KSeF test environment, but these books use KSeF prod")
	requireClean(t, r)

	storeKSeF(t, r, "test", &types.KSeFCredentials{Token: sendToken})
	_, err = runBook(t, r, purchaseID, "", "--yes")
	assert.NoError(t, err, "trial books take it")
}

func TestInvoiceSkip(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	require.NoError(t, runSkip(t, r, purchaseID, "--reason", "private purchase"))
	assert.Equal(t, "invoice: skip "+purchaseID+"\n\nReason: private purchase", lastCommitMessage(t, r))
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.NotNil(t, recs.Purchases[0].Skip)
	assert.Equal(t, "private purchase", recs.Purchases[0].Skip.Reason)

	_, err = runBook(t, r, purchaseID, "", "--yes")
	assert.ErrorContains(t, err, "is skipped (private purchase); undo it with aga invoice skip "+purchaseID+" --undo")

	require.NoError(t, runSkip(t, r, purchaseID, "--undo"))
	assert.Equal(t, "invoice: unskip "+purchaseID, lastCommitMessage(t, r))
	recs, err = invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	assert.Nil(t, recs.Purchases[0].Skip)

	require.NoError(t, runSkip(t, r, "123/092026/5", "--reason", "a test invoice of the old program"))
	recs, err = invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	assert.Equal(t, "a test invoice of the old program", recs.KSeFSales[0].Skip.Reason)
	requireVerified(t, r)

	assert.ErrorContains(t, runSkip(t, r, "FV/9", "--reason", "x"), "there is no invoice FV/9")
}

const infaktKSeF = "5555555555-20261005-0A1B2C3D4E5F-7C"

// infaktSale is the anonymized inFakt invoice of the fa3 tests (infaktXML):
// 001/092026/1 for September, issued on 5 October
func infaktSale(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(infaktXML)
	require.NoError(t, err)
	return string(data)
}

// storeFetchedSale stores a sale issued elsewhere as invoice fetch keeps it:
// its record, with the hash and service end of xml, and xml in documents/
func storeFetchedSale(t *testing.T, r *repo.Repo, number, xml string) invoices.KSeFSaleRecord {
	t.Helper()
	peek, err := fa3.PeekSale([]byte(xml))
	require.NoError(t, err)
	k := invoices.KSeFSaleRecord{Schema: invoices.SchemaKSeFSale, KSeFNumber: infaktKSeF, Environment: "prod",
		Number: number, IssueDate: books.NewDate(2026, 10, 5), Buyer: invoices.KSeFSaleBuyer{Name: "UAB Example", Identifier: "LT123456789012"},
		Net: books.NewMoney(decimal.RequireFromString("8000")), Currency: "EUR",
		XMLSHA256: ksef.SHA256Hex([]byte(xml)), ServiceEnd: &peek.ServiceEnd}
	require.NoError(t, writeRecord(r, k.Path(), k))
	require.NoError(t, r.EnsureAttribute(repo.DocumentsAttribute))
	require.NoError(t, r.WriteFile(k.XMLPath(), []byte(xml)))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "fetched "+number, ""))
	return k
}

func TestInvoiceBook_FetchedSale(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	xml := infaktSale(t)
	storeFetchedSale(t, r, "001/092026/1", xml)

	out, err := runBook(t, r, "001/092026/1", "y\n")
	require.NoError(t, err)
	assert.Contains(t, out, "Invoice:   001/092026/1, issued 2026-10-05")
	assert.Contains(t, out, "KSeF:      "+infaktKSeF)
	assert.Contains(t, out, "the invoice is marked metoda kasowa (P_16) and your invoice profile is not")
	assert.NotContains(t, out, "Not in the books")
	assert.Equal(t, "invoice: book 001/092026/1 (KSeF "+infaktKSeF+")", lastCommitMessage(t, r))
	requireClean(t, r)

	read, err := fa3.ReadSale([]byte(xml), "001-092026-1.xml")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	sale, ok := state.findSale("001/092026/1")
	require.True(t, ok)
	want, err := json.Marshal(read.Invoice)
	require.NoError(t, err)
	got, err := json.Marshal(sale.Invoice)
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(got), "the books hold what ReadSale read")
	assert.Equal(t, "001-092026-1.xml", sale.Meta.SourceFile)
	require.NotNil(t, sale.Rates)
	for _, p := range []string{"inputs/sales/2026/001-092026-1.json", "inputs/sales/2026/001-092026-1.meta.json",
		"inputs/sales/2026/001-092026-1.rates.json", "inputs/ksef/001-092026-1.json", "documents/sales/2026/001-092026-1.xml"} {
		assert.True(t, r.Exists(p), p)
	}
	assert.False(t, r.Exists("documents/sales/2026/001-092026-1.ksef.json"), "no submission: aga did not send it")
	recorded := false
	for _, k := range state.inputs.KSeF {
		recorded = recorded || (k.Invoice == "001/092026/1" && k.KSeFNumber == infaktKSeF)
	}
	assert.True(t, recorded, "the KSeF number comes from the record")

	_, err = runBook(t, r, "001/092026/1", "")
	assert.ErrorContains(t, err, "invoice 001/092026/1 is in the books already")
	_, err = runBook(t, r, infaktKSeF, "")
	assert.ErrorContains(t, err, "is in the books already", "found by its KSeF number too")
}

func TestInvoiceBook_FetchedSaleChoices(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
	_, err := runBook(t, r, "001/092026/1", "", "--yes", "--item-rate", "1=8.5", "--entered-on", "2026-10-06")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	sale, ok := state.findSale("001/092026/1")
	require.True(t, ok)
	require.Len(t, sale.Rates.Items, 1)
	assert.Equal(t, "0.085", sale.Rates.Items[0].Rate.String())
	require.NotNil(t, sale.Meta.EnteredOn)
	assert.Equal(t, "2026-10-06", sale.Meta.EnteredOn.String())
}

func TestInvoiceBook_FetchedSalePreview(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	xml := strings.Replace(infaktSale(t), "<tns:P_8B>1</tns:P_8B><tns:P_9A>8000</tns:P_9A>",
		"<tns:P_8A>godz.</tns:P_8A><tns:P_8B>10</tns:P_8B><tns:P_9A>1000</tns:P_9A><tns:P_10>2000</tns:P_10>", 1)
	xml = strings.Replace(xml, "</tns:Fa>", "</tns:Fa><tns:Stopka><tns:Informacje><tns:StopkaFaktury>Dziękujemy</tns:StopkaFaktury></tns:Informacje></tns:Stopka>", 1)
	storeFetchedSale(t, r, "001/092026/1", xml)
	out, err := runBook(t, r, "001/092026/1", "n\n")
	assert.ErrorContains(t, err, "import cancelled")
	assert.Contains(t, out, "Note: line 1 is booked as 1 × 8000.00; the invoice says quantity 10 godz., price 1000, discount 2000")
	assert.Contains(t, out, "Not in the books: Stopka")
	assert.Contains(t, out, "1. Usługi tworzenia oprogramowania / Software development services: 1 × 8000.00 EUR")
	requireClean(t, r)
}

func TestInvoiceBook_FetchedSaleRefusals(t *testing.T) {
	t.Run("skipped", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
		require.NoError(t, runSkip(t, r, "001/092026/1", "--reason", "a client's test"))
		_, err := runBook(t, r, "001/092026/1", "", "--yes")
		assert.ErrorContains(t, err, "invoice 001/092026/1 is skipped (a client's test); undo it with aga invoice skip 001/092026/1 --undo")
	})
	t.Run("no XML yet", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		addKSeFSale(t, r, "123/092026/5", "2026-10-05")
		_, err := runBook(t, r, "123/092026/5", "", "--yes")
		assert.ErrorContains(t, err, "invoice 123/092026/5 has no XML in the books yet; download it with aga invoice fetch")
	})
	t.Run("XML changed after fetch", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		k := storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
		require.NoError(t, r.WriteFile(k.XMLPath(), []byte(strings.Replace(infaktSale(t), ">8000<", ">8001<", 1))))
		require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "edit", ""))
		_, err := runBook(t, r, "001/092026/1", "", "--yes")
		assert.ErrorContains(t, err, "is not the XML KSeF gave for invoice 001/092026/1")
	})
	t.Run("another number in the XML", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		storeFetchedSale(t, r, "001/092026/9", infaktSale(t))
		_, err := runBook(t, r, "001/092026/9", "", "--yes")
		assert.ErrorContains(t, err, "the XML of invoice 001/092026/9 gives the number 001/092026/1 (Fa/P_2)")
	})
	t.Run("written by aga", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		storeFetchedSale(t, r, "001/092026/1", strings.Replace(infaktSale(t), "<tns:SystemInfo>inFakt</tns:SystemInfo>", "<tns:SystemInfo>Agnieszka (aga) 1.0.0</tns:SystemInfo>", 1))
		_, err := runBook(t, r, "001/092026/1", "", "--yes")
		assert.ErrorContains(t, err, "aga has not recorded when KSeF accepted invoice 001/092026/1; run aga invoice fetch, then aga invoice book 001/092026/1 again")
	})
	t.Run("a JPK marker", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		storeFetchedSale(t, r, "001/092026/1", strings.Replace(infaktSale(t), "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>", 1))
		_, err := runBook(t, r, "001/092026/1", "", "--yes")
		assert.ErrorContains(t, err, "aga cannot book invoice 001/092026/1 from its XML:\n  Fa/FaWiersz/GTU: it carries a JPK_V7M marker")
		assert.ErrorContains(t, err, "file the JPK_V7M of its month from another program")
		assert.NotContains(t, err.Error(), "invoice skip", "skipping would drop a real sale's revenue")
	})
	t.Run("another refusal", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		storeFetchedSale(t, r, "001/092026/1", strings.Replace(infaktSale(t), "<tns:KodUE>LT</tns:KodUE>", "<tns:KodUE>XI</tns:KodUE>", 1))
		_, err := runBook(t, r, "001/092026/1", "", "--yes")
		assert.ErrorContains(t, err, "the buyer's VAT prefix is XI")
		assert.ErrorContains(t, err, "book it from its PDF with aga books import <invoice.json> --ksef-number "+infaktKSeF+", or leave it out with aga invoice skip 001/092026/1")
	})
	t.Run("a test environment", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		k := storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
		k.Environment = "test"
		require.NoError(t, writeRecord(r, k.Path(), k))
		require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "test record", ""))
		_, err := runBook(t, r, "001/092026/1", "", "--yes")
		assert.ErrorContains(t, err, "invoice 001/092026/1 came from the KSeF test environment, but these books use KSeF prod")
	})
	t.Run("flags of another kind", func(t *testing.T) {
		r, _ := issueBooks(t, "prod")
		storeFetchedSale(t, r, "001/092026/1", infaktSale(t))
		_, err := runBook(t, r, "001/092026/1", "", "--yes", "--line", "1=half")
		assert.ErrorContains(t, err, "--line, --fixed-asset and --deduct-in are for purchases; 001/092026/1 is a sale")

		r = fetchedBooks(t, string(purchaseFixture(t)))
		_, err = runBook(t, r, purchaseID, "", "--yes", "--item-rate", "1=8.5")
		assert.ErrorContains(t, err, "--rate, --item-rate, --entered-on and --pit are for a sale issued elsewhere; "+purchaseID+" is a purchase")
		_, err = runBook(t, r, issued, "", "--item-rate", "1=8.5")
		assert.ErrorContains(t, err, "invoice FV/2026/10/001 is one aga issues: its booking choices are in its record")
	})
}

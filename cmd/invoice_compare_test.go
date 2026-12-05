package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// infaktNumbering is the numbering of the inFakt fixture's 001/092026/1
const infaktNumbering = "{nnn}/{mm:service}{yyyy:service}/1"

// runCompare runs invoice compare arg and fails when it changes the books:
// a file, or a commit
func runCompare(t *testing.T, r *repo.Repo, arg string) (string, error) {
	t.Helper()
	ctx := context.Background()
	head, err := r.HeadCommit(ctx)
	require.NoError(t, err)
	s, out, _ := testStreams("")
	err = runInvoiceCompare(ctx, r, arg, s)
	after, herr := r.HeadCommit(ctx)
	require.NoError(t, herr)
	assert.Equal(t, head, after, "invoice compare commits nothing")
	requireClean(t, r)
	return out.String(), err
}

// readOnlyKSeF makes the books' KSeF access one that only reads, as books
// kept next to another program that issues the invoices have
func readOnlyKSeF(t *testing.T, r *repo.Repo) {
	t.Helper()
	c, err := books.LoadConfig(r.FS())
	require.NoError(t, err)
	c.KSeF = &books.KSeFConfig{Environment: "prod", ReadOnly: true}
	data, err := books.MarshalDocument(c)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.ConfigFile, data))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "config: ksef prod read-only", ""))
}

// compareBooks are books with read-only KSeF access and invoicing set up
// from the inFakt fixture, with its numbering and its buyer as uab-example
func compareBooks(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooks(t)
	readOnlyKSeF(t, r)
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example", "--numbering", infaktNumbering)
	require.NoError(t, err)
	return r
}

// storeElsewhere stores xml as invoice fetch keeps a sale issued elsewhere:
// its number, issue date and currency read from the XML, accepted by KSeF at
// hour of its issue day; the record names the buyer without its country
func storeElsewhere(t *testing.T, r *repo.Repo, xml string, hour int) invoices.KSeFSaleRecord {
	t.Helper()
	leaves, err := fa3.Leaves([]byte(xml))
	require.NoError(t, err)
	v := map[string]string{}
	for _, l := range leaves {
		v[l.Path] = l.Value
	}
	issue, err := books.ParseDate(v["Fa/P_1"])
	require.NoError(t, err)
	peek, err := fa3.PeekSale([]byte(xml))
	require.NoError(t, err)
	at := issue.Time().Add(time.Duration(hour) * time.Hour)
	k := invoices.KSeFSaleRecord{Schema: invoices.SchemaKSeFSale, Environment: "prod",
		KSeFNumber: fmt.Sprintf("5555555555-%s-%012d-00", strings.ReplaceAll(issue.String(), "-", ""), hour),
		Number:     v["Fa/P_2"], IssueDate: issue, Buyer: invoices.KSeFSaleBuyer{Name: v["Podmiot2/DaneIdentyfikacyjne/Nazwa"], Identifier: peek.BuyerNumber},
		Net: books.NewMoney(decimal.RequireFromString("8000")), Currency: v["Fa/KodWaluty"],
		XMLSHA256: ksef.SHA256Hex([]byte(xml)), ServiceEnd: &peek.ServiceEnd, AcceptedAt: &at}
	require.NoError(t, writeRecord(r, k.Path(), k))
	require.NoError(t, r.EnsureAttribute(repo.DocumentsAttribute))
	require.NoError(t, r.WriteFile(k.XMLPath(), []byte(xml)))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "fetched "+k.Number, ""))
	return k
}

// matchingInFakt is the inFakt fixture as aga's invoice for its sale says
// it, but for amounts written without decimals: not metoda kasowa, no rate
// on its np II line
func matchingInFakt(t *testing.T) string {
	t.Helper()
	xml := strings.Replace(infaktSale(t), "<tns:P_16>1</tns:P_16>", "<tns:P_16>2</tns:P_16>", 1)
	return strings.Replace(xml, "<tns:KursWaluty>4.3745</tns:KursWaluty>", "", 1)
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../internal/fa3/testdata/" + name)
	require.NoError(t, err)
	return string(data)
}

func TestInvoiceCompare_Match(t *testing.T) {
	r := compareBooks(t)
	storeElsewhere(t, r, matchingInFakt(t), 10)
	out, err := runCompare(t, r, "001/092026/1")
	require.NoError(t, err)
	assert.Equal(t, `FA(3) 001/092026/1: the invoices match; 4 field(s) written differently
  Fa/P_13_9 (net of services taxed in the EU buyer's country (np II)): aga 8000.00, the other invoice 8000 (written differently)
  Fa/P_15 (amount due): aga 8000.00, the other invoice 8000 (written differently)
  Fa/FaWiersz[1]/P_9A (net unit price): aga 8000.00, the other invoice 8000 (written differently)
  Fa/FaWiersz[1]/P_11 (net amount of the line): aga 8000.00, the other invoice 8000 (written differently)
`, out)

	// found by its KSeF number too
	k, ok := findKSeFSale(mustRecords(t, r), "001/092026/1")
	require.True(t, ok)
	byID, err := runCompare(t, r, k.KSeFNumber)
	require.NoError(t, err)
	assert.Equal(t, out, byID)
}

func mustRecords(t *testing.T, r *repo.Repo) invoices.Records {
	t.Helper()
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	return recs
}

// the real inFakt invoice: metoda kasowa where the profile has none, and a
// rate on its np II line, which aga does not write
func TestInvoiceCompare_RealInFakt(t *testing.T) {
	r := compareBooks(t)
	storeElsewhere(t, r, infaktSale(t), 10)
	out, err := runCompare(t, r, "001/092026/1")
	require.NoError(t, err)
	assert.Contains(t, out, "FA(3) 001/092026/1: 1 field(s) differ, 1 element(s) only in the other invoice; 4 field(s) written differently\n")
	assert.Contains(t, out, "  Fa/Adnotacje/P_16 (cash method): aga 2, the other invoice 1\n")
	assert.Contains(t, out, "  Fa/FaWiersz[1]/KursWaluty (exchange rate): only in the other invoice, 4.3745\n")
}

func TestInvoiceCompare_DueDate(t *testing.T) {
	r := compareBooks(t)
	storeElsewhere(t, r, strings.Replace(matchingInFakt(t), "<tns:Termin>2026-10-19</tns:Termin>", "<tns:Termin>2026-11-04</tns:Termin>", 1), 10)
	out, err := runCompare(t, r, "001/092026/1")
	require.NoError(t, err)
	assert.Contains(t, out, "FA(3) 001/092026/1: 1 field(s) differ; 4 field(s) written differently\n")
	assert.Contains(t, out, "  Fa/Platnosc/TerminPlatnosci[1]/Termin (due date): aga 2026-10-19, the other invoice 2026-11-04\n")
}

// two invoices of one client for one month, issued the same day: each is
// numbered as if the later one were not there yet
func TestInvoiceCompare_TwoInOneMonth(t *testing.T) {
	r := compareBooks(t)
	first := matchingInFakt(t)
	second := strings.Replace(first, "<tns:P_2>001/092026/1</tns:P_2>", "<tns:P_2>002/092026/1</tns:P_2>", 1)
	storeElsewhere(t, r, first, 10)
	storeElsewhere(t, r, second, 11)
	for _, number := range []string{"001/092026/1", "002/092026/1"} {
		out, err := runCompare(t, r, number)
		require.NoError(t, err)
		assert.Contains(t, out, "FA(3) "+number+": the invoices match", "the second needs no --again, the first ignores the later one")
	}
}

// aga's numbering may give a number a later invoice holds: it is said
func TestInvoiceCompare_TakenNumber(t *testing.T) {
	r := compareBooks(t)
	other := strings.Replace(matchingInFakt(t), "<tns:P_2>001/092026/1</tns:P_2>", "<tns:P_2>K/7</tns:P_2>", 1)
	storeElsewhere(t, r, other, 9)
	storeElsewhere(t, r, matchingInFakt(t), 10)
	out, err := runCompare(t, r, "K/7")
	require.NoError(t, err)
	assert.Contains(t, out, "FA(3) K/7: 1 field(s) differ; 4 field(s) written differently\n  aga's numbering gives 001/092026/1, which another invoice in the books holds\n")
	assert.Contains(t, out, "  Fa/P_2 (invoice number): aga 001/092026/1, the other invoice K/7\n")
}

// an inFakt invoice in USD to a buyer outside the EU (np I)
func TestInvoiceCompare_USD(t *testing.T) {
	r := newTestBooks(t)
	readOnlyKSeF(t, r)
	usd := fixture(t, "sale-np-i-usd.xml")
	path := writeTemp(t, "usd.xml", usd)
	_, _, err := runInvoiceSetup(t, r, "--from", path, "--client-id", "acme-us", "--numbering", infaktNumbering)
	require.NoError(t, err)
	storeElsewhere(t, r, usd, 10)
	out, err := runCompare(t, r, "002/092026/1")
	require.NoError(t, err)
	assert.NotContains(t, out, "Fa/KodWaluty", "the client's currency is the invoice's")
	assert.Contains(t, out, "  Fa/P_13_8 (net taxed outside Poland (np I)): aga 8000.00, the other invoice 8000 (written differently)\n")
	assert.Contains(t, out, "  Fa/P_2 (invoice number): aga 001/092026/1, the other invoice 002/092026/1\n", "the first invoice of the month in these books")
	assert.Contains(t, out, "  Fa/Adnotacje/P_18 (reverse charge): aga 1, the other invoice 2\n")
}

// writeTemp writes data to a file of its own outside the books
func writeTemp(t *testing.T, name, data string) string {
	t.Helper()
	path := t.TempDir() + "/" + name
	require.NoError(t, os.WriteFile(path, []byte(data), 0o644))
	return path
}

// polishCompareBooks are compareBooks with a PLN account and the Polish
// client acme (NIP 5260250274) of the domestic fixtures, under the VAT
// method given
func polishCompareBooks(t *testing.T, vatMethod string) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", vatMethod)
	readOnlyKSeF(t, r)
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example", "--numbering", "FV/{yyyy:service}/{mm:service}/{nnn}")
	require.NoError(t, err)
	polishEntries(fakeWhiteList(t))
	_, err = runProfileSet(t, r, "--currency", "PLN", "--bank-account", listedPLN)
	require.NoError(t, err)
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--id", "acme", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	return r
}

// a Polish invoice in PLN: its first line's price taken, the VAT per rate
// figured from it; its other lines are not in the client's template; the
// metoda kasowa mark follows the books' VAT method
func TestInvoiceCompare_PolishPLN(t *testing.T) {
	for _, method := range []string{"accrual", "cash"} {
		t.Run(method, func(t *testing.T) {
			r := polishCompareBooks(t, method)
			storeElsewhere(t, r, fixture(t, "sale-domestic-mf-shape.xml"), 10)
			out, err := runCompare(t, r, "FV/2026/10/007")
			require.NoError(t, err)
			assert.Contains(t, out, "  Fa/P_13_1 (net at 23%): aga 1000.00, the other invoice 1600.00\n")
			assert.Contains(t, out, "  Fa/P_14_1 (VAT at 23%): aga 230.00, the other invoice 368.00\n")
			assert.Contains(t, out, "  Fa/FaWiersz[2]/P_9A (net unit price): only in the other invoice, 500.00\n")
			if method == "cash" {
				assert.Contains(t, out, "  Fa/Adnotacje/P_16 (cash method): aga 1, the other invoice 2\n")
			} else {
				assert.NotContains(t, out, "P_16")
			}
		})
	}
}

// a Polish invoice in EUR: NBP's rate asked for its VAT in PLN
func TestInvoiceCompare_PolishEUR(t *testing.T) {
	t.Setenv(nbp.BaseURLEnv, fakeNBP(t).BaseURL)
	r := polishCompareBooks(t, "accrual")
	_, _, err := runClientSetTable(t, r, nil, "acme", "--currency", "EUR", "--vat-in-pln")
	require.NoError(t, err)
	booksToday = func() books.Date { return books.NewDate(2026, 11, 10) }
	xml := strings.Replace(fixture(t, "domestic-eur-vat-in-pln.xml"), "Agnieszka (aga) test", "Inny program", 1)
	storeElsewhere(t, r, xml, 10)
	out, err := runCompare(t, r, "FV/2026/10/009")
	require.NoError(t, err)
	assert.NotContains(t, out, "KodWaluty")
	// the fixture was written at another rate than the fake NBP's
	assert.Contains(t, out, "  Fa/FaWiersz[1]/KursWaluty (exchange rate): aga 4.2030, the other invoice 4.2567\n")
	assert.Contains(t, out, "  Fa/P_14_1W (VAT at 23% in PLN): aga 966.69, the other invoice 979.04\n")
	assert.Contains(t, out, "  Fa/Platnosc/RachunekBankowy[2]/NrRB (bank account): aga 27114020040000300201355387, the other invoice PL27114020040000300201355387\n", "the PLN account for the VAT")
}

func TestInvoiceCompare_Refusals(t *testing.T) {
	r := compareBooks(t)
	_, err := runCompare(t, r, "NOPE/1")
	assert.EqualError(t, err, "no invoice NOPE/1 fetched from KSeF; see aga invoice list, or fetch it with aga invoice fetch")

	// a sale whose XML fetch has not brought yet
	k := storeElsewhere(t, r, matchingInFakt(t), 10)
	k.XMLSHA256, k.ServiceEnd = "", nil
	require.NoError(t, writeRecord(r, k.Path(), k))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "no XML", ""))
	_, err = runCompare(t, r, "001/092026/1")
	assert.EqualError(t, err, "invoice 001/092026/1 has no XML in the books yet; download it with aga invoice fetch")

	// an invoice aga wrote, fetched or a draft
	storeElsewhere(t, r, fixture(t, "np-i-usd.xml"), 10)
	_, err = runCompare(t, r, "FV/2026/10/010")
	assert.EqualError(t, err, "invoice FV/2026/10/010 is aga's: there is nothing to compare it with")

	// a correction
	kor := strings.Replace(fixture(t, "correction-increase.xml"), "Agnieszka (aga) test", "Inny program", 1)
	storeElsewhere(t, r, kor, 11)
	number := fa3Value(t, kor, "Fa/P_2")
	_, err = runCompare(t, r, number)
	assert.EqualError(t, err, "invoice "+number+" is a correction: aga compares invoices only")

	// an XML aga cannot read as a draft: np I to an EU VAT ID
	crossed := strings.Replace(matchingInFakt(t), "<tns:P_2>001/092026/1</tns:P_2>", "<tns:P_2>003/092026/1</tns:P_2>", 1)
	crossed = strings.Replace(strings.Replace(crossed, "<tns:P_13_9>", "<tns:P_13_8>", 1), "</tns:P_13_9>", "</tns:P_13_8>", 1)
	crossed = strings.Replace(crossed, "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np I</tns:P_12>", 1)
	storeElsewhere(t, r, crossed, 12)
	_, err = runCompare(t, r, "003/092026/1")
	assert.ErrorContains(t, err, "aga cannot compare invoice 003/092026/1: ")
	assert.ErrorContains(t, err, `Fa/FaWiersz[1]/P_12 is "np I", aga reads only "np II"`)
}

// a draft aga made is no invoice issued elsewhere
func TestInvoiceCompare_Draft(t *testing.T) {
	r := setupBooks(t)
	_, err := runNew(t, r, "--client", "uab-example")
	require.NoError(t, err)
	_, err = runCompare(t, r, "FV/2026/10/001")
	assert.EqualError(t, err, "invoice FV/2026/10/001 is aga's: there is nothing to compare it with")
}

func fa3Value(t *testing.T, xml, path string) string {
	t.Helper()
	leaves, err := fa3.Leaves([]byte(xml))
	require.NoError(t, err)
	for _, l := range leaves {
		if l.Path == path {
			return l.Value
		}
	}
	t.Fatalf("no %s", path)
	return ""
}

func TestInvoiceCompare_NoProfileOrClient(t *testing.T) {
	r := newTestBooks(t)
	readOnlyKSeF(t, r)
	k := storeElsewhere(t, r, matchingInFakt(t), 10)
	_, err := runCompare(t, r, "001/092026/1")
	assert.EqualError(t, err, `the books have no invoice profile; set it up from this invoice with aga invoice setup --from `+k.XMLPath()+` --numbering "…" (your numbering, such as {n}/{mm}/{yyyy})`)

	// a profile, but no client is the buyer
	usd := writeTemp(t, "usd.xml", fixture(t, "sale-np-i-usd.xml"))
	_, _, err = runInvoiceSetup(t, r, "--from", usd, "--client-id", "acme-us", "--numbering", infaktNumbering)
	require.NoError(t, err)
	_, err = runCompare(t, r, "001/092026/1")
	assert.EqualError(t, err, "no client is the buyer UAB Example; add it from this invoice with aga invoice client add --from "+k.XMLPath())

	// two clients are
	_, err = runClientAdd(t, r, "--from", infaktXML, "--id", "uab-a")
	require.NoError(t, err)
	_, err = runClientAdd(t, r, "--from", infaktXML, "--id", "uab-b")
	require.NoError(t, err)
	_, err = runCompare(t, r, "001/092026/1")
	assert.EqualError(t, err, "clients uab-a, uab-b are all the buyer UAB Example: aga cannot tell which one this invoice is for")
}

func TestInvoiceCompare_Polish(t *testing.T) {
	r := compareBooks(t)
	storeElsewhere(t, r, infaktSale(t), 10)
	i18n.Set(i18n.PL)
	defer i18n.Set(i18n.EN)
	out, err := runCompare(t, r, "001/092026/1")
	require.NoError(t, err)
	assert.Contains(t, out, "FA(3) 001/092026/1: 1 pole się różni, 1 element tylko w drugiej fakturze; 4 pola zapisane inaczej\n")
	assert.Contains(t, out, "  Fa/Adnotacje/P_16 (metoda kasowa): aga 2, druga faktura 1\n")
	assert.Contains(t, out, "  Fa/FaWiersz[1]/KursWaluty (kurs waluty): tylko w drugiej fakturze, 4.3745\n")
}

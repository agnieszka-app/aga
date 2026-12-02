package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the purchases walkBooks fetches, in the order KSeF received them
const (
	walkFirst  = "biuro-rachunkowe-sp-z-o-o--FV-0500-10-2026" // received 1 October
	walkSecond = purchaseID                                   // 3 October
	walkThird  = "biuro-rachunkowe-sp-z-o-o--FV-0600-10-2026" // 4 October
)

// walkBooks are issue books with three purchases of the supplier fetched
// from KSeF, seeded out of order, and a sale issued elsewhere; xml changes
// the second purchase's XML
func walkBooks(t *testing.T, second func(string) string) *repo.Repo {
	t.Helper()
	r, _ := walkBooksFetched(t, second)
	return r
}

// walkBooksFetched is walkBooks with what the fetch printed
func walkBooksFetched(t *testing.T, second func(string) string) (*repo.Repo, string) {
	t.Helper()
	r, f := issueBooks(t, "prod")
	fixture := string(purchaseFixture(t))
	add := func(number, ksefNumber string, day int, xml string) {
		f.AddPurchase(fake.Purchase{KSeFNumber: ksefNumber, InvoiceNumber: number, SellerNIP: "1234563218",
			SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN", IssueDate: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
			Invoicing: time.Date(2026, 10, day, 9, 0, 0, 0, time.UTC), Net: "816.66", VAT: "161.33", Gross: "977.99",
			XML: []byte(strings.Replace(xml, "<P_2>FV/0412/09/2026</P_2>", "<P_2>"+number+"</P_2>", 1))})
	}
	add("FV/0600/10/2026", "1234563218-20261004-0A1B2C3D4E5F-03", 4, fixture)
	add("FV/0412/09/2026", purchaseKSeF, 3, second(fixture))
	add("FV/0500/10/2026", "1234563218-20261001-0A1B2C3D4E5F-02", 1, fixture)
	seedElsewhereSale(t, f)
	out, _, err := runFetch(t, r)
	require.NoError(t, err)
	return r, out
}

func same(xml string) string { return xml }

func runWalk(t *testing.T, r *repo.Repo, input string, args ...string) (string, error) {
	t.Helper()
	o := &invoiceBookOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", err
	}
	s, out, _ := testStreams(input)
	s = withPrompter(s)
	err := o.walk(context.Background(), r, s)
	return out.String(), err
}

// lastSubjects are the subjects of the last n commits, oldest first
func lastSubjects(t *testing.T, r *repo.Repo, n int) []string {
	t.Helper()
	history, err := r.History(context.Background())
	require.NoError(t, err)
	var out []string
	for i := n - 1; i >= 0; i-- {
		out = append(out, history[i].Subject)
	}
	return out
}

func TestInvoiceBookWalk(t *testing.T) {
	r := walkBooks(t, same)
	fetched := head(t, r)
	out, err := runWalk(t, r, "1=half\ny\ns\nprivate purchase\nN\n")
	require.NoError(t, err)

	first, second, third := strings.Index(out, "Purchase:  FV/0500/10/2026"), strings.Index(out, "Purchase:  FV/0412/09/2026"), strings.Index(out, "Purchase:  FV/0600/10/2026")
	require.True(t, first >= 0 && second >= 0 && third >= 0, out)
	assert.True(t, first < second && second < third, "oldest first by the day KSeF received them")
	assert.Contains(t, out, "Purchase 1 of 3\n")
	assert.Contains(t, out, "\nPurchase 3 of 3\n")
	assert.Contains(t, out, "Book it? y book, s skip, N not now, q stop, or changes")
	assert.Equal(t, []string{"invoice: book " + walkFirst, "invoice: skip " + walkSecond}, lastSubjects(t, r, 2))
	history, err := r.History(context.Background())
	require.NoError(t, err)
	assert.Equal(t, fetched, history[2].Hash, "one commit each")
	assert.Contains(t, out, "Booked: 1, skipped: 1, left: 1 (aga invoice list --todo):\n  "+walkThird+" (not now)\n")
	requireClean(t, r)
	requireVerified(t, r)

	state, err := loadBooks(r)
	require.NoError(t, err)
	require.Len(t, state.inputs.DomesticPurchases, 1)
	assert.Equal(t, "half", state.inputs.DomesticPurchases[0].Invoice.Lines[0].Deduct())
	assert.NotNil(t, skipRecord(t, r).Skip)

	// the one left is the walk's only purchase now
	out, err = runWalk(t, r, "y\n")
	require.NoError(t, err)
	assert.Contains(t, out, "Purchase 1 of 1\n")
	assert.Contains(t, out, "✓ booked: 1, skipped: 0; no fetched purchase waits\n")

	// nothing waits but the sale issued elsewhere, which is booked by number
	out, err = runWalk(t, r, "")
	require.NoError(t, err)
	assert.Equal(t, "No fetched purchase waits to be booked. Sales issued elsewhere wait, each booked by its number:\n  aga invoice book 123/092026/5\n", out)
	require.NoError(t, runSkip(t, r, "123/092026/5", "--reason", "x"))
	out, err = runWalk(t, r, "")
	require.NoError(t, err)
	assert.Equal(t, "No fetched purchase waits to be booked; aga invoice fetch brings new ones from KSeF.\n", out)
}

func TestInvoiceBookWalk_StopAndEnd(t *testing.T) {
	r := walkBooks(t, same)
	fetched := head(t, r)
	out, err := runWalk(t, r, "q\n")
	require.NoError(t, err)
	assert.Equal(t, fetched, head(t, r), "nothing committed")
	assert.NotContains(t, out, "Purchase 2 of 3")
	assert.Contains(t, out, "Booked: 0, skipped: 0, left: 3 (aga invoice list --todo):\n  "+walkFirst+" (stopped)\n  "+walkSecond+" (not reached)\n  "+walkThird+" (not reached)\n")

	// the end of input in the middle ends the walk, normally
	out, err = runWalk(t, r, "y\n")
	require.NoError(t, err)
	assert.Equal(t, "invoice: book "+walkFirst, lastSubjects(t, r, 1)[0])
	assert.Contains(t, out, "Booked: 1, skipped: 0, left: 2 (aga invoice list --todo):\n  "+walkSecond+" (end of input)\n  "+walkThird+" (not reached)\n")

	// the end of input in the reason skips nothing
	out, err = runWalk(t, r, "s\n")
	require.NoError(t, err)
	assert.Nil(t, skipRecord(t, r).Skip)
	assert.Contains(t, out, walkSecond+" (end of input)")
	requireClean(t, r)
}

func TestInvoiceBookWalk_Unsupported(t *testing.T) {
	r := walkBooks(t, func(xml string) string {
		return strings.Replace(xml, "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>ZAL</RodzajFaktury>", 1)
	})
	out, err := runWalk(t, r, "y\ny\n")
	require.NoError(t, err)
	assert.Contains(t, out, "aga cannot book purchase "+walkSecond+": it is a ZAL invoice")
	assert.Contains(t, out, "leave it out with aga invoice skip "+walkSecond+" --reason")
	assert.Contains(t, out, "Purchase 3 of 3\n", "the walk goes on")
	assert.Equal(t, []string{"invoice: book " + walkFirst, "invoice: book " + walkThird}, lastSubjects(t, r, 2))
	assert.Contains(t, out, "Booked: 2, skipped: 0, left: 1 (aga invoice list --todo):\n  "+walkSecond+" (aga cannot book it)\n")
}

func TestInvoiceBookWalk_CommitFails(t *testing.T) {
	r := walkBooks(t, same)
	commits := 0
	old := commitBooksMessage
	commitBooksMessage = func(ctx context.Context, r *repo.Repo, msg string) (string, error) {
		if commits++; commits == 2 {
			return "", errors.New("disk full")
		}
		return old(ctx, r, msg)
	}
	t.Cleanup(func() { commitBooksMessage = old })

	out, err := runWalk(t, r, "y\ny\ny\n")
	assert.ErrorContains(t, err, "disk full")
	booked := lastSubjects(t, r, 1)[0]
	assert.Equal(t, "invoice: book "+walkFirst, booked, "the commit before stays")
	history, herr := r.History(context.Background())
	require.NoError(t, herr)
	assert.Contains(t, out, "The walk stopped at purchase "+walkSecond+"; the commits before it stay: "+history[0].Short+"\n")
	assert.NotContains(t, out, "Purchase 3 of 3", "the walk stops")
	requireClean(t, r)
	assert.False(t, r.Exists("inputs/purchases/2026/"+walkSecond+".json"), "rolled back")
}

func TestInvoiceBookWalk_Refusals(t *testing.T) {
	r := walkBooks(t, same)
	_, err := runWalk(t, r, "", "--yes")
	assert.ErrorContains(t, err, "invoice book without a number asks about each purchase; to book one without asking: aga invoice book <id> --yes")
	for _, args := range [][]string{{"--line", "1=half"}, {"--fixed-asset", "1"}, {"--deduct-in", "2026-11"}, {"--replace", "--reason", "x"}, {"--rate", "8.5"}} {
		_, err = runWalk(t, r, "", args...)
		assert.ErrorContains(t, err, "are for one invoice; give it: aga invoice book <number|id>", "%v", args)
	}
	_, err = runWalk(t, r, "", "--reason", "x")
	assert.ErrorContains(t, err, "--reason goes with --replace")
}

// a walk prints the books' problems once, at its end, not after each commit
func TestInvoiceBookWalk_ProblemsOnce(t *testing.T) {
	r := walkBooks(t, same)
	// a payment of a sale the books do not have is a problem of the books
	require.NoError(t, r.WriteFile("inputs/payments/2026/2026-10-05_FV-2026-10-099_01.json",
		[]byte(`{"schema":"payment/v1","invoice":"FV/2026/10/099","date":"2026-10-05","amount":"100.00","currency":"PLN","seq":1}`+"\n")))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "a payment of nothing", ""))
	out, err := runWalk(t, r, "y\ny\ny\n")
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(out, "problem(s) in the books"), out)
	assert.Less(t, strings.LastIndex(out, "invoice: book "+walkThird), strings.Index(out, "problem(s) in the books"))
}

// fetch and aga next name the walk when two or more purchases wait, the
// purchase's own command when one does
func TestInvoiceBookWalk_Named(t *testing.T) {
	r, out := walkBooksFetched(t, same)
	assert.True(t, strings.HasSuffix(strings.TrimSpace(out), "book them one by one: aga invoice book"), out)
	next := runNext(t)
	assert.Contains(t, next, "Book or skip the purchases fetched from KSeF\n")
	assert.Contains(t, next, "$ aga invoice book   # one by one, each shown and asked\n")
	assert.NotContains(t, next, "$ aga invoice book "+walkFirst)
	assert.Contains(t, next, walkFirst+" Biuro Rachunkowe Sp. z o.o.: fetched", "each still listed")

	_, err := runWalk(t, r, "y\ny\n")
	require.NoError(t, err)
	next = runNext(t)
	assert.Contains(t, next, "$ aga invoice book "+walkThird+"\n")
	assert.NotContains(t, next, "one by one")
}

// a purchase in the books before fetch brought it, imported with its KSeF
// number, is not offered again, and nor is one fetched a second time
func TestInvoiceBookWalk_BookedBeforeFetched(t *testing.T) {
	r, f := issueBooks(t, "prod")
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))
	doc := `{"schema":"domestic-purchase/v1","number":"FV/0412/09/2026","issue_date":"2026-10-02",
  "ksef_number":"` + purchaseKSeF + `","currency":"PLN","supplier":{"name":"Biuro Rachunkowe","nip":"1234563218"},
  "lines":[{"name":"Księgowość","net":"666.66","vat_rate":"23","vat":"153.33"},{"name":"Książka","net":"100.00","vat_rate":"8","vat":"8.00"},
    {"name":"Szkolenie","net":"50.00","vat_rate":"zw","vat":"0.00"}],
  "net_total":"816.66","vat_total":"161.33","gross_total":"977.99",
  "source":{"file":"FV.pdf","sha256":"` + strings.Repeat("9", 64) + `"}}`
	_, err := runImportPurchase(t, r, "", writeInvoice(t, doc), "--yes")
	require.NoError(t, err)
	_, _, err = runFetch(t, r)
	require.NoError(t, err)
	out, err := runWalk(t, r, "")
	require.NoError(t, err)
	assert.Equal(t, "No fetched purchase waits to be booked; aga invoice fetch brings new ones from KSeF.\n", out)

	out, _, err = runFetch(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing new in KSeF")
}

// a purchase received before the books start is booked with the note that
// it has no JPK_V7M row
func TestInvoiceBook_BeforeTheBooksStart(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--start", "2026-11", "--vat-method", "accrual")
	booksToday = func() books.Date { return books.NewDate(2026, 11, 10) }
	f := withFakeKSeF(t, "prod")
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))
	_, _, err := runFetch(t, r, "--from", "2026-10-01")
	require.NoError(t, err)
	out, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Note: the deduction month is before the books start (2026-11): no JPK_V7M row.")
}

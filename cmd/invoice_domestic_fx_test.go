package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	kfake "github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eurIssueBooks are polishIssueBooks with the client acme invoiced in EUR,
// clientArgs saying where its VAT is paid, NBP faked (fakeNBP's rates) and
// a draft made with newArgs; it returns the draft's number
func eurIssueBooks(t *testing.T, clientArgs, newArgs []string) (*repo.Repo, *kfake.Server, string) {
	t.Helper()
	return eurIssueBooksOn(t, books.Date{}, clientArgs, newArgs)
}

// eurIssueBooksOn is eurIssueBooks with today, when not zero, the books' day
// from the start (newTestBooksWith sets 2026-10-06)
func eurIssueBooksOn(t *testing.T, today books.Date, clientArgs, newArgs []string) (*repo.Repo, *kfake.Server, string) {
	t.Helper()
	oldNow := faNow
	faNow = func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { faNow = oldNow })
	t.Setenv(nbp.BaseURLEnv, fakeNBP(t).BaseURL)
	r := newTestBooksWith(t, "--from", "2026-01")
	if !today.IsZero() {
		booksToday = func() books.Date { return today }
	}
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	polishEntries(fakeWhiteList(t))
	_, err = runProfileSet(t, r, "--currency", "PLN", "--bank-account", listedPLN)
	require.NoError(t, err)
	args := append([]string{"--nip", "5260250274", "--id", "acme", "--yes", "--currency", "EUR"}, polishItem...)
	_, _, err = runClientAddStreams(t, r, "", append(args, clientArgs...)...)
	require.NoError(t, err)
	_, err = runNew(t, r, append([]string{"--client", "acme"}, newArgs...)...)
	require.NoError(t, err)
	k := withFakeKSeF(t, "test")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	for _, s := range recs.Sales {
		if s.Client == "acme" {
			return r, k, s.Number()
		}
	}
	t.Fatal("no draft for acme")
	return nil, nil, ""
}

func TestInvoiceClientAdd_PolishInEUR(t *testing.T) {
	r := setupBooks(t)
	polishEntries(fakeWhiteList(t))
	base := append([]string{"--nip", "5260250274", "--currency", "EUR"}, polishItem...)
	_, _, err := runClientAddStreams(t, r, "", append(base, "--id", "a", "--yes")...)
	assert.ErrorContains(t, err, "a Polish client in EUR needs --vat-in-pln (its VAT payable in PLN, to your PLN account) or --no-vat-in-pln (all of it in EUR)")

	_, _, err = runClientAddStreams(t, r, "", append(base, "--id", "b", "--yes", "--vat-in-pln")...)
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "b")
	require.NoError(t, err)
	assert.True(t, c.VATPayableInPLN())

	_, _, err = runClientAddStreams(t, r, "y\ny\n", append(base, "--id", "c")...)
	require.NoError(t, err, "asked when interactive")
	c, err = invoices.LoadClient(r.FS(), "c")
	require.NoError(t, err)
	assert.True(t, c.VATPayableInPLN())

	_, err = runClientSet(t, r, "b", "--currency", "PLN")
	require.NoError(t, err)
	c, err = invoices.LoadClient(r.FS(), "b")
	require.NoError(t, err)
	assert.Nil(t, c.VATInPLN, "back to PLN drops the choice")
	_, err = runClientSet(t, r, "b", "--currency", "EUR")
	assert.ErrorContains(t, err, "needs --vat-in-pln")
	_, err = runClientSet(t, r, "b", "--currency", "EUR", "--no-vat-in-pln")
	require.NoError(t, err)
	_, err = runClientSet(t, r, "b", "--vat-in-pln", "--no-vat-in-pln")
	assert.ErrorContains(t, err, "--vat-in-pln and --no-vat-in-pln: give one")
	_, err = runClientSet(t, r, "uab-example", "--vat-in-pln")
	assert.ErrorContains(t, err, "are for a Polish client in another currency than PLN")
}

// a Polish client in EUR with its VAT payable in PLN: the rate the rule
// gives, the VAT in PLN and both accounts, checked on the white list and
// booked
func TestInvoiceIssue_PolishInEUR(t *testing.T) {
	r, k, number := eurIssueBooks(t, []string{"--vat-in-pln"}, []string{"--period", "2026-09"})
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	assert.Contains(t, out, "VAT in PLN: "+listedPLN+", on your entry in the white list")
	require.Len(t, k.Invoices(), 1)
	xml := string(k.Invoices()[0].XML)
	for _, want := range []string{"<KodWaluty>EUR</KodWaluty>", "<KursWaluty>4.2029</KursWaluty>", "<P_14_1W>11600.00</P_14_1W>", "<OpisRachunku>VAT w PLN</OpisRachunku>"} {
		assert.Contains(t, xml, want)
	}
	rec := loadSale(t, r, number)
	require.NotNil(t, rec.WhiteList.VATAccount)
	assert.Equal(t, invoices.AccountAssigned, rec.WhiteList.VATAccount.Assigned)

	state, err := loadBooks(r)
	require.NoError(t, err)
	var booked bool
	for _, s := range state.ledger.Sales {
		if s.Invoice.Number == number {
			booked = true
			assert.True(t, s.Invoice.VATPayableInPLN())
			assert.Equal(t, "4.2029", s.Invoice.ExchangeRate.Text())
		}
	}
	assert.True(t, booked)
}

func TestInvoiceIssue_PolishInEURWithoutTheTerm(t *testing.T) {
	r, k, number := eurIssueBooks(t, []string{"--no-vat-in-pln"}, []string{"--period", "2026-09"})
	_, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	xml := string(k.Invoices()[0].XML)
	assert.Equal(t, 1, strings.Count(xml, "<RachunekBankowy>"), "payable in EUR: one account")
	assert.NotContains(t, xml, "OpisRachunku")
}

// an annex 15 line above 15,000 PLN at the rate: split payment, and the PLN
// account for its VAT without the client's term
func TestInvoiceIssue_PolishInEURSplitPayment(t *testing.T) {
	r, k, number := eurIssueBooksWith(t, []string{"--no-vat-in-pln", "--item-annex-15"})
	_, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	xml := string(k.Invoices()[0].XML)
	assert.Contains(t, xml, "<P_18A>1</P_18A>")
	assert.Contains(t, xml, "<OpisRachunku>VAT w PLN</OpisRachunku>")
}

func eurIssueBooksWith(t *testing.T, clientArgs []string) (*repo.Repo, *kfake.Server, string) {
	t.Helper()
	return eurIssueBooks(t, clientArgs, []string{"--period", "2026-09"})
}

// a correction takes the invoice's rate and is sent on any later day
func TestInvoiceCorrect_PolishInEUR(t *testing.T) {
	r, _, number := eurIssueBooks(t, []string{"--vat-in-pln"}, []string{"--period", "2026-09"})
	_, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	_, err = runCorrect(t, r, number, "--cause", "later", "--reason", "rabat", "--price", "11000")
	require.NoError(t, err)
	kor := correctionOf(t, r, number)
	rec := loadSale(t, r, kor)
	assert.Equal(t, "4.2029", rec.Draft.ExchangeRate.Text(), "the corrected invoice's rate")
	assert.NoError(t, checkSendDay(rec.Draft, rec.Draft.IssueDate.AddDays(5), false, nil), "a correction is never refused for its send day")
}

// setup from an invoice aga issued in EUR with the term: the client's term
// from it and the PLN account from its second account
func TestInvoiceSetup_FromPolishInvoiceInEUR(t *testing.T) {
	r, k, number := eurIssueBooks(t, []string{"--vat-in-pln"}, []string{"--period", "2026-09"})
	_, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	path := filepath.Join(t.TempDir(), "fv.xml")
	require.NoError(t, os.WriteFile(path, k.Invoices()[0].XML, 0o600))

	fresh := newTestBooks(t)
	_, _, err = runInvoiceSetup(t, fresh, "--from", path, "--client-id", "acme")
	require.NoError(t, err)
	c, err := invoices.LoadClient(fresh.FS(), "acme")
	require.NoError(t, err)
	assert.Equal(t, "EUR", c.Currency)
	assert.True(t, c.VATPayableInPLN())
	p, err := invoices.LoadProfile(fresh.FS())
	require.NoError(t, err)
	a, ok := p.Payment.AccountFor("PLN")
	require.True(t, ok)
	assert.Equal(t, listedPLN, a.BankAccount)
}

// the send day: a draft of Friday sent on Monday whose rate the rule gives
// with Monday is another is refused; one of Saturday, whose table is
// Friday's as Monday's is, is sent
func TestInvoiceIssue_PolishInEURSendDay(t *testing.T) {
	monday := books.NewDate(2026, 11, 23)
	r, _, number := eurIssueBooksOn(t, monday, []string{"--no-vat-in-pln"}, []string{"--period", "2026-11", "--issue-date", "2026-11-20"})
	_, _, err := runIssueStreams(t, r, number, "--yes")
	assert.ErrorContains(t, err, "is issued on 2026-11-20 and sent today, 2026-11-23, the day KSeF takes it as issued (art. 106na ust. 1): its VAT would take NBP's rate 4.2020, not the draft's 4.2019; make it again with aga invoice new --replace "+number+" --issue-date 2026-11-23")

	r, k, number := eurIssueBooksOn(t, monday, []string{"--no-vat-in-pln"}, []string{"--period", "2026-11", "--issue-date", "2026-11-21"})
	_, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	assert.Len(t, k.Invoices(), 1)
}

func TestInvoiceNew_PolishInEURRefusals(t *testing.T) {
	t.Run("a draft whose rate is not published yet", func(t *testing.T) {
		t.Setenv(nbp.BaseURLEnv, fakeNBP(t).BaseURL) // the books' day is 2026-10-06
		r := polishClientInEUR(t)
		_, err := runNew(t, r, "--client", "acme", "--period", "2026-11", "--issue-date", "2026-11-25")
		assert.ErrorContains(t, err, "the VAT of this invoice takes NBP's EUR rate of the last day before 2026-11-25, which is not published yet: make the draft on or after 2026-11-25")
	})
	t.Run("NBP not answering", func(t *testing.T) {
		t.Setenv(nbp.BaseURLEnv, "http://127.0.0.1:1")
		r := polishClientInEUR(t)
		_, err := runNew(t, r, "--client", "acme", "--period", "2026-09")
		assert.ErrorContains(t, err, "aga could not ask NBP for the EUR rate before 2026-09-30")
	})
}

// polishClientInEUR are books with the client acme in EUR, its VAT payable
// in PLN
func polishClientInEUR(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, "--from", "2026-01")
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	polishEntries(fakeWhiteList(t))
	_, err = runProfileSet(t, r, "--currency", "PLN", "--bank-account", listedPLN)
	require.NoError(t, err)
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--id", "acme", "--yes", "--currency", "EUR", "--vat-in-pln"}, polishItem...)...)
	require.NoError(t, err)
	return r
}

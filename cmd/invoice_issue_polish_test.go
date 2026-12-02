package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	kfake "github.com/agnieszka-app/aga/internal/ksef/fake"
	wlfake "github.com/agnieszka-app/aga/internal/whitelist/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// polishIssueBooks are books with a draft for the Polish client acme of
// period, a fake KSeF and the fake white list; it returns the draft's number
func polishIssueBooks(t *testing.T, period string, initArgs ...string) (*repo.Repo, *kfake.Server, *wlfake.Server, string) {
	t.Helper()
	oldNow := faNow
	faNow = func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { faNow = oldNow })
	r := newTestBooksWith(t, append([]string{"--from", "2026-01"}, initArgs...)...)
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	wl := fakeWhiteList(t)
	polishEntries(wl)
	_, err = runProfileSet(t, r, "--currency", "PLN", "--bank-account", listedPLN)
	require.NoError(t, err)
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--id", "acme", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	_, err = runNew(t, r, "--client", "acme", "--period", period)
	require.NoError(t, err)
	k := withFakeKSeF(t, "test")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	for _, s := range recs.Sales {
		if s.Client == "acme" {
			return r, k, wl, s.Number()
		}
	}
	t.Fatal("no draft for acme")
	return nil, nil, nil, ""
}

func runIssueStreams(t *testing.T, r *repo.Repo, number string, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceIssueOptions{}
	parseOpts(t, o, args...)
	require.NoError(t, o.parse())
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, number, s)
	return out.String(), errOut.String(), err
}

func TestInvoiceIssue_Polish(t *testing.T) {
	r, k, _, number := polishIssueBooks(t, "2026-09")
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	for _, want := range []string{"ACME", "(5260250274)", "12000.00 PLN, VAT 23% 2760.00, gross 14760.00 PLN (VAT krajowy)",
		"Buyer VAT: active on 2026-09-30 (request ", "Account:   " + listedPLN + ", on your entry in the white list"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "still to check", "the services ended before")
	assert.NotContains(t, errOut, "white list", "nothing to warn of")
	require.Len(t, k.Invoices(), 1)
	assert.Contains(t, string(k.Invoices()[0].XML), "<P_13_1>12000.00</P_13_1>")

	rec := loadSale(t, r, number)
	require.NotNil(t, rec.WhiteList)
	b := rec.WhiteList.Buyer
	assert.Equal(t, "5260250274 active 2026-09-30", b.NIP+" "+b.Status+" "+b.ForDate.String())
	assert.NotEmpty(t, b.RequestID)
	require.NotNil(t, rec.WhiteList.Account)
	assert.Equal(t, invoices.AccountAssigned, rec.WhiteList.Account.Assigned)
	requireClean(t, r)
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, number))
	requireVerified(t, r)
	next := runNext(t)
	assert.Contains(t, next, "invoice "+number+": 14760.00 PLN not paid yet", "the gross is outstanding")
	assert.NotContains(t, next, "Report your account to the tax office", "the account is listed")

	// the issue stays, as every send to KSeF does, and with it its checks
	issue := headHash(t, r)
	_, err = runRevert(t, r, issue[:7], "", "--yes")
	assert.ErrorContains(t, err, issue[:7]+" stays: it was sent to KSeF")
	assert.NotNil(t, loadSale(t, r, number).WhiteList)
	requireClean(t, r)
}

// an exempt buyer and an unlisted account are warned of; the invoice goes
func TestInvoiceIssue_PolishWarnings(t *testing.T) {
	r, k, wl, number := polishIssueBooks(t, "2026-09", "--vat-method", "cash")
	wl.Add("5260250274", wlfake.Entry{Name: "ACME SPÓŁKA Z OGRANICZONĄ ODPOWIEDZIALNOŚCIĄ", Status: wlfake.Exempt, ResidenceAddress: "ŚWIĘTOKRZYSKA 12, 00-916 WARSZAWA"})
	wl.Add("5555555555", wlfake.Entry{Name: "JAN KOWALSKI", Status: wlfake.Active, WorkingAddress: "UL. PROSTA 1, 00-001 WARSZAWA"})
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	assert.Contains(t, errOut, "is exempt in the MF white list (wykaz podatników VAT) for 2026-09-30, not an active VAT payer: under metoda kasowa")
	assert.Contains(t, errOut, listedPLN+" is not on your entry in the MF white list")
	assert.Contains(t, out, "Notes:     metoda kasowa")
	assert.Len(t, k.Invoices(), 1)
	rec := loadSale(t, r, number)
	assert.Equal(t, "exempt", rec.WhiteList.Buyer.Status)
	assert.Equal(t, invoices.AccountNotAssigned, rec.WhiteList.Account.Assigned)
	requireClean(t, r)

	// aga next: the account the latest Polish invoice found unlisted
	next := runNext(t)
	assert.Contains(t, next, "Report your account to the tax office")
	assert.Contains(t, next, listedPLN+", the account of invoice "+number+", was not on your entry in the MF white list")
	assert.Contains(t, next, "aga invoice profile set --currency PLN --bank-account "+listedPLN)
}

// both lookups failing: issued, stored as not checked
func TestInvoiceIssue_PolishLookupsFail(t *testing.T) {
	r, k, wl, number := polishIssueBooks(t, "2026-09")
	wl.Fail(500, "", "")
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	assert.Contains(t, errOut, "the buyer's VAT status is not checked; the invoice is issued all the same")
	assert.Contains(t, out, "Buyer VAT: not checked on 2026-10-06: the register did not answer")
	assert.Contains(t, out, "not checked: the register did not answer")
	assert.Len(t, k.Invoices(), 1)
	rec := loadSale(t, r, number)
	assert.Equal(t, invoices.WhiteListNotChecked, rec.WhiteList.Buyer.Status)
	assert.NotEmpty(t, rec.WhiteList.Buyer.Reason)
	assert.Equal(t, invoices.WhiteListNotChecked, rec.WhiteList.Account.Assigned)
	assert.Nil(t, buyerStatusOf(t, r, number), "no answer, no buyer status")
	requireClean(t, r)
	requireVerified(t, r)
}

// services ending after the issue day: the buyer asked about for that day,
// the service end still to check; the 60-day warning again
func TestInvoiceIssue_PolishBeforeServiceEnd(t *testing.T) {
	r, _, _, number := polishIssueBooks(t, "2026-12")
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, errOut)
	assert.Contains(t, out, "active on 2026-10-06 (request ")
	assert.Contains(t, out, "for 2026-12-31, when the services end, still to check")
	assert.Contains(t, errOut, "more than 60 days before its services end on 2026-12-31")
	assert.Equal(t, "2026-10-06", loadSale(t, r, number).WhiteList.Buyer.ForDate.String())
	assert.Nil(t, buyerStatusOf(t, r, number), "an answer for another day than the service end")
}

// a draft whose metoda kasowa no longer follows the settings is refused, and
// nothing is sent or asked
func TestInvoiceIssue_PolishStaleCashMethod(t *testing.T) {
	r, k, wl, number := polishIssueBooks(t, "2026-09")
	rec := loadSale(t, r, number)
	yes := true
	rec.Draft.CashAccounting = &yes
	require.NoError(t, writeRecord(r, rec.Path(), rec))
	commitAs(t, r, "a hand edit", nil)
	asked := len(wl.Asked())
	_, _, err := runIssueStreams(t, r, number, "--yes")
	assert.EqualError(t, err, "the books' settings of 2026-09 are not the cash method, and draft "+number+" says metoda kasowa; make it again with aga invoice new --replace "+number)
	assert.Empty(t, k.Invoices())
	assert.Len(t, wl.Asked(), asked, "the register is not asked")
}

// a send that never reaches KSeF leaves the record as it was
func TestInvoiceIssue_PolishSendFailsRecordKept(t *testing.T) {
	r, k, _, number := polishIssueBooks(t, "2026-09")
	before, err := r.ReadFile(invoices.SalePath(2026, number))
	require.NoError(t, err)
	k.AuthStatus = 450
	_, _, err = runIssueStreams(t, r, number, "--yes")
	require.Error(t, err)
	after, err := r.ReadFile(invoices.SalePath(2026, number))
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
	requireClean(t, r)
}

// the record's schema takes what it stores
func TestSaleRecord_WhiteListRoundTrip(t *testing.T) {
	r, _, _, number := polishIssueBooks(t, "2026-09")
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	data, err := r.ReadFile(invoices.SalePath(2026, number))
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(data, &doc))
	wl := doc["white_list"].(map[string]any)
	assert.Contains(t, wl, "buyer")
	assert.Contains(t, wl, "account")
}

// correctionOf is the number of the correction draft of invoice number
func correctionOf(t *testing.T, r *repo.Repo, number string) string {
	t.Helper()
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	for _, s := range recs.Sales {
		if s.IsCorrection() && s.Draft.Correction.Corrects.Number == number {
			return s.Number()
		}
	}
	t.Fatalf("no correction of %s", number)
	return ""
}

// a wrong rate corrected after the sale is booked: the correction issued
// and booked by its class, a decrease in its own month
func TestInvoiceIssue_PolishCorrection(t *testing.T) {
	r, k, _, number := polishIssueBooks(t, "2026-09")
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	_, err = runCorrect(t, r, number, "--vat-rate", "8", "--cause", "mistake", "--reason", "błędna stawka")
	require.NoError(t, err)
	kor := correctionOf(t, r, number)
	out, errOut, err := runIssueStreams(t, r, kor, "--yes")
	require.NoError(t, err, errOut)
	assert.Contains(t, out, "Gross difference")
	require.Len(t, k.Invoices(), 2)
	xml := string(k.Invoices()[1].XML)
	for _, want := range []string{"<TypKorekty>2</TypKorekty>", "<P_14_1>-2760.00</P_14_1>", "<P_14_2>960.00</P_14_2>", "<P_15>-1800.00</P_15>", "<NIP>5260250274</NIP>"} {
		assert.Contains(t, xml, want)
	}
	assert.Nil(t, loadSale(t, r, kor).WhiteList, "a correction asks the white list nothing")
	requireClean(t, r)
	assert.Equal(t, invoices.StateBooked, stateOf(t, r, kor))
	requireVerified(t, r)

	state, err := loadBooks(r)
	require.NoError(t, err)
	var periods []string
	for _, sale := range state.ledger.Sales {
		if sale.Invoice.Number == number {
			for _, b := range sale.Corrections {
				require.NotNil(t, b.VAT)
				periods = append(periods, b.VAT.Period.String())
			}
		}
	}
	assert.Equal(t, []string{"2026-10"}, periods, "a decrease in the correction's month")
}

// another NIP on the client record: a correction to zero, then a new
// invoice to the new buyer, which the white list is asked about
func TestInvoiceIssue_PolishNIPChange(t *testing.T) {
	r, k, _, number := polishIssueBooks(t, "2026-09")
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "acme")
	require.NoError(t, err)
	c.NIP = "1111111111"
	require.NoError(t, writeRecord(r, invoices.ClientPath("acme"), c))
	commitAs(t, r, "the buyer's NIP, by hand", nil)

	_, err = runCorrect(t, r, number, "--buyer", "--reason", "inny nabywca")
	require.NoError(t, err)
	kor := correctionOf(t, r, number)
	_, errOut, err := runIssueStreams(t, r, kor, "--yes")
	require.NoError(t, err, errOut)
	require.Len(t, k.Invoices(), 3, "the correction, then the new invoice")
	assert.Contains(t, errOut, "(NIP 1111111111) is exempt in the MF white list")
	next := loadSale(t, r, kor).FollowedBy
	require.NotEmpty(t, next)
	rec := loadSale(t, r, next)
	require.NotNil(t, rec.WhiteList)
	assert.Equal(t, "1111111111 exempt", rec.WhiteList.Buyer.NIP+" "+rec.WhiteList.Buyer.Status)
	requireClean(t, r)
	requireVerified(t, r)
}

// split payment and metoda kasowa in the preview, in their statutory words
func TestPrintDomesticIssue(t *testing.T) {
	var b strings.Builder
	inv := books.SaleInvoice{SplitPayment: true, CashMethod: true}
	printDomesticIssue(&b, cli.NewPainter(false), inv, nil)
	assert.Equal(t, "Notes:     mechanizm podzielonej płatności, metoda kasowa\n", b.String())
	b.Reset()
	printDomesticIssue(&b, cli.NewPainter(false), books.SaleInvoice{}, nil)
	assert.Empty(t, b.String(), "nothing to note")
}

// the Polish warning names the day and the status each in its place
func TestWhiteListWarningPolish(t *testing.T) {
	i18n.Set(i18n.PL)
	t.Cleanup(func() { i18n.Set(i18n.EN) })
	got := i18n.Sprintf("%s (NIP %s) is %s in the MF white list (wykaz podatników VAT) for %s, not an active VAT payer", "ACME", "5260250274", "exempt", "2026-09-30")
	assert.Equal(t, "ACME (NIP 5260250274) ma w wykazie podatników VAT na 2026-09-30 status exempt, nie jest czynnym podatnikiem VAT", got)
}

// buyerStatusOf is the buyer-status/v1 the books hold for sale number, nil
// when there is none
func buyerStatusOf(t *testing.T, r *repo.Repo, number string) *books.BuyerStatus {
	t.Helper()
	path := books.BuyerStatusPath(2026, number)
	if !r.Exists(path) {
		return nil
	}
	data, err := r.ReadFile(path)
	require.NoError(t, err)
	b, err := books.Decode[books.BuyerStatus](data)
	require.NoError(t, err)
	return &b
}

// issued and booked in one go: the stored answer for the service end is
// the books' buyer status
func TestInvoiceIssue_PolishBuyerStatusBooked(t *testing.T) {
	r, _, _, number := polishIssueBooks(t, "2026-09", "--vat-method", "cash")
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	b := buyerStatusOf(t, r, number)
	require.NotNil(t, b)
	rec := loadSale(t, r, number)
	assert.Equal(t, books.BuyerStatus{Schema: books.SchemaBuyerStatus, Invoice: number, NIP: "5260250274", ForDate: rec.Draft.ServicePeriod.To,
		AskedOn: rec.WhiteList.Buyer.AskedOn, Status: "active", RequestID: rec.WhiteList.Buyer.RequestID}, *b)
	requireClean(t, r)
	requireVerified(t, r)
	state, err := loadBooks(r)
	require.NoError(t, err)
	for _, s := range state.ledger.Sales {
		if s.Invoice.Number == number {
			require.NotNil(t, s.BuyerStatus, "the books read it")
		}
	}
}

// --no-book, then invoice book: the buyer status comes with the booking,
// and aga revert of the booking takes both back
func TestInvoiceBook_PolishBuyerStatus(t *testing.T) {
	r, _, _, number := polishIssueBooks(t, "2026-09")
	_, _, err := runIssueStreams(t, r, number, "--yes", "--no-book")
	require.NoError(t, err)
	assert.Nil(t, buyerStatusOf(t, r, number), "nothing booked yet")
	_, err = runBook(t, r, number, "", "--yes")
	require.NoError(t, err)
	require.NotNil(t, buyerStatusOf(t, r, number))
	requireVerified(t, r)

	booked := headHash(t, r)
	_, err = runRevert(t, r, booked[:7], "", "--yes")
	require.NoError(t, err)
	assert.Nil(t, buyerStatusOf(t, r, number))
	assert.False(t, r.Exists(books.SalePath(2026, number)))
	requireClean(t, r)
}

// a booking that failed after the send, then invoice book
func TestInvoiceBook_PolishAfterFailedBooking(t *testing.T) {
	r, _, _, number := polishIssueBooks(t, "2026-09")
	old := bookIssuedSale
	bookIssuedSale = func(context.Context, *repo.Repo, ioStreams, invoices.SaleRecord, string, func(string) bool) error {
		return errors.New("the disk is full")
	}
	t.Cleanup(func() { bookIssuedSale = old })
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.ErrorContains(t, err, "but booking it failed")
	requireClean(t, r)
	require.NotNil(t, loadSale(t, r, number).WhiteList, "the answers went with the send")
	bookIssuedSale = old

	_, err = runBook(t, r, number, "", "--yes")
	require.NoError(t, err)
	require.NotNil(t, buyerStatusOf(t, r, number))
	requireVerified(t, r)
}

// the books lost the send and took the invoice over from KSeF: its record
// stores no answer, so no buyer status
func TestInvoiceIssue_PolishTakeOver(t *testing.T) {
	r, k, _, number := polishIssueBooks(t, "2026-09")
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	gitRevert(t, r, "HEAD")
	require.Nil(t, loadSale(t, r, number).WhiteList)

	out, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "aga takes it over from KSeF; nothing is sent.")
	assert.Len(t, k.Invoices(), 1)
	assert.Nil(t, loadSale(t, r, number).WhiteList)
	assert.Nil(t, buyerStatusOf(t, r, number), "pending: aga books buyer-status asks")
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, number))
	requireClean(t, r)
	requireVerified(t, r)

	_, err = runBuyerStatus(t, r, number)
	require.NoError(t, err)
	require.NotNil(t, buyerStatusOf(t, r, number), "the command records it")
	requireVerified(t, r)
}

// a Polish client whose currency has no account in the profile
func TestNext_PolishClientWithoutAccount(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01")
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	polishEntries(fakeWhiteList(t))
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--id", "acme", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	next := runNext(t)
	assert.Contains(t, next, "Add the account for your Polish clients' invoices")
	assert.Contains(t, next, "client acme is invoiced in PLN, and the invoice profile has no PLN account: invoice new refuses its invoices")
	assert.Contains(t, next, "aga invoice profile set --currency PLN --bank-account <account>")

	_, err = runProfileSet(t, r, "--currency", "PLN", "--bank-account", listedPLN)
	require.NoError(t, err)
	assert.NotContains(t, runNext(t), "Add the account for your Polish clients' invoices")
}

// the books lost the send of a Polish invoice; invoice fetch finds it in KSeF
// as written by aga and invoice book takes it over: the draft made again with
// the client of its NIP, no stored white-list answer, no buyer status, which
// aga next then asks for under the cash method
func TestInvoiceBook_PolishTakeOverFromFetch(t *testing.T) {
	r, k, _, number := polishIssueBooks(t, "2026-09", "--vat-method", "cash")
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	gitRevert(t, r, "HEAD")
	require.Equal(t, invoices.StateDraft, stateOf(t, r, number))

	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice "+number+" is in KSeF (KSeF "+k.Invoices()[0].KSeFNumber+"); the books had lost the record of its send, and aga took it over from KSeF")
	_, err = runBook(t, r, number, "", "--yes")
	require.NoError(t, err)
	assert.Len(t, k.Invoices(), 1, "nothing sent again")
	rec := loadSale(t, r, number)
	assert.Equal(t, "acme", rec.Client, "the client of its NIP")
	assert.Equal(t, "5260250274", rec.Draft.Buyer.NIP)
	assert.Nil(t, rec.WhiteList)
	assert.Nil(t, buyerStatusOf(t, r, number))
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, number))
	requireClean(t, r)
	requireVerified(t, r)
	assert.Contains(t, runNext(t), "aga books buyer-status "+number)
}

// the draft lost too: fetch holds the invoice as written by aga, and invoice
// book rebuilds its draft from the XML with the client of its NIP
func TestInvoiceBook_PolishHeldTakeOver(t *testing.T) {
	r, k, _, number := polishIssueBooks(t, "2026-09")
	_, _, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err)
	gitRevert(t, r, "HEAD", commitAdding(t, r, loadSale(t, r, number).Path()))
	out, _, err := runFetch(t, r, octoberWindow...)
	require.NoError(t, err)
	assert.Contains(t, out, "invoice "+number+" is in KSeF (KSeF "+k.Invoices()[0].KSeFNumber+"), written by aga, and the books have neither its draft nor the record of its send")

	_, err = runBook(t, r, number, "", "--yes")
	require.NoError(t, err)
	rec := loadSale(t, r, number)
	assert.Equal(t, "acme", rec.Client, "the client of its NIP")
	assert.True(t, rec.Draft.PolishVAT())
	assert.Equal(t, "12000.00 2760.00", rec.Draft.VAT[0].Net.StringFixed(2)+" "+rec.Draft.VAT[0].VAT.StringFixed(2))
	assert.Nil(t, rec.WhiteList)
	assert.Equal(t, invoices.StateOutstanding, stateOf(t, r, number))
	requireClean(t, r)
	requireVerified(t, r)
}

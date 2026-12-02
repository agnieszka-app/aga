//go:build realksef

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRealKSeFPolishEUR takes Polish sales in EUR through the KSeF test
// environment (plan 3b, Task 16): an invoice in the shape another program
// writes, its VAT payable in PLN at a rate of its own, sent through the API,
// fetched and booked with --vat-in-pln; then one aga issues to that buyer
// with invoice issue, KursWaluty, P_14_xW and two accounts, read back the
// same by Parse and ReadSale. Test invoices, no legal ones; NBP and the white
// list are fakes, so only KSeF test is reached:
//
//	AGA_REAL_KSEF_TOKEN_FILE=dev/ksef-test-token AGA_REAL_KSEF_NIP=5253003362 \
//	  go test -tags realksef -run TestRealKSeFPolishEUR -v -timeout 40m ./cmd
func TestRealKSeFPolishEUR(t *testing.T) {
	api, nip := realAPI(t)
	tokenFile := os.Getenv("AGA_REAL_KSEF_TOKEN_FILE")
	if !filepath.IsAbs(tokenFile) {
		tokenFile = filepath.Join("..", tokenFile)
	}
	token, err := os.ReadFile(tokenFile)
	require.NoError(t, err)
	ctx := context.Background()
	run := time.Now().UTC().Format("0102-150405")
	now := time.Now().In(warsaw(t))
	today := books.NewDate(now.Year(), now.Month(), now.Day())
	nbpFake := fakeNBP(t)
	t.Setenv(nbp.BaseURLEnv, nbpFake.BaseURL)
	const plnAccount = "PL27114020040000300201355387"

	// 1. a Polish invoice in EUR another program wrote, at 4.2567, not NBP's
	d := realDraft(t, nip, "ELSE-EUR/"+run+"/1")
	d.Currency, d.VATTreatment = "EUR", books.VATDomestic
	d.Buyer = fa3.Buyer{Name: "Ministerstwo Finansów", Country: "PL", NIP: "5260250274",
		Address: fa3.Address{Line1: "ul. Świętokrzyska 12", Line2: "00-916 Warszawa"}}
	for i := range d.Items {
		d.Items[i].VATRate = "23"
	}
	rate := books.NewRate(decimal.RequireFromString("4.2567"))
	d.ExchangeRate, d.VATInPLN = &rate, true
	d.Payment.VATAccount = &fa3.Account{BankAccount: plnAccount}
	no := false
	d.CashAccounting = &no
	d.ComputeDomestic()
	xml, err := fa3.Build(d, time.Now(), "Generator danych")
	require.NoError(t, err)
	for _, want := range []string{"<KursWaluty>4.2567</KursWaluty>", "<P_14_1W>", "<OpisRachunku>VAT w PLN</OpisRachunku>"} {
		require.Contains(t, string(xml), want)
	}
	sub := sendReal(t, ctx, api, xml, ksef.NewSubmission(ksef.EnvTest, nip, d.Number, xml), 5*time.Minute)
	t.Logf("sent %s: KSeF %s", d.Number, sub.KSeFNumber)
	if _, m := pollFindIssued(t, ctx, api, d.Number, d.IssueDate.Time(), false, 15*time.Minute); m == nil {
		t.Fatalf("%s did not show in a query by issue date within 15 minutes", d.Number)
	}

	r := newTestBooksWith(t, "--nip", nip, "--from", today.Month().Prev().String())
	booksToday = func() books.Date { return today }
	storeKSeF(t, r, "test", &types.KSeFCredentials{Token: strings.TrimSpace(string(token))})
	out, _, err := runFetch(t, r, "--from", today.String(), "--to", today.String())
	require.NoError(t, err)
	t.Logf("fetch:\n%s", out)
	assert.Contains(t, out, "sale "+d.Number+" to Ministerstwo Finansów (NIP 5260250274)")
	out, err = runBook(t, r, d.Number, "", "--yes", "--vat-in-pln")
	require.NoError(t, err, out)
	t.Logf("book:\n%s", out)
	assert.Contains(t, out, "Payments: its VAT is payable in PLN, so its payments in EUR are net first")
	booked := bookedFXSale(t, r, d.Number)
	assert.Equal(t, "4.2567", booked.ExchangeRate.Text())
	assert.True(t, booked.VATPayableInPLN())
	require.NotNil(t, booked.VAT[0].VATPLN)
	assert.True(t, booked.VAT[0].VATPLN.Equal(d.VAT[0].VATPLN.Decimal), "the VAT in PLN as printed: %s", booked.VAT[0].VATPLN)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: nbpFake}).run(ctx, r, s))
	requireVerified(t, r)

	// 2. a Polish invoice in EUR aga issues, its profile and client from the
	// first, its VAT at NBP's rate before the end of its services
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	var fetched string
	for _, k := range recs.KSeFSales {
		if k.Number == d.Number {
			fetched = filepath.Join(r.Dir(), k.XMLPath())
		}
	}
	require.NotEmpty(t, fetched)
	setupOut, setupErr, err := runInvoiceSetup(t, r, "--from", fetched, "--client-id", "mf", "--vat-in-pln")
	require.NoError(t, err, setupOut+setupErr)
	number := "AGA-PLEUR/" + run
	_, err = runNew(t, r, "--client", "mf", "--period", today.Month().Prev().String(), "--number", number, "--again")
	require.NoError(t, err)
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, out+errOut)
	t.Logf("issue:\n%s%s", out, errOut)

	rec := loadSale(t, r, number)
	data, err := r.ReadFile(books.DocumentPath(rec.Year(), number, ".xml"))
	require.NoError(t, err)
	nbpRate := books.NewRate(decimal.RequireFromString("4.2").Add(decimal.New(int64(previousBusinessDay(today.Month().Prev().LastDay()).Time().Day()), -4)))
	for _, want := range []string{"<KodWaluty>EUR</KodWaluty>", "<KursWaluty>" + nbpRate.Text() + "</KursWaluty>", "<P_14_1W>",
		"<OpisRachunku>VAT w PLN</OpisRachunku>", "<NrRB>" + plnAccount + "</NrRB>"} {
		assert.Contains(t, string(data), want)
	}
	assert.Equal(t, 2, strings.Count(string(data), "<RachunekBankowy>"), "the account in EUR and the PLN account for the VAT")
	parsed, err := fa3.Parse(data, "fv.xml")
	require.NoError(t, err)
	read, err := fa3.ReadSale(data, "fv.xml")
	require.NoError(t, err)
	assert.True(t, parsed.VATPayableInPLN(), "Parse knows aga's own wording of the PLN account")
	assert.False(t, read.Invoice.VATPayableInPLN(), "ReadSale never infers the term")
	read.Invoice.SetVATPayableInPLN(true)
	assert.Equal(t, parsed, read.Invoice, "both readers agree on the invoice KSeF accepted")
	issued := bookedFXSale(t, r, number)
	assert.Equal(t, nbpRate.Text(), issued.ExchangeRate.Text())
	assert.Equal(t, parsed.VAT, issued.VAT, "the books hold the VAT in PLN KSeF accepted")
	requireVerified(t, r)
}

// previousBusinessDay is the last weekday before d, the day of the NBP
// table the fake serves for reference date d
func previousBusinessDay(d books.Date) books.Date {
	for d = d.AddDays(-1); d.Time().Weekday() == time.Saturday || d.Time().Weekday() == time.Sunday; d = d.AddDays(-1) {
	}
	return d
}

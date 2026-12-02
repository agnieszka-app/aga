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
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRealKSeFPolish takes Polish sales through the KSeF test environment
// (plan 2b, Task 10): an invoice in the shape another program writes, sent
// through the API, fetched and booked as a sale issued elsewhere; then one
// aga issues with invoice issue, read back by Parse and ReadSale. Test
// invoices, no legal ones; the white list stays on the tests' closed port, so
// MF's register is never asked:
//
//	AGA_REAL_KSEF_TOKEN_FILE=dev/ksef-test-token AGA_REAL_KSEF_NIP=5253003362 \
//	  go test -tags realksef -run TestRealKSeFPolish -v -timeout 40m ./cmd
func TestRealKSeFPolish(t *testing.T) {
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

	// 1. a Polish invoice another program wrote: its SystemInfo is not aga's
	d := realDraft(t, nip, "ELSE-T/"+run+"/1")
	d.Currency, d.VATTreatment = "PLN", books.VATDomestic
	d.Buyer = fa3.Buyer{Name: "Ministerstwo Finansów", Country: "PL", NIP: "5260250274",
		Address: fa3.Address{Line1: "ul. Świętokrzyska 12", Line2: "00-916 Warszawa"}}
	for i := range d.Items {
		d.Items[i].VATRate = "23"
	}
	d.Payment.BankAccount, d.Payment.SWIFT, d.Payment.BankName = "PL27114020040000300201355387", "", ""
	no := false
	d.CashAccounting = &no
	d.ComputeDomestic()
	xml, err := fa3.Build(d, time.Now(), "Generator danych")
	require.NoError(t, err)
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
	assert.Contains(t, out, "issued elsewhere: book it with aga invoice book "+d.Number)
	out, err = runBook(t, r, d.Number, "", "--yes")
	require.NoError(t, err, out)
	assert.Contains(t, out, "(VAT krajowy)")
	requireVerified(t, r)

	// 2. a Polish invoice aga issues, its profile and client from the first
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	var fetched string
	for _, k := range recs.KSeFSales {
		if k.Number == d.Number {
			fetched = filepath.Join(r.Dir(), k.XMLPath())
		}
	}
	require.NotEmpty(t, fetched)
	setupOut, setupErr, err := runInvoiceSetup(t, r, "--from", fetched, "--client-id", "mf")
	require.NoError(t, err, setupOut+setupErr)
	number := "AGA-PL/" + run
	_, err = runNew(t, r, "--client", "mf", "--period", today.Month().Prev().String(), "--number", number, "--again")
	require.NoError(t, err)
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, out+errOut)
	t.Logf("issue:\n%s%s", out, errOut)
	assert.Contains(t, errOut, "the buyer's VAT status is not checked", "the white list stays on the closed port")

	rec := loadSale(t, r, number)
	data, err := r.ReadFile(books.DocumentPath(rec.Year(), number, ".xml"))
	require.NoError(t, err)
	parsed, err := fa3.Parse(data, "fv.xml")
	require.NoError(t, err)
	read, err := fa3.ReadSale(data, "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, parsed, read.Invoice, "both readers agree on the invoice KSeF accepted")
	assert.True(t, parsed.PolishVAT())
	requireVerified(t, r)
}

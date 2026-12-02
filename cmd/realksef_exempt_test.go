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

// TestRealKSeFExempt takes a sale exempt under art. 113 through the KSeF
// test environment (plan 5a, Task 12): an invoice in the shape another
// program writes, P_19A in its own words, sent, fetched and booked in exempt
// books; then one aga issues to that buyer with invoice issue, read back the
// same by Parse and ReadSale. Test invoices, no legal ones; the white list is
// a dead address, so only KSeF test is reached:
//
//	AGA_REAL_KSEF_TOKEN_FILE=dev/ksef-test-token AGA_REAL_KSEF_NIP=5253003362 \
//	  go test -tags realksef -run TestRealKSeFExempt -v -timeout 40m ./cmd
func TestRealKSeFExempt(t *testing.T) {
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

	// 1. an exempt invoice another program wrote
	d := realDraft(t, nip, "ELSE-ZW/"+run+"/1")
	d.Currency, d.VATTreatment = "PLN", books.VATExempt
	d.Buyer = fa3.Buyer{Name: "Ministerstwo Finansów", Country: "PL", NIP: "5260250274",
		Address: fa3.Address{Line1: "ul. Świętokrzyska 12", Line2: "00-916 Warszawa"}}
	no := false
	d.CashAccounting = &no
	d.Payment.BankAccount = "PL27114020040000300201355387"
	xml, err := fa3.Build(d, time.Now(), "Generator danych")
	require.NoError(t, err)
	xml = []byte(strings.Replace(string(xml), "<P_19A>art. 113 ust. 1 ustawy o VAT</P_19A>", "<P_19A>Art. 113 ust. 1 ustawy z dnia 11 marca 2004 r. o podatku od towarów i usług</P_19A>", 1))
	sub := sendReal(t, ctx, api, xml, ksef.NewSubmission(ksef.EnvTest, nip, d.Number, xml), 5*time.Minute)
	t.Logf("sent %s: KSeF %s", d.Number, sub.KSeFNumber)
	if _, m := pollFindIssued(t, ctx, api, d.Number, d.IssueDate.Time(), false, 15*time.Minute); m == nil {
		t.Fatalf("%s did not show in a query by issue date within 15 minutes", d.Number)
	}

	r := newTestBooksWith(t, "--nip", nip, "--from", today.Month().Prev().String(), "--vat-status", "exempt", "--no-excluded-services")
	booksToday = func() books.Date { return today }
	storeKSeF(t, r, "test", &types.KSeFCredentials{Token: strings.TrimSpace(string(token))})
	out, _, err := runFetch(t, r, "--from", today.String(), "--to", today.String())
	require.NoError(t, err)
	t.Logf("fetch:\n%s", out)
	out, err = runBook(t, r, d.Number, "", "--yes")
	require.NoError(t, err, out)
	t.Logf("book:\n%s", out)
	assert.Contains(t, out, "(zwolnienie z VAT, art. 113)")
	assert.Equal(t, books.VATExempt, bookedFXSale(t, r, d.Number).VATTreatment)
	requireVerified(t, r)

	// 2. an exempt invoice aga issues, its profile and client from the first
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	var fetched string
	for _, k := range recs.KSeFSales {
		if k.Number == d.Number {
			fetched = filepath.Join(r.Dir(), k.XMLPath())
		}
	}
	require.NotEmpty(t, fetched)
	setupOut, setupErr, err := runInvoiceSetup(t, r, "--from", fetched, "--client-id", "mf", "--item-vat-rate", "23")
	require.NoError(t, err, setupOut+setupErr)
	number := "AGA-ZW/" + run
	_, err = runNew(t, r, "--client", "mf", "--period", today.Month().Prev().String(), "--number", number, "--again")
	require.NoError(t, err)
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, out+errOut)
	t.Logf("issue:\n%s%s", out, errOut)

	rec := loadSale(t, r, number)
	data, err := r.ReadFile(books.DocumentPath(rec.Year(), number, ".xml"))
	require.NoError(t, err)
	for _, want := range []string{"<P_12>zw</P_12>", "<P_13_7>", "<P_19>1</P_19>", "<P_19A>art. 113 ust. 1 ustawy o VAT</P_19A>"} {
		assert.Contains(t, string(data), want)
	}
	parsed, err := fa3.Parse(data, "fv.xml")
	require.NoError(t, err)
	read, err := fa3.ReadSale(data, "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, parsed, read.Invoice, "both readers agree on the invoice KSeF accepted")
	assert.Equal(t, books.VATExempt, bookedFXSale(t, r, number).VATTreatment)
	requireVerified(t, r)
}

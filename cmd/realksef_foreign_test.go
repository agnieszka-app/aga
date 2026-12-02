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

// TestRealKSeFForeign takes np I sales in USD through the KSeF test
// environment (plan 3a, Task 14): an invoice in the shape another program
// writes, to a US buyer with its tax ID, sent through the API, fetched and
// booked as np I; then one aga issues to that buyer with invoice issue, read
// back by Parse and ReadSale. Test invoices, no legal ones; NBP's table A is
// a fake, so only KSeF test is reached:
//
//	AGA_REAL_KSEF_TOKEN_FILE=dev/ksef-test-token AGA_REAL_KSEF_NIP=5253003362 \
//	  go test -tags realksef -run TestRealKSeFForeign -v -timeout 40m ./cmd
func TestRealKSeFForeign(t *testing.T) {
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

	// 1. an np I invoice in USD another program wrote: its SystemInfo is not aga's
	d := realDraft(t, nip, "ELSE-US/"+run+"/1")
	d.Currency = "USD"
	d.Buyer = fa3.Buyer{Name: "Example Inc.", Country: "US", TaxID: "12-3456789",
		Address: fa3.Address{Line1: "1 Market Street", Line2: "San Francisco, CA 94105"}}
	xml, err := fa3.Build(d, time.Now(), "Generator danych")
	require.NoError(t, err)
	require.Contains(t, string(xml), "<P_13_8>")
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
	assert.Contains(t, out, "sale "+d.Number+" to Example Inc. (12-3456789)")
	assert.Contains(t, out, "np I, issued elsewhere: book it with aga invoice book "+d.Number)
	out, err = runBook(t, r, d.Number, "", "--yes")
	require.NoError(t, err, out)
	requireVerified(t, r)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	var fetched string
	for _, k := range recs.KSeFSales {
		if k.Number == d.Number {
			assert.Equal(t, "US 12-3456789", k.Buyer.Country+" "+k.Buyer.Number, "the record's buyer, from the XML KSeF gave")
			fetched = filepath.Join(r.Dir(), k.XMLPath())
		}
	}
	require.NotEmpty(t, fetched)

	// 2. an np I invoice in USD aga issues, its profile and client from the first
	o := &invoiceSetupOptions{table: fakeTableA(nil)}
	require.NoError(t, o.parse(parseOpts(t, o, "--from", fetched, "--client-id", "example")))
	s, setupOut, setupErr := testStreams("")
	require.NoError(t, o.run(ctx, r, s), setupOut.String()+setupErr.String())
	number := "AGA-US/" + run
	_, _, err = runNewTable(t, r, fakeTableA(nil), "--client", "example", "--period", today.Month().Prev().String(), "--number", number, "--again")
	require.NoError(t, err)
	out, errOut, err := runIssueStreams(t, r, number, "--yes")
	require.NoError(t, err, out+errOut)
	t.Logf("issue:\n%s%s", out, errOut)

	rec := loadSale(t, r, number)
	data, err := r.ReadFile(books.DocumentPath(rec.Year(), number, ".xml"))
	require.NoError(t, err)
	for _, want := range []string{"<KodWaluty>USD</KodWaluty>", "<NrID>12-3456789</NrID>", "<P_13_8>", "<P_12>np I</P_12>"} {
		assert.Contains(t, string(data), want)
	}
	parsed, err := fa3.Parse(data, "fv.xml")
	require.NoError(t, err)
	read, err := fa3.ReadSale(data, "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, parsed, read.Invoice, "both readers agree on the invoice KSeF accepted")
	assert.Equal(t, books.NPI, parsed.NPKind())
	requireVerified(t, r)
}

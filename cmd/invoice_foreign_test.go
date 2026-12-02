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

func runNewTable(t *testing.T, r *repo.Repo, table tableA, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceNewOptions{table: table}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", "", err
	}
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), errOut.String(), err
}

// foreignIssueBooks are setupBooks with the US client of usClient in USD, an
// account for USD invoices and a fake KSeF in prod
func foreignIssueBooks(t *testing.T) (*repo.Repo, *fake.Server) {
	t.Helper()
	oldNow := faNow
	faNow = func() time.Time { return time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { faNow = oldNow })
	r := setupBooks(t)
	_, _, err := runClientAddTable(t, r, fakeTableA(nil), usClient...)
	require.NoError(t, err)
	_, err = runProfileSet(t, r, "--currency", "USD", "--bank-account", "PL27114020040000300201355387")
	require.NoError(t, err)
	return r, withFakeKSeF(t, "prod")
}

// a US client's invoice in USD: drafted, issued through KSeF as np I and
// booked, its JPK row K_11 only; then its correction
func TestInvoiceIssue_NPIInUSD(t *testing.T) {
	r, f := foreignIssueBooks(t)
	out, errOut, err := runNewTable(t, r, fakeTableA(nil), "--client", "example-inc", "--period", "2026-09")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, out, "9000.00 USD")
	assert.Contains(t, out, "np I: services to a buyer outside the EU, reverse charge; in JPK K_11, not in VAT-UE")

	out, err = runIssueOf(t, r, issued, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Buyer:     Example Inc. (12-3456789)\n")
	assert.Contains(t, out, "Net total: 9000.00 USD, np I: in JPK K_11, not in VAT-UE")
	invs := f.Invoices()
	require.Len(t, invs, 1)
	xml := string(invs[0].XML)
	for _, want := range []string{"<KodWaluty>USD</KodWaluty>", "<KodKraju>US</KodKraju>", "<NrID>12-3456789</NrID>", "<P_13_8>9000.00</P_13_8>", "<P_12>np I</P_12>", "<P_18>1</P_18>"} {
		assert.Contains(t, xml, want)
	}
	requireClean(t, r)

	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	state, err := loadBooks(r)
	require.NoError(t, err)
	sale := loadSale(t, r, issued)
	v, ue := state.ledger.VAT(sale.Draft.ServicePeriod.To.Month())
	require.Len(t, v.Rows, 1)
	assert.Equal(t, "I US 12-3456789 0.00", v.Rows[0].NPKind()+" "+v.Rows[0].BuyerCountry+" "+v.Rows[0].BuyerVATID+" "+v.Rows[0].K12.StringFixed(2))
	assert.True(t, v.Rows[0].K11.IsPositive())
	assert.Empty(t, ue.Services)

	// a correction of it, np I as well
	_, err = runCorrect(t, r, issued, "--cause", "mistake", "--qty", "0.5", "--reason", "half the month")
	require.NoError(t, err)
	_, err = runIssueOf(t, r, corrected, "", "--yes")
	require.NoError(t, err)
	invs = f.Invoices()
	require.Len(t, invs, 2)
	kor := string(invs[1].XML)
	assert.Contains(t, kor, "<P_13_8>-4500.00</P_13_8>")
	assert.Contains(t, kor, "<TypKorekty>1</TypKorekty>")
	assert.Equal(t, 2, strings.Count(kor, "<P_12>np I</P_12>"))
	requireClean(t, r)
}

// a UK client's invoice in GBP with its tax ID
func TestInvoiceIssue_NPIInGBP(t *testing.T) {
	r, f := foreignIssueBooks(t)
	_, _, err := runClientAddTable(t, r, fakeTableA(nil), "--name", "Example Ltd", "--country", "GB", "--tax-id", "GB123456789", "--currency", "GBP",
		"--address-line1", "1 High Street, London", "--item-name", "Support", "--item-price", "700")
	require.NoError(t, err)
	_, err = runProfileSet(t, r, "--currency", "GBP", "--bank-account", "PL27114020040000300201355387")
	require.NoError(t, err)
	_, _, err = runNewTable(t, r, fakeTableA(nil), "--client", "example-ltd")
	require.NoError(t, err)
	_, err = runIssueOf(t, r, issued, "", "--yes")
	require.NoError(t, err)
	xml := string(f.Invoices()[0].XML)
	assert.Contains(t, xml, "<KodWaluty>GBP</KodWaluty>")
	assert.Contains(t, xml, "<KodKraju>GB</KodKraju>")
	assert.Contains(t, xml, "<NrID>GB123456789</NrID>")
}

func TestInvoiceNew_ForeignRefusals(t *testing.T) {
	r, _ := foreignIssueBooks(t)
	// a currency without an account
	_, _, err := runClientAddTable(t, r, fakeTableA(nil), "--name", "Beispiel AG", "--country", "CH", "--currency", "CHF",
		"--address-line1", "Bahnhofstrasse 1, 8001 Zürich", "--item-name", "Support", "--item-price", "100")
	require.NoError(t, err)
	_, _, err = runNewTable(t, r, fakeTableA(nil), "--client", "beispiel-ag")
	assert.ErrorContains(t, err, "the profile has no account for CHF invoices: add it with aga invoice profile set --currency CHF --bank-account …")

	// NBP not answering: a warning, the draft made
	_, errOut, err := runNewTable(t, r, fakeTableA(errors.New("timeout")), "--client", "example-inc")
	require.NoError(t, err)
	assert.Contains(t, errOut, "aga could not ask NBP whether it publishes USD in table A (timeout)")

	// NBP stopped publishing the currency since the client was added
	_, _, err = runNewTable(t, r, func(context.Context) (map[string]bool, error) { return map[string]bool{"EUR": true}, nil },
		"--client", "example-inc", "--replace", issued, "--period", "2026-09")
	assert.ErrorContains(t, err, "currency USD is not in NBP's table A")
	_ = books.NPI
}

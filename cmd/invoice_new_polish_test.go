package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// polishClientBooks are setupBooks with a PLN account and the Polish client
// acme (12000.00 at 23%)
func polishClientBooks(t *testing.T, initArgs ...string) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, append([]string{"--from", "2026-01"}, initArgs...)...)
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	polishEntries(fakeWhiteList(t))
	_, err = runProfileSet(t, r, "--currency", "PLN", "--bank-account", listedPLN)
	require.NoError(t, err)
	_, _, err = runClientAddStreams(t, r, "", append([]string{"--nip", "5260250274", "--id", "acme", "--yes"}, polishItem...)...)
	require.NoError(t, err)
	return r
}

func TestInvoiceNew_Polish(t *testing.T) {
	r := polishClientBooks(t)
	out, err := runNew(t, r, "--client", "acme", "--period", "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, "Usługi programistyczne: 1 × 12000.00 PLN + 23% VAT")
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	var rec invoices.SaleRecord
	for _, s := range recs.Sales {
		if s.Client == "acme" {
			rec = s
		}
	}
	d := rec.Draft
	require.True(t, d.PolishVAT())
	assert.Equal(t, "PLN "+listedPLN, d.Currency+" "+d.Payment.BankAccount)
	assert.Equal(t, "2760.00 14760.00", d.VAT[0].VAT.StringFixed(2)+" "+d.GrossTotal.StringFixed(2))
	assert.False(t, *d.CashAccounting, "accrual books")

	// fa xml does not write a Polish invoice: invoice issue does
	path := filepath.Join(t.TempDir(), "draft.json")
	data, err := json.Marshal(d)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	_, _, err = runFaXML(t, path, "--output", filepath.Join(t.TempDir(), "out.xml"))
	assert.ErrorContains(t, err, "is a draft of an invoice to a Polish buyer: aga writes and sends it with aga invoice issue")
}

// a cash-method month marks a Polish draft "metoda kasowa", whatever the
// profile's flag
func TestInvoiceNew_PolishCashMethod(t *testing.T) {
	r := polishClientBooks(t, "--vat-method", "cash")
	_, err := runNew(t, r, "--client", "acme", "--period", "2026-09")
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	for _, s := range recs.Sales {
		if s.Client == "acme" {
			assert.True(t, *s.Draft.CashAccounting)
		}
	}
}

// an invoice issued more than 60 days before its services end is warned of
func TestInvoiceNew_EarlyInvoiceWarned(t *testing.T) {
	r := polishClientBooks(t)
	o := &invoiceNewOptions{}
	parseOpts(t, o, "--client", "acme", "--period", "2027-01")
	require.NoError(t, o.parse())
	s, _, errOut := testStreams("")
	require.NoError(t, o.run(context.Background(), r, s))
	assert.Contains(t, errOut.String(), "more than 60 days before its services end on 2027-01-31: an invoice may be issued at the earliest 60 days before (art. 106i ust. 7 ustawy o VAT)")
}

func TestFaDraft_PolishRefused(t *testing.T) {
	_, _, err := runFaDraft(t, "--from", polishInvoiceXML(t), "--number", "FV/1", "--issue-date", "2026-11-02", "--period", "2026-10", "--output", filepath.Join(t.TempDir(), "d.json"))
	assert.ErrorContains(t, err, "is an invoice to a Polish buyer: make its draft with aga invoice new --client <client>")
}

// ksef send finishes only a send invoice issue started
func TestIssuedByAga(t *testing.T) {
	r := polishClientBooks(t)
	_, err := runNew(t, r, "--client", "acme", "--period", "2026-09", "--number", "FV/PL/1")
	require.NoError(t, err)
	sub := &ksef.Submission{}
	assert.True(t, issuedByAga(r, "FV/PL/1", sub))
	assert.False(t, issuedByAga(r, "FV/PL/1", nil), "no send started")
	assert.False(t, issuedByAga(r, "FV/PL/2", sub), "no record of invoice issue")
}

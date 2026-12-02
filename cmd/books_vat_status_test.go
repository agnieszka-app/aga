package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runVATStatus(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &booksVATStatusOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func readVATStatus(t *testing.T, r *repo.Repo, day string) books.VATStatus {
	t.Helper()
	d, err := books.ParseDate(day)
	require.NoError(t, err)
	data, err := r.ReadFile(books.VATStatusPath(d))
	require.NoError(t, err)
	v, err := books.Decode[books.VATStatus](data)
	require.NoError(t, err)
	return v
}

func TestBooksVATStatus_Exempt(t *testing.T) {
	r := newTestBooks(t) // from 2026-01, active, no record

	_, err := runVATStatus(t, r, "--from", "2026-01-01", "--exempt")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "an exempt record needs your statement that you provide none of the services art. 113 ust. 13 excludes")
	assert.Contains(t, err.Error(), "  - advisory services (w zakresie doradztwa), agricultural advisory aside")
	assert.Contains(t, err.Error(), "add --no-excluded-services")

	out, err := runVATStatus(t, r, "--from", "2026-01-01", "--exempt", "--no-excluded-services")
	require.NoError(t, err)
	assert.Contains(t, out, "VAT status from 2026-01-01: exempt (art. 113 ust. 1 ustawy o VAT), limit 240000.00 PLN for 2026")
	assert.Contains(t, out, "Update VAT-R as podatnik VAT zwolniony")
	v := readVATStatus(t, r, "2026-01-01")
	assert.Empty(t, v.Cause, "on the books' first day it states the status")
	assert.Equal(t, "books: vat-status exempt from 2026-01-01", lastCommitMessage(t, r))

	_, err = runVATStatus(t, r, "--from", "2026-01-01", "--exempt", "--no-excluded-services")
	assert.ErrorContains(t, err, "a VAT status from 2026-01-01 is already recorded")

	_, err = runVATStatus(t, r, "--from", "2026-09-30", "--active")
	assert.EqualError(t, err, "--active needs --cause: limit, resigned or excluded")
	_, err = runVATStatus(t, r, "--from", "2026-09-10", "--active", "--cause", "resigned")
	assert.ErrorContains(t, err, "the exemption is given up from the start of a month (art. 113 ust. 4)")

	out, err = runVATStatus(t, r, "--from", "2026-09-30", "--active", "--cause", "limit", "--reason", "the limit passed")
	require.NoError(t, err)
	assert.Contains(t, out, "VAT status from 2026-09-30: active (limit)")
	assert.Contains(t, out, "Register as podatnik VAT czynny with a VAT-R update before your next taxed sale")
	assert.Equal(t, "books: vat-status active from 2026-09-30 (limit)\n\nReason: the limit passed", lastCommitMessage(t, r))

	_, err = runVATStatus(t, r, "--from", "2027-06-01", "--exempt", "--no-excluded-services")
	assert.ErrorContains(t, err, "the exemption ended on 2026-09-30 (limit), so it can be taken up again from 2028-01-01")

	out, err = runVATStatus(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "VAT status on 2026-10-06: active from 2026-09-30 (limit)")
	assert.Contains(t, out, "  2026-01-01  exempt  -\n")
	assert.Contains(t, out, "  2026-09-30  active  limit\n")
	assert.NoError(t, r.RequireClean(context.Background()))
}

// a return in books that hold no loss: aga takes the user's word on ust. 11
func TestBooksVATStatus_Return(t *testing.T) {
	r := newTestBooks(t)
	_, err := runVATStatus(t, r, "--from", "2026-07-01", "--exempt", "--cause", "return", "--no-excluded-services")
	assert.EqualError(t, err, "--cause is for --active; an exempt record after an active status is a return to the exemption")
	out, err := runVATStatus(t, r, "--from", "2026-07-01", "--exempt", "--no-excluded-services")
	require.NoError(t, err)
	assert.Equal(t, books.VATCauseReturn, readVATStatus(t, r, "2026-07-01").Cause)
	assert.Contains(t, out, "aga cannot check art. 113 ust. 11 here, the books holding no loss or giving up of the exemption")
	assert.Contains(t, out, "back to the exemption from 2026-07-01: VAT deducted on equipment and other assets you still use may have to be corrected (art. 91 ust. 7)")
}

// VAT still pending under the cash method refuses a return
func TestBooksVATStatus_PendingCashRefused(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "cash")
	_, err := runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/09/007", "2026-09-30", "2026-09-30", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)
	_, err = runVATStatus(t, r, "--from", "2026-10-01", "--exempt", "--no-excluded-services")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the VAT status from 2026-10-01 is not recorded:")
	assert.Contains(t, err.Error(), "invoice FV/2026/09/007 still has 230.00 PLN of VAT taxed only when paid (the cash method) on 2026-10-01")
	assert.False(t, r.Exists(books.VATStatusPath(books.NewDate(2026, 10, 1))))
}

func TestBooksInit_VATStatusExempt(t *testing.T) {
	parse := func(args ...string) error {
		o := &booksInitOptions{}
		parseOpts(t, o, append([]string{"--nip", "5555555555", "--from", "2026-01"}, args...)...)
		_, err := o.parse()
		return err
	}
	assert.ErrorContains(t, parse("--vat-status", "exempt"), "an exempt record needs your statement")
	assert.ErrorContains(t, parse("--vat-status", "zwolniony", "--no-excluded-services"), `--vat-status "zwolniony" must be active or exempt`)
	assert.ErrorContains(t, parse("--no-excluded-services"), "--no-excluded-services is for --vat-status exempt")

	r := newTestBooksWith(t, "--from", "2026-03", "--vat-status", "exempt", "--no-excluded-services", "--business-start", "2026-03-16")
	v := readVATStatus(t, r, "2026-03-01")
	assert.True(t, v.Exempt())
	require.NotNil(t, v.BusinessStart)
	assert.Equal(t, "2026-03-16", v.BusinessStart.String())
	out, err := runVATStatus(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "VAT status on 2026-10-06: exempt (art. 113 ust. 9 ustawy o VAT) from 2026-03-01, limit 191342.47 PLN for 2026")
}

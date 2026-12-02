package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/whitelist"
	"github.com/agnieszka-app/aga/internal/whitelist/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	listedPLN   = "27114020040000300201355387"
	unlistedPLN = "61109010140000071219812874"
)

// fakeWhiteList is the MF white list for the tests' NIP 5555555555, whose
// entry lists listedPLN
func fakeWhiteList(t *testing.T) *fake.Server {
	t.Helper()
	f := fake.New(t)
	f.Today = booksToday().Time()
	f.Add("5555555555", fake.Entry{Name: "JAN KOWALSKI", Status: fake.Active, WorkingAddress: "UL. PROSTA 1, 00-001 WARSZAWA", Accounts: []string{listedPLN}})
	t.Setenv(whitelist.BaseURLEnv, f.URL)
	return f
}

func runProfileSetStreams(t *testing.T, r *repo.Repo, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceProfileSetOptions{}
	cmd := parseOpts(t, o, args...)
	if err := o.parse(cmd); err != nil {
		return "", "", err
	}
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), errOut.String(), err
}

func TestInvoiceProfileSet_PLNAccount(t *testing.T) {
	r := setupBooks(t)
	f := fakeWhiteList(t)

	out, errOut, err := runProfileSetStreams(t, r, "--currency", "pln", "--bank-account", "PL27 1140 2004 0000 3002 0135 5387", "--bank-name", "mBank")
	require.NoError(t, err)
	assert.Contains(t, out, "Bank account (PLN):")
	assert.Empty(t, errOut, "the account is on the seller's entry")
	p, err := invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	a, ok := p.Payment.AccountFor("PLN")
	require.True(t, ok)
	assert.Equal(t, "PL27114020040000300201355387 mBank", a.BankAccount+" "+a.BankName)
	assert.Equal(t, "61109010140000071219812874", p.Payment.BankAccount, "the account for EUR invoices stays")
	asked := f.Asked()
	require.Len(t, asked, 1)
	assert.Equal(t, fake.Asked{Kind: "check", NIP: "5555555555", Date: "2026-10-06", Account: listedPLN}, asked[0])

	// another account, not on the entry: a warning, and it is set
	_, errOut, err = runProfileSetStreams(t, r, "--currency", "PLN", "--bank-account", unlistedPLN)
	require.NoError(t, err)
	assert.Contains(t, errOut, unlistedPLN+" is not on your entry in the MF white list (wykaz podatników VAT) for 2026-10-06")
	assert.Contains(t, errOut, "The common case is a sole trader's private account")

	// the register does not answer: said, never blocking
	f.Limit()
	_, errOut, err = runProfileSetStreams(t, r, "--currency", "PLN", "--bank-account", listedPLN)
	require.NoError(t, err)
	assert.Contains(t, errOut, "the MF white list did not answer about NIP 5555555555")
	assert.Contains(t, errOut, "check yourself that "+listedPLN+" is on your entry")

	// a change of the bank's name alone asks nothing
	f.Fail(0, "", "")
	before := len(f.Asked())
	_, _, err = runProfileSetStreams(t, r, "--currency", "PLN", "--bank-name", "mBank S.A.")
	require.NoError(t, err)
	assert.Len(t, f.Asked(), before)

	// an empty number removes the PLN account
	_, _, err = runProfileSetStreams(t, r, "--currency", "PLN", "--bank-account", "")
	require.NoError(t, err)
	p, err = invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Nil(t, p.Payment.Accounts)
}

func TestInvoiceProfileSet_AccountRefusals(t *testing.T) {
	r := setupBooks(t)
	fakeWhiteList(t)
	before := head(t, r)
	_, err := runProfileSet(t, r, "--currency", "EUR", "--bank-account", listedPLN)
	assert.EqualError(t, err, "the account for EUR invoices is set without --currency")
	_, err = runProfileSet(t, r, "--currency", "PLN")
	assert.EqualError(t, err, "--currency names the account that --bank-account, --swift and --bank-name set; give one of them")
	_, err = runProfileSet(t, r, "--currency", "PLN", "--swift", "BREXPLPW")
	assert.EqualError(t, err, "the profile has no PLN account yet: give its --bank-account")
	_, err = runProfileSet(t, r, "--currency", "PLN", "--bank-account", "1234")
	assert.ErrorContains(t, err, "payment.accounts.PLN.bank_account must be 10 to 34 digits or capital letters")
	_, err = runProfileSet(t, r, "--currency", "PL", "--bank-account", listedPLN)
	assert.ErrorContains(t, err, "payment.accounts.PL: PL is not a 3-letter currency code")
	assert.Equal(t, before, head(t, r), "nothing committed")
}

package invoices

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfile_AccountFor(t *testing.T) {
	p := sampleProfile
	a, ok := p.Payment.AccountFor("EUR")
	assert.True(t, ok)
	assert.Equal(t, "PL61109010140000071219812874", a.BankAccount, "the top-level account is EUR's")
	_, ok = p.Payment.AccountFor("PLN")
	assert.False(t, ok, "no other currency's account stands in")

	p.Payment.Accounts = map[string]ProfileAccount{"PLN": {BankAccount: "PL27114020040000300201355387", BankName: "mBank"}}
	a, ok = p.Payment.AccountFor("PLN")
	require.True(t, ok)
	assert.Equal(t, "mBank", a.BankName)
	assert.Equal(t, "PL27114020040000300201355387", p.payment("PLN").BankAccount)
	assert.Empty(t, p.payment("USD").BankAccount)
	assert.Empty(t, p.Validate())
}

// a profile without other accounts is written as before
func TestProfile_AccountsAbsent(t *testing.T) {
	out, err := json.Marshal(sampleProfile)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "accounts")
}

func TestProfile_AccountsRefused(t *testing.T) {
	tests := map[string]struct {
		accounts map[string]ProfileAccount
		want     string
	}{
		"EUR":    {map[string]ProfileAccount{"EUR": {BankAccount: "PL27114020040000300201355387"}}, "payment.accounts.EUR: the account for EUR invoices is payment.bank_account"},
		"code":   {map[string]ProfileAccount{"pln": {BankAccount: "PL27114020040000300201355387"}}, "payment.accounts.pln: pln is not a 3-letter currency code"},
		"number": {map[string]ProfileAccount{"PLN": {BankAccount: "27 1140"}}, "payment.accounts.PLN.bank_account must be 10 to 34 digits or capital letters"},
		"swift":  {map[string]ProfileAccount{"PLN": {BankAccount: "PL27114020040000300201355387", SWIFT: "BRE"}}, "payment.accounts.PLN.swift BRE is not a SWIFT/BIC code"},
		"bank":   {map[string]ProfileAccount{"PLN": {BankAccount: "PL27114020040000300201355387", BankName: strings.Repeat("b", 257)}}, "payment.accounts.PLN.bank_name is longer than 256 characters"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			p := sampleProfile
			p.Payment.Accounts = tt.accounts
			var texts []string
			for _, prob := range p.Validate() {
				texts = append(texts, prob.Message)
			}
			assert.Contains(t, strings.Join(texts, "\n"), tt.want)
		})
	}
	_ = books.Problem{}
}

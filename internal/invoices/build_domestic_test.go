package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// plnProfile is the example profile with a PLN account
func plnProfile(t *testing.T) Profile {
	p := exampleProfile(t)
	p.Payment.Accounts = map[string]ProfileAccount{"PLN": {BankAccount: "PL27114020040000300201355387", BankName: "mBank"}}
	return p
}

func TestNewSale_Polish(t *testing.T) {
	p := plnProfile(t)
	p.CashAccounting = true // the profile's flag is for np invoices only
	c := polishClient("acme", "5260250274")
	c.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString("12000.00"))
	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today})
	require.NoError(t, err)
	d := rec.Draft
	assert.True(t, d.PolishVAT())
	assert.Equal(t, "PLN", d.Currency)
	assert.Equal(t, "PL 5260250274", d.Buyer.Country+" "+d.Buyer.NIP)
	assert.Equal(t, "PL27114020040000300201355387 mBank", d.Payment.BankAccount+" "+d.Payment.BankName, "the PLN account, never the EUR one")
	require.Len(t, d.VAT, 1)
	assert.Equal(t, "2760.00", d.VAT[0].VAT.StringFixed(2))
	assert.Equal(t, "14760.00", d.GrossTotal.StringFixed(2))
	require.NotNil(t, d.CashAccounting)
	assert.False(t, *d.CashAccounting, "no cash method in the books: not marked, whatever the profile says")
	assert.Empty(t, texts(rec.Validate()))

	// a month of the cash method marks it
	rec, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, CashMethod: func(m books.Month) bool { return m == books.NewMonth(2026, 10) }})
	require.NoError(t, err)
	assert.True(t, *rec.Draft.CashAccounting)
}

func TestNewSale_PolishWithoutAPLNAccount(t *testing.T) {
	_, err := NewSale(exampleProfile(t), polishClient("acme", "5260250274"), booksNIP, nil, SaleOptions{Today: today})
	assert.EqualError(t, err, "the profile has no account for PLN invoices: add it with aga invoice profile set --currency PLN --bank-account …")
}

// a new price on a draft made again computes its VAT again
func TestReplaceSale_PolishRecomputes(t *testing.T) {
	p, c := plnProfile(t), polishClient("acme", "5260250274")
	old, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today})
	require.NoError(t, err)
	rec, err := ReplaceSale(old, p, &c, booksNIP, nil, SaleOptions{Price: money("200.00")})
	require.NoError(t, err)
	assert.Equal(t, "46.00 246.00", rec.Draft.VAT[0].VAT.StringFixed(2)+" "+rec.Draft.GrossTotal.StringFixed(2))
	assert.Empty(t, texts(rec.Validate()))
	rec, err = ReplaceSale(old, p, &c, booksNIP, nil, SaleOptions{CashMethod: func(books.Month) bool { return true }})
	require.NoError(t, err)
	assert.True(t, *rec.Draft.CashAccounting, "made again after the settings changed")
}

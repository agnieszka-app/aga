package invoices

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eurClient is a Polish client invoiced in EUR, its VAT payable in PLN or
// not as vatInPLN says
func eurClient(vatInPLN bool) Client {
	c := polishClient("acme", "5260250274")
	c.Currency, c.VATInPLN = "EUR", &vatInPLN
	c.Items[0].NetPrice = *money("1000.00")
	return c
}

// eurProfile has an account for EUR invoices and one for PLN
func eurProfile(t *testing.T) Profile {
	return plnProfile(t)
}

// rateOf is an NBP rate source that gives rate whatever is asked, keeping
// what was asked in asked
func rateOf(rate string, asked *[]string) func(string, books.Date) (books.Rate, error) {
	return func(currency string, ref books.Date) (books.Rate, error) {
		if asked != nil {
			*asked = append(*asked, currency+" "+ref.String())
		}
		return books.NewRate(decimal.RequireFromString(rate)), nil
	}
}

func TestClient_PolishInEUR(t *testing.T) {
	for _, flag := range []bool{false, true} {
		assert.Empty(t, texts(eurClient(flag).Validate()))
	}
	c := eurClient(false)
	c.VATInPLN = nil
	assert.Contains(t, strings.Join(texts(c.Validate()), "\n"), "vat_in_pln is required on a Polish client in EUR: true when the VAT of its invoices is payable in PLN, false when in EUR")
	pl := polishClient("acme", "5260250274")
	yes := true
	pl.VATInPLN = &yes
	assert.Contains(t, strings.Join(texts(pl.Validate()), "\n"), "vat_in_pln is for a Polish client in another currency than PLN")
	lt := sampleClient
	lt.VATInPLN = &yes
	assert.Contains(t, strings.Join(texts(lt.Validate()), "\n"), "vat_in_pln is for a Polish client in another currency than PLN")
}

// a new invoice for a Polish client in EUR: NBP's rate for the date the rule
// gives, the VAT in PLN, and with the term the PLN account for the VAT
func TestNewSale_PolishInEUR(t *testing.T) {
	var asked []string
	rec, err := NewSale(eurProfile(t), eurClient(true), booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", &asked)})
	require.NoError(t, err)
	d := rec.Draft
	assert.Equal(t, []string{"EUR " + d.ServicePeriod.To.String()}, asked, "issued after the services end: the completion's date")
	require.NotNil(t, d.ExchangeRate)
	assert.Equal(t, "4.2567", d.ExchangeRate.Text())
	require.Len(t, d.VAT, 1)
	assert.Equal(t, "979.04", d.VAT[0].VATPLN.StringFixed(2))
	assert.True(t, d.VATInPLN)
	require.NotNil(t, d.Payment.VATAccount)
	assert.Equal(t, "PL27114020040000300201355387", d.Payment.VATAccount.BankAccount)
	assert.NotEqual(t, d.Payment.BankAccount, d.Payment.VATAccount.BankAccount, "the EUR account for the invoice, the PLN one for the VAT")
	assert.Empty(t, texts(rec.Validate()))

	rec, err = NewSale(eurProfile(t), eurClient(false), booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", nil)})
	require.NoError(t, err)
	assert.False(t, rec.Draft.VATInPLN)
	assert.Nil(t, rec.Draft.Payment.VATAccount, "payable in EUR: one account")

	// under the cash method the rate is the issue date's
	asked = nil
	_, err = NewSale(eurProfile(t), eurClient(false), booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", &asked),
		CashMethod: func(books.Month) bool { return true }})
	require.NoError(t, err)
	assert.Equal(t, []string{"EUR " + today.String()}, asked)
}

// split payment implies the term: the PLN account is printed without it
func TestNewSale_PolishInEURSplitPayment(t *testing.T) {
	c := eurClient(false)
	c.Items[0].NetPrice, c.Items[0].Annex15, c.Items[0].Name = *money("4000.00"), true, "Roboty budowlane"
	rec, err := NewSale(eurProfile(t), c, booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", nil)})
	require.NoError(t, err)
	d := rec.Draft
	assert.True(t, d.SplitPayment)
	assert.False(t, d.VATInPLN, "implied, not written")
	assert.NotNil(t, d.Payment.VATAccount)
	assert.Empty(t, texts(rec.Validate()))
}

func TestNewSale_PolishInEURRefusals(t *testing.T) {
	_, err := NewSale(exampleProfile(t), eurClient(true), booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", nil)})
	assert.EqualError(t, err, "the VAT of this invoice is payable in PLN, and the profile has no account for PLN invoices: add it with aga invoice profile set --currency PLN --bank-account …")
	p := plnProfile(t)
	p.Payment.BankAccount = ""
	_, err = NewSale(p, eurClient(false), booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", nil)})
	assert.ErrorContains(t, err, "the profile has no account for EUR invoices")
	_, err = NewSale(eurProfile(t), eurClient(false), booksNIP, nil, SaleOptions{Today: today})
	assert.EqualError(t, err, "a draft in EUR needs NBP's rate for its VAT, which this command does not ask")
}

// a correction takes the corrected invoice's rate, whatever NBP's is now;
// a draft made again for new dates takes the rate of its dates
func TestPolishInEUR_CorrectionAndReplace(t *testing.T) {
	p, c := eurProfile(t), eurClient(true)
	original, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", nil)})
	require.NoError(t, err)
	kor, err := NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, nil,
		CorrectionOptions{Today: today, Cause: books.CauseLater, Reason: "rabat", Price: money("900.00"), FXRate: rateOf("4.3000", nil)})
	require.NoError(t, err)
	d := kor.Record.Draft
	assert.Equal(t, "4.2567", d.ExchangeRate.Text(), "art. 31b: the corrected invoice's rate")
	assert.Equal(t, "881.14", d.VAT[0].VATPLN.StringFixed(2), "207.00 × 4.2567")
	assert.Empty(t, texts(kor.Record.Validate()))

	moved, err := ReplaceSale(original, p, &c, booksNIP, nil, SaleOptions{IssueDate: today.AddDays(1), Rate: rateOf("4.3000", nil)})
	require.NoError(t, err)
	assert.Equal(t, "4.3000", moved.Draft.ExchangeRate.Text(), "new dates, the rate of its dates")
}

// a take-over keeps the rate the invoice printed
func TestRecreate_PolishInEURKeepsItsRate(t *testing.T) {
	p, c := eurProfile(t), eurClient(true)
	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Rate: rateOf("4.2567", nil)})
	require.NoError(t, err)
	xml, err := fa3.Build(rec.Draft, today.Time(), "Agnieszka (aga) test")
	require.NoError(t, err)
	back, err := Recreate(rec.Number(), xml, Records{}, RecreateOptions{Clients: []Client{c}, Profile: p, NIP: booksNIP})
	require.NoError(t, err)
	assert.Equal(t, "4.2567", back.Draft.ExchangeRate.Text())
	assert.True(t, back.Draft.VATInPLN)
	require.NotNil(t, back.Draft.Payment.VATAccount)
	assert.Equal(t, "acme", back.Client)
	assert.False(t, strings.Contains(strings.Join(texts(back.Validate()), "\n"), "exchange_rate"))
}

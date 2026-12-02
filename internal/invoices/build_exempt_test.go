package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// an EUR draft whose VAT is payable in PLN turned exempt keeps its EUR
// account only: no rate, no VAT, no PLN account, no metoda kasowa
func TestSetTreatment_ExemptDropsTheVAT(t *testing.T) {
	cash := true
	rate := books.NewRate(decimal.RequireFromString("4.25"))
	d := fa3.Draft{VATTreatment: books.VATDomestic, Currency: "EUR", CashAccounting: &cash, ExchangeRate: &rate, VATInPLN: true, SplitPayment: true,
		ServicePeriod: books.Period{From: books.NewDate(2026, 10, 1), To: books.NewDate(2026, 10, 31)},
		Items:         []books.InvoiceItem{{Name: "Dev", Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: books.NewMoney(decimal.NewFromInt(100)), VATRate: "23", Annex15: true}},
		Payment:       fa3.Payment{BankAccount: "PL61109010140000071219812874", VATAccount: &fa3.Account{BankAccount: "PL27114020040000300201355387"}}}
	exempt := func(books.Date) (bool, bool) { return true, false }
	require.NoError(t, setTreatment(&d, SaleOptions{VATStatus: exempt, ExemptionBasis: func(books.Date) string { return "art. 113 ust. 9 ustawy o VAT" }}))
	assert.Equal(t, books.VATExempt, d.VATTreatment)
	assert.Empty(t, d.Items[0].VATRate)
	assert.False(t, d.Items[0].Annex15)
	assert.Nil(t, d.ExchangeRate)
	assert.False(t, d.VATInPLN || d.SplitPayment || *d.CashAccounting)
	assert.Nil(t, d.Payment.VATAccount)
	assert.Equal(t, "PL61109010140000071219812874", d.Payment.BankAccount)
	assert.Equal(t, "art. 113 ust. 9 ustawy o VAT", d.ExemptionBasis)

	// an exempt draft on an active day needs its rates back
	err := setTreatment(&d, SaleOptions{})
	assert.ErrorContains(t, err, "the services end on 2026-10-31, a day of Polish VAT, and the draft is exempt, its items without a rate")
}

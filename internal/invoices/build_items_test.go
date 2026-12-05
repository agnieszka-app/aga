package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// change is an item's quantity and net price, as an invoice issued
// elsewhere has them
func change(qty, price string) ItemChange {
	return ItemChange{Qty: books.NewFraction(decimal.RequireFromString(qty)), Price: *money(price)}
}

func TestNewSale_ItemsByPosition(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Items: []ItemChange{change("160", "45.00")}})
	require.NoError(t, err)
	assert.Equal(t, "160", rec.Draft.Items[0].Quantity.String())
	assert.Equal(t, "45.00", rec.Draft.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "Software development services", rec.Draft.Items[0].Name, "only the quantity and price change")
	assert.Equal(t, "7200.00", rec.Draft.NetTotal().StringFixed(2))

	c.Items = append(c.Items, books.InvoiceItem{Name: "Hosting", Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: *money("20.00")})
	rec, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Items: []ItemChange{change("1", "7000.00"), change("2", "25.00")}})
	require.NoError(t, err)
	assert.Equal(t, "7000.00", rec.Draft.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "2", rec.Draft.Items[1].Quantity.String())
	assert.Equal(t, "25.00", rec.Draft.Items[1].NetPrice.StringFixed(2))

	// one change against a template of two: the second stays the template's
	rec, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Items: []ItemChange{change("1", "7000.00")}})
	require.NoError(t, err)
	assert.Equal(t, "7000.00", rec.Draft.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "20.00", rec.Draft.Items[1].NetPrice.StringFixed(2))

	// changes past the template's items are left out
	rec, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Items: []ItemChange{change("1", "1.00"), change("1", "2.00"), change("1", "3.00")}})
	require.NoError(t, err)
	assert.Len(t, rec.Draft.Items, 2)

	// the template is copied, not changed
	assert.Equal(t, "8000.00", c.Items[0].NetPrice.StringFixed(2))
}

// the items change before the VAT is figured: split payment from the
// changed prices
func TestNewSale_ItemsSplitPayment(t *testing.T) {
	c := polishClient("acme", "5260250274")
	c.Items[0].Annex15, c.Items[0].Name = true, "Roboty budowlane"
	c.Items[0].NetPrice = *money("10000.00")
	rec, err := NewSale(plnProfile(t), c, booksNIP, nil, SaleOptions{Today: today})
	require.NoError(t, err)
	assert.False(t, rec.Draft.SplitPayment, "12,300.00 PLN gross")

	rec, err = NewSale(plnProfile(t), c, booksNIP, nil, SaleOptions{Today: today, Items: []ItemChange{change("1", "13000.00")}})
	require.NoError(t, err)
	assert.True(t, rec.Draft.SplitPayment, "15,990.00 PLN gross")
	assert.Equal(t, "15990.00", rec.Draft.GrossTotal.StringFixed(2))
	assert.Empty(t, texts(rec.Validate()))
}

// a Polish buyer in EUR: the VAT in PLN from the changed price at the rate
// of the date the issue date gives, the PLN account for it; the due date
// from the issue date
func TestNewSale_ItemsPolishInEUR(t *testing.T) {
	var asked []string
	issue := books.NewDate(2026, 11, 3)
	rec, err := NewSale(eurProfile(t), eurClient(true), booksNIP, nil, SaleOptions{Today: today, IssueDate: issue, Period: month(t, "2026-10"),
		Items: []ItemChange{change("1", "2000.00")}, Rate: rateOf("4.2567", &asked)})
	require.NoError(t, err)
	d := rec.Draft
	assert.Equal(t, []string{"EUR 2026-10-31"}, asked, "issued after the services end: the completion's date")
	require.Len(t, d.VAT, 1)
	assert.Equal(t, "460.00", d.VAT[0].VAT.StringFixed(2))
	assert.Equal(t, "1958.08", d.VAT[0].VATPLN.StringFixed(2))
	require.NotNil(t, d.Payment.VATAccount)
	assert.Equal(t, "PL27114020040000300201355387", d.Payment.VATAccount.BankAccount)
	assert.Equal(t, issue.AddDays(termDays(eurProfile(t), eurClient(true))), d.Payment.DueDate)
	assert.Empty(t, texts(rec.Validate()))
}

// a comparison numbers aga's invoice as the pattern does, even when another
// sale holds the number: the caller reports it
func TestNewSale_TakenNumberOK(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	existing := []Existing{{Number: "FV/2026/10/001", BuyerTaxID: "LT999999999", ServicePeriod: period(t, "2026-10")}}
	_, err := NewSale(p, c, booksNIP, existing, SaleOptions{Today: today, Number: "FV/2026/10/001"})
	assert.ErrorContains(t, err, "invoice number FV/2026/10/001 is already used")

	rec, err := NewSale(p, c, booksNIP, existing, SaleOptions{Today: today, Number: "FV/2026/10/001", TakenNumberOK: true})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/10/001", rec.Draft.Number)
}

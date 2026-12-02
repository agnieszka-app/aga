package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// polishIssued is an issued invoice to the Polish client acme: 1000.00 at
// 23% and 500.00 at 8%
func polishIssued(t *testing.T) (SaleRecord, Client, Profile) {
	t.Helper()
	p, c := plnProfile(t), polishClient("acme", "5260250274")
	c.Items = append(c.Items, books.InvoiceItem{Name: "Szkolenie", Quantity: c.Items[0].Quantity, NetPrice: *money("500.00"), VATRate: "8"})
	c.Items[0].NetPrice = *money("1000.00")
	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today})
	require.NoError(t, err)
	return rec, c, p
}

// a wrong rate on the first item: its figures before and after, a decrease
// as a whole
func TestNewCorrection_PolishWrongRate(t *testing.T) {
	original, c, p := polishIssued(t)
	kor, err := NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, nil,
		CorrectionOptions{Today: today, Cause: books.CauseMistake, Reason: "błędna stawka", Item: 1, Rate: "8"})
	require.NoError(t, err)
	d := kor.Record.Draft
	require.NotNil(t, d.Correction)
	assert.Equal(t, original.Draft.VAT, d.Correction.VATBefore)
	require.Len(t, d.VAT, 1)
	assert.Equal(t, "8 1500.00 120.00", d.VAT[0].Rate+" "+d.VAT[0].Net.StringFixed(2)+" "+d.VAT[0].VAT.StringFixed(2))
	assert.Equal(t, 2, d.CorrectionTypKorekty())
	assert.Equal(t, "-150.00", d.GrossDifference().StringFixed(2))
	assert.Empty(t, texts(kor.Record.Validate()))
	assert.Equal(t, "PL27114020040000300201355387", d.Payment.BankAccount, "the account of the invoice's currency")

	// before any VAT is booked: no TypKorekty
	kor, err = NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, nil,
		CorrectionOptions{Today: today, Cause: books.CauseMistake, Reason: "błędna stawka", Item: 1, Rate: "8", BeforeBooking: true})
	require.NoError(t, err)
	assert.Equal(t, 0, kor.Record.Draft.CorrectionTypKorekty())
}

func TestNewCorrection_PolishRefusals(t *testing.T) {
	original, c, p := polishIssued(t)
	_, err := NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, nil,
		CorrectionOptions{Today: today, Cause: books.CauseMistake, Reason: "x", Item: 1, Rate: "7"})
	assert.EqualError(t, err, `--vat-rate "7": a Polish invoice's item is at 23, 8 or 5`)
	_, err = NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, nil,
		CorrectionOptions{Today: today, Cause: books.CauseMistake, Reason: "x", Item: 1, Price: money("1100.00"), Rate: "5"})
	assert.ErrorContains(t, err, "the correction raises the base and lowers the VAT, or the reverse")

	eu, _ := originalSale(t)
	euClient := exampleClient(t)
	_, err = NewCorrection(eu, originalKSeF, nil, exampleProfile(t), &euClient, booksNIP, nil,
		CorrectionOptions{Today: today, Cause: books.CauseMistake, Reason: "x", Rate: "23"})
	assert.ErrorContains(t, err, "--vat-rate is for an invoice to a Polish buyer")
}

// another NIP on the client record makes a correction to zero and a new
// invoice, whose VAT and metoda kasowa are computed again
func TestNewCorrection_PolishNIPChange(t *testing.T) {
	original, c, p := polishIssued(t)
	c.NIP = "1111111111"
	kor, err := NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, nil,
		CorrectionOptions{Today: today, Reason: "inny nabywca", Buyer: true, CashMethod: func(books.Month) bool { return true }})
	require.NoError(t, err)
	require.NotNil(t, kor.Next, "a correction to zero and a new invoice")
	assert.Equal(t, "0.00", kor.Record.Draft.GrossTotal.StringFixed(2))
	next := kor.Next.Draft
	assert.Equal(t, "1111111111", next.Buyer.NIP)
	assert.Equal(t, "1770.00", next.GrossTotal.StringFixed(2))
	assert.True(t, *next.CashAccounting, "the books' method of its month")
}

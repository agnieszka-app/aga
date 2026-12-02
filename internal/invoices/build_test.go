package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const booksNIP = "5555555555"

var today = books.NewDate(2026, 10, 31)

func money(s string) *books.Money {
	m := books.NewMoney(decimal.RequireFromString(s))
	return &m
}

func month(t *testing.T, s string) *books.Month {
	t.Helper()
	m, err := books.ParseMonth(s)
	require.NoError(t, err)
	return &m
}

func period(t *testing.T, s string) books.Period {
	m := month(t, s)
	return books.Period{From: m.FirstDay(), To: m.LastDay()}
}

func TestNewSaleDefaults(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today})
	require.NoError(t, err)

	d := rec.Draft
	assert.Equal(t, SchemaSale, rec.Schema)
	assert.Equal(t, "uab-example", rec.Client)
	assert.Equal(t, "FV/2026/10/001", d.Number)
	assert.Equal(t, today, d.IssueDate)
	assert.Equal(t, period(t, "2026-10"), d.ServicePeriod, "the first invoice is for the issue month")
	assert.Equal(t, books.NewDate(2026, 11, 30), d.Payment.DueDate, "the client's 30 days")
	assert.Equal(t, fa3.Seller{Name: p.Seller.Name, NIP: booksNIP, Address: p.Seller.Address, Contact: p.Seller.Contact}, d.Seller)
	assert.Equal(t, fa3.Buyer{Name: c.Name, Country: "LT", VATID: c.VATID, Address: c.Address}, d.Buyer)
	assert.Equal(t, c.Items, d.Items)
	assert.Equal(t, fa3.Payment{DueDate: d.Payment.DueDate, BankAccount: p.Payment.BankAccount, SWIFT: p.Payment.SWIFT, BankName: p.Payment.BankName}, d.Payment)
	require.NotNil(t, d.CashAccounting)
	assert.False(t, *d.CashAccounting)
	assert.Empty(t, texts(rec.Validate()))

	// the profile's term without one of the client's
	c.TermDays = nil
	rec, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today})
	require.NoError(t, err)
	assert.Equal(t, books.NewDate(2026, 11, 14), rec.Draft.Payment.DueDate)

	// the template is copied, not shared
	rec.Draft.Items[0].Name = "changed"
	assert.Equal(t, "Software development services", c.Items[0].Name)
}

func TestNewSalePeriod(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	record := func(m string) Existing {
		return Existing{Number: "FV/x/" + m, Client: c.ID, ServicePeriod: period(t, m)}
	}
	booksSale := func(m string) Existing {
		return Existing{Number: "FV/b/" + m, BuyerTaxID: c.VATID, ServicePeriod: period(t, m)}
	}
	tests := []struct {
		name     string
		issue    books.Date
		existing []Existing
		want     string
	}{
		{"after September's record", today, []Existing{record("2026-09")}, "2026-10"},
		{"after September's books sale", today, []Existing{booksSale("2026-08"), booksSale("2026-09")}, "2026-10"},
		{"invoiced early in November for October", books.NewDate(2026, 11, 3), []Existing{record("2026-09")}, "2026-10"},
		{"after a pause", today, []Existing{record("2026-03")}, "2026-10"},
		{"another client's invoice", today, []Existing{{Number: "FV/o", Client: "acme", BuyerTaxID: "DE1", ServicePeriod: period(t, "2026-10")}}, "2026-10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, err := NewSale(p, c, booksNIP, tt.existing, SaleOptions{Today: tt.issue})
			require.NoError(t, err)
			assert.Equal(t, period(t, tt.want), rec.Draft.ServicePeriod)
		})
	}

	rec, err := NewSale(p, c, booksNIP, []Existing{record("2026-09")}, SaleOptions{Today: today, Period: month(t, "2026-08"), Again: true})
	require.NoError(t, err)
	assert.Equal(t, period(t, "2026-08"), rec.Draft.ServicePeriod, "--period wins")
}

func TestNewSaleGuard(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	existing := []Existing{{Number: "FV/2026/10/001", BuyerTaxID: c.VATID, ServicePeriod: period(t, "2026-10")}}

	_, err := NewSale(p, c, booksNIP, existing, SaleOptions{Today: today})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "UAB Example already has invoice FV/2026/10/001 for 2026-10; add --again for a second one")

	rec, err := NewSale(p, c, booksNIP, existing, SaleOptions{Today: today, Again: true})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/10/002", rec.Draft.Number)
}

func TestNewSaleNumbers(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	existing := []Existing{
		{Number: "FV/2026/10/001", Client: "acme"},
		{Number: "FV/2026/10/002", Client: "acme"},
		{Number: "123/092026/5"},
	}
	rec, err := NewSale(p, c, booksNIP, existing, SaleOptions{Today: today})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/10/003", rec.Draft.Number)

	rec, err = NewSale(p, c, booksNIP, existing, SaleOptions{Today: today, Number: " FV/2026/10/099 "})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/10/099", rec.Draft.Number)

	_, err = NewSale(p, c, booksNIP, existing, SaleOptions{Today: today, Number: "FV/2026/10/002"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invoice number FV/2026/10/002 is already used; give another with --number")

	_, err = NewSale(p, c, booksNIP, existing, SaleOptions{Today: today, Number: "FV-2026-10-002"})
	require.ErrorIs(t, err, books.ErrStemCollision)

	// January's counter for a December service counts January's numbers,
	// whatever year the records are filed under
	jan := books.NewDate(2027, 1, 4)
	rec, err = NewSale(p, c, booksNIP, []Existing{{Number: "FV/2027/01/001", Client: "acme", ServicePeriod: period(t, "2026-12")}},
		SaleOptions{Today: jan, Period: month(t, "2026-12")})
	require.NoError(t, err)
	assert.Equal(t, "FV/2027/01/002", rec.Draft.Number)
	assert.Equal(t, 2026, rec.Year())
}

func TestNewSaleClientNumbering(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	november5 := books.NewDate(2026, 11, 5)
	october := month(t, "2026-10")

	// a supplier id, the service month and year, the issue day: no counter
	c.Numbering = "123/{mm:service}{yyyy:service}/{d}"
	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: november5, Period: october})
	require.NoError(t, err)
	assert.Equal(t, "123/102026/5", rec.Draft.Number)

	// the same day and month again: --again, and then a number of your own
	existing := []Existing{{Number: "123/102026/5", Client: c.ID, ServicePeriod: period(t, "2026-10")}}
	_, err = NewSale(p, c, booksNIP, existing, SaleOptions{Today: november5, Period: october})
	assert.ErrorContains(t, err, "add --again for a second one")
	_, err = NewSale(p, c, booksNIP, existing, SaleOptions{Today: november5, Period: october, Again: true})
	assert.EqualError(t, err, "invoice number 123/102026/5 is already used; give another with --number")
	rec, err = NewSale(p, c, booksNIP, existing, SaleOptions{Today: november5, Period: october, Again: true, Number: "123/102026/5a"})
	require.NoError(t, err)
	assert.Equal(t, "123/102026/5a", rec.Draft.Number)

	// a pattern with its own prefix counts its own numbers, beside the profile's
	c.Numbering = "NW/{yyyy}/{nn}"
	existing = []Existing{{Number: "FV/2026/11/001", Client: "acme"}, {Number: "NW/2026/01", Client: c.ID}}
	rec, err = NewSale(p, c, booksNIP, existing, SaleOptions{Today: november5, Again: true})
	require.NoError(t, err)
	assert.Equal(t, "NW/2026/02", rec.Draft.Number)

	other := exampleClient(t)
	other.ID, other.VATID = "acme", "LT999999999"
	rec, err = NewSale(p, other, booksNIP, existing, SaleOptions{Today: november5})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/11/002", rec.Draft.Number, "a client without a pattern takes the profile's")

	// two clients with the same pattern share its counter
	other.Numbering = c.Numbering
	rec, err = NewSale(p, other, booksNIP, existing, SaleOptions{Today: november5})
	require.NoError(t, err)
	assert.Equal(t, "NW/2026/02", rec.Draft.Number)
}

func TestNewSaleItems(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	qty := books.NewFraction(decimal.RequireFromString("160"))

	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Price: money("45.00"), Qty: &qty})
	require.NoError(t, err)
	assert.Equal(t, "45.00", rec.Draft.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "160", rec.Draft.Items[0].Quantity.String())

	c.Items = append(c.Items, books.InvoiceItem{Name: "Hosting", Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: *money("20.00")})
	_, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Price: money("5000.00")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the invoice has 2 items; say which one with --item")

	rec, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Item: 2, Price: money("25.00")})
	require.NoError(t, err)
	assert.Equal(t, "8000.00", rec.Draft.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "25.00", rec.Draft.Items[1].NetPrice.StringFixed(2))

	_, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Item: 3, Price: money("1.00")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the invoice has no item 3; it has 2")
}

func TestNewSaleFromDraft(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	oneOff := exampleRecord[SaleRecord](t, "invoice-sale").Draft
	oneOff.Items = []books.InvoiceItem{{Name: "Workshop", Quantity: books.NewFraction(decimal.NewFromInt(2)), Unit: "day", NetPrice: *money("1200.00")}}

	rec, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, From: &oneOff, Period: month(t, "2026-09")})
	require.NoError(t, err)
	assert.Equal(t, oneOff.Items, rec.Draft.Items)
	assert.Equal(t, "FV/2026/10/001", rec.Draft.Number, "the number comes from the pattern")
	assert.Equal(t, period(t, "2026-09"), rec.Draft.ServicePeriod)
	assert.Equal(t, books.NewDate(2026, 11, 30), rec.Draft.Payment.DueDate)
}

func TestNewSaleInvalid(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	_, err := NewSale(p, c, "1234567890", nil, SaleOptions{Today: today})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the invoice would not be valid")
	assert.Contains(t, err.Error(), "seller.nip")

	p.Numbering = "FV/{nnn}"
	_, err = NewSale(p, c, booksNIP, nil, SaleOptions{Today: today})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "has no year")

	_, err = NewSale(exampleProfile(t), c, booksNIP, nil, SaleOptions{Today: today, Booking: Booking{PIT: "kasowy"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `booking.pit "kasowy"`)
}

func TestReplaceSale(t *testing.T) {
	p, c := exampleProfile(t), exampleClient(t)
	old, err := NewSale(p, c, booksNIP, nil, SaleOptions{Today: today, Price: money("5000.00"), Booking: Booking{PIT: "cash"}})
	require.NoError(t, err)
	others := []Existing{{Number: "FV/2026/10/002", Client: "acme", ServicePeriod: period(t, "2026-10")}}

	// a new price, and the profile's new bank and the client's new address
	p.Payment.BankAccount = "LT121000011101001000"
	c.Address.Line2 = "01104 Vilnius"
	c.Items[0].NetPrice = *money("9999.00")
	rec, err := ReplaceSale(old, p, &c, booksNIP, others, SaleOptions{Today: books.NewDate(2026, 11, 2), Price: money("7480.00")})
	require.NoError(t, err)
	d := rec.Draft
	assert.Equal(t, "FV/2026/10/001", d.Number, "the number is kept")
	assert.Equal(t, old.Draft.IssueDate, d.IssueDate, "so are the dates")
	assert.Equal(t, old.Draft.ServicePeriod, d.ServicePeriod)
	assert.Equal(t, old.Draft.Payment.DueDate, d.Payment.DueDate)
	assert.Equal(t, "7480.00", d.Items[0].NetPrice.StringFixed(2), "the old items, with the new price")
	assert.Equal(t, "LT121000011101001000", d.Payment.BankAccount)
	assert.Equal(t, "01104 Vilnius", d.Buyer.Address.Line2)
	assert.Equal(t, "cash", rec.Booking.PIT, "the booking is kept")

	// a new issue date moves the due date by the term; booking choices merge
	rec, err = ReplaceSale(old, p, &c, booksNIP, others, SaleOptions{IssueDate: books.NewDate(2026, 11, 3), Booking: Booking{Rate: "8.5"}})
	require.NoError(t, err)
	assert.Equal(t, books.NewDate(2026, 12, 3), rec.Draft.Payment.DueDate)
	assert.Equal(t, Booking{Rate: "8.5", PIT: "cash"}, rec.Booking)

	// another number must be free, and another period is guarded
	_, err = ReplaceSale(old, p, &c, booksNIP, others, SaleOptions{Number: "FV/2026/10/002"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already used")
	_, err = ReplaceSale(old, p, &c, booksNIP, []Existing{{Number: "FV/2026/09/001", Client: c.ID, ServicePeriod: period(t, "2026-09")}},
		SaleOptions{Period: month(t, "2026-09")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already has invoice FV/2026/09/001 for 2026-09")

	// other dates renumber only a number the pattern made from the dates it shows
	rec, err = ReplaceSale(old, p, &c, booksNIP, others, SaleOptions{IssueDate: old.Draft.IssueDate.Month().FirstDay()})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/10/001", rec.Draft.Number, "another day of the same month: FV/{yyyy}/{mm}/{nnn} shows no day")
	rec, err = ReplaceSale(old, p, &c, booksNIP, others, SaleOptions{IssueDate: books.NewDate(2026, 11, 3)})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/11/001", rec.Draft.Number, "another month")
	rec, err = ReplaceSale(old, p, &c, booksNIP, others, SaleOptions{Period: month(t, "2026-11")})
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/10/001", rec.Draft.Number, "the service month is not in the pattern")

	day := c
	day.Numbering = "123/{mm:service}{yyyy:service}/{d}"
	ofDay, err := NewSale(p, day, booksNIP, nil, SaleOptions{Today: books.NewDate(2026, 11, 5), Period: month(t, "2026-10")})
	require.NoError(t, err)
	require.Equal(t, "123/102026/5", ofDay.Draft.Number)
	rec, err = ReplaceSale(ofDay, p, &day, booksNIP, nil, SaleOptions{IssueDate: books.NewDate(2026, 11, 6)})
	require.NoError(t, err)
	assert.Equal(t, "123/102026/6", rec.Draft.Number, "another issue day")
	rec, err = ReplaceSale(ofDay, p, &day, booksNIP, nil, SaleOptions{Period: month(t, "2026-09")})
	require.NoError(t, err)
	assert.Equal(t, "123/092026/5", rec.Draft.Number, "another service month")
	typed := ofDay
	typed.Draft.Number = "123/102026/5a"
	rec, err = ReplaceSale(typed, p, &day, booksNIP, nil, SaleOptions{IssueDate: books.NewDate(2026, 11, 6)})
	require.NoError(t, err)
	assert.Equal(t, "123/102026/5a", rec.Draft.Number, "a number the pattern does not write stays")
	rec, err = ReplaceSale(ofDay, p, nil, booksNIP, nil, SaleOptions{IssueDate: books.NewDate(2026, 11, 6)})
	require.NoError(t, err)
	assert.Equal(t, "123/102026/5", rec.Draft.Number, "without a client the profile's pattern, which did not write it")

	// a price-only replace does not read the pattern, even a broken one
	broken := day
	broken.Numbering = "{n}"
	_, err = ReplaceSale(ofDay, p, &broken, booksNIP, nil, SaleOptions{Price: money("1.00")})
	assert.NoError(t, err)

	// a one-off without a client keeps its buyer
	old.Client = ""
	old.Draft.Buyer.Name = "One-off GmbH"
	rec, err = ReplaceSale(old, p, nil, booksNIP, others, SaleOptions{})
	require.NoError(t, err)
	assert.Equal(t, "One-off GmbH", rec.Draft.Buyer.Name)
	assert.Empty(t, rec.Client)
}

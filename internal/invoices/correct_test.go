package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the KSeF number of the example invoice FV/2026/10/001
const originalKSeF = "5555555555-20261031-0000000000A1-A1"

var correctionDay = books.NewDate(2026, 11, 4)

func originalSale(t *testing.T) (SaleRecord, []Existing) {
	t.Helper()
	rec := exampleRecord[SaleRecord](t, "invoice-sale")
	return rec, []Existing{{Number: rec.Number(), Client: rec.Client, BuyerTaxID: rec.Draft.Buyer.VATID, ServicePeriod: rec.Draft.ServicePeriod}}
}

func correct(t *testing.T, original SaleRecord, issued []SaleRecord, c *Client, existing []Existing, o CorrectionOptions) (Correction, error) {
	t.Helper()
	o.Today = correctionDay
	if o.Reason == "" {
		o.Reason = "150 h, not 160"
	}
	return NewCorrection(original, originalKSeF, issued, exampleProfile(t), c, booksNIP, existing, o)
}

func TestNewCorrection_Amount(t *testing.T) {
	original, existing := originalSale(t)
	c := exampleClient(t)
	kor, err := correct(t, original, nil, &c, existing, CorrectionOptions{Cause: books.CauseMistake, Price: money("7500")})
	require.NoError(t, err)
	require.Nil(t, kor.Next)
	d := kor.Record.Draft
	assert.Equal(t, "KOR/2026/11/001", d.Number)
	assert.Equal(t, "uab-example", kor.Record.Client)
	assert.Equal(t, correctionDay, d.IssueDate)
	assert.Equal(t, original.Draft.ServicePeriod, d.ServicePeriod, "the original's month")
	assert.Equal(t, books.NewDate(2026, 12, 4), d.Payment.DueDate, "the client's term from the correction")
	require.NotNil(t, d.Correction)
	assert.Equal(t, "mistake 150 h, not 160 FV/2026/10/001 2026-10-31 "+originalKSeF,
		d.Correction.Cause+" "+d.Correction.Reason+" "+d.Correction.Corrects.Number+" "+d.Correction.Corrects.IssueDate.String()+" "+d.Correction.Corrects.KSeFNumber)
	assert.Equal(t, "8000.00 7500.00", d.Correction.ItemsBefore[0].NetPrice.StringFixed(2)+" "+d.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "-500.00", d.Difference().StringFixed(2))
	assert.Empty(t, texts(kor.Record.Validate()))
	assert.Equal(t, "8000.00", original.Draft.Items[0].NetPrice.StringFixed(2), "the original is not touched")
}

func TestNewCorrection_StartsFromTheLatestCorrection(t *testing.T) {
	original, existing := originalSale(t)
	c := exampleClient(t)
	first, err := correct(t, original, nil, &c, existing, CorrectionOptions{Cause: books.CauseMistake, Price: money("7500")})
	require.NoError(t, err)
	existing = append(existing, Existing{Number: first.Record.Number(), Correction: true})

	second, err := correct(t, original, []SaleRecord{first.Record}, &c, existing, CorrectionOptions{Cause: books.CauseLater, Price: money("7000"), Reason: "discount"})
	require.NoError(t, err)
	d := second.Record.Draft
	assert.Equal(t, "KOR/2026/11/002", d.Number)
	assert.Equal(t, "7500.00 7000.00", d.Correction.ItemsBefore[0].NetPrice.StringFixed(2)+" "+d.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "FV/2026/10/001", d.Correction.Corrects.Number, "it corrects the original, not the first correction")

	_, err = correct(t, first.Record, nil, &c, existing, CorrectionOptions{Cause: books.CauseMistake, Price: money("1")})
	assert.ErrorContains(t, err, "KOR/2026/11/001 is a correction; correct its invoice FV/2026/10/001 instead")
}

func TestNewCorrection_ZeroNameAndBuyer(t *testing.T) {
	original, existing := originalSale(t)
	c := exampleClient(t)

	zero, err := correct(t, original, nil, &c, existing, CorrectionOptions{Zero: true, Reason: "issued twice"})
	require.NoError(t, err)
	assert.Nil(t, zero.Next)
	assert.Equal(t, books.CauseMistake, zero.Record.Draft.Correction.Cause)
	assert.True(t, zero.Record.Draft.Items[0].Quantity.IsZero())
	assert.Equal(t, "-8000.00", zero.Record.Draft.Difference().StringFixed(2))

	name, err := correct(t, original, nil, &c, existing, CorrectionOptions{Name: "Software development, contract 7/2026"})
	require.NoError(t, err)
	assert.Empty(t, name.Record.Draft.Correction.Cause)
	assert.Equal(t, []int{1}, name.Record.Draft.ChangedItems())

	renamed := c
	renamed.Name = "UAB Example Group"
	buyer, err := correct(t, original, nil, &renamed, existing, CorrectionOptions{Buyer: true})
	require.NoError(t, err)
	require.NotNil(t, buyer.Record.Draft.Correction.BuyerBefore)
	assert.Equal(t, "UAB Example -> UAB Example Group", buyer.Record.Draft.Correction.BuyerBefore.Name+" -> "+buyer.Record.Draft.Buyer.Name)
	assert.Nil(t, buyer.Next)
}

func TestNewCorrection_ZeroAndANewInvoice(t *testing.T) {
	original, existing := originalSale(t)
	original.Booking = Booking{Rate: "8.5"}
	c := exampleClient(t)

	t.Run("a new VAT ID", func(t *testing.T) {
		moved := c
		moved.VATID = "LT999999999"
		kor, err := correct(t, original, nil, &moved, existing, CorrectionOptions{Buyer: true, Reason: "wrong VAT ID"})
		require.NoError(t, err)
		require.NotNil(t, kor.Next)
		assert.True(t, kor.Record.Draft.Items[0].Quantity.IsZero(), "the original goes to zero")
		assert.Nil(t, kor.Record.Draft.Correction.BuyerBefore, "the correction keeps the buyer it corrects")
		assert.Equal(t, books.CauseMistake, kor.Record.Draft.Correction.Cause)
		next := kor.Next
		assert.Equal(t, next.Number(), kor.Record.FollowedBy)
		assert.Equal(t, "FV/2026/11/001 LT999999999 2026-10 8000.00 8.5 uab-example",
			next.Number()+" "+next.Draft.Buyer.VATID+" "+next.Draft.ServicePeriod.To.Month().String()+" "+next.Draft.Items[0].NetPrice.StringFixed(2)+" "+next.Booking.Rate+" "+next.Client)
		assert.Nil(t, next.Draft.Correction)
	})

	t.Run("a wrong month", func(t *testing.T) {
		kor, err := correct(t, original, nil, &c, existing, CorrectionOptions{Period: month(t, "2026-11"), Reason: "wrong month"})
		require.NoError(t, err)
		require.NotNil(t, kor.Next)
		assert.Equal(t, period(t, "2026-11"), kor.Next.Draft.ServicePeriod)
		assert.Equal(t, period(t, "2026-10"), kor.Record.Draft.ServicePeriod)

		again, err := correct(t, original, nil, &c, existing, CorrectionOptions{Period: month(t, "2026-11"), Reason: "wrong month",
			Number: "KOR/2026/11/009", NextNumber: "FV/2026/11/009"})
		require.NoError(t, err)
		assert.Equal(t, "KOR/2026/11/009 FV/2026/11/009", again.Record.Number()+" "+again.Next.Number(), "made again with its numbers")
	})
}

func TestNewCorrection_Refusals(t *testing.T) {
	original, existing := originalSale(t)
	c := exampleClient(t)
	moved := c
	moved.VATID = "LT999999999"
	tests := []struct {
		name   string
		client *Client
		o      CorrectionOptions
		want   string
	}{
		{"no reason", &c, CorrectionOptions{Cause: books.CauseMistake, Price: money("1"), Reason: " "}, "--reason is required"},
		{"amount without cause", &c, CorrectionOptions{Price: money("7500")}, "an amount change needs --cause mistake (an error on the invoice) or --cause later (agreed after the sale)"},
		{"unknown cause", &c, CorrectionOptions{Cause: "rabat", Price: money("7500")}, `--cause "rabat" must be mistake or later`},
		{"cause without amounts", &c, CorrectionOptions{Cause: books.CauseMistake, Name: "Other"}, "--cause is only for a change of amounts"},
		{"later zero", &c, CorrectionOptions{Cause: books.CauseLater, Zero: true}, "--cause later is not for --zero, --period or a new VAT ID: those correct a mistake"},
		{"later period", &c, CorrectionOptions{Cause: books.CauseLater, Period: month(t, "2026-11")}, "--cause later is not for --zero, --period or a new VAT ID"},
		{"zero with a price", &c, CorrectionOptions{Zero: true, Price: money("1")}, "--zero and --period correct the whole invoice; they take no other change"},
		{"zero and period", &c, CorrectionOptions{Zero: true, Period: month(t, "2026-11")}, "--period makes a correction to zero and a new invoice; --zero is not needed"},
		{"a new VAT ID with a price", &moved, CorrectionOptions{Buyer: true, Cause: books.CauseMistake, Price: money("1")}, "a new VAT ID, NIP or country makes a correction to zero and a new invoice; it takes no other change"},
		{"nothing", &c, CorrectionOptions{Buyer: true}, "the correction changes nothing"},
		{"buyer without a client", nil, CorrectionOptions{Buyer: true}, "invoice FV/2026/10/001 was made without a client; --buyer takes the buyer from a client record"},
		{"a used number", &c, CorrectionOptions{Cause: books.CauseMistake, Price: money("1"), Number: "FV/2026/10/001"}, "invoice number FV/2026/10/001 is already used"},
		{"no such item", &c, CorrectionOptions{Cause: books.CauseMistake, Price: money("1"), Item: 2}, "the invoice has no item 2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := correct(t, original, nil, tc.client, existing, tc.o)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestNewCorrection_Numbering(t *testing.T) {
	original, existing := originalSale(t)
	c := exampleClient(t)
	p := exampleProfile(t)
	p.CorrectionNumbering = "K/{n}/{yyyy}"
	existing = append(existing, Existing{Number: "K/4/2026", Correction: true})
	o := CorrectionOptions{Today: correctionDay, Cause: books.CauseMistake, Price: money("7500"), Reason: "hours"}
	kor, err := NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, existing, o)
	require.NoError(t, err)
	assert.Equal(t, "K/5/2026", kor.Record.Number())

	// the client's own comes first, and counts for itself
	c.CorrectionNumbering = "KOR/123/{mm}{yyyy}/{n}"
	kor, err = NewCorrection(original, originalKSeF, nil, p, &c, booksNIP, existing, o)
	require.NoError(t, err)
	assert.Equal(t, "KOR/123/"+correctionDay.String()[5:7]+correctionDay.String()[:4]+"/1", kor.Record.Number())

	p.CorrectionNumbering = "K/{nnn}"
	assert.Contains(t, texts(p.Validate()), `invoices/profile.json: correction_numbering: numbering "K/{nnn}" has no year ({yyyy}, {yy} or their :service form), so its numbers would repeat every year`)
	assert.Equal(t, DefaultCorrectionNumbering, exampleProfile(t).CorrectionPattern())
}

func TestCorrectedInvoicesInvoiceNoMonth(t *testing.T) {
	c := exampleClient(t)
	oct, nov := period(t, "2026-10"), period(t, "2026-11")
	existing := []Existing{
		{Number: "FV/2026/10/001", Client: c.ID, ServicePeriod: oct, Zeroed: true},
		{Number: "KOR/2026/11/001", Client: c.ID, ServicePeriod: oct, Correction: true},
	}
	// October is invoiced again without --again
	rec, err := NewSale(exampleProfile(t), c, booksNIP, existing, SaleOptions{Today: correctionDay, Period: month(t, "2026-10")})
	require.NoError(t, err)
	assert.Equal(t, oct, rec.Draft.ServicePeriod)

	// the client is due for the month after its latest invoice that counts
	existing = append(existing, Existing{Number: "FV/2026/11/001", Client: c.ID, ServicePeriod: nov})
	due, ok := DueMonth(c, existing, books.NewDate(2026, 12, 28))
	require.True(t, ok)
	assert.Equal(t, "2026-12", due.Month.String())
}

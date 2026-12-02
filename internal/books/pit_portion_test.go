package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPITPortions_Accrual(t *testing.T) {
	s := pitSale("2026-10-05", "2026-09-30", "")
	s.PITPeriod = month("2026-09")
	s.Invoice.NetTotal = money("5000.00")

	portions := s.pitPortions()
	require.Len(t, portions, 1)
	p := portions[0]
	assert.Equal(t, PITCompletion, p.Cause)
	assert.Equal(t, "2026-09-30", p.Date.String())
	assert.Equal(t, month("2026-09"), p.Period)
	assert.Nil(t, p.Rate, "no rate yet: the month is incomplete")
	assert.Nil(t, p.PLN)

	s.PIT = &Converted{Amount: money("5000.00"), Rate: FXRate{Table: "189/A/NBP/2026", EffectiveDate: mustDate("2026-09-29"), Rate: NewRate(dec("4.25"))}, PLN: money("21250.00")}
	p = s.pitPortions()[0]
	require.NotNil(t, p.PLN)
	assert.Equal(t, "21250.00", p.PLN.StringFixed(2))
	assert.Equal(t, "4.2500", p.Rate.Rate.StringFixed(4))
}

func TestPITEntry_EntryDates(t *testing.T) {
	entered := mustDate("2026-10-20")
	s := pitSale("2026-10-05", "2026-09-30", "")
	s.Meta = ImportMeta{ImportedOn: mustDate("2026-10-25"), EnteredOn: &entered}
	parts := []RateAmount{{Rate: frac("0.12"), Amount: money("100.00")}}

	completion := pitEntry(s, PITPortion{Date: mustDate("2026-09-30"), Cause: PITCompletion, ByRate: parts})
	assert.Equal(t, "", completion.PITCause)
	assert.Equal(t, s.Meta.EntryDate(), completion.EntryDate)

	payment := pitEntry(s, PITPortion{Date: mustDate("2026-11-14"), Cause: PITPayment, ByRate: parts})
	assert.Equal(t, PITPayment, payment.PITCause)
	assert.Equal(t, "2026-11-14", payment.EntryDate.String(), "a payment line is entered on its own date")
	assert.Equal(t, "wpłata 2026-11-14", payment.Notes)
	assert.Empty(t, payment.Invoice, "not an exchange-difference line")

	deadline := pitEntry(s, PITPortion{Date: mustDate("2028-10-05"), Cause: PITDeadline, ByRate: parts})
	assert.Equal(t, "upływ 2 lat od wystawienia 2026-10-05", deadline.Notes)

	// the recorded entry date reaches the completion line only
	l := &Ledger{Sales: []Sale{s}}
	assert.Equal(t, "2026-10-20", l.registerLine(completion, "").EntryDate.String())
	assert.Equal(t, "2026-11-14", l.registerLine(payment, "").EntryDate.String())
	assert.Equal(t, LineInvoice, l.registerLine(payment, "").Kind)
}

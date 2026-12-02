package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
)

// fakeBooks holds booked sales by number and KSeF number, and purchases by id
// and KSeF number
type fakeBooks struct {
	sales       map[string]BookedSale
	purchases   map[string]bool
	corrections map[string]bool
}

func (f fakeBooks) Sale(number, ksefNumber string) (BookedSale, bool) {
	if s, ok := f.sales[number]; ok {
		return s, true
	}
	s, ok := f.sales[ksefNumber]
	return s, ok && ksefNumber != ""
}

func (f fakeBooks) Purchase(id, ksefNumber string) bool {
	return f.purchases[id] || (ksefNumber != "" && f.purchases[ksefNumber])
}

func (f fakeBooks) Correction(number, ksefNumber string) bool {
	return f.corrections[number] || (ksefNumber != "" && f.corrections[ksefNumber])
}

func journal(status ksef.SubmissionStatus) *ksef.Submission {
	j := &ksef.Submission{Status: status}
	if status == ksef.StatusAccepted {
		j.KSeFNumber = "5555555555-20261031-0A1B2C3D4E5F-01"
	}
	if status == ksef.StatusRejected {
		j.StatusDescription = "Błąd weryfikacji semantyki dokumentu faktury"
	}
	return j
}

func TestSaleStatus(t *testing.T) {
	rec := exampleRecord[SaleRecord](t, "invoice-sale")
	none := fakeBooks{}
	tests := []struct {
		name    string
		journal *ksef.Submission
		want    State
	}{
		{"no journal", nil, StateDraft},
		{"sending", journal(ksef.StatusSending), StateSending},
		{"pending", journal(ksef.StatusPending), StatePending},
		{"unresolved", journal(ksef.StatusUnresolved), StateUnresolved},
		{"rejected", journal(ksef.StatusRejected), StateRejected},
		{"accepted, not booked", journal(ksef.StatusAccepted), StateAccepted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, SaleStatus(rec, tt.journal, none, today).State)
		})
	}
	assert.Equal(t, "Błąd weryfikacji semantyki dokumentu faktury", SaleStatus(rec, journal(ksef.StatusRejected), none, today).Detail)

	// booked, found by its number or by its KSeF number
	due := books.NewDate(2026, 11, 14)
	byNumber := fakeBooks{sales: map[string]BookedSale{"FV/2026/10/001": {Total: *money("8000.00"), Due: due}}}
	st := SaleStatus(rec, journal(ksef.StatusAccepted), byNumber, today)
	assert.Equal(t, StateOutstanding, st.State)
	assert.Equal(t, "8000.00", st.Outstanding.StringFixed(2))
	byKSeF := fakeBooks{sales: map[string]BookedSale{"5555555555-20261031-0A1B2C3D4E5F-01": {Total: *money("8000.00"), Paid: *money("8000.00")}}}
	assert.Equal(t, StatePaid, SaleStatus(rec, journal(ksef.StatusAccepted), byKSeF, today).State)
}

func TestBookedStatus(t *testing.T) {
	due := books.NewDate(2026, 11, 14)
	sale := BookedSale{Total: *money("8000.00"), Paid: *money("3000.00"), Due: due}
	st := BookedStatus(sale, books.NewDate(2026, 11, 14))
	assert.Equal(t, StateOutstanding, st.State, "on the due date it is not late yet")
	assert.Equal(t, "5000.00", st.Outstanding.StringFixed(2))
	assert.Equal(t, StateOverdue, BookedStatus(sale, books.NewDate(2026, 11, 15)).State)

	sale.Due = books.Date{}
	assert.Equal(t, StateOutstanding, BookedStatus(sale, books.NewDate(2027, 1, 1)).State, "without a due date never overdue")
	sale.Paid = *money("8000.01")
	st = BookedStatus(sale, today)
	assert.Equal(t, StateOverpaid, st.State, "paid more than a correction left: owed back")
	assert.Equal(t, "0.01", st.Outstanding.StringFixed(2))
	assert.False(t, st.Todo(), "a refund is settled outside aga")
}

func TestSaleStatus_Correction(t *testing.T) {
	rec := exampleRecord[SaleRecord](t, "invoice-sale")
	original := rec.Draft
	rec.Draft.Number = "KOR/2026/11/001"
	rec.Draft.Correction = &fa3.Correction{Cause: books.CauseMistake, Reason: "hours",
		Corrects: fa3.Corrected{Number: original.Number, IssueDate: original.IssueDate}, ItemsBefore: original.Items}

	st := SaleStatus(rec, journal(ksef.StatusRejected), fakeBooks{}, today)
	assert.Equal(t, "FV/2026/10/001", st.Corrects)
	assert.Equal(t, "aga invoice correct FV/2026/10/001 --replace KOR/2026/11/001", NextStep(st, rec.Number()))
	assert.Equal(t, StateAccepted, SaleStatus(rec, journal(ksef.StatusAccepted), fakeBooks{}, today).State)
	booked := fakeBooks{corrections: map[string]bool{"KOR/2026/11/001": true}}
	assert.Equal(t, StateBooked, SaleStatus(rec, journal(ksef.StatusAccepted), booked, today).State)
	// a correction is never looked up as a sale
	sales := fakeBooks{sales: map[string]BookedSale{"KOR/2026/11/001": {Total: *money("1")}}}
	assert.Equal(t, StateAccepted, SaleStatus(rec, journal(ksef.StatusAccepted), sales, today).State)
}

func TestPurchaseAndKSeFSaleStatus(t *testing.T) {
	p := exampleRecord[PurchaseRecord](t, "invoice-purchase")
	assert.Equal(t, StateFetched, PurchaseStatus(p, "", fakeBooks{}).State)
	st := PurchaseStatus(p, "advance invoice (ZAL)", fakeBooks{})
	assert.Equal(t, Status{State: StateCannotBook, Detail: "advance invoice (ZAL)"}, st)
	assert.Equal(t, StateBooked, PurchaseStatus(p, "", fakeBooks{purchases: map[string]bool{p.ID(): true}}).State)
	assert.Equal(t, StateBooked, PurchaseStatus(p, "", fakeBooks{purchases: map[string]bool{p.KSeFNumber: true}}).State,
		"imported from its PDF with its KSeF number")
	p.Skip = &Skip{Reason: "private"}
	assert.Equal(t, Status{State: StateSkipped, Detail: "private"}, PurchaseStatus(p, "advance invoice (ZAL)", fakeBooks{}))

	k := exampleRecord[KSeFSaleRecord](t, "ksef-sale")
	assert.Equal(t, StateInKSeF, KSeFSaleStatus(k, "", fakeBooks{}, today).State)
	assert.Equal(t, Status{State: StateCannotBook, Detail: "it carries a JPK_V7M marker"}, KSeFSaleStatus(k, "it carries a JPK_V7M marker", fakeBooks{}, today))
	booked := fakeBooks{sales: map[string]BookedSale{k.KSeFNumber: {Total: *money("5000.00"), Paid: *money("5000.00")}}}
	assert.Equal(t, StatePaid, KSeFSaleStatus(k, "", booked, today).State, "booked from its PDF with its KSeF number")
	assert.Equal(t, StatePaid, KSeFSaleStatus(k, "it carries a JPK_V7M marker", booked, today).State, "booked from its PDF though its XML is refused")
	booked = fakeBooks{sales: map[string]BookedSale{k.Number: {Total: *money("5000.00")}}}
	assert.Equal(t, StateOutstanding, KSeFSaleStatus(k, "", booked, today).State, "booked from its PDF by number")
	k.Skip = &Skip{Reason: "a test invoice"}
	assert.Equal(t, StateSkipped, KSeFSaleStatus(k, "it carries a JPK_V7M marker", fakeBooks{}, today).State)
}

func TestNextStep(t *testing.T) {
	tests := []struct {
		st   Status
		want string
	}{
		{Status{State: StateDraft}, "aga invoice issue FV/1"},
		{Status{State: StatePending}, "aga invoice issue FV/1"},
		{Status{State: StateUnresolved}, "aga invoice issue FV/1"},
		{Status{State: StateRejected}, "aga invoice new --replace FV/1"},
		{Status{State: StateAccepted}, "aga invoice book FV/1"},
		{Status{State: StateFetched}, "aga invoice book FV/1"},
		{Status{State: StateCannotBook}, `aga invoice skip FV/1 --reason "…"`},
		{Status{State: StateInKSeF}, "aga invoice book FV/1"},
		{Status{State: StateOverdue, Outstanding: *money("120.50")}, "aga books pay FV/1 --date YYYY-MM-DD --amount 120.50"},
		{Status{State: StatePaid}, ""},
		{Status{State: StateBooked}, ""},
		{Status{State: StateSkipped}, ""},
		{Status{State: StateOverpaid, Outstanding: *money("200.00")}, ""},
	}
	for _, tt := range tests {
		t.Run(string(tt.st.State), func(t *testing.T) {
			assert.Equal(t, tt.want, NextStep(tt.st, "FV/1"))
			assert.Equal(t, tt.want != "", tt.st.Todo())
		})
	}
}

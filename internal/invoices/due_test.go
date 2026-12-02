package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
)

func TestDueMonth(t *testing.T) {
	c := exampleClient(t)
	record := func(m string) Existing {
		return Existing{Number: "FV/x/" + m, Client: c.ID, ServicePeriod: period(t, m)}
	}
	booksSale := func(m string) Existing {
		return Existing{Number: "FV/b/" + m, BuyerTaxID: c.VATID, ServicePeriod: period(t, m)}
	}
	elsewhere := func(issued books.Date) Existing {
		return Existing{Number: "FV/e/" + issued.String(), BuyerTaxID: c.VATID, IssueDate: issued}
	}
	skipped := Existing{Number: "FV/s", BuyerTaxID: c.VATID} // a skipped sale issued elsewhere: no date
	september := []Existing{record("2026-09")}
	october := *month(t, "2026-10")
	dueOctober := Due{Month: october, By: books.NewDate(2026, 11, 15)}
	lateOctober := Due{Month: october, By: books.NewDate(2026, 11, 15), Late: true}

	tests := []struct {
		name     string
		today    books.Date
		existing []Existing
		want     Due
		due      bool
	}{
		{"never invoiced, any day", books.NewDate(2026, 10, 3), nil, Due{Month: october, First: true}, true},
		{"before October's last 7 days", books.NewDate(2026, 10, 24), september, Due{}, false},
		{"October's last 7 days", books.NewDate(2026, 10, 25), september, dueOctober, true},
		{"the deadline", books.NewDate(2026, 11, 15), september, dueOctober, true},
		{"after the deadline", books.NewDate(2026, 11, 16), september, lateOctober, true},
		{"the end of November", books.NewDate(2026, 11, 30), september, lateOctober, true},
		{"paused after November", books.NewDate(2026, 12, 1), september, Due{}, false},
		{"a record for October (a draft, or one KSeF rejected)", books.NewDate(2026, 11, 25), []Existing{record("2026-09"), record("2026-10")},
			Due{Month: *month(t, "2026-11"), By: books.NewDate(2026, 12, 15)}, true},
		{"a draft for October, early in November", books.NewDate(2026, 11, 3), []Existing{record("2026-09"), record("2026-10")}, Due{}, false},
		{"a books sale matched by VAT ID", books.NewDate(2026, 10, 28), []Existing{booksSale("2026-09")}, dueOctober, true},
		{"issued elsewhere on 31 October", books.NewDate(2026, 11, 2), []Existing{record("2026-09"), elsewhere(books.NewDate(2026, 10, 31))}, Due{}, false},
		{"issued elsewhere before the window", books.NewDate(2026, 11, 2), []Existing{record("2026-09"), elsewhere(books.NewDate(2026, 10, 2))}, dueOctober, true},
		{"a skipped sale issued elsewhere", books.NewDate(2026, 11, 2), []Existing{record("2026-09"), skipped}, dueOctober, true},
		{"only a sale issued elsewhere", books.NewDate(2026, 11, 2), []Existing{elsewhere(books.NewDate(2026, 10, 31))}, Due{}, false},
		{"only a skipped sale issued elsewhere", books.NewDate(2026, 11, 2), []Existing{skipped}, Due{Month: *month(t, "2026-11"), First: true}, true},
		{"another client's invoice", books.NewDate(2026, 10, 28),
			[]Existing{record("2026-09"), {Number: "FV/o", Client: "acme", BuyerTaxID: "DE1", ServicePeriod: period(t, "2026-10")}}, dueOctober, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, due := DueMonth(c, tt.existing, tt.today)
			assert.Equal(t, tt.due, due)
			assert.Equal(t, tt.want, got)
		})
	}
}

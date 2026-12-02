package invoices

import "github.com/agnieszka-app/aga/internal/books"

// DeadlineDay is the day of the month after a service by which its invoice is
// issued (art. 106i ust. 1 ustawy o VAT)
const DeadlineDay = 15

// dueDays is how many days before the end of a month its invoice is due
const dueDays = 7

// Due is the invoice a client is due for
type Due struct {
	// Month is the month of the services; for a first invoice the current one
	Month books.Month
	// By is the invoicing deadline, the 15th of the next month; zero for a
	// first invoice
	By books.Date
	// Late is true after By
	Late bool
	// First is true when the client has no invoice yet
	First bool
}

// DueMonth is the invoice client c is due for on today, if any. A client is
// due for the month after its latest invoice, from that month's last 7 days to
// the end of the next month, and paused after; a client never invoiced is due
// at once. A sale issued elsewhere that KSeF has carries no service period: it
// covers the month when issued from the month's last 7 days on, and a client
// with only such sales is not due until one is booked, which gives the month
func DueMonth(c Client, existing []Existing, today books.Date) (Due, bool) {
	latest, ok := latestPeriod(c, existing)
	if !ok {
		for _, e := range existing {
			if forClient(e, c) && !e.IssueDate.IsZero() {
				return Due{}, false
			}
		}
		return Due{Month: today.Month(), First: true}, true
	}

	m := latest.Month().Next()
	from := m.LastDay().AddDays(1 - dueDays)
	if today.Before(from) || today.After(m.Next().LastDay()) {
		return Due{}, false
	}
	for _, e := range existing {
		if forClient(e, c) && !e.IssueDate.IsZero() && !e.IssueDate.Before(from) {
			return Due{}, false
		}
	}
	by := m.Next().Day(DeadlineDay)
	return Due{Month: m, By: by, Late: today.After(by)}, true
}

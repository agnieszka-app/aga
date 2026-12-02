package invoices

import (
	"github.com/shopspring/decimal"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/ksef"
)

// State is how far an invoice got. It is worked out from the record, its
// documents and the books every time, never stored
type State string

// the states of an invoice
const (
	// StateDraft is a sale aga issues, not sent yet (or never: an XML
	// without a journal was not sent)
	StateDraft State = "draft"
	// the states of a send, from its journal
	StateSending    State = "sending"
	StatePending    State = "pending"
	StateUnresolved State = "unresolved"
	StateRejected   State = "rejected"
	StateAccepted   State = "accepted"
	// StateInKSeF is a sale issued elsewhere that KSeF has and the books lack
	StateInKSeF State = "in_ksef"
	// StateFetched is a purchase from KSeF the books lack
	StateFetched State = "fetched"
	// StateCannotBook is a fetched purchase aga cannot read into the books
	StateCannotBook State = "cannot_book"
	// StateSkipped is a fetched invoice that stays out of the books
	StateSkipped State = "skipped"
	// StateBooked is a purchase, or a correction invoice, in the books
	StateBooked State = "booked"
	// the states of a sale in the books, by what it is still owed
	StatePaid        State = "paid"
	StateOutstanding State = "outstanding"
	StateOverdue     State = "overdue"
	// StateOverpaid is a sale paid more than a correction left of it: the
	// buyer is owed the rest, refunded outside aga
	StateOverpaid State = "overpaid"
)

// BookedSale is what the books know about a sale
type BookedSale struct {
	Number string
	Total  books.Money
	Paid   books.Money
	// OwedVATPLN is the VAT in PLN still owed on a Polish invoice in another
	// currency whose VAT is payable in PLN; Total and Paid are its net then
	OwedVATPLN books.Money
	// Overpaid is a sale the books find paid more than it is
	Overpaid bool
	// Due is the payment due date printed on the invoice, if any
	Due books.Date
}

// Books is what the books hold about invoices, as their states need it
type Books interface {
	// Sale finds a sale by its number, or by its KSeF number when not empty
	Sale(number, ksefNumber string) (BookedSale, bool)
	// Purchase reports whether a purchase with id, or with the KSeF number
	// when not empty, is in the books
	Purchase(id, ksefNumber string) bool
	// Correction reports whether a correction invoice with number, or with
	// the KSeF number when not empty, is in the books
	Correction(number, ksefNumber string) bool
}

// Status is the state of an invoice with what explains it
type Status struct {
	State State
	// Detail is why a purchase cannot be booked, or KSeF's description of a
	// rejection
	Detail string
	// Outstanding is what a sale in the books is still owed, or for an
	// overpaid one what is owed back; OutstandingVATPLN the VAT in PLN still
	// owed on a Polish invoice in another currency whose VAT is payable in
	// PLN
	Outstanding       books.Money
	OutstandingVATPLN books.Money
	// Corrects is the invoice a correction invoice corrects
	Corrects string
}

// SaleStatus is the state of a sale aga issues; journal is its KSeF journal,
// nil before a send
func SaleStatus(r SaleRecord, journal *ksef.Submission, b Books, today books.Date) Status {
	st := saleStatus(r, journal, b, today)
	if r.IsCorrection() {
		st.Corrects = r.Draft.Correction.Corrects.Number
	}
	return st
}

func saleStatus(r SaleRecord, journal *ksef.Submission, b Books, today books.Date) Status {
	ksefNumber := ""
	if journal != nil {
		ksefNumber = journal.KSeFNumber
	}
	if r.Draft.IsCorrection() {
		if b.Correction(r.Number(), ksefNumber) {
			return Status{State: StateBooked}
		}
	} else if sale, ok := b.Sale(r.Number(), ksefNumber); ok {
		return BookedStatus(sale, today)
	}
	if journal == nil {
		return Status{State: StateDraft}
	}
	switch journal.Status {
	case ksef.StatusSending:
		return Status{State: StateSending}
	case ksef.StatusPending:
		return Status{State: StatePending}
	case ksef.StatusUnresolved:
		return Status{State: StateUnresolved}
	case ksef.StatusRejected:
		return Status{State: StateRejected, Detail: journal.StatusDescription}
	}
	return Status{State: StateAccepted}
}

// KSeFSaleStatus is the state of a sale issued elsewhere; cannotBook is why
// the books cannot take it from its XML, empty when they can or when fetch
// has not stored its XML yet
func KSeFSaleStatus(r KSeFSaleRecord, cannotBook string, b Books, today books.Date) Status {
	if sale, ok := b.Sale(r.Number, r.KSeFNumber); ok {
		return BookedStatus(sale, today)
	}
	if r.Skip != nil {
		return Status{State: StateSkipped, Detail: r.Skip.Reason}
	}
	if cannotBook != "" {
		return Status{State: StateCannotBook, Detail: cannotBook}
	}
	return Status{State: StateInKSeF}
}

// PurchaseStatus is the state of a fetched purchase; cannotBook is why the
// purchase reader refuses its XML, empty when it reads it
func PurchaseStatus(r PurchaseRecord, cannotBook string, b Books) Status {
	switch {
	case b.Purchase(r.ID(), r.KSeFNumber):
		return Status{State: StateBooked}
	case r.Skip != nil:
		return Status{State: StateSkipped, Detail: r.Skip.Reason}
	case cannotBook != "":
		return Status{State: StateCannotBook, Detail: cannotBook}
	}
	return Status{State: StateFetched}
}

// BookedStatus is the state of a sale in the books: paid, or what it is still
// owed and whether its due date has passed
func BookedStatus(sale BookedSale, today books.Date) Status {
	owed := sale.Total.Sub(sale.Paid.Decimal)
	if owed.IsNegative() || sale.Overpaid {
		return Status{State: StateOverpaid, Outstanding: books.NewMoney(decimal.Max(owed.Neg(), decimal.Zero))}
	}
	if !owed.IsPositive() && !sale.OwedVATPLN.IsPositive() {
		return Status{State: StatePaid}
	}
	st := Status{State: StateOutstanding, Outstanding: books.NewMoney(decimal.Max(owed, decimal.Zero)), OutstandingVATPLN: sale.OwedVATPLN}
	if !sale.Due.IsZero() && sale.Due.Before(today) {
		st.State = StateOverdue
	}
	return st
}

// NextStep is the command that takes an invoice in state further, empty when
// there is nothing to do; id is the number of a sale or the id of a purchase
func NextStep(st Status, id string) string {
	switch st.State {
	case StateDraft, StateSending, StatePending, StateUnresolved:
		return "aga invoice issue " + id
	case StateRejected:
		if st.Corrects != "" {
			return "aga invoice correct " + st.Corrects + " --replace " + id
		}
		return "aga invoice new --replace " + id
	case StateAccepted, StateFetched:
		return "aga invoice book " + id
	case StateCannotBook:
		return `aga invoice skip ` + id + ` --reason "…"`
	case StateInKSeF:
		return "aga invoice book " + id
	case StateOutstanding, StateOverdue:
		if !st.Outstanding.IsPositive() && st.OutstandingVATPLN.IsPositive() {
			return "aga books pay " + id + " --date YYYY-MM-DD --vat-pln " + st.OutstandingVATPLN.StringFixed(2)
		}
		return "aga books pay " + id + " --date YYYY-MM-DD --amount " + st.Outstanding.StringFixed(2)
	}
	return ""
}

// Todo reports whether an invoice in state waits for you
func (st Status) Todo() bool {
	switch st.State {
	case StatePaid, StateBooked, StateSkipped, StateOverpaid:
		return false
	}
	return true
}

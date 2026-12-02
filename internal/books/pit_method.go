package books

import (
	"fmt"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// SchemaPITMethod is the schema of a year's PIT method record
const SchemaPITMethod = "pit-method/v1"

// PIT methods: accrual (the revenue date of art. 14, the default) and cash
// (kasowy PIT, art. 14c ustawy o PIT, applied to ryczałt by art. 6 ust. 1g
// ustawy o zryczałtowanym podatku)
const (
	PITAccrual = "accrual"
	PITCash    = "cash"
)

// treatments, on a cash record, of an invoice issued in that year whose
// service ended in an earlier accrual year
const (
	BoundaryKeepAccrual = "keep_accrual"
	BoundaryIssueYear   = "issue_year"
)

// firstCashYear is the first year of kasowy PIT; art. 5 of the act that
// introduced it keeps revenue recognised before 2025 where it is
const firstCashYear = 2025

// PITMethod is pit-method/v1: the PIT method from a year on, until the
// next record. Without any record the books use accrual
type PITMethod struct {
	Schema string `json:"schema"`
	Year   int    `json:"year"`
	Method string `json:"method"`
	// Boundary is how a cash year treats its invoices whose service ended in
	// an earlier accrual year; keep_accrual when empty
	Boundary   string `json:"boundary,omitempty"`
	RecordedOn Date   `json:"recorded_on"`
	Reason     string `json:"reason,omitempty"`
}

func (PITMethod) schemaName() string { return SchemaPITMethod }

// PITMethodPath returns the path of year's PIT method record
func PITMethodPath(year int) string { return fmt.Sprintf("inputs/pit-method/%d.json", year) }

// Validate checks the record on its own
func (m PITMethod) Validate() []Problem {
	p := problems{subject: i18n.M("PIT method %d", m.Year)}
	if m.Year < firstCashYear || m.RecordedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("year from %d and recorded_on are required", firstCashYear))
	}
	switch m.Method {
	case PITAccrual:
		if m.Boundary != "" {
			p.add(KindInvalidInput, i18n.M("boundary is only for method cash"))
		}
	case PITCash:
		if m.Boundary != "" && m.Boundary != BoundaryKeepAccrual && m.Boundary != BoundaryIssueYear {
			p.add(KindInvalidInput, i18n.M("boundary %q is not keep_accrual or issue_year", m.Boundary))
		}
	default:
		p.add(KindInvalidInput, i18n.M("method %q is not accrual or cash", m.Method))
	}
	return p.list
}

// boundary is the record's boundary treatment, keep_accrual by default
func (m PITMethod) boundary() string {
	if m.Boundary == "" {
		return BoundaryKeepAccrual
	}
	return m.Boundary
}

// pitMethodIn is the method in force in year: the latest record from that
// year or before, accrual without one
func (l *Ledger) pitMethodIn(year int) PITMethod {
	best := PITMethod{Year: 0, Method: PITAccrual}
	for y, m := range l.PITMethods {
		if y <= year && y > best.Year {
			best = m
		}
	}
	return best
}

// pitOverride is the per-invoice method in the sale's rate record, if any
func pitOverride(s Sale) string {
	if s.Rates == nil {
		return ""
	}
	return s.Rates.PITMethod
}

// pitMethodOf is the PIT method of sale s. An invoice follows the rules of
// its issue year (art. 14c ust. 8–9); revenue recognised before 2025 stays
// there (art. 5 of the act of 27 September 2024); a per-invoice override
// marks an invoice kasowy PIT excludes, or settles one boundary invoice; a
// cash year treats an invoice whose service ended in an earlier accrual year
// as its record says
func (l *Ledger) pitMethodOf(s Sale) string {
	issued, ended := s.Invoice.IssueDate.Time().Year(), s.RevenueDate().Time().Year()
	if issued < firstCashYear || ended < firstCashYear {
		return PITAccrual
	}
	year := l.pitMethodIn(issued)
	if o := pitOverride(s); o != "" {
		if o == PITCash && year.Method != PITCash {
			return PITAccrual
		}
		return o
	}
	if year.Method == PITCash && ended < issued && l.pitMethodIn(ended).Method == PITAccrual && year.boundary() == BoundaryKeepAccrual {
		return PITAccrual
	}
	return year.Method
}

// PITMethodIn is the method in force in year: accrual or cash
func (l *Ledger) PITMethodIn(year int) string { return l.pitMethodIn(year).Method }

// pitOverrideProblem is why the year does not allow method for inv, if it
// does not
func (l *Ledger) pitOverrideProblem(inv SaleInvoice, method string) (i18n.Msg, bool) {
	switch {
	case method != PITAccrual && method != PITCash:
		return i18n.M("pit_method %q is not accrual or cash", method), true
	case method == PITAccrual:
		return i18n.Msg{}, false
	}
	issued := inv.IssueDate.Time().Year()
	switch {
	case issued < firstCashYear || inv.ServicePeriod.To.Time().Year() < firstCashYear:
		return i18n.M("pit_method cash: kasowy PIT applies to invoices issued from 2025 whose revenue did not arise before 2025"), true
	case l.pitMethodIn(issued).Method != PITCash:
		return i18n.M("pit_method cash: %d is not a kasowy PIT year (aga books pit-method %d --method cash)", issued, issued), true
	}
	return i18n.Msg{}, false
}

// CheckPITOverride refuses a per-invoice method the invoice's year does not
// allow
func (l *Ledger) CheckPITOverride(inv SaleInvoice, method string) error {
	if msg, bad := l.pitOverrideProblem(inv, method); bad {
		return i18n.ErrorOf(msg)
	}
	return nil
}

// checkPITOverrides reports per-invoice methods the year does not allow
func (l *Ledger) checkPITOverrides() {
	for _, s := range l.Sales {
		if o := pitOverride(s); o == PITCash {
			if msg, bad := l.pitOverrideProblem(s.Invoice, o); bad {
				l.problem(KindInvalidInput, i18n.M("invoice %s", s.Invoice.Number), s.RevenueDate().Month().String(), msg)
			}
		}
	}
}

package books

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaVATStatus is the VAT status record: exempt under art. 113 or active
// (czynny) from a day on
const SchemaVATStatus = "vat-status/v1"

// the VAT statuses of vat-status/v1
const (
	VATStatusExempt = "exempt"
	VATStatusActive = "active"
)

// the causes of a change of VAT status: three end the exemption, one returns
// to it
const (
	// VATCauseLimit is the limit passed: the exemption ends with the sale
	// that passed it (art. 113 ust. 5 and 10)
	VATCauseLimit = "limit"
	// VATCauseResigned is the exemption given up from a month (ust. 4)
	VATCauseResigned = "resigned"
	// VATCauseExcluded is a service art. 113 ust. 13 excludes, from the day
	// its performance starts
	VATCauseExcluded = "excluded"
	// VATCauseReturn is the exemption taken up again (ust. 11)
	VATCauseReturn = "return"
)

// VATStatus is vat-status/v1: the VAT status from From on, until the next
// record. No record means active from the books' start.
type VATStatus struct {
	Schema string `json:"schema"`
	From   Date   `json:"from"`
	Status string `json:"status"`
	// Cause is why the status changes on From; absent on a record that only
	// states the status on the books' first day
	Cause string `json:"cause,omitempty"`
	// NoExcludedServices is the user's statement, required on an exempt
	// record, that they provide none of the services art. 113 ust. 13 pkt 2
	// excludes; kept in the books as jpk_gtu is, never assumed
	NoExcludedServices *bool `json:"no_excluded_services,omitempty"`
	// BusinessStart is the first day of a business started in From's year,
	// whose limit is prorated that year (ust. 9)
	BusinessStart *Date  `json:"business_start,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

func (VATStatus) schemaName() string { return SchemaVATStatus }

// Exempt reports an exempt record
func (s VATStatus) Exempt() bool { return s.Status == VATStatusExempt }

// VATStatusPath returns the path of the VAT status record starting on from
func VATStatusPath(from Date) string { return fmt.Sprintf("inputs/vat-status/%s.json", from) }

// Validate checks the record on its own; its order among the others and its
// days against the books are checked in replay
func (s VATStatus) Validate() []Problem {
	p := problems{subject: i18n.M("VAT status %s", s.From)}
	if s.From.IsZero() {
		p.add(KindInvalidInput, i18n.M("from is required"))
		return p.list
	}
	switch s.Status {
	case VATStatusExempt, VATStatusActive:
	default:
		p.add(KindInvalidInput, i18n.M("status %q is not supported, expected %q or %q", s.Status, VATStatusExempt, VATStatusActive))
		return p.list
	}
	switch s.Cause {
	case "":
	case VATCauseLimit, VATCauseResigned, VATCauseExcluded:
		if s.Exempt() {
			p.add(KindInvalidInput, i18n.M("cause %s ends the exemption, so the status is %s", s.Cause, VATStatusActive))
		}
	case VATCauseReturn:
		if !s.Exempt() {
			p.add(KindInvalidInput, i18n.M("cause %s is a return to the exemption, so the status is %s", s.Cause, VATStatusExempt))
		}
	default:
		p.add(KindInvalidInput, i18n.M("cause %q is not supported, expected %s, %s, %s or %s", s.Cause, VATCauseLimit, VATCauseResigned, VATCauseExcluded, VATCauseReturn))
	}
	if s.Cause == VATCauseResigned && s.From.Time().Day() != 1 {
		p.add(KindInvalidInput, i18n.M("the exemption is given up from the start of a month (art. 113 ust. 4): from is a 1st, not %s", s.From))
	}
	if s.Exempt() {
		switch {
		case s.NoExcludedServices == nil:
			p.add(KindInvalidInput, i18n.M("no_excluded_services is required on an exempt record: your statement that you provide none of the services art. 113 ust. 13 excludes (legal, advisory, jewellery, debt collection)"))
		case !*s.NoExcludedServices:
			p.add(KindInvalidInput, i18n.M("no_excluded_services is false: art. 113 ust. 13 excludes the exemption for those services, so the status is %s", VATStatusActive))
		}
		// the books may start on the 1st of the month a business starts in
		// later, so the start may follow from; it is in its year
		if b := s.BusinessStart; b != nil && b.Time().Year() != s.From.Time().Year() {
			p.add(KindInvalidInput, i18n.M("business_start %s is the start of a business in the year of from, %s", b, s.From))
		}
	} else {
		if s.NoExcludedServices != nil {
			p.add(KindInvalidInput, i18n.M("no_excluded_services is for an exempt record"))
		}
		if s.BusinessStart != nil {
			p.add(KindInvalidInput, i18n.M("business_start is for an exempt record"))
		}
	}
	return p.list
}

func sortedVATStatuses(list []VATStatus) []VATStatus {
	out := append([]VATStatus(nil), list...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].From.Before(out[j].From) })
	return out
}

// sameDay reports whether a and b are one day
func sameDay(a, b Date) bool { return !a.Before(b) && !a.After(b) }

// VATDay is the VAT status of one day
type VATDay struct {
	// Exempt is a day of the exemption
	Exempt bool
	// Record is the record in force; nil before the first, an active day
	Record *VATStatus
	// Mixed is the first day of a loss by the limit: active, yet a sale of
	// that day that still fits the limit is exempt (art. 113 ust. 5)
	Mixed bool
}

// ExemptAllowed reports whether an exempt sale may complete on the day
func (d VATDay) ExemptAllowed() bool { return d.Exempt || d.Mixed }

// TaxedAllowed reports whether a sale with Polish VAT may complete on the day
func (d VATDay) TaxedAllowed() bool { return !d.Exempt }

// StatusOn returns the VAT status of day
func (l *Ledger) StatusOn(day Date) VATDay {
	var in *VATStatus
	for i := range l.VATStatuses {
		if l.VATStatuses[i].From.After(day) {
			break
		}
		in = &l.VATStatuses[i]
	}
	if in == nil {
		return VATDay{}
	}
	return VATDay{Exempt: in.Exempt(), Record: in, Mixed: in.Cause == VATCauseLimit && sameDay(in.From, day)}
}

// HasActiveDay reports whether month m has a day with Polish VAT: one that
// is not exempt, the first day of a loss included
func (l *Ledger) HasActiveDay(m Month) bool {
	if !l.StatusOn(m.FirstDay()).Exempt {
		return true
	}
	for _, s := range l.VATStatuses {
		if s.From.Month() == m && !s.Exempt() {
			return true
		}
	}
	return false
}

// statusesIn are the records in force in month m: the one of its first day
// and those starting in it
func (l *Ledger) statusesIn(m Month) []VATStatus {
	var out []VATStatus
	if d := l.StatusOn(m.FirstDay()); d.Record != nil {
		out = append(out, *d.Record)
	}
	for _, s := range l.VATStatuses {
		if s.From.Month() == m && s.From.After(m.FirstDay()) {
			out = append(out, s)
		}
	}
	return out
}

// AllExempt reports a month with no active day: no JPK, no VAT chain link
func (l *Ledger) AllExempt(m Month) bool { return !l.HasActiveDay(m) }

// BooksFirstDay is the first day the books cover: a VAT status record
// without a cause states the status on it
func (l *Ledger) BooksFirstDay() Date { return l.booksFirstDay() }

// HasVATLoss reports whether the books record a loss or a giving up of the
// exemption before day, which ust. 11's year counts from
func (l *Ledger) HasVATLoss(day Date) bool {
	for _, s := range l.VATStatuses {
		if !s.Exempt() && s.Cause != "" && s.From.Before(day) {
			return true
		}
	}
	return false
}

// booksFirstDay is the first day the books cover: the opening's start, else
// the first settings period; zero without settings
func (l *Ledger) booksFirstDay() Date {
	if l.Opening != nil && !l.Opening.Start.IsZero() {
		return l.Opening.Start.FirstDay()
	}
	if l.Settings == nil || len(l.Settings.Periods) == 0 {
		return Date{}
	}
	first := l.Settings.Periods[0].From
	for _, sp := range l.Settings.Periods {
		if sp.From.Before(first) {
			first = sp.From
		}
	}
	return first.FirstDay()
}

// ExemptionLimit is the art. 113 ust. 1 amount of year: 200 000 zł until
// 2025, 240 000 zł from 2026 (the act of 24 June 2025); a later year keeps
// the last known amount, the act having no indexation
func ExemptionLimit(year int) decimal.Decimal {
	if year <= 2025 {
		return decimal.NewFromInt(200000)
	}
	return decimal.NewFromInt(240000)
}

// ProratedLimit is the limit of a business started on start, for start's
// year: the amount in proportion to the days of the year it runs, start and
// 31 December included (art. 113 ust. 9), rounded to grosze
func ProratedLimit(start Date) decimal.Decimal {
	y := start.Time().Year()
	end := NewDate(y, time.December, 31)
	days := int(end.Time().Sub(start.Time()).Hours()/24) + 1
	inYear := int(end.Time().Sub(NewDate(y, time.January, 1).Time()).Hours()/24) + 1
	return ExemptionLimit(y).Mul(decimal.NewFromInt(int64(days))).Div(decimal.NewFromInt(int64(inYear))).Round(2)
}

// BusinessStartIn is the business start an exempt record of year gives,
// when the business started that year
func (l *Ledger) BusinessStartIn(year int) *Date {
	for _, s := range l.VATStatuses {
		if s.Exempt() && s.BusinessStart != nil && s.BusinessStart.Time().Year() == year {
			b := *s.BusinessStart
			return &b
		}
	}
	return nil
}

// YearLimit is the limit of year: prorated in the year the business
// started, else ExemptionLimit
func (l *Ledger) YearLimit(year int) decimal.Decimal {
	if b := l.BusinessStartIn(year); b != nil {
		return ProratedLimit(*b)
	}
	return ExemptionLimit(year)
}

// ExemptionProvision is the provision an exempt sale completed on day cites
// (FA(3) P_19A): ust. 9 in the year the business started, ust. 1 after
func (l *Ledger) ExemptionProvision(day Date) string {
	if l.BusinessStartIn(day.Time().Year()) != nil {
		return "art. 113 ust. 9 ustawy o VAT"
	}
	return "art. 113 ust. 1 ustawy o VAT"
}

// ReturnFrom is the earliest return to the exemption after loss, a record
// that ended it or gave it up: 1 January of the second year after (art. 113
// ust. 11, "nie wcześniej niż po upływie roku, licząc od końca roku")
func ReturnFrom(loss VATStatus) Date {
	return NewDate(loss.From.Time().Year()+2, time.January, 1)
}

// return2026 reports the transitional rule of the act of 24 June 2025: a
// taxpayer who lost the exemption by the limit in 2025 may take it up again
// in any month of 2026, without ust. 11's wait. The 2025 count is checked
// with the limit (checkVATLimitRecords).
func return2026(loss, ret VATStatus) bool {
	return ret.From.Time().Year() == 2026 && loss.Cause == VATCauseLimit && loss.From.Time().Year() == 2025
}

// quarterStart reports a day that starts a quarter
func quarterStart(d Date) bool { return d.Time().Day() == 1 && d.Month().IsQuarterStart() }

// checkVATStatuses checks the records against each other and the books:
// each change has a cause and flips the status, the state before the first
// record being active; a record without a cause only on the books' first
// day; a return after ust. 11's year; a quarter filed quarterly all exempt
// or all active
func (l *Ledger) checkVATStatuses() {
	first := l.booksFirstDay()
	prev := VATStatusActive
	var lastLoss *VATStatus
	for i := range l.VATStatuses {
		s := l.VATStatuses[i]
		subject := i18n.M("VAT status %s", s.From)
		period := s.From.Month().String()
		bad := func(msg i18n.Msg) { l.problem(KindVATStatusInvalid, subject, period, msg) }
		if !first.IsZero() && s.From.Before(first) {
			bad(i18n.M("from %s is before the books' first day, %s", s.From, first))
		}
		switch {
		case s.Cause == "":
			if i > 0 || (!first.IsZero() && !sameDay(s.From, first)) {
				bad(i18n.M("a record without a cause states the status on the books' first day, %s; a change of status needs a cause: %s, %s or %s to end the exemption, %s to return to it",
					first, VATCauseLimit, VATCauseResigned, VATCauseExcluded, VATCauseReturn))
			}
		case s.Status == prev:
			bad(i18n.M("cause %s changes the status to %s, which it already is before %s", s.Cause, s.Status, s.From))
		}
		if !s.Exempt() && s.Cause != "" {
			loss := s
			lastLoss = &loss
		}
		if s.Cause == VATCauseReturn && lastLoss != nil && s.From.Before(ReturnFrom(*lastLoss)) && !return2026(*lastLoss, s) {
			bad(i18n.M("the exemption ended on %s (%s), so it can be taken up again from %s, after a year counted from the end of %d (art. 113 ust. 11)",
				lastLoss.From, lastLoss.Cause, ReturnFrom(*lastLoss), lastLoss.From.Time().Year()))
		}
		if s.Cause != "" && !quarterStart(s.From) && l.Settings != nil && l.Settings.Quarterly(s.From.Month()) {
			q := s.From.Month().QuarterLabel()
			if s.Cause == VATCauseReturn {
				bad(i18n.M("%s is filed quarterly, and aga keeps a quarter filed quarterly all exempt or all active: return on the first day of a quarter, %s (Not in phase 1)",
					q, s.From.Month().QuarterEnd().Next().FirstDay()))
			} else {
				l.problem(KindVATStatusQuarter, subject, period,
					i18n.M("the exemption ends on %s, inside %s, which settings.json files quarterly; aga keeps a quarter filed quarterly all exempt or all active, and after the change monthly filing is likely due anyway (art. 99 ust. 3a pkt 1): add a settings period from %s with \"vat_filing\": \"monthly\"",
						s.From, q, s.From.Month()))
			}
		}
		prev = s.Status
	}
}

// RegistrationFromStatus is the month the books' VAT status records a
// registration as czynny in, by month m: the month of the last record that
// ends the exemption, on or before m; false without one
func (l *Ledger) RegistrationFromStatus(m Month) (Month, bool) {
	var found Month
	ok := false
	for _, s := range l.VATStatuses {
		if !s.Exempt() && s.Cause != "" && !m.Before(s.From.Month()) {
			found, ok = s.From.Month(), true
		}
	}
	return found, ok
}

// filingSettings are the settings as month m's filing warnings read them:
// the registration month the VAT status gives, when it gives one, over the
// settings' vat_registration
func (l *Ledger) filingSettings(m Month) Settings {
	s := *l.Settings
	if reg, ok := l.RegistrationFromStatus(m); ok {
		s.VATRegistration = reg
	}
	return s
}

// FilingWarnings are month m's VAT filing warnings (Settings.VATFilingWarnings)
// with the registration the VAT status gives; none in a month exempt all
// month, which files nothing
func (l *Ledger) FilingWarnings(m Month) []string {
	if l.Settings == nil || l.AllExempt(m) {
		return nil
	}
	return l.filingSettings(m).VATFilingWarnings(m)
}

// filingReminder is month m's art. 99 ust. 3a reminder with the
// registration the VAT status gives
func (l *Ledger) filingReminder(m Month) []string {
	if l.Settings == nil || l.AllExempt(m) {
		return nil
	}
	return l.filingSettings(m).ust3aReminder(m)
}

// checkVATStatusNotes notes what the books cannot check about the VAT
// status: a vat_registration in the settings the records contradict, GTU_12
// in the settings beside an exempt record, and at a return the correction of
// VAT deducted on assets (art. 91 ust. 7)
func (l *Ledger) checkVATStatusNotes() {
	if l.Settings == nil || len(l.VATStatuses) == 0 {
		return
	}
	last := l.lastOpen()
	latest := l.VATStatuses[len(l.VATStatuses)-1].From.Month()
	if reg, ok := l.RegistrationFromStatus(latest); ok && !l.Settings.VATRegistration.IsZero() && l.Settings.VATRegistration != reg {
		l.problem(KindVATRegistrationDiffers, i18n.M("vat_registration"), "",
			i18n.M("settings.json gives the VAT registration as %s, the VAT status records the exemption ending in %s: aga counts the 12 months of art. 99 ust. 3a pkt 1 from %s; update or remove vat_registration", l.Settings.VATRegistration, reg, reg))
	}
	for i, r := range l.VATStatuses {
		subject, period := i18n.M("VAT status %s", r.From), r.From.Month().String()
		if r.Cause == VATCauseReturn {
			l.problem(KindVATReturnArt91, subject, period,
				i18n.M("back to the exemption from %s: VAT deducted on equipment and other assets you still use may have to be corrected (art. 91 ust. 7); aga keeps no list of assets, so ask your accountant", r.From))
		}
		if !r.Exempt() || last.IsZero() {
			continue
		}
		end := last
		if i+1 < len(l.VATStatuses) {
			end = l.VATStatuses[i+1].From.Month()
		}
		for m := r.From.Month(); !end.Before(m); m = m.Next() {
			sp, ok := l.Settings.For(m)
			if !ok || sp.JPKGTU == nil || !slices.Contains(*sp.JPKGTU, "GTU_12") {
				continue
			}
			l.problem(KindVATStatusGTU12, subject, period,
				i18n.M("settings.json marks your sales of %s GTU_12 (advisory and other intangible services) while the books are exempt from VAT: art. 113 ust. 13 excludes the exemption for services \"w zakresie doradztwa\"; your statement no_excluded_services says you provide none, so check that GTU_12 is still right", m))
			break
		}
	}
}

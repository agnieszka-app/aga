package books

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaRegister is the schema name of the ewidencja przychodów export. It is
// the ryczałt register only; the KPiR of other tax forms gets its own schema.
const SchemaRegister = "register/v1"

// RegisterExport is register/v1: the ewidencja przychodów of a year, or
// of one month of it, with the totals a printed register shows
type RegisterExport struct {
	Schema string `json:"schema"`
	Year   int    `json:"year"`
	// Period is set when the export holds one month
	Period          *Month `json:"period,omitempty"`
	InputsHash      string `json:"inputs_hash"`
	TaxpayerNIP     string `json:"taxpayer_nip"`
	TaxpayerName    string `json:"taxpayer_name,omitempty"`
	TaxpayerAddress string `json:"taxpayer_address,omitempty"`
	// EntryDates says where entry_date comes from: EntryDateImport or
	// EntryDateRevenue
	EntryDates string `json:"entry_dates"`
	// Opening is set in the year the books start: the lp and revenue of the
	// year kept by the earlier bookkeeping
	Opening *RegisterOpening `json:"opening,omitempty"`
	Months  []RegisterMonth  `json:"months"`
	// Totals are the sums of the exported months
	Totals RegisterTotals `json:"totals"`
}

// RegisterOpening is the part of the year before the books start
type RegisterOpening struct {
	Start      Month `json:"start"`
	LastLP     int   `json:"last_lp"`
	YTDRevenue Money `json:"ytd_revenue"`
}

// RegisterMonth is one month of the register with its sums
type RegisterMonth struct {
	Period  Month          `json:"period"`
	Status  string         `json:"status"`
	Version int            `json:"version,omitempty"`
	Entries []RegisterLine `json:"entries"`
	Totals  RegisterTotals `json:"totals"`
	// YTDTotal is the revenue of the year up to the end of the month,
	// including the opening revenue
	YTDTotal Money `json:"ytd_total"`
	// PIT is the month's PPE as the register prints it under its lines
	PIT *RegisterPIT `json:"pit,omitempty"`
}

// PPE statuses in the register export
const (
	PITFiled    = "filed"
	PITComputed = "computed"
)

// RegisterPIT is a month's ryczałt advance (PPE): the filed one of a closed
// month, the computed one of an open month; an unavailable one has no base
// or tax
type RegisterPIT struct {
	Status     string `json:"status"`
	Revenue    Money  `json:"revenue"`
	SocialPaid Money  `json:"social_paid"`
	// HealthPaid is absent for months closed before aga recorded it
	HealthPaid     *Money    `json:"health_paid,omitempty"`
	HealthDeducted Money     `json:"health_deducted"`
	CarryIn        Money     `json:"carry_in"`
	CarryOut       Money     `json:"carry_out"`
	Base           *WholePLN `json:"base,omitempty"`
	ByRate         []PITRate `json:"by_rate"`
	TaxDue         *WholePLN `json:"tax_due,omitempty"`
	Due            Date      `json:"due"`
}

// registerPIT renders a month's PPE for the register; a snapshot closed
// before the PPE was recorded per rate shows its one rate
func registerPIT(p PITMonth, status string) *RegisterPIT {
	out := &RegisterPIT{
		Status:         status,
		Revenue:        p.Revenue,
		SocialPaid:     p.SocialPaid,
		HealthPaid:     p.HealthPaid,
		HealthDeducted: p.HealthPaidHalf,
		CarryIn:        p.CarryIn,
		CarryOut:       p.CarryOut,
		ByRate:         p.ByRate,
		Due:            p.Due,
	}
	if len(out.ByRate) == 0 {
		out.ByRate = []PITRate{{Rate: p.Rate, Revenue: p.Revenue, CarryIn: p.CarryIn, Social: p.SocialPaid,
			Health: p.HealthPaidHalf, Base: p.Base, Tax: ExactPLN{p.Base.Mul(p.Rate.Decimal)}}}
	}
	if p.Status == PITUnavailable {
		out.Status = PITUnavailable
		return out
	}
	base, tax := p.Base, p.Tax
	out.Base, out.TaxDue = &base, &tax
	return out
}

// register line kinds
const (
	LineInvoice      = "invoice"
	LineFXDifference = "fx_difference"
	LineAdjustment   = "adjustment"
	LineCorrection   = "correction"
)

// where the entry date of an export comes from
const (
	// EntryDateImport is the date aga booked the line: the import date of
	// an invoice, the payment date of an exchange difference
	EntryDateImport = "import"
	// EntryDateRevenue prints the revenue date as the entry date
	EntryDateRevenue = "revenue"
)

// RegisterLine is a register entry as the export prints it: what kind of
// line it is, and for an invoice its KSeF number and the buyer's tax ID:
// its Identifier, a NIP, an EU VAT ID with its country code, or the tax ID
// of a buyer outside the EU, absent for a buyer without one
type RegisterLine struct {
	RegisterEntry
	// Rates is the line's amount per ryczałt rate, filled on every line
	Rates      []RateAmount `json:"by_rate"`
	Kind       string       `json:"kind"`
	KSeFNumber string       `json:"ksef_number,omitempty"`
	BuyerTaxID string       `json:"buyer_tax_id,omitempty"`
}

// RegisterTotals are the amounts per ryczałt rate and their sum
type RegisterTotals struct {
	ByRate []RateAmount `json:"by_rate"`
	Total  Money        `json:"total"`
}

// RateAmount is the revenue at one ryczałt rate
type RateAmount struct {
	Rate   Fraction `json:"rate"`
	Amount Money    `json:"amount"`
}

// RegisterYear exports the register of a year: every month of the books in
// that year, from the first one to the latest, empty months included.
// entryDates is EntryDateImport or EntryDateRevenue.
func (l *Ledger) RegisterYear(year int, entryDates string) RegisterExport {
	e := l.registerExport(year, entryDates)
	for _, m := range l.registerMonths(year) {
		e.Months = append(e.Months, l.registerMonth(m, entryDates))
	}
	l.finishRegister(&e)
	return e
}

// RegisterMonthExport exports one month of the register; its year-to-date
// total still counts the months before it
func (l *Ledger) RegisterMonthExport(m Month, entryDates string) (RegisterExport, error) {
	if err := l.CheckInBooks(m); err != nil {
		return RegisterExport{}, err
	}
	e := l.registerExport(m.Year(), entryDates)
	e.Period = &m
	ytd := e.openingRevenue()
	for _, prev := range l.registerMonths(m.Year()) {
		if prev.Before(m) {
			ytd = ytd.Add(l.registerMonth(prev, entryDates).Totals.Total.Decimal)
		}
	}
	rm := l.registerMonth(m, entryDates)
	rm.YTDTotal = NewMoney(ytd.Add(rm.Totals.Total.Decimal))
	e.Months = []RegisterMonth{rm}
	e.Totals = rm.Totals
	return e, nil
}

func (l *Ledger) registerExport(year int, entryDates string) RegisterExport {
	e := RegisterExport{
		Schema:     SchemaRegister,
		Year:       year,
		InputsHash: l.InputsHash,
		EntryDates: entryDates,
		Months:     []RegisterMonth{},
	}
	if l.Settings != nil {
		e.TaxpayerNIP = l.Settings.TaxpayerNIP
		e.TaxpayerName = l.Settings.TaxpayerName
		e.TaxpayerAddress = l.Settings.TaxpayerAddress
	}
	if op := l.Opening; op != nil && op.Start.Year() == year {
		e.Opening = &RegisterOpening{Start: op.Start, LastLP: op.RegisterLastLP, YTDRevenue: op.YTDRevenue}
	}
	return e
}

func (e RegisterExport) openingRevenue() decimal.Decimal {
	if e.Opening == nil {
		return decimal.Zero
	}
	return e.Opening.YTDRevenue.Decimal
}

// finishRegister fills the year-to-date totals and the export totals
func (l *Ledger) finishRegister(e *RegisterExport) {
	ytd := e.openingRevenue()
	var entries []RegisterEntry
	for i := range e.Months {
		ytd = ytd.Add(e.Months[i].Totals.Total.Decimal)
		e.Months[i].YTDTotal = NewMoney(ytd)
		for _, line := range e.Months[i].Entries {
			entries = append(entries, line.RegisterEntry)
		}
	}
	e.Totals = registerTotals(entries)
}

// registerMonths lists the months of the books in year: from January or the
// books' beginning to the latest closed or open month, or December when the
// books go on into a later year
func (l *Ledger) registerMonths(year int) []Month {
	var known []Month
	for _, c := range l.Closed {
		known = append(known, c.Month)
	}
	known = append(known, l.Open...)
	if len(known) == 0 {
		return nil
	}
	sort.Slice(known, func(i, j int) bool { return known[i].Before(known[j]) })
	first, last := known[0], known[len(known)-1]
	if first.Year() > year || last.Year() < year {
		return nil
	}

	// the books begin at their start, or without one at the first month
	// any input refers to
	begin := first
	if l.Opening != nil {
		begin = l.Opening.Start
	}
	from, to := NewMonth(year, time.January), NewMonth(year, time.December)
	if from.Before(begin) {
		from = begin
	}
	if last.Before(to) {
		to = last
	}
	var months []Month
	for m := from; !to.Before(m); m = m.Next() {
		months = append(months, m)
	}
	return months
}

func (l *Ledger) registerMonth(m Month, entryDates string) RegisterMonth {
	rm := RegisterMonth{Period: m, Status: StatusOpen, Entries: []RegisterLine{}}
	for _, c := range l.Closed {
		if c.Month == m {
			rm.Status = StatusClosed
			if c.Version > 1 {
				rm.Version = c.Version
			}
			if c.PIT != nil {
				rm.PIT = registerPIT(*c.PIT, PITFiled)
			}
		}
	}
	if rm.Status == StatusOpen {
		rm.PIT = registerPIT(l.PIT(m), PITComputed)
	}
	var entries []RegisterEntry
	for _, r := range l.Register[m.Year()] {
		if r.RevenueDate.Month() == m {
			entries = append(entries, r)
			rm.Entries = append(rm.Entries, l.registerLine(r, entryDates))
		}
	}
	rm.Totals = registerTotals(entries)
	return rm
}

// registerLine tells what kind of line e is and adds an invoice's KSeF
// number and buyer tax ID from the current sale; snapshot entries stay as
// they were filed
func (l *Ledger) registerLine(e RegisterEntry, entryDates string) RegisterLine {
	line := RegisterLine{RegisterEntry: e, Rates: e.Parts(), Kind: LineAdjustment}
	switch {
	case e.Corrects != "":
		// a correction invoice's line, in its month or by an amend
		line.Kind = LineCorrection
		if s, b, ok := l.correctionByNumber(e.Document); ok {
			line.KSeFNumber = b.Correction.KSeFNumber
			line.BuyerTaxID = s.Invoice.Buyer.Identifier()
		}
	case e.CorrectsPeriod != nil:
		line.Kind = LineCorrection
	// lines closed before Invoice existed are known by their notes
	case e.Invoice != "" || strings.HasPrefix(e.Notes, "różnice kursowe "):
		line.Kind = LineFXDifference
	case l.isAdjustment(e):
		// a books adjust line, even when it names an invoice
	default:
		for _, s := range l.Sales {
			if s.Invoice.Number == e.Document {
				line.Kind = LineInvoice
				line.KSeFNumber = s.KSeFNumber
				line.BuyerTaxID = s.Invoice.Buyer.Identifier()
				// a recorded entry date also reaches lines frozen in a
				// closed month: it is no filed figure; kasowy PIT lines are
				// entered on their own date
				if s.Meta.EnteredOn != nil && e.PITCause == "" {
					line.EntryDate = *s.Meta.EnteredOn
				}
				break
			}
		}
	}
	if entryDates == EntryDateRevenue {
		line.EntryDate = line.RevenueDate
	}
	return line
}

// isAdjustment reports whether e is the line of a books adjust record
func (l *Ledger) isAdjustment(e RegisterEntry) bool {
	for _, a := range l.Adjustments {
		if a.Document == e.Document && a.Date == e.RevenueDate && a.Amount.Equal(e.Amount.Decimal) {
			return true
		}
	}
	return false
}

// registerTotals sums entries per rate, highest rate first
func registerTotals(entries []RegisterEntry) RegisterTotals {
	byRate := map[string]*RateAmount{}
	total := decimal.Zero
	for _, e := range entries {
		for _, p := range e.Parts() {
			key := p.Rate.String()
			ra, ok := byRate[key]
			if !ok {
				ra = &RateAmount{Rate: p.Rate, Amount: NewMoney(decimal.Zero)}
				byRate[key] = ra
			}
			ra.Amount = NewMoney(ra.Amount.Add(p.Amount.Decimal))
		}
		total = total.Add(e.Amount.Decimal)
	}
	t := RegisterTotals{ByRate: []RateAmount{}, Total: NewMoney(total)}
	for _, ra := range byRate {
		t.ByRate = append(t.ByRate, *ra)
	}
	sort.Slice(t.ByRate, func(i, j int) bool { return t.ByRate[j].Rate.LessThan(t.ByRate[i].Rate.Decimal) })
	return t
}

// WriteRegister prints the register month by month with its totals
func WriteRegister(w io.Writer, e RegisterExport) {
	i18n.Fprintf(w, "EWIDENCJA PRZYCHODÓW %d (NIP %s)\n", e.Year, e.TaxpayerNIP)
	if op := e.Opening; op != nil && (op.LastLP > 0 || !op.YTDRevenue.IsZero()) {
		i18n.Fprintf(w, "before %s: last lp %d, revenue %s\n", op.Start, op.LastLP, op.YTDRevenue.StringFixed(2))
	}
	if len(e.Months) == 0 {
		i18n.Fprintf(w, "  no entries\n")
		return
	}
	for _, m := range e.Months {
		status := i18n.T(m.Status)
		if m.Version > 1 {
			status = i18n.Sprintf("%s, v%d", status, m.Version)
		}
		i18n.Fprintf(w, "\n%s (%s)\n", m.Period, status)
		if len(m.Entries) == 0 {
			i18n.Fprintf(w, "  no entries\n")
		} else {
			tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
			i18n.Fprintf(tw, "  LP\tENTRY DATE\tREVENUE DATE\tDOCUMENT\tRATE\tAMOUNT\tNOTES\n")
			for _, r := range m.Entries {
				fmt.Fprintf(tw, "  %d\t%s\t%s\t%s\t%s\t%12s\t%s\n", r.LP, r.EntryDate, r.RevenueDate, r.Document,
					r.ratesLabel(), r.Amount.StringFixed(2), r.Notes)
			}
			tw.Flush()
		}
		i18n.Fprintf(w, "  month total: %s%s\n", m.Totals.Total.StringFixed(2), rateBreakdown(m.Totals))
		i18n.Fprintf(w, "  year to date: %s\n", m.YTDTotal.StringFixed(2))
		switch p := m.PIT; {
		case p == nil:
		case p.Status == PITUnavailable:
			i18n.Fprintf(w, "  PPE: unavailable, a revenue at one rate is negative (see the problems)\n")
		default:
			status := i18n.T("computed")
			if p.Status == PITFiled {
				status = i18n.T("filed")
			}
			i18n.Fprintf(w, "  PPE (%s): base %s, tax %s, due %s\n", status, p.Base.StringFixed(0), p.TaxDue.StringFixed(0), p.Due)
		}
	}
	if e.Period == nil {
		i18n.Fprintf(w, "\ntotal: %s%s\n", e.Totals.Total.StringFixed(2), rateBreakdown(e.Totals))
	}
}

// rateBreakdown lists the amounts per rate when there is more than one rate
func rateBreakdown(t RegisterTotals) string {
	if len(t.ByRate) < 2 {
		return ""
	}
	parts := make([]string, len(t.ByRate))
	for i, ra := range t.ByRate {
		parts[i] = fmt.Sprintf("%s%%: %s", ra.Rate.Shift(2).String(), ra.Amount.StringFixed(2))
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

// MarshalRegister renders the export as indented JSON
func MarshalRegister(e RegisterExport) ([]byte, error) { return MarshalDocument(e) }

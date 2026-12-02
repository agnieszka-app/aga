package books

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// RegisterEntry is one line of the ewidencja przychodów
type RegisterEntry struct {
	LP          int    `json:"lp"`
	EntryDate   Date   `json:"entry_date"`
	RevenueDate Date   `json:"revenue_date"`
	Document    string `json:"document"`
	// Rate is the line's ryczałt rate; a line with several rates has none
	// and lists them in ByRate
	Rate   Fraction `json:"rate,omitzero"`
	Amount Money    `json:"amount"`
	// ByRate splits Amount by ryczałt rate, highest rate first, when the
	// line has more than one rate
	ByRate []RateAmount `json:"by_rate,omitempty"`
	Notes  string       `json:"notes,omitempty"`
	// Invoice is the sale invoice of a line whose Document is an internal
	// document (dowód wewnętrzny), such as an exchange difference
	Invoice string `json:"invoice,omitempty"`
	// Corrects is the sale invoice a correction invoice's line (Document)
	// corrects
	Corrects string `json:"corrects,omitempty"`
	// CorrectsPeriod is set on correction lines: the closed month whose
	// revenue for Document this line corrects
	CorrectsPeriod *Month `json:"corrects_period,omitempty"`
	// PITCause marks a kasowy PIT line: payment or deadline; an invoice line
	// at completion has none
	PITCause string `json:"pit_cause,omitempty"`
}

// Parts returns the line's amount per ryczałt rate: ByRate, or the one rate
// the line was booked with (never the current settings)
func (e RegisterEntry) Parts() []RateAmount {
	if len(e.ByRate) > 0 {
		return e.ByRate
	}
	return []RateAmount{{Rate: e.Rate, Amount: e.Amount}}
}

// withParts sets the line's amount from its parts: a single rate in Rate,
// several in ByRate
func (e RegisterEntry) withParts(parts []RateAmount) RegisterEntry {
	if len(parts) == 1 {
		e.Rate, e.Amount, e.ByRate = parts[0].Rate, parts[0].Amount, nil
		return e
	}
	total := decimal.Zero
	for _, p := range parts {
		total = total.Add(p.Amount.Decimal)
	}
	e.Rate, e.Amount, e.ByRate = Fraction{}, NewMoney(total), parts
	return e
}

// ratesLabel prints the line's rates in percent, "12%" or "12%+8.5%"
func (e RegisterEntry) ratesLabel() string {
	var out []string
	for _, p := range e.Parts() {
		out = append(out, p.Rate.Shift(2).String()+"%")
	}
	return strings.Join(out, "+")
}

// invoice is the sale invoice or adjustment document the line's amount
// belongs to; snapshots from before Invoice existed name it in Document
func (e RegisterEntry) invoice() string {
	if e.Corrects != "" {
		return e.Corrects
	}
	if e.Invoice != "" {
		return e.Invoice
	}
	return e.Document
}

// fxDocument numbers the internal document (dowód wewnętrzny) of the n-th
// exchange difference of an invoice: DW/RK/P/<invoice>, then /2, /3 for the
// later payments
func fxDocument(invoice string, n int) string {
	if n > 1 {
		return fmt.Sprintf("DW/RK/P/%s/%d", invoice, n)
	}
	return "DW/RK/P/" + invoice
}

// corrects reports which month an entry's amount counts towards for its
// document: the corrected month for correction lines, else its revenue month
func (e RegisterEntry) corrects() Month {
	if e.CorrectsPeriod != nil {
		return *e.CorrectsPeriod
	}
	return e.RevenueDate.Month()
}

// filedFXDocuments is how many internal documents of invoice's exchange
// differences closed months filed: their count, or the highest number used
// when that is more
func (l *Ledger) filedFXDocuments(invoice string) int {
	n, highest := 0, 0
	for _, c := range l.Closed {
		for _, e := range c.Register {
			// lines closed before Invoice existed are known by their notes
			legacy := e.Invoice == "" && strings.HasPrefix(e.Notes, "różnice kursowe "+invoice+" ")
			if (e.Invoice != invoice && !legacy) || e.CorrectsPeriod != nil {
				continue
			}
			n++
			if rest, ok := strings.CutPrefix(e.Document, "DW/RK/P/"+invoice+"/"); ok {
				if k, err := strconv.Atoi(rest); err == nil && k > highest {
					highest = k
				}
			}
		}
	}
	return max(n, highest)
}

// pitEntry is the register entry of a sale's PIT portion: the invoice line at
// completion, entered as its import metadata says; a payment or deadline
// line under kasowy PIT, entered on its own date
func pitEntry(s Sale, p PITPortion) RegisterEntry {
	e := RegisterEntry{EntryDate: s.Meta.EntryDate(), RevenueDate: p.Date, Document: s.Invoice.Number}
	switch p.Cause {
	case PITPayment:
		e.EntryDate, e.PITCause, e.Notes = p.Date, p.Cause, fmt.Sprintf("wpłata %s", p.Date)
	case PITDeadline:
		e.EntryDate, e.PITCause, e.Notes = p.Date, p.Cause, fmt.Sprintf("upływ 2 lat od wystawienia %s", s.Invoice.IssueDate)
	}
	return e.withParts(p.ByRate)
}

// buildRegister returns the register per year: entries of closed months as
// frozen in their snapshots, then entries for sales in open months numbered
// after the highest lp of the year
func buildRegister(l *Ledger) map[int][]RegisterEntry {
	byYear := map[int][]RegisterEntry{}
	for _, c := range l.Closed {
		for _, e := range c.Register {
			year := e.RevenueDate.Time().Year()
			byYear[year] = append(byYear[year], e)
		}
	}

	var fresh []RegisterEntry
	for _, s := range l.Sales {
		for _, p := range s.pitPortions() {
			if p.PLN == nil || l.IsClosed(p.Period) || !l.inBooks(p.Period) || l.Settings == nil {
				continue
			}
			fresh = append(fresh, pitEntry(s, p))
		}
	}
	for _, s := range l.Sales {
		// open months continue after the internal documents closed months filed
		n := l.filedFXDocuments(s.Invoice.Number)
		for _, d := range s.FXDifferences {
			m := d.PaymentDate.Month()
			if d.Difference.IsZero() || l.IsClosed(m) || !l.inBooks(m) || l.Settings == nil {
				continue
			}
			n++
			fresh = append(fresh, RegisterEntry{
				EntryDate:   d.PaymentDate,
				RevenueDate: d.PaymentDate,
				Document:    fxDocument(s.Invoice.Number, n),
				Invoice:     s.Invoice.Number,
				Notes:       fmt.Sprintf("różnice kursowe %s (wpłata %s)", s.Invoice.Number, d.PaymentDate),
			}.withParts(d.ByRate))
		}
	}
	for _, a := range l.Adjustments {
		m := a.Date.Month()
		if l.IsClosed(m) || !l.inBooks(m) || l.Settings == nil {
			continue
		}
		fresh = append(fresh, RegisterEntry{
			EntryDate:   a.Date,
			RevenueDate: a.Date,
			Document:    a.Document,
			Rate:        a.rate(l.Settings),
			Amount:      a.Amount,
			Notes:       a.Reason,
		})
	}
	for _, s := range l.Sales {
		for _, b := range s.Corrections {
			p := b.PIT
			if p == nil || p.PLN == nil || l.IsClosed(p.Period) || !l.inBooks(p.Period) || l.Settings == nil {
				continue
			}
			fresh = append(fresh, correctionEntry(s, b))
		}
	}
	fresh = append(fresh, l.currentCorrectionEntries()...)

	// a full key, so the same inputs always number the same way
	sort.SliceStable(fresh, func(i, j int) bool {
		a, b := fresh[i], fresh[j]
		if a.RevenueDate != b.RevenueDate {
			return a.RevenueDate.Before(b.RevenueDate)
		}
		if a.Document != b.Document {
			return a.Document < b.Document
		}
		if a.Notes != b.Notes {
			return a.Notes < b.Notes
		}
		return a.Amount.LessThan(b.Amount.Decimal)
	})

	lastLP := map[int]int{}
	for _, e := range fresh {
		year := e.RevenueDate.Time().Year()
		if _, ok := lastLP[year]; !ok {
			lastLP[year] = l.lastLP(year)
		}
		lastLP[year]++
		e.LP = lastLP[year]
		byYear[year] = append(byYear[year], e)
	}

	for year := range byYear {
		entries := byYear[year]
		sort.Slice(entries, func(i, j int) bool { return entries[i].LP < entries[j].LP })
	}
	return byYear
}

// RegisterCSV renders a year of the register as CSV, one row per entry and
// rate: a line with several rates repeats its lp, dates and document
func RegisterCSV(entries []RegisterEntry) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"lp", "entry_date", "revenue_date", "document", "rate", "amount", "notes"})
	for _, e := range entries {
		for _, p := range e.Parts() {
			w.Write([]string{
				strconv.Itoa(e.LP),
				e.EntryDate.String(),
				e.RevenueDate.String(),
				e.Document,
				p.Rate.String(),
				p.Amount.StringFixed(2),
				e.Notes,
			})
		}
	}
	w.Flush()
	return buf.Bytes()
}

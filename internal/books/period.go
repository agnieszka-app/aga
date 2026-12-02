package books

import (
	"fmt"
	"sort"
)

// SchemaPeriod is the schema name of the monthly export
const SchemaPeriod = "period/v1"

// period statuses
const (
	StatusOpen   = "open"
	StatusClosed = "closed"
)

// FXUse is a rate the period used and what for
type FXUse struct {
	Currency      string   `json:"currency"`
	Table         string   `json:"table"`
	EffectiveDate Date     `json:"effective_date"`
	Rate          Rate     `json:"rate"`
	UsedFor       []string `json:"used_for"`
}

// Deadline is a filing or payment due in the following month
type Deadline struct {
	What string `json:"what"`
	Due  Date   `json:"due"`
	// Nominal: weekends and holidays are not shifted in phase 1
	Nominal bool `json:"nominal"`
}

// Korekta says a declaration for an earlier month needs correcting
type Korekta struct {
	Period  Month  `json:"period"`
	Invoice string `json:"invoice"`
	// Document is "purchase" when Invoice is a purchase id, "np_kind" for a
	// sale whose np kind or buyer number changed, "np_vat" for an np sale
	// whose K_11 alone changed; absent for another sale
	Document     string   `json:"document,omitempty"`
	Target       string   `json:"target"`
	Declarations []string `json:"declarations"`
	OldPLN       Money    `json:"old_pln"`
	NewPLN       Money    `json:"new_pln"`
	// ByRate is the PIT per ryczałt rate when the correction involves
	// several rates
	ByRate []KorektaRate `json:"by_rate,omitempty"`
	Reason string        `json:"reason"`
	// Corrections are the correction invoices, and the new invoices
	// following a correction to zero, the korekta files
	Corrections []string `json:"corrections,omitempty"`
}

// KorektaRate is a korekta's PIT at one ryczałt rate
type KorektaRate struct {
	Rate   Fraction `json:"rate"`
	OldPLN Money    `json:"old_pln"`
	NewPLN Money    `json:"new_pln"`
}

// PeriodExport is period/v1: everything a month's filings need. Open
// months are written to derived/periods/, closed ones to periods/.
type PeriodExport struct {
	Schema      string          `json:"schema"`
	Period      Month           `json:"period"`
	Status      string          `json:"status"`
	Version     int             `json:"version,omitempty"`
	AmendReason string          `json:"amend_reason,omitempty"`
	InputsHash  string          `json:"inputs_hash"`
	InputCommit string          `json:"input_commit,omitempty"`
	TaxpayerNIP string          `json:"taxpayer_nip"`
	Settings    *SettingsPeriod `json:"settings"`
	// VATStatus are the VAT status records in force in the month; absent in
	// a month no record covers, active as books without records are
	VATStatus []VATStatus     `json:"vat_status,omitempty"`
	FX        []FXUse         `json:"fx"`
	Sales     []Sale          `json:"sales"`
	Register  []RegisterEntry `json:"register"`
	PIT       PITMonth        `json:"pit"`
	ZUS       ZUSMonth        `json:"zus"`
	VAT       VATMonth        `json:"vat"`
	VATUE     VATUEMonth      `json:"vat_ue"`
	// VAT9M is the VAT-9M of a month exempt all month with an import of
	// services; absent in every other month
	VAT9M         *VAT9MMonth `json:"vat_9m,omitempty"`
	KorektaNeeded []Korekta   `json:"korekta_needed"`
	Deadlines     []Deadline  `json:"deadlines"`
	Problems      []Problem   `json:"problems"`
}

// Export assembles the export for month m
func (l *Ledger) Export(m Month) PeriodExport {
	e := PeriodExport{
		Schema:        SchemaPeriod,
		Period:        m,
		Status:        StatusOpen,
		InputsHash:    l.InputsHash,
		FX:            []FXUse{},
		Sales:         []Sale{},
		Register:      []RegisterEntry{},
		KorektaNeeded: []Korekta{},
		Problems:      []Problem{},
	}
	if l.Settings != nil {
		e.TaxpayerNIP = l.Settings.TaxpayerNIP
		if sp, ok := l.Settings.For(m); ok {
			e.Settings = &sp
		}
	}

	e.VATStatus = l.statusesIn(m)
	for _, s := range l.Sales {
		limited := s.LimitNet != nil && s.RevenueDate().Month() == m
		if s.hasPITIn(m) || s.hasVATIn(m) || s.hasFXDifferenceIn(m) || limited {
			e.Sales = append(e.Sales, s)
		}
	}
	e.FX = fxUses(e.Sales, l.Purchases, m)

	for _, r := range l.Register[m.Year()] {
		if r.RevenueDate.Month() == m {
			e.Register = append(e.Register, r)
		}
	}

	e.PIT = l.PIT(m)
	var zusProblems []Problem
	e.ZUS, zusProblems = l.ExpectedZUS(m)
	zusProblems = append(zusProblems, l.zusPaymentProblems(m, e.ZUS, zusProblems)...)
	e.VAT, e.VATUE = l.VAT(m)
	if v, ok := l.VAT9M(m); ok {
		e.VAT9M = &v
	}

	for _, k := range l.korekty() {
		if k.enteredIn == m {
			e.KorektaNeeded = append(e.KorektaNeeded, k.Korekta)
		}
	}

	for _, p := range append(append([]Problem(nil), l.Problems...), zusProblems...) {
		if p.Period == "" || p.Period == m.String() {
			e.Problems = append(e.Problems, p)
		}
	}
	e.Problems = sortProblems(e.Problems)

	e.Deadlines = []Deadline{
		{What: "PPE (ryczałt advance)", Due: e.PIT.Due, Nominal: true},
		{What: "ZUS DRA", Due: e.ZUS.Due, Nominal: true},
	}
	switch {
	case e.VAT9M != nil:
		e.Deadlines = append(e.Deadlines, Deadline{What: "VAT-9M", Due: e.VAT9M.Due, Nominal: true})
	case !e.VAT.Exempt:
		// a month exempt all month has no JPK_V7M
		e.Deadlines = append(e.Deadlines, Deadline{What: jpkDeadline(e.VAT), Due: e.VAT.Due, Nominal: true})
	}
	e.Deadlines = append(e.Deadlines, Deadline{What: "VAT-UE", Due: e.VATUE.Due, Nominal: true})
	return e
}

func (s Sale) hasFXDifferenceIn(m Month) bool {
	for _, d := range s.FXDifferences {
		if d.PaymentDate.Month() == m {
			return true
		}
	}
	return false
}

// pitIncompleteIn reports a PIT portion in m whose rate is missing
func (s Sale) pitIncompleteIn(m Month) bool {
	for _, p := range s.pitPortions() {
		if p.Period == m && p.PLN == nil {
			return true
		}
	}
	for _, b := range s.Corrections {
		if b.PIT != nil && b.PIT.Period == m && b.PIT.PLN == nil {
			return true
		}
	}
	return false
}

func (s Sale) hasVATIn(m Month) bool {
	if s.Invoice.PolishBuyer() {
		for _, p := range s.VAT {
			if p.Period == m {
				return true
			}
		}
		return false
	}
	return len(s.vatIn(m)) > 0
}

// npVATIn is s.vatIn as month m's JPK_V7M has it: without the portions
// taxed on a day of the exemption, which no JPK_V7M lists (art. 109 ust. 3)
func (l *Ledger) npVATIn(s Sale, m Month) []*Money {
	if s.Invoice.PolishBuyer() || len(l.VATStatuses) == 0 {
		return s.vatIn(m)
	}
	var out []*Money
	for _, p := range s.VAT {
		if p.Period == m && !l.StatusOn(p.TaxPoint).Exempt {
			out = append(out, p.PLN)
		}
	}
	for _, b := range s.Corrections {
		if b.VAT != nil && b.VAT.Period == m && !l.StatusOn(b.VAT.Date).Exempt {
			out = append(out, b.VAT.PLN)
		}
	}
	return out
}

// vatIn lists the PLN VAT base (K_11) of each portion of an np sale and of
// its corrections in month m; nil for one whose rate is missing. A domestic
// sale has none: its figures are domesticIn's
func (s Sale) vatIn(m Month) []*Money {
	var out []*Money
	if s.Invoice.PolishBuyer() {
		return nil
	}
	for _, p := range s.VAT {
		if p.Period == m {
			out = append(out, p.PLN)
		}
	}
	for _, b := range s.Corrections {
		if b.VAT != nil && b.VAT.Period == m {
			out = append(out, b.VAT.PLN)
		}
	}
	return out
}

// fxUses lists the distinct rates the month's figures used
func fxUses(sales []Sale, purchases []Purchase, m Month) []FXUse {
	uses := map[string]*FXUse{}
	add := func(currency string, r FXRate, purpose string) {
		key := currency + r.EffectiveDate.String()
		u, ok := uses[key]
		if !ok {
			u = &FXUse{Currency: currency, Table: r.Table, EffectiveDate: r.EffectiveDate, Rate: r.Rate}
			uses[key] = u
		}
		for _, p := range u.UsedFor {
			if p == purpose {
				return
			}
		}
		u.UsedFor = append(u.UsedFor, purpose)
		sort.Strings(u.UsedFor)
	}
	for _, s := range sales {
		if s.Invoice.Currency == "PLN" {
			continue
		}
		for _, p := range s.pitPortions() {
			if p.Period == m && p.Rate != nil {
				add(s.Invoice.Currency, *p.Rate, "pit")
			}
		}
		// a domestic sale's VAT is PLN, also in another currency: its PIT
		// and exchange differences used the currency's rates, its VAT none
		domestic := s.Invoice.PolishBuyer()
		for _, p := range s.VAT {
			if p.Period == m && p.Rate != nil && !domestic {
				add(s.Invoice.Currency, *p.Rate, "vat")
			}
		}
		for _, d := range s.FXDifferences {
			if d.PaymentDate.Month() == m && d.Rate != nil {
				add(s.Invoice.Currency, *d.Rate, "fx_difference")
			}
		}
		if n := s.LimitNet; n != nil && s.RevenueDate().Month() == m {
			add(s.Invoice.Currency, n.Rate, "limit")
		}
		for _, b := range s.Corrections {
			if b.PIT != nil && b.PIT.Period == m && b.PIT.Rate != nil {
				add(s.Invoice.Currency, *b.PIT.Rate, "pit")
			}
			if b.VAT != nil && b.VAT.Period == m && b.VAT.Rate != nil && !domestic {
				add(s.Invoice.Currency, *b.VAT.Rate, "vat")
			}
		}
	}
	for _, p := range purchases {
		for _, pt := range p.Portions {
			if pt.Period == m && pt.Rate != nil && p.Invoice.Currency != "PLN" {
				add(p.Invoice.Currency, *pt.Rate, "vat")
			}
		}
	}

	out := []FXUse{}
	for _, u := range uses {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Currency != out[j].Currency {
			return out[i].Currency < out[j].Currency
		}
		return out[i].EffectiveDate.Before(out[j].EffectiveDate)
	})
	return out
}

// MarshalExport renders an export canonically: indented, trailing newline
func MarshalExport(e PeriodExport) ([]byte, error) { return MarshalDocument(e) }

// Derived renders every file of derived/: the register per year and the
// export of each open month
func (l *Ledger) Derived() (map[string][]byte, error) {
	files := map[string][]byte{}
	for year, entries := range l.Register {
		files[fmt.Sprintf("%s/register/%d.csv", DerivedDir, year)] = RegisterCSV(entries)
	}
	for _, m := range l.Open {
		b, err := MarshalExport(l.Export(m))
		if err != nil {
			return nil, err
		}
		files[fmt.Sprintf("%s/periods/%s.json", DerivedDir, m)] = b
	}
	return files, nil
}

// jpkDeadline names the month's JPK filing in the deadlines: the JPK_V7M, a
// quarterly month 1 or 2's ledger, or a quarterly month 3's ledger with the
// quarter's VAT-7K and its VAT to pay
func jpkDeadline(v VATMonth) string {
	switch {
	case v.LedgerOnly():
		return "JPK_V7K (ledger)"
	case v.Quarter != nil:
		return "JPK_V7K with the VAT-7K of the quarter"
	}
	return "JPK_V7M"
}

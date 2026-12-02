package books

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// JPKEWPFirstYear is the first year JPK_EWP(4) covers
const JPKEWPFirstYear = 2026

// EWPRow is one row of JPK_EWP (EWPWiersz): a register line at one rate.
// Month is the register month the line belongs to.
type EWPRow struct {
	Month Month
	K1    int
	K2    string
	K3    string
	K4    string
	K5    string
	K6    string
	K7    string
	K8    string
	K9    string
	K10   string
}

// EWPSale is what a row needs from the invoice behind a register line: its
// KSeF number and its buyer's country and number, a NIP or an EU VAT ID in
// VATID, split into K_6 and K_7, or the tax ID of a buyer outside the EU in
// TaxID, written as given under the country
type EWPSale struct {
	KSeFNumber string
	Country    string
	VATID      string
	TaxID      string
}

// the XSD's KSeF number pattern (TNumerKSeF)
var ewpKSeFPattern = regexp.MustCompile(`^([1-9]((\d[1-9])|([1-9]\d))\d{7}|M\d{9}|[A-Z]{3}\d{7})-(20[2-9][0-9]|2[1-9][0-9]{2}|[3-9][0-9]{3})(0[1-9]|1[0-2])(0[1-9]|[1-2][0-9]|3[0-1])-([0-9A-F]{6})-?([0-9A-F]{6})-([0-9A-F]{2})$`)

// the rates the XSD lists (TStawkaPodatku)
var ewpRates = map[string]bool{"17": true, "15": true, "14": true, "12.5": true, "12": true, "10": true, "8.5": true, "5.5": true, "3": true}

// the longest K_4 and K_10 (TZnakowyJPK)
const ewpMaxText = 256

// EWPRows turns a year's register into JPK_EWP rows, one per line and rate.
// sale finds the invoice behind invoice and correction lines. It returns
// warnings for buyer tax IDs it could not split, and refuses what the schema
// would reject, naming the line.
func EWPRows(reg RegisterExport, sale func(number string) (EWPSale, bool)) ([]EWPRow, []string, error) {
	var rows []EWPRow
	var warnings []string
	sum := decimal.Zero
	for _, m := range reg.Months {
		for _, line := range m.Entries {
			base := EWPRow{Month: m.Period, K1: line.LP, K2: line.EntryDate.String(), K3: line.RevenueDate.String(), K4: line.Document, K10: line.Notes}
			if line.Kind == LineInvoice || line.Kind == LineCorrection {
				// a correction line names the invoice whose revenue it corrects
				if s, ok := sale(line.Document); ok {
					base.K5 = s.KSeFNumber
					var unsplit bool
					base.K6, base.K7, unsplit = splitTaxID(s.Country, s.VATID)
					if s.TaxID != "" {
						base.K6, base.K7, unsplit = s.Country, s.TaxID, false
					}
					if unsplit {
						warnings = append(warnings, i18n.Sprintf("%s: buyer tax ID %s is written without its country (K_6)", line.Document, s.VATID))
					}
				}
			}
			if err := checkEWPRow(base); err != nil {
				return nil, nil, err
			}
			for _, part := range line.Rates {
				row := base
				row.K8 = part.Amount.StringFixed(2)
				row.K9 = part.Rate.Shift(2).String()
				if !ewpRates[row.K9] {
					return nil, nil, i18n.Errorf("register line %d (%s): the rate %s%% is not one JPK_EWP knows", line.LP, line.Document, row.K9)
				}
				rows = append(rows, row)
				sum = sum.Add(part.Amount.Decimal)
			}
		}
	}
	if len(rows) == 0 {
		return nil, nil, i18n.Errorf("the register of %d has no lines; JPK_EWP needs at least one", reg.Year)
	}
	if !sum.Equal(reg.Totals.Total.Decimal) {
		return nil, nil, i18n.Errorf("the rows add up to %s, the register of %d to %s", NewMoney(sum).StringFixed(2), reg.Year, reg.Totals.Total.StringFixed(2))
	}
	return rows, warnings, nil
}

// EWPRowsOf gives the JPK_EWP rows of year from the books: the register with
// the entry dates recorded, the invoices' KSeF numbers and buyers
func (l *Ledger) EWPRowsOf(year int) ([]EWPRow, []string, error) {
	sales := map[string]EWPSale{}
	for _, s := range l.Sales {
		b := s.Invoice.Buyer
		buyer := EWPSale{KSeFNumber: s.KSeFNumber, Country: b.Country, TaxID: b.TaxID}
		if b.TaxID == "" {
			buyer.VATID = b.Identifier()
		}
		sales[s.Invoice.Number] = buyer
		// a correction invoice's line carries its own KSeF number
		for _, c := range s.Corrections {
			buyer.KSeFNumber = c.Correction.KSeFNumber
			sales[c.Correction.Number] = buyer
		}
	}
	return EWPRows(l.RegisterYear(year, EntryDateImport), func(n string) (EWPSale, bool) { s, ok := sales[n]; return s, ok })
}

// checkEWPRow refuses what the schema would reject in a row's text fields
func checkEWPRow(r EWPRow) error {
	if r.K5 != "" && !ewpKSeFPattern.MatchString(r.K5) {
		return i18n.Errorf("register line %d (%s): %s is not a KSeF number (fix it with books set-ksef)", r.K1, r.K4, r.K5)
	}
	for _, f := range []struct{ name, v string }{{"K_4", r.K4}, {"K_10", r.K10}} {
		if utf8.RuneCountInString(f.v) > ewpMaxText {
			return i18n.Errorf("register line %d (%s): %s is longer than %d characters", r.K1, r.K4, f.name, ewpMaxText)
		}
	}
	return nil
}

// splitTaxID gives K_6 (the country that issued the ID) and K_7 (the ID):
// a VAT ID loses its country prefix (Greece's VAT prefix is EL, its country
// GR), a Polish NIP is PL; an ID that cannot be split goes to K_7 as it is,
// without a country (unsplit)
func splitTaxID(country, vatID string) (k6, k7 string, unsplit bool) {
	id := strings.ReplaceAll(strings.TrimSpace(vatID), " ", "")
	if id == "" {
		return "", "", false
	}
	prefix := country
	if country == "GR" {
		prefix = "EL"
	}
	if country != "" && strings.HasPrefix(id, prefix) && len(id) > len(prefix) {
		return country, strings.TrimPrefix(id, prefix), false
	}
	if country == "PL" && len(id) == 10 && strings.Trim(id, "0123456789") == "" {
		return "PL", id, false
	}
	return "", id, true
}

// JPKYearReady reports why the books cannot give the year's JPK_EWP yet:
// the year is before JPK_EWP(4), earlier lines of a register taken over that
// year are missing, a month of the books in the year is not closed, or the
// books have problems (input problems without a month block every year)
func (l *Ledger) JPKYearReady(year int) error {
	if year < JPKEWPFirstYear {
		return i18n.Errorf("JPK_EWP(4) covers the years from %d", JPKEWPFirstYear)
	}
	if l.Settings == nil {
		return i18n.Errorf("no settings in the books")
	}
	jan := NewMonth(year, time.January)
	start := jan
	if o := l.Opening; o != nil {
		if o.Start.Year() == year && o.Start != jan && (o.RegisterLastLP > 0 || !o.YTDRevenue.IsZero()) {
			return i18n.Errorf("the books took over a register kept elsewhere in %s, and aga has no lines of it; JPK_EWP covers the whole year", o.Start)
		}
		if o.Start.Year() > year {
			return i18n.Errorf("the books start in %s, after %d", o.Start, year)
		}
		if o.Start.Year() == year {
			start = o.Start
		}
	} else if p := l.Settings.Periods; len(p) > 0 && p[0].From.Year() == year {
		start = p[0].From
	}

	var open []string
	for m := start; m.Year() == year; m = m.Next() {
		if !l.IsClosed(m) {
			open = append(open, m.String())
		}
	}
	if len(open) > 0 {
		return i18n.Errorf("JPK_EWP is written from closed months; not closed yet: %s", strings.Join(open, ", "))
	}
	var probs []string
	for _, p := range blocking(l.Problems) {
		if p.Period == "" || strings.HasPrefix(p.Period, strconv.Itoa(year)) {
			probs = append(probs, ProblemText(p))
		}
	}
	if len(probs) > 0 {
		return i18n.Errorf("resolve the problems of the books first:\n  %s", strings.Join(probs, "\n  "))
	}
	return nil
}

// SchemaJPKEWP is the record aga keeps next to each JPK_EWP file it writes
const SchemaJPKEWP = "jpk-ewp/v1"

// the purpose of a JPK_EWP file (CelZlozenia)
const (
	// JPKPurposeFirst is the year's file sent for the first time
	JPKPurposeFirst = 1
	// JPKPurposeCorrection replaces a file already sent
	JPKPurposeCorrection = 2
)

// JPKEWPRecord is jpk-ewp/v1: one JPK_EWP file written for a year
type JPKEWPRecord struct {
	Schema    string `json:"schema"`
	Year      int    `json:"year"`
	Version   int    `json:"version"`
	Purpose   int    `json:"purpose"`
	WrittenOn Date   `json:"written_on"`
	Rows      int    `json:"rows"`
	Total     Money  `json:"total"`
}

func (JPKEWPRecord) schemaName() string { return SchemaJPKEWP }

// JPKFiled is the latest JPK_EWP file of a year: its record and its rows
type JPKFiled struct {
	Record JPKEWPRecord
	Rows   []EWPRow
}

// JPKDir holds the JPK files aga wrote, one directory per year
const JPKDir = "jpk"

// JPKEWPPaths returns the file and the record of version of year's JPK_EWP:
// jpk/2026/JPK_EWP_2026.xml, then .v2.xml for a correction
func JPKEWPPaths(year, version int) (file, record string) {
	stem := fmt.Sprintf("%s/%d/JPK_EWP_%d", JPKDir, year, year)
	if version > 1 {
		stem += fmt.Sprintf(".v%d", version)
	}
	return stem + ".xml", stem + ".json"
}

var jpkEWPRecordName = regexp.MustCompile(`^jpk/(\d{4})/JPK_EWP_(\d{4})(?:\.v(\d+))?\.json$`)

// ParseJPKEWPRecordPath gives the year and version a record path names
func ParseJPKEWPRecordPath(rel string) (year, version int, ok bool) {
	m := jpkEWPRecordName.FindStringSubmatch(rel)
	if m == nil || m[1] != m[2] {
		return 0, 0, false
	}
	year, _ = strconv.Atoi(m[1])
	version = 1
	if m[3] != "" {
		version, _ = strconv.Atoi(m[3])
		if version < 2 {
			return 0, 0, false
		}
	}
	return year, version, true
}

// EWPChanges lists the documents whose rows differ between the latest file
// written for year and the books now, each with its register month, such as
// "FV/2026/09/001 (2026-09)"; nil when nothing is filed or nothing changed.
// It fails when the rows cannot be built now.
func (l *Ledger) EWPChanges(year int) ([]string, error) {
	filed, ok := l.JPKFiled[year]
	if !ok {
		return nil, nil
	}
	rows, _, err := l.EWPRowsOf(year)
	if err != nil {
		return nil, err
	}
	type doc struct {
		month Month
		rows  []EWPRow
	}
	group := func(rows []EWPRow) (map[string]*doc, []string) {
		docs := map[string]*doc{}
		var order []string
		for _, r := range rows {
			d, ok := docs[r.K4]
			if !ok {
				d = &doc{month: r.Month}
				docs[r.K4] = d
				order = append(order, r.K4)
			}
			d.rows = append(d.rows, r)
		}
		return docs, order
	}
	before, beforeOrder := group(filed.Rows)
	now, nowOrder := group(rows)
	var changed []string
	seen := map[string]bool{}
	for _, name := range append(nowOrder, beforeOrder...) {
		if seen[name] {
			continue
		}
		seen[name] = true
		b, n := before[name], now[name]
		if b != nil && n != nil && reflect.DeepEqual(b.rows, n.rows) {
			continue
		}
		month := Month{}
		if n != nil {
			month = n.month
		} else {
			month = b.month
		}
		changed = append(changed, fmt.Sprintf("%s (%s)", name, month))
	}
	return changed, nil
}

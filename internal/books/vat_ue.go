package books

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// VATUERow is one row of VAT-UE part E: services to one buyer in a month
type VATUERow struct {
	// Country is P_Ua, the buyer's country: EL for Greece
	Country string `json:"country"`
	// VATID is P_Ub, the buyer's VAT ID without its prefix
	VATID string `json:"vat_id"`
	// Amount is P_Uc, in whole PLN; negative for a later decrease
	Amount WholePLN `json:"amount"`
}

func (r VATUERow) key() string { return r.Country + "\x00" + r.VATID }

// VATUEModel is what a month's VAT-UE says: its rows, sorted by country and
// VAT ID
type VATUEModel struct {
	Period Month
	Rows   []VATUERow
}

// vatUEID is the form's TNrVatUE
var vatUEID = regexp.MustCompile(`^(\d|[A-Z]|\+|\*){1,12}$`)

// VATUEModelOf builds month m's VAT-UE model from its part E figures. It
// refuses a buyer the form cannot carry: Greece only as EL (GR would be a
// second key for the same buyer), a country that is not another member state
// (PL, GB, XI and the rest of the world), and a VAT ID that does not fit.
func VATUEModelOf(m Month, ue VATUEMonth) (VATUEModel, error) {
	model := VATUEModel{Period: m, Rows: []VATUERow{}}
	for _, s := range ue.Services {
		buyer := s.Country + s.VATID
		switch {
		case s.Country == "GR":
			return VATUEModel{}, i18n.Errorf("the VAT-UE of %s cannot list buyer %s: a Greek buyer's country is EL, as in its VAT ID", m, buyer)
		case s.Country == "PL" || s.Country != "EL" && !IsEUCountry(s.Country):
			return VATUEModel{}, i18n.Errorf("the VAT-UE of %s cannot list buyer %s: VAT-UE lists buyers in other EU member states", m, buyer)
		case !vatUEID.MatchString(s.VATID):
			return VATUEModel{}, i18n.Errorf("the VAT-UE of %s cannot list buyer %s: its VAT ID after the country code must be 1 to 12 capital letters, digits, + or *", m, buyer)
		}
		model.Rows = append(model.Rows, VATUERow{Country: s.Country, VATID: s.VATID, Amount: s.Amount})
	}
	sort.Slice(model.Rows, func(i, j int) bool { return model.Rows[i].key() < model.Rows[j].key() })
	return model, nil
}

// Digest is the SHA-256 of the rows as canonical JSON: what a candidate and a
// close compare
func (m VATUEModel) Digest() string { return digestJSON(m.Rows) }

// VATUEEntry is one Grupa3 of a VAT-UEK: the row as filed (BYŁO) and as it
// is now (JEST). A changed amount has both, a deleted key Before only, an
// added key After only.
type VATUEEntry struct {
	Before *VATUERow
	After  *VATUERow
}

// VATUECorrection compares the rows filed with the rows now, by country and
// VAT ID, and returns the entries of a VAT-UEK: the keys that differ, sorted.
// A buyer whose VAT ID changed is a deletion and an addition. A filed row at 0
// is a real row.
func VATUECorrection(baseline, current []VATUERow) []VATUEEntry {
	before := map[string]VATUERow{}
	for _, r := range baseline {
		before[r.key()] = r
	}
	after := map[string]VATUERow{}
	for _, r := range current {
		after[r.key()] = r
	}
	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	var out []VATUEEntry
	for _, k := range sorted {
		b, filed := before[k]
		a, now := after[k]
		switch {
		case filed && now && b.Amount.Equal(a.Amount.Decimal):
			continue
		case filed && now:
			out = append(out, VATUEEntry{Before: &b, After: &a})
		case filed:
			out = append(out, VATUEEntry{Before: &b})
		default:
			out = append(out, VATUEEntry{After: &a})
		}
	}
	return out
}

// VATUEWarnings names month m's VAT-UE rows at 0 or below, with the invoices
// behind each and their total before rounding: a total that nets or rounds
// to zero is written as 0, and a negative one (a later decrease in its own
// month) as it is, both open questions the user should see
func (l *Ledger) VATUEWarnings(m Month) []string {
	type source struct {
		docs []string
		pln  decimal.Decimal
	}
	sources := map[string]*source{}
	add := func(country, vatID, doc string, pln decimal.Decimal) {
		k := country + "\x00" + strings.TrimPrefix(vatID, country)
		if sources[k] == nil {
			sources[k] = &source{}
		}
		sources[k].docs = append(sources[k].docs, doc)
		sources[k].pln = sources[k].pln.Add(pln)
	}
	for _, s := range l.Sales {
		if cancelledIn(s, m) {
			continue
		}
		b := s.Invoice.Buyer
		for _, p := range s.VAT {
			if p.Period == m && p.PLN != nil {
				add(b.Country, b.VATID, s.Invoice.Number, p.PLN.Decimal)
			}
		}
		for _, c := range s.Corrections {
			if c.VAT != nil && c.VAT.Period == m && c.VAT.PLN != nil {
				add(b.Country, b.VATID, c.Correction.Number, c.VAT.PLN.Decimal)
			}
		}
	}

	_, ue := l.VAT(m)
	var out []string
	for _, r := range ue.Services {
		src := sources[r.Country+"\x00"+r.VATID]
		if src == nil || r.Amount.IsPositive() {
			continue
		}
		docs := strings.Join(src.docs, ", ")
		if r.Amount.IsZero() {
			out = append(out, i18n.Sprintf("VAT-UE row %s%s is 0 PLN: %s total %s PLN, which nets or rounds to zero; aga writes the row at 0",
				r.Country, r.VATID, docs, src.pln.StringFixed(2)))
			continue
		}
		out = append(out, i18n.Sprintf("VAT-UE row %s%s is %s PLN: %s total %s PLN; a later decrease is reported in its own month, which is an open question (docs/BOOKS.md)",
			r.Country, r.VATID, r.Amount.String(), docs, src.pln.StringFixed(2)))
	}
	return out
}

// VATUEStart is the first period of VAT-UE(5) 2-0E
var VATUEStart = NewMonth(2021, time.January)

// SchemaVATUE is the record aga keeps next to each VAT-UE or VAT-UEK file it
// writes
const SchemaVATUE = "vat-ue/v1"

// the forms of a month's VAT-UE: the summary information, and its correction
const (
	FormVATUE  = "VAT-UE"
	FormVATUEK = "VAT-UEK"
)

// what a month filed by hand whose closed figures list a row at 0 had filed,
// as the user declares it (books vat-ue --hand-filed)
const (
	HandFiledAll     = "all"
	HandFiledNonzero = "nonzero"
	HandFiledNone    = "none"
)

// VATUERecord is vat-ue/v1: one VAT-UE or VAT-UEK file written for a month
// (the FilingHeader says which and whether it was filed). Rows are the
// month's rows after the file, what the next correction is measured
// against; a VAT-UEK lists only the entries that differ.
type VATUERecord struct {
	FilingHeader
	Form      string     `json:"form"`
	Structure string     `json:"structure"`
	Rows      []VATUERow `json:"rows"`
	// Digest is the rows' digest (VATUEModel.Digest)
	Digest string `json:"digest"`
	// HeaderDigest is the digest of the taxpayer header written
	HeaderDigest string `json:"header_digest"`
	// Baseline names what a VAT-UEK was measured against ("v1", "snapshot
	// v1"); HandFiled is the declaration of a hand-filed month, and
	// BaselineDigest the digest of both with the baseline's rows
	Baseline       string `json:"baseline,omitempty"`
	HandFiled      string `json:"hand_filed,omitempty"`
	BaselineDigest string `json:"baseline_digest,omitempty"`
	// Entries is the number of Grupa3 the file holds
	Entries int `json:"entries"`
}

func (VATUERecord) schemaName() string { return SchemaVATUE }

// Matches reports whether the file says what model says
func (r VATUERecord) Matches(model VATUEModel) bool { return r.Digest == model.Digest() }

// VATUEPaths returns the file and the record of version of month m's VAT-UE
// file in form: jpk/2026/VAT-UE_2026-10.xml, jpk/2026/VAT-UEK_2026-10.v2.xml
func VATUEPaths(m Month, version int, form string) (file, record string) {
	stem := fmt.Sprintf("%s/%d/%s_%s", JPKDir, m.Year(), form, m)
	if version > 1 {
		stem += fmt.Sprintf(".v%d", version)
	}
	return stem + ".xml", stem + ".json"
}

var vatUERecordName = regexp.MustCompile(`^jpk/(\d{4})/(VAT-UEK?)_(\d{4}-\d{2})(?:\.v(\d+))?\.json$`)

// ParseVATUERecordPath gives the month, version and form a record path names
func ParseVATUERecordPath(rel string) (m Month, version int, form string, ok bool) {
	match := vatUERecordName.FindStringSubmatch(rel)
	if match == nil {
		return Month{}, 0, "", false
	}
	m, err := ParseMonth(match[3])
	if err != nil || strconv.Itoa(m.Year()) != match[1] {
		return Month{}, 0, "", false
	}
	version = 1
	if match[4] != "" {
		version, _ = strconv.Atoi(match[4])
		if version < 2 {
			return Month{}, 0, "", false
		}
	}
	return m, version, match[2], true
}

// VATUECurrent returns month m's newest VAT-UE file, if any
func (l *Ledger) VATUECurrent(m Month) (VATUERecord, bool) { return CurrentFiling(l.VATUE[m]) }

// VATUENextVersion returns the version the next VAT-UE file of month m takes
func (l *Ledger) VATUENextVersion(m Month) int { return NextFilingVersion(l.VATUE[m]) }

// VATUEBaseline is what the next VAT-UE file of a month is measured against
type VATUEBaseline struct {
	// Rows are the rows the tax office has
	Rows []VATUERow
	// Filed says a VAT-UE was filed for the month, so the next file is a
	// VAT-UEK; it stays true when a correction left no rows
	Filed bool
	// From names it: "v2", "snapshot v1", "snapshot v1, nonzero as
	// declared"; empty when nothing was filed or declared
	From string
	// HandFiled is the declaration a hand-filed month took
	HandFiled string
}

// Digest is the SHA-256 of the baseline's rows, whether it was filed and the
// declaration: a candidate written against another baseline differs
func (b VATUEBaseline) Digest() string {
	return digestJSON(struct {
		Rows      []VATUERow
		Filed     bool
		HandFiled string
	}{b.Rows, b.Filed, b.HandFiled})
}

// HandFiledAmbiguousError is a month filed by hand whose closed figures list
// a row at 0: aga cannot tell whether that row was filed, and the answer can
// decide between a VAT-UE and a VAT-UEK
type HandFiledAmbiguousError struct {
	Month    Month
	Snapshot string
	Zero     []VATUERow
}

func (e *HandFiledAmbiguousError) Error() string {
	var names []string
	for _, r := range e.Zero {
		names = append(names, r.Country+r.VATID)
	}
	return i18n.Sprintf("%s was filed by hand, and its closed figures (%s) list %s at 0 PLN: aga does not know whether you filed that. Say what you filed with --hand-filed all (the rows, those at 0 included), nonzero (the rows without those at 0) or none (no VAT-UE for %s)",
		e.Month, e.Snapshot, strings.Join(names, ", "), e.Month)
}

// VATUEBaseline returns month m's baseline: the rows of its last filed
// VAT-UE file; else, for a closed month, the rows its snapshot stored, filed
// by hand; else nothing. A snapshot listing a row at 0 needs declared (all,
// nonzero, none) or the declaration the month's current file was written
// with, and is a *HandFiledAmbiguousError without one; declared is refused
// for any other baseline.
func (l *Ledger) VATUEBaseline(m Month, declared string) (VATUEBaseline, error) {
	notAsked := i18n.Errorf("--hand-filed is only for a month filed by hand whose closed figures list a VAT-UE row at 0, which %s is not", m)
	recs := l.VATUE[m]
	if r, ok := LastFiled(recs, nil); ok {
		if declared != "" {
			return VATUEBaseline{}, notAsked
		}
		return VATUEBaseline{Rows: r.Rows, Filed: true, From: fmt.Sprintf("v%d", r.Version)}, nil
	}
	var closed *Closed
	for i := range l.Closed {
		if l.Closed[i].Month == m {
			closed = &l.Closed[i]
		}
	}
	if closed == nil {
		if declared != "" {
			return VATUEBaseline{}, notAsked
		}
		return VATUEBaseline{}, nil
	}

	from := fmt.Sprintf("snapshot v%d", max(closed.Version, 1))
	var rows, nonzero, zero []VATUERow
	for _, s := range closed.VATUE {
		r := VATUERow{Country: s.Country, VATID: s.VATID, Amount: s.Amount}
		rows = append(rows, r)
		if r.Amount.IsZero() {
			zero = append(zero, r)
		} else {
			nonzero = append(nonzero, r)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].key() < rows[j].key() })
	sort.Slice(nonzero, func(i, j int) bool { return nonzero[i].key() < nonzero[j].key() })
	if len(zero) == 0 {
		if declared != "" {
			return VATUEBaseline{}, notAsked
		}
		if len(rows) == 0 {
			return VATUEBaseline{}, nil
		}
		return VATUEBaseline{Rows: rows, Filed: true, From: from}, nil
	}

	if declared == "" {
		if current, ok := CurrentFiling(recs); ok && current.HandFiled != "" && strings.HasPrefix(current.Baseline+",", from+",") {
			declared = current.HandFiled
		}
	}
	b := VATUEBaseline{HandFiled: declared}
	switch declared {
	case HandFiledAll:
		b.Rows = rows
	case HandFiledNonzero:
		b.Rows = nonzero
	case HandFiledNone:
	case "":
		return VATUEBaseline{}, &HandFiledAmbiguousError{Month: m, Snapshot: from, Zero: zero}
	default:
		return VATUEBaseline{}, i18n.Errorf("--hand-filed takes all, nonzero or none, not %q", declared)
	}
	// the declaration names its snapshot even when nothing was filed, so a
	// rerun finds it in the record of the VAT-UE it wrote
	b.Filed, b.From = len(b.Rows) > 0, fmt.Sprintf("%s, %s as declared", from, declared)
	return b, nil
}

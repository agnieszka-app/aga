package books

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// VAT9MStart is the first period of VAT-9M(11); a month before it takes
// VAT-9M(10), which aga does not write
var VAT9MStart = NewMonth(2025, time.March)

// VAT-9M fields of an import of services, as JPK_V7M's K_27 and K_29
const (
	FieldVAT9MNonEU = "P_10" // other than from EU VAT payers (art. 28b), net; VAT in P_11
	FieldVAT9MEU    = "P_12" // from EU VAT payers (art. 28b), net; VAT in P_13
)

// VAT9MRow is one import of services a month's VAT-9M declares
type VAT9MRow struct {
	Purchase        string `json:"purchase"`
	Document        string `json:"document"`
	SupplierName    string `json:"supplier_name"`
	SupplierCountry string `json:"supplier_country"`
	TaxPoint        Date   `json:"tax_point"`
	// Field is P_10 (net, VAT in P_11) or P_12 (net, VAT in P_13)
	Field string `json:"field"`
	Net   Money  `json:"net"`
	VAT   Money  `json:"vat"`
}

// VAT9MMonth is the VAT-9M of a month exempt all month (art. 99 ust. 9): the
// imports of services taxed in it, with no right to deduct their VAT. P_10
// to P_13 are each rounded once from their groszy, P_18 is the VAT to pay;
// P_14 to P_17 (goods and services of art. 17 ust. 1 pkt 5 and 8, which aga
// does not book) are always 0 and not kept.
type VAT9MMonth struct {
	Rows []VAT9MRow `json:"rows"`
	P10  WholePLN   `json:"p_10"`
	P11  WholePLN   `json:"p_11"`
	P12  WholePLN   `json:"p_12"`
	P13  WholePLN   `json:"p_13"`
	// P18 is the VAT to pay, P_11 + P_13
	P18 WholePLN `json:"p_18"`
	Due Date     `json:"due"`
}

// VAT9M returns month m's VAT-9M figures and whether m has one: a month with
// no active day and an import of services taxed in it. It reads the inputs
// alone, never the files written; a portion without its rate yet is left
// out, as replay reported it.
func (l *Ledger) VAT9M(m Month) (VAT9MMonth, bool) {
	if len(l.VATStatuses) == 0 || !l.AllExempt(m) {
		return VAT9MMonth{}, false
	}
	v := VAT9MMonth{Rows: []VAT9MRow{}, Due: m.Next().Day(25)}
	var p10, p11, p12, p13 decimal.Decimal
	has := false
	for _, p := range l.Purchases {
		inv := p.Invoice
		for _, pt := range p.Portions {
			if pt.Period != m {
				continue
			}
			has = true
			if pt.VAT == nil {
				continue
			}
			field := FieldVAT9MNonEU
			if inv.FromEU() {
				field = FieldVAT9MEU
				p12, p13 = p12.Add(pt.NetPLN.Decimal), p13.Add(pt.VAT.Decimal)
			} else {
				p10, p11 = p10.Add(pt.NetPLN.Decimal), p11.Add(pt.VAT.Decimal)
			}
			v.Rows = append(v.Rows, VAT9MRow{
				Purchase: p.ID, Document: inv.Number,
				SupplierName: inv.Supplier.Name, SupplierCountry: inv.Supplier.Country,
				TaxPoint: pt.TaxPoint, Field: field, Net: *pt.NetPLN, VAT: *pt.VAT,
			})
		}
	}
	if !has {
		return VAT9MMonth{}, false
	}
	v.P10, v.P11 = NewWholePLN(p10), NewWholePLN(p11)
	v.P12, v.P13 = NewWholePLN(p12), NewWholePLN(p13)
	v.P18 = NewWholePLN(v.P11.Add(v.P13.Decimal))
	return v, true
}

// checkVAT9MByHand notes each open month before VAT-9M(11) whose imports a
// VAT-9M declares: aga writes VAT-9M(11) only, so the note gives the figures
// to file on VAT-9M(10) by hand, and the month closes
func (l *Ledger) checkVAT9MByHand() {
	for _, m := range l.Open {
		if !m.Before(VAT9MStart) {
			break
		}
		v, ok := l.VAT9M(m)
		if !ok {
			continue
		}
		l.problem(KindVAT9MByHand, i18n.M("VAT-9M %s", m), m.String(),
			i18n.M("%s, a month of the exemption, has an import of services, whose VAT is declared on VAT-9M(10) for a month before March 2025, which aga does not write: file it by hand by %s with P_10 %s, P_11 %s, P_12 %s, P_13 %s and P_18 %s PLN, the VAT to pay",
				m, v.Due, v.P10.StringFixed(0), v.P11.StringFixed(0), v.P12.StringFixed(0), v.P13.StringFixed(0), v.P18.StringFixed(0)))
	}
}

// VAT9MFigures are the fields a VAT-9M carries, in whole PLN: what a file
// and the books compare
type VAT9MFigures struct {
	P10 WholePLN `json:"p_10"`
	P11 WholePLN `json:"p_11"`
	P12 WholePLN `json:"p_12"`
	P13 WholePLN `json:"p_13"`
	P18 WholePLN `json:"p_18"`
}

// Figures returns the month's fields
func (v VAT9MMonth) Figures() VAT9MFigures {
	return VAT9MFigures{P10: v.P10, P11: v.P11, P12: v.P12, P13: v.P13, P18: v.P18}
}

// VAT9MFiguresOf returns the fields of v, all zero when the month has no
// VAT-9M (nil): what a korekta to zero files
func VAT9MFiguresOf(v *VAT9MMonth) VAT9MFigures {
	zero := NewWholePLN(decimal.Zero)
	if v == nil {
		return VAT9MFigures{P10: zero, P11: zero, P12: zero, P13: zero, P18: zero}
	}
	return v.Figures()
}

// Month returns the figures as a month's VAT-9M with no rows, as a file
// carries them
func (f VAT9MFigures) Month() VAT9MMonth {
	return VAT9MMonth{P10: f.P10, P11: f.P11, P12: f.P12, P13: f.P13, P18: f.P18}
}

// IsZero reports figures all at zero: a korekta to zero, or no VAT-9M
func (f VAT9MFigures) IsZero() bool {
	return f.P10.IsZero() && f.P11.IsZero() && f.P12.IsZero() && f.P13.IsZero() && f.P18.IsZero()
}

// Equal reports the same figures in whole PLN
func (f VAT9MFigures) Equal(g VAT9MFigures) bool {
	return f.P10.Equal(g.P10.Decimal) && f.P11.Equal(g.P11.Decimal) && f.P12.Equal(g.P12.Decimal) && f.P13.Equal(g.P13.Decimal) && f.P18.Equal(g.P18.Decimal)
}

// SchemaVAT9M is the record aga keeps next to each VAT-9M file it writes
const SchemaVAT9M = "vat-9m/v1"

// VAT9MRecord is vat-9m/v1: one VAT-9M file written for a month (the
// FilingHeader says whether it was filed): the month's first declaration
// (purpose 1) or a korekta (2), with the figures it carries, what the next
// korekta is measured against
type VAT9MRecord struct {
	FilingHeader
	// Purpose is CelZlozenia (P_7): 1 the first, 2 a korekta
	Purpose int `json:"purpose"`
	VAT9MFigures
	// HeaderDigest is the digest of the taxpayer header written
	HeaderDigest string `json:"header_digest"`
}

func (VAT9MRecord) schemaName() string { return SchemaVAT9M }

// Matches reports whether the file carries figures f
func (r VAT9MRecord) Matches(f VAT9MFigures) bool { return r.VAT9MFigures.Equal(f) }

// VAT9MPaths returns the file and the record of version of month m's VAT-9M:
// jpk/2026/VAT-9M_2026-10.xml, then .v2.xml
func VAT9MPaths(m Month, version int) (file, record string) {
	stem := fmt.Sprintf("%s/%d/VAT-9M_%s", JPKDir, m.Year(), m)
	if version > 1 {
		stem += fmt.Sprintf(".v%d", version)
	}
	return stem + ".xml", stem + ".json"
}

var vat9MRecordName = regexp.MustCompile(`^jpk/(\d{4})/VAT-9M_(\d{4}-\d{2})(?:\.v(\d+))?\.json$`)

// ParseVAT9MRecordPath gives the month and version a VAT-9M record path
// names
func ParseVAT9MRecordPath(rel string) (m Month, version int, ok bool) {
	match := vat9MRecordName.FindStringSubmatch(rel)
	if match == nil {
		return Month{}, 0, false
	}
	m, err := ParseMonth(match[2])
	if err != nil || strconv.Itoa(m.Year()) != match[1] {
		return Month{}, 0, false
	}
	version = 1
	if match[3] != "" {
		version, _ = strconv.Atoi(match[3])
		if version < 2 {
			return Month{}, 0, false
		}
	}
	return m, version, true
}

// VAT9MCurrent returns month m's newest VAT-9M file, if any
func (l *Ledger) VAT9MCurrent(m Month) (VAT9MRecord, bool) { return CurrentFiling(l.VAT9MRecords[m]) }

// VAT9MNextVersion returns the version the next VAT-9M file of month m takes
func (l *Ledger) VAT9MNextVersion(m Month) int { return NextFilingVersion(l.VAT9MRecords[m]) }

// VAT9MBaseline is what the next VAT-9M file of a month is measured against
type VAT9MBaseline struct {
	// Figures are the figures the tax office has: zero when nothing was
	// filed
	Figures VAT9MFigures
	// Filed says a VAT-9M was filed for the month, so the next file is a
	// korekta; it stays true after a korekta to zero
	Filed bool
	// From names it: "v2", "snapshot v1"; empty when nothing was filed
	From string
}

// VAT9MBaseline returns month m's baseline: the figures of its last filed
// VAT-9M file; else, for a closed month whose snapshot has a VAT-9M, those
// figures, filed by hand; else nothing
func (l *Ledger) VAT9MBaseline(m Month) VAT9MBaseline {
	if r, ok := LastFiled(l.VAT9MRecords[m], nil); ok {
		return VAT9MBaseline{Figures: r.VAT9MFigures, Filed: true, From: fmt.Sprintf("v%d", r.Version)}
	}
	for _, c := range l.Closed {
		if c.Month == m && c.VAT9M != nil {
			return VAT9MBaseline{Figures: c.VAT9M.Figures(), Filed: true, From: fmt.Sprintf("snapshot v%d", max(c.Version, 1))}
		}
	}
	return VAT9MBaseline{Figures: VAT9MFiguresOf(nil)}
}

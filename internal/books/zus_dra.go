package books

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// ZUSDRAStart is the first month aga writes a ZUS DRA for: the April 2026
// settlement, the first on the forms of Dz.U. 2026 poz. 518, which KEDU 5.7
// (EWD 2.27) carries
var ZUSDRAStart = NewMonth(2026, time.April)

// the first four digits of a ZUS title code (kod tytułu ubezpieczenia) for a
// sole trader; the last two, a right to a pension and a degree of disability,
// are always 0 0 in aga
const (
	TitleFull                = "0510"
	TitlePreferential        = "0570"
	TitleStartRelief         = "0540"
	TitleSmallPlus           = "0590"
	TitleHolidayFull         = "0514"
	TitleHolidayPreferential = "0574"
	TitleHolidaySmallPlus    = "0594"
)

// ZUSDRAContributions are the four social contributions of one financing
// source
type ZUSDRAContributions struct {
	Pension    Money `json:"pension"`
	Disability Money `json:"disability"`
	Sickness   Money `json:"sickness"`
	Accident   Money `json:"accident"`
}

// Total is the four together
func (c ZUSDRAContributions) Total() Money {
	return NewMoney(c.Pension.Add(c.Disability.Decimal).Add(c.Sickness.Decimal).Add(c.Accident.Decimal))
}

// ZUSDRATaxation is block XI of a ryczałt DRA: the revenue the health bracket
// is chosen by (field 13 settling on the current year, 15 on the previous
// year), the base and the contribution
type ZUSDRATaxation struct {
	PreviousYear bool  `json:"previous_year,omitempty"`
	Revenue      Money `json:"revenue"`
	Base         Money `json:"base"`
	Contribution Money `json:"contribution"`
}

// ZUSDRASettlement is block XII of an April DRA, the rozliczenie roczne of
// the year before under ryczałt; TopUp or Refund holds the difference
type ZUSDRASettlement struct {
	Year       int   `json:"year"`
	Revenue    Money `json:"revenue"`
	AnnualBase Money `json:"annual_base"`
	Annual     Money `json:"annual"`
	Declared   Money `json:"declared"`
	TopUp      Money `json:"top_up"`
	Refund     Money `json:"refund"`
}

// ZUSDRAHoliday is a wakacje składkowe month: the holiday title code and the
// social contributions the state budget pays, which a ZUS RCA of that code
// reports
type ZUSDRAHoliday struct {
	Code           string              `json:"code"`
	Exempt         ZUSDRAContributions `json:"exempt"`
	SicknessExempt bool                `json:"sickness_exempt,omitempty"`
}

// ZUSDRASmallPlus is a ZUS DRA cz. II: last year's revenue and income under
// ryczałt, and the social base of the year they give
type ZUSDRASmallPlus struct {
	Year    int   `json:"year"`
	Revenue Money `json:"revenue"`
	Income  Money `json:"income"`
	Base    Money `json:"base"`
}

// ZUSDRAModel is everything a month's KEDU file says but the payer's data:
// the DRA, the holiday's RCAs, the cz. II. It is built from the ZUS block of
// a period export, so the file and the snapshot close freezes cannot disagree
// on a number.
type ZUSDRAModel struct {
	Period Month `json:"period"`
	// Code is the title code of block X (and of the second holiday RCA)
	Code string `json:"code"`
	// AccidentRate is block III 03, as a fraction (0.0167)
	AccidentRate Fraction `json:"accident_rate"`
	SocialBase   Money    `json:"social_base"`
	// SicknessBase is zero without sickness insurance
	SicknessBase Money `json:"sickness_base"`
	// AccidentBase is zero without accident insurance (ulga na start)
	AccidentBase Money `json:"accident_base"`
	// HealthBase is the bracket fraction × the Q4 average wage, rounded
	HealthBase Money `json:"health_base"`
	// Insured are the social contributions the person pays
	Insured    ZUSDRAContributions `json:"insured"`
	LabourFund Money               `json:"labour_fund"`
	// Health is the health contribution to pay, an April top-up included
	Health     Money             `json:"health"`
	Taxation   ZUSDRATaxation    `json:"taxation"`
	Settlement *ZUSDRASettlement `json:"settlement,omitempty"`
	Holiday    *ZUSDRAHoliday    `json:"holiday,omitempty"`
	SmallPlus  *ZUSDRASmallPlus  `json:"small_plus,omitempty"`
}

// Due is what the DRA asks to pay (block IX 02): the social contributions the
// person pays, Fundusz Pracy and health
func (d ZUSDRAModel) Due() Money {
	return NewMoney(d.Insured.Total().Add(d.LabourFund.Decimal).Add(d.Health.Decimal))
}

// Digest is the SHA-256 of the model: a file whose model differs says
// something else
func (d ZUSDRAModel) Digest() string {
	data, err := json.Marshal(d)
	if err != nil {
		panic(err) // the model always marshals
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// DRAUncomputable says why aga cannot compute month m's whole DRA, or nil
func (l *Ledger) DRAUncomputable(m Month) error {
	z, probs := l.ExpectedZUS(m)
	return draUncomputable(z, probs)
}

// ZUSDRACz2Month reports whether month m's KEDU file carries a ZUS DRA cz.
// II: m is the first month of a Mały ZUS Plus record (records are yearly, so
// January or the month the record starts)
func (l *Ledger) ZUSDRACz2Month(m Month) bool {
	s, ok := l.ZUSStatusFor(m)
	return ok && s.Type == ZUSSmallPlus && !s.Legacy && s.From == m
}

// ZUSDRAModel builds the model of month m's KEDU file from its ZUS block z,
// as replay computes it or as a snapshot froze it
func (l *Ledger) ZUSDRAModel(m Month, z ZUSMonth) (ZUSDRAModel, error) {
	if m.Before(ZUSDRAStart) {
		return ZUSDRAModel{}, i18n.Errorf("aga writes ZUS DRA files from %s, the first settlement on the KEDU 5.7 forms; file %s with Płatnik or ePłatnik", ZUSDRAStart, m)
	}
	params, ok := l.Params[m.Year()]
	if !ok {
		return ZUSDRAModel{}, i18n.Errorf("%v", missingParams(m.Year()))
	}
	code, holidayCode, err := draTitleCodes(z)
	if err != nil {
		return ZUSDRAModel{}, err
	}
	d := ZUSDRAModel{
		Period: m, Code: code, AccidentRate: params.SocialRates.Accident,
		SocialBase: z.SocialBase,
		Insured: ZUSDRAContributions{Pension: z.Expected.Pension, Disability: z.Expected.Disability,
			Sickness: z.Expected.Sickness, Accident: z.Expected.Accident},
		LabourFund: z.Expected.LabourFund,
		HealthBase: NewMoney(HealthBase(params, z.HealthBracket.BaseFraction)),
		Health:     z.HealthDue(),
	}
	sickness, accident := z.Expected.Sickness, z.Expected.Accident
	if h := z.Holiday; h != nil {
		d.Holiday = &ZUSDRAHoliday{Code: holidayCode, SicknessExempt: h.Exempt.Sickness.IsPositive(),
			Exempt: ZUSDRAContributions{Pension: h.Exempt.Pension, Disability: h.Exempt.Disability,
				Sickness: h.Exempt.Sickness, Accident: h.Exempt.Accident}}
		sickness, accident = NewMoney(sickness.Add(h.Exempt.Sickness.Decimal)), NewMoney(accident.Add(h.Exempt.Accident.Decimal))
	}
	if sickness.IsPositive() {
		d.SicknessBase = z.SocialBase
	}
	if accident.IsPositive() {
		d.AccidentBase = z.SocialBase
	}
	d.Taxation = ZUSDRATaxation{PreviousYear: z.HealthBracket.BasisYear != 0, Revenue: z.HealthBracket.Basis,
		Base: d.HealthBase, Contribution: z.Expected.Health}

	if m == NewMonth(m.Year(), time.April) {
		settlement, err := l.draSettlement(m, z.HealthReconciliation)
		if err != nil {
			return ZUSDRAModel{}, err
		}
		d.Settlement = settlement
	}
	if l.ZUSDRACz2Month(m) {
		sp := z.SmallPlus
		if sp == nil || sp.AnnualRevenue == nil {
			return ZUSDRAModel{}, i18n.Errorf("the ZUS DRA cz. II of %s needs last year's revenue, which the books do not give", m)
		}
		d.SmallPlus = &ZUSDRASmallPlus{Year: sp.IncomeYear, Revenue: *sp.AnnualRevenue, Income: sp.AnnualIncome, Base: z.SocialBase}
	}
	return d, nil
}

// draTitleCodes returns the title code of block X for z's status, and the
// holiday code of a wakacje składkowe month's first RCA
func draTitleCodes(z ZUSMonth) (string, string, error) {
	switch z.ZUSType {
	case ZUSFull:
		return TitleFull, TitleHolidayFull, nil
	case ZUSPreferential:
		return TitlePreferential, TitleHolidayPreferential, nil
	case ZUSStartRelief:
		return TitleStartRelief, "", nil
	case ZUSSmallPlus:
		if z.SmallPlus == nil {
			return "", "", i18n.Errorf("Mały ZUS Plus: no contribution base, the income figures are missing")
		}
		return TitleSmallPlus, TitleHolidaySmallPlus, nil
	case "":
		return "", "", i18n.Errorf("no ZUS status in force in %s", z.Period)
	}
	return "", "", i18n.Errorf("ZUS type %q has no title code in aga", z.ZUSType)
}

// draSettlement is block XII of April m: the rozliczenie roczne of the year
// before, which a business that ran that year cannot leave out
func (l *Ledger) draSettlement(m Month, r *HealthReconciliation) (*ZUSDRASettlement, error) {
	y := m.Year() - 1
	if r == nil {
		if start := l.businessStartIn(m.Year()); start != nil {
			return nil, nil // the business started this year: nothing to settle
		}
		if f := l.Opening.legacyPrevYearField(); f != "" {
			return nil, i18n.Errorf("the April DRA of %d needs the rozliczenie roczne of %d, which aga cannot compute: add prev_year_revenue_after_social to %s in place of %s, and record the health contributions declared for the whole of %d (aga books health-declared %d <amount>)", m.Year(), y, OpeningFile, f, y, y)
		}
		return nil, i18n.Errorf("the April DRA of %d needs the rozliczenie roczne of %d, which aga cannot compute: add prev_year_revenue_after_social to %s, and record the health contributions declared for the whole of %d (aga books health-declared %d <amount>)", m.Year(), y, OpeningFile, y, y)
	}
	annualBase := r.AnnualBase
	if annualBase == nil {
		// a snapshot frozen before the annual base was stored
		params, ok := l.Params[r.Year]
		if !ok {
			return nil, i18n.Errorf("%v", missingParams(r.Year))
		}
		b := NewMoney(annualHealthBase(r.Months, r.BaseFraction, params.Q4AverageWagePrevYear.Decimal))
		annualBase = &b
	}
	s := &ZUSDRASettlement{Year: r.Year, Revenue: r.Basis, AnnualBase: *annualBase, Annual: r.Annual, Declared: r.Declared,
		TopUp: NewMoney(decimal.Zero), Refund: NewMoney(decimal.Zero)}
	if r.Difference.IsPositive() {
		s.TopUp = r.Difference
	} else {
		s.Refund = NewMoney(r.Difference.Neg())
	}
	return s, nil
}

// SchemaZUSDRA is the record aga keeps next to each KEDU file it writes for a
// month's ZUS DRA
const SchemaZUSDRA = "zus-dra/v1"

// ZUSDir holds the ZUS files aga writes, year by year; inputs/zus holds the
// payments
const ZUSDir = "zus"

// StructureKEDU57 names the structure of the files aga writes
const StructureKEDU57 = "KEDU 5.7"

// the documents a KEDU file of aga holds
const (
	DocDRA  = "ZUSDRA"
	DocRCA  = "ZUSRCA"
	DocDRA2 = "ZUSDRA2"
)

// maxZUSDRAIdentifier is the highest declaration identifier of a payer's own
// settlement (the range 01–39)
const maxZUSDRAIdentifier = 39

// ZUSDRAState is a DRA as the files of a month say it after a file: the
// identifier its last DRA was sent with ("" when that one was filed outside
// aga and its number is not known), the model and the digest of its DRA part
// (DRADigest)
type ZUSDRAState struct {
	Identifier string      `json:"identifier"`
	Model      ZUSDRAModel `json:"model"`
	Digest     string      `json:"digest"`
}

// ZUSDRACz2State is the ZUS DRA cz. II of a Mały ZUS Plus record's first
// month: its identifier, figures and digest (Cz2Digest), kept in every record
// of the month, also of a file that left it out
type ZUSDRACz2State struct {
	Identifier string          `json:"identifier"`
	Figures    ZUSDRASmallPlus `json:"figures"`
	Digest     string          `json:"digest"`
}

// ZUSDRARecord is zus-dra/v1: one KEDU file written for a month (the
// FilingHeader says whether it was filed). Documents lists what the file
// holds: the DRA with the holiday's RCAs, and the cz. II, or the cz. II
// alone. DRA and Cz2 are the month's state after the file, what the next
// korekta is measured against.
type ZUSDRARecord struct {
	FilingHeader
	Structure string          `json:"structure"`
	Documents []string        `json:"documents"`
	DRA       ZUSDRAState     `json:"dra"`
	Cz2       *ZUSDRACz2State `json:"cz2,omitempty"`
	// HeaderDigest is the digest of the payer's data written
	HeaderDigest string `json:"header_digest"`
}

func (ZUSDRARecord) schemaName() string { return SchemaZUSDRA }

// Matches reports whether the month's state after the file is model
func (r ZUSDRARecord) Matches(model ZUSDRAModel) bool {
	if r.DRA.Digest != model.DRADigest() {
		return false
	}
	if model.SmallPlus == nil {
		return r.Cz2 == nil
	}
	return r.Cz2 != nil && r.Cz2.Digest == model.Cz2Digest()
}

// DRADigest is the digest of the DRA and the RCAs: the model without its cz.
// II figures
func (d ZUSDRAModel) DRADigest() string {
	d.SmallPlus = nil
	return d.Digest()
}

// Cz2Digest is the digest of the cz. II figures, empty without them
func (d ZUSDRAModel) Cz2Digest() string {
	if d.SmallPlus == nil {
		return ""
	}
	return digestJSON(*d.SmallPlus)
}

// ZUSDRAPaths returns the file and the record of version of month m's KEDU
// file: zus/2026/ZUS_DRA_2026-10.xml, zus/2026/ZUS_DRA_2026-10.v2.xml
func ZUSDRAPaths(m Month, version int) (file, record string) {
	stem := fmt.Sprintf("%s/%d/ZUS_DRA_%s", ZUSDir, m.Year(), m)
	if version > 1 {
		stem += fmt.Sprintf(".v%d", version)
	}
	return stem + ".xml", stem + ".json"
}

var zusDRARecordName = regexp.MustCompile(`^zus/(\d{4})/ZUS_DRA_(\d{4}-\d{2})(?:\.v(\d+))?\.json$`)

// ParseZUSDRARecordPath gives the month and version a record path names
func ParseZUSDRARecordPath(rel string) (m Month, version int, ok bool) {
	match := zusDRARecordName.FindStringSubmatch(rel)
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

// ZUSDRACurrent returns month m's newest KEDU file, if any
func (l *Ledger) ZUSDRACurrent(m Month) (ZUSDRARecord, bool) { return CurrentFiling(l.ZUSDRA[m]) }

// DRAFiling is where month m's DRA stands, for a change made after it may
// have been sent
type DRAFiling int

const (
	// DRANotByAga: the books write no DRA for the month (no zus block, or a
	// month before ZUSDRAStart): it is filed and corrected outside aga
	DRANotByAga DRAFiling = iota
	// DRANone: the month is open and aga has written no file for it
	DRANone
	// DRAWritten: the month's newest file is not recorded as filed: the first
	// file of an open month, or a korekta, sent or not
	DRAWritten
	// DRAFiled: the month's newest file is filed
	DRAFiled
	// DRAFiledElsewhere: the month is closed without an aga file, so its DRA
	// was filed outside aga, as the snapshot froze it
	DRAFiledElsewhere
)

// ZUSDRAFiling returns where month m's DRA stands
func (l *Ledger) ZUSDRAFiling(m Month) DRAFiling {
	if !l.writesZUSDRA(m) {
		return DRANotByAga
	}
	cur, written := l.ZUSDRACurrent(m)
	switch {
	case written && !cur.IsFiled():
		return DRAWritten
	case written:
		return DRAFiled
	case l.IsClosed(m):
		return DRAFiledElsewhere
	}
	return DRANone
}

// ZUSDRANextVersion returns the version the next KEDU file of month m takes
func (l *Ledger) ZUSDRANextVersion(m Month) int { return NextFilingVersion(l.ZUSDRA[m]) }

// ZUSDRAContent is what month m's next KEDU file holds: the DRA (with the
// holiday's RCAs) and its identifier, the cz. II and its identifier.
// CancelHoliday is the holiday code of an RCA filed before that the korekta
// cancels with zeroed amounts: a holiday withdrawn, or another holiday code.
// Nothing is true when the file would correct nothing; Baseline names what
// it was measured against.
type ZUSDRAContent struct {
	DRA           bool
	DRAIdentifier string
	Cz2           bool
	Cz2Identifier string
	CancelHoliday string
	Nothing       bool
	Baseline      string
}

// Documents lists the content's documents in the file's order
func (c ZUSDRAContent) Documents(model ZUSDRAModel) []string {
	var out []string
	if c.DRA {
		out = append(out, DocDRA)
		if model.Holiday != nil {
			out = append(out, DocRCA, DocRCA)
		}
		if c.CancelHoliday != "" {
			out = append(out, DocRCA)
		}
	}
	if c.Cz2 {
		out = append(out, DocDRA2)
	}
	return out
}

// IdentifierNeededError is a korekta whose identifier aga cannot know: the
// month's DRA was filed outside aga
type IdentifierNeededError struct {
	Month Month
}

func (e *IdentifierNeededError) Error() string {
	return i18n.Sprintf("the DRA of %s was filed outside aga, so aga does not know its identifier: give the korekta's with --identifier, the next number after the last one sent (02 after 01)", e.Month)
}

// ZUSDRAContent works out month m's next KEDU file for model: what changed
// against the last file filed (or, for a month closed without one, the DRA
// its snapshot froze), and the identifiers. An unfiled candidate keeps its
// identifiers; given (--identifier) sets them where there is no history to
// count from, or after a korekta sent outside aga, and must be above the last
// known one.
func (l *Ledger) ZUSDRAContent(m Month, model ZUSDRAModel, given string) (ZUSDRAContent, error) {
	recs := l.ZUSDRA[m]
	var c ZUSDRAContent
	var draBase, cz2Base string // the last known identifiers
	var baseHoliday *ZUSDRAHoliday
	last, filed := LastFiled(recs, nil)
	switch {
	case filed:
		c.Baseline = fmt.Sprintf("v%d", last.Version)
		draBase, baseHoliday = last.DRA.Identifier, last.DRA.Model.Holiday
		c.DRA = last.DRA.Digest != model.DRADigest()
		if last.Cz2 != nil {
			cz2Base = last.Cz2.Identifier
			c.Cz2 = model.SmallPlus != nil && last.Cz2.Digest != model.Cz2Digest()
		} else {
			c.Cz2 = model.SmallPlus != nil
		}
	case l.IsClosed(m):
		// closed without an aga file: the DRA was filed as its snapshot froze it
		c.Baseline = "snapshot"
		frozen, err := l.closedDRAModel(m)
		if err != nil {
			return ZUSDRAContent{}, err
		}
		c.DRA = frozen.DRADigest() != model.DRADigest()
		c.Cz2 = model.SmallPlus != nil && frozen.Cz2Digest() != model.Cz2Digest()
		baseHoliday = frozen.Holiday
	default:
		c.DRA, c.Cz2 = true, model.SmallPlus != nil
	}
	if !c.DRA && !c.Cz2 {
		c.Nothing = true
		return c, nil
	}
	if c.DRA && baseHoliday != nil && (model.Holiday == nil || model.Holiday.Code != baseHoliday.Code) {
		c.CancelHoliday = baseHoliday.Code
	}

	if cur, ok := CurrentFiling(recs); ok && !cur.IsFiled() && given == "" {
		// a candidate replaced or written again keeps its numbers
		if c.DRA && cur.hasDocument(DocDRA) {
			c.DRAIdentifier = cur.DRA.Identifier
		}
		if c.Cz2 && cur.hasDocument(DocDRA2) && cur.Cz2 != nil {
			c.Cz2Identifier = cur.Cz2.Identifier
		}
	}
	pick := func(include bool, current, base string, history bool) (string, error) {
		switch {
		case !include || current != "":
			return current, nil
		case given != "":
			n, err := parseZUSDRAIdentifier(given)
			if err != nil {
				return "", err
			}
			if b, err := strconv.Atoi(base); err == nil && n <= b {
				return "", i18n.Errorf("--identifier %s is not above %s, the last identifier aga knows was sent for %s", given, base, m)
			}
			return fmt.Sprintf("%02d", n), nil
		case base != "":
			n, _ := strconv.Atoi(base)
			if n+1 > maxZUSDRAIdentifier {
				return "", i18n.Errorf("a korekta of %s would take identifier %02d, above %02d, the last a payer's own DRA can have", m, n+1, maxZUSDRAIdentifier)
			}
			return fmt.Sprintf("%02d", n+1), nil
		case history:
			return "", &IdentifierNeededError{Month: m}
		}
		return "01", nil
	}
	// a closed month without an aga file, or a filed DRA whose number aga
	// does not know, has history aga cannot count from
	unknownDRA := c.Baseline == "snapshot" || (filed && draBase == "")
	unknownCz2 := c.Baseline == "snapshot" || (filed && last.Cz2 != nil && cz2Base == "")
	var err error
	if c.DRAIdentifier, err = pick(c.DRA, c.DRAIdentifier, draBase, unknownDRA); err != nil {
		return ZUSDRAContent{}, err
	}
	if c.Cz2Identifier, err = pick(c.Cz2, c.Cz2Identifier, cz2Base, unknownCz2); err != nil {
		return ZUSDRAContent{}, err
	}
	return c, nil
}

// parseZUSDRAIdentifier reads an identifier given by the user: 1 to 39
func parseZUSDRAIdentifier(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > maxZUSDRAIdentifier {
		return 0, i18n.Errorf("--identifier %q must be a number from 01 to %02d", s, maxZUSDRAIdentifier)
	}
	return n, nil
}

// hasDocument reports whether the file holds doc
func (r ZUSDRARecord) hasDocument(doc string) bool { return slices.Contains(r.Documents, doc) }

// closedDRAModel is the model of the DRA closed month m's snapshot froze
func (l *Ledger) closedDRAModel(m Month) (ZUSDRAModel, error) {
	for _, c := range l.Closed {
		if c.Month == m && c.ZUS != nil {
			return l.ZUSDRAModel(m, *c.ZUS)
		}
	}
	return ZUSDRAModel{}, i18n.Errorf("%s is closed without its ZUS figures", m)
}

// ZUSDRARecordFor is the record of a new KEDU file of month m: the content's
// documents and the month's state after it
func (l *Ledger) ZUSDRARecordFor(m Month, model ZUSDRAModel, c ZUSDRAContent, header FilingHeader, headerDigest string) ZUSDRARecord {
	rec := ZUSDRARecord{FilingHeader: header, Structure: StructureKEDU57, Documents: c.Documents(model), HeaderDigest: headerDigest,
		DRA: ZUSDRAState{Identifier: c.DRAIdentifier, Model: model, Digest: model.DRADigest()}}
	last, filed := LastFiled(l.ZUSDRA[m], nil)
	if !c.DRA && filed {
		rec.DRA.Identifier = last.DRA.Identifier
	}
	if sp := model.SmallPlus; sp != nil {
		rec.Cz2 = &ZUSDRACz2State{Identifier: c.Cz2Identifier, Figures: *sp, Digest: model.Cz2Digest()}
		if !c.Cz2 && filed && last.Cz2 != nil {
			rec.Cz2.Identifier = last.Cz2.Identifier
		}
	}
	return rec
}

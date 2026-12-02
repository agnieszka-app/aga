package books

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// JPKNone fills a required JPK_V7M field that cannot be known, such as the
// tax number of a supplier without one (the MF brochure on JPK_VAT from
// February 2026: "należy wpisać „BRAK”")
const JPKNone = "BRAK"

// JPKV7MModel is what a month's JPK_V7M says, without its header: the
// declaration (VAT-7(23)) and the ledger. Two files with the same model say
// the same; a korekta carries the parts whose digests differ.
type JPKV7MModel struct {
	Period      Month             `json:"period"`
	Declaration JPKV7MDeclaration `json:"declaration"`
	Ledger      JPKV7MLedger      `json:"ledger"`
}

// JPKV7MDeclaration is the declaration part in whole PLN. Zero positions are
// left out of the file, but P_38 and P_51, which it requires.
type JPKV7MDeclaration struct {
	P11 WholePLN `json:"p_11,omitzero"`
	P12 WholePLN `json:"p_12,omitzero"`
	// P15 to P20 are the domestic sales' net and VAT at 5%, 8% and 23%
	P15 WholePLN `json:"p_15,omitzero"`
	P16 WholePLN `json:"p_16,omitzero"`
	P17 WholePLN `json:"p_17,omitzero"`
	P18 WholePLN `json:"p_18,omitzero"`
	P19 WholePLN `json:"p_19,omitzero"`
	P20 WholePLN `json:"p_20,omitzero"`
	P27 WholePLN `json:"p_27,omitzero"`
	P28 WholePLN `json:"p_28,omitzero"`
	P29 WholePLN `json:"p_29,omitzero"`
	P30 WholePLN `json:"p_30,omitzero"`
	// P37 is the total base: P_11 + P_15 + P_17 + P_19 + P_27 + P_29 in
	// what aga books (P_12 is part of P_11)
	P37 WholePLN `json:"p_37,omitzero"`
	P38 WholePLN `json:"p_38"`
	P39 WholePLN `json:"p_39,omitzero"`
	P40 WholePLN `json:"p_40,omitzero"`
	P41 WholePLN `json:"p_41,omitzero"`
	P42 WholePLN `json:"p_42,omitzero"`
	P43 WholePLN `json:"p_43,omitzero"`
	P48 WholePLN `json:"p_48,omitzero"`
	P51 WholePLN `json:"p_51"`
	P53 WholePLN `json:"p_53,omitzero"`
	P54 WholePLN `json:"p_54,omitzero"`
	// RefundDays is P_54's term: 40 (P_560) or 180 (P_58), 60 (P_57) only
	// before February 2026
	RefundDays int      `json:"refund_days,omitzero"`
	P62        WholePLN `json:"p_62,omitzero"`
}

// JPKV7MLedger is the ledger part: the sales rows (your invoices and the VAT
// you self-assess on an import of services) and the purchase rows, with their
// control sums to two decimals
type JPKV7MLedger struct {
	Sales       []JPKV7MSale     `json:"sales"`
	SalesVAT    Money            `json:"sales_vat"`
	Purchases   []JPKV7MPurchase `json:"purchases"`
	PurchaseVAT Money            `json:"purchase_vat"`
}

// JPKV7MSale is one SprzedazWiersz
type JPKV7MSale struct {
	// CountryCode is KodKrajuNadaniaTIN, the VAT prefix (EL for Greece);
	// empty without a tax number
	CountryCode string `json:"country_code,omitempty"`
	// TaxID is NrKontrahenta, without the prefix; BRAK without one
	TaxID     string `json:"tax_id"`
	Name      string `json:"name"`
	Document  string `json:"document"`
	IssueDate Date   `json:"issue_date"`
	// SaleDate is DataSprzedazy, when it differs from the issue date
	SaleDate   Date     `json:"sale_date,omitzero"`
	KSeFNumber string   `json:"ksef_number,omitempty"`
	Marker     string   `json:"marker,omitempty"`
	GTU        []string `json:"gtu,omitempty"`
	K11        Money    `json:"k_11,omitzero"`
	K12        Money    `json:"k_12,omitzero"`
	K15        Money    `json:"k_15,omitzero"`
	K16        Money    `json:"k_16,omitzero"`
	K17        Money    `json:"k_17,omitzero"`
	K18        Money    `json:"k_18,omitzero"`
	K19        Money    `json:"k_19,omitzero"`
	K20        Money    `json:"k_20,omitzero"`
	K27        Money    `json:"k_27,omitzero"`
	K28        Money    `json:"k_28,omitzero"`
	K29        Money    `json:"k_29,omitzero"`
	K30        Money    `json:"k_30,omitzero"`
}

// JPKV7MPurchase is one ZakupWiersz
type JPKV7MPurchase struct {
	CountryCode  string `json:"country_code,omitempty"`
	TaxID        string `json:"tax_id"`
	Name         string `json:"name"`
	Document     string `json:"document"`
	PurchaseDate Date   `json:"purchase_date"`
	ReceivedDate Date   `json:"received_date,omitzero"`
	KSeFNumber   string `json:"ksef_number,omitempty"`
	Marker       string `json:"marker,omitempty"`
	// DocumentType is DokumentZakupu: MK for a supplier on the metoda kasowa
	DocumentType string `json:"document_type,omitempty"`
	K40          Money  `json:"k_40,omitzero"`
	K41          Money  `json:"k_41,omitzero"`
	K42          Money  `json:"k_42,omitzero"`
	K43          Money  `json:"k_43,omitzero"`
}

// JPKV7MModel returns month m's JPK_V7M as the books give it now, with the
// GTU codes of the settings period in force
func (l *Ledger) JPKV7MModel(m Month) (JPKV7MModel, error) {
	var gtu []string
	if l.Settings != nil {
		codes, err := l.Settings.JPKV7MGTU(m)
		if err != nil {
			return JPKV7MModel{}, err
		}
		gtu = codes
	}
	v, _ := l.VAT(m)
	return JPKV7MModelOf(m, v, gtu), nil
}

// JPKFirstParts returns the parts of month m's first JPK file: the
// declaration and the ledger, but the ledger only in a quarterly month 1 or
// 2, whose quarter is declared with its third month
func (l *Ledger) JPKFirstParts(m Month) JPKV7MParts {
	return JPKV7MParts{Declaration: !l.ledgerOnly(m), Ledger: true}
}

// JPKV7MModelOf turns month m's VAT figures into its JPK_V7M: the live ones,
// or those of a closed snapshot for a month filed by hand. gtu marks the
// rows of your own invoices; an import of services takes none.
func JPKV7MModelOf(m Month, v VATMonth, gtu []string) JPKV7MModel {
	model := JPKV7MModel{Period: m, Declaration: JPKV7MDeclaration{
		P11: v.P11, P12: v.P12, P15: v.P15, P16: v.P16, P17: v.P17, P18: v.P18, P19: v.P19, P20: v.P20,
		P27: v.P27, P28: v.P28, P29: v.P29, P30: v.P30,
		P37: NewWholePLN(v.P11.Add(v.P15.Decimal).Add(v.P17.Decimal).Add(v.P19.Decimal).Add(v.P27.Decimal).Add(v.P29.Decimal)),
		P38: v.P38, P39: v.P39, P40: v.P40, P41: v.P41, P42: v.P42, P43: v.P43,
		P48: v.P48, P51: v.VATDue, P53: v.P53, P54: v.P54, P62: v.P62,
	}}
	if v.P54.IsPositive() {
		model.Declaration.RefundDays = v.RefundDays
	}

	ledger := JPKV7MLedger{Sales: []JPKV7MSale{}, Purchases: []JPKV7MPurchase{}}
	salesVAT, purchaseVAT := decimal.Zero, decimal.Zero
	for _, r := range v.Rows {
		code, id := jpkV7MTaxID(r.BuyerCountry, r.BuyerVATID)
		if r.NPKind() == NPI {
			code, id = npITaxID(r.BuyerCountry, r.BuyerVATID)
		}
		row := JPKV7MSale{CountryCode: code, TaxID: id, Name: r.BuyerName, Document: r.Invoice, IssueDate: r.IssueDate,
			KSeFNumber: r.KSeFNumber, Marker: r.Marker, GTU: gtu, K11: r.K11, K12: r.K12}
		if r.Domestic() {
			row.K11, row.K12 = Money{}, Money{}
			row.K15, row.K16, row.K17, row.K18, row.K19, row.K20 = r.K15, r.K16, r.K17, r.K18, r.K19, r.K20
			salesVAT = salesVAT.Add(r.domestic().VAT())
		}
		if !r.SaleDate.IsZero() && r.SaleDate != r.IssueDate {
			row.SaleDate = r.SaleDate
		}
		ledger.Sales = append(ledger.Sales, row)
	}
	for _, r := range v.ImportRows {
		code, id := jpkV7MTaxID(r.SupplierCountry, r.SupplierVATID)
		row := JPKV7MSale{CountryCode: code, TaxID: id, Name: r.SupplierName, Document: r.Document, IssueDate: r.IssueDate,
			Marker: orOutsideKSeF(r.KSeFMarker)}
		if r.TaxPoint != r.IssueDate {
			row.SaleDate = r.TaxPoint
		}
		if r.Field == FieldImportEU {
			row.K29, row.K30 = r.Net, r.VAT
		} else {
			row.K27, row.K28 = r.Net, r.VAT
		}
		salesVAT = salesVAT.Add(r.VAT.Decimal)
		ledger.Sales = append(ledger.Sales, row)
	}
	for _, r := range v.PurchaseRows {
		code, id := jpkV7MTaxID(r.SupplierCountry, r.SupplierVATID)
		row := JPKV7MPurchase{CountryCode: code, TaxID: id, Name: r.SupplierName, Document: r.Document,
			PurchaseDate: r.IssueDate, ReceivedDate: r.ReceivedDate, KSeFNumber: r.KSeFNumber, DocumentType: r.DocumentType,
			K40: r.K40, K41: r.K41, K42: r.K42, K43: r.K43}
		if row.KSeFNumber == "" {
			row.Marker = orOutsideKSeF(r.KSeFMarker)
		}
		purchaseVAT = purchaseVAT.Add(r.K41.Decimal).Add(r.K43.Decimal)
		ledger.Purchases = append(ledger.Purchases, row)
	}
	ledger.SalesVAT, ledger.PurchaseVAT = NewMoney(salesVAT), NewMoney(purchaseVAT)
	model.Ledger = ledger
	return model
}

// orOutsideKSeF is a row's KSeF marker, BFK when the row has none: a snapshot
// closed before import rows carried one, whose invoices are all foreign
func orOutsideKSeF(marker string) string {
	if marker == "" {
		return MarkerOutsideKSeF
	}
	return marker
}

// jpkV7MTaxID returns KodKrajuNadaniaTIN and NrKontrahenta of a counterparty
// from its country and VAT ID, with or without the prefix: the VAT prefix (EL
// for Greece, as JPK_V7M has no GR) and the number without it, a Polish NIP
// under PL, and BRAK without a number
func jpkV7MTaxID(country, vatID string) (code, number string) {
	id := strings.ReplaceAll(strings.TrimSpace(vatID), " ", "")
	if id == "" {
		return "", JPKNone
	}
	prefix, eu := euCountries[country]
	if !eu {
		return country, id
	}
	if strings.HasPrefix(id, prefix) && len(id) > len(prefix) {
		id = strings.TrimPrefix(id, prefix)
	}
	return prefix, id
}

// npITaxID returns KodKrajuNadaniaTIN and NrKontrahenta of an np I buyer:
// its country and its number as the row holds it, which is already without
// an EU VAT ID's country code and is written whole otherwise (a Swiss
// CHE…), and BRAK without a number
func npITaxID(country, number string) (code, id string) {
	if number == "" {
		return "", JPKNone
	}
	return country, number
}

// Digests return the SHA-256 of the declaration and of the ledger, as
// canonical JSON: what a korekta compares
func (m JPKV7MModel) Digests() (declaration, ledger string) {
	return digestJSON(m.Declaration), digestJSON(m.Ledger)
}

func digestJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // plain structs of strings, dates and amounts always marshal
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SchemaJPKV7M is the record aga keeps next to each JPK_V7M file it writes
const SchemaJPKV7M = "jpk-v7m/v1"

// the parts of a JPK_V7M file
const (
	PartDeclaration = "declaration"
	PartLedger      = "ledger"
)

// JPKBaselineElsewhere is the baseline of a korekta of a month filed
// elsewhere, whose filed figures aga does not know (books jpk-v7m --correction)
const JPKBaselineElsewhere = "elsewhere"

// JPKV7MParts are the parts a JPK_V7M file carries: both in a first file,
// only those it corrects in a korekta
type JPKV7MParts struct {
	Declaration bool
	Ledger      bool
}

// Names lists the parts as a record stores them
func (p JPKV7MParts) Names() []string {
	var out []string
	if p.Declaration {
		out = append(out, PartDeclaration)
	}
	if p.Ledger {
		out = append(out, PartLedger)
	}
	return out
}

// JPKV7MRecord is jpk-v7m/v1: one JPK_V7M file written for a month (the
// FilingHeader says which and whether it was filed)
type JPKV7MRecord struct {
	FilingHeader
	Purpose int      `json:"purpose"`
	Parts   []string `json:"parts"`
	// Created is the file's DataWytworzeniaJPK
	Created   string `json:"created"`
	Structure string `json:"structure"`
	// the digests of the parts the file carries (JPKV7MModel.Digests)
	DeclarationDigest string   `json:"declaration_digest,omitempty"`
	LedgerDigest      string   `json:"ledger_digest,omitempty"`
	GTU               []string `json:"gtu"`
	// Baseline is what a korekta was measured against
	Baseline     string   `json:"baseline,omitempty"`
	SalesRows    int      `json:"sales_rows"`
	PurchaseRows int      `json:"purchase_rows"`
	P51          WholePLN `json:"p_51"`
	P62          WholePLN `json:"p_62"`
	// Quarter is the quarter a JPK_V7K's declaration covers, in a quarter's
	// third month; absent on every JPK_V7M
	Quarter *Period `json:"quarter,omitempty"`
}

func (JPKV7MRecord) schemaName() string { return SchemaJPKV7M }

// HasPart reports whether the file carries part (PartDeclaration, PartLedger)
func (r JPKV7MRecord) HasPart(part string) bool {
	for _, p := range r.Parts {
		if p == part {
			return true
		}
	}
	return false
}

// Matches reports whether the file says what model says, in every part it
// carries
func (r JPKV7MRecord) Matches(model JPKV7MModel) bool {
	declaration, ledger := model.Digests()
	return (!r.HasPart(PartDeclaration) || r.DeclarationDigest == declaration) &&
		(!r.HasPart(PartLedger) || r.LedgerDigest == ledger)
}

// the structures of a month's JPK file, as its record names them
const (
	StructureV7M = "JPK_V7M(3)"
	StructureV7K = "JPK_V7K(3)"
)

// JPKForm is a structure's name without its version: JPK_V7M or JPK_V7K
func JPKForm(structure string) string {
	if structure == StructureV7K {
		return "JPK_V7K"
	}
	return "JPK_V7M"
}

// JPKCommand is the books command that writes a structure's file
func JPKCommand(structure string) string {
	if structure == StructureV7K {
		return "jpk-v7k"
	}
	return "jpk-v7m"
}

// JPKStructure returns the structure of month m's JPK file: JPK_V7K(3) for a
// month filed quarterly, else JPK_V7M(3)
func (l *Ledger) JPKStructure(m Month) string {
	if l.Settings != nil && l.Settings.Quarterly(m) {
		return StructureV7K
	}
	return StructureV7M
}

// JPKPaths returns the file and the record of version of month m's JPK file
// of structure: jpk/2026/JPK_V7M_2026-10.xml or JPK_V7K_2026-10.xml, then
// .v2.xml
func JPKPaths(m Month, version int, structure string) (file, record string) {
	stem := fmt.Sprintf("%s/%d/%s_%s", JPKDir, m.Year(), JPKForm(structure), m)
	if version > 1 {
		stem += fmt.Sprintf(".v%d", version)
	}
	return stem + ".xml", stem + ".json"
}

// JPKV7MPaths returns the file and the record of version of month m's
// JPK_V7M: jpk/2026/JPK_V7M_2026-10.xml, then .v2.xml
func JPKV7MPaths(m Month, version int) (file, record string) {
	return JPKPaths(m, version, StructureV7M)
}

// FileStructure returns the structure the record's file has: JPK_V7M(3)
// when the record names none
func (r JPKV7MRecord) FileStructure() string {
	if r.Structure == "" {
		return StructureV7M
	}
	return r.Structure
}

// Paths returns the record's file and its own path
func (r JPKV7MRecord) Paths() (file, record string) {
	return JPKPaths(r.Period, r.Version, r.FileStructure())
}

var jpkRecordName = regexp.MustCompile(`^jpk/(\d{4})/JPK_V7([MK])_(\d{4}-\d{2})(?:\.v(\d+))?\.json$`)

// ParseJPKRecordPath gives the month, version and structure a JPK_V7M or
// JPK_V7K record path names
func ParseJPKRecordPath(rel string) (Month, int, string, bool) {
	match := jpkRecordName.FindStringSubmatch(rel)
	if match == nil {
		return Month{}, 0, "", false
	}
	m, err := ParseMonth(match[3])
	if err != nil || strconv.Itoa(m.Year()) != match[1] {
		return Month{}, 0, "", false
	}
	version := 1
	if match[4] != "" {
		version, _ = strconv.Atoi(match[4])
		if version < 2 {
			return Month{}, 0, "", false
		}
	}
	structure := StructureV7M
	if match[2] == "K" {
		structure = StructureV7K
	}
	return m, version, structure, true
}

// ParseJPKV7MRecordPath gives the month and version a JPK_V7M record path
// names
func ParseJPKV7MRecordPath(rel string) (Month, int, bool) {
	m, version, structure, ok := ParseJPKRecordPath(rel)
	return m, version, ok && structure == StructureV7M
}

// JPKV7MCurrent returns month m's newest JPK_V7M file, if any
func (l *Ledger) JPKV7MCurrent(m Month) (JPKV7MRecord, bool) { return CurrentFiling(l.JPKV7M[m]) }

// JPKV7MNextVersion returns the version the next file of month m takes: the
// current candidate's, which it replaces, or the one after the last filed
func (l *Ledger) JPKV7MNextVersion(m Month) int { return NextFilingVersion(l.JPKV7M[m]) }

// JPKV7MBaseline is what a korekta of a month is measured against: for each
// part, the digest of the last filed file that carried it, else of the closed
// snapshot, for a month filed by hand. Zero when nothing was filed.
type JPKV7MBaseline struct {
	Declaration, Ledger string
	// DeclarationFrom and LedgerFrom say where each comes from: a filed file
	// ("v2"), or the closed snapshot of a month filed by hand ("snapshot v1")
	DeclarationFrom, LedgerFrom string
}

// IsZero reports a month with nothing filed
func (b JPKV7MBaseline) IsZero() bool { return b.Declaration == "" && b.Ledger == "" }

// Changes returns the parts of model that differ from the baseline: what a
// korekta carries
func (b JPKV7MBaseline) Changes(model JPKV7MModel) JPKV7MParts {
	declaration, ledger := model.Digests()
	return JPKV7MParts{Declaration: b.Declaration != declaration, Ledger: b.Ledger != ledger}
}

// JPKV7MBaseline returns month m's baseline from its filed files and, for a
// part no filed file carried, its latest closed snapshot (nil when open, and
// none when it closed exempt all month), rendered with gtu
func (l *Ledger) JPKV7MBaseline(m Month, snapshot *PeriodExport, gtu []string) JPKV7MBaseline {
	var b JPKV7MBaseline
	recs := l.JPKV7M[m]
	if r, ok := LastFiled(recs, func(r JPKV7MRecord) bool { return r.HasPart(PartDeclaration) }); ok {
		b.Declaration, b.DeclarationFrom = r.DeclarationDigest, fmt.Sprintf("v%d", r.Version)
	}
	if r, ok := LastFiled(recs, func(r JPKV7MRecord) bool { return r.HasPart(PartLedger) }); ok {
		b.Ledger, b.LedgerFrom = r.LedgerDigest, fmt.Sprintf("v%d", r.Version)
	}
	// a snapshot closed exempt all month filed no JPK_V7M: the month's first
	// one, once it has days with VAT, is no korekta
	if snapshot != nil && !snapshot.VAT.Exempt && (b.Declaration == "" || b.Ledger == "") {
		declaration, ledger := JPKV7MModelOf(m, snapshot.VAT, gtu).Digests()
		from := fmt.Sprintf("snapshot v%d", max(snapshot.Version, 1))
		if b.Declaration == "" {
			b.Declaration, b.DeclarationFrom = declaration, from
		}
		if b.Ledger == "" {
			b.Ledger, b.LedgerFrom = ledger, from
		}
	}
	return b
}

// QuarterFigures returns the VAT-7K declaration of a quarter from its three
// months' rows as their snapshots hold them, each field summed in groszy and
// rounded once, carry being the surplus carried into the quarter (P_39). It
// asks for no refund (P_54), which is the filer's decision: the whole surplus
// is carried (P_62).
func QuarterFigures(months []VATMonth, carry WholePLN) JPKV7MDeclaration {
	var s vatSums
	for _, v := range months {
		for _, r := range v.Rows {
			s.k11 = s.k11.Add(r.K11.Decimal)
		}
		s.addRows(v.Rows)
		for _, r := range v.ImportRows {
			if r.Field == FieldImportEU {
				s.k29, s.k30 = s.k29.Add(r.Net.Decimal), s.k30.Add(r.VAT.Decimal)
			} else {
				s.k27, s.k28 = s.k27.Add(r.Net.Decimal), s.k28.Add(r.VAT.Decimal)
			}
		}
		for _, r := range v.PurchaseRows {
			s.k40, s.k41 = s.k40.Add(r.K40.Decimal), s.k41.Add(r.K41.Decimal)
			s.k42, s.k43 = s.k42.Add(r.K42.Decimal), s.k43.Add(r.K43.Decimal)
		}
	}
	var v VATMonth
	v.setPurchaseFields(vatSums{k27: s.k27, k28: s.k28, k29: s.k29, k30: s.k30, k40: s.k40, k41: s.k41, k42: s.k42, k43: s.k43, purchases: true})
	v.setDomesticFields(s.dom)
	d := JPKV7MDeclaration{P11: NewWholePLN(s.k11), P12: NewWholePLN(s.k12),
		P15: v.P15, P16: v.P16, P17: v.P17, P18: v.P18, P19: v.P19, P20: v.P20,
		P27: v.P27, P28: v.P28, P29: v.P29, P30: v.P30, P40: v.P40, P41: v.P41, P42: v.P42, P43: v.P43}
	d.P37 = NewWholePLN(d.P11.Add(d.P15.Decimal).Add(d.P17.Decimal).Add(d.P19.Decimal).Add(d.P27.Decimal).Add(d.P29.Decimal))
	due := d.P16.Add(d.P18.Decimal).Add(d.P20.Decimal).Add(d.P28.Decimal).Add(d.P30.Decimal)
	deducted := d.P41.Add(d.P43.Decimal).Add(carry.Decimal)
	d.P38, d.P39, d.P48 = NewWholePLN(due), carry, NewWholePLN(deducted)
	if balance := due.Sub(deducted); balance.IsPositive() {
		d.P51 = NewWholePLN(balance)
	} else {
		d.P53 = NewWholePLN(balance.Neg())
	}
	d.P62 = d.P53
	return d
}

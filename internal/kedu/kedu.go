// Package kedu writes a month's KEDU 5.7 file for ZUS: the ZUS DRA of a
// payer who pays only for themselves, the two ZUS RCA of a wakacje składkowe
// month, and the ZUS DRA cz. II of a Mały ZUS Plus record's first month, from
// the books' model of them (books.ZUSDRAModel). It knows the field numbers of
// EWD 2.27 and the equations between them, and nothing about the books.
package kedu

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/xsd"
	kedu57schema "github.com/agnieszka-app/aga/schemas/kedu57"

	"github.com/shopspring/decimal"
)

// Namespace is KEDU 5.7's
const Namespace = "http://www.zus.pl/2026/KEDU_5_7"

// Schema is the official schema with its import
var Schema = xsd.Schema{Name: "KEDU 5.7", FS: kedu57schema.FS, Root: kedu57schema.KEDU}

// the program that writes the file (naglowek.KEDU/program), the product as
// an invoice's SystemInfo names it
const (
	producent = "Agnieszka (aga)"
	symbol    = "aga"
)

// deadlineCode is block I 01 of a DRA: declarations due on the 20th
const deadlineCode = "6"

// Header is the payer the documents name: the NIP, the zus block of the
// settings (with the identity document, when the registration names one), and
// the jpk block's name and birth date
type Header struct {
	NIP      string
	Payer    books.ZUSPayer
	Taxpayer books.JPKTaxpayer
}

// Digest is the SHA-256 of what the header writes: a candidate written with
// other payer data differs
func (h Header) Digest() string {
	p := h.payer()
	fields := []string{p.NIP, p.REGON, p.PESEL, p.ShortName, p.Surname, p.FirstName, p.BirthDate}
	if p.DocKind != "" || p.DocNumber != "" {
		// only when there is one, so a file written without it keeps its digest
		fields = append(fields, p.DocKind, p.DocNumber)
	}
	data, err := json.Marshal(fields)
	if err != nil {
		panic(err) // strings always marshal
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (h Header) payer() payer {
	p := payer{NIP: h.NIP, REGON: strings.TrimSpace(h.Payer.REGON), PESEL: strings.TrimSpace(h.Payer.PESEL),
		ShortName: strings.ToUpper(strings.TrimSpace(h.Payer.ShortName)),
		Surname:   strings.ToUpper(strings.TrimSpace(h.Taxpayer.Surname)), FirstName: strings.ToUpper(strings.TrimSpace(h.Taxpayer.FirstName))}
	if b := h.Taxpayer.BirthDate; b != nil {
		p.BirthDate = b.String()
	}
	if d := h.Payer.IDDocument; d != nil {
		p.DocKind, p.DocNumber = d.Code(), d.Written()
	}
	return p
}

// File is what one KEDU file holds: the model, which documents (with their
// identifiers), the day the documents are filled, and aga's version
type File struct {
	Model   books.ZUSDRAModel
	Content books.ZUSDRAContent
	Day     books.Date
	Version string
}

// Doc is a KEDU document: the program, then the documents
type Doc struct {
	XMLName        xml.Name `xml:"KEDU"`
	Xmlns          string   `xml:"xmlns,attr"`
	WersjaSchematu string   `xml:"wersja_schematu,attr"`
	Naglowek       naglowek `xml:"naglowek.KEDU"`
	DRA            *dra     `xml:"ZUSDRA,omitempty"`
	RCA            []rca    `xml:"ZUSRCA,omitempty"`
	DRA2           *dra2    `xml:"ZUSDRA2,omitempty"`
}

type naglowek struct {
	Program program `xml:"program"`
}

type program struct {
	Producent string `xml:"producent"`
	Symbol    string `xml:"symbol"`
	Wersja    string `xml:"wersja"`
}

// payer is block II of every document
type payer struct {
	NIP       string `xml:"p1,omitempty"`
	REGON     string `xml:"p2,omitempty"`
	PESEL     string `xml:"p3,omitempty"`
	DocKind   string `xml:"p4,omitempty"`
	DocNumber string `xml:"p5,omitempty"`
	ShortName string `xml:"p6,omitempty"`
	Surname   string `xml:"p7,omitempty"`
	FirstName string `xml:"p8,omitempty"`
	BirthDate string `xml:"p9,omitempty"`
}

type identifier struct {
	Number string `xml:"p1"`
	Month  string `xml:"p2"`
}

type titleCode struct {
	Code     string `xml:"p1"`
	Pension  string `xml:"p2"`
	Disabled string `xml:"p3"`
}

func title(code string) *titleCode { return &titleCode{Code: code, Pension: "0", Disabled: "0"} }

type draI struct {
	Deadline   string     `xml:"p1"`
	Identifier identifier `xml:"p2"`
}

type draIII struct {
	Insured      string `xml:"p1"`
	AccidentRate string `xml:"p3,omitempty"`
}

// draIV is block IV: totals (p1–p3, p19–p21), the insured's columns (p4–p6,
// p22–p24), the budget's (p10–p12, p28–p30) and p37
type draIV struct {
	P1  string `xml:"p1"`
	P2  string `xml:"p2"`
	P3  string `xml:"p3"`
	P4  string `xml:"p4,omitempty"`
	P5  string `xml:"p5,omitempty"`
	P6  string `xml:"p6,omitempty"`
	P10 string `xml:"p10,omitempty"`
	P11 string `xml:"p11,omitempty"`
	P12 string `xml:"p12,omitempty"`
	P19 string `xml:"p19"`
	P20 string `xml:"p20"`
	P21 string `xml:"p21"`
	P22 string `xml:"p22,omitempty"`
	P23 string `xml:"p23,omitempty"`
	P24 string `xml:"p24,omitempty"`
	P28 string `xml:"p28,omitempty"`
	P29 string `xml:"p29,omitempty"`
	P30 string `xml:"p30,omitempty"`
	P37 string `xml:"p37"`
}

type draVI struct {
	Insured string `xml:"p2"`
	Payable string `xml:"p5"`
	ToPay   string `xml:"p7"`
}

type draVII struct {
	LabourFund string `xml:"p1"`
	ToPay      string `xml:"p3"`
}

type draIX struct {
	ToPay string `xml:"p2"`
}

type draX struct {
	Code         *titleCode `xml:"p1"`
	SocialBase   string     `xml:"p2,omitempty"`
	SicknessBase string     `xml:"p3,omitempty"`
	AccidentBase string     `xml:"p4,omitempty"`
	HealthBase   string     `xml:"p5"`
}

// taxation is DRA block XI and RCA block III.E (t_ZDR): ryczałt
type taxation struct {
	Ryczalt      string `xml:"p12"`
	Revenue      string `xml:"p13,omitempty"`
	PreviousYear string `xml:"p14,omitempty"`
	PrevRevenue  string `xml:"p15,omitempty"`
	Base         string `xml:"p16"`
	Contribution string `xml:"p17"`
}

// settlement is DRA block XII and RCA block III.F (t_RRSR): ryczałt
type settlement struct {
	Year        int    `xml:"p1"`
	Ryczalt     string `xml:"p21"`
	Revenue     string `xml:"p22"`
	AnnualBase  string `xml:"p23"`
	Annual      string `xml:"p24"`
	Declared    string `xml:"p25"`
	TopUp       string `xml:"p26,omitempty"`
	Refund      string `xml:"p27,omitempty"`
	TotalTopUp  string `xml:"p28,omitempty"`
	TotalRefund string `xml:"p29,omitempty"`
}

type filled struct {
	Day string `xml:"p1"`
}

type dra struct {
	ID   int         `xml:"id_dokumentu,attr"`
	I    draI        `xml:"I"`
	II   payer       `xml:"II"`
	III  draIII      `xml:"III"`
	IV   draIV       `xml:"IV"`
	VI   draVI       `xml:"VI"`
	VII  *draVII     `xml:"VII,omitempty"`
	IX   draIX       `xml:"IX"`
	X    *draX       `xml:"X,omitempty"`
	XI   *taxation   `xml:"XI,omitempty"`
	XII  *settlement `xml:"XII,omitempty"`
	XIII filled      `xml:"XIII"`
}

type rcaI struct {
	Identifier identifier `xml:"p1"`
}

type rcaA struct {
	Surname    string `xml:"p1"`
	FirstName  string `xml:"p2"`
	Type       string `xml:"p3"`
	Identifier string `xml:"p4"`
}

// rcaB is block III.B: the bases (p4–p6), the insured's contributions
// (p7–p10), the budget's (p15–p18) and their total (p29)
type rcaB struct {
	Code             *titleCode `xml:"p1"`
	SocialBase       string     `xml:"p4,omitempty"`
	SicknessBase     string     `xml:"p5,omitempty"`
	AccidentBase     string     `xml:"p6,omitempty"`
	InsuredSickness  string     `xml:"p9,omitempty"`
	BudgetPension    string     `xml:"p15,omitempty"`
	BudgetDisability string     `xml:"p16,omitempty"`
	BudgetSickness   string     `xml:"p17,omitempty"`
	BudgetAccident   string     `xml:"p18,omitempty"`
	Total            string     `xml:"p29"`
}

type rcaC struct {
	HealthBase string `xml:"p1"`
	Insured    string `xml:"p4"`
}

type rcaIII struct {
	Block int         `xml:"id_bloku,attr"`
	A     rcaA        `xml:"A"`
	B     rcaB        `xml:"B"`
	C     *rcaC       `xml:"C,omitempty"`
	E     *taxation   `xml:"E,omitempty"`
	F     *settlement `xml:"F,omitempty"`
}

type rca struct {
	ID  int    `xml:"id_dokumentu,attr"`
	I   rcaI   `xml:"I"`
	II  payer  `xml:"II"`
	III rcaIII `xml:"III"`
	IV  filled `xml:"IV"`
}

type dra2I struct {
	Identifier string `xml:"p1"`
	Year       int    `xml:"p2"`
}

type dra2III struct {
	Revenue string `xml:"p1"`
	Base    string `xml:"p2"`
	Income  string `xml:"p3"`
}

type dra2IV struct {
	Revenue string `xml:"p3"`
	Income  string `xml:"p4"`
}

type dra2 struct {
	ID  int     `xml:"id_dokumentu,attr"`
	I   dra2I   `xml:"I"`
	II  payer   `xml:"II"`
	III dra2III `xml:"III"`
	IV  dra2IV  `xml:"IV"`
	V   filled  `xml:"V"`
}

// amount writes an amount with its grosze, as every KEDU amount
func amount(m books.Money) string { return m.StringFixed(2) }

// sum adds amounts
func sum(ms ...books.Money) books.Money {
	t := decimal.Zero
	for _, m := range ms {
		t = t.Add(m.Decimal)
	}
	return books.NewMoney(t)
}

// some writes an amount only when it is not zero
func some(m books.Money) string {
	if m.IsZero() {
		return ""
	}
	return amount(m)
}

// Build lays out f's documents for header h, which must name the payer's
// PESEL and REGON
func Build(f File, h Header) (Doc, error) {
	return layOut(f, h, false)
}

// BuildPreview lays out f's documents for a preview: with whatever payer h
// names, a missing PESEL or REGON left empty, never filled in
func BuildPreview(f File, h Header) (Doc, error) {
	return layOut(f, h, true)
}

// layOut is Build, and BuildPreview when preview is set
func layOut(f File, h Header, preview bool) (Doc, error) {
	c, d := f.Content, f.Model
	if c.Nothing || (!c.DRA && !c.Cz2) {
		return Doc{}, i18n.Errorf("the KEDU file of %s would hold no document", d.Period)
	}
	if !preview && (strings.TrimSpace(h.Payer.PESEL) == "" || strings.TrimSpace(h.Payer.REGON) == "") {
		return Doc{}, i18n.Errorf("the KEDU file of %s needs the payer's PESEL and REGON (the zus block of settings.json)", d.Period)
	}
	for _, id := range []string{c.DRAIdentifier, c.Cz2Identifier} {
		if id != "" && !validIdentifier(id) {
			return Doc{}, i18n.Errorf("identifier %q must be 01 to 39", id)
		}
	}
	p := h.payer()
	doc := Doc{Xmlns: Namespace, WersjaSchematu: "1",
		Naglowek: naglowek{Program: program{Producent: producent, Symbol: symbol, Wersja: f.Version}}}
	day := f.Day.String()
	next := 0
	id := func() int { next++; return next }

	if c.DRA {
		doc.DRA = buildDRA(d, c.DRAIdentifier, p, day, id())
		if d.Holiday != nil {
			doc.RCA = append(doc.RCA, holidayRCA(d, c.DRAIdentifier, p, day, id()), ordinaryRCA(d, c.DRAIdentifier, p, day, id()))
		}
		if c.CancelHoliday != "" {
			doc.RCA = append(doc.RCA, cancelRCA(d, c.CancelHoliday, c.DRAIdentifier, p, day, id()))
		}
	}
	if c.Cz2 {
		sp := d.SmallPlus
		if sp == nil {
			return Doc{}, i18n.Errorf("the ZUS DRA cz. II of %s has no figures", d.Period)
		}
		doc.DRA2 = &dra2{ID: id(), I: dra2I{Identifier: c.Cz2Identifier, Year: sp.Year + 1}, II: p,
			III: dra2III{Revenue: amount(sp.Revenue), Base: amount(sp.Base), Income: amount(sp.Income)},
			IV:  dra2IV{Revenue: amount(sp.Revenue), Income: amount(sp.Income)}, V: filled{Day: day}}
	}
	return doc, nil
}

func validIdentifier(s string) bool {
	return len(s) == 2 && s >= "01" && s <= "39" && s[0] >= '0' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9'
}

// buildDRA is the ZUS DRA of the model
func buildDRA(d books.ZUSDRAModel, number string, p payer, day string, id int) *dra {
	ins, bud := d.Insured, books.ZUSDRAContributions{}
	if h := d.Holiday; h != nil {
		bud = h.Exempt
	}
	insPR, budPR := sum(ins.Pension, ins.Disability), sum(bud.Pension, bud.Disability)
	insSA, budSA := sum(ins.Sickness, ins.Accident), sum(bud.Sickness, bud.Accident)
	iv := draIV{
		P1: amount(sum(ins.Pension, bud.Pension)), P2: amount(sum(ins.Disability, bud.Disability)), P3: amount(sum(insPR, budPR)),
		P19: amount(sum(ins.Sickness, bud.Sickness)), P20: amount(sum(ins.Accident, bud.Accident)), P21: amount(sum(insSA, budSA)),
		P37: amount(sum(insPR, insSA)),
	}
	if !insPR.IsZero() {
		iv.P4, iv.P5, iv.P6 = some(ins.Pension), some(ins.Disability), amount(insPR)
	}
	if !budPR.IsZero() {
		iv.P10, iv.P11, iv.P12 = some(bud.Pension), some(bud.Disability), amount(budPR)
	}
	if !insSA.IsZero() {
		iv.P22, iv.P23, iv.P24 = some(ins.Sickness), some(ins.Accident), amount(insSA)
	}
	if !budSA.IsZero() {
		iv.P28, iv.P29, iv.P30 = some(bud.Sickness), some(bud.Accident), amount(budSA)
	}

	out := &dra{ID: id,
		I:    draI{Deadline: deadlineCode, Identifier: identifier{Number: number, Month: d.Period.String()}},
		II:   p,
		III:  draIII{Insured: "1"},
		IV:   iv,
		VI:   draVI{Insured: amount(d.Health), Payable: amount(d.Health), ToPay: amount(d.Health)},
		IX:   draIX{ToPay: amount(d.Due())},
		XIII: filled{Day: day},
	}
	if !d.AccidentBase.IsZero() {
		out.III.AccidentRate = d.AccidentRate.Shift(2).StringFixed(2)
	}
	if !d.LabourFund.IsZero() {
		out.VII = &draVII{LabourFund: amount(d.LabourFund), ToPay: amount(d.LabourFund)}
	}
	if d.Holiday == nil {
		// the RCAs carry these in a holiday month
		out.X = &draX{Code: title(d.Code), SocialBase: some(d.SocialBase), SicknessBase: some(d.SicknessBase),
			AccidentBase: some(d.AccidentBase), HealthBase: amount(d.HealthBase)}
		out.XI = tax(d)
		out.XII = settle(d.Settlement)
	}
	return out
}

func tax(d books.ZUSDRAModel) *taxation {
	t := &taxation{Ryczalt: "true", Base: amount(d.Taxation.Base), Contribution: amount(d.Taxation.Contribution)}
	if d.Taxation.PreviousYear {
		t.PreviousYear, t.PrevRevenue = "true", amount(d.Taxation.Revenue)
	} else {
		t.Revenue = amount(d.Taxation.Revenue)
	}
	return t
}

// settle is a rozliczenie roczne: the difference to pay or to refund, and
// one total of the two
func settle(s *books.ZUSDRASettlement) *settlement {
	if s == nil {
		return nil
	}
	out := &settlement{Year: s.Year, Ryczalt: "true", Revenue: amount(s.Revenue), AnnualBase: amount(s.AnnualBase),
		Annual: amount(s.Annual), Declared: amount(s.Declared)}
	if s.Refund.IsPositive() {
		out.Refund, out.TotalRefund = amount(s.Refund), amount(s.Refund)
	} else {
		out.TopUp, out.TotalTopUp = amount(s.TopUp), amount(s.TopUp)
	}
	return out
}

func insuredPerson(p payer) rcaA {
	return rcaA{Surname: p.Surname, FirstName: p.FirstName, Type: "P", Identifier: p.PESEL}
}

// holidayRCA is the RCA under the holiday code: the bases and the social
// contributions the state budget pays
func holidayRCA(d books.ZUSDRAModel, number string, p payer, day string, id int) rca {
	h := d.Holiday
	b := rcaB{Code: title(h.Code), SocialBase: amount(d.SocialBase), AccidentBase: amount(d.SocialBase),
		BudgetPension: amount(h.Exempt.Pension), BudgetDisability: amount(h.Exempt.Disability),
		BudgetSickness: some(h.Exempt.Sickness), BudgetAccident: amount(h.Exempt.Accident),
		Total: amount(h.Exempt.Total())}
	if h.Exempt.Sickness.IsPositive() {
		b.SicknessBase = amount(d.SicknessBase)
	}
	return rca{ID: id, I: rcaI{Identifier: identifier{Number: number, Month: d.Period.String()}}, II: p,
		III: rcaIII{Block: 1, A: insuredPerson(p), B: b}, IV: filled{Day: day}}
}

// ordinaryRCA is the RCA under the status's own code: the health
// contribution, the taxation, a sickness contribution the decision leaves due,
// and an April holiday's settlement
func ordinaryRCA(d books.ZUSDRAModel, number string, p payer, day string, id int) rca {
	b := rcaB{Code: title(d.Code), Total: amount(d.Insured.Total())}
	if d.Insured.Sickness.IsPositive() {
		b.SicknessBase, b.InsuredSickness = amount(d.SicknessBase), amount(d.Insured.Sickness)
	}
	return rca{ID: id, I: rcaI{Identifier: identifier{Number: number, Month: d.Period.String()}}, II: p,
		III: rcaIII{Block: 1, A: insuredPerson(p), B: b, C: &rcaC{HealthBase: amount(d.HealthBase), Insured: amount(d.Health)},
			E: tax(d), F: settle(d.Settlement)}, IV: filled{Day: day}}
}

// cancelRCA cancels, in a korekta, the RCA a withdrawn holiday or another
// holiday code filed: the same code with zeroed amounts
func cancelRCA(d books.ZUSDRAModel, code, number string, p payer, day string, id int) rca {
	zero := amount(books.NewMoney(decimal.Zero))
	b := rcaB{Code: title(code), SocialBase: zero, SicknessBase: zero, AccidentBase: zero,
		BudgetPension: zero, BudgetDisability: zero, BudgetSickness: zero, BudgetAccident: zero, Total: zero}
	return rca{ID: id, I: rcaI{Identifier: identifier{Number: number, Month: d.Period.String()}}, II: p,
		III: rcaIII{Block: 1, A: insuredPerson(p), B: b}, IV: filled{Day: day}}
}

// Marshal writes the document with its XML declaration
func Marshal(d Doc) ([]byte, error) {
	out, err := xml.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

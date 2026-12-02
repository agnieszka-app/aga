// Package jpkv7m writes a month's JPK_V7M(3), the VAT ledger with the
// VAT-7(23) declaration, or JPK_V7K(3), the month's ledger with, in a
// quarter's third month, the quarter's VAT-7K(17) declaration, from the
// books' model of it (books.JPKV7MModel). The two structures differ only in
// their namespace, their form codes and the quarter the VAT-7K names
package jpkv7m

import (
	"encoding/xml"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/xsd"
	jpkv7k3schema "github.com/agnieszka-app/aga/schemas/jpk_v7k3"
	jpkv7m3schema "github.com/agnieszka-app/aga/schemas/jpk_v7m3"
)

// the namespaces of the document: JPK_V7M(3), JPK_V7K(3), and the CRD types
// its taxpayer fields come from
const (
	Namespace    = "http://crd.gov.pl/wzor/2025/12/19/14090/"
	NamespaceV7K = "http://crd.gov.pl/wzor/2025/12/19/14089/"
	NamespaceETD = "http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/09/13/eD/DefinicjeTypy/"
)

// Structure is the form of the file
type Structure int

const (
	// V7M is JPK_V7M(3): a month's ledger and declaration
	V7M Structure = iota
	// V7K is JPK_V7K(3): a month's ledger, and the quarter's declaration in
	// the quarter's third month
	V7K
)

// Name is the structure as aga records it, JPK_V7M(3) or JPK_V7K(3)
func (s Structure) Name() string {
	if s == V7K {
		return "JPK_V7K(3)"
	}
	return "JPK_V7M(3)"
}

// Form is the structure's name without its version, JPK_V7M or JPK_V7K
func (s Structure) Form() string {
	if s == V7K {
		return "JPK_V7K"
	}
	return "JPK_V7M"
}

// Schema returns the structure's official schema set
func (s Structure) Schema() xsd.Schema {
	if s == V7K {
		return SchemaV7K
	}
	return Schema
}

// codes are what a structure writes in the headers
type codes struct {
	namespace, system, declSystem, declForm string
	declVariant                             int
}

func (s Structure) codes() codes {
	if s == V7K {
		return codes{namespace: NamespaceV7K, system: "JPK_V7K (3)", declSystem: "VAT-7K (17)", declForm: "VAT-7K", declVariant: 17}
	}
	return codes{namespace: Namespace, system: "JPK_V7M (3)", declSystem: "VAT-7 (23)", declForm: "VAT-7", declVariant: 23}
}

// the purpose of a file (CelZlozenia)
const (
	// PurposeFirst is the month's file sent for the first time
	PurposeFirst = 1
	// PurposeCorrection replaces a file already sent: a korekta
	PurposeCorrection = 2
)

// Schema is the official JPK_V7M(3) schema set
var Schema = xsd.Schema{Name: "JPK_V7M(3)", FS: jpkv7m3schema.FS, Root: jpkv7m3schema.RootFile}

// SchemaV7K is the official JPK_V7K(3) schema set
var SchemaV7K = xsd.Schema{Name: "JPK_V7K(3)", FS: jpkv7k3schema.FS, Root: jpkv7k3schema.RootFile}

// Parts are the parts a file carries: both in a first file, only those it
// corrects in a korekta
type Parts = books.JPKV7MParts

// Header is what the file says about itself and the taxpayer
type Header struct {
	NIP      string
	Taxpayer books.JPKTaxpayer
	Purpose  int
	Created  time.Time
	// Structure is the file's form; the zero value is JPK_V7M(3)
	Structure Structure
}

// Doc is the JPK_V7M(3) document
type Doc struct {
	XMLName    xml.Name `xml:"JPK"`
	Xmlns      string   `xml:"xmlns,attr"`
	XmlnsETD   string   `xml:"xmlns:etd,attr"`
	Naglowek   naglowek
	Podmiot1   podmiot
	Deklaracja *deklaracja `xml:",omitempty"`
	Ewidencja  *ewidencja  `xml:",omitempty"`
}

type naglowek struct {
	KodFormularza      kodFormularza
	WariantFormularza  int
	DataWytworzeniaJPK string
	CelZlozenia        celZlozenia
	KodUrzedu          string
	Rok                int
	Miesiac            int
}

type kodFormularza struct {
	KodSystemowy string `xml:"kodSystemowy,attr"`
	WersjaSchemy string `xml:"wersjaSchemy,attr"`
	Value        string `xml:",chardata"`
}

type celZlozenia struct {
	Poz   string `xml:"poz,attr"`
	Value int    `xml:",chardata"`
}

type podmiot struct {
	Rola          string `xml:"rola,attr"`
	OsobaFizyczna osobaFizyczna
}

// osobaFizyczna takes its identity from the CRD types (etd), its contact
// fields from JPK_V7M
type osobaFizyczna struct {
	NIP           string `xml:"etd:NIP"`
	ImiePierwsze  string `xml:"etd:ImiePierwsze"`
	Nazwisko      string `xml:"etd:Nazwisko"`
	DataUrodzenia string `xml:"etd:DataUrodzenia"`
	Email         string `xml:"Email"`
	Telefon       string `xml:"Telefon,omitempty"`
}

type deklaracja struct {
	Naglowek           deklaracjaNaglowek
	PozycjeSzczegolowe pozycje
	Pouczenia          int
}

type deklaracjaNaglowek struct {
	KodFormularzaDekl     kodFormularzaDekl
	WariantFormularzaDekl int
	// Kwartal is the quarter a VAT-7K declares; VAT-7 has none
	Kwartal int `xml:",omitempty"`
}

type kodFormularzaDekl struct {
	KodSystemowy       string `xml:"kodSystemowy,attr"`
	KodPodatku         string `xml:"kodPodatku,attr"`
	RodzajZobowiazania string `xml:"rodzajZobowiazania,attr"`
	WersjaSchemy       string `xml:"wersjaSchemy,attr"`
	Value              string `xml:",chardata"`
}

// pozycje are the declaration positions aga fills, in the schema's order
type pozycje struct {
	P11  string `xml:"P_11,omitempty"`
	P12  string `xml:"P_12,omitempty"`
	P15  string `xml:"P_15,omitempty"`
	P16  string `xml:"P_16,omitempty"`
	P17  string `xml:"P_17,omitempty"`
	P18  string `xml:"P_18,omitempty"`
	P19  string `xml:"P_19,omitempty"`
	P20  string `xml:"P_20,omitempty"`
	P27  string `xml:"P_27,omitempty"`
	P28  string `xml:"P_28,omitempty"`
	P29  string `xml:"P_29,omitempty"`
	P30  string `xml:"P_30,omitempty"`
	P37  string `xml:"P_37,omitempty"`
	P38  string `xml:"P_38"`
	P39  string `xml:"P_39,omitempty"`
	P40  string `xml:"P_40,omitempty"`
	P41  string `xml:"P_41,omitempty"`
	P42  string `xml:"P_42,omitempty"`
	P43  string `xml:"P_43,omitempty"`
	P48  string `xml:"P_48,omitempty"`
	P51  string `xml:"P_51"`
	P53  string `xml:"P_53,omitempty"`
	P54  string `xml:"P_54,omitempty"`
	P560 string `xml:"P_560,omitempty"`
	P58  string `xml:"P_58,omitempty"`
	P62  string `xml:"P_62,omitempty"`
}

type ewidencja struct {
	SprzedazWiersz []sprzedazWiersz
	SprzedazCtrl   sprzedazCtrl
	ZakupWiersz    []zakupWiersz
	ZakupCtrl      zakupCtrl
}

// SprzedazWiersz with the fields aga fills, in the schema's order
type sprzedazWiersz struct {
	LpSprzedazy        int
	KodKrajuNadaniaTIN string `xml:",omitempty"`
	NrKontrahenta      string
	NazwaKontrahenta   string
	DowodSprzedazy     string
	DataWystawienia    string
	DataSprzedazy      string `xml:",omitempty"`
	NrKSeF             string `xml:",omitempty"`
	BFK                string `xml:",omitempty"`
	GTU01              string `xml:"GTU_01,omitempty"`
	GTU02              string `xml:"GTU_02,omitempty"`
	GTU03              string `xml:"GTU_03,omitempty"`
	GTU04              string `xml:"GTU_04,omitempty"`
	GTU05              string `xml:"GTU_05,omitempty"`
	GTU06              string `xml:"GTU_06,omitempty"`
	GTU07              string `xml:"GTU_07,omitempty"`
	GTU08              string `xml:"GTU_08,omitempty"`
	GTU09              string `xml:"GTU_09,omitempty"`
	GTU10              string `xml:"GTU_10,omitempty"`
	GTU11              string `xml:"GTU_11,omitempty"`
	GTU12              string `xml:"GTU_12,omitempty"`
	GTU13              string `xml:"GTU_13,omitempty"`
	K11                string `xml:"K_11,omitempty"`
	K12                string `xml:"K_12,omitempty"`
	K15                string `xml:"K_15,omitempty"`
	K16                string `xml:"K_16,omitempty"`
	K17                string `xml:"K_17,omitempty"`
	K18                string `xml:"K_18,omitempty"`
	K19                string `xml:"K_19,omitempty"`
	K20                string `xml:"K_20,omitempty"`
	K27                string `xml:"K_27,omitempty"`
	K28                string `xml:"K_28,omitempty"`
	K29                string `xml:"K_29,omitempty"`
	K30                string `xml:"K_30,omitempty"`
}

type sprzedazCtrl struct {
	LiczbaWierszySprzedazy int
	PodatekNalezny         string
}

// ZakupWiersz with the fields aga fills, in the schema's order
type zakupWiersz struct {
	LpZakupu           int
	KodKrajuNadaniaTIN string `xml:",omitempty"`
	NrDostawcy         string
	NazwaDostawcy      string
	DowodZakupu        string
	DataZakupu         string
	DataWplywu         string `xml:",omitempty"`
	NrKSeF             string `xml:",omitempty"`
	BFK                string `xml:",omitempty"`
	DokumentZakupu     string `xml:",omitempty"`
	K40                string `xml:"K_40,omitempty"`
	K41                string `xml:"K_41,omitempty"`
	K42                string `xml:"K_42,omitempty"`
	K43                string `xml:"K_43,omitempty"`
}

type zakupCtrl struct {
	LiczbaWierszyZakupow int
	PodatekNaliczony     string
}

// Build makes the document of a month's model with the header, carrying the
// parts asked for
func Build(model books.JPKV7MModel, h Header, parts Parts) (Doc, error) {
	if !parts.Declaration && !parts.Ledger {
		return Doc{}, i18n.Errorf("a %s file carries the declaration, the ledger or both", h.Structure.Form())
	}
	if h.Structure == V7K && parts.Declaration && !model.Period.IsQuarterEnd() {
		return Doc{}, i18n.Errorf("a JPK_V7K carries the declaration only in a quarter's third month; the file of %s is the ledger only", model.Period)
	}
	c := h.Structure.codes()
	d := Doc{
		Xmlns: c.namespace, XmlnsETD: NamespaceETD,
		Naglowek: naglowek{
			KodFormularza:      kodFormularza{KodSystemowy: c.system, WersjaSchemy: "1-0E", Value: "JPK_VAT"},
			WariantFormularza:  3,
			DataWytworzeniaJPK: h.Created.UTC().Format("2006-01-02T15:04:05Z"),
			CelZlozenia:        celZlozenia{Poz: "P_7", Value: h.Purpose},
			KodUrzedu:          h.Taxpayer.TaxOfficeCode,
			Rok:                model.Period.Year(),
			Miesiac:            int(model.Period.FirstDay().Time().Month()),
		},
		Podmiot1: podmiot{Rola: "Podatnik", OsobaFizyczna: osobaFizyczna{
			NIP: h.NIP, ImiePierwsze: strings.TrimSpace(h.Taxpayer.FirstName), Nazwisko: strings.TrimSpace(h.Taxpayer.Surname),
			Email: strings.TrimSpace(h.Taxpayer.Email), Telefon: strings.TrimSpace(h.Taxpayer.Phone),
		}},
	}
	if b := h.Taxpayer.BirthDate; b != nil {
		d.Podmiot1.OsobaFizyczna.DataUrodzenia = b.String()
	}
	if parts.Declaration {
		p, err := positions(model.Declaration)
		if err != nil {
			return Doc{}, err
		}
		d.Deklaracja = &deklaracja{
			Naglowek: deklaracjaNaglowek{
				KodFormularzaDekl:     kodFormularzaDekl{KodSystemowy: c.declSystem, KodPodatku: "VAT", RodzajZobowiazania: "Z", WersjaSchemy: "1-0E", Value: c.declForm},
				WariantFormularzaDekl: c.declVariant,
			},
			PozycjeSzczegolowe: p,
			Pouczenia:          1,
		}
		if h.Structure == V7K {
			d.Deklaracja.Naglowek.Kwartal = model.Period.Quarter()
		}
	}
	if parts.Ledger {
		d.Ewidencja = ledger(model.Ledger)
	}
	return d, nil
}

// positions fills the declaration: P_38 and P_51 always, the other positions
// when not zero, and both positions of a pair the schema keeps together
func positions(dec books.JPKV7MDeclaration) (pozycje, error) {
	whole := func(w books.WholePLN) string { return w.StringFixed(0) }
	opt := func(w books.WholePLN) string {
		if w.IsZero() {
			return ""
		}
		return whole(w)
	}
	pair := func(a, b books.WholePLN) (string, string) {
		if a.IsZero() && b.IsZero() {
			return "", ""
		}
		return whole(a), whole(b)
	}
	p := pozycje{P11: opt(dec.P11), P12: opt(dec.P12), P37: opt(dec.P37), P38: whole(dec.P38), P39: opt(dec.P39),
		P48: opt(dec.P48), P51: whole(dec.P51), P53: opt(dec.P53), P62: opt(dec.P62)}
	p.P15, p.P16 = pair(dec.P15, dec.P16)
	p.P17, p.P18 = pair(dec.P17, dec.P18)
	p.P19, p.P20 = pair(dec.P19, dec.P20)
	p.P27, p.P28 = pair(dec.P27, dec.P28)
	p.P29, p.P30 = pair(dec.P29, dec.P30)
	p.P40, p.P41 = pair(dec.P40, dec.P41)
	p.P42, p.P43 = pair(dec.P42, dec.P43)
	if dec.P54.IsPositive() {
		p.P54 = whole(dec.P54)
		switch dec.RefundDays {
		case 40:
			p.P560 = "1"
		case 180:
			p.P58 = "1"
		default:
			return pozycje{}, i18n.Errorf("a refund term of %d days has no field in JPK_V7M(3), which has 40 days (P_560) or 180 days (P_58)", dec.RefundDays)
		}
	}
	return p, nil
}

func ledger(l books.JPKV7MLedger) *ewidencja {
	cents := func(m books.Money) string {
		if m.IsZero() {
			return ""
		}
		return m.StringFixed(2)
	}
	pair := func(a, b books.Money) (string, string) {
		if a.IsZero() && b.IsZero() {
			return "", ""
		}
		return a.StringFixed(2), b.StringFixed(2)
	}
	e := &ewidencja{}
	for i, s := range l.Sales {
		row := sprzedazWiersz{LpSprzedazy: i + 1, KodKrajuNadaniaTIN: s.CountryCode, NrKontrahenta: s.TaxID, NazwaKontrahenta: orNone(s.Name),
			DowodSprzedazy: s.Document, DataWystawienia: s.IssueDate.String(), NrKSeF: s.KSeFNumber, K11: cents(s.K11), K12: cents(s.K12)}
		if !s.SaleDate.IsZero() {
			row.DataSprzedazy = s.SaleDate.String()
		}
		if s.KSeFNumber == "" && s.Marker == books.MarkerOutsideKSeF {
			row.BFK = "1"
		}
		for _, code := range s.GTU {
			setGTU(&row, code)
		}
		row.K15, row.K16 = pair(s.K15, s.K16)
		row.K17, row.K18 = pair(s.K17, s.K18)
		row.K19, row.K20 = pair(s.K19, s.K20)
		row.K27, row.K28 = pair(s.K27, s.K28)
		row.K29, row.K30 = pair(s.K29, s.K30)
		e.SprzedazWiersz = append(e.SprzedazWiersz, row)
	}
	e.SprzedazCtrl = sprzedazCtrl{LiczbaWierszySprzedazy: len(l.Sales), PodatekNalezny: l.SalesVAT.StringFixed(2)}
	for i, p := range l.Purchases {
		row := zakupWiersz{LpZakupu: i + 1, KodKrajuNadaniaTIN: p.CountryCode, NrDostawcy: p.TaxID, NazwaDostawcy: orNone(p.Name),
			DowodZakupu: p.Document, DataZakupu: p.PurchaseDate.String(), NrKSeF: p.KSeFNumber, DokumentZakupu: p.DocumentType}
		if !p.ReceivedDate.IsZero() {
			row.DataWplywu = p.ReceivedDate.String()
		}
		if p.KSeFNumber == "" && p.Marker == books.MarkerOutsideKSeF {
			row.BFK = "1"
		}
		row.K40, row.K41 = pair(p.K40, p.K41)
		row.K42, row.K43 = pair(p.K42, p.K43)
		e.ZakupWiersz = append(e.ZakupWiersz, row)
	}
	e.ZakupCtrl = zakupCtrl{LiczbaWierszyZakupow: len(l.Purchases), PodatekNaliczony: l.PurchaseVAT.StringFixed(2)}
	return e
}

func orNone(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return books.JPKNone
	}
	return s
}

// setGTU marks a sales row with a GTU code (GTU_01 to GTU_13, checked when
// the settings were read)
func setGTU(row *sprzedazWiersz, code string) {
	n, _ := strconv.Atoi(strings.TrimPrefix(code, "GTU_"))
	fields := []*string{&row.GTU01, &row.GTU02, &row.GTU03, &row.GTU04, &row.GTU05, &row.GTU06, &row.GTU07,
		&row.GTU08, &row.GTU09, &row.GTU10, &row.GTU11, &row.GTU12, &row.GTU13}
	if n >= 1 && n <= len(fields) {
		*fields[n-1] = "1"
	}
}

// Marshal writes the document with its XML declaration
func Marshal(d Doc) ([]byte, error) {
	out, err := xml.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

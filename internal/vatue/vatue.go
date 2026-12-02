// Package vatue writes a month's VAT-UE(5), the summary information on
// services to EU buyers (part E), and its correction VAT-UEK(5), from the
// books' model of it (books.VATUEModel, books.VATUEEntry)
package vatue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/xsd"
	vatue5schema "github.com/agnieszka-app/aga/schemas/vat_ue5"
)

// the namespaces of the documents: VAT-UE(5), VAT-UEK(5), and the CRD types
// their taxpayer fields come from
const (
	NamespaceVATUE  = "http://crd.gov.pl/wzor/2021/01/12/10293/"
	NamespaceVATUEK = "http://crd.gov.pl/wzor/2021/01/26/10316/"
	NamespaceETD    = "http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2020/03/11/eD/DefinicjeTypy/"
)

// the official schemas
var (
	SchemaVATUE  = xsd.Schema{Name: "VAT-UE(5)", FS: vatue5schema.FS, Root: vatue5schema.VATUE}
	SchemaVATUEK = xsd.Schema{Name: "VAT-UEK(5)", FS: vatue5schema.FS, Root: vatue5schema.VATUEK}
)

// Header is the taxpayer a file names
type Header struct {
	NIP      string
	Taxpayer books.JPKTaxpayer
}

// Digest is the SHA-256 of what the header writes: a candidate written with
// another name or tax office differs
func (h Header) Digest() string {
	p := h.person()
	data, err := json.Marshal([]string{p.NIP, p.ImiePierwsze, p.Nazwisko, p.DataUrodzenia, strings.TrimSpace(h.Taxpayer.TaxOfficeCode)})
	if err != nil {
		panic(err) // strings always marshal
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (h Header) person() osobaFizyczna {
	p := osobaFizyczna{NIP: h.NIP, ImiePierwsze: strings.TrimSpace(h.Taxpayer.FirstName), Nazwisko: strings.TrimSpace(h.Taxpayer.Surname)}
	if b := h.Taxpayer.BirthDate; b != nil {
		p.DataUrodzenia = b.String()
	}
	return p
}

// Doc is a VAT-UE(5) or VAT-UEK(5) document: the two share their layout and
// differ in the form code and the fields of a Grupa3
type Doc struct {
	XMLName            xml.Name `xml:"Deklaracja"`
	Xmlns              string   `xml:"xmlns,attr"`
	XmlnsETD           string   `xml:"xmlns:etd,attr"`
	Naglowek           naglowek
	Podmiot1           podmiot
	PozycjeSzczegolowe pozycje
	Pouczenie          int
}

type naglowek struct {
	KodFormularza     kodFormularza
	WariantFormularza int
	Rok               int
	Miesiac           int
	CelZlozenia       int
	KodUrzedu         string
}

type kodFormularza struct {
	KodSystemowy string `xml:"kodSystemowy,attr"`
	WersjaSchemy string `xml:"wersjaSchemy,attr"`
	Value        string `xml:",chardata"`
}

type podmiot struct {
	Rola          string        `xml:"rola,attr"`
	OsobaFizyczna osobaFizyczna `xml:"etd:OsobaFizyczna"`
}

type osobaFizyczna struct {
	NIP           string `xml:"etd:NIP"`
	ImiePierwsze  string `xml:"etd:ImiePierwsze"`
	Nazwisko      string `xml:"etd:Nazwisko"`
	DataUrodzenia string `xml:"etd:DataUrodzenia"`
}

type pozycje struct {
	Grupa3 []grupa3
}

// grupa3 is a row of part E: P_Ua to P_Uc in a VAT-UE; BYŁO (P_UB*) and
// JEST (P_UJ*), each optional, in a VAT-UEK
type grupa3 struct {
	PUa  string `xml:"P_Ua,omitempty"`
	PUb  string `xml:"P_Ub,omitempty"`
	PUc  string `xml:"P_Uc,omitempty"`
	PUBa string `xml:"P_UBa,omitempty"`
	PUBb string `xml:"P_UBb,omitempty"`
	PUBc string `xml:"P_UBc,omitempty"`
	PUJa string `xml:"P_UJa,omitempty"`
	PUJb string `xml:"P_UJb,omitempty"`
	PUJc string `xml:"P_UJc,omitempty"`
}

// newDoc is the document of month m with the header, without rows
func newDoc(m books.Month, h Header, namespace, system, version, form string) (Doc, error) {
	if err := h.Taxpayer.Check(true); err != nil {
		return Doc{}, err
	}
	return Doc{
		Xmlns: namespace, XmlnsETD: NamespaceETD,
		Naglowek: naglowek{
			KodFormularza:     kodFormularza{KodSystemowy: system, WersjaSchemy: version, Value: form},
			WariantFormularza: 5,
			Rok:               m.Year(),
			Miesiac:           int(m.FirstDay().Time().Month()),
			CelZlozenia:       1,
			KodUrzedu:         strings.TrimSpace(h.Taxpayer.TaxOfficeCode),
		},
		Podmiot1:  podmiot{Rola: "Podatnik", OsobaFizyczna: h.person()},
		Pouczenie: 1,
	}, nil
}

// Build makes the VAT-UE of a month's model: one Grupa3 per row
func Build(model books.VATUEModel, h Header) (Doc, error) {
	if len(model.Rows) == 0 {
		return Doc{}, i18n.Errorf("the VAT-UE of %s would list no buyer", model.Period)
	}
	d, err := newDoc(model.Period, h, NamespaceVATUE, "VAT-UE (5)", "2-0E", books.FormVATUE)
	if err != nil {
		return Doc{}, err
	}
	for _, r := range model.Rows {
		d.PozycjeSzczegolowe.Grupa3 = append(d.PozycjeSzczegolowe.Grupa3, grupa3{PUa: r.Country, PUb: r.VATID, PUc: r.Amount.StringFixed(0)})
	}
	return d, nil
}

// BuildCorrection makes the VAT-UEK of month m: one Grupa3 per entry, with
// the row as filed (BYŁO), as it is now (JEST), or both
func BuildCorrection(m books.Month, entries []books.VATUEEntry, h Header) (Doc, error) {
	if len(entries) == 0 {
		return Doc{}, i18n.Errorf("the VAT-UEK of %s would correct nothing", m)
	}
	d, err := newDoc(m, h, NamespaceVATUEK, "VATUEK (5)", "2-1E", books.FormVATUEK)
	if err != nil {
		return Doc{}, err
	}
	for _, e := range entries {
		var g grupa3
		if b := e.Before; b != nil {
			g.PUBa, g.PUBb, g.PUBc = b.Country, b.VATID, b.Amount.StringFixed(0)
		}
		if a := e.After; a != nil {
			g.PUJa, g.PUJb, g.PUJc = a.Country, a.VATID, a.Amount.StringFixed(0)
		}
		d.PozycjeSzczegolowe.Grupa3 = append(d.PozycjeSzczegolowe.Grupa3, g)
	}
	return d, nil
}

// Marshal writes the document with its XML declaration
func Marshal(d Doc) ([]byte, error) {
	out, err := xml.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

// Package vat9m writes a month's VAT-9M(11), the VAT declaration of a
// taxpayer exempt from VAT who imports services (art. 99 ust. 9), from the
// books' figures of it (books.VAT9MMonth)
package vat9m

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/xsd"
	vat9m11schema "github.com/agnieszka-app/aga/schemas/vat_9m11"
)

// the namespaces of the document: VAT-9M(11), and the CRD types its taxpayer
// fields come from
const (
	Namespace    = "http://crd.gov.pl/wzor/2025/02/26/13697/"
	NamespaceETD = "http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/09/13/eD/DefinicjeTypy/"
)

// Schema is the official schema
var Schema = xsd.Schema{Name: "VAT-9M(11)", FS: vat9m11schema.FS, Root: vat9m11schema.VAT9M}

// the purposes of a declaration (CelZlozenia, P_7): the first for its month,
// or its korekta
const (
	PurposeFirst   = 1
	PurposeKorekta = 2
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

// Doc is a VAT-9M(11) document
type Doc struct {
	XMLName            xml.Name `xml:"Deklaracja"`
	Xmlns              string   `xml:"xmlns,attr"`
	XmlnsETD           string   `xml:"xmlns:etd,attr"`
	Naglowek           naglowek
	Podmiot1           podmiot
	PozycjeSzczegolowe pozycje
	Pouczenia          int
}

type naglowek struct {
	KodFormularza     kodFormularza
	WariantFormularza int
	CelZlozenia       celZlozenia
	Rok               int
	Miesiac           int
	KodUrzedu         string
}

type kodFormularza struct {
	KodSystemowy       string `xml:"kodSystemowy,attr"`
	KodPodatku         string `xml:"kodPodatku,attr"`
	RodzajZobowiazania string `xml:"rodzajZobowiazania,attr"`
	WersjaSchemy       string `xml:"wersjaSchemy,attr"`
	Value              string `xml:",chardata"`
}

type celZlozenia struct {
	Poz   string `xml:"poz,attr"`
	Value int    `xml:",chardata"`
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

// pozycje are P_10 to P_18 in whole PLN: every pair is written, P_14 to P_17
// at 0, and nothing after P_18 (no P_19, no contact fields, no date, so the
// same figures always give the same bytes)
type pozycje struct {
	P10 string `xml:"P_10"`
	P11 string `xml:"P_11"`
	P12 string `xml:"P_12"`
	P13 string `xml:"P_13"`
	P14 string `xml:"P_14"`
	P15 string `xml:"P_15"`
	P16 string `xml:"P_16"`
	P17 string `xml:"P_17"`
	P18 string `xml:"P_18"`
}

// Build makes month m's VAT-9M with figures v as purpose: the first
// declaration of the month, or its korekta (figures at zero for a korekta to
// zero)
func Build(m books.Month, v books.VAT9MMonth, h Header, purpose int) (Doc, error) {
	if purpose != PurposeFirst && purpose != PurposeKorekta {
		return Doc{}, i18n.Errorf("a VAT-9M is filed first (1) or as a korekta (2), not %d", purpose)
	}
	if err := h.Taxpayer.Check(true); err != nil {
		return Doc{}, err
	}
	return Doc{
		Xmlns: Namespace, XmlnsETD: NamespaceETD,
		Naglowek: naglowek{
			KodFormularza:     kodFormularza{KodSystemowy: "VAT-9M (11)", KodPodatku: "VAT", RodzajZobowiazania: "Z", WersjaSchemy: "1-0E", Value: "VAT-9M"},
			WariantFormularza: 11,
			CelZlozenia:       celZlozenia{Poz: "P_7", Value: purpose},
			Rok:               m.Year(),
			Miesiac:           int(m.FirstDay().Time().Month()),
			KodUrzedu:         strings.TrimSpace(h.Taxpayer.TaxOfficeCode),
		},
		Podmiot1: podmiot{Rola: "Podatnik", OsobaFizyczna: h.person()},
		PozycjeSzczegolowe: pozycje{
			P10: v.P10.StringFixed(0), P11: v.P11.StringFixed(0), P12: v.P12.StringFixed(0), P13: v.P13.StringFixed(0),
			P14: "0", P15: "0", P16: "0", P17: "0", P18: v.P18.StringFixed(0),
		},
		Pouczenia: 1,
	}, nil
}

// Marshal writes the document with its XML declaration
func Marshal(d Doc) ([]byte, error) {
	out, err := xml.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

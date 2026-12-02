// Package jpkewp writes the revenue register of a year as JPK_EWP(4), the
// XML file a ryczałt taxpayer sends once a year with PIT-28
package jpkewp

import (
	"encoding/xml"
	"time"

	"github.com/shopspring/decimal"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/xsd"
	jpkewp4schema "github.com/agnieszka-app/aga/schemas/jpk_ewp4"
)

// the namespaces of the document: JPK_EWP(4) and the CRD types its taxpayer
// fields come from
const (
	Namespace    = "http://jpk.mf.gov.pl/wzor/2024/10/30/10301/"
	NamespaceETD = "http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/"
)

// the purpose of a file (CelZlozenia)
const (
	// PurposeFirst is the year's file sent for the first time
	PurposeFirst = 1
	// PurposeCorrection replaces a file already sent
	PurposeCorrection = 2
)

// Schema is the official JPK_EWP(4) schema set
var Schema = xsd.Schema{Name: "JPK_EWP(4)", FS: jpkewp4schema.FS, Root: jpkewp4schema.RootFile}

// Header is what the file says about itself and the taxpayer
type Header struct {
	Year     int
	NIP      string
	Taxpayer books.JPKTaxpayer
	Purpose  int
	Created  time.Time
}

// Doc is the JPK_EWP(4) document
type Doc struct {
	XMLName  xml.Name `xml:"JPK"`
	Xmlns    string   `xml:"xmlns,attr"`
	XmlnsETD string   `xml:"xmlns:etd,attr"`
	Naglowek naglowek
	Podmiot1 podmiot
	Rows     []Row `xml:"EWPWiersz"`
	Ctrl     ctrl  `xml:"EWPCtrl"`
}

type naglowek struct {
	KodFormularza      kodFormularza
	WariantFormularza  int
	CelZlozenia        int
	DataWytworzeniaJPK string
	DataOd             string
	DataDo             string
	KodUrzedu          string
}

type kodFormularza struct {
	KodSystemowy string `xml:"kodSystemowy,attr"`
	WersjaSchemy string `xml:"wersjaSchemy,attr"`
	Value        string `xml:",chardata"`
}

type podmiot struct {
	Rola          string `xml:"rola,attr"`
	OsobaFizyczna osobaFizyczna
}

// osobaFizyczna takes its identity from the CRD types (etd), its contact
// fields from JPK_EWP
type osobaFizyczna struct {
	NIP           string `xml:"etd:NIP"`
	ImiePierwsze  string `xml:"etd:ImiePierwsze"`
	Nazwisko      string `xml:"etd:Nazwisko"`
	DataUrodzenia string `xml:"etd:DataUrodzenia"`
	Email         string `xml:"Email,omitempty"`
	Telefon       string `xml:"Telefon,omitempty"`
}

// Row is one EWPWiersz: a register line at one rate
type Row struct {
	K1  int    `xml:"K_1"`
	K2  string `xml:"K_2"`
	K3  string `xml:"K_3"`
	K4  string `xml:"K_4"`
	K5  string `xml:"K_5,omitempty"`
	K6  string `xml:"K_6,omitempty"`
	K7  string `xml:"K_7,omitempty"`
	K8  string `xml:"K_8"`
	K9  string `xml:"K_9"`
	K10 string `xml:"K_10,omitempty"`
}

type ctrl struct {
	LiczbaWierszy  int
	SumaPrzychodow string
}

// Build makes the document of a year's rows (books.EWPRows) with the header
// and the control totals
func Build(rows []books.EWPRow, h Header) (Doc, error) {
	d := Doc{
		Xmlns: Namespace, XmlnsETD: NamespaceETD,
		Naglowek: naglowek{
			KodFormularza:      kodFormularza{KodSystemowy: "JPK_EWP (4)", WersjaSchemy: "1-0", Value: "JPK_EWP"},
			WariantFormularza:  4,
			CelZlozenia:        h.Purpose,
			DataWytworzeniaJPK: h.Created.Format("2006-01-02T15:04:05"),
			DataOd:             books.NewDate(h.Year, time.January, 1).String(),
			DataDo:             books.NewDate(h.Year, time.December, 31).String(),
			KodUrzedu:          h.Taxpayer.TaxOfficeCode,
		},
		Podmiot1: podmiot{Rola: "Podatnik", OsobaFizyczna: osobaFizyczna{
			NIP: h.NIP, ImiePierwsze: h.Taxpayer.FirstName, Nazwisko: h.Taxpayer.Surname,
			Email: h.Taxpayer.Email, Telefon: h.Taxpayer.Phone,
		}},
	}
	if b := h.Taxpayer.BirthDate; b != nil {
		d.Podmiot1.OsobaFizyczna.DataUrodzenia = b.String()
	}
	sum := decimal.Zero
	for _, r := range rows {
		amount, err := decimal.NewFromString(r.K8)
		if err != nil {
			return Doc{}, i18n.Errorf("register line %d (%s): amount %q: %w", r.K1, r.K4, r.K8, err)
		}
		sum = sum.Add(amount)
		d.Rows = append(d.Rows, Row{K1: r.K1, K2: r.K2, K3: r.K3, K4: r.K4, K5: r.K5, K6: r.K6, K7: r.K7, K8: r.K8, K9: r.K9, K10: r.K10})
	}
	d.Ctrl = ctrl{LiczbaWierszy: len(d.Rows), SumaPrzychodow: books.NewMoney(sum).StringFixed(2)}
	return d, nil
}

// ParseRows reads the rows back from a stored JPK_EWP file, each with the
// month of its revenue date
func ParseRows(data []byte) ([]books.EWPRow, error) {
	var d struct {
		Rows []Row `xml:"EWPWiersz"`
	}
	if err := xml.Unmarshal(data, &d); err != nil {
		return nil, i18n.Errorf("read the JPK_EWP file: %w", err)
	}
	rows := make([]books.EWPRow, 0, len(d.Rows))
	for _, r := range d.Rows {
		revenue, err := books.ParseDate(r.K3)
		if err != nil {
			return nil, i18n.Errorf("read the JPK_EWP file: %w", err)
		}
		rows = append(rows, books.EWPRow{Month: revenue.Month(), K1: r.K1, K2: r.K2, K3: r.K3, K4: r.K4, K5: r.K5, K6: r.K6, K7: r.K7, K8: r.K8, K9: r.K9, K10: r.K10})
	}
	return rows, nil
}

// Marshal writes the document with its XML declaration
func Marshal(d Doc) ([]byte, error) {
	out, err := xml.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

package fa3

import "encoding/xml"

// Namespace is the target namespace of the FA(3) schema
const Namespace = "http://crd.gov.pl/wzor/2025/06/25/13775/"

// form identification written in Naglowek
const (
	formCode    = "FA"
	formSystem  = "FA (3)"
	formVersion = "1-0E"
	formVariant = 3
)

// values aga writes for the subset (see doc.go)
const (
	yes         = 1
	no          = 2
	invoiceType = "VAT"
	// correctionType is RodzajFaktury of a correction invoice
	correctionType = "KOR"
	// rateNotTaxed and rateNPI are P_12 of an np II and an np I line
	rateNotTaxed = "np II"
	rateNPI      = "np I"
	// rateExempt is P_12 of a line exempt under art. 113
	rateExempt = "zw"
	// paymentTransfer is FormaPlatnosci 6, przelew
	paymentTransfer = 6
)

// the structs below write the subset in the schema's element order; field
// order is significant

type xFaktura struct {
	XMLName  xml.Name  `xml:"Faktura"`
	Xmlns    string    `xml:"xmlns,attr"`
	Naglowek xNaglowek `xml:"Naglowek"`
	Podmiot1 xPodmiot1 `xml:"Podmiot1"`
	Podmiot2 xPodmiot2 `xml:"Podmiot2"`
	Fa       xFa       `xml:"Fa"`
}

type xKodFormularza struct {
	KodSystemowy string `xml:"kodSystemowy,attr"`
	WersjaSchemy string `xml:"wersjaSchemy,attr"`
	Value        string `xml:",chardata"`
}

type xNaglowek struct {
	KodFormularza     xKodFormularza `xml:"KodFormularza"`
	WariantFormularza int            `xml:"WariantFormularza"`
	DataWytworzeniaFa string         `xml:"DataWytworzeniaFa"`
	SystemInfo        string         `xml:"SystemInfo,omitempty"`
}

type xAdres struct {
	KodKraju string `xml:"KodKraju"`
	AdresL1  string `xml:"AdresL1"`
	AdresL2  string `xml:"AdresL2,omitempty"`
}

type xDane1 struct {
	NIP   string `xml:"NIP"`
	Nazwa string `xml:"Nazwa"`
}

type xPodmiot1 struct {
	PrefiksPodatnika    string    `xml:"PrefiksPodatnika"`
	DaneIdentyfikacyjne xDane1    `xml:"DaneIdentyfikacyjne"`
	Adres               xAdres    `xml:"Adres"`
	DaneKontaktowe      *xKontakt `xml:"DaneKontaktowe,omitempty"`
}

type xKontakt struct {
	Email   string `xml:"Email,omitempty"`
	Telefon string `xml:"Telefon,omitempty"`
}

// xDane2 identifies the buyer: by its NIP, a Polish buyer; by KodUE and
// NrVatUE, one in another EU country
// xDane2 identifies the buyer by one of: its NIP, its EU VAT ID (KodUE and
// NrVatUE), another tax ID (KodKraju and NrID), or none (BrakID)
type xDane2 struct {
	NIP      string `xml:"NIP,omitempty"`
	KodUE    string `xml:"KodUE,omitempty"`
	NrVatUE  string `xml:"NrVatUE,omitempty"`
	KodKraju string `xml:"KodKraju,omitempty"`
	NrID     string `xml:"NrID,omitempty"`
	BrakID   int    `xml:"BrakID,omitempty"`
	Nazwa    string `xml:"Nazwa"`
}

type xPodmiot2 struct {
	DaneIdentyfikacyjne xDane2 `xml:"DaneIdentyfikacyjne"`
	Adres               xAdres `xml:"Adres"`
	JST                 int    `xml:"JST"`
	GV                  int    `xml:"GV"`
}

type xOkresFa struct {
	Od string `xml:"P_6_Od"`
	Do string `xml:"P_6_Do"`
}

type xAdnotacje struct {
	P16  int `xml:"P_16"`
	P17  int `xml:"P_17"`
	P18  int `xml:"P_18"`
	P18A int `xml:"P_18A"`
	// Zwolnienie is P_19N on a taxed or np invoice, P_19 with the provision
	// (P_19A) on one exempt under art. 113
	Zwolnienie xZwolnienie `xml:"Zwolnienie"`
	P22N       int         `xml:"NoweSrodkiTransportu>P_22N"`
	P23        int         `xml:"P_23"`
	PMarzyN    int         `xml:"PMarzy>P_PMarzyN"`
}

// xZwolnienie is the exemption annotation: P_19 1 and P_19A for an exempt
// sale, else P_19N 1
type xZwolnienie struct {
	P19  int    `xml:"P_19,omitempty"`
	P19A string `xml:"P_19A,omitempty"`
	P19N int    `xml:"P_19N,omitempty"`
}

type xFaWiersz struct {
	NrWierszaFa int    `xml:"NrWierszaFa"`
	P7          string `xml:"P_7"`
	P8A         string `xml:"P_8A,omitempty"`
	P8B         string `xml:"P_8B"`
	P9A         string `xml:"P_9A"`
	P11         string `xml:"P_11"`
	P12         string `xml:"P_12"`
	// P12Zal15 1 marks a service of annex 15 to the VAT act
	P12Zal15 int `xml:"P_12_Zal_15,omitempty"`
	// KursWaluty is the rate a Polish invoice in another currency converts
	// its VAT at, the same on every line
	KursWaluty string `xml:"KursWaluty,omitempty"`
	// StanPrzed 1 marks the row before a correction
	StanPrzed int `xml:"StanPrzed,omitempty"`
}

// xDaneFaKorygowanej names the invoice a correction corrects, by its KSeF
// number (NrKSeF 1)
type xDaneFaKorygowanej struct {
	DataWyst   string `xml:"DataWystFaKorygowanej"`
	Nr         string `xml:"NrFaKorygowanej"`
	NrKSeF     int    `xml:"NrKSeF"`
	NrKSeFFaKo string `xml:"NrKSeFFaKorygowanej"`
}

// xPodmiot2K is the buyer as the corrected invoice gave it
type xPodmiot2K struct {
	DaneIdentyfikacyjne xDane2 `xml:"DaneIdentyfikacyjne"`
	Adres               xAdres `xml:"Adres"`
}

type xRachunek struct {
	NrRB       string `xml:"NrRB"`
	SWIFT      string `xml:"SWIFT,omitempty"`
	NazwaBanku string `xml:"NazwaBanku,omitempty"`
	// OpisRachunku says what the PLN account of a Polish invoice in another
	// currency is for: its VAT (vatAccountDescription)
	OpisRachunku string `xml:"OpisRachunku,omitempty"`
}

type xPlatnosc struct {
	Termin          string      `xml:"TerminPlatnosci>Termin"`
	FormaPlatnosci  int         `xml:"FormaPlatnosci"`
	RachunekBankowy []xRachunek `xml:"RachunekBankowy"`
}

type xFa struct {
	KodWaluty string   `xml:"KodWaluty"`
	P1        string   `xml:"P_1"`
	P2        string   `xml:"P_2"`
	OkresFa   xOkresFa `xml:"OkresFa"`
	// P13_1 to P14_3 are a domestic invoice's net and VAT at 23, 8 and 5%
	// P14_1W to P14_3W are the VAT in PLN of an invoice in another
	// currency
	P13_1  string `xml:"P_13_1,omitempty"`
	P14_1  string `xml:"P_14_1,omitempty"`
	P14_1W string `xml:"P_14_1W,omitempty"`
	P13_2  string `xml:"P_13_2,omitempty"`
	P14_2  string `xml:"P_14_2,omitempty"`
	P14_2W string `xml:"P_14_2W,omitempty"`
	P13_3  string `xml:"P_13_3,omitempty"`
	P14_3  string `xml:"P_14_3,omitempty"`
	P14_3W string `xml:"P_14_3W,omitempty"`
	// P13_7 is an exempt invoice's net (art. 113), P13_8 an np I invoice's
	// (services outside Poland), P13_9 an np II one's (art. 100 ust. 1 pkt 4
	// services)
	P13_7         string     `xml:"P_13_7,omitempty"`
	P13_8         string     `xml:"P_13_8,omitempty"`
	P13_9         string     `xml:"P_13_9,omitempty"`
	P15           string     `xml:"P_15"`
	Adnotacje     xAdnotacje `xml:"Adnotacje"`
	RodzajFaktury string     `xml:"RodzajFaktury"`
	// the elements of a correction (RodzajFaktury KOR)
	PrzyczynaKorekty  string              `xml:"PrzyczynaKorekty,omitempty"`
	TypKorekty        int                 `xml:"TypKorekty,omitempty"`
	DaneFaKorygowanej *xDaneFaKorygowanej `xml:"DaneFaKorygowanej,omitempty"`
	Podmiot2K         *xPodmiot2K         `xml:"Podmiot2K,omitempty"`
	FaWiersz          []xFaWiersz         `xml:"FaWiersz"`
	// Platnosc is absent on a correction that does not raise the amount due
	Platnosc *xPlatnosc `xml:"Platnosc,omitempty"`
}

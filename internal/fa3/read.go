package fa3

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// subsetPaths are the element paths aga writes; the strict reader rejects
// any other element
var subsetPaths = pathSet(
	"Faktura",
	"Faktura/Naglowek",
	"Faktura/Naglowek/KodFormularza",
	"Faktura/Naglowek/WariantFormularza",
	"Faktura/Naglowek/DataWytworzeniaFa",
	"Faktura/Naglowek/SystemInfo",
	"Faktura/Podmiot1",
	"Faktura/Podmiot1/PrefiksPodatnika",
	"Faktura/Podmiot1/DaneIdentyfikacyjne",
	"Faktura/Podmiot1/DaneIdentyfikacyjne/NIP",
	"Faktura/Podmiot1/DaneIdentyfikacyjne/Nazwa",
	"Faktura/Podmiot1/Adres",
	"Faktura/Podmiot1/Adres/KodKraju",
	"Faktura/Podmiot1/Adres/AdresL1",
	"Faktura/Podmiot1/Adres/AdresL2",
	"Faktura/Podmiot1/DaneKontaktowe",
	"Faktura/Podmiot1/DaneKontaktowe/Email",
	"Faktura/Podmiot1/DaneKontaktowe/Telefon",
	"Faktura/Podmiot2",
	"Faktura/Podmiot2/DaneIdentyfikacyjne",
	"Faktura/Podmiot2/DaneIdentyfikacyjne/NIP",
	"Faktura/Podmiot2/DaneIdentyfikacyjne/KodUE",
	"Faktura/Podmiot2/DaneIdentyfikacyjne/NrVatUE",
	"Faktura/Podmiot2/DaneIdentyfikacyjne/KodKraju",
	"Faktura/Podmiot2/DaneIdentyfikacyjne/NrID",
	"Faktura/Podmiot2/DaneIdentyfikacyjne/BrakID",
	"Faktura/Podmiot2/DaneIdentyfikacyjne/Nazwa",
	"Faktura/Podmiot2/Adres",
	"Faktura/Podmiot2/Adres/KodKraju",
	"Faktura/Podmiot2/Adres/AdresL1",
	"Faktura/Podmiot2/Adres/AdresL2",
	"Faktura/Podmiot2/JST",
	"Faktura/Podmiot2/GV",
	"Faktura/Fa",
	"Faktura/Fa/KodWaluty",
	"Faktura/Fa/P_1",
	"Faktura/Fa/P_2",
	"Faktura/Fa/OkresFa",
	"Faktura/Fa/OkresFa/P_6_Od",
	"Faktura/Fa/OkresFa/P_6_Do",
	"Faktura/Fa/P_13_1",
	"Faktura/Fa/P_14_1",
	"Faktura/Fa/P_13_2",
	"Faktura/Fa/P_14_2",
	"Faktura/Fa/P_13_3",
	"Faktura/Fa/P_14_3",
	"Faktura/Fa/P_14_1W",
	"Faktura/Fa/P_14_2W",
	"Faktura/Fa/P_14_3W",
	"Faktura/Fa/P_13_7",
	"Faktura/Fa/P_13_8",
	"Faktura/Fa/P_13_9",
	"Faktura/Fa/P_15",
	"Faktura/Fa/Adnotacje",
	"Faktura/Fa/Adnotacje/P_16",
	"Faktura/Fa/Adnotacje/P_17",
	"Faktura/Fa/Adnotacje/P_18",
	"Faktura/Fa/Adnotacje/P_18A",
	"Faktura/Fa/Adnotacje/Zwolnienie",
	"Faktura/Fa/Adnotacje/Zwolnienie/P_19",
	"Faktura/Fa/Adnotacje/Zwolnienie/P_19A",
	"Faktura/Fa/Adnotacje/Zwolnienie/P_19N",
	"Faktura/Fa/Adnotacje/NoweSrodkiTransportu",
	"Faktura/Fa/Adnotacje/NoweSrodkiTransportu/P_22N",
	"Faktura/Fa/Adnotacje/P_23",
	"Faktura/Fa/Adnotacje/PMarzy",
	"Faktura/Fa/Adnotacje/PMarzy/P_PMarzyN",
	"Faktura/Fa/RodzajFaktury",
	"Faktura/Fa/FaWiersz",
	"Faktura/Fa/FaWiersz/NrWierszaFa",
	"Faktura/Fa/FaWiersz/P_7",
	"Faktura/Fa/FaWiersz/P_8A",
	"Faktura/Fa/FaWiersz/P_8B",
	"Faktura/Fa/FaWiersz/P_9A",
	"Faktura/Fa/FaWiersz/P_11",
	"Faktura/Fa/FaWiersz/P_12",
	"Faktura/Fa/FaWiersz/P_12_Zal_15",
	"Faktura/Fa/FaWiersz/KursWaluty",
	"Faktura/Fa/Platnosc",
	"Faktura/Fa/Platnosc/TerminPlatnosci",
	"Faktura/Fa/Platnosc/TerminPlatnosci/Termin",
	"Faktura/Fa/Platnosc/FormaPlatnosci",
	"Faktura/Fa/Platnosc/RachunekBankowy",
	"Faktura/Fa/Platnosc/RachunekBankowy/NrRB",
	"Faktura/Fa/Platnosc/RachunekBankowy/SWIFT",
	"Faktura/Fa/Platnosc/RachunekBankowy/NazwaBanku",
	"Faktura/Fa/Platnosc/RachunekBankowy/OpisRachunku",
)

// correctionPaths are subsetPaths and the elements aga writes in a
// correction invoice
var correctionPaths = withPaths(subsetPaths,
	"Faktura/Fa/PrzyczynaKorekty",
	"Faktura/Fa/TypKorekty",
	"Faktura/Fa/DaneFaKorygowanej",
	"Faktura/Fa/DaneFaKorygowanej/DataWystFaKorygowanej",
	"Faktura/Fa/DaneFaKorygowanej/NrFaKorygowanej",
	"Faktura/Fa/DaneFaKorygowanej/NrKSeF",
	"Faktura/Fa/DaneFaKorygowanej/NrKSeFFaKorygowanej",
	"Faktura/Fa/Podmiot2K",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne/NIP",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne/KodUE",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne/NrVatUE",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne/KodKraju",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne/NrID",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne/BrakID",
	"Faktura/Fa/Podmiot2K/DaneIdentyfikacyjne/Nazwa",
	"Faktura/Fa/Podmiot2K/Adres",
	"Faktura/Fa/Podmiot2K/Adres/KodKraju",
	"Faktura/Fa/Podmiot2K/Adres/AdresL1",
	"Faktura/Fa/Podmiot2K/Adres/AdresL2",
	"Faktura/Fa/FaWiersz/StanPrzed",
)

// withPaths is set and paths
func withPaths(set map[string]bool, paths ...string) map[string]bool {
	out := pathSet(paths...)
	for p := range set {
		out[p] = true
	}
	return out
}

func pathSet(paths ...string) map[string]bool {
	m := make(map[string]bool, len(paths))
	for _, p := range paths {
		m[p] = true
	}
	return m
}

// scan walks every element of an FA(3) document. It fails on XML that is not
// well-formed or an element outside the FA(3) namespace, and with strictAttrs
// on an attribute other than a namespace declaration and the form code's two
// attributes. It returns the paths of elements not in known, in document
// order, once each
func scan(data []byte, known map[string]bool, strictAttrs bool) ([]string, error) {
	var unknown []string
	seen := map[string]bool{}
	err := walkXML(data, func(path string, attrs []xml.Attr) error {
		for _, a := range attrs {
			if !strictAttrs {
				break
			}
			if isNamespaceAttr(a) {
				continue
			}
			if path == "Faktura/Naglowek/KodFormularza" && a.Name.Space == "" && (a.Name.Local == "kodSystemowy" || a.Name.Local == "wersjaSchemy") {
				continue
			}
			return i18n.Errorf("%s: unexpected attribute %s", path, a.Name.Local)
		}
		if !known[path] && !seen[path] {
			seen[path] = true
			unknown = append(unknown, path)
		}
		return nil
	})
	return unknown, err
}

// scanAll returns the path of every element of an FA(3) document and of
// every attribute ("…/@name"), in document order, once each. Namespace
// declarations and the schema-instance hints of where the schema lives are
// not attributes of the invoice and are left out
func scanAll(data []byte) ([]string, error) {
	var paths []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	err := walkXML(data, func(path string, attrs []xml.Attr) error {
		add(path)
		for _, a := range attrs {
			if isNamespaceAttr(a) || (a.Name.Space == xsiNamespace && (a.Name.Local == "schemaLocation" || a.Name.Local == "noNamespaceSchemaLocation")) {
				continue
			}
			add(path + "/@" + a.Name.Local)
		}
		return nil
	})
	return paths, err
}

// xsiNamespace is the XML Schema instance namespace
const xsiNamespace = "http://www.w3.org/2001/XMLSchema-instance"

func isNamespaceAttr(a xml.Attr) bool {
	return a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns")
}

// walkXML calls visit for every element with its path and attributes. It
// fails on XML that is not well-formed or an element outside the FA(3)
// namespace
func walkXML(data []byte, visit func(path string, attrs []xml.Attr) error) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return i18n.Errorf("read the FA(3) XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name.Local)
			path := strings.Join(stack, "/")
			if t.Name.Space != Namespace {
				return i18n.Errorf("%s: element in namespace %q, expected the FA(3) namespace %s", path, t.Name.Space, Namespace)
			}
			if err := visit(path, t.Attr); err != nil {
				return err
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
}

// the reading structs mirror xml.go, but every element is a slice, so a
// repeated element is counted instead of silently overwriting the first

type rFaktura struct {
	Naglowek []rNaglowek `xml:"Naglowek"`
	Podmiot1 []rPodmiot1 `xml:"Podmiot1"`
	Podmiot2 []rPodmiot2 `xml:"Podmiot2"`
	// Podmiot3 is never written by aga; ReadSale reads its role
	Podmiot3 []rPodmiot3 `xml:"Podmiot3"`
	Fa       []rFa       `xml:"Fa"`
}

type rPodmiot3 struct {
	Rola []string `xml:"Rola"`
}

type rNaglowek struct {
	KodFormularza     []xKodFormularza `xml:"KodFormularza"`
	WariantFormularza []string         `xml:"WariantFormularza"`
	DataWytworzeniaFa []string         `xml:"DataWytworzeniaFa"`
	SystemInfo        []string         `xml:"SystemInfo"`
}

type rAdres struct {
	KodKraju []string `xml:"KodKraju"`
	AdresL1  []string `xml:"AdresL1"`
	AdresL2  []string `xml:"AdresL2"`
}

type rDane1 struct {
	NIP   []string `xml:"NIP"`
	Nazwa []string `xml:"Nazwa"`
}

type rPodmiot1 struct {
	PrefiksPodatnika    []string   `xml:"PrefiksPodatnika"`
	DaneIdentyfikacyjne []rDane1   `xml:"DaneIdentyfikacyjne"`
	Adres               []rAdres   `xml:"Adres"`
	DaneKontaktowe      []rKontakt `xml:"DaneKontaktowe"`
}

type rKontakt struct {
	Email   []string `xml:"Email"`
	Telefon []string `xml:"Telefon"`
}

type rDane2 struct {
	NIP      []string `xml:"NIP"`
	KodUE    []string `xml:"KodUE"`
	NrVatUE  []string `xml:"NrVatUE"`
	KodKraju []string `xml:"KodKraju"`
	NrID     []string `xml:"NrID"`
	BrakID   []string `xml:"BrakID"`
	Nazwa    []string `xml:"Nazwa"`
}

type rPodmiot2 struct {
	DaneIdentyfikacyjne []rDane2 `xml:"DaneIdentyfikacyjne"`
	Adres               []rAdres `xml:"Adres"`
	JST                 []string `xml:"JST"`
	GV                  []string `xml:"GV"`
}

type rOkresFa struct {
	Od []string `xml:"P_6_Od"`
	Do []string `xml:"P_6_Do"`
}

type rAdnotacje struct {
	P16     []string `xml:"P_16"`
	P17     []string `xml:"P_17"`
	P18     []string `xml:"P_18"`
	P18A    []string `xml:"P_18A"`
	P19     []string `xml:"Zwolnienie>P_19"`
	P19A    []string `xml:"Zwolnienie>P_19A"`
	P19N    []string `xml:"Zwolnienie>P_19N"`
	P22N    []string `xml:"NoweSrodkiTransportu>P_22N"`
	P23     []string `xml:"P_23"`
	PMarzyN []string `xml:"PMarzy>P_PMarzyN"`
}

type rFaWiersz struct {
	NrWierszaFa []string `xml:"NrWierszaFa"`
	// P6A and P10 are never written by aga; ReadSale reads them
	P6A        []string `xml:"P_6A"`
	P10        []string `xml:"P_10"`
	P7         []string `xml:"P_7"`
	P8A        []string `xml:"P_8A"`
	P8B        []string `xml:"P_8B"`
	P9A        []string `xml:"P_9A"`
	P11        []string `xml:"P_11"`
	P12        []string `xml:"P_12"`
	P12Zal15   []string `xml:"P_12_Zal_15"`
	KursWaluty []string `xml:"KursWaluty"`
	StanPrzed  []string `xml:"StanPrzed"`
	// P11Vat is never written by aga; ReadSale reads it on a sale at Polish VAT
	P11Vat []string `xml:"P_11Vat"`
}

type rDaneFaKorygowanej struct {
	DataWyst   []string `xml:"DataWystFaKorygowanej"`
	Nr         []string `xml:"NrFaKorygowanej"`
	NrKSeF     []string `xml:"NrKSeF"`
	NrKSeFFaKo []string `xml:"NrKSeFFaKorygowanej"`
}

type rPodmiot2K struct {
	DaneIdentyfikacyjne []rDane2 `xml:"DaneIdentyfikacyjne"`
	Adres               []rAdres `xml:"Adres"`
}

type rTermin struct {
	Termin []string `xml:"Termin"`
}

type rRachunek struct {
	NrRB         []string `xml:"NrRB"`
	SWIFT        []string `xml:"SWIFT"`
	NazwaBanku   []string `xml:"NazwaBanku"`
	OpisRachunku []string `xml:"OpisRachunku"`
}

type rPlatnosc struct {
	TerminPlatnosci []rTermin   `xml:"TerminPlatnosci"`
	FormaPlatnosci  []string    `xml:"FormaPlatnosci"`
	RachunekBankowy []rRachunek `xml:"RachunekBankowy"`
}

type rFa struct {
	KodWaluty     []string     `xml:"KodWaluty"`
	P1            []string     `xml:"P_1"`
	P2            []string     `xml:"P_2"`
	P6            []string     `xml:"P_6"` // never written by aga; ReadSale reads it
	OkresFa       []rOkresFa   `xml:"OkresFa"`
	P13_1         []string     `xml:"P_13_1"`
	P14_1         []string     `xml:"P_14_1"`
	P14_1W        []string     `xml:"P_14_1W"`
	P13_2         []string     `xml:"P_13_2"`
	P14_2         []string     `xml:"P_14_2"`
	P14_2W        []string     `xml:"P_14_2W"`
	P13_3         []string     `xml:"P_13_3"`
	P14_3         []string     `xml:"P_14_3"`
	P14_3W        []string     `xml:"P_14_3W"`
	P13_7         []string     `xml:"P_13_7"`
	P13_8         []string     `xml:"P_13_8"`
	P13_9         []string     `xml:"P_13_9"`
	P15           []string     `xml:"P_15"`
	Adnotacje     []rAdnotacje `xml:"Adnotacje"`
	RodzajFaktury []string     `xml:"RodzajFaktury"`
	// the elements of a correction invoice
	PrzyczynaKorekty  []string             `xml:"PrzyczynaKorekty"`
	TypKorekty        []string             `xml:"TypKorekty"`
	DaneFaKorygowanej []rDaneFaKorygowanej `xml:"DaneFaKorygowanej"`
	Podmiot2K         []rPodmiot2K         `xml:"Podmiot2K"`
	FaWiersz          []rFaWiersz          `xml:"FaWiersz"`
	Platnosc          []rPlatnosc          `xml:"Platnosc"`
}

// decodeSubset decodes the elements aga knows; scan has already checked the
// document
func decodeSubset(data []byte) (rFaktura, error) {
	var f rFaktura
	if err := xml.Unmarshal(data, &f); err != nil {
		return f, i18n.Errorf("read the FA(3) XML: %w", err)
	}
	return f, nil
}

// reader collects problems while picking values out of the decoded slices
type reader struct {
	problems []string
	// lenient takes the first of repeated elements and lists the rest in
	// ignored, instead of reporting them as problems
	lenient bool
	ignored []string
	// domestic is set by Parse for an invoice to a Polish buyer, np to the
	// np kind of any other ("I" or "II"); exempt for one to a Polish buyer
	// exempt under art. 113 (P_13_7), whose provision is basis (P_19A)
	domestic bool
	np       string
	exempt   bool
	basis    string
}

func (r *reader) fail(msg i18n.Msg) { r.problems = append(r.problems, msg.String()) }

// count checks how many times an element occurs
func (r *reader) count(path string, n, min, max int) bool {
	switch {
	case n < min && min == 1 && max == 1:
		r.fail(i18n.M("%s is missing", path))
	case n < min:
		r.fail(i18n.M("%s occurs %d times, expected at least %d", path, n, min))
	case n > max && !r.lenient:
		r.fail(i18n.M("%s occurs %d times, expected at most %d", path, n, max))
	case n > max:
		r.ignored = append(r.ignored, i18n.M("%s: %d more ignored", path, n-max).String())
		return true
	default:
		return true
	}
	return false
}

// text returns the one value of a required element, as xsd:token reads it
func (r *reader) text(path string, values []string) string {
	if !r.count(path, len(values), 1, 1) {
		return ""
	}
	return token(values[0])
}

// optional returns the value of an element that may be absent
func (r *reader) optional(path string, values []string) string {
	if len(values) == 0 || !r.count(path, len(values), 0, 1) {
		return ""
	}
	return token(values[0])
}

// fixed checks that a required element has the one value aga writes
func (r *reader) fixed(path string, values []string, want string) {
	if r.count(path, len(values), 1, 1) && token(values[0]) != want {
		r.fail(i18n.M("%s is %q, aga reads only %q", path, token(values[0]), want))
	}
}

// first returns the first of a required repeated group, or false
func first[T any](r *reader, path string, list []T) (T, bool) {
	var zero T
	if !r.count(path, len(list), 1, 1) {
		return zero, false
	}
	return list[0], true
}

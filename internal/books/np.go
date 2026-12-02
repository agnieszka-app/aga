package books

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// the np kinds of a reverse-charge sale, as FA(3)'s P_12 prints them after
// "np ": np II, services to a business in another EU member state (art. 100
// ust. 1 pkt 4: JPK K_11 and K_12, and VAT-UE), and np I, the other services
// taxed outside Poland (K_11 only)
const (
	NPI  = "I"
	NPII = "II"
)

// EUBuyerCountry reports whether a buyer seated in country is in another EU
// member state, as VAT-UE lists it: an EU member other than Poland, Greece
// as GR or as its VAT prefix EL
func EUBuyerCountry(country string) bool {
	return country == "EL" || country != "PL" && IsEUCountry(country)
}

// npKindOf is the np kind a buyer's country gives: np II in another EU
// member state, np I anywhere else
func npKindOf(country string) string {
	if EUBuyerCountry(country) {
		return NPII
	}
	return NPI
}

// NPKind is a reverse-charge sale's np kind: np as the invoice writes it,
// else the one its buyer's country gives; empty for a domestic invoice
func (inv SaleInvoice) NPKind() string {
	switch {
	case inv.PolishBuyer():
		return ""
	case inv.NP != "":
		return inv.NP
	}
	return npKindOf(inv.Buyer.Country)
}

// SetNPKind records the np kind as every aga writer does: np is written only
// when it differs from the kind the buyer's country gives, so one sale reads
// the same from every route
func (inv *SaleInvoice) SetNPKind(kind string) {
	inv.NP = kind
	if kind == npKindOf(inv.Buyer.Country) {
		inv.NP = ""
	}
}

// Identifier is the buyer's number as aga shows it: a Polish buyer's NIP, an
// EU VAT ID with its country code, the tax ID of a buyer outside the EU, or
// empty for a buyer without one
func (b Buyer) Identifier() string {
	switch {
	case b.NIP != "":
		return b.NIP
	case b.VATID != "":
		return b.VATID
	}
	return b.TaxID
}

// Number is the buyer's number under its country, as JPK rows and VAT-UE
// carry it: a vat_id without the country code (rows always held it so), a
// NIP or a tax_id as given, which may begin with its country's letters (a
// Swiss CHE…); empty without a number
func (b Buyer) Number() string {
	switch {
	case b.NIP != "":
		return b.NIP
	case b.VATID != "":
		return strings.TrimPrefix(b.VATID, b.Country)
	}
	return b.TaxID
}

// BuyerRef is a buyer as matching sees it: its name, its country and its
// Number, empty without one
type BuyerRef struct {
	Name    string
	Country string
	Number  string
}

// Ref is the buyer as matching sees it
func (b Buyer) Ref() BuyerRef { return BuyerRef{Name: b.Name, Country: b.Country, Number: b.Number()} }

// SameBuyer reports whether a and b are one buyer: the same country and
// number when both have a number, else the same country and name, compared
// without case, punctuation or extra spaces. A buyer with a number and one
// without it are compared by name, as another program may leave the number
// off (FA(3) BrakID)
func SameBuyer(a, b BuyerRef) bool {
	if a.Country != b.Country {
		return false
	}
	if a.Number != "" && b.Number != "" {
		return a.Number == b.Number
	}
	name := matchName(a.Name)
	return name != "" && name == matchName(b.Name)
}

// matchName is a name as SameBuyer compares it: lower case, its words of
// letters and digits only, single-spaced
func matchName(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Join(words, " ")
}

// validTaxID reports whether id fits FA(3)'s TNrIdentyfikacjiPodatkowej as
// aga writes and reads it back: 1 to 50 characters, single-spaced, without
// tabs or line breaks (which the XML would turn into spaces) and without
// spaces around it
func validTaxID(id string) bool {
	n := utf8.RuneCountInString(id)
	return n >= 1 && n <= 50 && strings.Join(strings.Fields(id), " ") == id
}

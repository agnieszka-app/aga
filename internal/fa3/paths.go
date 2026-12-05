package fa3

import (
	"regexp"

	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// pathInfo is what a comparison knows of an element aga writes: a short
// label for the reader and the kind its value is weighed as
type pathInfo struct {
	label i18n.Msg
	kind  formview.Kind
}

// written is every leaf element aga writes in an invoice, by its path under
// Faktura without positions; amounts and rates are weighed by value, dates
// as dates, the rest as written (formview.Code)
var written = map[string]pathInfo{
	"Naglowek/KodFormularza":     {i18n.M("form code"), formview.Code},
	"Naglowek/WariantFormularza": {i18n.M("form variant"), formview.Code},
	"Naglowek/DataWytworzeniaFa": {i18n.M("time the XML was made"), formview.Code},
	"Naglowek/SystemInfo":        {i18n.M("program"), formview.Code},

	"Podmiot1/PrefiksPodatnika":          {i18n.M("seller's VAT prefix"), formview.Code},
	"Podmiot1/DaneIdentyfikacyjne/NIP":   {i18n.M("seller's NIP"), formview.Code},
	"Podmiot1/DaneIdentyfikacyjne/Nazwa": {i18n.M("seller's name"), formview.Code},
	"Podmiot1/Adres/KodKraju":            {i18n.M("seller's country"), formview.Code},
	"Podmiot1/Adres/AdresL1":             {i18n.M("seller's address, line 1"), formview.Code},
	"Podmiot1/Adres/AdresL2":             {i18n.M("seller's address, line 2"), formview.Code},
	"Podmiot1/DaneKontaktowe/Email":      {i18n.M("seller's email"), formview.Code},
	"Podmiot1/DaneKontaktowe/Telefon":    {i18n.M("seller's phone"), formview.Code},

	"Podmiot2/DaneIdentyfikacyjne/NIP":      {i18n.M("buyer's NIP"), formview.Code},
	"Podmiot2/DaneIdentyfikacyjne/KodUE":    {i18n.M("buyer's EU country code"), formview.Code},
	"Podmiot2/DaneIdentyfikacyjne/NrVatUE":  {i18n.M("buyer's EU VAT number"), formview.Code},
	"Podmiot2/DaneIdentyfikacyjne/KodKraju": {i18n.M("country of the buyer's tax number"), formview.Code},
	"Podmiot2/DaneIdentyfikacyjne/NrID":     {i18n.M("buyer's tax number"), formview.Code},
	"Podmiot2/DaneIdentyfikacyjne/BrakID":   {i18n.M("buyer without a tax number"), formview.Code},
	"Podmiot2/DaneIdentyfikacyjne/Nazwa":    {i18n.M("buyer's name"), formview.Code},
	"Podmiot2/Adres/KodKraju":               {i18n.M("buyer's country"), formview.Code},
	"Podmiot2/Adres/AdresL1":                {i18n.M("buyer's address, line 1"), formview.Code},
	"Podmiot2/Adres/AdresL2":                {i18n.M("buyer's address, line 2"), formview.Code},
	"Podmiot2/JST":                          {i18n.M("buyer is a local government unit"), formview.Code},
	"Podmiot2/GV":                           {i18n.M("buyer is a member of a VAT group"), formview.Code},

	"Fa/KodWaluty":      {i18n.M("currency"), formview.Code},
	"Fa/P_1":            {i18n.M("issue date"), formview.Date},
	"Fa/P_2":            {i18n.M("invoice number"), formview.Code},
	"Fa/OkresFa/P_6_Od": {i18n.M("services from"), formview.Date},
	"Fa/OkresFa/P_6_Do": {i18n.M("services to"), formview.Date},
	"Fa/P_13_1":         {i18n.M("net at 23%%"), formview.Amount},
	"Fa/P_14_1":         {i18n.M("VAT at 23%%"), formview.Amount},
	"Fa/P_14_1W":        {i18n.M("VAT at 23%% in PLN"), formview.Amount},
	"Fa/P_13_2":         {i18n.M("net at 8%%"), formview.Amount},
	"Fa/P_14_2":         {i18n.M("VAT at 8%%"), formview.Amount},
	"Fa/P_14_2W":        {i18n.M("VAT at 8%% in PLN"), formview.Amount},
	"Fa/P_13_3":         {i18n.M("net at 5%%"), formview.Amount},
	"Fa/P_14_3":         {i18n.M("VAT at 5%%"), formview.Amount},
	"Fa/P_14_3W":        {i18n.M("VAT at 5%% in PLN"), formview.Amount},
	"Fa/P_13_7":         {i18n.M("net exempt from VAT"), formview.Amount},
	"Fa/P_13_8":         {i18n.M("net taxed outside Poland (np I)"), formview.Amount},
	"Fa/P_13_9":         {i18n.M("net of services taxed in the EU buyer's country (np II)"), formview.Amount},
	"Fa/P_15":           {i18n.M("amount due"), formview.Amount},

	"Fa/Adnotacje/P_16":                       {i18n.M("cash method"), formview.Code},
	"Fa/Adnotacje/P_17":                       {i18n.M("self-billing"), formview.Code},
	"Fa/Adnotacje/P_18":                       {i18n.M("reverse charge"), formview.Code},
	"Fa/Adnotacje/P_18A":                      {i18n.M("split payment"), formview.Code},
	"Fa/Adnotacje/Zwolnienie/P_19":            {i18n.M("exempt from VAT"), formview.Code},
	"Fa/Adnotacje/Zwolnienie/P_19A":           {i18n.M("basis of the exemption"), formview.Code},
	"Fa/Adnotacje/Zwolnienie/P_19N":           {i18n.M("no exemption"), formview.Code},
	"Fa/Adnotacje/NoweSrodkiTransportu/P_22N": {i18n.M("no new means of transport"), formview.Code},
	"Fa/Adnotacje/P_23":                       {i18n.M("simplified triangular procedure"), formview.Code},
	"Fa/Adnotacje/PMarzy/P_PMarzyN":           {i18n.M("no margin scheme"), formview.Code},
	"Fa/RodzajFaktury":                        {i18n.M("kind of invoice"), formview.Code},

	"Fa/FaWiersz/NrWierszaFa": {i18n.M("line number"), formview.Code},
	"Fa/FaWiersz/P_7":         {i18n.M("item name"), formview.Code},
	"Fa/FaWiersz/P_8A":        {i18n.M("unit"), formview.Code},
	"Fa/FaWiersz/P_8B":        {i18n.M("quantity"), formview.Amount},
	"Fa/FaWiersz/P_9A":        {i18n.M("net unit price"), formview.Amount},
	"Fa/FaWiersz/P_11":        {i18n.M("net amount of the line"), formview.Amount},
	"Fa/FaWiersz/P_12":        {i18n.M("VAT rate"), formview.Code},
	"Fa/FaWiersz/P_12_Zal_15": {i18n.M("service listed in annex 15"), formview.Code},
	"Fa/FaWiersz/KursWaluty":  {i18n.M("exchange rate"), formview.Rate},

	"Fa/Platnosc/TerminPlatnosci/Termin":       {i18n.M("due date"), formview.Date},
	"Fa/Platnosc/FormaPlatnosci":               {i18n.M("payment method"), formview.Code},
	"Fa/Platnosc/RachunekBankowy/NrRB":         {i18n.M("bank account"), formview.Code},
	"Fa/Platnosc/RachunekBankowy/SWIFT":        {i18n.M("SWIFT"), formview.Code},
	"Fa/Platnosc/RachunekBankowy/NazwaBanku":   {i18n.M("bank name"), formview.Code},
	"Fa/Platnosc/RachunekBankowy/OpisRachunku": {i18n.M("account description"), formview.Code},
}

// positions are the [n] a leaf's path carries for a repeated element
var positions = regexp.MustCompile(`\[\d+\]`)

// Label is the short label of the element at path (Fa/FaWiersz[1]/P_7), in
// the current language; empty for an element aga never writes
func Label(path string) string {
	info, ok := written[positions.ReplaceAllString(path, "")]
	if !ok {
		return ""
	}
	return info.label.String()
}

// KindOf is how the value of the element at path is weighed: amounts and
// rates by value, dates as dates, any other element, aga's or not, as written
func KindOf(path string) formview.Kind {
	if info, ok := written[positions.ReplaceAllString(path, "")]; ok {
		return info.kind
	}
	return formview.Code
}

package fa3

import "github.com/agnieszka-app/aga/internal/i18n"

// Currencies are FA(3)'s TKodWaluty, the codes Fa/KodWaluty may hold (ISO
// 4217 and a few more); a test keeps them as schemat.xsd lists them
var Currencies = map[string]bool{
	"AED": true, "AFN": true, "ALL": true, "AMD": true, "ANG": true, "AOA": true, "ARS": true,
	"AUD": true, "AWG": true, "AZN": true, "BAM": true, "BBD": true, "BDT": true, "BGN": true,
	"BHD": true, "BIF": true, "BMD": true, "BND": true, "BOB": true, "BOV": true, "BRL": true,
	"BSD": true, "BTN": true, "BWP": true, "BYN": true, "BZD": true, "CAD": true, "CDF": true,
	"CHE": true, "CHF": true, "CHW": true, "CLF": true, "CLP": true, "CNY": true, "COP": true,
	"COU": true, "CRC": true, "CUC": true, "CUP": true, "CVE": true, "CZK": true, "DJF": true,
	"DKK": true, "DOP": true, "DZD": true, "EGP": true, "ERN": true, "ETB": true, "EUR": true,
	"FJD": true, "FKP": true, "GBP": true, "GEL": true, "GGP": true, "GHS": true, "GIP": true,
	"GMD": true, "GNF": true, "GTQ": true, "GYD": true, "HKD": true, "HNL": true, "HRK": true,
	"HTG": true, "HUF": true, "IDR": true, "ILS": true, "IMP": true, "INR": true, "IQD": true,
	"IRR": true, "ISK": true, "JEP": true, "JMD": true, "JOD": true, "JPY": true, "KES": true,
	"KGS": true, "KHR": true, "KMF": true, "KPW": true, "KRW": true, "KWD": true, "KYD": true,
	"KZT": true, "LAK": true, "LBP": true, "LKR": true, "LRD": true, "LSL": true, "LYD": true,
	"MAD": true, "MDL": true, "MGA": true, "MKD": true, "MMK": true, "MNT": true, "MOP": true,
	"MRU": true, "MUR": true, "MVR": true, "MWK": true, "MXN": true, "MXV": true, "MYR": true,
	"MZN": true, "NAD": true, "NGN": true, "NIO": true, "NOK": true, "NPR": true, "NZD": true,
	"OMR": true, "PAB": true, "PEN": true, "PGK": true, "PHP": true, "PKR": true, "PLN": true,
	"PYG": true, "QAR": true, "RON": true, "RSD": true, "RUB": true, "RWF": true, "SAR": true,
	"SBD": true, "SCR": true, "SDG": true, "SEK": true, "SGD": true, "SHP": true, "SLL": true,
	"SOS": true, "SRD": true, "SSP": true, "STN": true, "SVC": true, "SYP": true, "SZL": true,
	"THB": true, "TJS": true, "TMT": true, "TND": true, "TOP": true, "TRY": true, "TTD": true,
	"TWD": true, "TZS": true, "UAH": true, "UGX": true, "USD": true, "USN": true, "UYI": true,
	"UYU": true, "UYW": true, "UZS": true, "VES": true, "VND": true, "VUV": true, "WST": true,
	"XAF": true, "XAG": true, "XAU": true, "XBA": true, "XBB": true, "XBC": true, "XBD": true,
	"XCD": true, "XCG": true, "XDR": true, "XOF": true, "XPD": true, "XPF": true, "XPT": true,
	"XSU": true, "XUA": true, "XXX": true, "YER": true, "ZAR": true, "ZMW": true, "ZWL": true,
}

// CurrencyProblem says, without the network, why aga does not invoice in
// code: a code FA(3) does not know (three capital letters), or XDR, the
// IMF's special drawing right, which NBP lists in table A though no invoice
// is paid in it
func CurrencyProblem(code string) (i18n.Msg, bool) {
	switch {
	case code == "XDR":
		return i18n.M("currency XDR is the IMF's special drawing right, which no invoice is paid in"), true
	case !Currencies[code]:
		return i18n.M("currency %q is not a code FA(3) knows: three capital letters, as ISO 4217 has them (EUR, USD, GBP)", code), true
	}
	return i18n.Msg{}, false
}

package fa3

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// saleKind is what ReadSale does with an element of an FA(3) sale
type saleKind int

const (
	// saleRead: ReadSale takes the element's value, or checks it
	saleRead saleKind = iota + 1
	// saleRefused: the element makes the invoice one the books cannot hold
	saleRefused
	// saleShown: ignored, but it carries information, so the preview names it
	saleShown
	// saleSilent: ignored without a word, technical or derived
	saleSilent
)

type saleLabel struct {
	kind   saleKind
	reason i18n.Msg // why a refused element is refused
}

// the reasons a sale issued elsewhere cannot be booked from its XML
var (
	reasonAmounts     = i18n.M("it has amounts outside services of art. 100 ust. 1 pkt 4 (np II, Fa/P_13_9), which aga does not book as a sale")
	reasonCorrection  = i18n.M("corrections of invoices issued elsewhere are not in phase 1")
	reasonAdvance     = i18n.M("it is an advance invoice or settles advances, which aga does not book")
	reasonSettlement  = i18n.M("it settles charges or deductions (Fa/Rozliczenie), which aga does not book")
	reasonExcise      = i18n.M("it carries excise, which aga does not book")
	reasonReceipt     = i18n.M("it is an invoice to a receipt (FP): the receipt already recorded the sale")
	reasonMarker      = i18n.M("it carries a JPK_V7M marker, and the books carry none, from the XML or the PDF")
	reasonLineVAT     = i18n.M("it shows VAT on a line (P_11Vat); services of np II carry no Polish VAT")
	reasonOSS         = i18n.M("it is under the OSS procedure (P_12_XII), which aga does not book")
	reasonAnnex15     = i18n.M("it has goods of annex 15 (P_12_Zal_15), which aga does not book")
	reasonExemption   = i18n.M("it is exempt from VAT (Zwolnienie), which aga does not book as a sale")
	reasonTransport   = i18n.M("it supplies new means of transport, which aga does not book")
	reasonMargin      = i18n.M("it is taxed under the margin scheme, which aga does not book")
	reasonNoEUVATID   = i18n.M("the buyer has no EU VAT ID (Podmiot2/DaneIdentyfikacyjne/KodUE and NrVatUE)")
	reasonNotInSchema = i18n.M("it is not an element of FA(3) 1-0E")

	// the reasons of a sale at Polish VAT, and of the crossed cases
	reasonNPToNIP         = i18n.M("np II to a buyer identified by a Polish NIP: a buyer seated abroad with a Polish NIP, which aga does not book yet (Not in phase 1)")
	reasonNPIToNIP        = i18n.M("np I to a buyer identified by a Polish NIP: a buyer seated abroad with a Polish NIP, which aga does not book yet (Not in phase 1)")
	reasonDomesticToVATID = i18n.M("Polish VAT to a buyer identified by an EU VAT ID: a fixed establishment in Poland, which aga does not book yet (Not in phase 1)")
	reasonNoNIP           = i18n.M("the buyer of a sale at Polish VAT has no NIP (Podmiot2/DaneIdentyfikacyjne/NIP)")
	reasonGoods           = i18n.M("a line with a CN code is goods, and aga books services only (Not in phase 1)")
	reasonFromGross       = i18n.M("it is priced from the gross (P_9B, P_11A), which aga does not read")
	reasonAdvanceRate     = i18n.M("it gives the rate of an advance invoice (KursWalutyZ), which aga does not book (Not in phase 1)")
	// reasonExemptionBasis refuses an exemption on another basis than
	// art. 113, the one aga books
	reasonExemptionBasis = i18n.M("it is exempt on another basis than art. 113 (P_19B, P_19C), which aga does not book as a sale")
)

// saleKind of an invoice issued elsewhere, decided by its amounts: P_13_1 to
// P_13_3 (with P_14_1 to P_14_3) are a sale at Polish VAT, P_13_9 a service
// taxed in the buyer's country (np II), P_13_8 alone one supplied outside
// Poland otherwise (np I); several, or none, are judged as np II, which
// refuses the others
type saleType int

const (
	saleNP saleType = iota
	saleDomestic
	saleNPI
	// saleExempt is a sale exempt under art. 113 (P_13_7 alone)
	saleExempt
)

// domesticAmounts are the fields that make a sale one at Polish VAT
var domesticAmounts = []string{"Fa/P_13_1", "Fa/P_13_2", "Fa/P_13_3", "Fa/P_14_1", "Fa/P_14_2", "Fa/P_14_3"}

// saleTypeOf decides the kind of a sale from the paths it has
func saleTypeOf(paths []string) saleType {
	has := map[string]bool{}
	for _, p := range paths {
		has[strings.TrimPrefix(p, "Faktura/")] = true
	}
	domestic := false
	for _, f := range domesticAmounts {
		domestic = domestic || has[f]
	}
	switch {
	case domestic && !has["Fa/P_13_9"]:
		return saleDomestic
	case has["Fa/P_13_8"] && !has["Fa/P_13_9"] && !domestic:
		return saleNPI
	case has["Fa/P_13_7"] && !has["Fa/P_13_8"] && !has["Fa/P_13_9"] && !domestic:
		return saleExempt
	}
	return saleNP
}

// kindLabels override saleLabels for one kind: the few paths whose label
// differs between a sale at Polish VAT and an np II one. A path absent here
// keeps its saleLabels label for both kinds
var kindLabels = map[saleType]map[string]saleLabel{
	saleNP: joinLabels(
		// read, so saleBuyer refuses it with the reason of the crossed case
		readLabels("", "Podmiot2/DaneIdentyfikacyjne/NIP"),
	),
	saleNPI: joinLabels(
		// a buyer outside the EU by its tax ID or none; one by an EU VAT ID
		// as the invoice prints it, or by a NIP, which npIBuyer refuses
		readLabels("", "Podmiot2/DaneIdentyfikacyjne/NIP", "Podmiot2/DaneIdentyfikacyjne/KodKraju",
			"Podmiot2/DaneIdentyfikacyjne/NrID", "Podmiot2/DaneIdentyfikacyjne/BrakID", "Fa/P_13_8"),
	),
	saleExempt: joinLabels(
		readLabels("", "Podmiot2/DaneIdentyfikacyjne/NIP", "Podmiot2/DaneIdentyfikacyjne/KodUE",
			"Podmiot2/DaneIdentyfikacyjne/NrVatUE", "Podmiot2/JST", "Podmiot2/GV",
			"Fa/P_13_7", "Fa/Adnotacje/Zwolnienie/P_19", "Fa/Adnotacje/Zwolnienie/P_19A"),
		refusedLabels(reasonExemptionBasis, "Fa/Adnotacje/Zwolnienie/", "P_19B", "P_19C"),
		refusedLabels(reasonNoNIP, "Podmiot2/DaneIdentyfikacyjne/", "KodKraju", "NrID", "BrakID"),
		refusedLabels(reasonGoods, "Fa/", "FaWiersz/CN"),
		refusedLabels(reasonFromGross, "Fa/", "FaWiersz/P_9B", "FaWiersz/P_11A"),
		refusedLabels(reasonAdvanceRate, "Fa/", "KursWalutyZ"),
	),
	saleDomestic: joinLabels(
		readLabels("", "Podmiot2/DaneIdentyfikacyjne/NIP", "Podmiot2/DaneIdentyfikacyjne/KodUE",
			"Podmiot2/DaneIdentyfikacyjne/NrVatUE", "Podmiot2/JST", "Podmiot2/GV",
			"Fa/P_13_1", "Fa/P_13_2", "Fa/P_13_3", "Fa/P_14_1", "Fa/P_14_2", "Fa/P_14_3",
			"Fa/P_14_1W", "Fa/P_14_2W", "Fa/P_14_3W", "Fa/FaWiersz/KursWaluty",
			"Fa/FaWiersz/P_11Vat", "Fa/FaWiersz/P_12_Zal_15"),
		refusedLabels(reasonNoNIP, "Podmiot2/DaneIdentyfikacyjne/", "KodKraju", "NrID", "BrakID"),
		refusedLabels(reasonGoods, "Fa/", "FaWiersz/CN"),
		refusedLabels(reasonFromGross, "Fa/", "FaWiersz/P_9B", "FaWiersz/P_11A"),
		refusedLabels(reasonAdvanceRate, "Fa/", "KursWalutyZ"),
	),
}

// saleLabels labels every element and attribute path of FA(3) 1-0E for
// ReadSale. A read label covers exactly its own path; a refused or ignored
// label also covers the paths under it that have no label of their own.
// TestSaleLabelsCoverTheSchema walks schemat.xsd to keep it complete
var saleLabels = joinLabels(
	readLabels("",
		"Faktura",
		"Naglowek", "Naglowek/KodFormularza", "Naglowek/KodFormularza/@kodSystemowy",
		"Naglowek/KodFormularza/@wersjaSchemy", "Naglowek/WariantFormularza", "Naglowek/SystemInfo",
		"Podmiot1", "Podmiot1/DaneIdentyfikacyjne", "Podmiot1/DaneIdentyfikacyjne/NIP",
		"Podmiot1/DaneIdentyfikacyjne/Nazwa",
		"Podmiot1/Adres", "Podmiot1/Adres/KodKraju", "Podmiot1/Adres/AdresL1", "Podmiot1/Adres/AdresL2",
		"Podmiot2", "Podmiot2/DaneIdentyfikacyjne", "Podmiot2/DaneIdentyfikacyjne/KodUE",
		"Podmiot2/DaneIdentyfikacyjne/NrVatUE", "Podmiot2/DaneIdentyfikacyjne/Nazwa",
		"Podmiot2/Adres", "Podmiot2/Adres/KodKraju", "Podmiot2/Adres/AdresL1", "Podmiot2/Adres/AdresL2",
		"Podmiot3/Rola",
		"Fa", "Fa/KodWaluty", "Fa/P_1", "Fa/P_2", "Fa/P_6", "Fa/OkresFa", "Fa/OkresFa/P_6_Od",
		"Fa/OkresFa/P_6_Do", "Fa/P_13_9", "Fa/P_15", "Fa/RodzajFaktury",
		"Fa/Adnotacje", "Fa/Adnotacje/P_16", "Fa/Adnotacje/P_17", "Fa/Adnotacje/P_18",
		"Fa/Adnotacje/P_18A", "Fa/Adnotacje/P_23",
		"Fa/Adnotacje/Zwolnienie", "Fa/Adnotacje/Zwolnienie/P_19N",
		"Fa/Adnotacje/NoweSrodkiTransportu", "Fa/Adnotacje/NoweSrodkiTransportu/P_22N",
		"Fa/Adnotacje/PMarzy", "Fa/Adnotacje/PMarzy/P_PMarzyN",
		"Fa/FaWiersz", "Fa/FaWiersz/NrWierszaFa", "Fa/FaWiersz/P_6A", "Fa/FaWiersz/P_7",
		"Fa/FaWiersz/P_8A", "Fa/FaWiersz/P_8B", "Fa/FaWiersz/P_9A", "Fa/FaWiersz/P_10",
		"Fa/FaWiersz/P_11", "Fa/FaWiersz/P_12",
		"Fa/Platnosc", "Fa/Platnosc/TerminPlatnosci", "Fa/Platnosc/TerminPlatnosci/Termin",
		"Fa/Platnosc/RachunekBankowy", "Fa/Platnosc/RachunekBankowy/NrRB",
	),
	refusedLabels(reasonNoEUVATID, "Podmiot2/DaneIdentyfikacyjne/",
		"NIP", "KodKraju", "NrID", "BrakID"),
	refusedLabels(reasonAmounts, "Fa/",
		"P_13_1", "P_13_2", "P_13_3", "P_13_4", "P_13_5", "P_13_6_1", "P_13_6_2", "P_13_6_3",
		"P_13_7", "P_13_8", "P_13_10", "P_13_11",
		"P_14_1", "P_14_1W", "P_14_2", "P_14_2W", "P_14_3", "P_14_3W", "P_14_4", "P_14_4W", "P_14_5"),
	refusedLabels(reasonCorrection, "Fa/",
		"PrzyczynaKorekty", "TypKorekty", "DaneFaKorygowanej", "OkresFaKorygowanej", "NrFaKorygowany",
		"Podmiot1K", "Podmiot2K", "P_15ZK", "KursWalutyZK", "FaWiersz/StanPrzed"),
	refusedLabels(reasonAdvance, "Fa/", "ZaliczkaCzesciowa", "FakturaZaliczkowa"),
	refusedLabels(reasonSettlement, "Fa/", "Rozliczenie"),
	refusedLabels(reasonExcise, "Fa/", "ZwrotAkcyzy", "FaWiersz/KwotaAkcyzy"),
	refusedLabels(reasonReceipt, "Fa/", "FP"),
	refusedLabels(reasonMarker, "Fa/", "TP", "FaWiersz/GTU", "FaWiersz/Procedura"),
	refusedLabels(reasonLineVAT, "Fa/", "FaWiersz/P_11Vat"),
	refusedLabels(reasonOSS, "Fa/", "FaWiersz/P_12_XII"),
	refusedLabels(reasonAnnex15, "Fa/", "FaWiersz/P_12_Zal_15"),
	refusedLabels(reasonExemption, "Fa/Adnotacje/Zwolnienie/", "P_19", "P_19A", "P_19B", "P_19C"),
	refusedLabels(reasonTransport, "Fa/Adnotacje/NoweSrodkiTransportu/", "P_22", "P_42_5", "NowySrodekTransportu"),
	refusedLabels(reasonMargin, "Fa/Adnotacje/PMarzy/",
		"P_PMarzy", "P_PMarzy_2", "P_PMarzy_3_1", "P_PMarzy_3_2", "P_PMarzy_3_3"),
	ignoredLabels(saleShown, "",
		"Stopka", "Zalacznik", "Podmiot3", "PodmiotUpowazniony",
		"Fa/DodatkowyOpis", "Fa/WarunkiTransakcji", "Fa/Zamowienie", "Fa/WZ",
		"Fa/Platnosc/Zaplacono", "Fa/Platnosc/DataZaplaty", "Fa/Platnosc/ZnacznikZaplatyCzesciowej",
		"Fa/Platnosc/ZaplataCzesciowa", "Fa/Platnosc/Skonto"),
	ignoredLabels(saleSilent, "",
		"Naglowek/DataWytworzeniaFa",
		"Podmiot1/PrefiksPodatnika", "Podmiot1/NrEORI", "Podmiot1/AdresKoresp", "Podmiot1/DaneKontaktowe",
		"Podmiot1/StatusInfoPodatnika", "Podmiot1/Adres/GLN",
		"Podmiot2/NrEORI", "Podmiot2/AdresKoresp", "Podmiot2/DaneKontaktowe", "Podmiot2/NrKlienta",
		"Podmiot2/IDNabywcy", "Podmiot2/JST", "Podmiot2/GV", "Podmiot2/Adres/GLN",
		"Fa/P_1M", "Fa/KursWalutyZ",
		"Fa/FaWiersz/UU_ID", "Fa/FaWiersz/Indeks", "Fa/FaWiersz/GTIN", "Fa/FaWiersz/PKWiU",
		"Fa/FaWiersz/CN", "Fa/FaWiersz/PKOB", "Fa/FaWiersz/KursWaluty", "Fa/FaWiersz/P_9B",
		"Fa/FaWiersz/P_11A",
		"Fa/Platnosc/FormaPlatnosci", "Fa/Platnosc/PlatnoscInna", "Fa/Platnosc/OpisPlatnosci",
		"Fa/Platnosc/TerminPlatnosci/TerminOpis", "Fa/Platnosc/RachunekBankowy/SWIFT",
		"Fa/Platnosc/RachunekBankowy/NazwaBanku", "Fa/Platnosc/RachunekBankowy/OpisRachunku",
		"Fa/Platnosc/RachunekBankowy/RachunekWlasnyBanku", "Fa/Platnosc/RachunekBankowyFaktora",
		"Fa/Platnosc/LinkDoPlatnosci", "Fa/Platnosc/IPKSeF"),
)

type labelGroup map[string]saleLabel

// labelGroupOf gives paths, each under Faktura and prefix, one label
func labelGroupOf(l saleLabel, prefix string, paths []string) labelGroup {
	g := labelGroup{}
	for _, p := range paths {
		full := "Faktura/" + prefix + p
		if p == "Faktura" {
			full = p
		}
		g[full] = l
	}
	return g
}

func readLabels(prefix string, paths ...string) labelGroup {
	return labelGroupOf(saleLabel{kind: saleRead}, prefix, paths)
}

func refusedLabels(reason i18n.Msg, prefix string, paths ...string) labelGroup {
	return labelGroupOf(saleLabel{kind: saleRefused, reason: reason}, prefix, paths)
}

func ignoredLabels(kind saleKind, prefix string, paths ...string) labelGroup {
	return labelGroupOf(saleLabel{kind: kind}, prefix, paths)
}

// joinLabels joins the groups; a path in two groups is a mistake in the table
func joinLabels(groups ...labelGroup) map[string]saleLabel {
	out := map[string]saleLabel{}
	for _, g := range groups {
		for p, l := range g {
			if _, dup := out[p]; dup {
				panic("fa3: sale label given twice: " + p)
			}
			out[p] = l
		}
	}
	return out
}

// saleLabelOf is the label of an element or attribute path ("…/@name") on an
// np II sale; see saleLabelOfKind
func saleLabelOf(path string) (saleLabel, bool) { return saleLabelOfKind(path, saleNP) }

// labelFor is path's own label on a sale of kind
func labelFor(path string, kind saleType) (saleLabel, bool) {
	if l, ok := kindLabels[kind][path]; ok {
		return l, true
	}
	l, ok := saleLabels[path]
	return l, ok
}

// saleLabelOfKind is the label of a path on a sale of kind: its own, else
// the nearest refused or ignored label above it; false when none covers it,
// which only an element outside the schema can be
func saleLabelOfKind(path string, kind saleType) (saleLabel, bool) {
	if l, ok := labelFor(path, kind); ok {
		return l, true
	}
	for p := path; ; {
		i := strings.LastIndex(p, "/")
		if i < 0 {
			return saleLabel{}, false
		}
		p = p[:i]
		if l, ok := labelFor(p, kind); ok && l.kind != saleRead {
			return l, true
		}
	}
}

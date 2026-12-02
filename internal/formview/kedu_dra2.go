package formview

import "github.com/agnieszka-app/aga/internal/kedu"

// the ZUS DRA cz. II of Dz.U. 2026 poz. 518, annex 17, as KEDU 5.7 numbers
// its fields: one page. Its identifier names a year, not a month
func init() {
	register(&Layout{Doc: DocDRA2, Namespace: kedu.Namespace, Symbol: "ZUS DRA cz. II",
		Name:     "DEKLARACJA ROZLICZENIOWA cz. II",
		Subtitle: "DLA OSOBY FIZYCZNEJ WYKONUJĄCEJ DZIAŁALNOŚĆ GOSPODARCZĄ NA MNIEJSZĄ SKALĘ, KTÓRA KORZYSTA Z OBNIŻENIA SKŁADEK NA UBEZPIECZENIA SPOŁECZNE I OPŁACA SKŁADKI WYŁĄCZNIE ZA SIEBIE",
		Pages:    []Page{{Blocks: []Block{dra2I, payerII, dra2III, dra2IV, dra2V}}}})
}

var dra2I = Block{Key: "I", Title: "I. DANE ORGANIZACYJNE", Items: []Item{
	row(code("I", 1, "Identyfikator deklaracji (numer)", 3),
		field("02", "Rok, na który jest ustalona podstawa wymiaru składek na ubezpieczenia emerytalne i rentowe", 4, "I/p2", Year),
		text("I", 5, "Znak i numer decyzji pokontrolnej", 5)),
	row(field("03", "Data nadania (dd / mm / rrrr)", 4, "I/p3", Date), code("I", 4, "Nalepka „R”", 8)),
}}

var dra2III = Block{Key: "III", Title: "III. PODSTAWA WYMIARU SKŁADEK NA UBEZPIECZENIA EMERYTALNE I RENTOWE", Items: []Item{
	row(amount("III", 1, "Przychód z działalności gospodarczej za ubiegły rok kalendarzowy (p.IV.01 + p.IV.03 + p.IV.05)", 6),
		amount("III", 3, "Dochód z działalności gospodarczej za ubiegły rok kalendarzowy (p.IV.02 + p.IV.04 + p.IV.06)", 6)),
	row(amount("III", 2, "Podstawa wymiaru składek na ubezpieczenia emerytalne i rentowe", 6)),
}}

var dra2IV = Block{Key: "IV", Title: "IV. FORMA OPODATKOWANIA OBOWIĄZUJĄCA W UBIEGŁYM ROKU KALENDARZOWYM ORAZ PRZYCHÓD I DOCHÓD", Items: []Item{
	heading("A. Karta podatkowa"),
	row(amount("IV", 1, "Kwota przychodu", 6), amount("IV", 2, "Kwota dochodu", 6)),
	heading("B. Ryczałt od przychodów ewidencjonowanych"),
	row(amount("IV", 3, "Kwota przychodu", 6), amount("IV", 4, "Kwota dochodu", 6)),
	heading("C. Opodatkowanie na zasadach ogólnych (podatek według skali lub podatek liniowy)"),
	row(amount("IV", 5, "Kwota przychodu", 6), amount("IV", 6, "Kwota dochodu", 6)),
}}

var dra2V = statement("V", "V. OŚWIADCZENIE PŁATNIKA SKŁADEK", "Podpis płatnika lub osoby upoważnionej", "Pieczątka płatnika")

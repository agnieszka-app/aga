package formview

import (
	"strconv"

	"github.com/agnieszka-app/aga/internal/kedu"
)

// the ZUS DRA of Dz.U. 2026 poz. 518, annex 16, as KEDU 5.7 numbers its
// fields: block B's field NN is B/pN. The footnote marks of the form are left
// out; fields 02 and 03 of block XIII (signature, stamp) are not in the file
func init() {
	register(&Layout{Doc: DocDRA, Namespace: kedu.Namespace, Symbol: "ZUS DRA", Name: "DEKLARACJA ROZLICZENIOWA", Pages: []Page{
		{Blocks: []Block{draI, payerII, draIII, draIV, draV}},
		{Blocks: []Block{draVI, draVII, draVIII, draIX, draX, draXI1}},
		{Blocks: []Block{draXI2, draXII1}},
		{Blocks: []Block{draXII2, draXIII}},
	}})
}

// p is the key of field n of block b
func p(b string, n int) string { return b + "/p" + strconv.Itoa(n) }

// no is a field number as the form prints it: 01 … 37
func no(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// amount, tick and text are a box of field n of block b
func amount(b string, n int, label string, span int) Box {
	return field(no(n), label, span, p(b, n), Amount)
}

func tick(b string, n int, label string, span int) Box {
	return field(no(n), label, span, p(b, n), Tick)
}

func code(b string, n int, label string, span int) Box {
	return field(no(n), label, span, p(b, n), Code)
}

func count(b string, n int, label string, span int) Box {
	return field(no(n), label, span, p(b, n), Count)
}

func text(b string, n int, label string, span int) Box {
	return field(no(n), label, span, p(b, n), Text)
}

var draI = Block{Key: "I", Title: "I. DANE ORGANIZACYJNE", Items: []Item{
	row(code("I", 1, "Termin przysyłania deklaracji i raportów", 3),
		composite("02", "Identyfikator deklaracji (numer / mm / rrrr)", 5, " ", Part{"I/p2/p1", Code}, Part{"I/p2/p2", Month}),
		text("I", 5, "Znak i numer decyzji pokontrolnej", 4)),
	row(field("03", "Data nadania (dd / mm / rrrr)", 4, "I/p3", Date), code("I", 4, "Nalepka „R”", 8)),
}}

// payerII is block II of every form: the payer
var payerII = Block{Key: "II", Title: "II. DANE IDENTYFIKACYJNE PŁATNIKA SKŁADEK", Items: []Item{
	row(code("II", 1, "Numer NIP (wpisać bez kresek)", 6), code("II", 2, "Numer REGON", 6)),
	row(code("II", 3, "Numer PESEL", 4),
		code("II", 4, "Rodzaj dokumentu: jeśli dowód osobisty, wpisać 1, jeśli paszport - 2", 4),
		text("II", 5, "Seria i numer dokumentu", 4)),
	row(text("II", 6, "Nazwa skrócona", 12)),
	row(text("II", 7, "Nazwisko", 12)),
	row(text("II", 8, "Imię pierwsze", 8), field("09", "Data urodzenia (dd / mm / rrrr)", 4, "II/p9", Date)),
}}

var draIII = Block{Key: "III", Title: "III. INNE INFORMACJE", Items: []Item{
	row(count("III", 1, "Liczba ubezpieczonych", 4),
		code("III", 2, "Wniosek pracodawcy o dofinansowanie składek za osoby niepełnosprawne ze środków PFRON i budżetu państwa", 4),
		field("03", "Stopa procentowa składek na ubezpieczenie wypadkowe (%)", 4, "III/p3", Rate)),
}}

// financed are the rows of a block IV table from field first: the sums, then
// one row per source that finances them, named in each cell as the form does
func financed(first int) []TableRow {
	sources := []string{"", "ubezpieczonych", "płatnika składek", "budżet państwa", "PFRON", "Fundusz Kościelny"}
	var rows []TableRow
	for i, source := range sources {
		n := first + 3*i
		label := ""
		switch i {
		case 0:
			label = "Sumy składek"
		case 1:
			label = "Składki finansowane przez:"
		}
		rows = append(rows, TableRow{Label: label, Cells: []Box{
			amount("IV", n, source, 1), amount("IV", n+1, source, 1),
			amount("IV", n+2, "(p. "+no(n)+" + p. "+no(n+1)+")", 1),
		}})
	}
	return rows
}

var draIV = Block{Key: "IV", Title: "IV. ZESTAWIENIE NALEŻNYCH SKŁADEK NA UBEZPIECZENIA SPOŁECZNE ORAZ ŹRÓDEŁ FINANSOWANIA", Items: []Item{
	{Table: &Table{
		Columns: []string{"Kwota składek na ubezpieczenie emerytalne", "Kwota składek na ubezpieczenia rentowe", "Suma kwot składek na ubezpieczenia emerytalne i rentowe"},
		Rows:    financed(1),
	}},
	{Table: &Table{
		Columns: []string{"Kwota składek na ubezpieczenie chorobowe", "Kwota składek na ubezpieczenie wypadkowe", "Suma kwot składek na ubezpieczenia chorobowe i wypadkowe"},
		Rows:    financed(19),
	}},
	row(amount("IV", 37, "Kwota składek na ubezpieczenia społeczne, które powinien przekazać płatnik składek (p. 06 + p. 09 + p. 24 + p. 27)", 12)),
}}

var draV = Block{Key: "V", Title: "V. ZESTAWIENIE WYPŁACONYCH ŚWIADCZEŃ PODLEGAJĄCYCH ROZLICZENIU W CIĘŻAR SKŁADEK NA UBEZPIECZENIA SPOŁECZNE", Items: []Item{
	row(amount("V", 1, "Kwota wypłaconych świadczeń z ubezpieczenia chorobowego", 6),
		amount("V", 3, "Kwota wypłaconych świadczeń z ubezpieczenia wypadkowego", 6)),
	row(amount("V", 2, "Kwota wynagrodzenia należnego płatnikowi składek od wypłaconych świadczeń z ubezpieczenia chorobowego", 6),
		amount("V", 4, "Kwota wypłaconych świadczeń finansowanych z FUS", 6)),
	row(amount("V", 5, "Łączna kwota do potrącenia (p. 01 + p. 02 + p. 03 + p. 04)", 12)),
}}

var draVI = Block{Key: "VI", Title: "VI. ZESTAWIENIE NALEŻNYCH SKŁADEK NA UBEZPIECZENIE ZDROWOTNE", Items: []Item{
	row(amount("VI", 1, "Kwota należnych składek finansowana przez płatnika składek", 12)),
	row(amount("VI", 2, "Kwota należnych składek finansowana przez ubezpieczonych", 12)),
	row(amount("VI", 3, "Kwota należnych składek finansowana przez Fundusz Kościelny", 12)),
	row(amount("VI", 4, "Kwota należnych składek finansowana z budżetu państwa bezpośrednio do ZUS", 12)),
	row(amount("VI", 5, "Kwota należnych składek do przekazania przez płatnika składek (p. 01 + p. 02)", 12)),
	row(amount("VI", 6, "Kwota należnego wynagrodzenia dla płatnika składek", 12)),
	row(amount("VI", 7, "Kwota do zapłaty (p. 05 – p. 06)", 12)),
}}

var draVII = Block{Key: "VII", Title: "VII. ZESTAWIENIE NALEŻNYCH SKŁADEK NA FP I FS ORAZ FGŚP", Items: []Item{
	row(amount("VII", 1, "Kwota należnych składek na Fundusz Pracy i Fundusz Solidarnościowy", 6),
		amount("VII", 2, "Kwota należnych składek na Fundusz Gwarantowanych Świadczeń Pracowniczych", 6)),
	row(amount("VII", 3, "Kwota do zapłaty (p. 01 + p. 02)", 12)),
}}

var draVIII = Block{Key: "VIII", Title: "VIII. ZESTAWIENIE NALEŻNYCH SKŁADEK NA FUNDUSZ EMERYTUR POMOSTOWYCH", Items: []Item{
	row(count("VIII", 1, "Liczba pracowników, za których jest opłacana składka na Fundusz Emerytur Pomostowych", 4),
		count("VIII", 2, "Liczba stanowisk pracy w szczególnych warunkach lub o szczególnym charakterze", 4),
		amount("VIII", 3, "Suma należnych składek na Fundusz Emerytur Pomostowych", 4)),
}}

var draIX = Block{Key: "IX", Title: "IX. ZESTAWIENIE NALEŻNYCH SKŁADEK DO ZWROTU/ZAPŁATY (p. IV.37 + p. VI.07 + p. VII.03 + p. VIII.03 – p. V.05)", Items: []Item{
	row(amount("IX", 1, "Kwota do zwrotu przez ZUS", 6), amount("IX", 2, "Kwota do zapłaty", 6)),
}}

var draX = Block{Key: "X", Title: "X. DEKLARACJA DOCHODU (wypełniają osoby, które opłacają składki wyłącznie za siebie)", Items: []Item{
	row(composite("01", "Kod tytułu ubezpieczenia", 12, " ", Part{"X/p1/p1", Code}, Part{"X/p1/p2", Code}, Part{"X/p1/p3", Code})),
	row(amount("X", 2, "Podstawa wymiaru składek na ubezpieczenia emerytalne i rentowe", 6),
		amount("X", 3, "Podstawa wymiaru składek na ubezpieczenie chorobowe", 6)),
	row(amount("X", 4, "Podstawa wymiaru składek na ubezpieczenie wypadkowe", 6),
		amount("X", 5, "Podstawa wymiaru składek na ubezpieczenie zdrowotne", 6)),
	row(code("X", 6, "Informacja o przekroczeniu rocznej podstawy wymiaru składek na ubezpieczenia emerytalne i rentowe", 12)),
}}

const draXITitle = "XI. FORMA OPODATKOWANIA OBOWIĄZUJĄCA W DANYM MIESIĄCU ORAZ PRZYCHÓD I DOCHÓD Z DZIAŁALNOŚCI GOSPODARCZEJ DLA CELÓW WYLICZENIA SKŁADKI MIESIĘCZNEJ NA UBEZPIECZENIE ZDROWOTNE"

const (
	monthIncome = "Kwota dochodu uzyskanego w miesiącu bezpośrednio poprzedzającym miesiąc, za który dokonywane jest rozliczenie"
	healthBase  = "Podstawa wymiaru składki na ubezpieczenie zdrowotne"
	healthDue   = "Kwota należnej składki"
)

// healthItems are the rows of the month's health contribution by form of
// taxation (DRA XI, RCA III.E: fields 01–20 of block b), which each form
// splits between its pages where it does
func healthItems(b string) []Item {
	return []Item{
		row(tick(b, 1, "Forma opodatkowania: zasady ogólne – podatek według skali", 12)),
		row(amount(b, 2, monthIncome, 4), amount(b, 3, healthBase, 4), amount(b, 4, healthDue, 4)),
		row(tick(b, 5, "Forma opodatkowania: zasady ogólne – podatek liniowy", 12)),
		row(amount(b, 6, monthIncome, 4), amount(b, 7, healthBase, 4), amount(b, 8, healthDue, 4)),
		row(tick(b, 9, "Forma opodatkowania: karta podatkowa", 12)),
		row(amount(b, 10, healthBase, 6), amount(b, 11, healthDue, 6)),
		row(tick(b, 12, "Forma opodatkowania: ryczałt od przychodów ewidencjonowanych", 12)),
		row(amount(b, 13, "Suma przychodów w bieżącym roku kalendarzowym", 12)),
		row(tick(b, 14, "Deklaracja opłacania składek na podstawie przychodów uzyskanych w poprzednim roku kalendarzowym (zaznacz X, jeśli chcesz ustalać składkę na ubezpieczenie zdrowotne na podstawie przychodów uzyskanych w poprzednim roku kalendarzowym)", 12)),
		row(amount(b, 15, "Kwota przychodów z działalności gospodarczej uzyskanych w ubiegłym roku kalendarzowym (podaj w przypadku zaznaczenia p. 14)", 4),
			amount(b, 16, healthBase, 4), amount(b, 17, healthDue, 4)),
		row(tick(b, 18, "Bez formy opodatkowania", 12)),
		row(amount(b, 19, healthBase, 6), amount(b, 20, healthDue, 6)),
	}
}

var draXI1 = Block{Key: "XI", Title: draXITitle, Items: healthItems("XI")[:6]}

var draXI2 = Block{Key: "XI", Title: draXITitle, Continued: true, Items: healthItems("XI")[6:]}

const draXIITitle = "XII. ROCZNE ROZLICZENIE SKŁADKI NA UBEZPIECZENIE ZDROWOTNE"

const (
	yearIncome   = "Kwota dochodu osiągniętego z działalności gospodarczej w roku, którego dotyczy roczne rozliczenie"
	assetsSold   = "Przy ustalaniu rocznej podstawy wymiaru składki zostały uwzględnione przychody i koszty uzyskania tych przychodów związane z odpłatnym zbyciem składników majątku (środki trwałe i wartości niematerialne i prawne)"
	annualBase   = "Roczna podstawa wymiaru składki"
	annualDue    = "Roczna składka"
	monthlyTotal = "Suma miesięcznych należnych składek wynikająca ze złożonych dokumentów za rok, którego dotyczy roczne rozliczenie"
)

// annualItems are the rows of the annual health settlement (DRA XII, RCA
// III.F: fields 01–29 of block b); both forms turn the page after field 20,
// before the ryczałt (annualSplit)
func annualItems(b string) []Item {
	topUp := func(top int) Item {
		return row(amount(b, top, "Kwota do dopłaty (p. "+no(top-2)+" – p. "+no(top-1)+")", 6),
			amount(b, top+1, "Kwota do zwrotu (p. "+no(top-1)+" – p. "+no(top-2)+")", 6))
	}
	return []Item{
		row(field("01", "Rozliczenie składki zdrowotnej za rok", 4, p(b, 1), Year)),
		row(tick(b, 2, "Zmiana formy opodatkowania od stycznia 2022 roku", 6), tick(b, 3, "Zmiana formy opodatkowania od lipca 2022 roku", 6)),
		row(tick(b, 4, "Forma opodatkowania: zasady ogólne – podatek według skali", 12)),
		row(amount(b, 5, yearIncome, 12)),
		row(tick(b, 6, assetsSold, 12)),
		row(amount(b, 7, "Kwota należnego podatku za rok, za który dokonywane jest roczne rozliczenie", 12)),
		row(amount(b, 8, annualBase, 12)),
		row(amount(b, 9, annualDue, 12)),
		row(amount(b, 10, monthlyTotal, 12)),
		topUp(11),
		row(tick(b, 13, "Forma opodatkowania: zasady ogólne – podatek liniowy", 12)),
		row(amount(b, 14, yearIncome, 12)),
		row(tick(b, 15, assetsSold, 12)),
		row(amount(b, 16, annualBase, 12)),
		row(amount(b, 17, annualDue, 12)),
		row(amount(b, 18, monthlyTotal, 12)),
		topUp(19),
		row(tick(b, 21, "Forma opodatkowania: ryczałt od przychodów ewidencjonowanych", 12)),
		row(amount(b, 22, "Kwota przychodów osiągniętych z działalności gospodarczej w roku, którego dotyczy roczne rozliczenie", 12)),
		row(amount(b, 23, annualBase, 12)),
		row(amount(b, 24, annualDue, 12)),
		row(amount(b, 25, monthlyTotal, 12)),
		topUp(26),
		heading("ŁĄCZNA KWOTA DO DOPŁATY ALBO DO ZWROTU Z ROZLICZENIA ROCZNEGO"),
		row(amount(b, 28, "Łączna kwota do dopłaty", 6), amount(b, 29, "Łączna kwota do zwrotu", 6)),
	}
}

// annualSplit is where annualItems turn the page: after field 20
const annualSplit = 17

var draXII1 = Block{Key: "XII", Title: draXIITitle, Items: annualItems("XII")[:annualSplit]}

var draXII2 = Block{Key: "XII", Title: draXIITitle, Continued: true, Items: annualItems("XII")[annualSplit:]}

// statement is the payer's statement closing a form (DRA XIII, RCA IV, DRA
// cz. II V): the date is in the file, the signature and the stamp, labelled as
// each form labels them, are not
func statement(b, title, signature, stamp string) Block {
	return Block{Key: b, Title: title, Items: []Item{
		row(field("01", "Data wypełnienia (dd / mm / rrrr)", 4, p(b, 1), Date),
			Box{No: "02", Label: signature, Span: 4}, Box{No: "03", Label: stamp, Span: 4}),
	}}
}

// the signature and the stamp of the DRA and the RCA
const (
	payerSignature = "Podpis płatnika składek lub osoby upoważnionej"
	payerStamp     = "Pieczątka płatnika składek"
)

var draXIII = statement("XIII", "XIII. OŚWIADCZENIE PŁATNIKA SKŁADEK", payerSignature, payerStamp)

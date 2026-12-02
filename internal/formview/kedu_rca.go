package formview

import "github.com/agnieszka-app/aga/internal/kedu"

// the ZUS RCA of Dz.U. 2026 poz. 518, annex 12, as KEDU 5.7 numbers its
// fields. Blocks III.A to III.F are one insured person's report, drawn once
// per report however the file packs them
func init() {
	register(&Layout{Doc: DocRCA, Namespace: kedu.Namespace, Symbol: "ZUS RCA", Name: "IMIENNY RAPORT MIESIĘCZNY O NALEŻNYCH SKŁADKACH I WYPŁACONYCH ŚWIADCZENIACH", Pages: []Page{
		{Blocks: []Block{rcaI, payerII, rcaIIIA, rcaIIIB, rcaIIIC, rcaIIID, rcaIIIE1}},
		{Blocks: []Block{rcaIIIE2, rcaIIIF1}},
		{Blocks: []Block{rcaIIIF2, rcaIV}},
	}})
}

var rcaI = Block{Key: "I", Title: "I. DANE ORGANIZACYJNE", Items: []Item{
	row(composite("01", "Identyfikator raportu (numer / mm / rrrr)", 6, " ", Part{"I/p1/p1", Code}, Part{"I/p1/p2", Month})),
}}

var rcaIIIA = Block{Key: "III/A", Title: "III.A. DANE IDENTYFIKACYJNE OSOBY UBEZPIECZONEJ", Repeated: true, Items: []Item{
	row(text("III/A", 1, "Nazwisko", 12)),
	row(text("III/A", 2, "Imię pierwsze", 7), code("III/A", 3, "Typ", 1), code("III/A", 4, "Identyfikator", 4)),
}}

var rcaIIIB = Block{Key: "III/B", Title: "III.B. ZESTAWIENIE NALEŻNYCH SKŁADEK NA UBEZPIECZENIA SPOŁECZNE", Repeated: true, Items: []Item{
	row(composite("01", "Kod tytułu ubezpieczenia", 4, " ", Part{"III/B/p1/p1", Code}, Part{"III/B/p1/p2", Code}, Part{"III/B/p1/p3", Code}),
		code("III/B", 2, "Informacja o przekroczeniu rocznej podstawy wymiaru składek na ubezpieczenia emerytalne i rentowe", 5),
		composite("03", "Wymiar czasu pracy", 3, "/", Part{"III/B/p3/p1", Code}, Part{"III/B/p3/p2", Code})),
	heading("Podstawa wymiaru składki"),
	row(amount("III/B", 4, "emerytalne i rentowe", 6), amount("III/B", 5, "chorobowe", 3), amount("III/B", 6, "wypadkowe", 3)),
	{Table: &Table{
		Columns: []string{"emerytalne", "rentowe", "chorobowe", "wypadkowe"},
		Rows:    rcaFinanced(),
	}},
	row(amount("III/B", 27, "Kwota obniżenia podstawy wymiaru składek na ubezpieczenia społeczne z tytułu opłacania składki w ramach pracowniczego programu emerytalnego", 12)),
	row(amount("III/B", 28, "Kwota wpłaty w ramach pracowniczego planu kapitałowego finansowana przez płatnika składek", 6),
		amount("III/B", 29, "Łączna kwota składek (suma od p. 07 do p. 26)", 6)),
}}

// rcaFinanced are the rows of block III.B's table: fields 07 to 26, four per
// source that finances the contributions
func rcaFinanced() []TableRow {
	var rows []TableRow
	for i, source := range []string{"ubezpieczonego", "płatnika składek", "budżet państwa", "PFRON", "Fundusz Kościelny"} {
		n := 7 + 4*i
		rows = append(rows, TableRow{Label: "Składka finansowana przez: " + source, Cells: []Box{
			amount("III/B", n, "", 1), amount("III/B", n+1, "", 1), amount("III/B", n+2, "", 1), amount("III/B", n+3, "", 1),
		}})
	}
	return rows
}

var rcaIIIC = Block{Key: "III/C", Title: "III.C. ZESTAWIENIE NALEŻNYCH SKŁADEK NA UBEZPIECZENIE ZDROWOTNE", Repeated: true, Items: []Item{
	row(amount("III/C", 1, "Podstawa wymiaru składki", 12)),
	row(amount("III/C", 2, "Kwota należnej składki finansowana przez płatnika składek", 6),
		amount("III/C", 3, "Kwota należnej składki finansowana z budżetu państwa bezpośrednio do ZUS", 6)),
	row(amount("III/C", 4, "Kwota należnej składki finansowana przez ubezpieczonego", 6),
		amount("III/C", 5, "Kwota należnej składki finansowana przez Fundusz Kościelny", 6)),
}}

var rcaIIID = Block{Key: "III/D", Title: "III.D. ZESTAWIENIE WYPŁACONYCH ŚWIADCZEŃ FINANSOWANYCH Z BUDŻETU PAŃSTWA", Repeated: true, Items: []Item{
	row(amount("III/D", 1, "Kwota wypłaconego zasiłku rodzinnego", 6), amount("III/D", 2, "Kwota wypłaconego zasiłku wychowawczego", 6)),
	row(amount("III/D", 3, "Kwota wypłaconego zasiłku pielęgnacyjnego", 6), amount("III/D", 4, "Łączna kwota wypłaconych zasiłków (p. 01 + p. 02 + p. 03)", 6)),
}}

const rcaIIIETitle = "III.E. FORMA OPODATKOWANIA OBOWIĄZUJĄCA W DANYM MIESIĄCU ORAZ PRZYCHÓD I DOCHÓD Z DZIAŁALNOŚCI GOSPODARCZEJ DLA CELÓW WYLICZENIA SKŁADKI MIESIĘCZNEJ NA UBEZPIECZENIE ZDROWOTNE"

var rcaIIIE1 = Block{Key: "III/E", Title: rcaIIIETitle, Repeated: true, Items: healthItems("III/E")[:2]}

var rcaIIIE2 = Block{Key: "III/E", Title: rcaIIIETitle, Repeated: true, Continued: true, Items: healthItems("III/E")[2:]}

const rcaIIIFTitle = "III.F. ROCZNE ROZLICZENIE SKŁADKI NA UBEZPIECZENIE ZDROWOTNE"

var rcaIIIF1 = Block{Key: "III/F", Title: rcaIIIFTitle, Repeated: true, Items: annualItems("III/F")[:annualSplit]}

var rcaIIIF2 = Block{Key: "III/F", Title: rcaIIIFTitle, Repeated: true, Continued: true, Items: annualItems("III/F")[annualSplit:]}

var rcaIV = statement("IV", "IV. OŚWIADCZENIE PŁATNIKA SKŁADEK", payerSignature, payerStamp)

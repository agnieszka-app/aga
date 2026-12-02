package fa3

import (
	"fmt"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const purchaseKSeF = "1234563218-20261003-0A1B2C3D4E5F-01"

func readPurchase(t *testing.T, xml string) books.DomesticPurchase {
	t.Helper()
	p, err := ReadPurchase([]byte(xml), purchaseKSeF, "biuro.xml")
	require.NoError(t, err)
	assert.Empty(t, p.Validate(), "the books take it")
	return p
}

func purchaseXML(t *testing.T) string { return golden(t, "purchase-two-rates") }

// lineSummary is a line as "rate net vat"
func lineSummary(lines []books.PurchaseLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.VATRate+" "+l.Net.StringFixed(2)+" "+l.VAT.StringFixed(2))
	}
	return out
}

func TestReadPurchase(t *testing.T) {
	p := readPurchase(t, purchaseXML(t))
	assert.Equal(t, books.SchemaDomesticPurchase, p.Schema)
	assert.Equal(t, "FV/0412/09/2026", p.Number)
	assert.Equal(t, books.NewDate(2026, 10, 2), p.IssueDate)
	require.NotNil(t, p.SaleDate)
	assert.Equal(t, books.NewDate(2026, 9, 30), *p.SaleDate)
	assert.Nil(t, p.ReceivedDate, "the books take it from the KSeF number")
	assert.Equal(t, purchaseKSeF, p.KSeFNumber)
	assert.Equal(t, books.DomesticSupplier{Name: "Biuro Rachunkowe Sp. z o.o.", NIP: "1234563218", Address: "ul. Długa 5, 00-002 Warszawa"}, p.Supplier)
	assert.Equal(t, "PLN", p.Currency)
	assert.False(t, p.CashMethod)
	assert.Nil(t, p.Corrects)
	assert.Nil(t, p.PLN)

	// two lines at 23% round to 76.67 each, the invoice says 153.33: the
	// grosz goes to the first of the largest lines
	assert.Equal(t, []string{"23 333.33 76.66", "23 333.33 76.67", "8 100.00 8.00", "zw 50.00 0.00"}, lineSummary(p.Lines))
	assert.Equal(t, "Prowadzenie księgowości, wrzesień 2026", p.Lines[0].Name)
	assert.Equal(t, "usł.", p.Lines[0].Unit)
	require.NotNil(t, p.Lines[2].Quantity)
	assert.Equal(t, "2", p.Lines[2].Quantity.String())
	assert.Equal(t, "50.00", p.Lines[2].NetPrice.StringFixed(2))
	assert.Equal(t, "816.66", p.NetTotal.StringFixed(2))
	assert.Equal(t, "161.33", p.VATTotal.StringFixed(2))
	assert.Equal(t, "977.99", p.GrossTotal.StringFixed(2))
	assert.Equal(t, []books.DocumentPayment{{Date: books.NewDate(2026, 10, 3), Amount: p.GrossTotal}}, p.Payments)
	assert.Equal(t, "biuro.xml", p.Source.File)
	assert.Len(t, p.Source.SHA256, 64)
}

func TestReadPurchaseVariants(t *testing.T) {
	xml := purchaseXML(t)

	t.Run("0 KR and metoda kasowa", func(t *testing.T) {
		v := replaceOnce(t, xml, "<P_12>zw</P_12>", "<P_12>0 KR</P_12>")
		v = replaceOnce(t, v, "<P_13_7>50.00</P_13_7>", "<P_13_6_1>50.00</P_13_6_1>")
		v = replaceOnce(t, v, "<P_16>2</P_16>", "<P_16>1</P_16>")
		p := readPurchase(t, v)
		assert.Equal(t, "0 50.00 0.00", lineSummary(p.Lines)[3])
		assert.True(t, p.CashMethod)
	})

	t.Run("EUR with a printed rate", func(t *testing.T) {
		v := replaceOnce(t, xml, "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>")
		v = replaceOnce(t, v, "<P_14_1>153.33</P_14_1>", "<P_14_1>153.33</P_14_1>\n    <P_14_1W>651.65</P_14_1W>")
		v = replaceOnce(t, v, "<P_14_2>8.00</P_14_2>", "<P_14_2>8.00</P_14_2>\n    <P_14_2W>34.00</P_14_2W>")
		v = strings.ReplaceAll(v, "</P_12>", "</P_12>\n      <KursWaluty>4.2500</KursWaluty>")
		p := readPurchase(t, v)
		require.NotNil(t, p.PLN)
		assert.Equal(t, "4.25", p.PLN.Rate.String())
		assert.Equal(t, "685.65", p.PLN.VATTotal.StringFixed(2))
	})

	t.Run("priced gross: one line per rate", func(t *testing.T) {
		v := strings.ReplaceAll(xml, "<P_11>", "<P_11A>")
		v = strings.ReplaceAll(v, "</P_11>", "</P_11A>")
		p := readPurchase(t, v)
		assert.Equal(t, []string{"23 666.66 153.33", "8 100.00 8.00", "zw 50.00 0.00"}, lineSummary(p.Lines))
		assert.Equal(t, `Prowadzenie księgowości, wrzesień 2026; Kadry i płace, wrzesień 2026; Książka "Ryczałt 2026"; Szkolenie zawodowe`, p.Lines[0].Name)
		assert.Equal(t, "977.99", p.GrossTotal.StringFixed(2))
	})

	t.Run("a correction: the differences per rate", func(t *testing.T) {
		v := replaceOnce(t, xml, "<RodzajFaktury>VAT</RodzajFaktury>", `<RodzajFaktury>KOR</RodzajFaktury>
    <PrzyczynaKorekty>rabat</PrzyczynaKorekty>
    <DaneFaKorygowanej>
      <DataWystFaKorygowanej>2026-09-02</DataWystFaKorygowanej>
      <NrFaKorygowanej>FV/0300/08/2026</NrFaKorygowanej>
      <NrKSeF>1</NrKSeF>
      <NrKSeFFaKorygowanej>1234563218-20260902-0A1B2C3D4E5F-01</NrKSeFFaKorygowanej>
    </DaneFaKorygowanej>`)
		v = replaceOnce(t, v, "<P_13_1>666.66</P_13_1>\n    <P_14_1>153.33</P_14_1>\n    <P_13_2>100.00</P_13_2>\n    <P_14_2>8.00</P_14_2>\n    <P_13_7>50.00</P_13_7>",
			"<P_13_1>-100.00</P_13_1>\n    <P_14_1>-23.00</P_14_1>")
		p := readPurchase(t, v)
		assert.Equal(t, &books.CorrectedDoc{Number: "FV/0300/08/2026", IssueDate: books.NewDate(2026, 9, 2)}, p.Corrects)
		assert.Equal(t, []string{"23 -100.00 -23.00"}, lineSummary(p.Lines))
		assert.Equal(t, "correction of invoice FV/0300/08/2026", p.Lines[0].Name)
		assert.Empty(t, p.Payments, "a correction lists no payments")
	})

	t.Run("one delivery date for all lines", func(t *testing.T) {
		v := replaceOnce(t, xml, "    <P_6>2026-09-30</P_6>\n", "")
		v = strings.ReplaceAll(v, "<P_7>", "<P_6A>2026-09-15</P_6A>\n      <P_7>")
		p := readPurchase(t, v)
		require.NotNil(t, p.SaleDate)
		assert.Equal(t, books.NewDate(2026, 9, 15), *p.SaleDate)

		v = replaceOnce(t, xml, "    <P_6>2026-09-30</P_6>\n", "")
		p = readPurchase(t, v)
		assert.Nil(t, p.SaleDate, "no date: the issue date")
	})

	t.Run("paid in parts", func(t *testing.T) {
		v := replaceOnce(t, xml, "<Zaplacono>1</Zaplacono>\n      <DataZaplaty>2026-10-03</DataZaplaty>",
			"<ZnacznikZaplatyCzesciowej>1</ZnacznikZaplatyCzesciowej>\n      <ZaplataCzesciowa><KwotaZaplatyCzesciowej>500.00</KwotaZaplatyCzesciowej><DataZaplatyCzesciowej>2026-10-03</DataZaplatyCzesciowej></ZaplataCzesciowa>")
		p := readPurchase(t, v)
		require.Len(t, p.Payments, 1)
		assert.Equal(t, books.NewDate(2026, 10, 3), p.Payments[0].Date)
		assert.Equal(t, "500.00", p.Payments[0].Amount.StringFixed(2))
	})
}

func TestReadPurchaseCannotBook(t *testing.T) {
	xml := purchaseXML(t)
	tests := []struct {
		name, old, new, want string
	}{
		{"advance invoice", "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>ZAL</RodzajFaktury>", "it is a ZAL invoice"},
		{"settlement of an advance", "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>ROZ</RodzajFaktury>", "it is a ROZ invoice"},
		{"margin scheme", "<P_PMarzyN>1</P_PMarzyN>", "<P_PMarzy>1</P_PMarzy>", "margin scheme"},
		{"domestic reverse charge", "<P_15>", "<P_13_10>10.00</P_13_10>\n    <P_15>", "the domestic reverse charge (oo) (Fa/P_13_10)"},
		{"np I", "<P_15>", "<P_13_8>10.00</P_13_8>\n    <P_15>", "services outside Poland (np I)"},
		{"np II", "<P_15>", "<P_13_9>10.00</P_13_9>\n    <P_15>", "(np II)"},
		{"0 WDT", "<P_15>", "<P_13_6_2>10.00</P_13_6_2>\n    <P_15>", "0% intra-Community supply (0 WDT)"},
		{"0 EX", "<P_15>", "<P_13_6_3>10.00</P_13_6_3>\n    <P_15>", "0% export (0 EX)"},
		{"old rate on a line", "<P_12>8</P_12>", "<P_12>7</P_12>", `line 3 has VAT rate "7"`},
		{"oo on a line", "<P_12>8</P_12>", "<P_12>oo</P_12>", `line 3 has VAT rate "oo"`},
		{"np II on a line", "<P_12>8</P_12>", "<P_12>np II</P_12>", `line 3 has VAT rate "np II"`},
		{"lines not adding up", "<P_13_1>666.66</P_13_1>", "<P_13_1>600.00</P_13_1>", "the lines at 23 add up to 666.66, Fa/P_13_1 says 600.00"},
		{"another namespace", "http://crd.gov.pl/wzor/2025/06/25/13775/", "http://crd.gov.pl/wzor/2023/06/29/12648/", "is not an FA(3) invoice"},
		{"malformed", "</Faktura>", "", "read the FA(3) XML"},
		{"bad issue date", "<P_1>2026-10-02</P_1>", "<P_1>02.10.2026</P_1>", "Fa/P_1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadPurchase([]byte(replaceOnce(t, xml, tt.old, tt.new)), purchaseKSeF, "biuro.xml")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}

	t.Run("an additional buyer", func(t *testing.T) {
		const other = "<Podmiot3><DaneIdentyfikacyjne><NIP>5555555555</NIP><Nazwa>Wspólnik</Nazwa></DaneIdentyfikacyjne><Rola>4</Rola>%s</Podmiot3>\n  <Fa>"
		for _, share := range []string{"<Udzial>50</Udzial>", ""} {
			v := replaceOnce(t, xml, "<Fa>", fmt.Sprintf(other, share))
			_, err := ReadPurchase([]byte(v), purchaseKSeF, "biuro.xml")
			assert.ErrorContains(t, err, "Podmiot3[1] is an additional buyer (Rola 4): you bought a share")
		}
	})

	t.Run("a third party in another role still books", func(t *testing.T) {
		v := replaceOnce(t, xml, "<Fa>", "<Podmiot3><DaneIdentyfikacyjne><NIP>5555555555</NIP><Nazwa>Płatnik</Nazwa></DaneIdentyfikacyjne><Rola>6</Rola></Podmiot3>\n  <Fa>")
		_, err := ReadPurchase([]byte(v), purchaseKSeF, "biuro.xml")
		assert.NoError(t, err)
	})

	t.Run("lines on different dates", func(t *testing.T) {
		v := replaceOnce(t, xml, "    <P_6>2026-09-30</P_6>\n", "")
		v = replaceOnce(t, v, "<P_7>Prowadzenie", "<P_6A>2026-09-15</P_6A>\n      <P_7>Prowadzenie")
		v = replaceOnce(t, v, "<P_7>Kadry", "<P_6A>2026-09-20</P_6A>\n      <P_7>Kadry")
		_, err := ReadPurchase([]byte(v), purchaseKSeF, "biuro.xml")
		assert.ErrorContains(t, err, "its lines were delivered on 2 different dates")
	})

	t.Run("a foreign currency without a rate", func(t *testing.T) {
		v := replaceOnce(t, xml, "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>")
		_, err := ReadPurchase([]byte(v), purchaseKSeF, "biuro.xml")
		assert.ErrorContains(t, err, "needs one exchange rate on its lines (FaWiersz/KursWaluty), it has 0")
	})
}

// rowSummary is a row as "line name gtu pkwiu cn unit"
func rowSummary(rows []books.InvoiceRow) []string {
	var out []string
	for _, r := range rows {
		unit := "-"
		if r.UnitNetPLN != nil {
			unit = r.UnitNetPLN.StringFixed(2)
		}
		out = append(out, fmt.Sprintf("%d %s %s %s %s %s", r.Line, r.Name, r.GTU, r.PKWiU, r.CN, unit))
	}
	return out
}

func TestPurchaseRows(t *testing.T) {
	xml := purchaseXML(t)
	rows := func(t *testing.T, v string) []books.InvoiceRow {
		t.Helper()
		p := readPurchase(t, v)
		rows, err := PurchaseRows([]byte(v), p.Lines)
		require.NoError(t, err)
		return rows
	}

	t.Run("priced net: row i is line i, with its codes", func(t *testing.T) {
		v := replaceOnce(t, xml, "<P_7>Prowadzenie księgowości, wrzesień 2026</P_7>",
			"<P_7>Prowadzenie księgowości, wrzesień 2026</P_7>\n      <PKWiU>69.20.2</PKWiU>\n      <CN>4901</CN>")
		v = replaceOnce(t, v, "<NrWierszaFa>1</NrWierszaFa>", "<NrWierszaFa>1</NrWierszaFa>\n      <GTU>GTU_12</GTU>")
		// the book's unit price left out: its net over its quantity
		v = replaceOnce(t, v, "<P_9A>50.00</P_9A>\n      <P_11>100.00</P_11>", "<P_11>100.00</P_11>")
		got := rows(t, v)
		assert.Equal(t, []string{
			"0 Prowadzenie księgowości, wrzesień 2026 GTU_12 69.20.2 4901 333.33",
			"1 Kadry i płace, wrzesień 2026    333.33",
			`2 Książka "Ryczałt 2026"    50.00`,
			"3 Szkolenie zawodowe    50.00",
		}, rowSummary(got))
		assert.False(t, got[0].Correction)
	})

	t.Run("priced gross: the rows of a rate are its line, the price over 1 + the rate", func(t *testing.T) {
		v := strings.ReplaceAll(xml, "<P_11>", "<P_11A>")
		v = strings.ReplaceAll(v, "</P_11>", "</P_11A>")
		v = strings.ReplaceAll(v, "<P_9A>", "<P_9B>")
		v = strings.ReplaceAll(v, "</P_9A>", "</P_9B>")
		got := rows(t, v)
		assert.Equal(t, []string{
			"0 Prowadzenie księgowości, wrzesień 2026    271.00",
			"0 Kadry i płace, wrzesień 2026    271.00",
			`1 Książka "Ryczałt 2026"    46.30`,
			"2 Szkolenie zawodowe    50.00",
		}, rowSummary(got))

		// without a unit price: the gross over the quantity
		v = strings.ReplaceAll(v, "<P_9B>50.00</P_9B>\n      <P_11A>100.00</P_11A>", "<P_11A>100.00</P_11A>")
		assert.Equal(t, `1 Książka "Ryczałt 2026"    46.30`, rowSummary(rows(t, v))[2])
	})

	t.Run("a correction: the rows of a rate are its line", func(t *testing.T) {
		v := replaceOnce(t, xml, "<RodzajFaktury>VAT</RodzajFaktury>", `<RodzajFaktury>KOR</RodzajFaktury>
    <PrzyczynaKorekty>rabat</PrzyczynaKorekty>
    <DaneFaKorygowanej>
      <DataWystFaKorygowanej>2026-09-02</DataWystFaKorygowanej>
      <NrFaKorygowanej>FV/0300/08/2026</NrFaKorygowanej>
      <NrKSeF>1</NrKSeF>
      <NrKSeFFaKorygowanej>1234563218-20260902-0A1B2C3D4E5F-01</NrKSeFFaKorygowanej>
    </DaneFaKorygowanej>`)
		v = replaceOnce(t, v, "<P_13_1>666.66</P_13_1>\n    <P_14_1>153.33</P_14_1>\n    <P_13_2>100.00</P_13_2>\n    <P_14_2>8.00</P_14_2>\n    <P_13_7>50.00</P_13_7>",
			"<P_13_1>-100.00</P_13_1>\n    <P_14_1>-23.00</P_14_1>")
		got := rows(t, v)
		require.Len(t, got, 4)
		assert.Equal(t, []int{0, 0, -1, -1}, []int{got[0].Line, got[1].Line, got[2].Line, got[3].Line}, "rates without a line go into none")
		assert.True(t, got[0].Correction)
	})

	t.Run("in EUR, at the rows' rate", func(t *testing.T) {
		v := strings.ReplaceAll(xml, "<P_12>23</P_12>", "<P_12>23</P_12>\n      <KursWaluty>4.2500</KursWaluty>")
		v = replaceOnce(t, v, "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>")
		got, err := PurchaseRows([]byte(v), readPurchase(t, xml).Lines)
		require.NoError(t, err)
		assert.Equal(t, "1416.65", got[0].UnitNetPLN.StringFixed(2))
		assert.Nil(t, got[2].UnitNetPLN, "a row without its rate")
	})
}

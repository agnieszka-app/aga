package fa3

import (
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// infakt is the anonymized invoice inFakt issued, as KSeF keeps it
func infakt(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/real/infakt.xml")
	require.NoError(t, err)
	return string(data)
}

func refusalOf(t *testing.T, err error) *SaleRefusal {
	t.Helper()
	var ref *SaleRefusal
	require.ErrorAs(t, err, &ref)
	return ref
}

func TestReadSale_InFakt(t *testing.T) {
	data := []byte(infakt(t))
	got, err := ReadSale(data, "001-092026-1.xml")
	require.NoError(t, err)

	inv := got.Invoice
	assert.Equal(t, books.SchemaSaleInvoice, inv.Schema)
	assert.Equal(t, "001/092026/1", inv.Number)
	assert.Equal(t, "2026-10-05", inv.IssueDate.String())
	assert.Equal(t, "2026-09-01", inv.ServicePeriod.From.String())
	assert.Equal(t, "2026-09-30", inv.ServicePeriod.To.String())
	assert.Equal(t, "EUR", inv.Currency)
	assert.Equal(t, books.Party{Name: "Jan Kowalski", NIP: "5555555555", Address: "ul. Prosta 1/2, 00-001 Warszawa"}, inv.Seller)
	assert.Equal(t, books.Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789012", Address: "Gedimino pr. 1, LT-01103 Vilnius"}, inv.Buyer)
	require.Len(t, inv.Items, 1)
	assert.Equal(t, "Usługi tworzenia oprogramowania / Software development services", inv.Items[0].Name)
	assert.Equal(t, "", inv.Items[0].Unit)
	assert.Equal(t, "1", inv.Items[0].Quantity.String())
	assert.Equal(t, "8000.00", inv.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "8000.00", inv.NetTotal.StringFixed(2))
	assert.Equal(t, books.VATReverseCharge, inv.VATTreatment)
	require.NotNil(t, inv.Payment)
	assert.Equal(t, "2026-10-19", inv.Payment.DueDate.String())
	assert.Equal(t, "61109010140000071219812874", inv.Payment.BankAccount)
	assert.Equal(t, "001-092026-1.xml", inv.Source.File)
	assert.Len(t, inv.Source.SHA256, 64)
	assert.Empty(t, inv.Validate())

	assert.True(t, got.CashAccounting, "inFakt writes P_16 1")
	assert.Empty(t, got.Ignored, "inFakt writes nothing worth showing beyond what the books keep")
	assert.Empty(t, got.Rewritten)
}

// an invoice aga wrote reads the same through ReadSale as through the strict
// reader
func TestReadSale_SameAsParseForAgasInvoices(t *testing.T) {
	for _, name := range []string{"one-item", "several-items", "with-contact", "one-line-addresses", "domestic-three-rates", "domestic-split-payment"} {
		t.Run(name, func(t *testing.T) {
			data := []byte(golden(t, name))
			want, err := Parse(data, "fv.xml")
			require.NoError(t, err)
			got, err := ReadSale(data, "fv.xml")
			require.NoError(t, err)
			assert.Equal(t, want, got.Invoice)
			assert.Empty(t, got.Ignored)
			assert.Empty(t, got.Rewritten)
		})
	}
}

func TestReadSale_Refusals(t *testing.T) {
	const line = "<tns:P_12>np II</tns:P_12>"
	tests := []struct {
		name, old, new string
		want           []string
		marker, kor    bool
	}{
		{name: "GTU", old: line, new: line + "<tns:GTU>GTU_12</tns:GTU>",
			want: []string{"Fa/FaWiersz/GTU: it carries a JPK_V7M marker"}, marker: true},
		{name: "procedure", old: line, new: line + "<tns:Procedura>TT_D</tns:Procedura>",
			want: []string{"Fa/FaWiersz/Procedura: it carries a JPK_V7M marker"}, marker: true},
		{name: "TP", old: "<tns:FaWiersz>", new: "<tns:TP>1</tns:TP><tns:FaWiersz>",
			want: []string{"Fa/TP: it carries a JPK_V7M marker"}, marker: true},
		{name: "FP", old: "<tns:FaWiersz>", new: "<tns:FP>1</tns:FP><tns:FaWiersz>",
			want: []string{"Fa/FP: it is an invoice to a receipt (FP)"}},
		{name: "amounts taxed in Poland", old: "<tns:P_13_9>", new: "<tns:P_13_1>100</tns:P_13_1><tns:P_14_1>23</tns:P_14_1><tns:P_13_9>",
			want: []string{"Fa/P_13_1: it has amounts outside services of art. 100 ust. 1 pkt 4", "Fa/P_14_1: it has amounts outside"}},
		{name: "correction", old: "<tns:RodzajFaktury>VAT</tns:RodzajFaktury>", new: "<tns:RodzajFaktury>KOR</tns:RodzajFaktury>",
			want: []string{"Fa/RodzajFaktury is KOR: corrections of invoices issued elsewhere are not in phase 1"}, kor: true},
		{name: "advance", old: "<tns:RodzajFaktury>VAT</tns:RodzajFaktury>", new: "<tns:RodzajFaktury>ZAL</tns:RodzajFaktury>",
			want: []string{"Fa/RodzajFaktury is ZAL: aga books VAT invoices issued elsewhere"}},
		{name: "rate taxed elsewhere", old: line, new: "<tns:P_12>np I</tns:P_12>",
			want: []string{`line 1 has VAT rate "np I"`}},
		{name: "buyer by NIP", old: "<tns:KodUE>LT</tns:KodUE><tns:NrVatUE>123456789012</tns:NrVatUE>", new: "<tns:NIP>1234563218</tns:NIP>",
			want: []string{"Podmiot2/DaneIdentyfikacyjne/NIP: np II to a buyer identified by a Polish NIP"}},
		{name: "buyer in Poland", old: "<tns:KodUE>LT</tns:KodUE>", new: "<tns:KodUE>PL</tns:KodUE>",
			want: []string{"the buyer's VAT prefix is PL"}},
		{name: "buyer in Northern Ireland", old: "<tns:KodUE>LT</tns:KodUE>", new: "<tns:KodUE>XI</tns:KodUE>",
			want: []string{"the buyer's VAT prefix is XI"}},
		{name: "split payment", old: "<tns:P_18A>2</tns:P_18A>", new: "<tns:P_18A>1</tns:P_18A>",
			want: []string{`Fa/Adnotacje/P_18A is "1", aga reads only "2"`}},
		{name: "exemption", old: "<tns:Zwolnienie><tns:P_19N>1</tns:P_19N></tns:Zwolnienie>",
			new:  "<tns:Zwolnienie><tns:P_19>1</tns:P_19><tns:P_19A>art. 43</tns:P_19A></tns:Zwolnienie>",
			want: []string{"Fa/Adnotacje/Zwolnienie/P_19: it is exempt from VAT", "Fa/Adnotacje/Zwolnienie/P_19A: it is exempt from VAT"}},
		{name: "margin scheme", old: "<tns:P_PMarzyN>1</tns:P_PMarzyN>", new: "<tns:P_PMarzy>1</tns:P_PMarzy><tns:P_PMarzy_2>1</tns:P_PMarzy_2>",
			want: []string{"Fa/Adnotacje/PMarzy/P_PMarzy: it is taxed under the margin scheme"}},
		{name: "settlement", old: "<tns:Platnosc>",
			new:  "<tns:Rozliczenie><tns:Odliczenia><tns:Kwota>10</tns:Kwota><tns:Powod>rabat</tns:Powod></tns:Odliczenia></tns:Rozliczenie><tns:Platnosc>",
			want: []string{"Fa/Rozliczenie: it settles charges or deductions"}},
		{name: "additional buyer", old: "</tns:Podmiot2>",
			new:  "</tns:Podmiot2><tns:Podmiot3><tns:DaneIdentyfikacyjne><tns:NIP>1234563218</tns:NIP><tns:Nazwa>Drugi</tns:Nazwa></tns:DaneIdentyfikacyjne><tns:Rola>4</tns:Rola></tns:Podmiot3>",
			want: []string{"Podmiot3[1] is an additional buyer (Rola 4)"}},
		{name: "element outside the schema", old: "<tns:FaWiersz>", new: "<tns:Nieznany>1</tns:Nieznany><tns:FaWiersz>",
			want: []string{"Fa/Nieznany: it is not an element of FA(3) 1-0E"}},
		{name: "attribute outside the schema", old: "<tns:P_2>", new: `<tns:P_2 rodzaj="x">`,
			want: []string{"Fa/P_2/@rodzaj: it is not an element of FA(3) 1-0E"}},
		{name: "every problem at once", old: "<tns:P_18A>2</tns:P_18A>", new: "<tns:P_18A>1</tns:P_18A><tns:P_23>2</tns:P_23>",
			want: []string{`P_18A is "1"`, "Fa/Adnotacje/P_23 occurs 2 times"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			xml := replaceOnce(t, infakt(t), tt.old, tt.new)
			_, err := ReadSale([]byte(xml), "fv.xml")
			ref := refusalOf(t, err)
			text := strings.Join(ref.Problems, "\n")
			for _, w := range tt.want {
				assert.Contains(t, text, w)
			}
			assert.Equal(t, tt.marker, ref.Marker, "marker")
			assert.Equal(t, tt.kor, ref.Correction, "correction")
			assert.Contains(t, err.Error(), "aga cannot book the sale from its FA(3) XML")
		})
	}
}

// a refused subtree is named once, at its top
func TestReadSale_RefusedSubtreeNamedOnce(t *testing.T) {
	xml := replaceOnce(t, infakt(t), "<tns:Platnosc>",
		"<tns:Rozliczenie><tns:Obciazenia><tns:Kwota>10</tns:Kwota><tns:Powod>x</tns:Powod></tns:Obciazenia><tns:SumaObciazen>10</tns:SumaObciazen></tns:Rozliczenie><tns:Platnosc>")
	_, err := ReadSale([]byte(xml), "fv.xml")
	ref := refusalOf(t, err)
	assert.Equal(t, []string{"Fa/Rozliczenie: it settles charges or deductions (Fa/Rozliczenie), which aga does not book"}, ref.Problems)
}

func TestReadSale_NonPositiveLines(t *testing.T) {
	negative := infakt(t)
	for _, tag := range []string{"P_9A", "P_11", "P_13_9", "P_15"} {
		negative = replaceOnce(t, negative, "<tns:"+tag+">8000</tns:"+tag+">", "<tns:"+tag+">-8000</tns:"+tag+">")
	}
	_, err := ReadSale([]byte(negative), "fv.xml")
	assert.Contains(t, strings.Join(refusalOf(t, err).Problems, "\n"), "line 1: its net amount P_11 is -8000.00")

	second := "<tns:FaWiersz><tns:NrWierszaFa>2</tns:NrWierszaFa><tns:P_7>Rabat</tns:P_7><tns:P_8B>1</tns:P_8B><tns:P_9A>0</tns:P_9A><tns:P_11>0</tns:P_11><tns:P_12>np II</tns:P_12></tns:FaWiersz><tns:Platnosc>"
	zero := replaceOnce(t, infakt(t), "<tns:Platnosc>", second)
	_, err = ReadSale([]byte(zero), "fv.xml")
	assert.Contains(t, strings.Join(refusalOf(t, err).Problems, "\n"), "line 2: its net amount P_11 is 0.00")
}

func TestReadSale_ServicePeriod(t *testing.T) {
	const okres = "<tns:OkresFa><tns:P_6_Od>2026-09-01</tns:P_6_Od><tns:P_6_Do>2026-09-30</tns:P_6_Do></tns:OkresFa>"
	const lineEnd = "<tns:P_7>"
	read := func(t *testing.T, xml string) books.Period {
		t.Helper()
		got, err := ReadSale([]byte(xml), "fv.xml")
		require.NoError(t, err)
		return got.Invoice.ServicePeriod
	}

	p := read(t, replaceOnce(t, infakt(t), okres, "<tns:P_6>2026-09-29</tns:P_6>"))
	assert.Equal(t, "2026-09-29..2026-09-29", p.From.String()+".."+p.To.String())

	p = read(t, replaceOnce(t, replaceOnce(t, infakt(t), okres, ""), lineEnd, "<tns:P_6A>2026-09-28</tns:P_6A>"+lineEnd))
	assert.Equal(t, "2026-09-28..2026-09-28", p.From.String()+".."+p.To.String())

	p = read(t, replaceOnce(t, infakt(t), okres, ""))
	assert.Equal(t, "2026-10-05..2026-10-05", p.From.String()+".."+p.To.String(), "without dates the service is on the issue date")

	// a second line on another day than the first
	twoDays := replaceOnce(t, replaceOnce(t, infakt(t), okres, ""), lineEnd, "<tns:P_6A>2026-09-28</tns:P_6A>"+lineEnd)
	twoDays = replaceOnce(t, twoDays, "<tns:Platnosc>", "<tns:FaWiersz><tns:NrWierszaFa>2</tns:NrWierszaFa><tns:P_6A>2026-09-30</tns:P_6A><tns:P_7>Wsparcie</tns:P_7><tns:P_8B>1</tns:P_8B><tns:P_9A>1</tns:P_9A><tns:P_11>1</tns:P_11><tns:P_12>np II</tns:P_12></tns:FaWiersz><tns:Platnosc>")
	twoDays = strings.ReplaceAll(twoDays, ">8000</tns:P_13_9>", ">8001</tns:P_13_9>")
	twoDays = strings.ReplaceAll(twoDays, ">8000</tns:P_15>", ">8001</tns:P_15>")
	_, err := ReadSale([]byte(twoDays), "fv.xml")
	assert.Contains(t, strings.Join(refusalOf(t, err).Problems, "\n"), "its lines were delivered on 2 different dates")
}

func TestReadSale_RewrittenLines(t *testing.T) {
	const row = "<tns:P_8B>1</tns:P_8B><tns:P_9A>8000</tns:P_9A><tns:P_11>8000</tns:P_11>"
	tests := []struct {
		name, row string
		note      LineNote
	}{
		{name: "discount", row: "<tns:P_8A>godz.</tns:P_8A><tns:P_8B>10</tns:P_8B><tns:P_9A>1000</tns:P_9A><tns:P_10>2000</tns:P_10><tns:P_11>8000</tns:P_11>",
			note: LineNote{Line: 1, Quantity: "10", Unit: "godz.", Price: "1000", Discount: "2000", Net: books.NewMoney(dec(t, "8000"))}},
		{name: "rounding of another program", row: "<tns:P_8B>3</tns:P_8B><tns:P_9A>2666.67</tns:P_9A><tns:P_11>8000</tns:P_11>",
			note: LineNote{Line: 1, Quantity: "3", Price: "2666.67", Net: books.NewMoney(dec(t, "8000"))}},
		{name: "price with 4 decimals", row: "<tns:P_8B>177.2894</tns:P_8B><tns:P_9A>45.1234</tns:P_9A><tns:P_11>8000</tns:P_11>",
			note: LineNote{Line: 1, Quantity: "177.2894", Price: "45.1234", Net: books.NewMoney(dec(t, "8000"))}},
		{name: "no quantity or price", row: "<tns:P_11>8000</tns:P_11>",
			note: LineNote{Line: 1, Net: books.NewMoney(dec(t, "8000"))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ReadSale([]byte(replaceOnce(t, infakt(t), row, tt.row)), "fv.xml")
			require.NoError(t, err)
			assert.Equal(t, []LineNote{tt.note}, got.Rewritten)
			require.Len(t, got.Invoice.Items, 1)
			item := got.Invoice.Items[0]
			assert.Equal(t, "", item.Unit, "1 × P_11 has no unit")
			assert.Equal(t, "1", item.Quantity.String())
			assert.Equal(t, "8000.00", item.NetPrice.StringFixed(2))
			assert.Empty(t, got.Invoice.Validate())
		})
	}
}

func TestReadSale_Payment(t *testing.T) {
	const terms = "<tns:TerminPlatnosci><tns:Termin>2026-10-19</tns:Termin></tns:TerminPlatnosci>"
	got, err := ReadSale([]byte(replaceOnce(t, infakt(t), terms,
		terms+"<tns:TerminPlatnosci><tns:Termin>2026-11-02</tns:Termin></tns:TerminPlatnosci>")), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "2026-11-02", got.Invoice.Payment.DueDate.String(), "the latest term")

	got, err = ReadSale([]byte(replaceOnce(t, infakt(t), terms,
		"<tns:TerminPlatnosci><tns:TerminOpis><tns:Ilosc>14</tns:Ilosc><tns:Jednostka>dni</tns:Jednostka><tns:ZdarzeniePoczatkowe>wystawienie</tns:ZdarzeniePoczatkowe></tns:TerminOpis></tns:TerminPlatnosci>")), "fv.xml")
	require.NoError(t, err)
	require.NotNil(t, got.Invoice.Payment)
	assert.True(t, got.Invoice.Payment.DueDate.IsZero(), "a term in words has no date")
	assert.Equal(t, "61109010140000071219812874", got.Invoice.Payment.BankAccount)

	const account = "<tns:RachunekBankowy><tns:NrRB>61109010140000071219812874</tns:NrRB>"
	got, err = ReadSale([]byte(replaceOnce(t, infakt(t), account,
		account+"</tns:RachunekBankowy><tns:RachunekBankowy><tns:NrRB>PL27114020040000300201355387</tns:NrRB>")), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "61109010140000071219812874", got.Invoice.Payment.BankAccount, "the first account")

	got, err = ReadSale([]byte(replaceOnce(t, infakt(t), "<tns:Platnosc>",
		"<tns:Platnosc><tns:Zaplacono>1</tns:Zaplacono><tns:DataZaplaty>2026-10-06</tns:DataZaplaty>")), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, []string{"Fa/Platnosc/Zaplacono", "Fa/Platnosc/DataZaplaty"}, got.Ignored, "payments come from books pay")
}

func TestReadSale_BuyerWithoutAddress(t *testing.T) {
	xml := replaceOnce(t, infakt(t), "<tns:Adres><tns:KodKraju>LT</tns:KodKraju><tns:AdresL1>Gedimino pr. 1, LT-01103 Vilnius</tns:AdresL1></tns:Adres>", "")
	got, err := ReadSale([]byte(xml), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "", got.Invoice.Buyer.Address)
	assert.Equal(t, "LT123456789012", got.Invoice.Buyer.VATID)
}

func TestReadSale_ShownElements(t *testing.T) {
	xml := replaceOnce(t, infakt(t), "</tns:Podmiot2>",
		"</tns:Podmiot2><tns:Podmiot3><tns:DaneIdentyfikacyjne><tns:NIP>1234563218</tns:NIP><tns:Nazwa>Odbiorca</tns:Nazwa></tns:DaneIdentyfikacyjne><tns:Rola>2</tns:Rola></tns:Podmiot3>")
	xml = replaceOnce(t, xml, "</tns:Fa>", "</tns:Fa><tns:Stopka><tns:Informacje><tns:StopkaFaktury>Dziękujemy</tns:StopkaFaktury></tns:Informacje></tns:Stopka>")
	got, err := ReadSale([]byte(xml), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, []string{"Podmiot3", "Stopka"}, got.Ignored)
}

func TestPeekSale(t *testing.T) {
	peek, err := PeekSale([]byte(infakt(t)))
	require.NoError(t, err)
	assert.Equal(t, SalePeek{SellerNIP: "5555555555", ServiceEnd: date(t, "2026-09-30"), BuyerCountry: "LT", BuyerNumber: "123456789012"}, peek)

	peek, err = PeekSale([]byte(golden(t, "one-item")))
	require.NoError(t, err)
	assert.True(t, peek.ByAga)

	// a refused invoice still gives its dates
	const okres = "<tns:OkresFa><tns:P_6_Od>2026-09-01</tns:P_6_Od><tns:P_6_Do>2026-09-30</tns:P_6_Do></tns:OkresFa>"
	refused := replaceOnce(t, infakt(t), "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>")
	peek, err = PeekSale([]byte(replaceOnce(t, refused, okres, "<tns:P_6>2025-12-31</tns:P_6>")))
	require.NoError(t, err)
	assert.Equal(t, "2025-12-31", peek.ServiceEnd.String())

	// a December service on its line, invoiced in January
	december := replaceOnce(t, replaceOnce(t, infakt(t), okres, ""), "<tns:P_7>", "<tns:P_6A>2025-12-15</tns:P_6A><tns:P_7>")
	peek, err = PeekSale([]byte(december))
	require.NoError(t, err)
	assert.Equal(t, "2025-12-15", peek.ServiceEnd.String())

	peek, err = PeekSale([]byte(replaceOnce(t, infakt(t), okres, "")))
	require.NoError(t, err)
	assert.Equal(t, "2026-10-05", peek.ServiceEnd.String(), "the issue date")

	_, err = PeekSale([]byte(golden(t, "invalid/wrong-namespace")))
	assert.ErrorContains(t, err, "the XML is not an FA(3) invoice")
}

func dec(t *testing.T, s string) decimal.Decimal {
	t.Helper()
	d, err := decimal.NewFromString(s)
	require.NoError(t, err)
	return d
}

func date(t *testing.T, s string) books.Date {
	t.Helper()
	d, err := books.ParseDate(s)
	require.NoError(t, err)
	return d
}

// a refusal is shown in the current language: i18n.Localize reaches its
// message through Unwrap
func TestReadSale_RefusalIsTranslated(t *testing.T) {
	i18n.Set(i18n.PL)
	t.Cleanup(func() { i18n.Set(i18n.EN) })
	xml := replaceOnce(t, infakt(t), "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>")
	_, err := ReadSale([]byte(xml), "fv.xml")
	require.Error(t, err)
	assert.Contains(t, i18n.Localize(err), "aga nie zaksięguje sprzedaży z jej XML FA(3)")
	assert.Contains(t, i18n.Localize(err), "ma oznaczenie JPK_V7M")
	assert.Contains(t, err.Error(), "aga cannot book the sale from its FA(3) XML", "the error text stays English")
}

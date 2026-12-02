package fa3

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func golden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".xml")
	require.NoError(t, err)
	return string(data)
}

// replaceOnce changes exactly one occurrence, so a fixture cannot silently
// stop matching the golden it was made from
func replaceOnce(t *testing.T, s, old, new string) string {
	t.Helper()
	require.Equal(t, 1, strings.Count(s, old), "%q must occur once", old)
	return strings.Replace(s, old, new, 1)
}

// the facts of a draft, as the books see them after a round trip
func facts(inv books.SaleInvoice) books.SaleInvoice {
	inv.Source = books.Source{}
	return inv
}

func TestParseRoundTrip(t *testing.T) {
	for name, d := range goldenDrafts(t) {
		t.Run(name, func(t *testing.T) {
			data, err := Build(d, generatedAt, "Agnieszka (aga) test")
			require.NoError(t, err)

			inv, err := Parse(data, "fv.xml")
			require.NoError(t, err)
			assert.Equal(t, facts(d.SaleInvoice()), facts(inv))
			assert.Empty(t, inv.Validate())

			sum := sha256.Sum256(data)
			assert.Equal(t, books.Source{File: "fv.xml", SHA256: hex.EncodeToString(sum[:])}, inv.Source)
		})
	}
}

func TestParseCollapsesTokenText(t *testing.T) {
	xml := replaceOnce(t, golden(t, "one-item"), "<Nazwa>UAB Example</Nazwa>", "<Nazwa>\n  UAB   Example </Nazwa>")
	inv, err := Parse([]byte(xml), "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "UAB Example", inv.Buyer.Name)
}

func TestParseRejects(t *testing.T) {
	tests := []struct {
		name, old, new, want string
	}{
		{"unknown element", "    <Platnosc>", "    <DodatkowyOpis><Klucz>a</Klucz><Wartosc>b</Wartosc></DodatkowyOpis>\n    <Platnosc>",
			"Faktura/Fa/DodatkowyOpis"},
		{"row discount", "      <P_11>", "      <P_10>10.00</P_10>\n      <P_11>", "Faktura/Fa/FaWiersz/P_10"},
		{"another total", "    <P_13_9>", "    <P_13_8>1.00</P_13_8>\n    <P_13_9>", "Fa/P_13_8 is on an invoice aga writes with Fa/P_13_9: np II to this buyer"},
		{"another total kind", "    <P_13_9>", "    <P_13_7>1.00</P_13_7>\n    <P_13_9>", "Fa/P_13_7 is on an invoice aga writes with Fa/P_13_9: np II to this buyer"},
		{"settlement", "    <Platnosc>", "    <Rozliczenie><SumaObciazen>1.00</SumaObciazen></Rozliczenie>\n    <Platnosc>",
			"Faktura/Fa/Rozliczenie"},
		{"Polish buyer on an np invoice", "      <KodUE>LT</KodUE>\n      <NrVatUE>123456789</NrVatUE>\n", "      <NIP>5555555555</NIP>\n",
			`Fa/FaWiersz[1]/P_12 is "np II": aga writes a domestic line at 23, 8 or 5`},
		{"repeated scalar", "    <P_2>FV/2026/10/001</P_2>\n", "    <P_2>FV/2026/10/001</P_2>\n    <P_2>FV/2026/10/999</P_2>\n",
			"Fa/P_2 occurs 2 times, expected at most 1"},
		{"repeated bank account", "      </RachunekBankowy>\n", "      </RachunekBankowy>\n      <RachunekBankowy><NrRB>LT121000011101001000</NrRB></RachunekBankowy>\n",
			"Fa/Platnosc/RachunekBankowy occurs 2 times"},
		{"foreign namespace", "    <P_1>", "    <x:P_1 xmlns:x=\"urn:other\">2026-10-31</x:P_1>\n    <P_1>", `namespace "urn:other"`},
		{"unexpected attribute", "<P_1>", `<P_1 note="x">`, "Faktura/Fa/P_1: unexpected attribute note"},
		{"wrong line amount", "<P_11>8000.00</P_11>", "<P_11>7999.99</P_11>", "P_11 7999.99 is not round(P_8B × P_9A, 2) = 8000.00"},
		{"totals not matching", "<P_13_9>8000.00</P_13_9>", "<P_13_9>7000.00</P_13_9>", "Fa/P_13_9 7000.00 is not the sum of the lines 8000.00"},
		{"amount due differs", "<P_15>8000.00</P_15>", "<P_15>9840.00</P_15>", "Fa/P_15 9840.00 differs from Fa/P_13_9 8000.00"},
		{"price with 3 decimals", "<P_9A>8000.00</P_9A>", "<P_9A>8000.001</P_9A>", "P_9A 8000.001 has more than 2 decimal places"},
		{"taxed row", "<P_12>np II</P_12>", "<P_12>23</P_12>", `P_12 is "23", aga reads only "np II"`},
		{"correction invoice", "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>KOR</RodzajFaktury>", "the FA(3) XML is a correction invoice (KOR), not an invoice"},
		{"payment by card", "<FormaPlatnosci>6</FormaPlatnosci>", "<FormaPlatnosci>2</FormaPlatnosci>", `Fa/Platnosc/FormaPlatnosci is "2"`},
		{"no reverse charge", "<P_18>1</P_18>", "<P_18>2</P_18>", `Fa/Adnotacje/P_18 is "2", aga reads only "1"`},
		{"no currency of an invoice", "<KodWaluty>EUR</KodWaluty>", "<KodWaluty>XDR</KodWaluty>", "Fa/KodWaluty: currency XDR is the IMF's special drawing right"},
		{"no currency FA(3) knows", "<KodWaluty>EUR</KodWaluty>", "<KodWaluty>ABC</KodWaluty>", `Fa/KodWaluty: currency "ABC" is not a code FA(3) knows`},
		{"FA(2) form", `kodSystemowy="FA (3)"`, `kodSystemowy="FA (2)"`, "Naglowek/KodFormularza"},
		{"missing seller prefix", "    <PrefiksPodatnika>PL</PrefiksPodatnika>\n", "", "Podmiot1/PrefiksPodatnika is missing"},
		{"buyer address in another country", "<KodKraju>LT</KodKraju>", "<KodKraju>DE</KodKraju>", "differs from the VAT prefix LT"},
		{"line numbers out of order", "<NrWierszaFa>1</NrWierszaFa>", "<NrWierszaFa>2</NrWierszaFa>", "NrWierszaFa is 2, expected 1"},
		{"bad date", "<P_1>2026-10-31</P_1>", "<P_1>31.10.2026</P_1>", `Fa/P_1 "31.10.2026" is not a date`},
		{"not well-formed", "</Faktura>", "", "read the FA(3) XML"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			xml := replaceOnce(t, golden(t, "one-item"), tt.old, tt.new)
			_, err := Parse([]byte(xml), "fv.xml")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestParseContact(t *testing.T) {
	xml := golden(t, "with-contact")
	_, err := Parse([]byte(xml), "fv.xml")
	require.NoError(t, err)

	empty := replaceOnce(t, xml, "      <Email>jan@example.com</Email>\n      <Telefon>123456789</Telefon>\n", "")
	_, err = Parse([]byte(empty), "fv.xml")
	assert.NoError(t, err, "an empty DaneKontaktowe is valid FA(3)")

	repeated := replaceOnce(t, xml, "    </DaneKontaktowe>\n", "    </DaneKontaktowe>\n    <DaneKontaktowe><Email>b@example.com</Email></DaneKontaktowe>\n")
	_, err = Parse([]byte(repeated), "fv.xml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Podmiot1/DaneKontaktowe occurs 2 times, expected at most 1")
}

// an invoice inFakt issued carries more than aga writes, so it is not booked
// through the strict reader
func TestParseRejectsInFaktInvoice(t *testing.T) {
	data, err := os.ReadFile("testdata/real/infakt.xml")
	require.NoError(t, err)
	_, err = Parse(data, "infakt.xml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Faktura: unexpected attribute schemaLocation")
}

func TestParseCashAccounting(t *testing.T) {
	xml := replaceOnce(t, golden(t, "one-item"), "<P_16>2</P_16>", "<P_16>1</P_16>")
	_, err := Parse([]byte(xml), "fv.xml")
	require.NoError(t, err)

	xml = replaceOnce(t, golden(t, "one-item"), "<P_16>2</P_16>", "<P_16>3</P_16>")
	_, err = Parse([]byte(xml), "fv.xml")
	assert.ErrorContains(t, err, `Fa/Adnotacje/P_16 is "3", expected 1 or 2`)
}

func TestParseReportsEveryProblem(t *testing.T) {
	xml := golden(t, "one-item")
	xml = replaceOnce(t, xml, "<P_12>np II</P_12>", "<P_12>23</P_12>")
	xml = replaceOnce(t, xml, "<P_15>8000.00</P_15>", "<P_15>1.00</P_15>")
	_, err := Parse([]byte(xml), "fv.xml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "P_12")
	assert.Contains(t, err.Error(), "P_15")
}

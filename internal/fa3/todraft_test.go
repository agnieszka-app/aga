package fa3

import (
	"os"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToDraftRoundTrip(t *testing.T) {
	for name, d := range goldenDrafts(t) {
		t.Run(name, func(t *testing.T) {
			data, err := Build(d, generatedAt, "Agnieszka (aga) test")
			require.NoError(t, err)

			got, skipped, err := ToDraft(data)
			require.NoError(t, err)
			assert.Empty(t, skipped)
			assert.Equal(t, d, got)
		})
	}
}

// another program may write several contacts, or an empty one: the draft takes
// the first, and none from an empty one
func TestToDraftContact(t *testing.T) {
	xml := golden(t, "with-contact")
	repeated := replaceOnce(t, xml, "    </DaneKontaktowe>\n", "    </DaneKontaktowe>\n    <DaneKontaktowe><Email>b@example.com</Email></DaneKontaktowe>\n")
	d, skipped, err := ToDraft([]byte(repeated))
	require.NoError(t, err)
	assert.Equal(t, &Contact{Email: "jan@example.com", Phone: "123456789"}, d.Seller.Contact)
	assert.Contains(t, skipped, "Podmiot1/DaneKontaktowe: 1 more ignored")

	empty := replaceOnce(t, xml, "      <Email>jan@example.com</Email>\n      <Telefon>123456789</Telefon>\n", "")
	d, _, err = ToDraft([]byte(empty))
	require.NoError(t, err)
	assert.Nil(t, d.Seller.Contact)
}

// an invoice from another program carries more than aga writes: the draft
// takes what it needs and lists the rest
func TestToDraftSkipsWhatItDoesNotUse(t *testing.T) {
	xml := golden(t, "one-item")
	xml = replaceOnce(t, xml, `<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/">`,
		`<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="x">`)
	xml = replaceOnce(t, xml, "    <PrefiksPodatnika>PL</PrefiksPodatnika>\n", "")
	xml = replaceOnce(t, xml, "    <P_2>", "    <P_1M>Warszawa</P_1M>\n    <P_2>")
	xml = replaceOnce(t, xml, "    <Platnosc>", "    <DodatkowyOpis><Klucz>a</Klucz><Wartosc>b</Wartosc></DodatkowyOpis>\n    <Platnosc>")
	xml = replaceOnce(t, xml, "      </RachunekBankowy>\n", "        <OpisRachunku>main</OpisRachunku>\n      </RachunekBankowy>\n      <RachunekBankowy><NrRB>LT121000011101001000</NrRB></RachunekBankowy>\n")
	xml = replaceOnce(t, xml, "  </Fa>\n", "  </Fa>\n  <Stopka><Informacje><StopkaFaktury>Thanks</StopkaFaktury></Informacje></Stopka>\n")

	d, skipped, err := ToDraft([]byte(xml))
	require.NoError(t, err)
	assert.Equal(t, exampleDraft(t), d)
	assert.Equal(t, []string{
		"Faktura/Fa/P_1M",
		"Faktura/Fa/DodatkowyOpis",
		"Faktura/Fa/DodatkowyOpis/Klucz",
		"Faktura/Fa/DodatkowyOpis/Wartosc",
		"Faktura/Fa/Platnosc/RachunekBankowy/OpisRachunku",
		"Faktura/Stopka",
		"Faktura/Stopka/Informacje",
		"Faktura/Stopka/Informacje/StopkaFaktury",
		"Fa/Platnosc/RachunekBankowy: 1 more ignored",
	}, skipped)
}

// an invoice inFakt issued (anonymized): the clone keeps metoda kasowa, the
// SWIFT code and the bank name, and skips the exchange rate inFakt adds per line
func TestToDraftFromInFakt(t *testing.T) {
	data, err := os.ReadFile("testdata/real/infakt.xml")
	require.NoError(t, err)
	d, skipped, err := ToDraft(data)
	require.NoError(t, err)
	assert.Equal(t, []string{"Faktura/Fa/FaWiersz/KursWaluty"}, skipped)

	assert.Equal(t, "001/092026/1", d.Number)
	assert.Equal(t, "2026-10-05", d.IssueDate.String())
	assert.Equal(t, "2026-09-01..2026-09-30", d.ServicePeriod.From.String()+".."+d.ServicePeriod.To.String())
	assert.Equal(t, Seller{Name: "Jan Kowalski", NIP: "5555555555", Address: Address{Line1: "ul. Prosta 1/2, 00-001 Warszawa"}}, d.Seller)
	assert.Equal(t, Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789012",
		Address: Address{Line1: "Gedimino pr. 1, LT-01103 Vilnius"}}, d.Buyer)
	require.Len(t, d.Items, 1)
	assert.Equal(t, "Usługi tworzenia oprogramowania / Software development services", d.Items[0].Name)
	assert.Equal(t, "", d.Items[0].Unit)
	assert.Equal(t, "1", d.Items[0].Quantity.String())
	assert.Equal(t, "8000.00", d.Items[0].NetPrice.StringFixed(2))
	require.NotNil(t, d.CashAccounting)
	assert.True(t, *d.CashAccounting)
	assert.Equal(t, Payment{DueDate: d.Payment.DueDate, BankAccount: "61109010140000071219812874",
		SWIFT: "WBKPPLPP", BankName: "Santander Bank Polska S.A."}, d.Payment)
	assert.Equal(t, "2026-10-19", d.Payment.DueDate.String())
	assert.Empty(t, messages(d.Validate()))

	// what aga writes from the clone passes the schema and the strict reader
	xml, err := Build(d, generatedAt, "Agnieszka (aga) test")
	require.NoError(t, err)
	_, err = Parse(xml, "fv.xml")
	require.NoError(t, err)
}

func TestToDraftOptionalParts(t *testing.T) {
	xml := golden(t, "one-item")
	xml = replaceOnce(t, xml, "    <Platnosc>\n      <TerminPlatnosci>\n        <Termin>2026-11-14</Termin>\n      </TerminPlatnosci>\n", "    <Platnosc>\n")
	d, _, err := ToDraft([]byte(xml))
	require.NoError(t, err)
	assert.True(t, d.Payment.DueDate.IsZero())
	assert.Equal(t, "PL61109010140000071219812874", d.Payment.BankAccount)
}

func TestToDraftRejects(t *testing.T) {
	tests := []struct {
		name, old, new, want string
	}{
		{"taxed row", "<P_12>np II</P_12>", "<P_12>23</P_12>", `P_12 is "23", aga reads only "np II"`},
		{"Polish buyer with an np row", "      <KodUE>LT</KodUE>\n      <NrVatUE>123456789</NrVatUE>\n", "      <NIP>5555555555</NIP>\n", `Fa/FaWiersz[1]/P_12 is "np II": aga invoices a Polish buyer at 23, 8 or 5`},
		{"no tax ID", "      <KodUE>LT</KodUE>\n      <NrVatUE>123456789</NrVatUE>\n", "", "the buyer has no NIP, EU VAT ID or other tax ID, and no BrakID"},
		{"no items", "    <FaWiersz>", "    <Other>", "Fa/FaWiersz occurs 0 times"},
		{"foreign namespace", `xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/"`, `xmlns="urn:other"`, "expected the FA(3) namespace"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			xml := golden(t, "one-item")
			xml = replaceOnce(t, xml, tt.old, tt.new)
			if tt.name == "no items" {
				xml = replaceOnce(t, xml, "    </FaWiersz>", "    </Other>")
			}
			_, _, err := ToDraft([]byte(xml))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

// an invoice to a Polish buyer makes a domestic draft: the NIP, each row's
// rate and annex 15 mark; the VAT per rate is the draft's to compute again
func TestToDraftPolishBuyer(t *testing.T) {
	xml := golden(t, "one-item")
	xml = replaceOnce(t, xml, "      <KodUE>LT</KodUE>\n      <NrVatUE>123456789</NrVatUE>\n", "      <NIP>5260250274</NIP>\n")
	xml = replaceOnce(t, xml, "<P_12>np II</P_12>", "<P_12>23</P_12>\n        <P_12_Zal_15>1</P_12_Zal_15>")
	xml = replaceOnce(t, xml, "<P_13_9>", "<P_13_1>1.00</P_13_1>\n      <P_14_1>0.23</P_14_1>\n      <P_13_9>")
	d, skipped, err := ToDraft([]byte(xml))
	require.NoError(t, err)
	assert.Equal(t, books.VATDomestic, d.VATTreatment)
	assert.Equal(t, "PL 5260250274", d.Buyer.Country+" "+d.Buyer.NIP)
	assert.Empty(t, d.Buyer.VATID)
	require.Len(t, d.Items, 1)
	assert.Equal(t, "23", d.Items[0].VATRate)
	assert.True(t, d.Items[0].Annex15)
	for _, p := range skipped {
		assert.NotContains(t, p, "NIP")
		assert.NotContains(t, p, "P_13_1")
	}
}

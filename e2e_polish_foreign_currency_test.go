package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	ksefFake "github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setUpPolishInEUR adds to setUpIssuing's books the Polish clients invoiced
// in EUR: acme-pln with its VAT payable in PLN, acme-eur with all of it in
// EUR, and acme-mpp whose annex 15 service makes split payment
func setUpPolishInEUR(t *testing.T) {
	t.Helper()
	setUpIssuing(t, `--item-name "Usługi programistyczne" --item-price 12000 --item-vat-rate 23`)
	aga(t, `invoice client add --nip `+polishNIP+` --id acme-pln --yes --currency EUR --vat-in-pln --item-name "Usługi programistyczne" --item-price 1000 --item-vat-rate 23`)
	aga(t, `invoice client add --nip `+polishNIP+` --id acme-eur --yes --currency EUR --no-vat-in-pln --item-name "Usługi programistyczne" --item-price 1000 --item-vat-rate 23`)
	aga(t, `invoice client add --nip `+polishNIP+` --id acme-mpp --yes --currency EUR --no-vat-in-pln --item-name "Roboty budowlane" --item-price 4000 --item-vat-rate 23 --item-annex-15`)
}

// eurElsewhereSale is the MF-shaped Polish sale another program issued in
// EUR at 4.2567, FV/2026/10/007 for October
func eurElsewhereSale(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("internal/fa3/testdata/sale-domestic-mf-shape.xml")
	require.NoError(t, err)
	xml := strings.Replace(string(data), "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>EUR</KodWaluty>", 1)
	xml = strings.Replace(xml, "<P_14_1>368.00</P_14_1>", "<P_14_1>368.00</P_14_1>\n    <P_14_1W>1566.47</P_14_1W>", 1)
	return []byte(strings.ReplaceAll(xml, "<P_12>23</P_12>", "<P_12>23</P_12>\n      <KursWaluty>4.2567</KursWaluty>"))
}

// accrual, monthly: Polish clients in EUR issued through KSeF, with the VAT
// payable in PLN, in EUR, and by split payment, and one issued elsewhere
// booked with the term; each paid as its term says, the JPK in PLN at the
// invoices' rate, closed; the next month a discount corrected at the
// invoice's rate
func TestE2E_PolishInEUR_Accrual(t *testing.T) {
	k, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	setUpPolishInEUR(t)

	// issued after the services end: the VAT takes NBP's rate before 31
	// October, Friday's 4.2030
	day("2026-11-02")
	inPLN := newDraft(t, `--client acme-pln --period 2026-10`)
	out := aga(t, `invoice issue `+inPLN+` --yes`)
	assert.Contains(t, out, "Invoice "+inPLN+" is in KSeF")
	xml := sentXML(t, k, inPLN)
	for _, want := range []string{"<KodWaluty>EUR</KodWaluty>", "<KursWaluty>4.2030</KursWaluty>", "<P_14_1>230.00</P_14_1>", "<P_14_1W>966.69</P_14_1W>",
		"<OpisRachunku>VAT w PLN</OpisRachunku>"} {
		assert.Contains(t, xml, want)
	}
	inEUR := newDraft(t, `--client acme-eur --period 2026-10 --again`)
	aga(t, `invoice issue `+inEUR+` --yes`)
	assert.NotContains(t, sentXML(t, k, inEUR), "OpisRachunku", "payable in EUR: one account")
	mpp := newDraft(t, `--client acme-mpp --period 2026-10 --again`)
	aga(t, `invoice issue `+mpp+` --yes`)
	mppXML := sentXML(t, k, mpp)
	assert.Contains(t, mppXML, "<P_18A>1</P_18A>", "4920.00 EUR at 4.2030 is above 15,000 PLN")
	assert.Contains(t, mppXML, "<OpisRachunku>VAT w PLN</OpisRachunku>")

	k.AddSale(ksefFake.Sale{KSeFNumber: "5555555555-20261102-5FDCC580000A-B7", InvoiceNumber: "FV/2026/10/007", BuyerName: "ACME Sp. z o.o.",
		BuyerID: polishNIP, BuyerIDType: "Nip", Currency: "EUR", IssueDate: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
		Net: "1600.00", Gross: "1968.00", XML: eurElsewhereSale(t)})
	aga(t, `invoice fetch`)
	out = aga(t, `invoice book FV/2026/10/007 --yes --vat-in-pln`)
	assert.Contains(t, out, "Payments: its VAT is payable in PLN, so its payments in EUR are net first")

	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	next := aga(t, `next`)
	assert.Contains(t, next, "invoice "+inPLN+": 1000.00 EUR and 966.69 PLN (VAT) not paid yet")
	assert.Contains(t, next, "aga books pay "+inPLN+" --date YYYY-MM-DD --vat-pln 966.69")
	assert.Contains(t, next, "invoice "+inEUR+": 1230.00 EUR not paid yet; its VAT may come in PLN instead, up to 966.69 PLN")
	aga(t, `books pay `+inPLN+` --date 2026-11-10 --amount 1000`)
	aga(t, `books pay `+inPLN+` --date 2026-11-12 --vat-pln 966.69`)
	aga(t, `books pay `+inEUR+` --date 2026-11-10 --amount 1230`)
	aga(t, `books pay `+mpp+` --date 2026-11-10 --amount 4000`)
	aga(t, `books pay `+mpp+` --date 2026-11-10 --vat-pln 3866.76`)
	aga(t, `books pay FV/2026/10/007 --date 2026-11-10 --amount 1600`)
	aga(t, `books pay FV/2026/10/007 --date 2026-11-10 --vat-pln 1566.47`)
	aga(t, `books fx-fetch`)
	list := aga(t, `invoice list`)
	assert.NotContains(t, list, "outstanding", "every invoice paid")

	aga(t, `books jpk-v7m 2026-10 --validate`)
	jpk := readBooksFile(t, "jpk/2026/JPK_V7M_2026-10.xml")
	for _, want := range []string{"<K_19>4203.00</K_19>", "<K_20>966.69</K_20>", "<K_19>16812.00</K_19>", "<K_20>3866.76</K_20>",
		"<K_19>6810.72</K_19>", "<K_20>1566.47</K_20>"} {
		assert.Contains(t, jpk, want)
	}
	show := aga(t, `books period show 2026-10`)
	assert.Contains(t, show, "(EUR at 4.2030: the VAT in PLN as printed)")
	assert.Contains(t, show, "the invoice's rate 4.2567 is not NBP's 4.2030", "the rate of the invoice issued elsewhere is noted")
	aga(t, `books period close 2026-10`)

	// November: a discount on the invoice with its VAT payable in PLN, at its
	// own rate, a decrease in November
	day("2026-11-20")
	out = aga(t, `invoice correct `+inPLN+` --price 900 --cause later --reason rabat`)
	kor := regexp.MustCompile(`Correction (\S+) of`).FindStringSubmatch(out)
	require.NotNil(t, kor, out)
	aga(t, `invoice issue `+kor[1]+` --yes`)
	korXML := sentXML(t, k, kor[1])
	assert.Contains(t, korXML, "<KursWaluty>4.2030</KursWaluty>", "the corrected invoice's rate, not November's")
	assert.Contains(t, korXML, "<P_14_1W>-96.67</P_14_1W>", "870.02 − 966.69")
	assert.Contains(t, aga(t, `books period show 2026-11`), "K_19 -420.30, K_20 -96.67")
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

// cash, quarterly, as the user files: two Polish clients in EUR issued in
// the quarter's first month at the issue date's rate. The one with its VAT
// payable in PLN pays the net in November and the VAT in PLN in December:
// rows in both months, PIT on the net only. The other pays EUR 1000 in a
// November that closes; its VAT in PLN in December re-splits that payment,
// a decision for November; the quarter closed
func TestE2E_PolishInEUR_CashQuarter(t *testing.T) {
	_, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method cash --vat-filing quarterly --vat-registration 2024-05 --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	setUpPolishInEUR(t)

	// issued on 30 October, before the services end: under the cash method
	// the rate before the issue date, Thursday's 4.2029
	day("2026-10-30")
	inPLN := newDraft(t, `--client acme-pln --period 2026-10 --issue-date 2026-10-30`)
	aga(t, `invoice issue `+inPLN+` --yes`)
	inEUR := newDraft(t, `--client acme-eur --period 2026-10 --issue-date 2026-10-30 --again`)
	aga(t, `invoice issue `+inEUR+` --yes`)

	day("2026-11-03")
	aga(t, `books fx-fetch`)
	closeMonth(t, "2026-10", "2026-11-03")
	oct := readBooksFile(t, "jpk/2026/JPK_V7K_2026-10.xml")
	assert.NotContains(t, oct, "<SprzedazWiersz>", "nothing paid in October: no row under the cash method")

	day("2026-12-02")
	aga(t, `books pay `+inPLN+` --date 2026-11-10 --amount 1000`)
	aga(t, `books pay `+inEUR+` --date 2026-11-10 --amount 1000`)
	aga(t, `books fx-fetch`)
	closeMonth(t, "2026-11", "2026-12-02")
	nov := readBooksFile(t, "jpk/2026/JPK_V7K_2026-11.xml")
	assert.Equal(t, 2, strings.Count(nov, "<SprzedazWiersz>"), "each payment its share of the gross")

	day("2027-01-05")
	aga(t, `books pay `+inPLN+` --date 2026-12-04 --vat-pln 966.67`)
	aga(t, `books pay `+inEUR+` --date 2026-12-04 --vat-pln 966.67`)
	aga(t, `books fx-fetch`)
	next := aga(t, `next`)
	assert.Contains(t, next, "the VAT paid in PLN on 2026-12-04 re-split the invoice's payments, so a payment in 2026-11 is more of its net than the books said then")
	aga(t, `books correct `+inEUR+` --period 2026-11 --target current --reason "the VAT came in PLN"`)
	aga(t, `books zus-paid --date 2027-01-05 --for 2026-12 --as-expected`)
	aga(t, `books jpk-v7k 2026-12 --validate`)
	dec := readBooksFile(t, "jpk/2026/JPK_V7K_2026-12.xml")
	assert.Equal(t, 2, strings.Count(dec, "<SprzedazWiersz>"), "the VAT in PLN pays its share of each gross")
	assert.Contains(t, dec, "<Kwartal>4</Kwartal>")
	aga(t, `books period close 2026-12`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
	list := aga(t, `invoice list`)
	assert.NotContains(t, list, "outstanding", "both paid in full")
}

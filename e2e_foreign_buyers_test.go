package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	ksefFake "github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setUpForeignClients gives the books the inFakt invoice's profile and its EU
// client uab in EUR, accounts for USD and GBP invoices, a US client without a
// tax ID in USD and a UK one with its tax ID in GBP
func setUpForeignClients(t *testing.T) {
	t.Helper()
	infakt, err := filepath.Abs("internal/fa3/testdata/real/infakt.xml")
	require.NoError(t, err)
	aga(t, `ksef config --token e2e-token --env test`)
	aga(t, `invoice setup --from `+infakt+` --client-id uab --term-days 14`)
	aga(t, `invoice profile set --currency USD --bank-account `+sellerAccount)
	aga(t, `invoice profile set --currency GBP --bank-account `+sellerAccount)
	out := aga(t, `invoice client add --name "Example Inc." --country US --currency USD --address-line1 "1 Market Street" --address-line2 "San Francisco, CA 94105" --item-name "Software development services" --item-price 9000`)
	assert.Contains(t, out, "Tax ID:       none (the invoice says so)")
	aga(t, `invoice client add --name "Example Ltd" --id uk --country GB --tax-id GB123456789 --currency GBP --address-line1 "1 High Street, London" --item-name "Support" --item-price 700`)
}

// chfSaleXML is a sale another program issued to a Swiss buyer in CHF, np I,
// for October 2026
func chfSaleXML(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("internal/fa3/testdata/sale-np-i-usd.xml")
	require.NoError(t, err)
	xml := string(data)
	for _, r := range [][2]string{
		{"<tns:KodKraju>US</tns:KodKraju><tns:NrID>12-3456789</tns:NrID><tns:Nazwa>Example Inc.</tns:Nazwa>", "<tns:KodKraju>CH</tns:KodKraju><tns:NrID>CHE-123.456.789 MWST</tns:NrID><tns:Nazwa>Beispiel AG</tns:Nazwa>"},
		{"<tns:KodKraju>US</tns:KodKraju><tns:AdresL1>1 Market Street, San Francisco, CA 94105</tns:AdresL1>", "<tns:KodKraju>CH</tns:KodKraju><tns:AdresL1>Bahnhofstrasse 1, 8001 Zürich</tns:AdresL1>"},
		{"<tns:KodWaluty>USD</tns:KodWaluty>", "<tns:KodWaluty>CHF</tns:KodWaluty>"},
		{"<tns:P_1>2026-10-05</tns:P_1><tns:P_2>002/092026/1</tns:P_2>", "<tns:P_1>2026-11-02</tns:P_1><tns:P_2>CH/2026/10/1</tns:P_2>"},
		{"<tns:P_6_Od>2026-09-01</tns:P_6_Od><tns:P_6_Do>2026-09-30</tns:P_6_Do>", "<tns:P_6_Od>2026-10-01</tns:P_6_Od><tns:P_6_Do>2026-10-31</tns:P_6_Do>"},
		{"<tns:Termin>2026-10-19</tns:Termin>", "<tns:Termin>2026-11-16</tns:Termin>"},
	} {
		require.Contains(t, xml, r[0])
		xml = strings.Replace(xml, r[0], r[1], 1)
	}
	return []byte(xml)
}

var correctionNumber = regexp.MustCompile(`Correction (\S+) of`)

// accrual, monthly: an EU client in EUR, a US client in USD without a tax ID
// and a UK client in GBP with one, issued through KSeF, and a CHF sale to a
// Swiss buyer issued elsewhere, fetched and booked; each currency's rates,
// paid, the JPK with K_11 and K_12, VAT-UE with the EU buyer only, closed;
// the next month the US invoice corrected into the closed month, a JPK
// korekta only
func TestE2E_ForeignBuyers_Accrual(t *testing.T) {
	k, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	setUpForeignClients(t)

	day("2026-11-02")
	eu := newDraft(t, `--client uab --price 5000 --period 2026-10`)
	aga(t, `invoice issue `+eu+` --yes`)
	us := newDraft(t, `--client example-inc --period 2026-10`)
	out := aga(t, `invoice issue `+us+` --yes`)
	assert.Contains(t, out, "Buyer:     Example Inc. (US, no tax ID)")
	assert.Contains(t, out, "9000.00 USD, np I: in JPK K_11, not in VAT-UE")
	usXML := sentXML(t, k, us)
	for _, want := range []string{"<BrakID>1</BrakID>", "<KodWaluty>USD</KodWaluty>", "<P_13_8>9000.00</P_13_8>", "<P_12>np I</P_12>", "<P_18>1</P_18>"} {
		assert.Contains(t, usXML, want)
	}
	uk := newDraft(t, `--client uk --period 2026-10`)
	aga(t, `invoice issue `+uk+` --yes`)
	assert.Contains(t, sentXML(t, k, uk), "<NrID>GB123456789</NrID>")

	k.AddSale(ksefFake.Sale{KSeFNumber: "5555555555-20261102-5FDCC580000C-C6", InvoiceNumber: "CH/2026/10/1", BuyerName: "Beispiel AG",
		BuyerID: "CHE-123.456.789 MWST", BuyerIDType: "Other", Currency: "CHF", IssueDate: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
		Net: "8000.00", Gross: "8000.00", XML: chfSaleXML(t)})
	assert.Contains(t, aga(t, `invoice fetch`), "sale CH/2026/10/1 to Beispiel AG (CHE-123.456.789 MWST), 8000.00 CHF, np I, issued elsewhere")
	aga(t, `invoice book CH/2026/10/1 --yes`)

	next := aga(t, `next`)
	for _, cur := range []string{"USD", "GBP", "CHF"} {
		assert.Contains(t, next, cur+" rate for 2026-10-31: not fetched yet", "aga next asks for each currency's rates")
	}
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	aga(t, `books pay `+eu+` --date 2026-11-10 --amount 5000`)
	aga(t, `books pay `+us+` --date 2026-11-10 --amount 9000`)
	aga(t, `books pay `+uk+` --date 2026-11-10 --amount 700`)
	aga(t, `books pay CH/2026/10/1 --date 2026-11-10 --amount 8000`)

	close := aga(t, `next`)
	assert.Contains(t, close, "3 sales to buyers outside the EU (np I): in JPK K_11, not in VAT-UE")
	assert.Contains(t, close, "JPK_V7M and VAT-UE on 2026-11-25", "the EU sale's VAT-UE")
	aga(t, `books jpk-v7m 2026-10 --validate`)
	jpk := readBooksFile(t, "jpk/2026/JPK_V7M_2026-10.xml")
	assert.Equal(t, 4, strings.Count(jpk, "<K_11>"))
	assert.Equal(t, 1, strings.Count(jpk, "<K_12>"), "np II only")
	assert.Contains(t, jpk, "<NrKontrahenta>BRAK</NrKontrahenta>")
	assert.Contains(t, jpk, "<NrKontrahenta>CHE-123.456.789 MWST</NrKontrahenta>")
	aga(t, `books vat-ue 2026-10 --validate`)
	ue := readBooksFile(t, "jpk/2026/VAT-UE_2026-10.xml")
	assert.Contains(t, ue, "123456789")
	for _, never := range []string{"GB123456789", "CHE", "Example Inc."} {
		assert.NotContains(t, ue, never)
	}
	aga(t, `books period close 2026-10`)

	// November: the US invoice was half the month, a mistake: its correction
	// lands in the closed October, a korekta of PPE and JPK_V7M only
	day("2026-11-20")
	out = aga(t, `invoice correct `+us+` --qty 0.5 --cause mistake --reason "half the month"`)
	kor := correctionNumber.FindStringSubmatch(out)
	require.NotNil(t, kor, out)
	aga(t, `invoice issue `+kor[1]+` --yes`)
	assert.Contains(t, sentXML(t, k, kor[1]), "<P_13_8>-4500.00</P_13_8>")
	next = aga(t, `next`)
	assert.Contains(t, next, "file the korekta of PPE, JPK_V7M (")
	assert.NotContains(t, next, "file the korekta of PPE, JPK_V7M, VAT-UE")
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")

	// a payment in another currency than its invoice's: books pay refuses it,
	// and one written by hand is a problem of the books, which no close gets
	// past
	assert.Contains(t, agaFails(t, `books pay `+us+` --date 2026-11-20 --amount 10 --currency EUR`),
		"invoice "+us+" is in USD: record the payment in USD")
	writeBooksFile(t, "inputs/payments/2026/2026-11-20_"+strings.ReplaceAll(us, "/", "-")+"_01.json", `{
  "schema": "payment/v1",
  "invoice": "`+us+`",
  "date": "2026-11-20",
  "amount": "10.00",
  "currency": "EUR",
  "seq": 1
}
`)
	out = aga(t, `books replay --reason "a payment written by hand"`)
	assert.Contains(t, out, "payment of 2026-11-20 is in EUR, the invoice in USD")
	agaFails(t, `books period close 2026-11`)
}

// cash, quarterly, as the user files: a US client in USD issued in the
// quarter's first month and paid in its third, an EU client in EUR; the np I
// row in its service month, VAT-UE with the EU buyer only, the quarter's
// VAT-7K counting it in P_11, not P_12
func TestE2E_ForeignBuyers_CashQuarter(t *testing.T) {
	_, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method cash --vat-filing quarterly --vat-registration 2024-05 --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	setUpForeignClients(t)

	day("2026-11-02")
	us := newDraft(t, `--client example-inc --period 2026-10`)
	aga(t, `invoice issue `+us+` --yes`)
	eu := newDraft(t, `--client uab --price 5000 --period 2026-10`)
	aga(t, `invoice issue `+eu+` --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books pay `+eu+` --date 2026-11-10 --amount 5000`)
	aga(t, `books vat-ue 2026-10 --validate`)
	assert.NotContains(t, readBooksFile(t, "jpk/2026/VAT-UE_2026-10.xml"), "Example Inc.")
	closeMonth(t, "2026-10", "2026-11-03")
	oct := readBooksFile(t, "jpk/2026/JPK_V7K_2026-10.xml")
	assert.Contains(t, oct, "<NrKontrahenta>BRAK</NrKontrahenta>", "the np I row is October's, its service month, though unpaid")
	assert.Equal(t, 2, strings.Count(oct, "<K_11>"))
	assert.Equal(t, 1, strings.Count(oct, "<K_12>"))

	day("2026-12-02")
	aga(t, `books fx-fetch`)
	closeMonth(t, "2026-11", "2026-12-02")
	day("2027-01-05")
	aga(t, `books pay `+us+` --date 2026-12-10 --amount 9000`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2027-01-05 --for 2026-12 --as-expected`)
	aga(t, `books jpk-v7k 2026-12 --validate`)
	dec := readBooksFile(t, "jpk/2026/JPK_V7K_2026-12.xml")
	assert.Contains(t, dec, "<Kwartal>4</Kwartal>")
	p11 := regexp.MustCompile(`<P_11>(\d+)</P_11>`).FindStringSubmatch(dec)
	p12 := regexp.MustCompile(`<P_12>(\d+)</P_12>`).FindStringSubmatch(dec)
	require.NotNil(t, p11, dec)
	require.NotNil(t, p12, dec)
	assert.NotEqual(t, p11[1], p12[1], "P_11 has the np I sale, P_12 the EU one only")
	assert.NotContains(t, dec, "<SprzedazWiersz>", "December has no rows of its own: the payment of an np I sale moves nothing")
	aga(t, `books period close 2026-12`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

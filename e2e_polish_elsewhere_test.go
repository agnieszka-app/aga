package main

import (
	"os"
	"strings"
	"testing"
	"time"

	ksefFake "github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// elsewhereXML is a Polish sale another program issued, in the shape of MF's
// samples (fa3's fixture), numbered number, issued on issued for services
// ending on end, with the edits given
func elsewhereXML(t *testing.T, number, issued, end string, edits ...[2]string) []byte {
	t.Helper()
	data, err := os.ReadFile("internal/fa3/testdata/sale-domestic-mf-shape.xml")
	require.NoError(t, err)
	xml := string(data)
	for _, e := range append([][2]string{{"<P_2>FV/2026/10/007</P_2>", "<P_2>" + number + "</P_2>"},
		{"<P_1>2026-11-02</P_1>", "<P_1>" + issued + "</P_1>"}, {"<P_6>2026-10-31</P_6>", "<P_6>" + end + "</P_6>"}}, edits...) {
		require.Equal(t, 1, strings.Count(xml, e[0]), e[0])
		xml = strings.Replace(xml, e[0], e[1], 1)
	}
	return []byte(xml)
}

// seedElsewhere puts a sale issued elsewhere into the fake KSeF
func seedElsewhere(t *testing.T, k *ksefFake.Server, ksefNumber, number, issued string, xml []byte) {
	t.Helper()
	day, err := time.Parse(time.DateOnly, issued)
	require.NoError(t, err)
	k.AddSale(ksefFake.Sale{KSeFNumber: ksefNumber, InvoiceNumber: number, BuyerName: "ACME Sp. z o.o.", BuyerID: polishNIP, BuyerIDType: "Nip",
		Currency: "PLN", IssueDate: day, Invoicing: day, Net: "1600.00", Gross: "1968.00", XML: xml})
}

// accrual: a sale marked metoda kasowa fetched before October closes, with
// the note in the close step; another issued on 5 November for October,
// fetched after October closed: October's korekta
func TestE2E_PolishElsewhere_Accrual(t *testing.T) {
	k, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	aga(t, `ksef config --token e2e-token --env test`)

	day("2026-11-03")
	seedElsewhere(t, k, "5555555555-20261102-5FDCC580000A-B1", "FV/2026/10/007", "2026-11-02",
		elsewhereXML(t, "FV/2026/10/007", "2026-11-02", "2026-10-31", [2]string{"<P_16>2</P_16>", "<P_16>1</P_16>"}))
	out := aga(t, `invoice fetch --from 2026-11-01 --to 2026-11-03`)
	assert.Contains(t, out, "sale FV/2026/10/007 to ACME Sp. z o.o. (NIP "+polishNIP+"), 1968.00 PLN gross, issued elsewhere: book it with aga invoice book FV/2026/10/007")
	out = aga(t, `invoice book FV/2026/10/007 --yes`)
	assert.Contains(t, out, "the invoice is marked metoda kasowa (P_16) and the books' settings of 2026-10 are not the cash method")
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	next := aga(t, `next`)
	assert.Contains(t, next, "File 2026-10 and close it")
	assert.Contains(t, next, "(aga says this until 2026-10 is closed, not after)")
	assert.Contains(t, aga(t, `books period show 2026-10`), "NOTES")
	aga(t, `books jpk-v7m 2026-10 --validate`)
	assert.Contains(t, readBooksFile(t, "jpk/2026/JPK_V7M_2026-10.xml"), "<K_19>1600.00</K_19>")
	aga(t, `books period close 2026-10`)
	assert.NotContains(t, aga(t, `next`), "metoda kasowa", "the note is gone with the month")

	// issued on 5 November for October, fetched once October is closed
	day("2026-11-06")
	seedElsewhere(t, k, "5555555555-20261105-5FDCC580000A-B2", "FV/2026/10/008", "2026-11-05",
		elsewhereXML(t, "FV/2026/10/008", "2026-11-05", "2026-10-31"))
	aga(t, `invoice fetch --from 2026-11-04 --to 2026-11-06`)
	aga(t, `invoice book FV/2026/10/008 --yes`)
	next = aga(t, `next`)
	assert.Contains(t, next, "FV/2026/10/008 in 2026-10: changed since 2026-10 was closed")
	aga(t, `books correct FV/2026/10/008 --period 2026-10 --target original --reason "issued after October was filed"`)
	assert.Contains(t, aga(t, `next`), "aga books jpk-v7m 2026-10 --validate")
	aga(t, `books jpk-v7m 2026-10 --validate`)
	aga(t, `books period amend 2026-10 --reason "korekta filed on 2026-11-06"`)
	assert.NotContains(t, aga(t, `next`), "File the korekty of closed months")
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

// the cash method, quarterly: a sale paid partly before its invoice was
// issued, in its service month; the buyer's status asked by aga next; the
// quarter's VAT-7K; a sale the books cannot hold, skipped, with its month's
// close saying so
func TestE2E_PolishElsewhere_CashQuarter(t *testing.T) {
	k, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method cash --vat-filing quarterly --vat-registration 2024-05 --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	aga(t, `ksef config --token e2e-token --env test`)

	day("2026-11-03")
	seedElsewhere(t, k, "5555555555-20261102-5FDCC580000A-C1", "FV/2026/10/007", "2026-11-02",
		elsewhereXML(t, "FV/2026/10/007", "2026-11-02", "2026-10-31", [2]string{"<P_16>2</P_16>", "<P_16>1</P_16>"}))
	seedElsewhere(t, k, "5555555555-20261102-5FDCC580000A-C2", "FV/2026/10/009", "2026-11-02",
		elsewhereXML(t, "FV/2026/10/009", "2026-11-02", "2026-10-31", [2]string{"<P_16>2</P_16>", "<P_16>1</P_16>"},
			[2]string{"<KodKraju>PL</KodKraju>\n      <AdresL1>ul. Świętokrzyska", "<KodKraju>DE</KodKraju>\n      <AdresL1>ul. Świętokrzyska"}))
	out := aga(t, `invoice fetch --from 2026-11-01 --to 2026-11-03`)
	assert.Contains(t, out, "FV/2026/10/009 to ACME Sp. z o.o. (NIP "+polishNIP+"), net 1600.00 PLN, issued elsewhere, cannot be booked by aga from its XML")
	assert.Contains(t, out, "the books cannot hold this sale")
	out = aga(t, `invoice book FV/2026/10/007 --yes`)
	assert.NotContains(t, out, "metoda kasowa (P_16) and the books", "marked, as the settings are the cash method")
	aga(t, `invoice skip FV/2026/10/009 --reason "a German branch: in the other bookkeeping"`)

	aga(t, `books pay FV/2026/10/007 --date 2026-10-28 --amount 984.00`)
	next := aga(t, `next`)
	assert.Contains(t, next, "aga books buyer-status FV/2026/10/007")
	assert.Contains(t, aga(t, `books buyer-status FV/2026/10/007`), "active on 2026-10-31")
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	next = aga(t, `next`)
	assert.Contains(t, next, "sale FV/2026/10/009 to ACME Sp. z o.o. is skipped, as the books cannot hold it: aga's JPK, PIT and JPK_EWP figures of 2026-10 miss it")
	assert.Contains(t, aga(t, `books period show 2026-10`), "paid on 2026-10-28")
	aga(t, `books jpk-v7k 2026-10 --validate`)
	oct := readBooksFile(t, "jpk/2026/JPK_V7K_2026-10.xml")
	assert.Contains(t, oct, "<K_19>800.00</K_19>", "half the gross paid before the invoice: half the VAT, in October")
	aga(t, `books period close 2026-10`)

	day("2026-12-02")
	aga(t, `books pay FV/2026/10/007 --date 2026-11-20 --amount 984.00`)
	aga(t, `books zus-paid --date 2026-12-02 --for 2026-11 --as-expected`)
	aga(t, `books jpk-v7k 2026-11 --validate`)
	aga(t, `books period close 2026-11`)

	day("2027-01-05")
	aga(t, `books zus-paid --date 2027-01-05 --for 2026-12 --as-expected`)
	aga(t, `books jpk-v7k 2026-12 --validate`)
	dec := readBooksFile(t, "jpk/2026/JPK_V7K_2026-12.xml")
	for _, want := range []string{"<Kwartal>4</Kwartal>", "<P_19>1600</P_19>", "<P_20>368</P_20>", "<P_51>368</P_51>"} {
		assert.Contains(t, dec, want, "the quarter's VAT-7K sums both payments")
	}
	aga(t, `books period close 2026-12`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

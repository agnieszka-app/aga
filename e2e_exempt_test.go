package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// importOfServices is an EU subscription for the services of from to to,
// unpaid on the document, so taxed when its services end
func importOfServices(number, from, to, net string) string {
	return fmt.Sprintf(`{"schema":"purchase-invoice/v1","number":%q,"issue_date":%q,
  "service_period":{"from":%q,"to":%q},"currency":"EUR",
  "supplier":{"name":"Cloud Ireland Ltd","country":"IE","vat_id":"IE1234567T"},
  "items":[{"name":"Workspace","quantity":"1","unit":"service","net_price":%q}],
  "net_total":%q,"vat_treatment":"reverse_charge","deductible":true,"vat_rate":"23",
  "source":{"file":"%s.pdf","sha256":"%064d"}}`, number, to, from, to, net, net, number, len(number))
}

// accrual, monthly, exempt under art. 113 from the books' start in October
// with 227 000 zł of domestic sales before them: an EU and a Polish client
// in October, the Polish invoice exempt ("zw"), VAT-UE alone and no
// JPK_V7M; in November the limit passed on the 30th, a small exempt sale
// that fits, the big one refused, the loss recorded and the big one issued
// again with VAT; November's JPK_V7M from the loss day, with an import of
// the days before it and no deduction for it
func TestE2E_Exempt_LossByTheLimit(t *testing.T) {
	k, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471 --vat-status exempt --no-excluded-services --domestic-sales-ytd 227000`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	setUpIssuing(t, `--item-name "Usługi programistyczne" --item-price 12000 --item-vat-rate 23`)
	aga(t, `invoice client add --nip `+polishNIP+` --id acme-small --yes --item-name "Konsultacja" --item-price 600 --item-vat-rate 23`)

	day("2026-11-02")
	eu := newDraft(t, `--client uab --price 5000 --period 2026-10`)
	aga(t, `invoice issue `+eu+` --yes`)
	pl := newDraft(t, `--client acme --period 2026-10`)
	out := aga(t, `invoice issue `+pl+` --yes`)
	for _, want := range []string{"12000.00 PLN (zwolnienie z VAT, art. 113)", "Limit:     1000.00 PLN left in 2026 once it is booked", "Invoice " + pl + " is in KSeF"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "Account:", "an exempt seller's account is not asked about")
	xml := sentXML(t, k, pl)
	for _, want := range []string{"<P_12>zw</P_12>", "<P_13_7>12000.00</P_13_7>", "<P_15>12000.00</P_15>", "<P_19>1</P_19>", "<P_19A>art. 113 ust. 1 ustawy o VAT</P_19A>", "<P_16>2</P_16>"} {
		assert.Contains(t, xml, want)
	}
	assert.NotContains(t, xml, "<P_19N>")

	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	aga(t, `books pay `+eu+` --date 2026-11-10 --amount 5000`)
	aga(t, `books pay `+pl+` --date 2026-11-10 --amount 12000.00`)
	assert.Contains(t, agaFails(t, `books jpk-v7m 2026-10`), "2026-10 is a month of the VAT exemption (art. 113) all month: no JPK_V7M is filed for it")
	aga(t, `books vat-ue 2026-10 --validate`)
	assert.Contains(t, readBooksFile(t, "jpk/2026/VAT-UE_2026-10.xml"), "123456789", "VAT-UE alone, for the EU buyer")
	next := aga(t, `next`)
	assert.Contains(t, next, "2026-10 is complete: PPE and DRA are due on 2026-11-20, VAT-UE on 2026-11-25; no JPK_V7M, as you are exempt from VAT (art. 113) all month")
	assert.Contains(t, next, "VAT exemption limit 2026: 239000.00 of 240000.00 PLN counted by 2026-10-31, 1000.00 PLN left")
	aga(t, `books period close 2026-10`)

	// November: 600 zł still fits, 12 000 zł do not
	day("2026-12-01")
	small := newDraft(t, `--client acme-small --period 2026-11`)
	aga(t, `invoice issue `+small+` --yes`)
	big := newDraft(t, `--client acme --period 2026-11 --again`)
	refused := agaFails(t, `invoice issue `+big+` --yes`)
	assert.Contains(t, refused, "invoice "+big+" is not sent:")
	assert.Contains(t, refused, "take the year's domestic sales from 239000.00 to 251600.00 PLN, above the limit of 240000.00 PLN for 2026 (art. 113 ust. 1)")
	assert.Contains(t, refused, "aga books vat-status --from 2026-11-30 --active --cause limit")

	out = aga(t, `books vat-status --from 2026-11-30 --active --cause limit --reason "the limit passed"`)
	assert.Contains(t, out, "Register as podatnik VAT czynny with a VAT-R update before your next taxed sale")
	out = aga(t, `invoice new --replace `+big+` --again`)
	assert.Contains(t, out, "+ 23% VAT", "the day of the loss: taxed unless asked")
	aga(t, `invoice issue `+big+` --yes`)
	assert.Contains(t, sentXML(t, k, big), "<P_13_1>12000.00</P_13_1>")
	euNov := newDraft(t, `--client uab --price 5000 --period 2026-11`)
	aga(t, `invoice issue `+euNov+` --yes`)
	write(t, "ie.json", importOfServices("IE-1101", "2026-11-01", "2026-11-15", "100.00"))
	aga(t, `books import-purchase ie.json --yes`)

	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-12-02 --for 2026-11 --as-expected`)
	next = aga(t, `next`)
	assert.Contains(t, next, "the VAT status changes on 2026-11-30 (active, limit): file the VAT-R update with the tax office, if you have not")
	assert.Contains(t, next, "2026-11 has days exempt from VAT (art. 113) and days with Polish VAT: its JPK_V7M lists the sales of the days with VAT, VAT-UE the whole month")
	aga(t, `books jpk-v7m 2026-11 --validate`)
	jpk := readBooksFile(t, "jpk/2026/JPK_V7M_2026-11.xml")
	for _, want := range []string{"<K_19>12000.00</K_19>", "<K_20>2760.00</K_20>", "<K_11>", "<K_29>", "<K_30>"} {
		assert.Contains(t, jpk, want)
	}
	assert.NotContains(t, jpk, small, "the exempt sale of the loss day is not in it")
	assert.NotContains(t, jpk, "<K_42>", "an import of an exempt day is not deducted")
	assert.Contains(t, aga(t, `books vat-limit 2026`), "Over the limit by 11600.00 PLN")
	aga(t, `books vat-ue 2026-11 --validate`)
	aga(t, `books period close 2026-11`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

// active books return to the exemption on 1 October with September's VAT
// surplus carried: refunded in September's declaration, closed already,
// through its korekta and an amend
func TestE2E_Exempt_ReturnWithASurplus(t *testing.T) {
	newBooksUser(t)
	day := func(d string) { t.Setenv("AGA_TODAY", d) }
	day("2026-09-01")
	aga(t, `books init --nip 5555555555 --start 2026-09 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	day("2026-09-15")
	write(t, "sept.json", purchaseJSON("FV/0009/09/2026", "2026-09-10", "1000.00", "230.00", "1230.00"))
	aga(t, `books import-purchase sept.json --yes`)
	day("2026-10-02")
	write(t, "invoice.json", saleJSON("FV/2026/09/001", "2026-09", "30", "2026-10-01"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20261001-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-10-02 --for 2026-09 --as-expected`)
	aga(t, `books jpk-v7m 2026-09`)
	aga(t, `books period close 2026-09`)

	out := aga(t, `books vat-status --from 2026-10-01 --exempt --no-excluded-services`)
	assert.Contains(t, out, "aga cannot check art. 113 ust. 11 here, the books holding no loss or giving up of the exemption")
	assert.Contains(t, out, "2026-09 carries a VAT surplus of 230 PLN into 2026-10, a month of the exemption, which has no declaration to take it")
	assert.Contains(t, out, "aga books vat-refund 2026-09 --amount 230 --reason ..., then file its korekta and run aga books period amend 2026-09")
	assert.Contains(t, out, "art. 91 ust. 7")

	assert.Contains(t, agaFails(t, `books vat-refund 2026-09 --amount 230`), "2026-09 is closed: a refund recorded for it, as 2026-10 is exempt from VAT, needs --reason")
	aga(t, `books vat-refund 2026-09 --amount 230 --reason "back to the exemption"`)
	next := aga(t, `next`)
	assert.Contains(t, next, "closed with P_39 0 and refund P_54 0, the inputs now give P_39 0 and P_54 230")
	out = aga(t, `books jpk-v7m 2026-09`)
	assert.Contains(t, out, "a korekta (CelZlozenia 2)")
	aga(t, `books period amend 2026-09 --reason "JPK_V7M korekta filed"`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
	require.NotContains(t, aga(t, `next`), "carries a VAT surplus")
}

// usSubscription is a US subscription in USD for the services of from to to,
// unpaid on the document, so taxed when its services end
func usSubscription(number, from, to, net string) string {
	return fmt.Sprintf(`{"schema":"purchase-invoice/v1","number":%q,"issue_date":%q,
  "service_period":{"from":%q,"to":%q},"currency":"USD",
  "supplier":{"name":"Acme Software Inc.","country":"US","vat_id":""},
  "items":[{"name":"Pro plan","quantity":"1","unit":"service","net_price":%q}],
  "net_total":%q,"vat_treatment":"reverse_charge",
  "source":{"file":"%s.pdf","sha256":"%064d"}}`, number, to, from, to, net, net, number, len(number))
}

// polishSaleJSON is a sale to a Polish business at 23% for the services of
// the month to to, issued on to
func polishSaleJSON(number, to, net, vat, gross string) string {
	return fmt.Sprintf(`{"schema":"sale-invoice/v1","number":%q,"issue_date":%q,
  "service_period":{"from":"%s-01","to":%q},"currency":"PLN",
  "seller":{"name":"Jan Kowalski","nip":"5555555555"},
  "buyer":{"name":"ACME Sp. z o.o.","country":"PL","nip":"5260250274"},
  "items":[{"name":"Software development","quantity":"1","unit":"service","net_price":%q,"vat_rate":"23"}],
  "net_total":%q,"vat":[{"rate":"23","net":%q,"vat":%q}],"gross_total":%q,"vat_treatment":"domestic",
  "source":{"file":"invoice.pdf","sha256":%q}}`, number, to, to[:7], to, net, net, net, vat, gross, sourceSHA(number))
}

// exempt books from October with an EU and a US subscription in October:
// its VAT-9M written and confirmed as filed by the close; a late import of
// October found in November, whose korekta the amend records; November,
// exempt with no import, closes with neither VAT-9M nor JPK_V7M
func TestE2E_Exempt_VAT9M(t *testing.T) {
	newBooksUser(t)
	day := func(d string) { t.Setenv("AGA_TODAY", d) }
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471 --vat-status exempt --no-excluded-services`)
	write(t, "ie.json", importOfServices("IE-1001", "2026-10-01", "2026-10-31", "100.00"))
	aga(t, `books import-purchase ie.json --yes`)
	write(t, "us.json", usSubscription("INV-1001", "2026-10-01", "2026-10-31", "50.00"))
	aga(t, `books import-purchase us.json --yes`)

	day("2026-11-02")
	write(t, "invoice.json", saleJSON("FV/2026/10/001", "2026-10", "31", "2026-10-31"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20261031-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-02 --for 2026-10 --as-expected`)
	next := aga(t, `next`)
	assert.Contains(t, next, "2026-10 is complete: PPE and DRA are due on 2026-11-20, VAT-9M with its VAT and VAT-UE on 2026-11-25; no JPK_V7M, as you are exempt from VAT (art. 113) all month")
	assert.Contains(t, next, "(VAT-9M P_18), with no right to deduct it, by 2026-11-25")
	assert.Contains(t, next, "registration for VAT-UE before it (art. 97 ust. 3 pkt 1)")
	assert.Contains(t, next, "aga books vat-9m 2026-10 --validate")
	assert.Contains(t, aga(t, `books period show 2026-10`), "VAT-9M 2026-10, the imports of services of a month of the exemption (due 2026-11-25)")

	out := aga(t, `books vat-9m 2026-10 --validate`)
	assert.Contains(t, out, "valid against the VAT-9M(11) schema")
	xml := readBooksFile(t, "jpk/2026/VAT-9M_2026-10.xml")
	for _, want := range []string{`<CelZlozenia poz="P_7">1</CelZlozenia>`, "<Miesiac>10</Miesiac>", "<P_10>", "<P_11>", "<P_12>", "<P_13>", "<P_14>0</P_14>", "<P_18>"} {
		assert.Contains(t, xml, want)
	}
	for _, field := range []string{"P_10", "P_11", "P_12", "P_13", "P_18"} {
		assert.NotContains(t, xml, "<"+field+">0</"+field+">", "both imports in their fields")
	}
	aga(t, `books vat-ue 2026-10 --validate`)
	out = aga(t, `books period close 2026-10`)
	assert.Contains(t, out, "jpk/2026/VAT-9M_2026-10.xml (v1) recorded as filed")

	// a late import of October: the korekta
	day("2026-11-10")
	write(t, "late.json", importOfServices("IE-1002-L", "2026-10-01", "2026-10-20", "300.00"))
	aga(t, `books import-purchase late.json --yes`)
	aga(t, `books fx-fetch`)
	next = aga(t, `next`)
	assert.Contains(t, next, "VAT-9M of 2026-10: closed with VAT-9M P_10 ")
	assert.Contains(t, next, "aga books vat-9m 2026-10 --validate    # the VAT-9M korekta to file")
	assert.NotContains(t, next, "jpk-v7m")
	out = aga(t, `books vat-9m 2026-10 --validate`)
	assert.Contains(t, out, "jpk/2026/VAT-9M_2026-10.v2.xml: a korekta of v1:")
	assert.Contains(t, out, "with interest for late payment (odsetki za zwłokę) from 2026-11-26")
	assert.Contains(t, readBooksFile(t, "jpk/2026/VAT-9M_2026-10.v2.xml"), `<CelZlozenia poz="P_7">2</CelZlozenia>`)
	out = aga(t, `books period amend 2026-10 --reason "VAT-9M korekta filed"`)
	assert.Contains(t, out, "jpk/2026/VAT-9M_2026-10.v2.xml (v2) recorded as filed")

	// November: exempt, no import
	day("2026-12-01")
	write(t, "nov.json", saleJSON("FV/2026/11/001", "2026-11", "30", "2026-11-30"))
	aga(t, `books import nov.json --ksef-number 5555555555-20261130-0A1B2C3D4E5F-02 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-12-01 --for 2026-11 --as-expected`)
	assert.Contains(t, aga(t, `next`), "2026-11 is complete: PPE and DRA are due on 2026-12-20, VAT-UE on 2026-12-25; no JPK_V7M, as you are exempt from VAT (art. 113) all month")
	assert.Contains(t, agaFails(t, `books vat-9m 2026-11`), "2026-11 has no import of services: it has no VAT-9M")
	aga(t, `books vat-ue 2026-11 --validate`)
	aga(t, `books period close 2026-11`)
	assert.NoFileExists(t, filepath.Join(os.Getenv("AGA_BOOKS_DIR"), "jpk", "2026", "VAT-9M_2026-11.xml"))
	assert.NoFileExists(t, filepath.Join(os.Getenv("AGA_BOOKS_DIR"), "jpk", "2026", "JPK_V7M_2026-11.xml"))
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

// the limit passed in October by a sale booked late, with October closed
// exempt with an import and November closed exempt and empty: the loss moves
// back into October, so October's VAT-9M gets its korekta to zero and
// October and November their first JPK_V7M (CelZlozenia 1, November's with
// nothing in it), each amended in order
func TestE2E_Exempt_VAT9MSideChange(t *testing.T) {
	newBooksUser(t)
	day := func(d string) { t.Setenv("AGA_TODAY", d) }
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471 --vat-status exempt --no-excluded-services --domestic-sales-ytd 235000`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	write(t, "ie.json", importOfServices("IE-1001", "2026-10-01", "2026-10-10", "100.00"))
	aga(t, `books import-purchase ie.json --yes`)
	day("2026-11-02")
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-02 --for 2026-10 --as-expected`)
	aga(t, `books vat-9m 2026-10 --validate`)
	aga(t, `books period close 2026-10`)
	day("2026-12-01")
	aga(t, `books zus-paid --date 2026-12-01 --for 2026-11 --as-expected`)
	aga(t, `books period close 2026-11`)

	// a sale of 20 October, booked late, passed the limit
	day("2026-12-05")
	write(t, "late.json", polishSaleJSON("FV/2026/10/050", "2026-10-20", "10000.00", "2300.00", "12300.00"))
	aga(t, `books vat-status --from 2026-10-20 --active --cause limit --reason "a sale booked late passed the limit"`)
	aga(t, `books import late.json --yes`)
	next := aga(t, `next`)
	assert.Contains(t, next, "VAT status of 2026-10: closed exempt from VAT (art. 113) all month, the VAT status now gives it days with Polish VAT: file its first JPK_V7M (aga books jpk-v7m 2026-10) and the korekta to zero of its VAT-9M (aga books vat-9m 2026-10)")
	assert.Contains(t, next, "VAT status of 2026-11: closed exempt from VAT (art. 113) all month, the VAT status now gives it days with Polish VAT: file its first JPK_V7M (aga books jpk-v7m 2026-11), with no rows if it has none")
	aga(t, `books correct FV/2026/10/050 --period 2026-10 --target original --reason "booked late"`)

	out := aga(t, `books jpk-v7m 2026-10 --validate`)
	assert.Contains(t, out, `after filing it: aga books period amend 2026-10 --reason "first JPK_V7M filed"`)
	assert.NotContains(t, out, "CelZlozenia 2")
	jpk := readBooksFile(t, "jpk/2026/JPK_V7M_2026-10.xml")
	for _, want := range []string{`<CelZlozenia poz="P_7">1</CelZlozenia>`, "<K_19>10000.00</K_19>", "<K_20>2300.00</K_20>", "<K_29>", "<K_30>"} {
		assert.Contains(t, jpk, want)
	}
	assert.NotContains(t, jpk, "<K_42>", "the import of an exempt day, undeducted")
	aga(t, `books vat-9m 2026-10 --validate`)
	vat9M := readBooksFile(t, "jpk/2026/VAT-9M_2026-10.v2.xml")
	assert.Contains(t, vat9M, `<CelZlozenia poz="P_7">2</CelZlozenia>`)
	assert.Contains(t, vat9M, "<P_18>0</P_18>")
	assert.Contains(t, agaFails(t, `books period amend 2026-11 --reason "first JPK_V7M filed"`), "amend 2026-10 first")
	out = aga(t, `books period amend 2026-10 --reason "first JPK_V7M filed"`)
	assert.Contains(t, out, "jpk/2026/JPK_V7M_2026-10.xml (v1) recorded as filed")
	assert.Contains(t, out, "jpk/2026/VAT-9M_2026-10.v2.xml (v2) recorded as filed")

	aga(t, `books jpk-v7m 2026-11 --validate`)
	assert.Contains(t, readBooksFile(t, "jpk/2026/JPK_V7M_2026-11.xml"), `<CelZlozenia poz="P_7">1</CelZlozenia>`)
	out = aga(t, `books period amend 2026-11 --reason "first JPK_V7M filed"`)
	assert.Contains(t, out, "jpk/2026/JPK_V7M_2026-11.xml (v1) recorded as filed")
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
	assert.NotContains(t, aga(t, `next`), "VAT status of")
}

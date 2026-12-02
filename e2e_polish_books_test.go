package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// domesticSaleJSON is a PLN invoice to a Polish business: 1000.00 at 23%
// and 500.00 at 8%, for the services of month (YYYY-MM) ending on its day
// end; cash marks it "metoda kasowa"
func domesticSaleJSON(number, month, end, issued string, cash bool) string {
	marker := ""
	if cash {
		marker = `,
  "cash_method": true`
	}
	return fmt.Sprintf(`{
  "schema": "sale-invoice/v1",
  "number": %q,
  "issue_date": %q,
  "service_period": {"from": "%s-01", "to": "%s-%s"},
  "currency": "PLN",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "ACME Sp. z o.o.", "country": "PL", "nip": "5260250274", "address": "ul. Świętokrzyska 12, 00-916 Warszawa"},
  "items": [
    {"name": "Software development", "quantity": "1", "unit": "service", "net_price": "1000.00", "vat_rate": "23"},
    {"name": "Training", "quantity": "1", "unit": "service", "net_price": "500.00", "vat_rate": "8"}
  ],
  "net_total": "1500.00",
  "vat": [{"rate": "23", "net": "1000.00", "vat": "230.00"}, {"rate": "8", "net": "500.00", "vat": "40.00"}],
  "gross_total": "1770.00",
  "vat_treatment": "domestic"%s,
  "source": {"file": "invoice.pdf", "sha256": %q}
}
`, number, issued, month, month, end, marker, sourceSHA(number))
}

// writeBooksFile writes a file into the books by hand, as a user would
func writeBooksFile(t *testing.T, rel, content string) {
	t.Helper()
	path := filepath.Join(os.Getenv("AGA_BOOKS_DIR"), filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func readBooksFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("AGA_BOOKS_DIR"), filepath.FromSlash(rel)))
	require.NoError(t, err)
	return string(data)
}

// the books half of Polish sales, on accrual and monthly: an EU and a Polish
// sale in October, the JPK_V7M with both, a VAT-UE with the EU buyer only,
// the month closed; a later discount in November, written by hand
func TestE2E_PolishBooks_Accrual(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_TODAY", "2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})

	t.Setenv("AGA_TODAY", "2026-11-03")
	write(t, "eu.json", saleJSON("FV/2026/10/001", "2026-10", "31", "2026-11-01"))
	aga(t, `books import eu.json --ksef-number 5555555555-20261101-0A1B2C3D4E5F-01 --yes`)
	write(t, "pl.json", domesticSaleJSON("FV/2026/10/002", "2026-10", "31", "2026-11-02", false))
	aga(t, `books import pl.json --ksef-number 5555555555-20261102-0A1B2C3D4E5F-02 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	aga(t, `books pay FV/2026/10/002 --date 2026-11-10 --amount 1770.00`)

	show := aga(t, `books period show 2026-10`)
	assert.Contains(t, show, "NIP 5260250274  ACME Sp. z o.o.  FV/2026/10/002")
	assert.Contains(t, show, "domestic sales: P_17 500, P_18 40, P_19 1000, P_20 230")

	aga(t, `books jpk-v7m 2026-10 --validate`)
	xml := readBooksFile(t, "jpk/2026/JPK_V7M_2026-10.xml")
	for _, part := range []string{"<KodKrajuNadaniaTIN>PL</KodKrajuNadaniaTIN>", "<NrKontrahenta>5260250274</NrKontrahenta>",
		"<K_19>1000.00</K_19>", "<K_20>230.00</K_20>", "<K_17>500.00</K_17>", "<K_18>40.00</K_18>",
		"<P_19>1000</P_19>", "<P_20>230</P_20>", "<P_38>270</P_38>", "<P_51>270</P_51>", "<PodatekNalezny>270.00</PodatekNalezny>"} {
		assert.Contains(t, xml, part)
	}
	assert.Contains(t, xml, "<K_11>", "the EU sale keeps its K_11")

	aga(t, `books vat-ue 2026-10 --validate`)
	ue := readBooksFile(t, "jpk/2026/VAT-UE_2026-10.xml")
	assert.Contains(t, ue, "123456789", "the EU buyer")
	assert.NotContains(t, ue, "5260250274", "never the Polish buyer")
	assert.Contains(t, aga(t, `next`), "VAT to pay for 2026-10: 270 PLN (P_51), by 2026-11-25")
	aga(t, `books period close 2026-10`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")

	// a discount agreed in December, on the 23% line: a later cause, in its own month
	t.Setenv("AGA_TODAY", "2026-12-04")
	writeBooksFile(t, "inputs/sale-corrections/2026/KOR-2026-12-001.json", fmt.Sprintf(`{
  "schema": "sale-correction/v1",
  "number": "KOR/2026/12/001",
  "issue_date": "2026-12-03",
  "booked_on": "2026-12-03",
  "ksef_number": "5555555555-20261203-0A1B2C3D4E5F-03",
  "corrects": {"number": "FV/2026/10/002", "issue_date": "2026-11-02", "ksef_number": "5555555555-20261102-0A1B2C3D4E5F-02", "period": "2026-10"},
  "cause": "later",
  "reason": "rabat",
  "currency": "PLN",
  "items": [{"item": 1, "net_before": "1000.00", "net_after": "900.00", "vat_rate_before": "23", "vat_rate_after": "23"}],
  "vat_before": [{"rate": "23", "net": "1000.00", "vat": "230.00"}, {"rate": "8", "net": "500.00", "vat": "40.00"}],
  "vat_after": [{"rate": "23", "net": "900.00", "vat": "207.00"}, {"rate": "8", "net": "500.00", "vat": "40.00"}],
  "source": {"file": "kor.xml", "sha256": %q}
}
`, sourceSHA("KOR/2026/12/001")))
	aga(t, `books replay --reason "a discount, booked by hand"`)
	show = aga(t, `books period show 2026-12`)
	assert.Contains(t, show, "KOR/2026/12/001")
	assert.Contains(t, show, "K_19 -100.00, K_20 -23.00")
	assert.NotContains(t, aga(t, `books period show 2026-10`), "unresolved", "October is untouched: a later cause")
	// books verify wants the correction's FA(3) XML, which invoice correct
	// writes from Task 14 on; Task 21's walkthrough issues one
}

// the books half on the cash method, filed quarterly: a Polish sale paid in
// two parts, its buyer's status written by hand, the quarter's VAT-7K
func TestE2E_PolishBooks_CashQuarter(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_TODAY", "2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method cash --vat-filing quarterly --vat-registration 2024-05 --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})

	t.Setenv("AGA_TODAY", "2026-11-03")
	write(t, "pl.json", domesticSaleJSON("FV/2026/10/001", "2026-10", "31", "2026-11-02", true))
	aga(t, `books import pl.json --ksef-number 5555555555-20261102-0A1B2C3D4E5F-01 --yes`)
	writeBooksFile(t, "inputs/sales/2026/FV-2026-10-001.buyer-status.json",
		`{"schema":"buyer-status/v1","invoice":"FV/2026/10/001","nip":"5260250274","for_date":"2026-10-31","asked_on":"2026-11-03","status":"active"}`+"\n")
	aga(t, `books replay --reason "the buyer's status, from a printout of the white list"`)
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	assert.Contains(t, aga(t, `books jpk-v7k 2026-10`), "0 sales rows", "nothing paid in October: no row")
	aga(t, `books period close 2026-10`)

	t.Setenv("AGA_TODAY", "2026-12-02")
	aga(t, `books pay FV/2026/10/001 --date 2026-11-10 --amount 885.00`)
	aga(t, `books zus-paid --date 2026-12-02 --for 2026-11 --as-expected`)
	assert.Contains(t, aga(t, `books jpk-v7k 2026-11`), "1 sales rows", "half paid: half the VAT")
	nov := readBooksFile(t, "jpk/2026/JPK_V7K_2026-11.xml")
	assert.Contains(t, nov, "<K_19>500.00</K_19>")
	assert.Contains(t, nov, "<K_20>115.00</K_20>")
	aga(t, `books period close 2026-11`)

	t.Setenv("AGA_TODAY", "2027-01-05")
	aga(t, `books pay FV/2026/10/001 --date 2026-12-04 --amount 885.00`)
	aga(t, `books zus-paid --date 2027-01-05 --for 2026-12 --as-expected`)
	aga(t, `books jpk-v7k 2026-12 --validate`)
	dec := readBooksFile(t, "jpk/2026/JPK_V7K_2026-12.xml")
	for _, part := range []string{"<Kwartal>4</Kwartal>", "<P_19>1000</P_19>", "<P_20>230</P_20>", "<P_17>500</P_17>", "<P_18>40</P_18>", "<P_38>270</P_38>", "<P_51>270</P_51>"} {
		assert.Contains(t, dec, part, "the quarter's VAT-7K sums both payments")
	}
	assert.Equal(t, 1, strings.Count(dec, "<SprzedazWiersz>"), "December's own row only")
	assert.Contains(t, aga(t, `next`), "VAT to pay for 2026-Q4: 270 PLN (P_51), by 2027-01-25")
	assert.Contains(t, aga(t, `books period show 2026-12`), "paid on 2026-12-04")
	aga(t, `books period close 2026-12`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

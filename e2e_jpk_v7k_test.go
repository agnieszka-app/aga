package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// saleJSON is an EUR invoice for the services of month (YYYY-MM), ending on
// its day end
func saleJSON(number, month, end, issued string) string {
	return fmt.Sprintf(`{
  "schema": "sale-invoice/v1",
  "number": %q,
  "issue_date": %q,
  "service_period": {"from": "%s-01", "to": "%s-%s"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": %q}
}
`, number, issued, month, month, end, sourceSHA(number))
}

// sourceSHA is a source document hash of its own for each number
func sourceSHA(number string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(number))) }

// purchaseJSON is a PLN invoice from a Polish supplier of net and vat
func purchaseJSON(number, issued, net, vat, gross string) string {
	return fmt.Sprintf(`{"schema": "domestic-purchase/v1", "number": %q, "issue_date": %q, "currency": "PLN",
  "supplier": {"name": "Cowork Sp. z o.o.", "nip": "1234563218"},
  "lines": [{"name": "Coworking", "net": %q, "vat_rate": "23", "vat": %q}],
  "net_total": %q, "vat_total": %q, "gross_total": %q,
  "source": {"file": "cowork.pdf", "sha256": %q}}
`, number, issued, net, vat, net, vat, gross, sourceSHA(number))
}

// editSettings changes settings.json as a hand edit, committed by replay
func editSettings(t *testing.T, reason string, edit func(map[string]any)) {
	t.Helper()
	path := filepath.Join(os.Getenv("AGA_BOOKS_DIR"), "inputs", "settings.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var settings map[string]any
	require.NoError(t, json.Unmarshal(data, &settings))
	edit(settings)
	out, err := json.MarshalIndent(settings, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(out, '\n'), 0o600))
	aga(t, `books replay --reason "`+reason+`"`)
}

// a small taxpayer on the cash method, registered for VAT in May 2024,
// files September 2026 monthly, then Q4 quarterly: two ledger-only months,
// December with the quarter's VAT-7K carrying September's surplus, and a
// purchase found in October after the quarter is filed, with its korekty
func TestE2E_JPKV7K_Quarter(t *testing.T) {
	newBooksUser(t)
	books := os.Getenv("AGA_BOOKS_DIR")

	t.Setenv("AGA_TODAY", "2026-09-01")
	aga(t, `books init --nip 5555555555 --start 2026-09 --zus-type full --vat-method cash --vat-registration 2024-05 --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})

	// september, filed monthly: a sale, and a purchase paid in the month,
	// whose 230 PLN VAT is a surplus carried on
	t.Setenv("AGA_TODAY", "2026-09-15")
	write(t, "sept.json", purchaseJSON("FV/0009/09/2026", "2026-09-10", "1000.00", "230.00", "1230.00"))
	aga(t, `books import-purchase sept.json --yes`)
	aga(t, `books pay FV/0009/09/2026 --date 2026-09-15 --amount 1230.00`)
	t.Setenv("AGA_TODAY", "2026-10-02")
	write(t, "invoice.json", saleJSON("FV/2026/09/001", "2026-09", "30", "2026-10-01"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20261001-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-10-02 --for 2026-09 --as-expected`)
	next := aga(t, `next`)
	assert.Contains(t, next, "vat_method is cash and vat_filing is monthly for 2026-09: the 12 months of art. 99 ust. 3a pkt 1 from the VAT registration in 2024-05 ended with 2025-04")
	aga(t, `books jpk-v7m 2026-09`)
	aga(t, `books period close 2026-09`)

	// from october the settings file quarterly
	editSettings(t, "quarterly VAT filing from Q4", func(s map[string]any) {
		periods := s["periods"].([]any)
		q := map[string]any{}
		for k, v := range periods[len(periods)-1].(map[string]any) {
			q[k] = v
		}
		q["from"], q["vat_filing"] = "2026-10", "quarterly"
		s["periods"] = append(periods, q)
	})

	// october, month 1: the ledger only
	t.Setenv("AGA_TODAY", "2026-11-02")
	write(t, "invoice.json", saleJSON("FV/2026/10/001", "2026-10", "31", "2026-11-01"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20261101-0A1B2C3D4E5F-02 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-02 --for 2026-10 --as-expected`)
	next = aga(t, `next`)
	assert.Contains(t, next, "2026-10 is complete: PPE and DRA are due on 2026-11-20, the JPK_V7K ledger and VAT-UE on 2026-11-25; the VAT-7K of 2026-Q4 and its VAT on 2027-01-25")
	assert.Contains(t, next, "$ aga books jpk-v7k 2026-10 --validate")
	assert.NotContains(t, next, "vat_method is cash and vat_filing is monthly for 2026-10", "cash and quarterly after the 12 months")
	assert.Contains(t, agaFails(t, `books jpk-v7m 2026-10`), "2026-10 is filed quarterly (vat_filing in settings.json): write its JPK_V7K with aga books jpk-v7k 2026-10")
	assert.Contains(t, aga(t, `books jpk-v7k 2026-10`), "jpk/2026/JPK_V7K_2026-10.xml: 1 sales rows, 0 purchase rows, the ledger only: the quarter 2026-Q4 is declared with 2026-12")
	assert.Contains(t, aga(t, `books period show 2026-10`), "no declaration and no VAT to pay this month: the quarter 2026-Q4 is declared with 2026-12, from the surplus of 230 PLN carried into it")
	aga(t, `books period close 2026-10`)

	// november, month 2: no refund of its own
	t.Setenv("AGA_TODAY", "2026-12-02")
	write(t, "invoice.json", saleJSON("FV/2026/11/001", "2026-11", "30", "2026-12-01"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20261201-0A1B2C3D4E5F-03 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-12-02 --for 2026-11 --as-expected`)
	assert.Contains(t, agaFails(t, `books vat-refund 2026-11 --amount 100`), "2026-11 is a month of a quarter filed quarterly, which has no declaration of its own: the quarter's refund goes with its third month: aga books vat-refund 2026-12 --amount 100")
	aga(t, `books jpk-v7k 2026-11`)
	aga(t, `books period close 2026-11`)

	// december, month 3: December's ledger with the quarter's VAT-7K, from
	// September's surplus
	t.Setenv("AGA_TODAY", "2027-01-05")
	write(t, "invoice.json", saleJSON("FV/2026/12/001", "2026-12", "31", "2027-01-04"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20270104-0A1B2C3D4E5F-04 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2027-01-05 --for 2026-12 --as-expected`)
	assert.Contains(t, aga(t, `books jpk-v7k 2026-12`), "jpk/2026/JPK_V7K_2026-12.xml: 1 sales rows, 0 purchase rows, the VAT-7K of 2026-Q4: VAT to pay 0 PLN")
	xml, err := os.ReadFile(filepath.Join(books, "jpk", "2026", "JPK_V7K_2026-12.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(xml), "<Kwartal>4</Kwartal>")
	assert.Contains(t, string(xml), "<P_39>230</P_39>", "September's surplus carried into the quarter")
	assert.Equal(t, 1, strings.Count(string(xml), "<SprzedazWiersz>"), "December's ledger")
	aga(t, `books period close 2026-12`)

	// a coworking invoice of october, paid in october, found after the
	// quarter is filed: october's ledger korekta, then the VAT-7K's
	t.Setenv("AGA_TODAY", "2027-01-10")
	write(t, "late.json", purchaseJSON("FV/0031/10/2026", "2026-10-10", "100.00", "23.00", "123.00"))
	aga(t, `books import-purchase late.json --yes`)
	aga(t, `books pay FV/0031/10/2026 --date 2026-10-12 --amount 123.00`)
	next = aga(t, `next`)
	assert.Contains(t, next, "the VAT-7K of 2026-Q4: filed with P_38 0 and P_48 230, the quarter's months now give P_38 0 and P_48 253")
	assert.Contains(t, next, "aga books jpk-v7k")
	assert.Contains(t, agaFails(t, `books period amend 2026-12 --reason "the quarter"`), "2026-10 changed too, and VAT carries from month to month: amend 2026-10 first")
	assert.Contains(t, aga(t, `books jpk-v7k 2026-10`), "a korekta (CelZlozenia 2) of the ledger only, against v1")
	aga(t, `books period amend 2026-10 --reason "JPK_V7K korekta filed"`)
	assert.Contains(t, aga(t, `books jpk-v7k 2026-12`), "a korekta (CelZlozenia 2) of the declaration only, against v1")
	aga(t, `books period amend 2026-12 --reason "JPK_V7K korekta filed"`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

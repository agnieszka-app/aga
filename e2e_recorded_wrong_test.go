package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// payments recorded wrong, as a user meets them: a sale's payment into a
// closed month before its rate is stored, then fetched, decided and amended;
// a ZUS payment recorded late in a closed month and the PPE amended; two ZUS
// records on one day and one taken out; a sale paid with the wrong date and
// one entered twice, taken out and recorded again
func TestE2E_RecordedWrong(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_TODAY", "2026-09-01")
	aga(t, `books init --nip 5555555555 --start 2026-09 --zus-type full --health-mode current-year`)

	t.Setenv("AGA_TODAY", "2026-10-02")
	write(t, "sep.json", saleJSON("FV/2026/09/001", "2026-09", "25", "2026-09-25"))
	aga(t, `books import sep.json --ksef-number 5555555555-20260925-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	aga(t, `books period close 2026-09`)

	// the payment lands in closed September and needs a rate not stored yet
	out := aga(t, `books pay FV/2026/09/001 --date 2026-09-29 --amount 5000`)
	assert.Contains(t, out, "2026-09 is closed: fetch the rate (aga books fx-fetch), then aga says what this payment changes there; a wrong date is taken back with aga books unpay.\n")
	out = aga(t, `books fx-fetch`)
	assert.Contains(t, out, "invoice FV/2026/09/001 in 2026-09: changed since 2026-09 was closed (PIT 21012.00 -> 21014.00 PLN")
	aga(t, `books correct FV/2026/09/001 --period 2026-09 --target original --reason "paid in September"`)
	assert.Contains(t, aga(t, `next`), "aga books period amend 2026-09")
	aga(t, `books period amend 2026-09 --reason "korekta filed"`)
	assert.Regexp(t, `revenue +21014\.00\n`, aga(t, `books period show 2026-09`))

	// a ZUS payment recorded late in closed September: the PPE's korekta
	out = aga(t, `books zus-paid --date 2026-09-25 --for 2026-09 --as-expected`)
	assert.Contains(t, out, "PPE 2026-09: ZUS paid in 2026-09 changed since it was closed: social 0.00 -> 1649.82 PLN, health 0.00 -> 498.35 PLN")
	assert.Contains(t, out, "or file the korekta of PPE for 2026-09 and record it (aga books period amend 2026-09 --reason …)")
	assert.Contains(t, aga(t, `next`), `aga books period amend 2026-09 --reason "korekta of PPE filed"`)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
	aga(t, `books period amend 2026-09 --reason "korekta of PPE filed"`)
	show := aga(t, `books period show 2026-09`)
	assert.Regexp(t, `- social contributions paid +1649\.82\n`, show)
	assert.Regexp(t, `- 50% of health contribution paid +249\.18\n`, show)
	assert.NotContains(t, aga(t, `next`), "changed since it was closed")

	// two ZUS records on one day: October's and more for September
	t.Setenv("AGA_TODAY", "2026-10-21")
	aga(t, `books zus-paid --date 2026-10-20 --for 2026-10 --as-expected`)
	aga(t, `books zus-paid --date 2026-10-20 --for 2026-09 --social 50.00 --labour-fund 0.00 --health 0.00`)
	zus := filepath.Join(os.Getenv("AGA_BOOKS_DIR"), "inputs", "zus", "2026")
	assert.FileExists(t, filepath.Join(zus, "2026-10-20.json"))
	assert.FileExists(t, filepath.Join(zus, "2026-10-20_2026-09.json"))
	out = agaFails(t, `books zus-paid --date 2026-10-20 --for 2026-09 --social 20.00`)
	assert.Contains(t, out, "a ZUS payment for 2026-09 on 2026-10-20 is already recorded; if you paid again that day, take it out (aga books unpay --zus --date 2026-10-20 --for 2026-09 --reason …) and record the sum")
	out = agaFails(t, `books unpay --zus --date 2026-10-20 --reason "for the wrong month" --yes`)
	assert.Contains(t, out, "2026-10-20 has 2 of them (for 2026-09: social 50.00, Fundusz Pracy 0.00, health 0.00; for 2026-10: social 1649.82")
	out = aga(t, `books unpay --zus --date 2026-10-20 --for 2026-09 --reason "for the wrong month" --yes`)
	assert.Contains(t, out, "ZUS:       payment for 2026-09 on 2026-10-20: social 50.00, Fundusz Pracy 0.00, health 0.00\n")
	assert.Contains(t, out, "2026-09 is closed: it keeps what it was closed with, so books period show 2026-09 goes on counting this payment for it.\n")
	assert.NoFileExists(t, filepath.Join(zus, "2026-10-20_2026-09.json"))
	assert.FileExists(t, filepath.Join(zus, "2026-10-20.json"))

	// October's sale: paid with the wrong date, then entered twice
	t.Setenv("AGA_TODAY", "2026-11-12")
	write(t, "oct.json", saleJSON("FV/2026/10/001", "2026-10", "31", "2026-11-02"))
	aga(t, `books import oct.json --ksef-number 5555555555-20261102-0A1B2C3D4E5F-02 --yes`)
	aga(t, `books pay FV/2026/10/001 --date 2026-11-02 --amount 5000`)
	out = aga(t, `books unpay FV/2026/10/001 --date 2026-11-02 --reason "the date of the invoice, not of the transfer" --yes`)
	assert.Contains(t, out, "Payment:   5000.00 EUR on 2026-11-02, invoice FV/2026/10/001 (seq 1)\n")
	aga(t, `books pay FV/2026/10/001 --date 2026-11-10 --amount 5000`)
	aga(t, `books pay FV/2026/10/001 --date 2026-11-10 --amount 5000`)
	out = agaFails(t, `books unpay FV/2026/10/001 --date 2026-11-10 --reason "entered twice" --yes`)
	assert.Contains(t, out, "invoice FV/2026/10/001 has 2 payments on 2026-11-10 (seq 1: 5000.00 EUR on 2026-11-10; 2: 5000.00 EUR on 2026-11-10); add --seq")
	aga(t, `books unpay FV/2026/10/001 --date 2026-11-10 --seq 2 --reason "entered twice" --yes`)
	aga(t, `books fx-fetch`)
	payments := filepath.Join(os.Getenv("AGA_BOOKS_DIR"), "inputs", "payments", "2026")
	entries, err := os.ReadDir(payments)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	assert.Equal(t, []string{"2026-09-29_FV-2026-09-001_01.json", "2026-11-10_FV-2026-10-001_01.json"}, names)
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

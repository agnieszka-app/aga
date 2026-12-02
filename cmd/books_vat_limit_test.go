package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exemptJSON is a PLN invoice exempt under art. 113 to a Polish business,
// issued on issued for the services of to's month
func exemptJSON(number, issued, to, net string) string {
	sum := sha256.Sum256([]byte(number + to + net + "zw"))
	return fmt.Sprintf(`{
  "schema": "sale-invoice/v1",
  "number": %q,
  "issue_date": %q,
  "service_period": {"from": "%s-01", "to": %q},
  "currency": "PLN",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "ACME Sp. z o.o.", "country": "PL", "nip": "5260250274"},
  "items": [{"name": "Software development", "quantity": "1", "unit": "service", "net_price": %q}],
  "net_total": %q,
  "vat_treatment": "exempt",
  "source": {"file": "invoice.pdf", "sha256": %q}
}`, number, issued, to[:7], to, net, net, hex.EncodeToString(sum[:]))
}

func runVATLimit(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &booksVATLimitOptions{}
	var rest []string
	for _, a := range args {
		if strings.HasPrefix(a, "--") {
			rest = append(rest, a)
		} else {
			o.year = a
		}
	}
	parseOpts(t, o, rest...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// exemptBooks are books from 2026-01, exempt from their first day
func exemptBooksRepo(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "accrual", "--vat-status", "exempt", "--no-excluded-services")
	return r
}

func TestBooksVATLimit(t *testing.T) {
	r := exemptBooksRepo(t)
	for _, inv := range []string{
		exemptJSON("FV/2026/06/001", "2026-06-30", "2026-06-30", "120000.00"),
		domesticJSON("FV/2026/03/001", "2026-03-31", "2026-03-31", "1000.00", "230.00", "1230.00"),
		exemptJSON("FV/2026/09/001", "2026-09-30", "2026-09-30", "100000.00"),
	} {
		_, err := runImport(t, r, "", writeInvoice(t, inv), "--yes")
		require.NoError(t, err)
	}
	out, err := runVATLimit(t, r, "2026")
	require.NoError(t, err)
	assert.Contains(t, out, "VAT exemption limit 2026 (art. 113 ust. 1): 240000.00 PLN\n")
	assert.Contains(t, out, "VAT status: exempt from 2026-01-01\n")
	assert.Contains(t, out, "  2026-03-31  FV/2026/03/001                        1000.00      1000.00\n", "a taxed sale counts too")
	assert.Contains(t, out, "  2026-06-30  FV/2026/06/001, exempt              120000.00    121000.00\n")
	assert.Contains(t, out, "  2026-09-30  FV/2026/09/001, exempt              100000.00    221000.00\n")
	assert.Contains(t, out, "Left: 19000.00 PLN\n")

	out, err = runVATLimit(t, r, "2026", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"count": "221000.00"`)
	assert.Contains(t, out, `"left": "19000.00"`)
	assert.Contains(t, out, `"exempt": true`)

	out, err = runVATLimit(t, r, "2025")
	require.NoError(t, err)
	assert.Contains(t, out, "VAT exemption limit 2025 (art. 113 ust. 1): 200000.00 PLN\n")
	assert.Contains(t, out, "No sales to Polish businesses in 2025.\n")

	_, err = runVATLimit(t, r, "twenty")
	assert.EqualError(t, err, `invalid year "twenty"`)

	// period show computes the count by the month's end
	show := &booksPeriodShowOptions{}
	s, buf, _ := testStreams("")
	require.NoError(t, show.run(r, "2026-09", s))
	assert.Contains(t, buf.String(), "VAT 2026-09: exempt under art. 113 all month, no JPK_V7M")
	assert.Contains(t, buf.String(), "VAT exemption limit 2026: 221000.00 of 240000.00 PLN counted by 2026-09-30, 19000.00 PLN left (aga books vat-limit 2026)")
}

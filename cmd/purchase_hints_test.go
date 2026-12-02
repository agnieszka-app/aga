package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the preview prints the hints under their lines; a line whose choice already
// follows its hint has none
func TestInvoiceBook_Hints(t *testing.T) {
	xml := strings.Replace(string(purchaseFixture(t)), "<NrWierszaFa>2</NrWierszaFa>", "<NrWierszaFa>2</NrWierszaFa>\n      <GTU>GTU_02</GTU>", 1)
	r := fetchedBooks(t, xml)
	out, err := runBook(t, r, purchaseID, "N\n")
	assert.ErrorContains(t, err, "is not booked")
	assert.Contains(t, out, "  2. Kadry i płace, wrzesień 2026: net 333.33, VAT 76.67 at 23, deducted in full (default)\n"+
		"     hint: line 2 looks like fuel (GTU_02): half if it is for a mixed-use vehicle (art. 86a)\n")
	assert.Equal(t, 1, strings.Count(out, "hint:"))

	out, err = runBook(t, r, purchaseID, "2=half\nN\n")
	assert.ErrorContains(t, err, "is not booked")
	after := out[strings.LastIndex(out, "Purchase:  "):]
	assert.NotContains(t, after, "hint:", "half already")
}

// a purchase imported without its XML gets the word and amount hints of its
// own lines
func TestBooksImportPurchase_Hints(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "accrual")
	doc := `{"schema":"domestic-purchase/v1","number":"FV/77","issue_date":"2026-10-01",
  "currency":"PLN","supplier":{"name":"Hotel Testowy","nip":"1234563218"},
  "lines":[{"name":"Usługi noclegowe","net":"300.00","vat_rate":"8","vat":"24.00"},
    {"name":"Laptop Dell 7450","quantity":"1","net":"10800.00","vat_rate":"23","vat":"2484.00"},
    {"name":"Kawa","net":"10.00","vat_rate":"23","vat":"2.30"}],
  "net_total":"11110.00","vat_total":"2510.30","gross_total":"13620.30",
  "source":{"file":"FV.pdf","sha256":"` + strings.Repeat("a", 64) + `"}}`
	out, err := runImportPurchase(t, r, "n\n", writeInvoice(t, doc))
	assert.ErrorContains(t, err, "import cancelled")
	require.Contains(t, out, "     hint: line 1 looks like accommodation (nocleg): none (art. 88 ust. 1 pkt 4), unless bought for resale\n")
	assert.Contains(t, out, "     hint: line 2 costs 10800.00 PLN net a unit: check whether it is a fixed asset (K_40/K_41); 10,000 PLN is aga's round threshold for asking\n")
	assert.Equal(t, 2, strings.Count(out, "hint:"))
}

package cmd

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
)

// summaryBlocks are the hand-aligned summaries, by the keys of their lines:
// a label with its padding inside the translated text, or a continuation
// line that starts with the padding
var summaryBlocks = map[string][]string{
	// printInvoiceToImport, with what invoice issue, books import and
	// invoice book print after it
	"sale": {
		"Invoice:   %s, issued %s\n",
		"Service:   %s .. %s\n",
		"Buyer:     %s (%s)\n",
		"Net total: %s (%s)\n",
		"Due date:  %s\n",
		"Notes:     %s\n",
		"Buyer VAT: %s\n",
		"Account:   %s\n",
		"KSeF:      %s environment\n",
		"KSeF:      %s\n",
	},
	// printPurchaseToImport
	"purchase": {
		"Purchase:  %s, issued %s, received %s\n",
		"Service:   %s .. %s\n",
		"Supplier:  %s (%s)\n",
		"Net total: %s %s (%s)\n",
		"VAT:       %s%%, %s\n",
		"Paid:      %s %s on %s\n",
		"Tax point: %s, payment of %s %s\n",
		"Tax point: %s, service end, for %s %s unless paid before (aga books pay)\n",
	},
	// printDomesticToImport
	"domestic purchase": {
		"Purchase:  %s, issued %s, received %s\n",
		"Corrects:  %s of %s\n",
		"Delivered: %s\n",
		"Supplier:  %s (NIP %s)\n",
		"KSeF:      %s\n",
		"KSeF:      none (BFK)\n",
		"           the supplier is on the metoda kasowa (MK)\n",
		"Totals:    net %s, VAT %s, gross %s %s\n",
		"           printed: rate %s, VAT %s PLN\n",
		"Paid:      %s %s on %s\n",
		"Booked:    %s PLN deducted\n",
		"Deduction: none\n",
		"Deduction: lowered by %s PLN in %s, the month it was received\n",
		"Deduction: %s PLN as paid (cash method), not before %s (aga books pay)\n",
		"Deduction: %s PLN in %s\n",
	},
	// invoice skip --replace of a booked purchase
	"skip booked": {
		"Purchase:  %s from %s, deducting %s PLN\n",
		"Payment:   %s %s on %s, removed with it\n",
	},
	// ksef send's confirmation
	"ksef send": {
		"Invoice:     %s\n",
		"Buyer:       %s (%s)\n",
		"Net total:   %s\n",
		"Environment: %s\n",
	},
}

// valueColumn is the column, in runes, where the value of a summary line
// starts: after the label's colon and its padding, or after the padding of a
// continuation line
func valueColumn(line string) int {
	start := 0
	if !strings.HasPrefix(line, " ") {
		start = strings.IndexByte(line, ':') + 1
	}
	rest := strings.TrimLeft(line[start:], " ")
	return utf8.RuneCountInString(line[:len(line)-len(rest)])
}

func TestSummaryBlocks_ValuesLineUp(t *testing.T) {
	withLanguage(t)
	for _, lang := range []i18n.Lang{i18n.EN, i18n.PL} {
		i18n.Set(lang)
		for block, keys := range summaryBlocks {
			want := valueColumn(i18n.T(keys[0]))
			for _, k := range keys[1:] {
				assert.Equal(t, want, valueColumn(i18n.T(k)), "%s, %s: %q starts its value elsewhere than %q", lang, block, i18n.T(k), i18n.T(keys[0]))
			}
		}
	}
}

func TestValueColumn(t *testing.T) {
	assert.Equal(t, 11, valueColumn("Invoice:   FV/1\n"))
	assert.Equal(t, 12, valueColumn("Właściciel: X\n"), "runes, not bytes")
	assert.Equal(t, 11, valueColumn("           the supplier\n"))
}

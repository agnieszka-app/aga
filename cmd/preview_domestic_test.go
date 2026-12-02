package cmd

import (
	"bytes"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// polishDraft is the draft invoice new makes for the Polish client acme
func polishDraft(t *testing.T, initArgs ...string) (string, invoices.SaleRecord) {
	t.Helper()
	r := polishClientBooks(t, initArgs...)
	out, err := runNew(t, r, "--client", "acme", "--period", "2026-09")
	require.NoError(t, err)
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	for _, s := range recs.Sales {
		if s.Client == "acme" {
			return out, s
		}
	}
	t.Fatal("no draft for acme")
	return "", invoices.SaleRecord{}
}

func TestPreview_PolishDraft(t *testing.T) {
	out, _ := polishDraft(t)
	for _, want := range []string{"Net total", "12000.00 PLN", "VAT 23%", "2760.00 PLN (net 12000.00)", "Gross total", "14760.00 PLN"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "metoda kasowa", "accrual books")

	cash, _ := polishDraft(t, "--vat-method", "cash")
	assert.Contains(t, cash, "metoda kasowa", "in Polish whatever the language")
}

// a wrong rate, 23 → 8: the difference per rate and the gross difference
func TestPreview_PolishCorrection(t *testing.T) {
	_, rec := polishDraft(t)
	d := rec.Draft
	before := append([]books.InvoiceItem(nil), d.Items...)
	d.Items = append([]books.InvoiceItem(nil), d.Items...)
	d.Items[0].VATRate = "8"
	d.Correction = &fa3.Correction{Cause: books.CauseMistake, Reason: "błędna stawka", ItemsBefore: before, VATBefore: d.VAT,
		Corrects: fa3.Corrected{Number: d.Number, IssueDate: d.IssueDate, KSeFNumber: "5555555555-20261001-0A1B2C3D4E5F-01"}}
	d.ComputeDomestic()
	var b bytes.Buffer
	printCorrectionDraft(&b, invoices.SaleRecord{Draft: d})
	out := b.String()
	for _, want := range []string{"Difference", "0.00 PLN", "VAT 23%", "-2760.00 PLN (net -12000.00)", "VAT 8%", "960.00 PLN (net 12000.00)",
		"Gross difference", "-1800.00 PLN"} {
		assert.Contains(t, out, want)
	}
}

// books import of a domestic JSON names the buyer by NIP and shows the VAT
// per rate and the gross
func TestPreview_DomesticImport(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01")
	out, err := runImport(t, r, "", writeInvoice(t, domesticJSON("FV/2026/10/007", "2026-11-02", "2026-10-31", "1000.00", "230.00", "1230.00")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "ACME Sp. z o.o. (5260250274)")
	assert.Contains(t, out, "1000.00 PLN, VAT 23% 230.00, gross 1230.00 PLN (VAT krajowy)")
}

// an np sale's previews say what they said before
func TestPreview_NpUnchanged(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01")
	out, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes")
	require.NoError(t, err)
	assert.Regexp(t, `Net total: \d+\.\d\d EUR \(odwrotne obciążenie\)`, out)
	assert.NotContains(t, out, "gross")
	assert.NotContains(t, out, "VAT 23%")
}

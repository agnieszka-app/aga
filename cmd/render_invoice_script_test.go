package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// python is the command that runs Python 3: python3, or on Windows the
// Python launcher; each must answer, as the python3 the Microsoft Store puts
// on PATH only offers to install Python
func python(t *testing.T) []string {
	t.Helper()
	candidates := [][]string{{"python3"}}
	if runtime.GOOS == "windows" {
		candidates = append(candidates, []string{"py", "-3"})
	}
	for _, c := range candidates {
		if exec.Command(c[0], append(c[1:], "--version")...).Run() == nil {
			return c
		}
	}
	t.Skip("python3 not installed")
	return nil
}

// renderInvoice runs scripts/render-invoice.py on a view file
func renderInvoice(t *testing.T, view string) (string, error) {
	t.Helper()
	py := python(t)
	out, err := exec.Command(py[0], append(py[1:], "-I", filepath.Join("..", "scripts", "render-invoice.py"), view)...).CombinedOutput()
	return string(out), err
}

func TestRenderInvoiceScript(t *testing.T) {
	html, err := renderInvoice(t, "testdata/fa-view/accepted.json")
	require.NoError(t, err, html)
	assert.Contains(t, html, `<svg xmlns="http://www.w3.org/2000/svg"`)
	assert.Contains(t, html, `<div class="label">5555555555-20261031-0123456789AB-01</div>`)
	assert.Contains(t, html, "https://qr-test.ksef.mf.gov.pl/invoice/5555555555/31-10-2026/")
	assert.Contains(t, html, "Odwrotne obciążenie / Reverse charge")
	assert.Contains(t, html, "8 000,00 EUR")
	assert.Contains(t, html, "WBKPPLPP")
	assert.NotContains(t, html, "PROJEKT")

	html, err = renderInvoice(t, "testdata/fa-view/pending.json")
	require.NoError(t, err, html)
	assert.Contains(t, html, `<div class="label">OFFLINE</div>`)
	assert.Contains(t, html, "KSeF jeszcze nie nadał numeru")

	html, err = renderInvoice(t, "testdata/fa-view/draft.json")
	require.NoError(t, err, html)
	assert.Contains(t, html, "PROJEKT / DRAFT")
	assert.NotContains(t, html, "<svg")

	out, err := renderInvoice(t, "testdata/fa-view/../../../schemas/examples/invoice-draft.json")
	require.Error(t, err)
	assert.True(t, strings.Contains(out, "expected invoice-view/v1"), out)
}

// a view with what aga invoice print adds (contact, issuer, payments) and
// one from before the VAT and gross columns both render
func TestRenderInvoiceScript_NewAndOldFields(t *testing.T) {
	html, err := renderInvoice(t, "testdata/fa-view/accepted.json")
	require.NoError(t, err, html)
	assert.Contains(t, html, "Kwota VAT")
	assert.Contains(t, html, "W tym")
	assert.Contains(t, html, "osiem tysięcy EUR 0/100")
	assert.NotContains(t, html, "Zapłacono", "fa view knows no payments")
	assert.NotContains(t, html, `<div class="signatures">`)

	data, err := os.ReadFile("testdata/fa-view/accepted.json")
	require.NoError(t, err)
	var view map[string]any
	require.NoError(t, json.Unmarshal(data, &view))
	seller := view["seller"].(map[string]any)
	seller["contact"] = map[string]any{"phone": "123456789", "email": "jan@example.com"}
	view["issuer"], view["paid"], view["outstanding"] = "Jan Kowalski", "3000.00", "5000.00"
	html, err = renderInvoice(t, writeView(t, view))
	require.NoError(t, err, html)
	assert.Contains(t, html, "123456789")
	assert.Contains(t, html, "jan@example.com")
	assert.Contains(t, html, "3 000,00 EUR")
	assert.Contains(t, html, `<div class="who">Jan Kowalski</div>`)

	delete(view, "rate_summary")
	delete(view, "amount_due_words")
	delete(view, "paid")
	delete(view, "outstanding")
	delete(view, "issuer")
	for _, it := range view["items"].([]any) {
		delete(it.(map[string]any), "vat_amount")
		delete(it.(map[string]any), "gross_amount")
	}
	html, err = renderInvoice(t, writeView(t, view))
	require.NoError(t, err, html)
	assert.Contains(t, html, "Razem netto")
	assert.NotContains(t, html, "Kwota VAT")
	assert.NotContains(t, html, "Słownie")
}

func writeView(t *testing.T, view map[string]any) string {
	t.Helper()
	data, err := json.Marshal(view)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "view.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func TestRenderInvoiceScript_RefusesACorrection(t *testing.T) {
	data, err := os.ReadFile("testdata/fa-view/accepted.json")
	require.NoError(t, err)
	var view map[string]any
	require.NoError(t, json.Unmarshal(data, &view))
	view["correction"] = map[string]any{"corrects": "FV/2026/10/001"}
	out, err := renderInvoice(t, writeView(t, view))
	require.Error(t, err)
	assert.Contains(t, out, "this is a correction invoice, which this script does not lay out; print it with aga invoice print")
}

// the script draws a domestic view: the buyer by NIP, a rate with its percent
func TestRenderInvoiceScript_Domestic(t *testing.T) {
	html, err := renderInvoice(t, "testdata/fa-view/domestic-draft.json")
	require.NoError(t, err, html)
	assert.Contains(t, html, "5260250274")
	assert.Contains(t, html, `<td class="rate">23%</td>`)
	assert.Contains(t, html, "mechanizm podzielonej płatności")
	assert.NotContains(t, html, "Numer VAT-UE", "a Polish buyer has no EU VAT ID")
	assert.NotContains(t, html, "Odwrotne obciążenie")
}

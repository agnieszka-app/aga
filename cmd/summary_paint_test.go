package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// green is the colour of a success mark, label the colour of a summary label
func green(s string) string { return "\x1b[32m" + s + "\x1b[0m" }
func label(s string) string { return "\x1b[34m" + s + "\x1b[0m" }
func warn(s string) string  { return "\x1b[33m" + s + "\x1b[0m" }
func title(s string) string { return "\x1b[1;34m" + s + "\x1b[0m" }
func bold(s string) string  { return "\x1b[1m" + s + "\x1b[0m" }

func TestCommitLine(t *testing.T) {
	const hash = "abc1234def5678"
	for _, lang := range []i18n.Lang{i18n.EN, i18n.PL} {
		t.Run(string(lang), func(t *testing.T) {
			withLanguage(t)
			i18n.Set(lang)
			plain := commitLine(cli.NewPainter(false), "book FV/1", hash)
			assert.Equal(t, i18n.Sprintf("✓ %s (commit %s)\n", "book FV/1", "abc1234"), plain)

			painted := commitLine(cli.NewPainter(true), "book FV/1", hash)
			assert.Equal(t, plain, stripColour(painted))
			assert.Contains(t, painted, green("✓")+" book FV/1")
			assert.Contains(t, painted, dim("abc1234")+")\n")
		})
	}
}

func TestPrintProblemHint_Painted(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	problems := state.ledger.Problems
	require.NotEmpty(t, problems, "no NBP rates fetched yet")

	var plain, painted bytes.Buffer
	printProblemHint(&plain, cli.NewPainter(false), problems)
	printProblemHint(&painted, cli.NewPainter(true), problems)
	assert.Equal(t, plain.String(), stripColour(painted.String()))
	header := strings.TrimSuffix(i18n.N("%d problem(s) in the books:\n", len(problems), len(problems)), "\n")
	assert.True(t, strings.HasPrefix(painted.String(), warn(header)+"\n"), "the header yellow, its newline outside: %q", painted.String())
	assert.Contains(t, painted.String(), "(run: "+prog("aga")+" "+prog("books")+" "+prog("fx-fetch")+")")
}

func TestPrintDraft_Painted(t *testing.T) {
	r := setupBooks(t)
	_, err := runNew(t, r, "--client", "uab-example", "--price", "5000")
	require.NoError(t, err)
	rec := loadSale(t, r, "FV/2026/10/001")

	var plain, painted bytes.Buffer
	printDraft(&plain, cli.NewPainter(false), rec)
	printDraft(&painted, cli.NewPainter(true), rec)
	assert.Equal(t, plain.String(), stripColour(painted.String()))
	assert.Contains(t, plain.String(), "  Net total:      5000.00 EUR\n", "the plain draft as before")
	assert.Contains(t, painted.String(), "  "+label("Net total:")+"      5000.00 EUR\n", "the label blue, the padding outside")
	assert.Contains(t, painted.String(), "Next: "+prog("aga")+" "+prog("invoice")+" "+prog("issue")+" FV/2026/10/001\n")
	assert.True(t, strings.HasPrefix(painted.String(), title("Draft FV/2026/10/001 for UAB Example (uab-example)")+"\n"), "the heading bold blue")
}

func TestPrintInvoiceToImport_Painted(t *testing.T) {
	r := newTestBooks(t)
	state, err := loadBooks(r)
	require.NoError(t, err)
	inv, err := books.Decode[books.SaleInvoice]([]byte(twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00")))
	require.NoError(t, err)
	rates, err := (&booksImportOptions{}).resolveRates(state, inv, nil)
	require.NoError(t, err)

	var plain, painted bytes.Buffer
	printInvoiceToImport(&plain, cli.NewPainter(false), inv, rates, nil)
	printInvoiceToImport(&painted, cli.NewPainter(true), inv, rates, nil)
	assert.Equal(t, plain.String(), stripColour(painted.String()))
	assert.True(t, strings.HasPrefix(painted.String(), label("Invoice:")+"   FV/1, "), painted.String())
	assert.Contains(t, painted.String(), "\n"+label("Net total:")+" ")
	for _, l := range strings.Split(painted.String(), "\n") {
		if strings.HasPrefix(l, "  ") {
			assert.NotContains(t, l, "\x1b", "an item line stays plain")
		}
	}
}

func TestPrintPurchaseToImport_Painted(t *testing.T) {
	inv, err := books.Decode[books.PurchaseInvoice]([]byte(purchaseJSON("INV-1", "Acme Inc", "US", "", "20.00", "")))
	require.NoError(t, err)

	var plain, painted bytes.Buffer
	printPurchaseToImport(&plain, cli.NewPainter(false), inv)
	printPurchaseToImport(&painted, cli.NewPainter(true), inv)
	assert.Equal(t, plain.String(), stripColour(painted.String()))
	assert.True(t, strings.HasPrefix(painted.String(), label("Purchase:")+"  INV-1, "), painted.String())
	assert.Contains(t, painted.String(), "\n  Pro plan: 1 × 20.00 USD\n", "the item line plain")
	assert.Contains(t, painted.String(), label("Tax point:")+" ")
	assert.Contains(t, painted.String(), "unless paid before ("+prog("aga")+" "+prog("books")+" "+prog("pay")+")\n")
}

func TestConfirmWith_BoldQuestion(t *testing.T) {
	s, out, _ := testStreams("n\n")
	assert.False(t, confirmWith(s, cli.NewPainter(true), "Import this invoice? [y/N] "))
	assert.Equal(t, bold("Import this invoice? [y/N] "), out.String())

	s, out, _ = testStreams("y\n")
	assert.True(t, confirmWith(s, cli.NewPainter(false), "Import this invoice? [y/N] "))
	assert.Equal(t, "Import this invoice? [y/N] ", out.String())
}

func TestSummaryStyle_PeriodShow(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	export, err := state.export("2026-09")
	require.NoError(t, err)
	require.NotEmpty(t, export.Problems, "no NBP rates fetched yet")

	var plain, painted bytes.Buffer
	books.WriteSummary(&plain, export)
	books.WriteSummaryStyled(&painted, export, summaryStyle(cli.NewPainter(true)))
	out := painted.String()
	assert.Equal(t, plain.String(), stripColour(out))
	assert.Contains(t, out, "\n\n"+title("EWIDENCJA PRZYCHODÓW")+"\n")
	assert.Contains(t, out, "\n\n"+warn("PROBLEMS")+"\n")
	assert.Contains(t, out, "(run: "+prog("aga")+" "+prog("books")+" "+prog("fx-fetch")+")")
	assert.Equal(t, plain.String(), func() string {
		var off bytes.Buffer
		books.WriteSummaryStyled(&off, export, summaryStyle(cli.NewPainter(false)))
		return off.String()
	}(), "an off painter changes nothing")
}

func TestPaintTable(t *testing.T) {
	var buf bytes.Buffer
	cli.FprintTable(&buf, []string{"Number", "Payment term", "Next"}, [][]string{
		{"FV/2026/10/001", "14", "aga invoice issue FV/2026/10/001"},
		{"FV/2026/10/002", "", ""},
	})
	plain := buf.String()
	painted := paintTable(cli.NewPainter(true), plain, true)
	assert.Equal(t, plain, stripColour(painted))
	assert.Contains(t, painted, "│ "+title("PAYMENT TERM")+" │", "a header cell painted, its padding and the borders not")
	assert.Contains(t, painted, prog("aga")+" "+prog("invoice")+" "+prog("issue")+" FV/2026/10/001 │")
	for _, l := range strings.Split(painted, "\n") {
		if strings.HasPrefix(l, "┌") || strings.HasPrefix(l, "├") || strings.HasPrefix(l, "└") {
			assert.NotContains(t, l, "\x1b", "a rule stays plain")
		}
	}
	assert.Equal(t, plain, paintTable(cli.NewPainter(false), plain, true))

	noHeader := paintTable(cli.NewPainter(true), "│ aga next │\n", false)
	assert.Equal(t, "│ "+prog("aga")+" "+prog("next")+" │\n", noHeader, "without a header every line is a row")
}

func TestPaintColumns(t *testing.T) {
	plain := "TYPE          ALLOWED  REASON\nfull          yes      run aga books zus-check first\n"
	painted := paintColumns(cli.NewPainter(true), plain)
	assert.Equal(t, plain, stripColour(painted))
	assert.True(t, strings.HasPrefix(painted, title("TYPE          ALLOWED  REASON")+"\n"), painted)
	assert.Contains(t, painted, "run "+prog("aga")+" "+prog("books")+" "+prog("zus-check")+" first\n")
}

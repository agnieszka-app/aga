package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// helpIn renders the help of the command at path in language l
func helpIn(t *testing.T, l i18n.Lang, path ...string) string {
	t.Helper()
	withLanguage(t)
	i18n.Set(l)
	localizeHelp(rootCmd)
	t.Cleanup(func() {
		i18n.Set(i18n.EN)
		localizeHelp(rootCmd)
	})
	c, _, err := rootCmd.Find(path)
	require.NoError(t, err)
	var buf bytes.Buffer
	c.SetOut(&buf)
	t.Cleanup(func() { c.SetOut(nil) })
	require.NoError(t, c.Help())
	return buf.String()
}

func TestHelp_Polish(t *testing.T) {
	out := helpIn(t, i18n.PL, "books")
	assert.Contains(t, out, "Prowadź księgi ryczałtowca")
	assert.Contains(t, out, "\nUżycie:\n  aga books [flags]\n  aga books [polecenie]\n")
	assert.Contains(t, out, "\nDostępne polecenia:\n")
	assert.Contains(t, out, "  zus-check       Pokaż, które statusy ZUS można zapisać od danego miesiąca\n")
	assert.Contains(t, out, "pomoc dla books", "the help flag")
	assert.Contains(t, out, "\nFlagi globalne:\n")
	assert.Contains(t, out, "aga books init --books-dir books --nip 5555555555 --zus-type full", "examples stay as they are")
}

// on Windows the examples are PowerShell's
func TestHelp_ExamplesInPowerShell(t *testing.T) {
	t.Cleanup(func() { localizeHelp(rootCmd) }) // last, with the shell restored
	setShell(t, powerShell)

	out := helpIn(t, i18n.EN, "books", "init")
	assert.Contains(t, out, `  mkdir books; cd books`+"\n")
	assert.Contains(t, out, `  aga books init --books-dir books --nip 5555555555`)
	assert.Contains(t, out, `  $env:AGA_BOOKS_DIR = "$PWD/books"`+"\n", "the export line, $PWD expanding in PowerShell too")
	assert.Contains(t, out, "  aga books init --nip 5555555555 --start 2026-07 `\n    --register-last-lp 14")
	assert.Contains(t, helpIn(t, i18n.EN, "invoice", "print"), `-o <fv-2026-10-001.html>`)

	for _, path := range [][]string{{"books"}, {"books", "init"}, {"next"}, {"invoice", "print"}, {"fa", "draft"}, {"invoice", "client", "add"}} {
		c, _, err := rootCmd.Find(path)
		require.NoError(t, err)
		for _, posix := range []string{"~/", "&&", "export ", " \\\n"} {
			assert.NotContains(t, c.Example+"\n", posix, "%v", path)
		}
	}
}

func TestShell_Examples(t *testing.T) {
	posix := "  mkdir books && cd books\n  export AGA_BOOKS_DIR=$PWD/books\n  aga books init --books-dir work/books \\\n    --nip 5555555555\n  aga fa view a.xml | render - > a.html"
	assert.Equal(t, posix, posixShell.examples(posix))
	assert.Equal(t, "  mkdir books; cd books\n  $env:AGA_BOOKS_DIR = \"$PWD/books\"\n  aga books init --books-dir work/books `\n    --nip 5555555555\n  aga fa view a.xml | render - > a.html",
		powerShell.examples(posix), "pipes and > stay: PowerShell has them")
	assert.Equal(t, "  aga x --output ~/a.html", powerShell.examples("  aga x --output ~/a.html"), "a ~ is not rewritten to $HOME: aga uses no home directory")
}

func TestHelp_PolishSubcommands(t *testing.T) {
	out := helpIn(t, i18n.PL, "ksef", "list")
	assert.Contains(t, out, "Zapytaj KSeF o faktury wystawione na Twój NIP")
	assert.Contains(t, out, "Data początkowa (RRRR-MM-DD, domyślnie: pierwszy dzień bieżącego miesiąca)")

	out = helpIn(t, i18n.PL, "completion")
	assert.Contains(t, out, "Wygeneruj skrypt autouzupełniania aga dla wskazanej powłoki.")
	assert.Contains(t, out, "bash        Wygeneruj skrypt autouzupełniania dla bash")
}

func TestHelp_PercentInTextIsKept(t *testing.T) {
	pct := &cobra.Command{Use: "pct", Short: "VAT at 23%", Long: "Charge 23% VAT.", Run: func(*cobra.Command, []string) {}}
	pct.Flags().String("rate", "", "Rate, e.g. 8.5%")
	rootCmd.AddCommand(pct)
	t.Cleanup(func() { rootCmd.RemoveCommand(pct) })

	out := helpIn(t, i18n.EN, "pct")
	assert.Contains(t, out, "Charge 23% VAT.", "help texts are not formatted")
	assert.Contains(t, out, "Rate, e.g. 8.5%")
	assert.NotContains(t, out, "%!")
}

func TestHelp_BackToEnglish(t *testing.T) {
	helpIn(t, i18n.PL, "books")
	out := helpIn(t, i18n.EN, "books")
	assert.Contains(t, out, "Keep books for a ryczałt taxpayer")
	assert.Contains(t, out, "\nUsage:\n")
}

func TestWriteUsage_Painted(t *testing.T) {
	c, _, err := rootCmd.Find([]string{"books", "import"})
	require.NoError(t, err)
	var plain, painted bytes.Buffer
	writeUsage(&plain, cli.NewPainter(false), c)
	writeUsage(&painted, cli.NewPainter(true), c)
	out := painted.String()
	assert.Equal(t, plain.String(), stripColour(out))
	assert.True(t, strings.HasPrefix(out, title("Usage:")+"\n  "+prog("aga")+" "+prog("books")+" "+prog("import")+" "), out)
	assert.Contains(t, out, "\n\n"+title("Flags:")+"\n")
	assert.Contains(t, out, "      "+flg("--ksef-number")+" ", "a long flag")
	assert.Contains(t, out, "  "+flg("-h")+", "+flg("--help")+" ", "a short and a long flag, the comma plain")

	books, _, err := rootCmd.Find([]string{"books"})
	require.NoError(t, err)
	painted.Reset()
	writeUsage(&painted, cli.NewPainter(true), books)
	assert.Contains(t, painted.String(), "\n  "+prog("aga")+" "+prog("books")+" [command]")
	assert.Contains(t, painted.String(), "\n  "+prog("import")+" ", "a subcommand name, its padding outside")
}

func TestPaintFlagUsages(t *testing.T) {
	in := "  -h, --help            help for x\n      --rate string     rate in percent;\n                        --not-a-flag here\n"
	got := paintFlagUsages(cli.NewPainter(true), in)
	assert.Equal(t, in, stripColour(got))
	assert.Equal(t, "  "+flg("-h")+", "+flg("--help")+"            help for x\n      "+flg("--rate")+" string     rate in percent;\n                        --not-a-flag here\n", got)
}

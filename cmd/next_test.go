package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runNext(t *testing.T) string {
	t.Helper()
	s, out, _ := testStreams("")
	require.NoError(t, printNext(context.Background(), s))
	return out.String()
}

func TestNext_NoBooks(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	cwd, err := filepath.Abs(".")
	require.NoError(t, err)

	out := runNext(t)
	assert.Contains(t, out, "1. Create your books\n   the books directory "+cwd+" (current directory) is empty: books init creates the books there\n"+
		"   the form at "+booksInitFormURL+" asks about your business and builds your books init command, saying where to find each value\n", "the start page's form gives the command for the reader's own case")
	assert.Contains(t, out, "$ aga books init --nip <your NIP> --start")
	assert.Contains(t, out, "$ aga books init --nip <your NIP> --zus-type preferential --business-start YYYY-MM-DD --lang en   # new business\n",
		"next speaks English, so the books get it too")
	assert.Contains(t, out, "$ aga next   # then see what comes after\n")
	assert.Contains(t, out, "--zus-type start-relief --business-start YYYY-MM-DD")
	assert.Contains(t, out, "--business-start      date the business started (YYYY-MM-DD); the books start in its month")

	missing := filepath.Join(t.TempDir(), "missing")
	old := booksDirFlag
	booksDirFlag = missing
	t.Cleanup(func() { booksDirFlag = old })
	out = runNext(t)
	assert.Contains(t, out, "   the books directory "+missing+" (--books-dir) does not exist yet: books init creates it with the books\n"+
		"   the form at "+booksInitFormURL+" asks about your business and builds your books init command, saying where to find each value\n")
	assert.Contains(t, out, "$ aga books init --books-dir "+userShell.path(missing)+" --nip <your NIP> --start")
	assert.Contains(t, out, "$ aga next --books-dir "+userShell.path(missing)+"   # then see what comes after\n")
	assert.Contains(t, out, "     --books-dir           directory for the new books, new or empty")
	assert.NotContains(t, out, "~/books")
}

// Polish output links to the Polish start page's form, at the site's root
func TestNext_NoBooksPolishForm(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	withLanguage(t)
	i18n.Set(i18n.PL)

	out := runNext(t)
	assert.Contains(t, out, "   formularz na https://agnieszka.app/start/#books-init pyta o Twoją działalność i tworzy Twoje polecenie books init, podając, skąd wziąć każdą wartość\n")
	assert.NotContains(t, out, "/en/start/")
}

// on Windows the commands are PowerShell's: $HOME instead of ~, ; instead of
// &&, $env: to set the variable
func TestNext_NoBooksPowerShell(t *testing.T) {
	setShell(t, powerShell)
	home := filepath.Join(t.TempDir(), "Jan Kowalski")
	require.NoError(t, os.Mkdir(home, 0o700))
	testenv.SetHome(t, home)
	t.Chdir(t.TempDir())

	old := booksDirFlag
	t.Cleanup(func() { booksDirFlag = old })
	booksDirFlag = filepath.Join(home, "books")
	out := runNext(t)
	quoted := `'` + booksDirFlag + `'` // the home has a space
	assert.Contains(t, out, `$ aga books init --books-dir `+quoted+` --nip <your NIP> --start`)
	assert.Contains(t, out, `$ aga next --books-dir `+quoted+`   # then see what comes after`+"\n")
	assert.NotContains(t, out, "$HOME")

	booksDirFlag = ""
	other := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(other, "notes.txt"), nil, 0o600))
	t.Setenv(booksDirEnv, other)
	out = runNext(t)
	assert.Contains(t, out, `   create the books in a new, empty directory, then work there (cd <new-directory>) or set $env:AGA_BOOKS_DIR = "<new-directory>"`+"\n"+
		"   the form at "+booksInitFormURL+" asks about your business and builds your books init command, saying where to find each value\n")
	assert.Contains(t, out, `$ aga books init --books-dir <new-directory> --nip <your NIP> --start`)
	assert.Contains(t, out, `$ cd <new-directory>; aga next   # then see what comes after`+"\n")
	assert.NotContains(t, out, `$HOME`)
	assert.NotContains(t, out, "~/")
	assert.NotContains(t, out, "&&")
}

// the example invoice.json says how to hash its PDF in the user's shell; the
// file to write and the PDF to hash are named with placeholders, kept outside
// the books
func TestNext_FirstInvoiceHashCommand(t *testing.T) {
	newTestBooks(t)
	out := runNext(t)
	assert.Contains(t, out, `"sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"`)
	assert.Contains(t, out, "   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):\n")
	assert.Contains(t, out, "   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes\n")
	assert.Contains(t, out, "     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin\n")
	setShell(t, powerShell)
	assert.Contains(t, runNext(t), `"sha256": "<sha256 of the PDF: (Get-FileHash <invoice.pdf>).Hash.ToLower()>"`)
}

func TestNext_BooksDirEnv(t *testing.T) {
	r := septemberBooks(t)
	empty := t.TempDir()
	t.Setenv(booksDirEnv, empty)
	t.Chdir(r.Dir())
	out := runNext(t)
	assert.Contains(t, out, "   the books directory "+empty+" (AGA_BOOKS_DIR) is empty: books init creates the books there\n",
		"the variable wins over the current directory")
	assert.Contains(t, out, "$ aga books init --nip <your NIP> --start", "the variable finds the directory again")

	other := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(other, "notes.txt"), nil, 0o600))
	t.Setenv(booksDirEnv, other)
	out = runNext(t)
	assert.Contains(t, out, "   the books directory "+other+" (AGA_BOOKS_DIR) holds other files, not books: books init needs a new or empty directory\n"+
		"   create the books in a new, empty directory, then work there (cd <new-directory>) or set AGA_BOOKS_DIR=<new-directory>\n")
	assert.Contains(t, out, "$ aga books init --books-dir <new-directory> --nip <your NIP> --start", "a placeholder, not the directory init refuses")
	assert.Contains(t, out, "$ cd <new-directory> && aga next   # then see what comes after\n")
	assert.Regexp(t, `\n     --books-dir +directory for the new books, new or empty; later commands find it the same way: cd into it or set AGA_BOOKS_DIR\n`, out, "the placeholder explained")
	// no home directory in the output; the directory itself may hold a ~, as an
	// 8.3 name does on windows (C:\Users\RUNNER~1\... on github's runners)
	assert.NotContains(t, strings.ReplaceAll(out, other, ""), "~")

	t.Setenv(booksDirEnv, r.Dir())
	assert.Contains(t, runNext(t), "Books: "+r.Dir()+" (AGA_BOOKS_DIR)\n")

	t.Setenv(booksDirEnv, "")
	assert.Contains(t, runNext(t), "Books: "+r.Dir()+" (current directory)\n")

	old := booksDirFlag
	booksDirFlag = other
	t.Cleanup(func() { booksDirFlag = old })
	assert.Contains(t, runNext(t), "   the books directory "+other+" (--books-dir) holds other files", "the flag wins over the variable")
}

func TestNext_Books(t *testing.T) {
	r := septemberBooks(t)
	setKSeFCredentials(t, "prod")
	out := runNext(t)
	assert.Contains(t, out, "Books: "+r.Dir()+" (AGA_BOOKS_DIR)\n")
	assert.Contains(t, out, "taxpayer 5555555555 · pełny ZUS from 2026-01\n")
	assert.Contains(t, out, "Open months: 2026-09 · last closed: none · invoices: 1\nKSeF: prod · token · NIP 5555555555\n")
	assert.Contains(t, out, "\n1. Record payments when they arrive\n   invoice FV/2026/09/001: 5000.00 EUR not paid yet\n   $ aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00\n")
	assert.Contains(t, out, "File 2026-09 and close it")
}

func TestNext_UncommittedEdits(t *testing.T) {
	r := newTestBooks(t)
	require.NoError(t, r.WriteFile("inputs/params/2027.json", []byte("{}")))
	out := runNext(t)
	assert.Contains(t, out, "1. Commit your edits\n   uncommitted changes: inputs/params/2027.json\n")
	assert.NotContains(t, out, "2.")
}

func TestNext_IsTopLevel(t *testing.T) {
	rootCmd.SetArgs([]string{"books", "next"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	_, err := rootCmd.ExecuteC()
	assert.EqualError(t, err, `unknown command "next" for "aga books"`, "books next is gone, without an alias")

	cmd, _, err := rootCmd.Find([]string{"next"})
	require.NoError(t, err)
	assert.Equal(t, "aga next", cmd.CommandPath())
}

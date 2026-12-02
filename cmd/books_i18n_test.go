package cmd

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBooksCommands_Polish(t *testing.T) {
	r := septemberBooks(t)
	setKSeFCredentials(t, "prod")
	withLanguage(t)
	i18n.Set(i18n.PL)

	out := runNext(t)
	assert.Contains(t, out, "podatnik 5555555555 · pełny ZUS od 2026-01\n")
	assert.Contains(t, out, "Otwarte miesiące: 2026-09 · ostatni zamknięty: brak · faktury: 1\nKSeF: prod · token · NIP 5555555555\n")
	assert.Contains(t, out, "\nNastępne kroki:\n")
	assert.Contains(t, out, "1. Zapisuj wpłaty, gdy przychodzą\n   faktura FV/2026/09/001: 5000.00 EUR jeszcze niezapłacone\n")
	assert.Contains(t, out, "   $ aga books pay FV/2026/09/001 --date RRRR-MM-DD --amount 5000.00\n", "placeholders in the output language")

	s, show, _ := testStreams("")
	require.NoError(t, (&booksPeriodShowOptions{}).run(r, "2026-09", s))
	assert.Contains(t, show.String(), "2026-09 (otwarty)\n")

	_, err := runZUSStatus(t, r, "--from", "2026-05", "--type", "preferential")
	assert.EqualError(t, err, "after pełny ZUS from 2026-01: preferencyjny ZUS cannot follow pełny ZUS", "English error text")
	assert.Equal(t, "po statusie pełny ZUS od 2026-01: preferencyjny ZUS nie może nastąpić po pełnym ZUS", i18n.Localize(err), "shown in Polish")
}

func TestBooksCommands_PolishZUSCheck(t *testing.T) {
	r := septemberBooks(t)
	withLanguage(t)
	i18n.Set(i18n.PL)

	out, err := runZUSCheck(t, r, "--from", "2026-06")
	require.NoError(t, err)
	assert.Contains(t, out, "obowiązujący status ZUS: pełny ZUS od 2026-01, z ubezpieczeniem chorobowym\n")
	assert.Contains(t, out, "TYP")
	assert.Contains(t, out, "Mały ZUS Plus może nastąpić po pełnym ZUS tylko od stycznia")

	var buf bytes.Buffer
	printProblemHint(&buf, cli.NewPainter(false), nil)
	assert.Empty(t, buf.String())
}

func TestBooksErrors_Translated(t *testing.T) {
	withLanguage(t)
	i18n.Set(i18n.PL)
	_, err := repo.Open(filepath.Join(t.TempDir(), "nope"))
	require.Error(t, err)
	assert.True(t, errors.Is(err, repo.ErrNotBooks), "still the sentinel")
	assert.Contains(t, err.Error(), "to nie jest katalog ksiąg")

	var buf bytes.Buffer
	reportError(&buf, rootCmd, errors.New("plain"))
	assert.Contains(t, buf.String(), "plain")
}

func TestBooksRates_Translated(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/1", "2026-09-30", "4000.00", "1000.00")), "--yes", "--item-rate", "2=8.5")
	require.NoError(t, err)
	withLanguage(t)

	i18n.Set(i18n.PL)
	out, err := runSetRate(t, r, "FV/1", "--item", "2", "--rate", "8.5", "--reason", "x")
	require.NoError(t, err)
	assert.Equal(t, "FV/1 ma już te stawki\n", out)
	_, err = runSetRate(t, r, "FV/1", "--rate", "13", "--reason", "x")
	assert.Equal(t, "stawka ryczałtu 13% nie jest obsługiwana, użyj jednej z: 17, 15, 14, 12.5, 12, 10, 8.5, 5.5, 3", i18n.Localize(err))
	assert.Contains(t, helpIn(t, i18n.PL, "books", "set-rate"), "Zmień stawkę ryczałtu każdej pozycji")
	_, err = runImport(t, r, "", writeInvoice(t, twoItemInvoiceJSON("FV/2", "2026-09-30", "4000.00", "1001.00")), "--yes", "--item-rate", "3=12")
	assert.Equal(t, "faktura FV/2 nie ma pozycji 3 (pozycje są numerowane od 1 do 2)", i18n.Localize(err))
	assert.Contains(t, helpIn(t, i18n.PL, "books", "import"), "Każda pozycja dostaje stawkę ryczałtu")
}

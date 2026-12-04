package cmd

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/testenv"
)

// initBooks runs books init with args and returns its output and the books
func initBooks(t *testing.T, args ...string) (string, *repo.Repo, error) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	testenv.SetHome(t, t.TempDir())
	oldToday := booksToday
	booksToday = func() books.Date { return books.NewDate(2026, 10, 6) }
	t.Cleanup(func() { booksToday = oldToday })
	o := &booksInitOptions{lang: "en"}
	parseOpts(t, o, append([]string{"--nip", "5555555555", "--zus-type", "full", "--health-mode", "current-year"}, args...)...)
	in, err := o.parse()
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Join(t.TempDir(), "books")
	s, out, _ := testStreams("")
	require.NoError(t, o.run(context.Background(), dir, "--books-dir", in, s))
	r, err := repo.Open(dir)
	require.NoError(t, err)
	return out.String(), r, nil
}

func initSettings(t *testing.T, r *repo.Repo) books.Settings {
	t.Helper()
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	st, err := books.Decode[books.Settings](data)
	require.NoError(t, err)
	return st
}

// books init stores the filing form and the VAT registration month, and
// says when the 12 months of monthly filing under the cash method end
func TestBooksInit_VATFiling(t *testing.T) {
	out, r, err := initBooks(t, "--from", "2026-01", "--vat-method", "cash", "--vat-registration", "2026-01")
	require.NoError(t, err)
	st := initSettings(t, r)
	assert.Equal(t, "2026-01", st.VATRegistration.String())
	assert.Empty(t, st.Periods[0].VATFiling, "monthly is written as no field, as in books from before it")
	assert.Contains(t, out, "VAT filing: monthly; with the cash method the 12 months from the VAT registration in 2026-01 end with 2026-12, and aga reminds you before then\n")
	assert.NotContains(t, out, "give the month of your VAT registration")

	out, r, err = initBooks(t, "--from", "2026-10", "--vat-method", "cash", "--vat-filing", "quarterly", "--vat-registration", "2024-05")
	require.NoError(t, err)
	assert.Equal(t, books.VATFilingQuarterly, initSettings(t, r).Periods[0].VATFiling)
	assert.Contains(t, out, "VAT filing: quarterly (JPK_V7K) from 2026-10\n")

	out, _, err = initBooks(t, "--from", "2026-01", "--vat-method", "cash")
	require.NoError(t, err)
	assert.Contains(t, out, "with the cash method, give the month of your VAT registration (--vat-registration YYYY-MM)")

	out, _, err = initBooks(t, "--from", "2026-01")
	require.NoError(t, err)
	assert.NotContains(t, out, "VAT filing", "accrual and monthly: nothing to say")
}

// a quarterly filer's books start with a quarter, and the ZUS status a month
// earlier, so the DRA filed and paid in the first month is computed; that
// month's VAT is the earlier bookkeeping's
func TestBooksInit_QuarterlyFromTheMonthBefore(t *testing.T) {
	out, r, err := initBooks(t, "--vat-filing", "quarterly", "--start", "2026-04", "--prev-month-zus")
	require.NoError(t, err)
	st := initSettings(t, r)
	assert.Equal(t, "2026-04", st.Periods[0].From.String(), "the settings start with the books")
	assert.Equal(t, books.VATFilingQuarterly, st.Periods[0].VATFiling)
	assert.Contains(t, out, "VAT filing: quarterly (JPK_V7K) from 2026-04\n")
	assert.Contains(t, out, "ZUS status: pełny ZUS from 2026-03\n")

	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Empty(t, state.ledger.Problems)
	april, err := books.ParseMonth("2026-04")
	require.NoError(t, err)
	assert.Equal(t, books.JPKV7MParts{Ledger: true}, state.ledger.JPKFirstParts(april), "April is the quarter's month 1")

	show, err := runPeriodShow(t, r, "2026-03", true)
	require.NoError(t, err)
	assert.Contains(t, show, `"zus"`, "March's DRA is computed")
	_, err = runJPKV7K(t, r, "2026-03")
	assert.ErrorContains(t, err, "2026-03 is before the books start 2026-04", "no Q1 declaration from books that hold none of Q1")
}

func TestBooksInit_VATFilingRefused(t *testing.T) {
	_, _, err := initBooks(t, "--from", "2026-11", "--vat-filing", "quarterly")
	assert.ErrorContains(t, err, "the books start 2026-11 inside a quarter: quarterly VAT filing (--vat-filing quarterly) starts with January, April, July or October")
	_, _, err = initBooks(t, "--start", "2026-05", "--prev-month-zus", "--vat-filing", "quarterly")
	assert.ErrorContains(t, err, "the books start 2026-05 inside a quarter")
	_, _, err = initBooks(t, "--business-start", "2026-02-16", "--vat-filing", "quarterly")
	assert.ErrorContains(t, err, "the books start 2026-02 inside a quarter")
	_, _, err = initBooks(t, "--vat-filing", "yearly")
	assert.EqualError(t, err, `--vat-filing "yearly" must be monthly or quarterly`)
	_, _, err = initBooks(t, "--vat-registration", "2026-13")
	assert.ErrorContains(t, err, "--vat-registration: invalid month")
}

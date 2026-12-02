package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runPITMethod(t *testing.T, r *repo.Repo, year string, args ...string) (string, error) {
	t.Helper()
	o := &booksPITMethodOptions{}
	parseOpts(t, o, args...)
	o.year = year
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func runSetPIT(t *testing.T, r *repo.Repo, number string, args ...string) (string, error) {
	t.Helper()
	o := &booksSetPITOptions{}
	parseOpts(t, o, args...)
	o.invoice = number
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// saleRates reads the rate record of a September 2026 invoice
func saleRates(t *testing.T, r *repo.Repo, number string) books.SaleRates {
	t.Helper()
	data, err := r.ReadFile(books.SaleRatesPath(2026, number))
	require.NoError(t, err)
	doc, err := books.Decode[books.SaleRates](data)
	require.NoError(t, err)
	return doc
}

func TestBooksPITMethod(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()

	out, err := runPITMethod(t, r, "2026", "--method", "cash")
	require.NoError(t, err)
	assert.Equal(t, "books: pit-method 2026 cash", lastCommitMessage(t, r))
	assert.Contains(t, out, "Kasowy PIT needs an oświadczenie to the tax office by 20 February 2026 (or the 20th of the month after the business starts) and last year's revenue up to 2 000 000 zł; aga checks neither.\n")
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Equal(t, books.PITCash, state.ledger.Sales[0].PITMethod, "the September invoice, issued in October 2026, is cash now")

	before := head(t, r)
	out, err = runPITMethod(t, r, "2026", "--method", "cash")
	require.NoError(t, err)
	assert.Equal(t, "2026 already has PIT method cash\n", out)
	assert.Equal(t, before, head(t, r))

	_, err = runPITMethod(t, r, "2026", "--method", "accrual")
	assert.EqualError(t, err, "2026 already has PIT method cash; to change it add --reason")
	_, err = runPITMethod(t, r, "2026", "--method", "cash", "--boundary", "issue-year", "--reason", "agreed with the accountant")
	require.NoError(t, err)
	assert.Equal(t, "books: pit-method 2026 cash issue_year\n\nReason: agreed with the accountant", lastCommitMessage(t, r))

	_, err = runPITMethod(t, r, "2027", "--method", "accrual", "--boundary", "keep-accrual")
	assert.ErrorContains(t, err, "boundary is only for method cash")
	_, err = runPITMethod(t, r, "2027", "--method", "kasowy")
	assert.ErrorContains(t, err, `method "kasowy" is not accrual or cash`)
	_, err = runPITMethod(t, r, "2024", "--method", "cash")
	assert.ErrorContains(t, err, "year from 2025 and recorded_on are required")
	out, err = runPITMethod(t, r, "2025", "--method", "cash")
	require.NoError(t, err)
	assert.Contains(t, out, "up to 1 000 000 zł")

	// a change reaching closed months says so
	s, _, _ := testStreams("")
	require.NoError(t, runPay(t, r, "FV/2026/09/001", "--date", "2026-10-05", "--amount", "5000"))
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	out, err = runPITMethod(t, r, "2026", "--method", "accrual", "--reason", "resigned")
	require.NoError(t, err)
	assert.Contains(t, out, "closed months from 2026 (2026-09) may change: aga will ask how to correct them (books correct)\n")
}

func TestBooksInit_PITMethod(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	testenv.SetHome(t, t.TempDir())
	dir := filepath.Join(t.TempDir(), "books")
	t.Setenv(booksDirEnv, dir)
	out, err := runBooksInit(t, "--start", "2026-01", "--pit-method", "cash")
	require.NoError(t, err)
	assert.Contains(t, out, "PIT method: cash from 2026\n")
	data, err := os.ReadFile(filepath.Join(dir, books.PITMethodPath(2026)))
	require.NoError(t, err)
	m, err := books.Decode[books.PITMethod](data)
	require.NoError(t, err)
	assert.Equal(t, books.PITCash, m.Method)

	o := &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--zus-type", "full", "--from", "2024-01", "--start", "2024-01", "--pit-method", "cash")
	_, err = o.parse()
	assert.EqualError(t, err, "--pit-method: the books start in 2024, kasowy PIT exists from 2025 (record it later with books pit-method)")
}

func TestBooksSetPIT(t *testing.T) {
	r := septemberBooks(t)

	_, err := runSetPIT(t, r, "FV/2026/09/001", "--method", "cash", "--reason", "x")
	assert.EqualError(t, err, "pit_method cash: 2026 is not a kasowy PIT year (aga books pit-method 2026 --method cash)")
	_, err = runSetPIT(t, r, "FV/2026/09/001", "--method", "accrual")
	assert.EqualError(t, err, "--reason is required")

	_, err = runPITMethod(t, r, "2026", "--method", "cash")
	require.NoError(t, err)
	out, err := runSetPIT(t, r, "FV/2026/09/001", "--method", "accrual", "--reason", "the buyer is a related party")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ set-pit FV/2026/09/001 accrual (commit ")
	assert.Equal(t, books.PITAccrual, saleRates(t, r, "FV/2026/09/001").PITMethod)
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Empty(t, state.ledger.Sales[0].PITMethod, "accrual again")

	out, err = runSetPIT(t, r, "FV/2026/09/001", "--method", "accrual", "--reason", "again")
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/09/001 already has PIT method accrual\n", out)

	// set-rate and a replacing import keep it
	_, err = runSetRate(t, r, "FV/2026/09/001", "--rate", "8.5", "--reason", "rental")
	require.NoError(t, err)
	assert.Equal(t, books.PITAccrual, saleRates(t, r, "FV/2026/09/001").PITMethod)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "4800.00")), "--yes",
		"--replace", "FV/2026/09/001", "--reason", "amount misread")
	require.NoError(t, err)
	assert.Equal(t, books.PITAccrual, saleRates(t, r, "FV/2026/09/001").PITMethod)

	// import --pit
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes", "--pit", "accrual")
	require.NoError(t, err)
	assert.Equal(t, books.PITAccrual, saleRates(t, r, "FV/2026/09/002").PITMethod)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/003", "2026-09-30", "1000.00")), "--yes", "--pit", "kasowy")
	assert.EqualError(t, err, `pit_method "kasowy" is not accrual or cash`)
}

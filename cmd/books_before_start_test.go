package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
)

// assertBeforeTheBooks runs each command and expects the refusal of a month
// before the books
func assertBeforeTheBooks(t *testing.T, want string, runs map[string]func() (string, error)) {
	t.Helper()
	for name, run := range runs {
		out, err := run()
		require.Error(t, err, "%s: %s", name, out)
		assert.Contains(t, err.Error(), want, name)
	}
}

// the month before the books has its ZUS DRA, as the ZUS status starts there
// with --prev-month-zus, but no JPK, VAT-UE or VAT-9M file of aga's: they are
// the earlier bookkeeping's, however each flag reaches the month
func TestBeforeTheBooks_NoFiles(t *testing.T) {
	r := newTestBooksWith(t, append([]string{"--start", "2026-04", "--prev-month-zus"}, jpkFlags...)...)
	v7mSettings(t, r, true)

	assertBeforeTheBooks(t, "2026-03 is before the books start 2026-04", map[string]func() (string, error){
		"jpk-v7m":           func() (string, error) { return runJPKV7M(t, r, "2026-03") },
		"jpk-v7m --check":   func() (string, error) { return runJPKV7M(t, r, "2026-03", "--check") },
		"jpk-v7m --filed":   func() (string, error) { return runJPKV7M(t, r, "2026-03", "--filed") },
		"jpk-v7k":           func() (string, error) { return runJPKV7K(t, r, "2026-03") },
		"jpk-v7k --figures": func() (string, error) { return runJPKV7K(t, r, "2026-03", "--figures") },
		"vat-ue":            func() (string, error) { return runVATUE(t, r, "2026-03") },
		"vat-ue --filed":    func() (string, error) { return runVATUE(t, r, "2026-03", "--filed") },
	})
	_, err := r.ReadFile("jpk/2026/JPK_V7M_2026-03.xml")
	require.Error(t, err, "nothing written for the month before")

	// the month before still shows its ZUS DRA, and April is the books'
	out, err := runPeriodShow(t, r, "2026-03", true)
	require.NoError(t, err)
	assert.Contains(t, out, `"zus"`)
	_, err = runJPKV7M(t, r, "2026-04", "--check")
	require.NoError(t, err)
}

// a business that started before the books has settings from its month, so
// every month between them is the earlier bookkeeping's, not only the last
func TestBeforeTheBooks_BusinessStartedEarlier(t *testing.T) {
	r := newTestBooksWith(t, append([]string{"--business-start", "2025-05-12", "--start", "2026-04"}, jpkFlags...)...)
	v7mSettings(t, r, true)

	assertBeforeTheBooks(t, "is before the books start 2026-04", map[string]func() (string, error){
		"jpk-v7m 2026-02":         func() (string, error) { return runJPKV7M(t, r, "2026-02", "--check") },
		"jpk-v7m 2026-03":         func() (string, error) { return runJPKV7M(t, r, "2026-03", "--check") },
		"vat-ue 2026-02":          func() (string, error) { return runVATUE(t, r, "2026-02", "--check") },
		"period show 2026-02":     func() (string, error) { return runPeriodShow(t, r, "2026-02", false) },
		"register export 2026-02": func() (string, error) { return runRegisterMonth(t, r, "2026-02") },
	})
}

// exempt books file VAT-9M, not JPK_V7M; before their start neither
func TestBeforeTheBooks_ExemptNoVAT9M(t *testing.T) {
	r := newTestBooksWith(t, append([]string{"--start", "2026-04", "--prev-month-zus", "--vat-status", "exempt", "--no-excluded-services"}, jpkFlags...)...)
	v7mSettings(t, r, true)

	assertBeforeTheBooks(t, "2026-03 is before the books start 2026-04", map[string]func() (string, error){
		"vat-9m":         func() (string, error) { return runVAT9M(t, r, "2026-03") },
		"vat-9m --filed": func() (string, error) { return runVAT9M(t, r, "2026-03", "--filed") },
	})
}

// books without an opening start with their first settings period
func TestBeforeTheBooks_WithoutAnOpening(t *testing.T) {
	r := newTestBooksWith(t, append([]string{"--from", "2026-04"}, jpkFlags...)...)
	v7mSettings(t, r, true)

	assertBeforeTheBooks(t, "2026-03 is before the books start 2026-04", map[string]func() (string, error){
		"jpk-v7m":     func() (string, error) { return runJPKV7M(t, r, "2026-03", "--check") },
		"vat-ue":      func() (string, error) { return runVATUE(t, r, "2026-03", "--check") },
		"period show": func() (string, error) { return runPeriodShow(t, r, "2026-03", false) },
	})
	_, err := runJPKV7M(t, r, "2026-04", "--check")
	require.NoError(t, err)
}

func runPeriodShow(t *testing.T, r *repo.Repo, month string, json bool) (string, error) {
	t.Helper()
	o := &booksPeriodShowOptions{json: json}
	s, out, _ := testStreams("")
	err := o.run(r, month, s)
	return out.String(), err
}

func runRegisterMonth(t *testing.T, r *repo.Repo, month string) (string, error) {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	m, err := books.ParseMonth(month)
	require.NoError(t, err)
	_, err = state.ledger.RegisterMonthExport(m, "")
	return "", err
}

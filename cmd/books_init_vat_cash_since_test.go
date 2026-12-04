package cmd

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBooksInit_VATCashSince(t *testing.T) {
	parse := func(args ...string) (booksInitInput, error) {
		t.Helper()
		o := &booksInitOptions{}
		parseOpts(t, o, append([]string{"--nip", "5555555555", "--zus-type", "full"}, args...)...)
		return o.parse()
	}

	in, err := parse("--start", "2026-04", "--prev-month-zus", "--vat-method", "cash", "--vat-cash-since", "2024-05")
	require.NoError(t, err)
	assert.Equal(t, "2024-05", in.settings.VATCashSince.String())
	assert.Equal(t, "2026-04", in.settings.Periods[0].From.String(), "the settings start with the books")
	assert.Equal(t, "2026-03", in.zus.From.String(), "the ZUS status the month before")

	in, err = parse("--start", "2026-04", "--vat-method", "cash")
	require.NoError(t, err)
	assert.True(t, in.settings.VATCashSince.IsZero())

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"without a start", []string{"--vat-method", "cash", "--vat-cash-since", "2025-05"}, "--vat-cash-since is for books with --start: it gives the VAT method of the months before them"},
		{"on accrual", []string{"--start", "2026-04", "--vat-cash-since", "2025-05"}, "--vat-cash-since is for --vat-method cash: it says since when you have been on the cash method"},
		{"the start month", []string{"--start", "2026-04", "--vat-method", "cash", "--vat-cash-since", "2026-04"}, "--vat-cash-since 2026-04 is not before --start 2026-04: --vat-method gives the method of the books' months; leave out --vat-cash-since"},
		{"after the start", []string{"--start", "2026-04", "--vat-method", "cash", "--vat-cash-since", "2026-06"}, "--vat-cash-since 2026-06 is not before --start 2026-04"},
		{"with a business start", []string{"--start", "2026-04", "--business-start", "2025-05-12", "--vat-method", "cash", "--vat-cash-since", "2025-09"}, "with --business-start the VAT method you give applies from the business's month, so leave out --vat-cash-since"},
		{"not a month", []string{"--start", "2026-04", "--vat-method", "cash", "--vat-cash-since", "2025-13"}, "--vat-cash-since: invalid month"},
		{"--from with a start names it", []string{"--start", "2026-04", "--from", "2025-05", "--vat-method", "cash"}, "for a VAT cash method begun before --start --vat-cash-since"},
	} {
		_, err := parse(tc.args...)
		assert.ErrorContains(t, err, tc.want, tc.name)
	}
}

// books straight from init with vat_cash_since keep it and verify
func TestBooksInit_VATCashSinceVerifies(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-04", "--prev-month-zus", "--vat-method", "cash", "--vat-registration", "2024-05", "--vat-cash-since", "2024-05")
	st := initSettings(t, r)
	assert.Equal(t, "2024-05", st.VATCashSince.String())
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Empty(t, state.ledger.Problems)
	assert.True(t, state.ledger.VATCash(books.NewMonth(2026, 3)), "a sale of March paid in April follows the cash method")
	out, err := runVerify(t, r)
	require.NoError(t, err, out)
}

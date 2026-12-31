package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runZUSPaid(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &booksZUSPaidOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

const (
	septemberPreview = "overpaid for 2026-09 once the DRA with the holiday is filed (a preview): 1926.76 PLN (social 1788.29, Fundusz Pracy 138.47) beyond what the holiday month's DRA asks\n"
	septemberFiled   = "overpaid for 2026-09: 1926.76 PLN (social 1788.29, Fundusz Pracy 138.47) beyond what the holiday month's DRA asks\n"
	overpaidAdvice   = "ZUS applies it to arrears and to the next contributions unless you ask for a refund (RZS-P in eZUS)"
)

// an open month paid in full, its ordinary DRA filed, then the grant: a
// preview until the korekta is filed, the same figure after; never in the
// export
func TestPeriodShow_HolidayOverpaidOpenMonth(t *testing.T) {
	r := draBooks(t)
	_, err := runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	_, err = runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runZUSDRA(t, r, "2026-09", "--filed")
	require.NoError(t, err)

	out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
	require.NoError(t, err)
	assert.Contains(t, out, septemberPreview)
	assert.Contains(t, out, overpaidAdvice)

	out, err = runPeriodShow(t, r, "2026-09", false)
	require.NoError(t, err)
	assert.Contains(t, out, "\n"+septemberPreview)
	out, err = runPeriodShow(t, r, "2026-09", true)
	require.NoError(t, err)
	assert.NotContains(t, out, "overpaid", "computed live, never in the export")

	_, err = runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runZUSDRA(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	out, err = runPeriodShow(t, r, "2026-09", false)
	require.NoError(t, err)
	assert.Contains(t, out, septemberFiled)

	// a cancel takes the note away
	_, err = runZUSHoliday(t, r, "2026-09", "--cancel", "--reason", "ZUS withdrew it")
	require.NoError(t, err)
	out, err = runPeriodShow(t, r, "2026-09", false)
	require.NoError(t, err)
	assert.NotContains(t, out, "overpaid")
}

// a closed month filed by hand: a preview after the grant, filed after the
// amend, in the amend's output too
func TestPeriodAmend_HolidayOverpaid(t *testing.T) {
	r := septemberBooks(t)
	_, err := runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(context.Background(), r, "2026-09", s))

	out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it after the DRA was filed")
	require.NoError(t, err)
	assert.Contains(t, out, septemberPreview)
	out, err = runPeriodShow(t, r, "2026-09", false)
	require.NoError(t, err)
	assert.Contains(t, out, septemberPreview, "a closed month shows it too")

	out, err = amendPeriod(t, r, "2026-09", "DRA korekta filed")
	require.NoError(t, err)
	assert.Contains(t, out, septemberFiled)
	out, err = runPeriodShow(t, r, "2026-09", false)
	require.NoError(t, err)
	assert.Contains(t, out, septemberFiled)
}

// the month before the books shows it as well
func TestPeriodShow_HolidayOverpaidBeforeTheBooks(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-04", "--prev-month-zus")
	_, err := runZUSPaid(t, r, "--date", "2026-04-15", "--for", "2026-03", "--as-expected")
	require.NoError(t, err)
	_, err = runZUSHoliday(t, r, "2026-03", "--sickness", "exempt")
	require.NoError(t, err)
	out, err := runPeriodShow(t, r, "2026-03", false)
	require.NoError(t, err)
	assert.Contains(t, out, "overpaid for 2026-03 once the DRA with the holiday is filed (a preview): ")
	assert.Contains(t, out, overpaidAdvice)
}

// a credit has its own file, so credit and cash share a date; it is refused
// with --as-expected and above what the books show overpaid
func TestBooksZUSPaid_Credit(t *testing.T) {
	r := newTestBooks(t) // full ZUS with sickness: social 1788.29, Fundusz Pracy 138.47
	state, err := loadBooks(r)
	require.NoError(t, err)
	aug, _ := state.ledger.ExpectedZUS(books.NewMonth(2026, 8))
	health := aug.Expected.Health.StringFixed(2)
	_, err = runZUSPaid(t, r, "--date", "2026-09-10", "--for", "2026-08", "--social", "2788.29", "--labour-fund", "138.47", "--health", health)
	require.NoError(t, err)

	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--credit", "--as-expected")
	assert.EqualError(t, err, "--credit records what ZUS settled, as your eZUS balance shows it: give the amounts; --as-expected records the cash rest after it")
	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--credit", "--social", "1000.01")
	assert.EqualError(t, err, "ZUS can settle at most 1000.00 from the overpayments the books show, not 1000.01; if your eZUS balance says otherwise, record the payment that made the overpayment first")
	assert.False(t, r.Exists(books.ZUSCreditPath(books.NewDate(2026, 10, 5))))

	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--credit", "--social", "600.00")
	require.NoError(t, err)
	assert.Equal(t, "books: zus-paid 2026-10-05 for 2026-09 (credit)", lastCommitMessage(t, r))
	data, err := r.ReadFile("inputs/zus/2026/2026-10-05.credit.json")
	require.NoError(t, err)
	assert.Contains(t, string(data), `"credit": true`)

	// the cash rest on the same day
	out, err := runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	assert.Contains(t, out, "recorded for 2026-09: social 1188.29, Fundusz Pracy 138.47, health "+health+"\n")
	assert.True(t, r.Exists(books.ZUSPath(books.NewDate(2026, 10, 5))))

	_, err = runZUSPaid(t, r, "--date", "2026-10-05", "--for", "2026-09", "--credit", "--social", "1.00")
	assert.EqualError(t, err, "a ZUS credit for 2026-09 on 2026-10-05 is already recorded; if ZUS settled more that day, take it out (aga books unpay --zus --credit --date 2026-10-05 --for 2026-09 --reason …) and record the sum")

	// exactly the rest of the room, then nothing left
	_, err = runZUSPaid(t, r, "--date", "2026-10-06", "--for", "2026-10", "--credit", "--social", "400.00")
	require.NoError(t, err)
	_, err = runZUSPaid(t, r, "--date", "2026-10-07", "--for", "2026-10", "--credit", "--health", "0.01")
	assert.EqualError(t, err, "ZUS can settle at most 0.00 from the overpayments the books show, not 0.01; if your eZUS balance says otherwise, record the payment that made the overpayment first")

	out, err = runPeriodShow(t, r, "2026-09", false)
	require.NoError(t, err)
	assert.Contains(t, out, "\nZUS for 2026-09: 600.00 settled by ZUS from an overpayment, not deducted\n")
	state, err = loadBooks(r)
	require.NoError(t, err)
	assert.Equal(t, "1188.29", state.ledger.Export(books.NewMonth(2026, 10)).PIT.SocialPaid.StringFixed(2), "October's PPE deducts the cash paid in it, not the 1000.00 settled")
}

// a credit dated in a closed month changes nothing that month filed
func TestBooksZUSPaid_CreditInAClosedMonth(t *testing.T) {
	r := septemberBooks(t)
	state, err := loadBooks(r)
	require.NoError(t, err)
	sep, _ := state.ledger.ExpectedZUS(books.NewMonth(2026, 9))
	_, err = runZUSPaid(t, r, "--date", "2026-09-25", "--for", "2026-09", "--social", "2288.29", "--labour-fund", "138.47", "--health", sep.Expected.Health.StringFixed(2))
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(context.Background(), r, "2026-09", s))

	_, err = runZUSPaid(t, r, "--date", "2026-09-30", "--for", "2026-10", "--credit", "--social", "500.00")
	require.NoError(t, err)
	state, err = loadBooks(r)
	require.NoError(t, err)
	for _, p := range state.ledger.Problems {
		assert.NotContains(t, p.Kind, "closed", p.Message)
	}
}

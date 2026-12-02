package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runZUSHoliday(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &booksZUSHolidayOptions{}
	parseOpts(t, o, args[1:]...)
	o.month = args[0]
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func recordedHoliday(t *testing.T, r *repo.Repo, year int) books.ZUSHoliday {
	t.Helper()
	data, err := r.ReadFile(books.ZUSHolidayPath(year))
	require.NoError(t, err)
	h, err := books.Decode[books.ZUSHoliday](data)
	require.NoError(t, err)
	return h
}

func TestBooksZUSHoliday_RecordAndMove(t *testing.T) {
	r := newTestBooks(t) // full ZUS with sickness from 2026-01, today 2026-10-06

	_, err := runZUSHoliday(t, r, "2026-12")
	assert.EqualError(t, err, "record wakacje składkowe once ZUS has granted them, with its decision on chorobowe: aga books zus-holiday 2026-12 --sickness exempt or --sickness due")
	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "maybe")
	assert.EqualError(t, err, "--sickness must be exempt or due")

	out, err := runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
	require.NoError(t, err)
	assert.Contains(t, out, "wakacje składkowe 2026-12: social contributions 0.00, Fundusz Pracy 0.00, health contribution ")
	assert.Contains(t, out, "  wakacje składkowe: social contributions 1788.29 financed by the state budget, Fundusz Pracy 138.47 waived\n")
	assert.NotContains(t, out, "RWS", "the record is the grant")
	assert.NotContains(t, out, "ZUS's decision", "the decision agrees with the books")
	assert.NotContains(t, out, "aga cannot see", "2026-10 and 2026-11 are in the books")
	assert.Equal(t, "books: zus-holiday 2026-12", lastCommitMessage(t, r))
	h := recordedHoliday(t, r, 2026)
	assert.Equal(t, "2026-12", h.Month.String())
	require.NotNil(t, h.GrantedOn)
	assert.Equal(t, "2026-10-06 exempt", h.GrantedOn.String()+" "+h.Sickness)

	out, err = runZUSHoliday(t, r, "2026-12")
	require.NoError(t, err)
	assert.Equal(t, "wakacje składkowe 2026-12 are already recorded\n", out)
	out, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
	require.NoError(t, err)
	assert.Equal(t, "wakacje składkowe 2026-12 are already recorded\n", out)

	_, err = runZUSHoliday(t, r, "2026-11", "--sickness", "exempt")
	assert.EqualError(t, err, "wakacje składkowe of 2026 are recorded for 2026-12; to move them to 2026-11 add --reason")

	out, err = runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "the RWS went in for September")
	require.NoError(t, err)
	assert.Equal(t, "2026-09", recordedHoliday(t, r, 2026).Month.String())
	assert.Equal(t, "books: zus-holiday 2026-09\n\nReason: the RWS went in for September", lastCommitMessage(t, r))
}

// the decision decides chorobowe, also against what the books show; changing
// a recorded decision needs a reason
func TestBooksZUSHoliday_SicknessDecision(t *testing.T) {
	r := newTestBooks(t) // sickness insured all along: the books alone exempt it
	out, err := runZUSHoliday(t, r, "2026-12", "--sickness", "due")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS's decision leaves chorobowe due, which the books alone would exempt\n")
	state, err := loadBooks(r)
	require.NoError(t, err)
	z, _ := state.ledger.ExpectedZUS(books.NewMonth(2026, 12))
	assert.True(t, z.Expected.Sickness.IsPositive(), "chorobowe due")

	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
	assert.EqualError(t, err, "the decision recorded for wakacje składkowe 2026-12 leaves chorobowe due; to change it add --reason")
	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt", "--reason", "misread the decision")
	require.NoError(t, err)
	assert.Equal(t, "exempt", recordedHoliday(t, r, 2026).Sickness)
	assert.Equal(t, "books: zus-holiday 2026-12 granted\n\nReason: misread the decision", lastCommitMessage(t, r))
}

// a record made before the decision, as aga used to make them, is confirmed
// once with the decision
func TestBooksZUSHoliday_ConfirmAnOldRecord(t *testing.T) {
	r := newTestBooks(t)
	old := books.ZUSHoliday{Schema: books.SchemaZUSHoliday, Month: books.NewMonth(2026, 12), RecordedOn: books.NewDate(2026, 10, 1)}
	require.NoError(t, writeDocument(r, books.ZUSHolidayPath(2026), old, old.Validate()))
	_, err := r.Commit(context.Background(), "an old record")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.False(t, state.ledger.ZUSHolidayConfirmed(books.NewMonth(2026, 12)))

	_, err = runZUSHoliday(t, r, "2026-12")
	assert.EqualError(t, err, "wakacje składkowe 2026-12 were recorded before ZUS's decision; once ZUS has granted them, confirm them with the decision on chorobowe: aga books zus-holiday 2026-12 --sickness exempt or --sickness due")

	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
	require.NoError(t, err)
	h := recordedHoliday(t, r, 2026)
	assert.Equal(t, "2026-10-01", h.RecordedOn.String(), "the record keeps its first day")
	require.NotNil(t, h.GrantedOn)
	assert.Equal(t, "2026-10-06", h.GrantedOn.String())
	assert.Equal(t, "books: zus-holiday 2026-12 granted", lastCommitMessage(t, r))
	state, err = loadBooks(r)
	require.NoError(t, err)
	assert.True(t, state.ledger.ZUSHolidayConfirmed(books.NewMonth(2026, 12)))
}

func TestBooksZUSHoliday_BeforeTheFirstStatus(t *testing.T) {
	r := newTestBooks(t)
	out, err := runZUSHoliday(t, r, "2026-02", "--sickness", "exempt")
	require.NoError(t, err)
	assert.Contains(t, out, "aga cannot see 2025-12, before the first ZUS status: it counts it as insured, with the sickness insurance of the status from 2026-01\n")
	assert.NotContains(t, out, "aga cannot see 2026-01")
}

func TestBooksZUSHoliday_Refused(t *testing.T) {
	r := newTestBooks(t)
	withoutZUS(t, r)
	_, err := runZUSStatus(t, r, "--from", "2026-02", "--type", "start-relief", "--business-start", "2026-02-16")
	require.NoError(t, err)

	_, err = runZUSHoliday(t, r, "2026-05", "--sickness", "due")
	assert.EqualError(t, err, "wakacje składkowe in 2026-05 need social insurance in 2026-03, the month before the RWS is filed")
	assert.False(t, r.Exists(books.ZUSHolidayPath(2026)))

	_, err = runZUSHoliday(t, r, "2025-06", "--sickness", "due")
	assert.EqualError(t, err, "2025-06 is outside the books: aga computes no DRA for it")
}

func TestBooksZUSHoliday_Cancel(t *testing.T) {
	r := newTestBooks(t)
	_, err := runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
	require.NoError(t, err)

	_, err = runZUSHoliday(t, r, "2026-11", "--cancel", "--reason", "ZUS refused the RWS")
	assert.EqualError(t, err, "no wakacje składkowe are recorded for 2026-11")
	_, err = runZUSHoliday(t, r, "2026-12", "--cancel")
	assert.EqualError(t, err, "--cancel needs --reason, for example: ZUS withdrew it")

	out, err := runZUSHoliday(t, r, "2026-12", "--cancel", "--reason", "ZUS refused the RWS")
	require.NoError(t, err)
	assert.Equal(t, "wakacje składkowe 2026-12 cancelled: social contributions 1788.29 and Fundusz Pracy 138.47 are due again\n", lastLine(out))
	assert.False(t, r.Exists(books.ZUSHolidayPath(2026)))
	assert.Equal(t, "books: zus-holiday 2026-12 cancelled\n\nReason: ZUS refused the RWS", lastCommitMessage(t, r))
}

func TestBooksZUSHoliday_ClosedMonth(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	_, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
	assert.EqualError(t, err, "2026-09 is closed: its DRA is filed; to record wakacje składkowe in it add --reason")

	out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it after the DRA was filed")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-09 is closed: file a DRA korekta and run: aga books period amend 2026-09\n")
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Contains(t, joinKinds(state.ledger.Problems), books.KindClosedZUSChanged)

	out, err = runZUSHoliday(t, r, "2026-09", "--reason", "again")
	require.NoError(t, err)
	assert.Equal(t, "wakacje składkowe 2026-09 are already recorded\n", out, "a no-op, also in a closed month")

	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt", "--reason", "another month")
	assert.EqualError(t, err, "wakacje składkowe of 2026 are recorded for 2026-09, which is closed; if ZUS withdrew them, cancel them first: aga books zus-holiday 2026-09 --cancel --reason ...")

	out, err = runZUSHoliday(t, r, "2026-09", "--cancel", "--reason", "ZUS withdrew it")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-09 is closed: file a DRA korekta and run: aga books period amend 2026-09\n")
	state, err = loadBooks(r)
	require.NoError(t, err)
	assert.NotContains(t, joinKinds(state.ledger.Problems), books.KindClosedZUSChanged, "back to what was filed")
}

func joinKinds(probs []books.Problem) []string {
	var out []string
	for _, p := range probs {
		out = append(out, p.Kind)
	}
	return out
}

func TestHelp_ZUSHoliday(t *testing.T) {
	out := helpIn(t, i18n.PL, "books", "zus-holiday")
	assert.Contains(t, out, "Zapisz miesiąc roku, który ZUS przyznał jako wakacje składkowe")
	assert.Contains(t, out, "Usuń zapis, gdy ZUS odmówił lub cofnął zwolnienie")
	assert.Contains(t, out, "aga books zus-holiday 2026-12 --cancel", "examples stay as they are")
}

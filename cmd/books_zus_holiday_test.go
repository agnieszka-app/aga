package cmd

import (
	"context"
	"strings"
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
	assert.EqualError(t, err, "record the RWS you filed with --applied YYYY-MM-DD, or ZUS's grant with its decision on chorobowe: aga books zus-holiday 2026-12 --sickness exempt or --sickness due")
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

	// another month only after a cancel, with or without a reason
	for _, args := range [][]string{{"2026-11", "--sickness", "exempt"}, {"2026-09", "--sickness", "exempt", "--reason", "the RWS went in for September"}} {
		_, err = runZUSHoliday(t, r, args...)
		assert.EqualError(t, err, "wakacje składkowe of 2026 are recorded for 2026-12; cancel that record first: aga books zus-holiday 2026-12 --cancel --reason ...")
	}
	_, err = runZUSHoliday(t, r, "2026-12", "--cancel", "--reason", "the RWS went in for September")
	require.NoError(t, err)
	_, err = runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
	require.NoError(t, err)
	assert.Equal(t, "2026-09", recordedHoliday(t, r, 2026).Month.String())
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
	assert.Contains(t, out, "2026-09 is closed: correct its DRA in eZUS and run: aga books period amend 2026-09\n")
	state, err := loadBooks(r)
	require.NoError(t, err)
	assert.Contains(t, joinKinds(state.ledger.Problems), books.KindClosedZUSChanged)

	out, err = runZUSHoliday(t, r, "2026-09", "--reason", "again")
	require.NoError(t, err)
	assert.Equal(t, "wakacje składkowe 2026-09 are already recorded\n", out, "a no-op, also in a closed month")

	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt", "--reason", "another month")
	assert.EqualError(t, err, "wakacje składkowe of 2026 are recorded for 2026-09; cancel that record first: aga books zus-holiday 2026-09 --cancel --reason ...")

	out, err = runZUSHoliday(t, r, "2026-09", "--cancel", "--reason", "ZUS withdrew it")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-09 is closed: correct its DRA in eZUS and run: aga books period amend 2026-09\n")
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
	assert.Contains(t, out, "Zapisz wakacje składkowe: raz w roku kalendarzowym")
	assert.Contains(t, out, "Potem zapisz go przez --applied z dniem złożenia")
	assert.Contains(t, out, "Usuń zapis w aga, gdy ZUS odmówił lub cofnął zwolnienie")
	assert.Contains(t, out, "Dzień złożenia RWS w eZUS (RRRR-MM-DD)")
	assert.Contains(t, out, "aga books zus-holiday 2027-01 --applied 2026-12-10", "examples stay as they are")
}

func TestBooksZUSHoliday_Applied(t *testing.T) {
	r := newTestBooks(t) // today 2026-10-06

	_, err := runZUSHoliday(t, r, "2026-11", "--applied", "2026-09-30")
	assert.EqualError(t, err, "the RWS for 2026-11 goes in during 2026-10; ZUS considers no other month")
	_, err = runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-07")
	assert.EqualError(t, err, "--applied 2026-10-07 is in the future")
	_, err = runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-xx")
	assert.Error(t, err)
	for _, extra := range [][]string{{"--sickness", "exempt"}, {"--cancel", "--reason", "x"}} {
		_, err = runZUSHoliday(t, r, append([]string{"2026-11", "--applied", "2026-10-02"}, extra...)...)
		assert.EqualError(t, err, "--applied records the RWS you filed; ZUS's answer is a separate run: --sickness when granted, --cancel when refused", extra[0])
	}
	assert.False(t, r.Exists(books.ZUSHolidayPath(2026)))

	out, err := runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-02")
	require.NoError(t, err)
	assert.Equal(t, "RWS for 2026-11 recorded as filed on 2026-10-02: the month stays ordinary until ZUS grants it, and aga next reminds you to check eZUS for ZUS's answer\n", lastLine(out))
	assert.Equal(t, "books: zus-holiday 2026-11 applied", lastCommitMessage(t, r))
	h := recordedHoliday(t, r, 2026)
	require.NotNil(t, h.AppliedOn)
	assert.Equal(t, "2026-11 2026-10-02 2026-10-06", h.Month.String()+" "+h.AppliedOn.String()+" "+h.RecordedOn.String())
	assert.True(t, h.Pending())
	state, err := loadBooks(r)
	require.NoError(t, err)
	z, _ := state.ledger.ExpectedZUS(books.NewMonth(2026, 11))
	assert.Nil(t, z.Holiday, "the month stays ordinary")

	// the same day again: no commit
	before := head(t, r)
	out, err = runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-02")
	require.NoError(t, err)
	assert.Equal(t, "the RWS for 2026-11 filed on 2026-10-02 is already recorded\n", out)
	assert.Equal(t, before, head(t, r))

	// another day needs a reason
	_, err = runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-05")
	assert.EqualError(t, err, "the RWS for 2026-11 is recorded as filed on 2026-10-02; to change the day add --reason")
	_, err = runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-05", "--reason", "misread eZUS")
	require.NoError(t, err)
	assert.Equal(t, "books: zus-holiday 2026-11 applied\n\nReason: misread eZUS", lastCommitMessage(t, r))
	h = recordedHoliday(t, r, 2026)
	assert.Equal(t, "2026-10-05 2026-10-06", h.AppliedOn.String()+" "+h.RecordedOn.String())

	// bare zus-holiday M on a pending record says what comes next
	before = head(t, r)
	out, err = runZUSHoliday(t, r, "2026-11")
	require.NoError(t, err)
	assert.Equal(t, "the RWS for 2026-11 is pending since 2026-10-05; once ZUS has answered: aga books zus-holiday 2026-11 --sickness exempt or --sickness due when granted, --cancel --reason ... when refused\n", out)
	assert.Equal(t, before, head(t, r))

	// another month, pending or granted here, needs a cancel first
	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
	assert.EqualError(t, err, "an RWS for 2026-11 is recorded as pending; cancel that record first: aga books zus-holiday 2026-11 --cancel --reason ...")

	// the grant keeps applied_on
	_, err = runZUSHoliday(t, r, "2026-11", "--sickness", "exempt")
	require.NoError(t, err)
	assert.Equal(t, "books: zus-holiday 2026-11 granted", lastCommitMessage(t, r))
	h = recordedHoliday(t, r, 2026)
	require.NotNil(t, h.GrantedOn)
	assert.Equal(t, "2026-10-05 2026-10-06 exempt", h.AppliedOn.String()+" "+h.GrantedOn.String()+" "+h.Sickness)
	assert.False(t, h.Pending())
	out, err = runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-05")
	require.NoError(t, err)
	assert.Equal(t, "wakacje składkowe 2026-11 are already granted\n", out)
	_, err = runZUSHoliday(t, r, "2026-12", "--applied", "2026-11-02")
	assert.EqualError(t, err, "--applied 2026-11-02 is in the future")
}

// the books' checks hold for an RWS too: ulga na start, and another month's
// record whatever its state
func TestBooksZUSHoliday_AppliedRefused(t *testing.T) {
	r := newTestBooks(t)
	withoutZUS(t, r)
	_, err := runZUSStatus(t, r, "--from", "2026-02", "--type", "start-relief", "--business-start", "2026-02-16")
	require.NoError(t, err)
	booksToday = func() books.Date { return books.NewDate(2026, 4, 20) }

	_, err = runZUSHoliday(t, r, "2026-05", "--applied", "2026-04-10")
	assert.EqualError(t, err, "wakacje składkowe in 2026-05 need social insurance in 2026-03, the month before the RWS is filed")
	assert.False(t, r.Exists(books.ZUSHolidayPath(2026)))

	r = newTestBooks(t)
	_, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
	require.NoError(t, err)
	_, err = runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-02")
	assert.EqualError(t, err, "wakacje składkowe of 2026 are recorded for 2026-12; cancel that record first: aga books zus-holiday 2026-12 --cancel --reason ...")
	_, err = runZUSHoliday(t, r, "2026-12", "--applied", "2026-11-02")
	assert.EqualError(t, err, "--applied 2026-11-02 is in the future")
}

// a January granted after all, once January's pending record was cancelled
// and February's recorded: February is cancelled, then January granted
func TestBooksZUSHoliday_GrantAfterAnotherRWS(t *testing.T) {
	r := newTestBooks(t)
	booksToday = func() books.Date { return books.NewDate(2027, 1, 20) }
	_, err := runZUSHoliday(t, r, "2027-01", "--applied", "2026-12-10")
	require.NoError(t, err)
	_, err = runZUSHoliday(t, r, "2027-01", "--cancel", "--reason", "no answer, trying February")
	require.NoError(t, err)
	_, err = runZUSHoliday(t, r, "2027-02", "--applied", "2027-01-15")
	require.NoError(t, err)

	_, err = runZUSHoliday(t, r, "2027-01", "--sickness", "exempt")
	assert.EqualError(t, err, "an RWS for 2027-02 is recorded as pending; cancel that record first: aga books zus-holiday 2027-02 --cancel --reason ...")
	_, err = runZUSHoliday(t, r, "2027-02", "--cancel", "--reason", "ZUS granted January")
	require.NoError(t, err)
	_, err = runZUSHoliday(t, r, "2027-01", "--sickness", "exempt")
	require.NoError(t, err)
	h := recordedHoliday(t, r, 2027)
	assert.Equal(t, "2027-01", h.Month.String())
	assert.Nil(t, h.AppliedOn, "a grant with no pending record before it")
	require.NotNil(t, h.GrantedOn)
}

// cancelling a pending record clears aga's record and asks for no korekta,
// also in a closed month
func TestBooksZUSHoliday_CancelPending(t *testing.T) {
	r := newTestBooks(t)
	_, err := runZUSHoliday(t, r, "2026-11", "--applied", "2026-10-02")
	require.NoError(t, err)
	out, err := runZUSHoliday(t, r, "2026-11", "--cancel", "--reason", "ZUS refused the RWS")
	require.NoError(t, err)
	assert.Contains(t, out, "aga's record of the RWS for 2026-11 is cleared; the month's DRA was ordinary all along\n"+
		"If you meant to withdraw an RWS ZUS hasn't decided yet, choose Wycofanie wniosku in eZUS.\n")
	assert.False(t, r.Exists(books.ZUSHolidayPath(2026)))
	assert.Equal(t, "books: zus-holiday 2026-11 cancelled\n\nReason: ZUS refused the RWS", lastCommitMessage(t, r))

	r = septemberBooks(t)
	booksToday = func() books.Date { return books.NewDate(2026, 8, 20) }
	_, err = runZUSHoliday(t, r, "2026-09", "--applied", "2026-08-12")
	require.NoError(t, err)
	booksToday = func() books.Date { return books.NewDate(2026, 10, 6) }
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(context.Background(), r, "2026-09", s))
	out, err = runZUSHoliday(t, r, "2026-09", "--cancel", "--reason", "ZUS refused the RWS")
	require.NoError(t, err)
	assert.NotContains(t, out, "korekta")
	assert.NotContains(t, out, "period amend")
	assert.Contains(t, out, "aga's record of the RWS for 2026-09 is cleared")
}

// after a grant or a cancel, the month's DRA by where it stands
func TestBooksZUSHoliday_DRAStates(t *testing.T) {
	ctx := context.Background()
	closeSeptember := func(t *testing.T, r *repo.Repo) {
		t.Helper()
		s, _, _ := testStreams("")
		require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	}
	const (
		pendingLine  = "if you already sent the DRA of 2026-09 outside aga, its korekta is: aga books zus-dra 2026-09 --identifier 02 (or the next after the last one sent)\n"
		replaceLine  = "if you have not sent the DRA of 2026-09, write it again: aga books zus-dra 2026-09 --replace\n"
		filedLine    = "if you sent it, record that first: aga books zus-dra 2026-09 --filed, then write the korekta: aga books zus-dra 2026-09 --validate\n"
		openKorekta  = "file the DRA korekta of 2026-09: aga books zus-dra 2026-09 --validate; closing the month records it\n"
		closedAmend  = "file the DRA korekta of 2026-09: aga books zus-dra 2026-09 --validate, then run: aga books period amend 2026-09\n"
		elsewhere    = "2026-09 is closed and its DRA was filed outside aga: correct it in eZUS, or write the korekta with aga books zus-dra 2026-09 --identifier NN (the next after the last one sent); then run: aga books period amend 2026-09\n"
		writtenAmend = "2026-09 is closed: once the korekta is filed, run: aga books period amend 2026-09\n"
	)

	t.Run("none written", func(t *testing.T) {
		r := draBooks(t)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
		require.NoError(t, err)
		assert.NotContains(t, out, "zus-dra", "a grant with no RWS recorded before it")
	})
	t.Run("none written after a pending RWS", func(t *testing.T) {
		r := draBooks(t)
		_, err := runZUSHoliday(t, r, "2026-09", "--applied", "2026-08-20")
		require.NoError(t, err)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
		require.NoError(t, err)
		assert.Contains(t, out, pendingLine)
	})
	t.Run("written, not filed", func(t *testing.T) {
		r := draBooks(t)
		_, err := runZUSDRA(t, r, "2026-09")
		require.NoError(t, err)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
		require.NoError(t, err)
		assert.Contains(t, out, replaceLine+filedLine)
		assert.NotContains(t, out, "period amend")
	})
	t.Run("filed with zus-dra --filed, open", func(t *testing.T) {
		r := draBooks(t)
		_, err := runZUSDRA(t, r, "2026-09")
		require.NoError(t, err)
		_, err = runZUSDRA(t, r, "2026-09", "--filed")
		require.NoError(t, err)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
		require.NoError(t, err)
		assert.Contains(t, out, openKorekta)
	})
	t.Run("filed, an unsent korekta on top", func(t *testing.T) {
		r := draBooks(t)
		_, err := runZUSDRA(t, r, "2026-09")
		require.NoError(t, err)
		_, err = runZUSDRA(t, r, "2026-09", "--filed")
		require.NoError(t, err)
		_, err = runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
		require.NoError(t, err)
		out, err := runZUSDRA(t, r, "2026-09")
		require.NoError(t, err)
		require.Contains(t, out, "ZUS_DRA_2026-09.v2.xml: DRA 02")
		out, err = runZUSHoliday(t, r, "2026-09", "--sickness", "due", "--reason", "misread the decision")
		require.NoError(t, err)
		assert.Contains(t, out, replaceLine+filedLine)
	})
	t.Run("filed, closed", func(t *testing.T) {
		r := draBooks(t)
		_, err := runZUSDRA(t, r, "2026-09")
		require.NoError(t, err)
		closeSeptember(t, r)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it late")
		require.NoError(t, err)
		assert.Contains(t, out, closedAmend)
	})
	t.Run("closed, filed outside aga", func(t *testing.T) {
		r := draBooks(t)
		closeSeptember(t, r)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it late")
		require.NoError(t, err)
		assert.Contains(t, out, elsewhere)

		// the korekta through --identifier, then the amend
		out, err = runZUSDRA(t, r, "2026-09", "--identifier", "02")
		require.NoError(t, err)
		assert.Contains(t, out, "DRA 02 09 2026, 2 RCA (wakacje składkowe)")
		_, err = amendPeriod(t, r, "2026-09", "DRA korekta filed")
		require.NoError(t, err)
		assert.Equal(t, books.FilingFiled, readZUSDRARecord(t, r, "2026-09", 1).Status)
	})
	t.Run("closed, an unsent korekta on top", func(t *testing.T) {
		r := draBooks(t)
		closeSeptember(t, r)
		_, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it late")
		require.NoError(t, err)
		_, err = runZUSDRA(t, r, "2026-09", "--identifier", "02")
		require.NoError(t, err)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "due", "--reason", "misread the decision")
		require.NoError(t, err)
		assert.Contains(t, out, replaceLine+filedLine+writtenAmend)
	})
	t.Run("cancel of a granted holiday, filed and closed", func(t *testing.T) {
		r := draBooks(t)
		_, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
		require.NoError(t, err)
		_, err = runZUSDRA(t, r, "2026-09")
		require.NoError(t, err)
		closeSeptember(t, r)
		out, err := runZUSHoliday(t, r, "2026-09", "--cancel", "--reason", "ZUS withdrew it")
		require.NoError(t, err)
		assert.Contains(t, out, closedAmend)
	})
	t.Run("books without a zus block", func(t *testing.T) {
		r := newTestBooks(t)
		out, err := runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
		require.NoError(t, err)
		assert.Contains(t, out, "if you already sent the DRA of 2026-09, correct it in eZUS\n")
		_, err = runZUSHoliday(t, r, "2026-09", "--cancel", "--reason", "moving it")
		require.NoError(t, err)
		out, err = runZUSHoliday(t, r, "2026-12", "--sickness", "exempt")
		require.NoError(t, err)
		assert.NotContains(t, out, "eZUS", "December has not ended: no DRA was sent")
	})
}

func runZUSHolidayCheck(t *testing.T, r *repo.Repo, month string, args ...string) (string, error) {
	t.Helper()
	o := &booksZUSHolidayOptions{}
	parseOpts(t, o, args...)
	o.month = month
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// --check reports and records nothing: next month by default, named as such
func TestBooksZUSHoliday_Check(t *testing.T) {
	r := newTestBooks(t)
	booksToday = func() books.Date { return books.NewDate(2026, 12, 5) }
	before := head(t, r)
	out, err := runZUSHolidayCheck(t, r, "", "--check")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "wakacje składkowe 2027-01, the month you can apply for now\nRWS for 2027-01: in eZUS, 2026-12-01–2026-12-31: open now\n"), out)
	assert.Contains(t, out, "  ✓ social insurance in 2026-11, the month before the RWS goes in\n")
	assert.Contains(t, out, "ZUS's figures for 2027 are not in aga yet: the estimate shows once they are\n")
	assert.Contains(t, out, "at NBP's euro rate of the last working day of 2025 (your revenue registers of those years)")
	assert.Contains(t, out, "Once you have filed the RWS in eZUS: aga books zus-holiday 2027-01 --applied YYYY-MM-DD\n")
	assert.True(t, strings.HasSuffix(out, "Verdict: you can apply, as far as the books show; the checks above are yours\n"), out)
	assert.Equal(t, before, head(t, r))
	assert.False(t, r.Exists(books.ZUSHolidayPath(2027)))

	booksToday = func() books.Date { return books.NewDate(2027, 1, 31) }
	out, err = runZUSHolidayCheck(t, r, "", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "wakacje składkowe 2027-02, the month you can apply for now\nRWS for 2027-02: in eZUS, 2027-01-01–2027-01-31: open now\n")

	// a named month: the estimate, and a passed window
	booksToday = func() books.Date { return books.NewDate(2026, 12, 5) }
	out, err = runZUSHolidayCheck(t, r, "2026-11", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "wakacje składkowe 2026-11\nRWS for 2026-11: in eZUS, 2026-10-01–2026-10-31: passed; a new RWS is too late, one filed then can be recorded with its date\n")
	assert.Contains(t, out, "  emerytalne 1103.27, rentowe 452.16, wypadkowe 94.39\n  chorobowe 138.47, exempt\n  Fundusz Pracy 138.47, waived: money you keep\n  1926.76 in all; the health contribution stays due\n")
	assert.Contains(t, out, "If you filed the RWS during 2026-10: aga books zus-holiday 2026-11 --applied YYYY-MM-DD\n")
	assert.Contains(t, out, "Verdict: the month for the RWS has passed\n")

	// a pending RWS: its next action, no --applied line
	_, err = runZUSHoliday(t, r, "2027-01", "--applied", "2026-12-03")
	require.NoError(t, err)
	before = head(t, r)
	out, err = runZUSHolidayCheck(t, r, "2027-01", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "the RWS for 2027-01 is pending since 2026-12-03; once ZUS has answered:")
	assert.NotContains(t, out, "--applied YYYY-MM-DD")
	assert.Contains(t, out, "Verdict: pending, until ZUS answers in eZUS\n")
	assert.Equal(t, before, head(t, r))
}

// a month the books rule out is a verdict, not an error, and records nothing
func TestBooksZUSHoliday_CheckRuledOut(t *testing.T) {
	r := newTestBooks(t)
	withoutZUS(t, r)
	_, err := runZUSStatus(t, r, "--from", "2026-02", "--type", "start-relief", "--business-start", "2026-02-16")
	require.NoError(t, err)
	before := head(t, r)
	out, err := runZUSHolidayCheck(t, r, "2026-05", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "  ✗ 2026-03 is under ulga na start, which pays no social contributions: wakacje składkowe need social insurance in it\n")
	assert.NotContains(t, out, "Estimate")
	assert.NotContains(t, out, "--applied YYYY-MM-DD")
	assert.True(t, strings.HasSuffix(out, "Verdict: ruled out by the books\n"), out)
	assert.Equal(t, before, head(t, r))
}

func TestBooksZUSHoliday_CheckUsage(t *testing.T) {
	r := newTestBooks(t)
	_, err := runZUSHolidayCheck(t, r, "2026-13", "--check")
	assert.Error(t, err)
	for _, args := range [][]string{{"--check", "--applied", "2026-10-02"}, {"--check", "--sickness", "exempt"}, {"--check", "--cancel"}, {"--check", "--reason", "x"}} {
		_, err = runZUSHolidayCheck(t, r, "2026-11", args...)
		assert.EqualError(t, err, "--check only reports: it goes with no other flag", args[1])
	}
	for _, args := range [][]string{{"--applied", "2026-10-02"}, {"--sickness", "exempt"}, {}} {
		_, err = runZUSHolidayCheck(t, r, "", args...)
		assert.EqualError(t, err, "give the month, YYYY-MM; only --check goes without one (next month)")
	}
}

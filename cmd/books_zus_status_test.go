package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runZUSStatus(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &booksZUSStatusOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// withoutZUS removes the first ZUS status books init wrote for newTestBooks
func withoutZUS(t *testing.T, r *repo.Repo) {
	t.Helper()
	require.NoError(t, r.RemoveFile("inputs/zus-status/2026-01.json"))
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "no ZUS status", ""))
}

func TestBooksZUSStatus_AfterFull(t *testing.T) {
	r := newTestBooks(t) // full ZUS with sickness from 2026-01

	_, err := runZUSStatus(t, r, "--from", "2026-05", "--type", "preferential")
	assert.EqualError(t, err, "after pełny ZUS from 2026-01: preferencyjny ZUS cannot follow pełny ZUS")
	_, err = runZUSStatus(t, r, "--from", "2026-05", "--type", "start-relief", "--business-start", "2026-05-04")
	assert.EqualError(t, err, "after pełny ZUS from 2026-01: ulga na start can only be the first ZUS status, not follow pełny ZUS")
	_, err = runZUSStatus(t, r, "--from", "2026-05", "--type", "small-plus", "--revenue", "1000", "--days", "365")
	assert.EqualError(t, err, "after pełny ZUS from 2026-01: Mały ZUS Plus can follow pełny ZUS only from January")
	_, err = runZUSStatus(t, r, "--from", "2026-05", "--type", "full", "--sickness")
	assert.EqualError(t, err, "after pełny ZUS from 2026-01: pełny ZUS is already in force with the same sickness insurance")

	out, err := runZUSStatus(t, r, "--from", "2026-05", "--type", "full", "--reason", "no more sickness insurance")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS status from 2026-05: pełny ZUS, contribution base 5652.00, social contributions 1649.82, Fundusz Pracy 138.47\n")
	assert.True(t, r.Exists("inputs/zus-status/2026-05.json"))
	assert.Equal(t, "books: zus-status full from 2026-05\n\nReason: no more sickness insurance", lastCommitMessage(t, r))

	_, err = runZUSStatus(t, r, "--from", "2026-05", "--type", "full", "--sickness")
	assert.ErrorContains(t, err, "a ZUS status from 2026-05 is already recorded")
}

func TestBooksZUSStatus_ReliefThenPreferentialThenSmallPlus(t *testing.T) {
	r := newTestBooks(t)
	withoutZUS(t, r)

	out, err := runZUSStatus(t, r, "--from", "2026-02", "--type", "start-relief", "--business-start", "2026-02-16")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS status from 2026-02: ulga na start, contribution base 0.00, social contributions 0.00, Fundusz Pracy 0.00\n"+
		"  ulga na start until 2026-08-31, no social contributions\n")

	_, err = runZUSStatus(t, r, "--from", "2026-10", "--type", "preferential")
	assert.EqualError(t, err, "after ulga na start from 2026-02: ulga na start runs until 2026-08-31, so the next status starts in 2026-09")

	out, err = runZUSStatus(t, r, "--from", "2026-09", "--type", "preferential")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS status from 2026-09: preferencyjny ZUS, contribution base 1441.80, social contributions 420.86, Fundusz Pracy 0.00\n")

	out, err = runZUSStatus(t, r, "--from", "2027-01", "--type", "small-plus", "--sickness", "--revenue", "84000", "--days", "319")
	require.NoError(t, err)
	assert.Equal(t, "ZUS status from 2027-01: Mały ZUS Plus (no parameters for 2027 yet)\n", lastLine(out))

	data, err := r.ReadFile("inputs/zus-status/2027-01.json")
	require.NoError(t, err)
	z, err := books.Decode[books.ZUSStatus](data)
	require.NoError(t, err)
	assert.Equal(t, 2026, z.SmallPlus.IncomeYear)
	assert.Equal(t, "84000.00", z.SmallPlus.AnnualRevenue.StringFixed(2))
	assert.Nil(t, z.SmallPlus.AnnualIncome, "the income is computed, not stored")
	assert.Equal(t, 319, *z.SmallPlus.BusinessDays)
	assert.True(t, z.SicknessInsurance)
}

func TestBooksZUSStatus_FlagsForeignToTheType(t *testing.T) {
	r := newTestBooks(t)
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"--from", "2027-01", "--type", "full", "--preferential-since", "2025-01"}, "--preferential-since is only for --type preferential"},
		{[]string{"--from", "2027-01", "--type", "preferential", "--revenue", "1000"}, "--revenue is only for --type small-plus"},
		{[]string{"--from", "2027-01", "--type", "small-plus", "--income", "1000"}, "--income is replaced by --revenue: give last year's revenue (przychód); aga computes the income, half of it under ryczałt"},
		{[]string{"--from", "2027-01", "--type", "full", "--days", "100"}, "--days is only for --type small-plus"},
		{[]string{"--from", "2027-01", "--type", "small-plus", "--business-start", "2026-02-16"}, "--business-start is not used with --type small-plus"},
		{[]string{"--from", "2027-01", "--type", "full", "--business-start", "2027-01-16"}, "after pełny ZUS from 2026-01: business_start belongs to the first ZUS status"},
		{[]string{"--from", "2027-01", "--type", "small"}, `invalid ZUS type "small": use full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)`},
		{[]string{"--from", "2026-02", "--type", "start_relief", "--business-start", "2026-02-16", "--sickness"}, "ulga na start has no social insurance, so no sickness insurance"},
		{[]string{"--from", "2027-01", "--type", "small-plus", "--revenue", "x"}, `invalid --revenue "x"`},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			_, err := runZUSStatus(t, r, tt.args...)
			assert.EqualError(t, err, tt.want)
		})
	}
	assert.False(t, r.Exists("inputs/zus-status/2027-01.json"), "nothing written")
}

func TestBooksZUSStatus_ClosedMonth(t *testing.T) {
	r := septemberBooks(t)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(context.Background(), r, "2026-09", s))

	_, err := runZUSStatus(t, r, "--from", "2026-09", "--type", "full")
	assert.EqualError(t, err, "2026-09 is closed: a ZUS status can start only after the last closed month 2026-09")
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return lines[len(lines)-1] + "\n"
}

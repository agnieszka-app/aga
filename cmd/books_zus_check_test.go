package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runZUSCheck(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &booksZUSCheckOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(r, s)
	return out.String(), err
}

func TestBooksZUSCheck_Table(t *testing.T) {
	r := newTestBooks(t)
	withoutZUS(t, r)
	_, err := runZUSStatus(t, r, "--from", "2026-02", "--type", "start-relief", "--business-start", "2026-02-16")
	require.NoError(t, err)
	before := head(t, r)

	out, err := runZUSCheck(t, r, "--from", "2026-07")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS status in force: ulga na start from 2026-02 (until 2026-08-31)\nMonth: 2026-07\n\n")
	assert.Contains(t, out, "TYPE          ALLOWED  EARLIEST  REASON\n")
	assert.Contains(t, out, "full          no       2026-09   after ulga na start from 2026-02: ulga na start runs until 2026-08-31, so the next status starts in 2026-09\n")
	assert.Contains(t, out, "start-relief  no       -         ")
	assert.Equal(t, before, head(t, r), "nothing committed")

	out, err = runZUSCheck(t, r, "--from", "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, "preferential  yes      2026-09   \n")

	_, err = runZUSStatus(t, r, "--from", "2026-09", "--type", "preferential")
	require.NoError(t, err)
	out, err = runZUSCheck(t, r, "--from", "2026-12")
	require.NoError(t, err)
	assert.Contains(t, out, "preferential  yes      2026-12   sickness change only: adds sickness insurance\n")
	assert.Contains(t, out, "full          yes      2026-12   \n")
}

func TestBooksZUSCheck_Type(t *testing.T) {
	r := newTestBooks(t) // full ZUS with sickness from 2026-01

	out, err := runZUSCheck(t, r, "--from", "2027-01", "--type", "small-plus")
	require.NoError(t, err)
	assert.Contains(t, out, "small-plus  yes      2027-01")
	assert.NotContains(t, out, "preferential")

	out, err = runZUSCheck(t, r, "--from", "2026-06", "--type", "small_plus")
	assert.EqualError(t, err, "small-plus is not possible from 2026-06")
	assert.Contains(t, out, "small-plus  no       2027-01   after pełny ZUS from 2026-01: Mały ZUS Plus can follow pełny ZUS only from January")

	_, err = runZUSCheck(t, r, "--type", "small")
	assert.ErrorContains(t, err, `invalid ZUS type "small"`)
}

func TestBooksZUSCheck_JSONAndDefaultMonth(t *testing.T) {
	r := septemberBooks(t) // open month 2026-09

	out, err := runZUSCheck(t, r, "--json")
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(out, "}\n") && !strings.HasSuffix(out, "\n\n"), "one newline after the JSON")
	assert.NotContains(t, out, "\x1b", "no colour in a buffer")
	var res struct {
		Month   string `json:"month"`
		InForce struct {
			Type     string `json:"type"`
			Sickness bool   `json:"sickness_insurance"`
		} `json:"in_force"`
		Options []struct {
			Type     string `json:"type"`
			Allowed  bool   `json:"allowed"`
			Earliest string `json:"earliest"`
		} `json:"options"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &res))
	assert.Equal(t, "2026-10", res.Month, "the month after the latest open month")
	assert.Equal(t, "full", res.InForce.Type)
	assert.True(t, res.InForce.Sickness)
	require.Len(t, res.Options, 4)
	assert.Equal(t, "small_plus", res.Options[2].Type)
	assert.False(t, res.Options[2].Allowed)
	assert.Equal(t, "2027-01", res.Options[2].Earliest)
}

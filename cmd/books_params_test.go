package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runBooksParams runs books params for year with the flags in args
func runBooksParams(t *testing.T, r *repo.Repo, year string, args ...string) (string, error) {
	t.Helper()
	o := &booksParamsOptions{}
	parseOpts(t, o, args...)
	o.year = year
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// readParams decodes the params file of year in the books
func readParams(t *testing.T, r *repo.Repo, year int) books.Params {
	t.Helper()
	data, err := r.ReadFile(books.ParamsPath(year))
	require.NoError(t, err)
	p, err := books.Decode[books.Params](data)
	require.NoError(t, err)
	return p
}

func TestBooksParams_ShippedYear(t *testing.T) {
	r := newTestBooks(t)

	out, err := runBooksParams(t, r, "2025")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ params 2025 (commit ")
	assert.Contains(t, out, "ZUS parameters 2025: aga's figures, check them against the ZUS announcements\n")
	assert.Equal(t, "books: params 2025", lastCommitMessage(t, r))
	w, _ := books.ShippedWages(2025)
	want, err := books.NewParams(2025, w)
	require.NoError(t, err)
	wantData, err := books.MarshalDocument(want)
	require.NoError(t, err)
	data, err := r.ReadFile(books.ParamsPath(2025))
	require.NoError(t, err)
	assert.Equal(t, string(wantData), string(data), "aga's document, canonical")

	before := head(t, r)
	out, err = runBooksParams(t, r, "2025")
	require.NoError(t, err)
	assert.Equal(t, "inputs/params/2025.json already has these figures\n", out)
	_, err = runBooksParams(t, r, "2025", "--replace")
	require.NoError(t, err)
	assert.Equal(t, before, head(t, r), "the same figures commit nothing, even with --replace")

	// the same figures in another layout are the same figures
	var compact bytes.Buffer
	require.NoError(t, json.Compact(&compact, wantData))
	require.NoError(t, r.WriteFile(books.ParamsPath(2025), compact.Bytes()))
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "params 2025 by hand", ""))
	out, err = runBooksParams(t, r, "2025")
	require.NoError(t, err)
	assert.Equal(t, "inputs/params/2025.json already has these figures\n", out)
}

func TestBooksParams_OtherFigures(t *testing.T) {
	r := newTestBooks(t) // 2026 holds testParamsJSON: Q4 8962.00, no Mały ZUS Plus limit

	before := head(t, r)
	_, err := runBooksParams(t, r, "2026")
	assert.EqualError(t, err, "inputs/params/2026.json has other figures:\n"+
		"  q4_average_wage_prev_year 8962.00 → 9228.64\n"+
		"  small_plus_revenue_limit (none) → 120000.00\n"+
		"add --replace to write these")
	assert.Equal(t, before, head(t, r))

	out, err := runBooksParams(t, r, "2026", "--replace")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ params 2026 (replaced) (commit ")
	assert.Equal(t, "books: params 2026 (replaced)", lastCommitMessage(t, r))
	assert.Equal(t, "9228.64", readParams(t, r, 2026).Q4AverageWagePrevYear.StringFixed(2))

	// a change in the law aga does not know yet
	_, err = runBooksParams(t, r, "2026", "--health-brackets", "70000:0.6, 350000:1, :1.8")
	assert.EqualError(t, err, "inputs/params/2026.json has other figures:\n"+
		"  health.brackets[0].up_to 60000.00 → 70000.00\n"+
		"  health.brackets[1].up_to 300000.00 → 350000.00\n"+
		"add --replace to write these")
	out, err = runBooksParams(t, r, "2026", "--health-brackets", "70000:0.6,350000:1,:1.8", "--replace")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS parameters 2026: the figures you gave, the rest aga's\n")
	p := readParams(t, r, 2026)
	require.Len(t, p.Health.Brackets, 3)
	assert.Equal(t, "70000.00", p.Health.Brackets[0].UpTo.StringFixed(2))
	assert.Nil(t, p.Health.Brackets[2].UpTo)
	assert.Equal(t, "1.8", p.Health.Brackets[2].BaseFraction.String())

	_, err = runBooksParams(t, r, "2026", "--replace")
	require.NoError(t, err, "--replace brings the year back to aga's figures")
	assert.Equal(t, "60000.00", readParams(t, r, 2026).Health.Brackets[0].UpTo.StringFixed(2))
}

func TestBooksParams_WagesAsFlags(t *testing.T) {
	r := newTestBooks(t)

	_, err := runBooksParams(t, r, "2027")
	assert.EqualError(t, err, "aga has no ZUS figures for 2027 yet: give --minimum-wage, --forecast-average-wage and --q4-average-wage (aga next says where to find them), or update aga")
	_, err = runBooksParams(t, r, "2027", "--minimum-wage", "4950")
	assert.EqualError(t, err, "aga has no 2027 figures to take --forecast-average-wage, --q4-average-wage from: give them too")

	out, err := runBooksParams(t, r, "2027", "--minimum-wage", "4950", "--forecast-average-wage", "10000", "--q4-average-wage", "9700.50",
		"--small-plus-revenue-limit", "130000")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS parameters 2027: the figures you gave, the rest aga's\n")
	p := readParams(t, r, 2027)
	assert.Equal(t, "4950.00", p.MinimumWage.StringFixed(2))
	assert.Equal(t, "10000.00", p.ForecastAverageWage.StringFixed(2))
	assert.Equal(t, "9700.50", p.Q4AverageWagePrevYear.StringFixed(2))
	assert.Equal(t, "130000.00", p.SmallPlusRevenueLimit.StringFixed(2))
	assert.Equal(t, "0.0245", p.SocialRates.Sickness.String(), "the statutory figures are aga's")

	// a wage flag overrides aga's figure of a year it ships
	_, err = runBooksParams(t, r, "2025", "--q4-average-wage", "8600")
	require.NoError(t, err)
	p = readParams(t, r, 2025)
	assert.Equal(t, "8600.00", p.Q4AverageWagePrevYear.StringFixed(2))
	assert.Equal(t, "4666.00", p.MinimumWage.StringFixed(2))
	assert.Equal(t, "120000.00", p.SmallPlusRevenueLimit.StringFixed(2), "the default Mały ZUS Plus limit")
}

func TestBooksParams_Refusals(t *testing.T) {
	r := newTestBooks(t)
	before := head(t, r)

	for _, tc := range []struct {
		year string
		args []string
		want string
	}{
		{"2021", nil, "aga knows the ZUS figures from 2022 on: write inputs/params/2021.json yourself and run books replay"},
		{"20x7", nil, `invalid year "20x7"`},
		{"2025", []string{"--minimum-wage", "abc"}, `invalid --minimum-wage "abc": give a positive amount in PLN`},
		{"2025", []string{"--minimum-wage", "-5"}, `invalid --minimum-wage "-5": give a positive amount in PLN`},
		{"2025", []string{"--q4-average-wage", "8549.185"}, `invalid --q4-average-wage "8549.185": give a positive amount in PLN`},
		{"2025", []string{"--small-plus-revenue-limit", "0"}, `invalid --small-plus-revenue-limit "0": give a positive amount in PLN`},
		{"2025", []string{"--health-brackets", "60000-0.6,:1.8"}, `invalid --health-brackets item "60000-0.6": use UP_TO:FRACTION, the last one :FRACTION`},
		{"2025", []string{"--health-brackets", "60000:x,:1.8"}, `invalid --health-brackets item "60000:x": use UP_TO:FRACTION, the last one :FRACTION`},
		{"2025", []string{"--health-brackets", "300000:1,60000:0.6,:1.8"}, "health brackets must have increasing up_to"},
		{"2025", []string{"--health-brackets", "60000:0.6,300000:1"}, "the last health bracket must have no up_to"},
	} {
		_, err := runBooksParams(t, r, tc.year, tc.args...)
		assert.ErrorContains(t, err, tc.want, "%s %v", tc.year, tc.args)
	}
	assert.Equal(t, before, head(t, r), "nothing written")

	// a hand edit is uncommitted, not other figures
	require.NoError(t, r.WriteFile(books.ParamsPath(2025), []byte("{}")))
	var dirty *repo.DirtyError
	_, err := runBooksParams(t, r, "2025")
	require.ErrorAs(t, err, &dirty)

	// a file that does not decode is kept unless --replace
	s, _, _ := testStreams("")
	require.NoError(t, r.WriteFile(books.ParamsPath(2025), []byte("{broken")))
	require.NoError(t, commitBooks(context.Background(), r, s, "broken params", ""))
	_, err = runBooksParams(t, r, "2025")
	assert.ErrorContains(t, err, "inputs/params/2025.json cannot be read (")
	assert.ErrorContains(t, err, "): add --replace to write these figures")
	_, err = runBooksParams(t, r, "2025", "--replace")
	require.NoError(t, err)
	assert.Equal(t, "4666.00", readParams(t, r, 2025).MinimumWage.StringFixed(2))
}

func TestBooksParams_ReplaceInClosedMonth(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	out, err := runBooksParams(t, r, "2026", "--replace")
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS 2026-09: closed with")
	assert.Contains(t, out, "aga books period amend 2026-09", "the closed month's DRA changed with the figures")
}

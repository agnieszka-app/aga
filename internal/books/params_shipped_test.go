package books

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// go test ./internal/books -run TestShippedParamsGolden -update regenerates
// testdata/shipped-params-<year>.json; review the diff
func TestShippedParamsGolden(t *testing.T) {
	years := ShippedWagesYears()
	require.NotEmpty(t, years)
	for _, y := range years {
		t.Run(fmt.Sprint(y), func(t *testing.T) {
			w, ok := ShippedWages(y)
			require.True(t, ok)
			p, err := NewParams(y, w)
			require.NoError(t, err)
			assert.Empty(t, p.Validate())
			data, err := MarshalDocument(p)
			require.NoError(t, err)

			golden := filepath.Join("testdata", fmt.Sprintf("shipped-params-%d.json", y))
			if *update {
				require.NoError(t, os.WriteFile(golden, data, 0o644))
			}
			want, err := os.ReadFile(golden)
			require.NoError(t, err, "run with -update to create it")
			assert.Equal(t, string(want), string(data))

			decoded, err := Decode[Params](data)
			require.NoError(t, err, "books load what aga writes")
			assert.Equal(t, y, decoded.Year)
		})
	}
}

func TestShippedWages(t *testing.T) {
	years := ShippedWagesYears()
	assert.IsIncreasing(t, years)
	assert.Contains(t, years, 2026)

	w, ok := ShippedWages(2026)
	require.True(t, ok)
	assert.Equal(t, "9228.64", w.Q4AverageWagePrevYear.StringFixed(2), "the GUS notice of 22 January 2026")
	_, ok = ShippedWages(1999)
	assert.False(t, ok)
}

func TestNewParams(t *testing.T) {
	w := Wages{money("4950.00"), money("10000.00"), money("9700.00")}
	p, err := NewParams(2027, w)
	require.NoError(t, err, "a year aga has no wages for still gets the statutory figures")
	assert.Empty(t, p.Validate())
	assert.Equal(t, 2027, p.Year)
	assert.Equal(t, "4950.00", p.MinimumWage.StringFixed(2))
	assert.Equal(t, "120000.00", p.SmallPlusRevenueLimit.StringFixed(2), "the statutory Mały ZUS Plus limit")

	*p.Health.Brackets[0].UpTo = money("1")
	again, err := NewParams(2027, w)
	require.NoError(t, err)
	assert.Equal(t, "60000.00", again.Health.Brackets[0].UpTo.StringFixed(2), "the statutory brackets are not shared")

	_, err = NewParams(2021, w)
	assert.EqualError(t, err, "aga knows the ZUS figures from 2022 on: write inputs/params/2021.json yourself and run books replay")
	assert.Equal(t, 2022, FirstParamsYear())
}

func TestStatutoryFor(t *testing.T) {
	entries := []statutoryFigures{{from: 2022, smallPlusLimit: money("120000.00")}, {from: 2028, smallPlusLimit: money("130000.00")}}
	for _, tc := range []struct {
		year int
		want string
	}{{2022, "120000.00"}, {2027, "120000.00"}, {2028, "130000.00"}, {2031, "130000.00"}} {
		s, ok := statutoryFor(tc.year, entries)
		require.True(t, ok, "%d", tc.year)
		assert.Equal(t, tc.want, s.smallPlusLimit.StringFixed(2), "%d takes the latest entry starting in it or before", tc.year)
	}
	_, ok := statutoryFor(2021, entries)
	assert.False(t, ok, "nothing before the first entry")
}

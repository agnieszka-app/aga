package books

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eurAutumn2026 covers 2026-09-15..2026-11-20 with business-day rates; there is
// no table on weekends or on 2026-11-11 (Independence Day, a Wednesday)
func eurAutumn2026() FXRates {
	f := FXRates{Schema: SchemaFXRates, Source: "nbp", Currency: "EUR",
		Covered: Period{From: mustDate("2026-09-15"), To: mustDate("2026-11-20")}}
	n := 180
	for day := f.Covered.From; !day.After(f.Covered.To); day = day.AddDays(1) {
		wd := day.Time().Weekday()
		if wd == 0 || wd == 6 || day.String() == "2026-11-11" {
			continue
		}
		n++
		rate := NewRate(dec("4.2000").Add(dec("0.0001").Mul(dec(day.Time().Format("2")))))
		f.Rates = append(f.Rates, FXRate{Table: tableNo(n), EffectiveDate: day, Rate: rate})
	}
	return f
}

func tableNo(n int) string { return strconv.Itoa(n) + "/A/NBP/2026" }

func TestSelectRate(t *testing.T) {
	fetches := []FXRates{eurAutumn2026()}

	tests := []struct {
		name string
		ref  string
		want string
	}{
		{"Wednesday uses Tuesday", "2026-09-30", "2026-09-29"},
		{"Monday uses Friday", "2026-10-05", "2026-10-02"},
		{"day after a holiday skips it", "2026-11-12", "2026-11-10"},
		{"Sunday uses Friday", "2026-10-04", "2026-10-02"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rate, prob := SelectRate(fetches, "EUR", mustDate(tt.ref))
			require.Nil(t, prob)
			assert.Equal(t, tt.want, rate.EffectiveDate.String())
		})
	}
}

func TestSelectRate_Problems(t *testing.T) {
	autumn := eurAutumn2026()

	t.Run("no fetch for the currency", func(t *testing.T) {
		_, prob := SelectRate([]FXRates{autumn}, "USD", mustDate("2026-09-30"))
		require.NotNil(t, prob)
		assert.Equal(t, "fx_missing", prob.Kind)
		assert.Equal(t, "not fetched yet (run: aga books fx-fetch)", prob.Message)
	})

	t.Run("a day between the stored rate and the date is not covered", func(t *testing.T) {
		part, ok := UsedPart(autumn, mustDate("2026-09-29"))
		require.True(t, ok)
		_, prob := SelectRate([]FXRates{part}, "EUR", mustDate("2026-09-30"))
		require.NotNil(t, prob, "the 28th's rate must not be used when the 29th was never fetched")
		assert.Equal(t, "fx_missing", prob.Kind)
	})

	t.Run("fetch ends before the window does", func(t *testing.T) {
		short := autumn
		short.Covered.To = mustDate("2026-09-25")
		_, prob := SelectRate([]FXRates{short}, "EUR", mustDate("2026-09-30"))
		require.NotNil(t, prob, "a rate from the 25th must not be used silently when the 29th was never fetched")
		assert.Equal(t, "fx_missing", prob.Kind)
	})

	t.Run("two fetches together cover the window", func(t *testing.T) {
		first, second := autumn, autumn
		first.Covered = Period{From: mustDate("2026-09-15"), To: mustDate("2026-09-24")}
		second.Covered = Period{From: mustDate("2026-09-25"), To: mustDate("2026-09-30")}
		rate, prob := SelectRate([]FXRates{first, second}, "EUR", mustDate("2026-09-30"))
		require.Nil(t, prob)
		assert.Equal(t, "2026-09-29", rate.EffectiveDate.String())
	})

	t.Run("covered but no table in the window", func(t *testing.T) {
		empty := FXRates{Currency: "EUR", Covered: Period{From: mustDate("2026-09-01"), To: mustDate("2026-09-30")}}
		_, prob := SelectRate([]FXRates{empty}, "EUR", mustDate("2026-09-30"))
		require.NotNil(t, prob)
		assert.Contains(t, prob.Message, "NBP published no rate")
	})

	t.Run("conflicting rates", func(t *testing.T) {
		other := autumn
		other.Rates = append([]FXRate(nil), autumn.Rates...)
		for i := range other.Rates {
			if other.Rates[i].EffectiveDate.String() == "2026-09-29" {
				other.Rates[i].Rate = NewRate(dec("9.9999"))
			}
		}
		_, prob := SelectRate([]FXRates{autumn, other}, "EUR", mustDate("2026-09-30"))
		require.NotNil(t, prob)
		assert.Equal(t, "fx_conflict", prob.Kind)
	})
}

func TestUsedPart(t *testing.T) {
	autumn := eurAutumn2026()

	tests := []struct {
		name       string
		ref        string
		from, rate string
		settles    []string
		needsMore  string
	}{
		{"Wednesday keeps Tuesday's rate alone", "2026-09-30", "2026-09-29", "2026-09-29", nil, "2026-10-01"},
		{"Monday keeps Friday's and the weekend", "2026-10-05", "2026-10-02", "2026-10-02", []string{"2026-10-03", "2026-10-04"}, "2026-10-06"},
		{"the day after a holiday keeps the holiday", "2026-11-12", "2026-11-10", "2026-11-10", []string{"2026-11-11"}, "2026-11-13"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			part, ok := UsedPart(autumn, mustDate(tt.ref))
			require.True(t, ok)
			assert.Empty(t, part.Validate())
			assert.Equal(t, tt.from, part.Covered.From.String())
			assert.Equal(t, mustDate(tt.ref).AddDays(-1).String(), part.Covered.To.String())
			require.Len(t, part.Rates, 1, "only the rate used is kept")
			assert.Equal(t, tt.rate, part.Rates[0].EffectiveDate.String())

			stored := []FXRates{part}
			for _, ref := range append([]string{tt.ref}, tt.settles...) {
				rate, prob := SelectRate(stored, "EUR", mustDate(ref))
				require.Nil(t, prob, ref)
				assert.Equal(t, tt.rate, rate.EffectiveDate.String(), ref)
				assert.True(t, RateSettled(stored, "EUR", mustDate(ref)), ref)
			}
			assert.False(t, RateSettled(stored, "EUR", mustDate(tt.needsMore)), "a later date needs its own fetch")
		})
	}

	t.Run("a window without a table keeps the window, empty", func(t *testing.T) {
		empty := FXRates{Schema: SchemaFXRates, Source: "nbp", Currency: "EUR",
			Covered: Period{From: mustDate("2026-09-01"), To: mustDate("2026-09-30")}, Rates: []FXRate{}}
		part, ok := UsedPart(empty, mustDate("2026-09-30"))
		require.True(t, ok)
		assert.Equal(t, ReferenceWindow(mustDate("2026-09-30")), part.Covered)
		assert.Empty(t, part.Rates)
		assert.True(t, RateSettled([]FXRates{part}, "EUR", mustDate("2026-09-30")))
		_, prob := SelectRate([]FXRates{part}, "EUR", mustDate("2026-09-30"))
		require.NotNil(t, prob)
		assert.Contains(t, prob.Message, "NBP published no rate")
	})

	t.Run("a fetch short of the window gives nothing", func(t *testing.T) {
		short := autumn
		short.Covered.From = mustDate("2026-09-25")
		_, ok := UsedPart(short, mustDate("2026-09-30"))
		assert.False(t, ok)
	})

	t.Run("books fetched whole windows before keep their rates", func(t *testing.T) {
		rate, prob := SelectRate([]FXRates{autumn}, "EUR", mustDate("2026-10-05"))
		require.Nil(t, prob)
		assert.Equal(t, "2026-10-02", rate.EffectiveDate.String())
		assert.True(t, RateSettled([]FXRates{autumn}, "EUR", mustDate("2026-10-05")))
	})
}

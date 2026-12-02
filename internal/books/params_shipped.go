package books

import (
	"sort"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// Wages are the three yearly figures the ZUS contributions follow; everything
// else in params/v1 is set by law
type Wages struct {
	MinimumWage           Money
	ForecastAverageWage   Money
	Q4AverageWagePrevYear Money
}

// shippedWages are the wages aga knows; each row names its sources: the
// minimum wage regulation (Dziennik Ustaw), the budget act's forecast average
// wage, and the Prezes GUS notice of the Q4 average wage in the enterprise
// sector including profit payouts (art. 5 pkt 31 ustawy o świadczeniach),
// published around 20 January of the year
var shippedWages = map[int]Wages{
	// rozporządzenie RM z 12 września 2024 r. (Dz.U. 2024 poz. 1362); ustawa
	// budżetowa na 2025 r.; obwieszczenie Prezesa GUS z 22 stycznia 2025 r.
	// (M.P. 2025 poz. 84)
	2025: {money("4666.00"), money("8673.00"), money("8549.18")},
	// rozporządzenie RM z 11 września 2025 r. (Dz.U. 2025 poz. 1242); ustawa
	// budżetowa na 2026 r. (annual cap 282 600 zł = 30 × 9420); obwieszczenie
	// Prezesa GUS z 22 stycznia 2026 r.
	2026: {money("4806.00"), money("9420.00"), money("9228.64")},
}

// statutoryFigures are the figures set by law, from a year on
type statutoryFigures struct {
	from           int
	rates          SocialRates
	bases          SocialBases
	health         HealthParams
	smallPlusLimit Money
}

// statutory lists the figures set by law by their first year; a year takes the
// latest entry starting in it or before. When the law changes, add an entry
// from the change's first year naming its act, copy the unchanged figures from
// the entry before, and add that year's golden (go test ./internal/books -run
// TestShippedParamsGolden -update): only the changed figures may differ from
// the year before, and the goldens of earlier years must not change
var statutory = []statutoryFigures{
	{
		// Polski Ład introduced the ryczałt health brackets
		from: 2022,
		// ustawa o systemie ubezpieczeń społecznych art. 22 (pension, disability,
		// sickness); the accident rate of payers with at most 9 insured; Fundusz
		// Pracy with the Fundusz Solidarnościowy
		rates: SocialRates{Pension: frac("0.1952"), Disability: frac("0.08"), Sickness: frac("0.0245"),
			Accident: frac("0.0167"), LabourFund: frac("0.0245")},
		// 60% of the forecast average wage (art. 18 ust. 8), 30% of the minimum
		// wage for preferencyjny ZUS (art. 18a)
		bases: SocialBases{Full: frac("0.6"), Preferential: frac("0.3")},
		// 9% (art. 79 ust. 1 ustawy o świadczeniach) of 60% / 100% / 180% of the
		// Q4 average wage by yearly revenue (art. 81 ust. 2)
		health: HealthParams{Rate: frac("0.09"), Brackets: []HealthBracket{
			{UpTo: moneyPtr("60000.00"), BaseFraction: frac("0.6")},
			{UpTo: moneyPtr("300000.00"), BaseFraction: frac("1")},
			{BaseFraction: frac("1.8")},
		}},
		// the highest revenue of the year before that allows Mały ZUS Plus
		smallPlusLimit: money("120000.00"),
	},
}

// ShippedWages returns aga's wages for year
func ShippedWages(year int) (Wages, bool) {
	w, ok := shippedWages[year]
	return w, ok
}

// ShippedWagesYears lists the years aga knows the wages of, ascending
func ShippedWagesYears() []int {
	years := make([]int, 0, len(shippedWages))
	for y := range shippedWages {
		years = append(years, y)
	}
	sort.Ints(years)
	return years
}

// FirstParamsYear is the first year the statutory figures hold for
func FirstParamsYear() int { return statutory[0].from }

// NewParams builds year's params/v1 from the wages and the statutory
// figures in force that year; years before FirstParamsYear are refused
func NewParams(year int, w Wages) (Params, error) {
	s, ok := statutoryFor(year, statutory)
	if !ok {
		return Params{}, i18n.Errorf("aga knows the ZUS figures from %d on: write %s yourself and run books replay", FirstParamsYear(), ParamsPath(year))
	}
	limit := s.smallPlusLimit
	brackets := make([]HealthBracket, len(s.health.Brackets))
	for i, b := range s.health.Brackets {
		if b.UpTo != nil {
			upTo := *b.UpTo
			b.UpTo = &upTo
		}
		brackets[i] = b
	}
	return Params{
		Schema:                SchemaParams,
		Year:                  year,
		MinimumWage:           w.MinimumWage,
		ForecastAverageWage:   w.ForecastAverageWage,
		Q4AverageWagePrevYear: w.Q4AverageWagePrevYear,
		SocialRates:           s.rates,
		SocialBases:           s.bases,
		Health:                HealthParams{Rate: s.health.Rate, Brackets: brackets},
		SmallPlusRevenueLimit: &limit,
	}, nil
}

// missingParams is the problem message of a year without parameters: books
// params writes them from FirstParamsYear on
func missingParams(year int) i18n.Msg {
	if year < FirstParamsYear() {
		return i18n.M("no parameters for %d (add %s)", year, ParamsPath(year))
	}
	return i18n.M("no parameters for %d (aga books params %d)", year, year)
}

// statutoryFor picks the entry for year: the latest one starting in it or
// before
func statutoryFor(year int, entries []statutoryFigures) (statutoryFigures, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].from <= year {
			return entries[i], true
		}
	}
	return statutoryFigures{}, false
}

func money(s string) Money { return NewMoney(decimal.RequireFromString(s)) }

func moneyPtr(s string) *Money {
	m := money(s)
	return &m
}

func frac(s string) Fraction { return NewFraction(decimal.RequireFromString(s)) }

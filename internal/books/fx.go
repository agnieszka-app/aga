package books

import "github.com/agnieszka-app/aga/internal/i18n"

// FXWindowDays is how far back from a reference date aga looks for a rate.
// NBP publishes on business days, so even the longest holiday gap leaves a
// rate inside this window.
const FXWindowDays = 10

// ReferenceWindow returns the dates a rate for ref may come from: the
// FXWindowDays days before ref, ref itself excluded
func ReferenceWindow(ref Date) Period {
	return Period{From: ref.AddDays(-FXWindowDays), To: ref.AddDays(-1)}
}

// SelectRate returns the rate for currency to use at reference date ref: the
// latest rate published strictly before ref (art. 11a ustawy o PIT, art. 31a
// ustawy o VAT). Every day from that rate up to the day before ref must be
// covered by a stored fetch, so a missing fetch is never mistaken for a day
// without a table.
func SelectRate(fetches []FXRates, currency string, ref Date) (FXRate, *Problem) {
	subject := i18n.M("%s rate for %s", currency, ref)
	missing := func(msg i18n.Msg) (FXRate, *Problem) {
		p := newProblem(KindFXMissing, subject, "", msg)
		return FXRate{}, &p
	}

	onDay, settled := lookBack(fetches, currency, ref)
	switch {
	case !settled:
		return missing(i18n.M("not fetched yet (run: aga books fx-fetch)"))
	case len(onDay) == 0:
		window := ReferenceWindow(ref)
		return missing(i18n.M("NBP published no rate between %s and %s", window.From, window.To))
	}
	for _, r := range onDay[1:] {
		if !r.Rate.Equal(onDay[0].Rate.Decimal) {
			p := newProblem(KindFXConflict, subject, "",
				i18n.M("stored fetches disagree on the rate of %s (%s vs %s)", r.EffectiveDate, onDay[0].Rate.Text(), r.Rate.Text()))
			return FXRate{}, &p
		}
	}
	return onDay[0], nil
}

// RateSettled reports whether the stored fetches settle the rate for ref: they
// hold the latest rate before it with every later day covered, or they cover
// the whole reference window and NBP published nothing in it
func RateSettled(fetches []FXRates, currency string, ref Date) bool {
	_, settled := lookBack(fetches, currency, ref)
	return settled
}

// lookBack walks back from the day before ref through the reference window and
// returns the stored rates of the first day that has any. settled is false
// when it meets a day no stored fetch covers before finding one.
func lookBack(fetches []FXRates, currency string, ref Date) (onDay []FXRate, settled bool) {
	var relevant []FXRates
	for _, f := range fetches {
		if f.Currency == currency {
			relevant = append(relevant, f)
		}
	}
	window := ReferenceWindow(ref)
	for day := window.To; !day.Before(window.From); day = day.AddDays(-1) {
		for _, f := range relevant {
			// a rate counts only inside the range its fetch covered
			if !covered([]FXRates{f}, day) {
				continue
			}
			for _, r := range f.Rates {
				if r.EffectiveDate.String() == day.String() {
					onDay = append(onDay, r)
				}
			}
		}
		if len(onDay) > 0 {
			return onDay, true
		}
		if !covered(relevant, day) {
			return nil, false
		}
	}
	return nil, true
}

func covered(fetches []FXRates, day Date) bool {
	for _, f := range fetches {
		if !day.Before(f.Covered.From) && !day.After(f.Covered.To) {
			return true
		}
	}
	return false
}

// UsedPart returns what of fetch the books keep for reference date ref: the
// latest rate before ref, covering the days from it up to the day before ref,
// which had no table; with no rate in the reference window, the window itself
// and no rate. ok is false when fetch does not cover the reference window.
func UsedPart(fetch FXRates, ref Date) (part FXRates, ok bool) {
	window := ReferenceWindow(ref)
	if window.From.Before(fetch.Covered.From) || window.To.After(fetch.Covered.To) {
		return FXRates{}, false
	}
	part = FXRates{Schema: fetch.Schema, Source: fetch.Source, Currency: fetch.Currency, Covered: window, Rates: []FXRate{}}
	var latest *FXRate
	for i, r := range fetch.Rates {
		if r.EffectiveDate.Before(window.From) || r.EffectiveDate.After(window.To) {
			continue
		}
		if latest == nil || r.EffectiveDate.After(latest.EffectiveDate) {
			latest = &fetch.Rates[i]
		}
	}
	if latest != nil {
		part.Covered.From = latest.EffectiveDate
		part.Rates = []FXRate{*latest}
	}
	return part, true
}

package books

import (
	"encoding/json"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// PPE statuses
const (
	PITOK = "ok"
	// PITUnavailable means the month has a negative revenue at one of several
	// rates, and aga does not split deductions over it
	PITUnavailable = "unavailable"
)

// PITMonth is the ryczałt advance (PPE) for one month
type PITMonth struct {
	Period Month `json:"period"`
	// Status is PITOK or PITUnavailable; empty in snapshots closed before it
	// was recorded
	Status string `json:"status,omitempty"`
	// Rate is the month's ryczałt rate when it has one (or no revenue: the
	// settings rate); a month with several rates has none, see ByRate
	Rate       Fraction `json:"rate,omitzero"`
	Revenue    Money    `json:"revenue"`
	SocialPaid Money    `json:"social_paid"`
	// HealthPaid is the whole health contribution paid in the month; absent
	// in snapshots closed before it was recorded
	HealthPaid     *Money   `json:"health_paid,omitempty"`
	HealthPaidHalf Money    `json:"health_paid_half"`
	CarryIn        Money    `json:"carry_in"`
	Base           WholePLN `json:"base"`
	Tax            WholePLN `json:"tax"`
	CarryOut       Money    `json:"carry_out"`
	Due            Date     `json:"due"`
	// ByRate is the PPE per ryczałt rate, highest rate first: the deductions
	// applied at each rate, its base and its tax before rounding; absent in
	// snapshots closed before it was recorded
	ByRate []PITRate `json:"by_rate,omitempty"`
}

// PITRate is the PPE at one ryczałt rate: its revenue, the deductions
// applied to it, its base rounded to whole złoty and base × rate unrounded
type PITRate struct {
	Rate    Fraction `json:"rate"`
	Revenue Money    `json:"revenue"`
	CarryIn Money    `json:"carry_in"`
	Social  Money    `json:"social"`
	Health  Money    `json:"health"`
	Base    WholePLN `json:"base"`
	Tax     ExactPLN `json:"tax"`
}

// ExactPLN is an amount that may have more than two decimal places, such as
// a whole base times 8.5%; written with two places when it has no more
type ExactPLN struct{ decimal.Decimal }

// String writes the amount with two decimal places, or more when it has them
func (e ExactPLN) String() string {
	if e.Equal(e.Round(2)) {
		return e.StringFixed(2)
	}
	return e.Decimal.String()
}

func (e ExactPLN) MarshalJSON() ([]byte, error) { return json.Marshal(e.String()) }

func (e *ExactPLN) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return err
	}
	e.Decimal = d
	return nil
}

// PIT computes the ryczałt advance for month m. Revenue is the register (so
// closed months keep their filed amounts, and correction entries count in the
// month they are entered in). Social contributions and half of the health
// contribution are deducted in the month they were paid (art. 11 ust. 1 and
// 1a ustawy o zryczałtowanym podatku); deductions larger than revenue carry
// over to the next months of the same year. With revenue at several rates the
// deductions are split in the ratio of the month's revenue per rate (art. 11
// ust. 3, applied to the month as iFirma and inFakt do).
func (l *Ledger) PIT(m Month) PITMonth {
	// the carry runs from January, or from the books start with the carry
	// brought in from the bookkeeping kept before
	first := NewMonth(m.Year(), 1)
	carry := decimal.Zero
	if l.Opening != nil && l.Opening.Start.Year() == m.Year() {
		first = l.Opening.Start
		carry = l.Opening.PITCarry.Decimal
	}
	// a closed month's carry is the filed one
	for _, c := range l.Closed {
		if c.PIT != nil && c.Month.Before(m) && !c.Month.Before(first) {
			first, carry = c.Month.Next(), c.PIT.CarryOut.Decimal
		}
	}
	var result PITMonth
	for month := first; !m.Before(month); month = month.Next() {
		result = l.pitMonth(month, carry)
		carry = result.CarryOut.Decimal
	}
	return result
}

// monthRevenue returns the month's register revenue per rate, rates whose
// lines sum to zero left out, highest rate first
func (l *Ledger) monthRevenue(m Month) []RateAmount {
	sums := map[string]*RateAmount{}
	var order []*RateAmount
	for _, e := range l.Register[m.Year()] {
		if e.RevenueDate.Month() != m {
			continue
		}
		for _, p := range e.Parts() {
			key := p.Rate.String()
			ra, ok := sums[key]
			if !ok {
				ra = &RateAmount{Rate: p.Rate, Amount: NewMoney(decimal.Zero)}
				sums[key] = ra
				order = append(order, ra)
			}
			ra.Amount = NewMoney(ra.Amount.Add(p.Amount.Decimal))
		}
	}
	var out []RateAmount
	for _, ra := range order {
		if !ra.Amount.IsZero() {
			out = append(out, *ra)
		}
	}
	sortRates(out)
	return out
}

// rateDeficit returns the first rate with a negative revenue in month m when
// the year's books have more than one rate: carrying it with the deductions
// would later take it off revenue at another rate. A year with one rate keeps
// carrying a negative month.
func (l *Ledger) rateDeficit(m Month, revenue []RateAmount) (RateAmount, bool) {
	if len(revenue) < 2 && l.yearRates(m.Year()) < 2 {
		return RateAmount{}, false
	}
	for _, r := range revenue {
		if r.Amount.IsNegative() {
			return r, true
		}
	}
	return RateAmount{}, false
}

// yearRates counts the ryczałt rates with revenue in the register of year
func (l *Ledger) yearRates(year int) int {
	rates := map[string]bool{}
	for _, e := range l.Register[year] {
		for _, p := range e.Parts() {
			if !p.Amount.IsZero() {
				rates[p.Rate.String()] = true
			}
		}
	}
	return len(rates)
}

func (l *Ledger) pitMonth(m Month, carryIn decimal.Decimal) PITMonth {
	social, health := decimal.Zero, decimal.Zero
	for _, z := range l.ZUS {
		if z.Date.Month() == m && !z.Credit { // a credit pays nothing
			social = social.Add(z.Social.Decimal)
			health = health.Add(z.Health.Decimal)
		}
	}
	healthHalf := RoundGrosze(health.Div(decimal.NewFromInt(2)))
	healthPaid := NewMoney(health)

	byRate := l.monthRevenue(m)
	revenue := decimal.Zero
	for _, r := range byRate {
		revenue = revenue.Add(r.Amount.Decimal)
	}
	p := PITMonth{
		Period:         m,
		Status:         PITOK,
		Revenue:        NewMoney(revenue),
		SocialPaid:     NewMoney(social),
		HealthPaid:     &healthPaid,
		HealthPaidHalf: NewMoney(healthHalf),
		CarryIn:        NewMoney(carryIn),
		Due:            m.Next().Day(20),
	}

	if _, ok := l.rateDeficit(m, byRate); ok {
		// a revenue reduction at one rate has no settled treatment: nothing
		// is applied, the deductions wait for a later month, and the loss
		// stays in the register at its rate
		p.Status = PITUnavailable
		p.Base, p.Tax = NewWholePLN(decimal.Zero), NewWholePLN(decimal.Zero)
		p.CarryOut = NewMoney(carryIn.Add(social).Add(healthHalf))
		for _, r := range byRate {
			zero := NewMoney(decimal.Zero)
			p.ByRate = append(p.ByRate, PITRate{Rate: r.Rate, Revenue: r.Amount, CarryIn: zero, Social: zero, Health: zero})
		}
		return p
	}

	if len(byRate) < 2 {
		// one rate, or no revenue: deductions come off the month's revenue,
		// and what is left of them (a negative month included) is carried
		rate := Fraction{}
		if len(byRate) == 1 {
			rate = byRate[0].Rate
		} else if l.Settings != nil {
			rate = l.Settings.RyczaltRate
		}
		base := revenue.Sub(social).Sub(healthHalf).Sub(carryIn)
		carryOut := decimal.Zero
		if base.IsNegative() {
			carryOut = base.Neg()
			base = decimal.Zero
		}
		wholeBase := RoundWholePLN(base)
		applied := decimal.Max(decimal.Min(carryIn.Add(social).Add(healthHalf), revenue), decimal.Zero)
		c, s, h := splitApplied(applied, carryIn, social)
		p.Rate = rate
		p.Base = NewWholePLN(wholeBase)
		p.Tax = NewWholePLN(wholeBase.Mul(rate.Decimal))
		p.CarryOut = NewMoney(carryOut)
		p.ByRate = []PITRate{{Rate: rate, Revenue: NewMoney(revenue), CarryIn: NewMoney(c), Social: NewMoney(s), Health: NewMoney(h),
			Base: p.Base, Tax: ExactPLN{wholeBase.Mul(rate.Decimal)}}}
		return p
	}

	available := carryIn.Add(social).Add(healthHalf)

	applied := decimal.Min(available, revenue)
	p.CarryOut = NewMoney(available.Sub(applied))
	ac, as, ah := splitApplied(applied, carryIn, social)
	carries := splitByWeights(NewMoney(ac), byRate)
	socials := splitByWeights(NewMoney(as), byRate)
	healths := splitByWeights(NewMoney(ah), byRate)
	keepWithinRevenue(byRate, carries, socials, healths)

	base, tax := decimal.Zero, decimal.Zero
	for i, r := range byRate {
		deducted := carries[i].Amount.Add(socials[i].Amount.Decimal).Add(healths[i].Amount.Decimal)
		b := RoundWholePLN(r.Amount.Sub(deducted))
		t := b.Mul(r.Rate.Decimal)
		base, tax = base.Add(b), tax.Add(t)
		p.ByRate = append(p.ByRate, PITRate{Rate: r.Rate, Revenue: r.Amount, CarryIn: carries[i].Amount, Social: socials[i].Amount,
			Health: healths[i].Amount, Base: NewWholePLN(b), Tax: ExactPLN{t}})
	}
	p.Base = NewWholePLN(base)
	p.Tax = NewWholePLN(tax)
	return p
}

// splitApplied tells which deductions an applied amount is made of: the
// carry first, then social contributions, then health
func splitApplied(applied, carry, social decimal.Decimal) (c, s, h decimal.Decimal) {
	c = decimal.Min(carry, applied)
	s = decimal.Min(social, applied.Sub(c))
	return c, s, applied.Sub(c).Sub(s)
}

// keepWithinRevenue moves grosze of deductions from a rate where rounding made
// them exceed its revenue to a rate with room, so no base is negative and every
// deduction keeps its total
func keepWithinRevenue(revenue []RateAmount, columns ...[]RateAmount) {
	deducted := func(i int) decimal.Decimal {
		d := decimal.Zero
		for _, col := range columns {
			d = d.Add(col[i].Amount.Decimal)
		}
		return d
	}
	for i := range revenue {
		excess := deducted(i).Sub(revenue[i].Amount.Decimal)
		for _, col := range columns {
			for k := range revenue {
				if !excess.IsPositive() {
					break
				}
				room := revenue[k].Amount.Sub(deducted(k))
				move := decimal.Min(excess, room, col[i].Amount.Decimal)
				if k == i || !move.IsPositive() {
					continue
				}
				col[i].Amount = NewMoney(col[i].Amount.Sub(move))
				col[k].Amount = NewMoney(col[k].Amount.Add(move))
				excess = excess.Sub(move)
			}
		}
	}
}

// checkRateRevenue reports every open month whose PPE is unavailable
func (l *Ledger) checkRateRevenue() {
	for _, m := range l.Open {
		if r, ok := l.rateDeficit(m, l.monthRevenue(m)); ok {
			l.problem(KindNegativeRateRevenue, i18n.M("PPE %s", m), m.String(),
				i18n.M("the revenue at %s%% is %s in a year with several ryczałt rates; aga does not split deductions over a negative revenue, so the PPE is unavailable and %s cannot close; ask your accountant how to book it",
					r.Rate.Shift(2).String(), r.Amount.StringFixed(2), m))
		}
	}
}

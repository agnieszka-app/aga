package books

import (
	"sort"

	"github.com/shopspring/decimal"
)

// rateNets returns the invoice net per ryczałt rate in the invoice currency,
// highest rate first; each item's net is quantity × net price rounded to
// cents, as validateTotals computes it
func rateNets(inv SaleInvoice, rates []ItemRate) []RateAmount {
	byRate := map[string]*RateAmount{}
	var out []*RateAmount
	for i, item := range inv.Items {
		r := rates[i].Rate
		key := r.String()
		ra, ok := byRate[key]
		if !ok {
			ra = &RateAmount{Rate: r, Amount: NewMoney(decimal.Zero)}
			byRate[key] = ra
			out = append(out, ra)
		}
		ra.Amount = NewMoney(ra.Amount.Add(RoundGrosze(item.Quantity.Mul(item.NetPrice.Decimal))))
	}
	parts := make([]RateAmount, len(out))
	for i, ra := range out {
		parts[i] = *ra
	}
	sortRates(parts)
	return parts
}

// sortRates orders parts highest rate first
func sortRates(parts []RateAmount) {
	sort.SliceStable(parts, func(i, j int) bool { return parts[j].Rate.LessThan(parts[i].Rate.Decimal) })
}

// convertByRate converts each rate's net at rate and reconciles the parts to
// total, the PLN amount the invoice was booked with
func convertByRate(nets []RateAmount, rate FXRate, total Money) []RateAmount {
	if len(nets) == 1 {
		return []RateAmount{{Rate: nets[0].Rate, Amount: total}}
	}
	parts := make([]RateAmount, len(nets))
	for i, n := range nets {
		parts[i] = RateAmount{Rate: n.Rate, Amount: toPLN(n.Amount, rate)}
	}
	reconcile(parts, total)
	return parts
}

// splitByWeights splits total in proportion to the weights (one per rate,
// highest rate first), rounded to grosze and reconciled to total; a negative
// total splits like its absolute value
func splitByWeights(total Money, weights []RateAmount) []RateAmount {
	if len(weights) == 1 {
		return []RateAmount{{Rate: weights[0].Rate, Amount: total}}
	}
	sum := decimal.Zero
	for _, w := range weights {
		sum = sum.Add(w.Amount.Decimal)
	}
	abs := total.Abs()
	parts := make([]RateAmount, len(weights))
	for i, w := range weights {
		share := decimal.Zero
		if !sum.IsZero() {
			share = RoundGrosze(abs.Mul(w.Amount.Decimal).Div(sum))
		}
		parts[i] = RateAmount{Rate: w.Rate, Amount: NewMoney(share)}
	}
	reconcile(parts, NewMoney(abs))
	if total.IsNegative() {
		for i := range parts {
			parts[i].Amount = NewMoney(parts[i].Amount.Neg())
		}
	}
	return parts
}

// reconcile adds what the parts lack of total to the largest part (ties: the
// higher rate, which comes first)
func reconcile(parts []RateAmount, total Money) {
	sum := decimal.Zero
	largest := 0
	for i, p := range parts {
		sum = sum.Add(p.Amount.Decimal)
		if p.Amount.Abs().GreaterThan(parts[largest].Amount.Abs()) {
			largest = i
		}
	}
	parts[largest].Amount = NewMoney(parts[largest].Amount.Add(total.Sub(sum)))
}

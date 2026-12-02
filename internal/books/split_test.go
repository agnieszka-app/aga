package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parts(list []RateAmount) []string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = p.Rate.String() + "=" + p.Amount.StringFixed(2)
	}
	return out
}

func twoRateSale(t *testing.T) (SaleInvoice, []ItemRate) {
	t.Helper()
	inv := validInvoice(t) // 4000.00 development, 2.5 × 400 consulting
	return inv, []ItemRate{{Rate: rate("0.12")}, {Rate: rate("0.085")}}
}

func TestRateNets(t *testing.T) {
	inv, rates := twoRateSale(t)
	assert.Equal(t, []string{"0.12=4000.00", "0.085=1000.00"}, parts(rateNets(inv, rates)))
	assert.Equal(t, []string{"0.12=5000.00"}, parts(rateNets(inv, []ItemRate{{Rate: rate("0.12")}, {Rate: rate("0.12")}})))
	assert.Equal(t, []string{"0.12=1000.00", "0.085=4000.00"}, parts(rateNets(inv, []ItemRate{{Rate: rate("0.085")}, {Rate: rate("0.12")}})), "highest rate first")
}

func TestConvertByRate(t *testing.T) {
	inv, rates := twoRateSale(t)
	fxRate := FXRate{Rate: NewRate(dec("4.2029"))}
	total := toPLN(inv.NetTotal, fxRate) // 21014.50
	got := convertByRate(rateNets(inv, rates), fxRate, total)
	assert.Equal(t, []string{"0.12=16811.60", "0.085=4202.90"}, parts(got))

	// parts rounded separately lack a grosz of the total: it goes to the largest part
	nets := []RateAmount{{Rate: rate("0.12"), Amount: NewMoney(dec("0.05"))}, {Rate: rate("0.085"), Amount: NewMoney(dec("0.05"))}}
	got = convertByRate(nets, FXRate{Rate: NewRate(dec("4.1"))}, NewMoney(dec("0.41")))
	assert.Equal(t, []string{"0.12=0.20", "0.085=0.21"}, parts(got), "0.205 rounds to 0.21 twice; the -0.01 remainder goes to the higher rate on a tie")

	single := convertByRate([]RateAmount{{Rate: rate("0.12"), Amount: inv.NetTotal}}, fxRate, total)
	assert.Equal(t, []string{"0.12=21014.50"}, parts(single), "one rate keeps the booked total exactly")
}

func TestSplitByWeights(t *testing.T) {
	weights := []RateAmount{{Rate: rate("0.12"), Amount: NewMoney(dec("4000.00"))}, {Rate: rate("0.085"), Amount: NewMoney(dec("1000.00"))}}
	assert.Equal(t, []string{"0.12=-6.80", "0.085=-1.70"}, parts(splitByWeights(NewMoney(dec("-8.50")), weights)))
	assert.Equal(t, []string{"0.12=6.80", "0.085=1.70"}, parts(splitByWeights(NewMoney(dec("8.50")), weights)), "sign symmetry")

	thirds := []RateAmount{{Rate: rate("0.12"), Amount: NewMoney(dec("1"))}, {Rate: rate("0.085"), Amount: NewMoney(dec("2"))}}
	got := splitByWeights(NewMoney(dec("-0.10")), thirds)
	assert.Equal(t, []string{"0.12=-0.03", "0.085=-0.07"}, parts(got), "0.033 and 0.067 round to 0.03 and 0.07")
	got = splitByWeights(NewMoney(dec("0.01")), thirds)
	assert.Equal(t, []string{"0.12=0.00", "0.085=0.01"}, parts(got))

	assert.Equal(t, []string{"0.12=-8.50"}, parts(splitByWeights(NewMoney(dec("-8.50")), weights[:1])))
}

func TestReplay_SplitsRevenueAndExchangeDifferences(t *testing.T) {
	in := testInputs(t)
	r, err := ResolveRates(in.Sales[0].Invoice, *in.Settings, RateChoice{Items: map[int]Fraction{2: rate("0.085")}}, nil)
	require.NoError(t, err)
	in.Sales[0].Rates = &r
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "2000", 1), pay("FV/2026/09/001", "2026-11-12", "3000", 2)}

	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, withoutKind(l.Problems, KindNegativeRateRevenue), "the months with only exchange losses")
	s := l.Sales[0]
	assert.Equal(t, []string{"0.12=16811.60", "0.085=4202.90"}, parts(s.PITByRate))
	require.Len(t, s.FXDifferences, 2)
	assert.Equal(t, "-3.20", s.FXDifferences[0].Difference.StringFixed(2))
	assert.Equal(t, []string{"0.12=-2.56", "0.085=-0.64"}, parts(s.FXDifferences[0].ByRate))
	assert.Equal(t, []string{"0.12=-4.56", "0.085=-1.14"}, parts(s.FXDifferences[1].ByRate), "-5.70 split 4:1")
	assert.Equal(t, "item", s.ItemRates[1].Source)

	legacy := Replay(testInputs(t), nil, nil).Sales[0]
	assert.Equal(t, []string{"0.12=21014.50"}, parts(legacy.PITByRate), "a single-rate sale is unchanged")
}

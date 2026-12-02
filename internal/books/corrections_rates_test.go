package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ratedInputs is closableInputs with a rate record putting the consulting
// item at itemTwo
func ratedInputs(t *testing.T, itemTwo string) Inputs {
	t.Helper()
	in := closableInputs(t)
	r, err := ResolveRates(in.Sales[0].Invoice, *in.Settings, RateChoice{Items: map[int]Fraction{2: rate(itemTwo)}}, nil)
	require.NoError(t, err)
	in.Sales[0].Rates = &r
	return in
}

func decideRate(in *Inputs, target string) {
	in.Corrections = append(in.Corrections, Correction{Schema: SchemaCorrection, Invoice: "FV/2026/09/001", Period: september,
		Target: target, DecidedOn: mustDate("2026-10-20"), Reason: "item 2 is rental"})
}

func TestCorrections_RateChangeWithTheSameTotalIsDetected(t *testing.T) {
	sep := closeMonth(t, Replay(ratedInputs(t, "0.12"), nil, nil), september, "c1")
	in := ratedInputs(t, "0.085")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))

	require.Len(t, l.diffs, 1)
	d := l.diffs[0]
	assert.True(t, d.sharesOnly())
	assert.True(t, d.pitDiff().total().IsZero())
	assert.Equal(t, []string{"0.12=-4202.90", "0.085=4202.90"}, parts(d.pitDiff().parts()))
	text := joinProblems(l.Problems)
	assert.Contains(t, text, "PIT 12% 21014.50 -> 16811.60, 8.5% 0.00 -> 4202.90 PLN")
	assert.Contains(t, text, "only the ryczałt rates changed; record a decision: aga books correct FV/2026/09/001 --period 2026-09 --target original")
	assert.True(t, l.SharesOnlyDifference("FV/2026/09/001", september))

	// a decision to correct it in a later month is refused
	decideRate(&in, CorrectCurrent)
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Contains(t, joinProblems(l.Problems), "only the ryczałt rates changed (PIT 12% 21014.50 -> 16811.60, 8.5% 0.00 -> 4202.90 PLN), which corrects 2026-09 itself")
	assert.Empty(t, l.currentCorrectionEntries())
	assert.Empty(t, l.korekty())
}

func TestCorrections_AmendWritesPerRateLines(t *testing.T) {
	sep := closeMonth(t, Replay(ratedInputs(t, "0.12"), nil, nil), september, "c1")
	in := ratedInputs(t, "0.085")
	decideRate(&in, CorrectOriginal)
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.NotContains(t, joinProblems(l.Problems), "unresolved")

	k := l.korekty()
	require.Len(t, k, 1)
	assert.Equal(t, []string{DeclPPE}, k[0].Declarations, "the total did not move, so the ZUS bracket cannot")
	require.Len(t, k[0].ByRate, 2)
	assert.Equal(t, "0.085", k[0].ByRate[1].Rate.String())
	assert.Equal(t, "4202.90", k[0].ByRate[1].NewPLN.StringFixed(2))

	amended, err := l.Amend(september, "korekta filed")
	require.NoError(t, err)
	line := amended.Register[len(amended.Register)-1]
	assert.Equal(t, "0.00", line.Amount.StringFixed(2))
	assert.Equal(t, []string{"0.12=-4202.90", "0.085=4202.90"}, parts(line.Parts()))
	require.Len(t, amended.PIT.ByRate, 2)
	assert.Equal(t, "4202.90", amended.PIT.ByRate[1].Revenue.StringFixed(2))

	settled := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{sep, roundTrip(t, amended)})))
	assert.Empty(t, settled.diffs, "the amend settles it")
}

func TestCorrections_SettingsRateChangeLeavesClosedLegacyMonths(t *testing.T) {
	in := startInputs(t, september)
	in.KSeF = closableInputs(t).KSeF
	in.Adjustments = []RegisterAdjustment{adjustment("2026-09-15", "FV/2026/08/003", "100.00")}
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")

	in.Settings.RyczaltRate = rate("0.085")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, l.diffs, "a legacy sale and a legacy adjustment keep their filed rate")
}

func TestAmend_RefusesAnUnavailablePPE(t *testing.T) {
	in := ratedInputs(t, "0.085")
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")

	// a hand-added adjustment takes 5000 off the 8.5% revenue of September
	cut := adjustment("2026-09-20", "KOR/1", "-5000.00")
	cut.Rate = rate("0.085")
	in.Adjustments = []RegisterAdjustment{cut}
	in.Corrections = []Correction{{Schema: SchemaCorrection, Invoice: "KOR/1", Period: september, Target: CorrectOriginal,
		DecidedOn: mustDate("2026-10-20"), Reason: "returned rental"}}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	_, err := l.Amend(september, "korekta")
	assert.ErrorContains(t, err, "2026-09: the revenue at 8.5% would be -797.10 in a year with several ryczałt rates")
}

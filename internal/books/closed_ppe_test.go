package books

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// septemberZUS is a ZUS payment made in September, deducted in its PPE
func septemberZUS(social, health string) ZUSPayment {
	return ZUSPayment{Date: mustDate("2026-09-15"), ForMonth: september, Social: NewMoney(dec(social)), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec(health))}
}

// a ZUS payment recorded late in a closed month: its deduction reaches no
// PPE until the month is amended with a korekta of its PPE
func TestClosedPPE_LateZUSPayment(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.True(t, snap.PIT.SocialPaid.IsZero())

	in.ZUS = append(in.ZUS, septemberZUS("1000.00", "400.00"))
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	found := problemsOfKind(l, KindClosedPPEDeductions)
	require.Len(t, found, 1)
	assert.Empty(t, found[0].Period, "blocks every month")
	assert.Equal(t, "2026-09", found[0].KorektaOf)
	assert.Contains(t, found[0].String(), "PPE 2026-09: ZUS paid in 2026-09 changed since it was closed: social 0.00 -> 1000.00 PLN, health 0.00 -> 400.00 PLN; the PPE's base ")
	assert.Contains(t, found[0].String(), ": take the change back (a payment recorded by mistake: aga books unpay --zus), or file the korekta of PPE for 2026-09 and record it (aga books period amend 2026-09 --reason …)")
	assert.Empty(t, problemsOfKind(l, KindClosedZUSChanged), "the DRA is the same")

	_, err := l.Close(october)
	assert.ErrorContains(t, err, "ZUS paid in 2026-09 changed since it was closed", "nothing closes until it is resolved")

	amended, err := l.Amend(september, "korekta of PPE filed")
	require.NoError(t, err)
	assert.Equal(t, 2, amended.Version)
	assert.Equal(t, "1000.00", amended.PIT.SocialPaid.StringFixed(2))
	assert.Equal(t, "200.00", amended.PIT.HealthPaidHalf.StringFixed(2))
	assert.True(t, amended.PIT.Base.LessThan(snap.PIT.Base.Decimal), "the deductions come off the base")
	for _, p := range amended.Problems {
		assert.NotEqual(t, KindClosedPPEDeductions, p.Kind, "the amended snapshot keeps no such problem")
	}
	after := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{snap, roundTrip(t, amended)})))
	assert.Empty(t, problemsOfKind(after, KindClosedPPEDeductions), "the amended snapshot matches")
}

// a ZUS payment of a closed month changed or taken out by hand, and taken
// back again
func TestClosedPPE_ChangedOrTakenOut(t *testing.T) {
	in := closableInputs(t)
	in.ZUS = append(in.ZUS, septemberZUS("1788.29", "483.95"))
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	closed := ClosedFrom([]PeriodExport{snap})
	assert.Empty(t, problemsOfKind(Replay(in, nil, closed), KindClosedPPEDeductions), "unchanged books raise nothing")

	changed := in
	changed.ZUS = []ZUSPayment{in.ZUS[0], septemberZUS("1788.29", "500.00")}
	found := problemsOfKind(Replay(changed, nil, closed), KindClosedPPEDeductions)
	require.Len(t, found, 1)
	assert.Contains(t, found[0].Message, "social 1788.29 -> 1788.29 PLN, health 483.95 -> 500.00 PLN")

	takenOut := in
	takenOut.ZUS = in.ZUS[:1]
	found = problemsOfKind(Replay(takenOut, nil, closed), KindClosedPPEDeductions)
	require.Len(t, found, 1)
	assert.Contains(t, found[0].Message, "social 1788.29 -> 0.00 PLN, health 483.95 -> 0.00 PLN")

	// taken back: nothing to amend
	l := Replay(in, nil, closed)
	assert.Empty(t, problemsOfKind(l, KindClosedPPEDeductions))
	_, err := l.Amend(september, "nothing")
	assert.ErrorContains(t, err, "has no changes to amend")
}

// a snapshot closed before the whole health was stored has its half: unchanged
// books compare clean, a change is shown in halves
func TestClosedPPE_SnapshotWithoutHealthPaid(t *testing.T) {
	in := closableInputs(t)
	in.ZUS = append(in.ZUS, septemberZUS("1788.29", "483.95"))
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	snap.PIT.HealthPaid = nil
	closed := ClosedFrom([]PeriodExport{snap})
	assert.Empty(t, problemsOfKind(Replay(in, nil, closed), KindClosedPPEDeductions))

	in.ZUS[1] = septemberZUS("1788.29", "500.00")
	found := problemsOfKind(Replay(in, nil, closed), KindClosedPPEDeductions)
	require.Len(t, found, 1)
	assert.Contains(t, found[0].Message, "half of health "+snap.PIT.HealthPaidHalf.StringFixed(2)+" -> 250.00 PLN")
}

// in the previous-year mode a social payment of last year is part of this
// year's health basis: recorded late, it moves the filed DRAs too. The PPE's
// amend clears its problem, the DRA's amend the other.
func TestClosedPPE_PreviousYearMovesTheDRA(t *testing.T) {
	jan := NewMonth(2027, time.January)
	inputs := func(mode string) Inputs {
		in := closableInputs(t)
		in.Params[2027] = in.Params[2026]
		in.HealthModes = append(healthModes(HealthCurrentYear, 2026), healthModes(mode, 2027)...)
		return in
	}
	var snap PeriodExport
	closedOf := func(in Inputs) []Closed {
		snap = closeMonth(t, Replay(in, nil, nil), september, "c1")
		closed := ClosedFrom([]PeriodExport{snap})
		filedZUS, probs := Replay(in, nil, closed).ExpectedZUS(jan)
		require.Empty(t, probs)
		return append(closed, Closed{Month: jan, ZUS: &filedZUS})
	}

	in := inputs(HealthPreviousYear)
	closed := closedOf(in)
	assert.Empty(t, Replay(in, nil, closed).Problems, "unchanged books raise nothing")

	in.ZUS = append(in.ZUS, septemberZUS("1000.00", "0"))
	l := Replay(in, nil, closed)
	require.Len(t, problemsOfKind(l, KindClosedPPEDeductions), 1)
	dra := problemsOfKind(l, KindClosedZUSChanged)
	require.Len(t, dra, 1)
	assert.Equal(t, "ZUS 2027-01", dra[0].Subject)

	amended, err := l.Amend(september, "korekta of PPE filed")
	require.NoError(t, err)
	l = Replay(in, nil, append(ClosedFrom(LatestSnapshots([]PeriodExport{snap, roundTrip(t, amended)})), closed[1]))
	assert.Empty(t, problemsOfKind(l, KindClosedPPEDeductions), "the PPE's amend clears its problem")
	assert.Len(t, problemsOfKind(l, KindClosedZUSChanged), 1, "the DRA's stays for its own amend")

	// the current-year mode: the DRA does not move
	in = inputs(HealthCurrentYear)
	closed = closedOf(in)
	in.ZUS = append(in.ZUS, septemberZUS("1000.00", "0"))
	l = Replay(in, nil, closed)
	assert.Len(t, problemsOfKind(l, KindClosedPPEDeductions), 1)
	assert.Empty(t, problemsOfKind(l, KindClosedZUSChanged))
}

// aga next shows the problem in its fix step with the amend command, once
func TestClosedPPE_Next(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	in.ZUS = append(in.ZUS, septemberZUS("1000.00", "400.00"))
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	s, ok := fixInputsStep(l.Problems, false, closedKorekty{})
	require.True(t, ok)
	n := 0
	for _, why := range s.Why {
		if strings.Contains(why, "ZUS paid in 2026-09 changed since it was closed") {
			n++
		}
	}
	assert.Equal(t, 1, n)
	assert.Contains(t, s.Commands, `aga books period amend 2026-09 --reason "korekta of PPE filed"`)
}

// the amends name their months, earliest first, one for a month whose DRA
// and PPE both need a korekta
func TestClosedZUSAmends(t *testing.T) {
	dra := func(m string) Problem { return Problem{Kind: KindClosedZUSChanged, Subject: "ZUS " + m} }
	ppe := func(kind, m string) Problem { return Problem{Kind: kind, Subject: "PPE " + m, KorektaOf: m} }

	assert.Equal(t, []string{
		`aga books period amend 2026-09 --reason "korekta of PPE filed"`,
		`aga books period amend 2026-10 --reason "DRA korekta and korekta of PPE filed"`,
		`aga books period amend 2026-11 --reason "korekta of PPE filed"`,
	}, closedZUSAmends([]Problem{
		dra("2026-10"),
		ppe(KindClosedPPECarry, "2026-11"),
		ppe(KindClosedPPEDeductions, "2026-10"),
		ppe(KindClosedPPEDeductions, "2026-09"),
		ppe(KindClosedPPECarry, "2026-09"),
	}))
	assert.Equal(t, []string{`aga books period amend 2026-09 --reason "DRA korekta filed"`},
		closedZUSAmends([]Problem{dra("2026-09"), {Kind: KindZUSUnderpaid, Subject: "ZUS 2026-10"}}))
	assert.Empty(t, closedZUSAmends([]Problem{{Kind: KindClosedVATChanged, KorektaOf: "2026-09"}}))
}

// september and october closed, with september's ZUS deducted in it and
// october's carrying what its revenue cannot take
func septemberAndOctober(t *testing.T, in Inputs) (PeriodExport, PeriodExport) {
	t.Helper()
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})), october, "c2")
	require.True(t, oct.PIT.CarryOut.IsPositive(), "october has no revenue: its deductions carry")
	return sep, oct
}

// what an invoice correction with target original that moves september's
// carry out does to closed october: once september is amended, october's
// carry in differs, and october is amended after it
func TestClosedPPE_CarryAfterAnInvoiceCorrection(t *testing.T) {
	in := closableInputs(t)
	in.ZUS = append(in.ZUS, septemberZUS("1788.29", "483.95"))
	sep, oct := septemberAndOctober(t, in)
	require.True(t, sep.PIT.CarryOut.IsZero())
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
	assert.Empty(t, problemsOfKind(l, KindClosedPPECarry), "unchanged books raise nothing")

	// the invoice was 100 EUR: september's deductions now exceed its revenue
	changeAmount(&in, "100.00")
	in.Corrections = []Correction{decide(CorrectOriginal)}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
	assert.Empty(t, problemsOfKind(l, KindClosedPPECarry), "october compares with september as filed")
	sep2, err := l.Amend(september, "korekta of PPE filed")
	require.NoError(t, err)
	require.True(t, sep2.PIT.CarryOut.IsPositive())

	l = Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{sep, roundTrip(t, sep2), oct})))
	found := problemsOfKind(l, KindClosedPPECarry)
	require.Len(t, found, 1)
	assert.Equal(t, "2026-10", found[0].KorektaOf)
	assert.Equal(t, "PPE 2026-10: the deductions carried into 2026-10 changed since it was closed: 0.00 -> "+sep2.PIT.CarryOut.StringFixed(2)+
		" PLN: file the korekta of PPE for 2026-10 and record it (aga books period amend 2026-10 --reason …)", found[0].String())
	oct2, err := l.Amend(october, "korekta of PPE filed")
	require.NoError(t, err)
	assert.True(t, oct2.PIT.CarryIn.Equal(sep2.PIT.CarryOut.Decimal))
	for _, p := range oct2.Problems {
		assert.NotEqual(t, KindClosedPPECarry, p.Kind)
	}
	l = Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{sep, roundTrip(t, sep2), oct, roundTrip(t, oct2)})))
	assert.Empty(t, problemsOfKind(l, KindClosedPPECarry))
}

// the months along the carry are amended earliest first: a later month's
// amend waits while an earlier one has a change of its deductions or an
// invoice difference, decided or not
func TestClosedPPE_AmendEarliestFirst(t *testing.T) {
	in := closableInputs(t)
	in.ZUS = append(in.ZUS, septemberZUS("1788.29", "483.95"))
	sep, oct := septemberAndOctober(t, in)
	closed := ClosedFrom([]PeriodExport{sep, oct})

	// both months' ZUS changed
	changed := in
	changed.ZUS = []ZUSPayment{{Date: mustDate("2026-10-18"), ForMonth: october, Social: NewMoney(dec("1700.00")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))},
		septemberZUS("1700.00", "483.95")}
	l := Replay(changed, nil, closed)
	require.Len(t, problemsOfKind(l, KindClosedPPEDeductions), 2)
	_, err := l.Amend(october, "korekta of PPE filed")
	assert.EqualError(t, err, "2026-09 changed too, and the deductions carry from month to month: amend 2026-09 first")
	sep2, err := l.Amend(september, "korekta of PPE filed")
	require.NoError(t, err)
	l = Replay(changed, nil, ClosedFrom(LatestSnapshots([]PeriodExport{sep, roundTrip(t, sep2), oct})))
	_, err = l.Amend(october, "korekta of PPE filed")
	require.NoError(t, err)

	// an invoice difference in september not decided yet
	undecided := in
	undecided.ZUS = []ZUSPayment{{Date: mustDate("2026-10-18"), ForMonth: october, Social: NewMoney(dec("1700.00")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))},
		in.ZUS[1]}
	changeAmount(&undecided, "100.00")
	_, err = Replay(undecided, nil, closed).Amend(october, "korekta of PPE filed")
	assert.EqualError(t, err, "2026-09 changed too, and the deductions carry from month to month: amend 2026-09 first")
}

// the carry never crosses a year: a december that carries deductions out
// leaves a closed january's carry in at zero
func TestClosedPPE_CarryStopsAtTheYear(t *testing.T) {
	in := closableInputs(t)
	in.Params[2027] = in.Params[2026]
	in.HealthModes = healthModes(HealthCurrentYear, 2026, 2027)
	dec26, jan27 := NewMonth(2026, time.December), NewMonth(2027, time.January)
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-12-15"), ForMonth: NewMonth(2026, time.November), Social: NewMoney(dec("1788.29")), Health: NewMoney(dec("483.95"))})
	l := Replay(in, nil, nil)
	decPIT, janPIT := l.PIT(dec26), l.PIT(jan27)
	require.True(t, decPIT.CarryOut.IsPositive())
	require.True(t, janPIT.CarryIn.IsZero())
	l = Replay(in, nil, []Closed{{Month: dec26, PIT: &decPIT}, {Month: jan27, PIT: &janPIT}})
	assert.Empty(t, problemsOfKind(l, KindClosedPPECarry))
}

// the books' first month takes its carry from the opening: a pit_carry
// changed after it closed has its own wording
func TestClosedPPE_OpeningCarry(t *testing.T) {
	in := closableInputs(t)
	zero := NewMoney(dec("0"))
	in.Opening = &Opening{Schema: SchemaOpening, Start: september, YTDRevenue: NewMoney(dec("50000")), PITCarry: NewMoney(dec("500.00")), YTDSocialPaid: zero}
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	assert.Equal(t, "500.00", snap.PIT.CarryIn.StringFixed(2))
	closed := ClosedFrom([]PeriodExport{snap})
	assert.Empty(t, problemsOfKind(Replay(in, nil, closed), KindClosedPPECarry), "unchanged books raise nothing")

	in.Opening.PITCarry = NewMoney(dec("600.00"))
	found := problemsOfKind(Replay(in, nil, closed), KindClosedPPECarry)
	require.Len(t, found, 1)
	assert.Equal(t, "PPE 2026-09: the deductions carried into the books (opening.pit_carry) changed since 2026-09 was closed: 500.00 -> 600.00 PLN: file the korekta of PPE for 2026-09 and record it (aga books period amend 2026-09 --reason …)", found[0].String())
}

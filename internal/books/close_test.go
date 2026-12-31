package books

import (
	"github.com/agnieszka-app/aga/internal/i18n"

	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var october = NewMonth(2026, time.October)

// closableInputs is testInputs with a KSeF number and an October ZUS payment,
// so September can close and October is open
func closableInputs(t *testing.T) Inputs {
	t.Helper()
	in := testInputs(t)
	in.KSeF = []KSeFNumber{{Invoice: "FV/2026/09/001", KSeFNumber: "K-1", RecordedOn: mustDate("2026-10-06")}}
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-10-18"), ForMonth: october, Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))}}
	return in
}

// closeMonth closes m and returns the snapshot as it would be read back from disk
func closeMonth(t *testing.T, l *Ledger, m Month, commit string) PeriodExport {
	t.Helper()
	e, err := l.Close(m)
	require.NoError(t, err)
	e.InputCommit = commit
	return roundTrip(t, e)
}

func roundTrip(t *testing.T, e PeriodExport) PeriodExport {
	t.Helper()
	b, err := MarshalExport(e)
	require.NoError(t, err)
	back, err := DecodeSnapshot(b)
	require.NoError(t, err)
	return back
}

// changeAmount sets the September invoice to a new net amount
func changeAmount(in *Inputs, net string) {
	inv := &in.Sales[0].Invoice
	inv.Items = []InvoiceItem{{Name: "Work", Quantity: NewFraction(dec("1")), Unit: "service", NetPrice: NewMoney(dec(net))}}
	inv.NetTotal = NewMoney(dec(net))
}

func decide(target string) Correction {
	return Correction{Invoice: "FV/2026/09/001", Period: september, Target: target, DecidedOn: mustDate("2026-11-03"), Reason: "parser misread the amount"}
}

func TestClose_September(t *testing.T) {
	in := closableInputs(t)
	l := Replay(in, nil, nil)

	snap := closeMonth(t, l, september, "c1")
	assert.Equal(t, StatusClosed, snap.Status)
	assert.Equal(t, 1, snap.Version)
	assert.Equal(t, "c1", snap.InputCommit)
	require.Len(t, snap.Register, 1)
	assert.Equal(t, 1, snap.Register[0].LP)

	after := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Equal(t, []string{"2026-10"}, monthStrings(after.Open))
	assert.Empty(t, after.Problems)
	assert.Empty(t, after.diffs, "nothing changed since closing")
	assert.Equal(t, []int{1}, lps(after.Register[2026]), "the frozen entry is kept")
}

func TestClose_Blockers(t *testing.T) {
	t.Run("out of order", func(t *testing.T) {
		l := Replay(closableInputs(t), nil, nil)
		_, err := l.Close(october)
		assert.ErrorIs(t, err, ErrCannotClose)
		assert.ErrorContains(t, err, "the first open month is 2026-09")
	})

	t.Run("missing rate", func(t *testing.T) {
		in := closableInputs(t)
		in.FX = nil
		_, err := Replay(in, nil, nil).Close(september)
		assert.ErrorContains(t, err, "EUR rate for 2026-09-30: not fetched yet")
	})

	t.Run("nothing to close", func(t *testing.T) {
		_, err := Replay(Inputs{Settings: closableInputs(t).Settings}, nil, nil).Close(september)
		assert.ErrorContains(t, err, "the first open month is none")
	})
}

func TestCorrection_Unresolved(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	changeAmount(&in, "4800")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	require.Len(t, l.Problems, 1)
	p := l.Problems[0]
	assert.Equal(t, "unresolved_correction", p.Kind)
	assert.Empty(t, p.Period, "blocks every later close")
	assert.Contains(t, p.Message, "PIT 21014.50 -> 20173.92 PLN")

	_, err := l.Close(october)
	assert.ErrorContains(t, err, "changed since 2026-09 was closed")
	_, err = l.Amend(september, "fix")
	assert.ErrorContains(t, err, "record a correction decision first for: FV/2026/09/001")
}

func TestCorrection_Original(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	changeAmount(&in, "4800")
	in.Corrections = []Correction{decide(CorrectOriginal)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	require.Empty(t, l.Problems)

	oct := l.Export(october)
	assert.True(t, oct.PIT.Revenue.IsZero(), "an original-month correction does not reach October's PPE")
	assert.Empty(t, oct.Register)
	require.Len(t, oct.KorektaNeeded, 1)
	k := oct.KorektaNeeded[0]
	assert.Equal(t, september, k.Period)
	assert.Equal(t, []string{DeclPPE, DeclJPK, DeclVATUE}, k.Declarations)
	assert.Equal(t, "21014.50", k.OldPLN.StringFixed(2))
	assert.Equal(t, "20173.92", k.NewPLN.StringFixed(2))

	v2, err := l.Amend(september, "amount misread")
	require.NoError(t, err)
	v2 = roundTrip(t, v2)
	assert.Equal(t, 2, v2.Version)
	assert.Equal(t, "amount misread", v2.AmendReason)
	require.Len(t, v2.Register, 2)
	line := v2.Register[1]
	assert.Equal(t, 2, line.LP)
	assert.Equal(t, "-840.58", line.Amount.StringFixed(2))
	assert.Equal(t, "2026-11-03", line.EntryDate.String())
	require.NotNil(t, line.CorrectsPeriod)
	assert.Equal(t, september, *line.CorrectsPeriod)
	assert.Equal(t, "20173.92", v2.PIT.Revenue.StringFixed(2))
	assert.Equal(t, "20173.92", v2.VAT.Rows[0].K11.StringFixed(2))
	assert.Len(t, v2.KorektaNeeded, 1, "the amended snapshot records what had to be corrected")

	settled := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{snap, v2})))
	assert.Empty(t, settled.Problems)
	assert.Empty(t, settled.diffs)
	assert.Empty(t, settled.Export(october).KorektaNeeded)
	assert.True(t, settled.Export(october).PIT.Revenue.IsZero())
}

func TestCorrection_Current(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	changeAmount(&in, "4800")
	decision := decide(CorrectCurrent)
	decision.DecidedOn = mustDate("2026-10-20")
	in.Corrections = []Correction{decision}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	require.Empty(t, l.Problems)

	oct := l.Export(october)
	require.Len(t, oct.Register, 1)
	entry := oct.Register[0]
	assert.Equal(t, 2, entry.LP)
	assert.Equal(t, "2026-10-20", entry.RevenueDate.String(), "dated when the correction is decided")
	assert.Equal(t, "-840.58", entry.Amount.StringFixed(2))
	assert.Equal(t, "korekta FV/2026/09/001 z 2026-09", entry.Notes)
	assert.Equal(t, "-840.58", oct.PIT.Revenue.StringFixed(2), "October's PPE absorbs the difference")

	require.Len(t, oct.KorektaNeeded, 1)
	assert.Equal(t, []string{DeclJPK, DeclVATUE}, oct.KorektaNeeded[0].Declarations, "VAT is still corrected in September")

	// closing October freezes the correction line; September is then settled
	// for PIT, and only the VAT korekta remains until September is amended
	octSnap := closeMonth(t, l, october, "c2")
	after := Replay(in, nil, ClosedFrom([]PeriodExport{snap, octSnap}))
	require.Len(t, after.diffs, 1)
	assert.True(t, after.diffs[0].pitDiff().isZero(), "no double counting: filed 21014.50 - 840.58 = current")
	assert.False(t, after.diffs[0].vatDiff().IsZero())
	assert.Empty(t, after.currentCorrectionEntries())

	v2, err := after.Amend(september, "VAT korekta")
	require.NoError(t, err)
	assert.Len(t, v2.Register, 1, "no PIT line for a current-target decision")
	assert.Equal(t, "20173.92", v2.VAT.Rows[0].K11.StringFixed(2))

	settled := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{snap, octSnap, roundTrip(t, v2)})))
	assert.Empty(t, settled.diffs)
}

func TestCorrection_RedatedInvoiceMovesMonths(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	in.Sales[0].Invoice.ServicePeriod = Period{From: mustDate("2026-10-01"), To: mustDate("2026-10-31")}
	in.Corrections = []Correction{decide(CorrectOriginal)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	require.Len(t, l.diffs, 1)
	assert.True(t, l.diffs[0].CurrentPIT.isZero(), "nothing left in September")

	oct := l.Export(october)
	require.Len(t, oct.Register, 1, "the invoice now counts in October")
	assert.Equal(t, 2, oct.Register[0].LP)
	assert.Equal(t, "FV/2026/09/001", oct.Register[0].Document)
}

// revenue found late in a month settled on the current year's revenue asks
// for no DRA korekta: the closed month keeps the health it was filed with,
// the next DRA of the year counts the revenue, and the rozliczenie roczne
// settles the year (ZUS, "Zasady korygowania składki zdrowotnej")
func TestCorrection_BracketMoveLeavesTheFiledDRA(t *testing.T) {
	in := closableInputs(t)
	changeAmount(&in, "14000") // about 58 840 PLN, just under the 60 000 threshold
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	changeAmount(&in, "15000")
	in.Corrections = []Correction{decide(CorrectOriginal)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	k := l.Export(october).KorektaNeeded
	require.Len(t, k, 1)
	assert.Contains(t, k[0].Declarations, DeclPPE)
	assert.NotContains(t, k[0].Declarations, DeclZUSDRA)
	for _, p := range l.Problems {
		assert.NotEqual(t, KindClosedZUSChanged, p.Kind, p.String())
	}

	amended, err := l.Amend(september, "the corrected invoice")
	require.NoError(t, err)
	assert.Equal(t, snap.ZUS.Expected, amended.ZUS.Expected, "the filed DRA stays")
	assert.Equal(t, snap.ZUS.HealthBracket, amended.ZUS.HealthBracket)
	assert.Equal(t, "0.6", amended.ZUS.HealthBracket.BaseFraction.String())

	// with the corrected line in the register, September's fresh figures
	// moved to 100%, yet the closed month shows no change, and October counts
	// the revenue
	after := Replay(in, nil, ClosedFrom([]PeriodExport{roundTrip(t, amended)}))
	fresh, _ := after.ExpectedZUS(september)
	assert.Equal(t, "1", fresh.HealthBracket.BaseFraction.String(), "the bracket moved")
	for _, p := range after.Problems {
		assert.NotEqual(t, KindClosedZUSChanged, p.Kind, p.String())
	}
	oct, _ := after.ExpectedZUS(october)
	assert.Equal(t, "1", oct.HealthBracket.BaseFraction.String(), "October counts September's revenue")
}

func TestAmend_Errors(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	_, err := l.Amend(september, "")
	assert.ErrorContains(t, err, "needs a reason")
	_, err = l.Amend(october, "x")
	assert.ErrorContains(t, err, "2026-10 is not closed")
	_, err = l.Amend(september, "x")
	assert.ErrorContains(t, err, "no changes to amend")
}

func TestClassifyChange(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	atCommit := Replay(in, nil, nil)

	same := ClassifyChange(snap, Replay(in, nil, ClosedFrom([]PeriodExport{snap})), atCommit)
	assert.Equal(t, Change{Period: september}, same)

	changed := in
	changed.Sales = append([]StoredSale(nil), in.Sales...)
	changeAmount(&changed, "4800")
	current := Replay(changed, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Equal(t, Change{Period: september, Data: true}, ClassifyChange(snap, current, atCommit))

	// a snapshot computed by older code: same inputs, different figures
	tampered := snap
	tampered.VAT.Rows = append([]JPKRow(nil), snap.VAT.Rows...)
	tampered.VAT.Rows[0].K11 = NewMoney(dec("21000.00"))
	assert.Equal(t, Change{Period: september, Logic: true}, ClassifyChange(tampered, Replay(in, nil, nil), atCommit))
	assert.Equal(t, Change{Period: september, Logic: true, Data: true}, ClassifyChange(tampered, current, atCommit))
}

func TestCompareDerived(t *testing.T) {
	fresh := map[string][]byte{"derived/a": []byte("1"), "derived/b": []byte("2")}
	disk := map[string][]byte{"derived/a": []byte("1"), "derived/b": []byte("x"), "derived/c": []byte("3")}
	assert.Equal(t, []DerivedMismatch{
		{Path: "derived/b", Issue: "changed"},
		{Path: "derived/c", Issue: "extra"},
	}, CompareDerived(fresh, disk))
	assert.Equal(t, []DerivedMismatch{{Path: "derived/a", Issue: "missing"}}, CompareDerived(map[string][]byte{"derived/a": nil}, nil))
}

func TestSnapshotNames(t *testing.T) {
	assert.Equal(t, "2026-09.json", SnapshotName(september, 1))
	assert.Equal(t, "2026-09.v3.json", SnapshotName(september, 3))
	assert.Equal(t, "period/2026-09", SnapshotTag(september, 1))
	assert.Equal(t, "period/2026-09-v2", SnapshotTag(september, 2))

	m, v, err := ParseSnapshotName("2026-09.v2.json")
	require.NoError(t, err)
	assert.Equal(t, september, m)
	assert.Equal(t, 2, v)

	for _, bad := range []string{"2026-09.v1.json", "notes.json", "2026-9.json"} {
		_, _, err := ParseSnapshotName(bad)
		assert.Error(t, err, bad)
	}

	_, err = DecodeSnapshot([]byte(`{"schema":"period/v1","status":"open"}`))
	assert.ErrorContains(t, err, "not a closed")
}

func TestCorrection_CurrentDecidedBeforeFirstOpenMonth(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	changeAmount(&in, "4800")
	decision := decide(CorrectCurrent)
	decision.DecidedOn = mustDate("2026-09-30") // recorded with a date inside the closed month
	in.Corrections = []Correction{decision}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	entries := l.currentCorrectionEntries()
	require.Len(t, entries, 1)
	assert.Equal(t, "2026-10-01", entries[0].RevenueDate.String(), "never dated into a closed month")
}

func TestKSeF_StartsWithTheFirstNumberedInvoice(t *testing.T) {
	in := closableInputs(t)
	in.KSeF = nil
	addSale(t, &in, "FV/2026/10/001", "2026-10-31", "1000", "2026-11-04")
	in.Sales[1].Invoice.IssueDate = mustDate("2026-11-04")
	in.FX = append(in.FX, rates("2026-10-15", "2026-10-31"))

	t.Run("no invoice in KSeF yet: none needs a number", func(t *testing.T) {
		l := Replay(in, nil, nil)
		_, ok := l.KSeFFrom()
		assert.False(t, ok)
		_, err := l.Close(september)
		require.NoError(t, err)
		vat, _ := l.VAT(september)
		assert.Equal(t, MarkerOutsideKSeF, vat.Rows[0].Marker)
	})

	t.Run("invoices issued before the first numbered one are BFK", func(t *testing.T) {
		withNumber := in
		withNumber.KSeF = []KSeFNumber{{Invoice: "FV/2026/10/001", KSeFNumber: "K-10", RecordedOn: mustDate("2026-11-04")}}
		l := Replay(withNumber, nil, nil)

		from, ok := l.KSeFFrom()
		require.True(t, ok)
		assert.Equal(t, "2026-11-04", from.String())

		snap, err := l.Close(september)
		require.NoError(t, err, "the September invoice (issued 2026-10-06) predates KSeF use")
		assert.Equal(t, MarkerOutsideKSeF, snap.VAT.Rows[0].Marker)
		assert.Empty(t, snap.VAT.Rows[0].KSeFNumber)

		oct, _ := l.VAT(october)
		assert.Empty(t, oct.Rows[0].Marker, "a row with a KSeF number has no marker")
	})

	t.Run("invoices issued on or after it need a number", func(t *testing.T) {
		later := in
		later.Sales = append([]StoredSale(nil), in.Sales...)
		later.Sales[0].Invoice.IssueDate = mustDate("2026-11-05") // September work invoiced after KSeF began
		later.KSeF = []KSeFNumber{{Invoice: "FV/2026/10/001", KSeFNumber: "K-10", RecordedOn: mustDate("2026-11-04")}}
		l := Replay(later, nil, nil)

		_, err := l.Close(september)
		assert.ErrorContains(t, err, "invoice FV/2026/09/001 has no KSeF number; invoices issued from 2026-11-04 on need one")
		vat, _ := l.VAT(september)
		assert.Empty(t, vat.Rows[0].Marker, "no BFK for an invoice that should be in KSeF")
	})
}

func TestClosedZUS_RecordBehindAClosedMonth(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Equal(t, ZUSFull, snap.ZUS.ZUSType)
	require.Equal(t, "138.47", snap.ZUS.Expected.Sickness.StringFixed(2), "legacy full ZUS with sickness")

	// a hand-written record drops sickness from September on
	in.ZUSStatuses = []ZUSStatus{{Schema: SchemaZUSStatus, From: september, Type: ZUSFull}}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	var found []Problem
	for _, p := range l.Problems {
		if p.Kind == KindClosedZUSChanged {
			found = append(found, p)
		}
	}
	require.Len(t, found, 1)
	assert.Empty(t, found[0].Period, "blocks every month")
	assert.Equal(t, "ZUS 2026-09: closed with full (social 1788.29, Fundusz Pracy 138.47, health 483.95), the inputs now give full (social 1649.82, Fundusz Pracy 138.47, health 483.95); revert the change or file a DRA korekta and run: aga books period amend 2026-09", found[0].String())

	_, err := l.Close(october)
	assert.ErrorContains(t, err, "closed with full", "nothing closes until it is resolved")

	amended, err := l.Amend(september, "DRA korekta filed")
	require.NoError(t, err)
	assert.Equal(t, 2, amended.Version)
	assert.Equal(t, "1649.82", amended.ZUS.Expected.SocialTotal.StringFixed(2))
	for _, p := range amended.Problems {
		assert.NotEqual(t, KindClosedZUSChanged, p.Kind)
	}

	after := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{snap, roundTrip(t, amended)})))
	for _, p := range after.Problems {
		assert.NotEqual(t, KindClosedZUSChanged, p.Kind, "the amended snapshot matches")
	}
}

func TestClosedZUS_Unchanged(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, l.Problems)

	_, err := l.Amend(september, "nothing")
	assert.ErrorContains(t, err, "has no changes to amend")
}

func TestClosedZUS_RegisterMovesASmallPlusBase(t *testing.T) {
	l := smallPlusLedger(t, "", "84000.00")
	jan := NewMonth(2027, time.January)
	filed, probs := l.ExpectedZUS(jan)
	require.Empty(t, probs)
	l.Closed = []Closed{{Month: jan, ZUS: &filed}}

	l.checkClosedZUS()
	assert.Empty(t, l.Problems)

	l.Register[2026] = append(l.Register[2026], RegisterEntry{Amount: NewMoney(dec("6000.00"))})
	l.checkClosedZUS()
	require.Len(t, l.Problems, 1)
	assert.Equal(t, KindClosedZUSChanged, l.Problems[0].Kind)
	assert.Contains(t, l.Problems[0].Message, "closed with small_plus (social 503.82")
}

func TestPartialFirstMonth_PaymentsAndClosedMonth(t *testing.T) {
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: NewMonth(2026, time.May), Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-16")})
	may, june := NewMonth(2026, time.May), NewMonth(2026, time.June)
	l := Replay(in, nil, nil)
	assert.True(t, l.Export(may).PIT.SocialPaid.IsZero(), "the reduced base changes nothing before a payment")

	in.ZUS = []ZUSPayment{{Date: mustDate("2026-06-15"), ForMonth: may, Social: NewMoney(dec("217.22")), Health: NewMoney(dec("483.95"))}}
	l = Replay(in, nil, nil)
	assert.Equal(t, "217.22", l.Export(june).PIT.SocialPaid.StringFixed(2), "deducted in the payment month")
	assert.Equal(t, "0.00", l.Export(may).ZUS.Difference.Social.StringFixed(2))

	// a corrected business start changes the closed first month
	snap := closeMonth(t, l, may, "c1")
	require.NotNil(t, snap.ZUS.PartialMonth)
	assert.Equal(t, 16, snap.ZUS.PartialMonth.InsuredDays)
	in.ZUSStatuses[0].BusinessStart = ptrDate("2026-05-20")
	after := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	require.NotEmpty(t, after.Problems)
	assert.Equal(t, KindClosedZUSChanged, after.Problems[0].Kind)
}

func TestZUSUnderpaid(t *testing.T) {
	may, june := NewMonth(2026, time.May), NewMonth(2026, time.June)
	inputs := func(payments ...ZUSPayment) Inputs {
		in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: may, Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-01")})
		in.ZUS = payments
		return in
	}
	pay := func(date, social, health string) ZUSPayment {
		return ZUSPayment{Schema: SchemaZUSPayment, Date: mustDate(date), ForMonth: may, Social: NewMoney(dec(social)), Health: NewMoney(dec(health))}
	}
	underpaid := func(l *Ledger, m Month) []Problem {
		var out []Problem
		for _, p := range l.Export(m).Problems {
			if p.Kind == KindZUSUnderpaid {
				out = append(out, p)
			}
		}
		return out
	}

	l := Replay(inputs(pay("2026-06-10", "420.86", "432.54")), nil, nil)
	probs := underpaid(l, may)
	require.Len(t, probs, 1)
	assert.Equal(t, "ZUS 2026-05: recorded health 432.54 of 483.95 (51.41 short): pay and record the rest (aga books zus-paid --date YYYY-MM-DD --for 2026-05 --as-expected), or take a payment recorded wrong out (aga books unpay --zus --date YYYY-MM-DD --for 2026-05 --reason …) and record it again", probs[0].String())
	_, err := l.Close(may)
	assert.ErrorContains(t, err, "recorded health 432.54 of 483.95 (51.41 short)")

	setLang(t, i18n.PL)
	assert.Contains(t, underpaid(l, may)[0].Message, "recorded health 432.54 of 483.95", "English in files")
	assert.Contains(t, ProblemText(underpaid(l, may)[0]), "zdrowotna 432.54 z 483.95")
	setLang(t, i18n.EN)

	// paid in two transfers
	l = Replay(inputs(pay("2026-06-10", "420.86", "432.54"), pay("2026-06-12", "0", "51.41")), nil, nil)
	assert.Empty(t, underpaid(l, may))
	_, err = l.Close(may)
	assert.NoError(t, err)

	assert.Empty(t, underpaid(Replay(inputs(), nil, nil), may), "nothing recorded: not paid yet")
	assert.Empty(t, underpaid(Replay(inputs(pay("2026-06-10", "500.00", "483.95")), nil, nil), may), "overpaid")

	// a DRA aga cannot compute is not judged
	in := inputs(pay("2026-06-10", "1.00", "1.00"))
	in.Params = nil
	assert.Empty(t, underpaid(Replay(in, nil, nil), may))

	// a closed month and its amend are not checked; the rozliczenie roczne still works
	in = inputs(pay("2026-06-10", "420.86", "483.95"))
	snap := closeMonth(t, Replay(in, nil, nil), may, "c1")
	in.ZUS[0].Health = NewMoney(dec("400.00"))
	after := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, underpaid(after, may))
	assert.Empty(t, underpaid(after, june))
	apr, recProbs := after.ExpectedZUS(NewMonth(2027, time.April))
	assert.Empty(t, recProbs)
	assert.NotNil(t, apr.HealthReconciliation)
}

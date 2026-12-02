package books

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// asBefore3a makes a snapshot's rows of invoice look as aga wrote them
// before np I existed: K_12 equal to K_11, no np, and the buyer in VAT-UE
func asBefore3a(e *PeriodExport, invoice string) {
	for i, r := range e.VAT.Rows {
		if r.Invoice == invoice {
			e.VAT.Rows[i].K12, e.VAT.Rows[i].NP = r.K11, ""
			e.VATUE.Services = append(e.VATUE.Services, VATUEService{Country: r.BuyerCountry, VATID: r.BuyerVATID, Amount: NewWholePLN(r.K11.Decimal)})
		}
	}
}

// a closed month with a sale to a GB buyer with a vat_id, which aga booked
// np II before 3a and books np I now: its K_12 changed, not its K_11. The
// month needs a JPK korekta only, as VAT-UE could never list the buyer, and
// amending it records what was filed
func TestKindDifference_UpgradeOfAGBBuyer(t *testing.T) {
	in := closableInputs(t)
	in.Sales[0].Invoice.Buyer = Buyer{Name: "Example Ltd", Country: "GB", VATID: "GB123"}
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	asBefore3a(&snap, "FV/2026/09/001")
	snap = roundTrip(t, snap)

	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Equal(t, "invoice FV/2026/09/001 in 2026-09: closed as np II GB 123, the invoice is np I GB 123 now; file a JPK_V7M korekta and run: aga books period amend 2026-09",
		problemsOf(l, KindClosedVATChanged))
	assert.Empty(t, problemsOfKind(l, KindUnresolvedCorrection), "no books correct decision")
	assert.Equal(t, []Month{september}, l.ChangedClosedMonths())
	_, err := l.Close(october)
	assert.ErrorContains(t, err, "closed as np II GB 123")

	change := ClassifyChange(snap, l, Replay(in, nil, ClosedFrom([]PeriodExport{snap})))
	assert.True(t, change.Logic, "the same inputs, figured differently")
	assert.False(t, change.Data)

	v2, err := l.Amend(september, "np I since 3a")
	require.NoError(t, err)
	v2 = roundTrip(t, v2)
	require.Len(t, v2.KorektaNeeded, 1)
	k := v2.KorektaNeeded[0]
	assert.Equal(t, "FV/2026/09/001 np_kind [jpk_v7m] 21014.50 0.00", k.Invoice+" "+k.Document+" "+fmt.Sprint(k.Declarations)+" "+k.OldPLN.StringFixed(2)+" "+k.NewPLN.StringFixed(2))
	assert.Equal(t, NPI, v2.VAT.Rows[0].NPKind())
	assert.Empty(t, v2.VATUE.Services)

	after := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{snap, v2})))
	assert.Empty(t, problemsOfKind(after, KindClosedVATChanged))
	assert.Empty(t, after.ChangedClosedMonths())
}

// an EU buyer's VAT ID edited after its month closed moves its VAT-UE row:
// the JPK korekta and the month's VAT-UE as it is now, though no amount
// changed
func TestKindDifference_EditedVATID(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	in.Sales[0].Invoice.Buyer.VATID = "LT987654321"
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Equal(t, "invoice FV/2026/09/001 in 2026-09: closed as np II LT 123456789, the invoice is np II LT 987654321 now; file a JPK_V7M korekta and the month's VAT-UE as it is now (aga books vat-ue 2026-09), then run: aga books period amend 2026-09",
		problemsOf(l, KindClosedVATChanged))
	assert.Empty(t, l.diffs, "no K_11 difference")

	v2, err := l.Amend(september, "VAT ID misread")
	require.NoError(t, err)
	require.Len(t, v2.KorektaNeeded, 1)
	assert.Equal(t, []string{DeclJPK, DeclVATUE}, v2.KorektaNeeded[0].Declarations)
	assert.Equal(t, "21014.50 21014.50", v2.KorektaNeeded[0].OldPLN.StringFixed(2)+" "+v2.KorektaNeeded[0].NewPLN.StringFixed(2))
}

// a kind change that comes with a K_11 change decided into the current month:
// the K_11 difference has its decision, and the closed row's kind still
// needs the closed month's korekta
func TestKindDifference_WithAK11ChangeDecidedCurrent(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	in.Sales[0].Invoice.Buyer = Buyer{Name: "Example Inc.", Country: "US"}
	changeAmount(&in, "4800")
	decision := decide(CorrectCurrent)
	decision.DecidedOn = mustDate("2026-10-20")
	in.Corrections = []Correction{decision}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Len(t, l.diffs, 1, "the K_11 difference, decided")
	assert.Contains(t, problemsOf(l, KindClosedVATChanged), "closed as np II LT 123456789, the invoice is np I US, no tax ID now; file a JPK_V7M korekta and the month's VAT-UE as it is now")
}

// nothing changed: a closed month compares clean
func TestKindDifference_NoneWhenNothingChanged(t *testing.T) {
	in := closableInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, l.kindDiffs)
	assert.Empty(t, l.Problems)
	_, err := l.Amend(september, "nothing")
	assert.EqualError(t, err, "2026-09 has no changes to amend")

	in.Sales[0].Invoice.Buyer = Buyer{Name: "Example Inc.", Country: "US"}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	_, err = l.Amend(october, "nothing in October")
	assert.EqualError(t, err, "2026-10 is not closed")
}

// on JPK_V7K, a kind change in month 1 of a closed quarter: month 1 is
// amended for its own ledger, then month 3 for the VAT-7K, whose message
// names P_12, the field that moved
func TestKindDifference_QuarterlyMonth1(t *testing.T) {
	in := quarterlyChainInputs(t)
	sale := npSale(t, "FV/2026/10/001", "EUR", "1000", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789"}, "")
	sale.Invoice.ServicePeriod = Period{From: mustDate("2026-10-01"), To: mustDate("2026-10-30")}
	sale.Invoice.IssueDate, sale.Meta.ImportedOn = mustDate("2026-10-30"), mustDate("2026-11-02")
	in.Sales = append(in.Sales, sale)
	in.KSeF = append(in.KSeF, KSeFNumber{Invoice: "FV/2026/10/001", KSeFNumber: "K-2", RecordedOn: mustDate("2026-11-02")})
	var snaps []PeriodExport
	for _, m := range []Month{september, october, november, NewMonth(2026, time.December)} {
		snaps = append(snaps, closeMonth(t, Replay(in, nil, ClosedFrom(snaps)), m, "c-"+m.String()))
	}
	require.True(t, snaps[1].VAT.LedgerOnly())

	in.Sales[len(in.Sales)-1].Invoice.Buyer = Buyer{Name: "Example Inc.", Country: "US"}
	l := Replay(in, nil, ClosedFrom(snaps))
	problems := problemsOf(l, KindClosedVATChanged)
	assert.Contains(t, problems, "invoice FV/2026/10/001 in 2026-10: closed as np II LT 123456789, the invoice is np I US, no tax ID now; file a JPK_V7K korekta and the month's VAT-UE as it is now (aga books vat-ue 2026-10), then run: aga books period amend 2026-10")
	assert.Contains(t, problems, "the VAT-7K of 2026-Q4: filed with P_12 4203, the quarter's months now give P_12 0; write the korekta of its declaration (aga books jpk-v7k 2026-12), file it, and run: aga books period amend 2026-12")

	oct, err := l.Amend(october, "np I")
	require.NoError(t, err)
	assert.True(t, oct.VAT.LedgerOnly())
	require.Len(t, oct.KorektaNeeded, 1)
	assert.Equal(t, DocumentNPKind, oct.KorektaNeeded[0].Document)
	snaps[1] = roundTrip(t, oct)

	l = Replay(in, nil, ClosedFrom(snaps))
	assert.Empty(t, l.kindDiffs, "October amended")
	require.Len(t, l.quarterDiffs, 1, "the declaration still waits")
	dec, err := l.Amend(NewMonth(2026, time.December), "the quarter's korekta")
	require.NoError(t, err)
	assert.Equal(t, "0", dec.VAT.P12.StringFixed(0))
	snaps[3] = roundTrip(t, dec)
	assert.Empty(t, problemsOfKind(Replay(in, nil, ClosedFrom(snaps)), KindClosedVATChanged))
}

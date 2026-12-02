package books

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exemptClosable are closableInputs exempt from 2026-01-01, with flat rates
// of 4.0000 (an Irish import of 20.00 EUR is 80.00 PLN, VAT 18.40), the ZUS
// of every month to December paid, and the purchases
func exemptClosable(t *testing.T, purchases ...PurchaseInvoice) Inputs {
	t.Helper()
	in := closableInputs(t)
	in.VATStatuses = []VATStatus{exemptFrom("2026-01-01")}
	in.FX = []FXRates{flatRates("EUR", "4.0000"), flatRates("USD", "4.0000")}
	for _, m := range []Month{november, NewMonth(2026, time.December)} {
		in.ZUS = append(in.ZUS, ZUSPayment{Date: m.Day(18), ForMonth: m, Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))})
	}
	for _, p := range purchases {
		in.Purchases = append(in.Purchases, StoredPurchase{Invoice: p})
	}
	return in
}

func withPurchase(in Inputs, p PurchaseInvoice) Inputs {
	in.Purchases = append(append([]StoredPurchase(nil), in.Purchases...), StoredPurchase{Invoice: p})
	return in
}

func amendMonth(t *testing.T, l *Ledger, m Month, reason string) PeriodExport {
	t.Helper()
	e, err := l.Amend(m, reason)
	require.NoError(t, err)
	return roundTrip(t, e)
}

func problemSubjects(l *Ledger, kind string) []string {
	var out []string
	for _, p := range problemsOfKind(l, kind) {
		out = append(out, p.Subject)
	}
	return out
}

// a closed exempt month keeps its VAT-9M; a late import is a korekta, and
// the amend records it
func TestVAT9MClosed_LateImport(t *testing.T) {
	in := exemptClosable(t, importOn(t, "IE-1", "2026-09-20"))
	sep := closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	require.NotNil(t, sep.VAT9M)
	assert.Equal(t, "18", sep.VAT9M.P18.StringFixed(0))
	assert.Equal(t, "18", NewWholePLN(dec("18.40")).StringFixed(0))
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged), "as filed")

	in = withPurchase(in, importOn(t, "IE-2", "2026-09-25"))
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	got := problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, got, 1)
	assert.Equal(t, "VAT-9M of 2026-09", got[0].Subject)
	assert.Equal(t, "2026-09", got[0].KorektaOf)
	assert.Equal(t, "closed with VAT-9M P_10 0, P_11 0, P_12 80, P_13 18 and P_18 18 PLN, the inputs now give P_10 0, P_11 0, P_12 160, P_13 37 and P_18 37 PLN; revert the change, or file its korekta (aga books vat-9m 2026-09) and run: aga books period amend 2026-09", got[0].Message)
	assert.Equal(t, []Month{september}, l.ChangedClosedMonths())
	_, err := l.Close(october)
	assert.ErrorContains(t, err, "VAT-9M of 2026-09")

	amended := amendMonth(t, l, september, "VAT-9M korekta filed")
	require.NotNil(t, amended.VAT9M)
	assert.Equal(t, "37", amended.VAT9M.P18.StringFixed(0))
	var k *Korekta
	for i := range amended.KorektaNeeded {
		if amended.KorektaNeeded[i].Document == DocumentVAT9M {
			k = &amended.KorektaNeeded[i]
		}
	}
	require.NotNil(t, k)
	assert.Equal(t, []string{DeclVAT9M}, k.Declarations)
	assert.Equal(t, "VAT-9M 2026-09", k.Invoice)
	assert.Equal(t, "18.00 37.00", k.OldPLN.StringFixed(2)+" "+k.NewPLN.StringFixed(2))
	l = Replay(in, nil, ClosedFrom([]PeriodExport{amended}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))
	assert.Empty(t, l.ChangedClosedMonths())
}

// the only import removed: a korekta to zero, after which the snapshot keeps
// the VAT-9M at zero, so a later import is a korekta again, not a first file
func TestVAT9MClosed_KorektaToZero(t *testing.T) {
	in := exemptClosable(t, importOn(t, "IE-1", "2026-09-20"))
	sep := closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	none := exemptClosable(t)
	l := Replay(none, nil, ClosedFrom([]PeriodExport{sep}))
	got := problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, got, 1)
	assert.Contains(t, got[0].Message, "the inputs now give P_10 0, P_11 0, P_12 0, P_13 0 and P_18 0 PLN")

	amended := amendMonth(t, l, september, "VAT-9M korekta to zero filed")
	require.NotNil(t, amended.VAT9M, "kept at zero")
	assert.True(t, VAT9MFiguresOf(amended.VAT9M).IsZero())
	assert.Empty(t, amended.VAT9M.Rows)
	assert.Equal(t, 2, amended.Version)
	l = Replay(none, nil, ClosedFrom([]PeriodExport{amended}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))

	later := withPurchase(none, importOn(t, "IE-2", "2026-09-28"))
	l = Replay(later, nil, ClosedFrom([]PeriodExport{amended}))
	got = problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, got, 1)
	assert.Contains(t, got[0].Message, "closed with VAT-9M P_10 0, P_11 0, P_12 0, P_13 0 and P_18 0 PLN", "a korekta of the one filed")
	require.Len(t, l.vat9MDiffs, 1)
	assert.True(t, l.vat9MDiffs[0].FiledAny)

	// a month closed with no import, then given one, has a VAT-9M to file
	plain := closeMonth(t, Replay(none, nil, nil), september, "c-sep")
	assert.Nil(t, plain.VAT9M)
	l = Replay(later, nil, ClosedFrom([]PeriodExport{plain}))
	got = problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, got, 1)
	assert.Equal(t, "closed with no import of services, the inputs now give a VAT-9M of P_10 0, P_11 0, P_12 80, P_13 18 and P_18 18 PLN; revert the change, or file it (aga books vat-9m 2026-09) and run: aga books period amend 2026-09", got[0].Message)
}

// the loss moved back into October, closed exempt with an import, with
// November closed exempt and empty: both months changed sides, found by the
// status, each owing its first JPK_V7M (no baseline from an exempt snapshot),
// October also its VAT-9M korekta to zero; amended in order to a clean replay
func TestVAT9MClosed_SideChangeExemptToActive(t *testing.T) {
	in := exemptClosable(t, importOn(t, "IE-1", "2026-10-10"))
	sep := closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})), october, "c-oct")
	require.NotNil(t, oct.VAT9M)
	nov := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct})), november, "c-nov")
	assert.True(t, nov.VAT.Exempt)
	assert.Nil(t, nov.VAT9M)

	in.VATStatuses = append(in.VATStatuses, activeFrom("2026-10-15", VATCauseExcluded))
	closed := ClosedFrom([]PeriodExport{sep, oct, nov})
	l := Replay(in, nil, closed)
	assert.ElementsMatch(t, []string{"VAT status of 2026-10", "VAT status of 2026-11", "purchase cloud-ireland-ltd--IE-1 in 2026-10"}, problemSubjects(l, KindClosedVATChanged))
	text := problemsOfKindText(l, KindClosedVATChanged)
	assert.Contains(t, text, "VAT status of 2026-10: closed exempt from VAT (art. 113) all month, the VAT status now gives it days with Polish VAT: file its first JPK_V7M (aga books jpk-v7m 2026-10) and the korekta to zero of its VAT-9M (aga books vat-9m 2026-10), and run: aga books period amend 2026-10")
	assert.Contains(t, text, "VAT status of 2026-11: closed exempt from VAT (art. 113) all month, the VAT status now gives it days with Polish VAT: file its first JPK_V7M (aga books jpk-v7m 2026-11), with no rows if it has none, and run: aga books period amend 2026-11")
	assert.Empty(t, l.vat9MDiffs, "October is no longer exempt all month: the side change has it")
	assert.Equal(t, []Month{october, november}, l.ChangedClosedMonths())
	for _, snap := range []PeriodExport{oct, nov} {
		assert.True(t, l.JPKV7MBaseline(snap.Period, &snap, nil).IsZero(), "%s: an exempt snapshot filed no JPK_V7M", snap.Period)
	}

	_, err := l.Amend(november, "first JPK_V7M filed")
	assert.EqualError(t, err, "2026-10 changed too, and VAT carries from month to month: amend 2026-10 first")
	octV2 := amendMonth(t, l, october, "first JPK_V7M filed")
	assert.False(t, octV2.VAT.Exempt)
	require.Len(t, octV2.VAT.ImportRows, 1, "the import of an exempt day, in the month's JPK_V7M")
	assert.Empty(t, octV2.VAT.PurchaseRows, "undeducted")
	require.NotNil(t, octV2.VAT9M, "the VAT-9M filed, kept at zero")
	assert.True(t, VAT9MFiguresOf(octV2.VAT9M).IsZero())
	docs := map[string][]string{}
	for _, k := range octV2.KorektaNeeded {
		docs[k.Document] = k.Declarations
	}
	assert.Equal(t, []string{DeclJPK, DeclVAT9M}, docs[DocumentVATSide])
	assert.Equal(t, []string{DeclJPK}, docs[DocumentPurchase])

	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep, octV2, nov}))
	assert.Equal(t, []string{"VAT status of 2026-11"}, problemSubjects(l, KindClosedVATChanged))
	novV2 := amendMonth(t, l, november, "first JPK_V7M filed")
	assert.False(t, novV2.VAT.Exempt)
	assert.Nil(t, novV2.VAT9M)
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep, octV2, novV2}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))
	assert.Empty(t, l.ChangedClosedMonths())
	assert.False(t, l.JPKV7MBaseline(november, &novV2, nil).IsZero(), "the amended snapshot has its JPK_V7M")
}

// the reverse: a month closed with a JPK_V7M that the status now makes
// exempt all month is vat_status_side, filed by hand, which the amend clears
func TestVAT9MClosed_SideChangeActiveToExempt(t *testing.T) {
	in := exemptClosable(t, importOn(t, "IE-1", "2026-09-20"))
	in.VATStatuses = nil
	sep := closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	assert.False(t, sep.VAT.Exempt)

	in.VATStatuses = []VATStatus{exemptFrom("2026-01-01")}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	got := problemsOfKind(l, KindVATStatusSide)
	require.Len(t, got, 1)
	assert.Equal(t, "VAT status of 2026-09", got[0].Subject)
	assert.Equal(t, "closed with a JPK_V7M, the VAT status now makes it exempt from VAT (art. 113) all month, which aga does not correct (Not in phase 1): file by hand the korekta of its JPK_V7M to zero and its first VAT-9M (P_18 18 PLN), then run: aga books period amend 2026-09; if the VAT status is wrong, correct its records instead (aga books vat-status)", got[0].Message)
	assert.False(t, IsNote(KindVATStatusSide))
	_, err := l.Close(october)
	assert.ErrorContains(t, err, "VAT status of 2026-09")

	amended := amendMonth(t, l, september, "korekta filed by hand")
	assert.True(t, amended.VAT.Exempt)
	require.NotNil(t, amended.VAT9M)
	assert.Equal(t, "18", amended.VAT9M.P18.StringFixed(0))
	l = Replay(in, nil, ClosedFrom([]PeriodExport{amended}))
	assert.Empty(t, problemsOfKind(l, KindVATStatusSide))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))
}

// the VAT-9M of a month waits for its imports' rates, and for a status
// problem of its own month or of an earlier one; other problems do not hold it
func TestVAT9MBlockers(t *testing.T) {
	in := exemptClosable(t, importOn(t, "IE-1", "2026-10-10"))
	l := Replay(in, nil, nil)
	assert.Empty(t, l.VAT9MBlockers(october))

	l.Problems = append(l.Problems,
		Problem{Kind: KindVATLimitExceeded, Subject: "day 2026-09-30", Message: "over the limit", Period: "2026-09"},
		Problem{Kind: KindVATStatusMismatch, Subject: "invoice FV/11", Message: "exempt after the loss", Period: "2026-11"},
		Problem{Kind: KindDuplicateInvoice, Subject: "invoice FV/1", Message: "imported more than once"},
		Problem{Kind: KindPaymentCurrency, Subject: "invoice FV/2", Message: "paid in USD", Period: "2026-10"},
		Problem{Kind: KindBeforeStart, Subject: "purchase X", Message: "before the books", Period: "2026-10"},
		Problem{Kind: KindFXConflict, Subject: "EUR", Message: "two rates", Period: "2026-08"},
	)
	got := strings.Join(l.VAT9MBlockers(october), "\n")
	assert.Contains(t, got, "over the limit", "a limit problem of September blocks October onward")
	assert.Contains(t, got, "before the books")
	assert.NotContains(t, got, "exempt after the loss", "a later month's")
	assert.NotContains(t, got, "imported more than once")
	assert.NotContains(t, got, "paid in USD")
	assert.NotContains(t, got, "two rates", "another month's rate")

	in.FX = in.FX[1:] // the EUR rates are gone
	l = Replay(in, nil, nil)
	assert.Contains(t, l.VAT9MBlockers(october), "purchase cloud-ireland-ltd--IE-1 has no PLN amount yet: its NBP rate is missing")
}

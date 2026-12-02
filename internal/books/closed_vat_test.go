package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// closablePurchaseInputs are closableInputs with USD rates and the given
// purchases
func closablePurchaseInputs(t *testing.T, purchases ...PurchaseInvoice) Inputs {
	t.Helper()
	in := closableInputs(t)
	in.FX = append(in.FX, usdRates("2026-08-20", "2026-10-31"))
	for _, p := range purchases {
		in.Purchases = append(in.Purchases, StoredPurchase{Invoice: p})
	}
	return in
}

func problemsOfKind(l *Ledger, kind string) []Problem {
	var out []Problem
	for _, p := range l.Problems {
		if p.Kind == kind {
			out = append(out, p)
		}
	}
	return out
}

func TestClosedVAT_Unchanged(t *testing.T) {
	in := closablePurchaseInputs(t, decodePurchase(t, iePurchaseJSON))
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Len(t, snap.VAT.ImportRows, 1, "the snapshot keeps the purchase rows")

	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, l.Problems)
	assert.Empty(t, l.ChangedClosedMonths())
	_, err := l.Amend(september, "nothing")
	assert.ErrorContains(t, err, "has no changes to amend")
}

func TestClosedVAT_PurchaseAddedBehindAClosedMonth(t *testing.T) {
	in := closablePurchaseInputs(t)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	atCommit := Replay(in, nil, nil)

	in.Purchases = []StoredPurchase{{Invoice: decodePurchase(t, usPurchaseJSON)}}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))

	found := problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, found, 1)
	assert.Empty(t, found[0].Period, "blocks every month")
	assert.Equal(t, "purchase acme-software-inc--INV-2026-0912 in 2026-09: closed with VAT 0.00 and deduction 0.00 PLN, the inputs now give VAT 173.94 and deduction 173.94 PLN; revert the change or file a JPK_V7M korekta and run: aga books period amend 2026-09", found[0].String())
	assert.Equal(t, []Month{september}, l.ChangedClosedMonths())
	assert.Equal(t, Change{Period: september, Data: true}, ClassifyChange(snap, l, atCommit))

	_, err := l.Close(october)
	assert.ErrorContains(t, err, "file a JPK_V7M korekta", "nothing closes until it is resolved")

	fix := stepTitled(t, l.NextSteps(mustDate("2026-11-05"), NextOptions{}), "Fix the problems")
	assert.Contains(t, strings.Join(fix.Commands, "\n"), `aga books period amend YYYY-MM --reason "JPK_V7M korekta filed"`)

	amended, err := l.Amend(september, "Acme receipt found")
	require.NoError(t, err)
	assert.Equal(t, 2, amended.Version)
	require.Len(t, amended.VAT.ImportRows, 1)
	assert.Equal(t, "174", amended.VAT.P28.StringFixed(0))
	require.Len(t, amended.KorektaNeeded, 1)
	k := amended.KorektaNeeded[0]
	assert.Equal(t, Korekta{Period: september, Invoice: "acme-software-inc--INV-2026-0912", Document: DocumentPurchase,
		Target: CorrectOriginal, Declarations: []string{DeclJPK}, OldPLN: k.OldPLN, NewPLN: k.NewPLN, Reason: "Acme receipt found"}, k)
	assert.Equal(t, "0.00 -> 173.94", k.OldPLN.StringFixed(2)+" -> "+k.NewPLN.StringFixed(2))
	for _, p := range amended.Problems {
		assert.NotEqual(t, KindClosedVATChanged, p.Kind)
	}

	after := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{snap, roundTrip(t, amended)})))
	assert.Empty(t, problemsOfKind(after, KindClosedVATChanged), "the amended snapshot matches")
	assert.Empty(t, after.ChangedClosedMonths())
}

func TestClosedVAT_PaymentMovesAPortionIntoAClosedMonth(t *testing.T) {
	// an October subscription, unpaid when September closed
	ie := decodePurchase(t, iePurchaseJSON)
	ie.ServicePeriod = Period{From: mustDate("2026-10-01"), To: mustDate("2026-10-31")}
	in := closablePurchaseInputs(t, ie)
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Empty(t, snap.VAT.ImportRows)

	// it turns out it was paid in advance in September
	in.Payments = append(in.Payments, purchasePayment("cloud-ireland-ltd", "IE-5501", "2026-09-25", "20", "EUR", 1))
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	found := problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, found, 1)
	assert.Contains(t, found[0].String(), "purchase cloud-ireland-ltd--IE-5501 in 2026-09")
}

func TestClosedVAT_MissingRateIsNotAChange(t *testing.T) {
	in := closablePurchaseInputs(t, decodePurchase(t, usPurchaseJSON))
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")

	in.FX = in.FX[:1] // the USD rates are gone
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))
	assert.NotEmpty(t, problemsOfKind(l, "fx_missing"))
}

func TestClosedVAT_ClassifyLogicChange(t *testing.T) {
	in := closablePurchaseInputs(t, decodePurchase(t, usPurchaseJSON))
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	atCommit := Replay(in, nil, nil)

	// a snapshot computed by older code: same inputs, different figures
	tampered := snap
	tampered.VAT.ImportRows = append([]ImportRow(nil), snap.VAT.ImportRows...)
	tampered.VAT.ImportRows[0].VAT = NewMoney(dec("173.00"))
	assert.Equal(t, Change{Period: september, Logic: true}, ClassifyChange(tampered, Replay(in, nil, nil), atCommit))

	tampered = snap
	tampered.VAT.PurchaseRows = nil
	assert.Equal(t, Change{Period: september, Logic: true}, ClassifyChange(tampered, Replay(in, nil, nil), atCommit), "deduction rows count too")
}

// closableAccrual are closableInputs on the accrual VAT method with a Polish
// invoice deducted in September (97.78 PLN VAT, P_62 98) and November kept
// open
func closableAccrual(t *testing.T) Inputs {
	t.Helper()
	in := closableInputs(t)
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
	in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: decodeDomestic(t, domesticEURJSON)}}
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-11-18"), ForMonth: november, Social: NewMoney(dec("1"))})
	return in
}

// lateBiuro is the workstation invoice received in September
func lateBiuro(t *testing.T) DomesticPurchase {
	t.Helper()
	d := decodeDomestic(t, domesticJSON)
	d.KSeFNumber = ""
	sale := mustDate("2026-09-20")
	d.IssueDate, d.SaleDate = sale, &sale
	return d
}

func TestClosedVAT_DomesticAndCarryChanges(t *testing.T) {
	in := closableAccrual(t)
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Equal(t, "98", sep.VAT.P62.StringFixed(0))
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})), october, "c2")
	require.Equal(t, "98", oct.VAT.P39.StringFixed(0))
	require.Empty(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct})).Problems)

	// a September invoice found after both months closed
	in.DomesticPurchases = append(in.DomesticPurchases, StoredDomesticPurchase{Invoice: lateBiuro(t)})
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
	var msgs []string
	for _, p := range problemsOfKind(l, KindClosedVATChanged) {
		msgs = append(msgs, p.String())
	}
	assert.Equal(t, []string{
		"VAT carried into 2026-10: closed with P_39 98 and refund P_54 0, the inputs now give P_39 2973 and P_54 0; amend 2026-10 after the months before it: aga books period amend 2026-10",
		"purchase biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026 in 2026-09: closed with deduction 0.00 PLN, the inputs now give 2875.00 PLN; revert the change, move a late invoice to an open month with deduct_in (up to 3 months after the first possible one), or file a JPK_V7M korekta and run: aga books period amend 2026-09",
	}, msgs, "October is flagged up front")
	assert.Equal(t, []Month{september, october}, l.ChangedClosedMonths())

	_, err := l.Amend(october, "korekta")
	assert.EqualError(t, err, "2026-09 changed too, and VAT carries from month to month: amend 2026-09 first")

	sep2, err := l.Amend(september, "late invoice")
	require.NoError(t, err)
	require.Len(t, sep2.KorektaNeeded, 1)
	k := sep2.KorektaNeeded[0]
	assert.Equal(t, "purchase 0.00 -> 2875.00", k.Document+" "+k.OldPLN.StringFixed(2)+" -> "+k.NewPLN.StringFixed(2), "the deduction, K_41 + K_43")
	assert.Equal(t, "2973", sep2.VAT.P62.StringFixed(0))
	sep2 = roundTrip(t, sep2)

	// verify after amending September, with October not amended yet
	l = Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{sep, sep2, oct})))
	atCommit := Replay(closableAccrual(t), nil, ClosedFrom([]PeriodExport{sep2}))
	assert.Equal(t, Change{Period: october, Carry: true}, ClassifyChange(oct, l, atCommit), "a carry change, not a logic change")
	assert.Equal(t, []Month{october}, l.ChangedClosedMonths())

	oct2, err := l.Amend(october, "P_39 korekta")
	require.NoError(t, err)
	assert.Equal(t, "2973 2973", oct2.VAT.P39.StringFixed(0)+" "+oct2.VAT.P62.StringFixed(0))
	require.Len(t, oct2.KorektaNeeded, 1)
	k = oct2.KorektaNeeded[0]
	assert.Equal(t, "VAT carry vat_carry 98.00 -> 2973.00", k.Invoice+" "+k.Document+" "+k.OldPLN.StringFixed(2)+" -> "+k.NewPLN.StringFixed(2))

	l = Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{sep, sep2, oct, roundTrip(t, oct2)})))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged), "amended in order")
	assert.Empty(t, l.ChangedClosedMonths())
	assert.Equal(t, "0 2973 2973 0 2973 0 2973", chainFigures(l, november))
}

func TestClosedVAT_RefundRecordChangedBehindAClosedMonth(t *testing.T) {
	in := closableAccrual(t)
	in.VATRefunds = []VATRefund{refund(september, "50", 40)}
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Equal(t, "50 48", sep.VAT.P54.StringFixed(0)+" "+sep.VAT.P62.StringFixed(0))

	in.VATRefunds = []VATRefund{refund(september, "40", 40)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	found := problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, found, 1)
	assert.Contains(t, found[0].String(), "VAT carried into 2026-09: closed with P_39 0 and refund P_54 50, the inputs now give P_39 0 and P_54 40")
	sep2, err := l.Amend(september, "smaller refund")
	require.NoError(t, err)
	assert.Equal(t, "40 58", sep2.VAT.P54.StringFixed(0)+" "+sep2.VAT.P62.StringFixed(0))
}

// books closed before the 40-day term have 60-day records in months from
// February 2026: what was filed stays, with no problem
func TestClosedVAT_ClosedMonthKeepsItsRefundTerm(t *testing.T) {
	in := closableAccrual(t)
	in.VATRefunds = []VATRefund{refund(september, "50", 40)}
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")

	in.VATRefunds = []VATRefund{refund(september, "50", 60)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, problemsOfKind(l, KindVATRefundTerm))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))
}

func TestClosedVAT_AmendRefusedWhileTheRefundExceedsTheSurplus(t *testing.T) {
	in := closableAccrual(t)
	in.VATRefunds = []VATRefund{refund(september, "98", 40)}
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")

	// the only deduction turns out not deductible
	d := decodeDomestic(t, domesticEURJSON)
	d.Lines[0].Deduction = DeductNone
	in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: d}}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	_, err := l.Amend(september, "not deductible")
	assert.ErrorContains(t, err, "2026-09: VAT refund 2026-09: refund 98 PLN is more than the surplus 0 PLN")
}

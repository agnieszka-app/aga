package books

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// npUntil is validInvoice (np II, Lithuania) for the services of the month to end
func npUntil(t *testing.T, number, end string) SaleInvoice {
	t.Helper()
	inv := validInvoice(t)
	e := mustDate(end)
	inv.Number, inv.IssueDate = number, e
	inv.ServicePeriod = Period{From: e.Month().FirstDay(), To: e}
	return inv
}

// importOn is the Irish subscription for the 1st to end, unpaid, so taxed
// on end
func importOn(t *testing.T, number, end string) PurchaseInvoice {
	t.Helper()
	p := decodePurchase(t, iePurchaseJSON)
	e := mustDate(end)
	p.Number, p.IssueDate, p.ReceivedDate = number, e, &e
	p.ServicePeriod = Period{From: e.Month().FirstDay(), To: e}
	return p
}

func rowInvoices(rows []JPKRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Invoice)
	}
	return out
}

// the month of the loss: JPK_V7M starts with the day the exemption ends,
// VAT-UE lists the whole month, the imports of the whole month are in the
// JPK_V7M with no deduction before the day
func TestExemptVAT_LossMonth(t *testing.T) {
	in := limitBooks(t, []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-10-20", VATCauseLimit)},
		npUntil(t, "FV/NP/A", "2026-10-15"), npUntil(t, "FV/NP/B", "2026-10-31"))
	in.Purchases = append(in.Purchases, StoredPurchase{Invoice: importOn(t, "IE-1", "2026-10-10")}, StoredPurchase{Invoice: importOn(t, "IE-2", "2026-10-25")})
	l := Replay(in, nil, nil)

	v, ue := l.VAT(october)
	assert.False(t, v.Exempt)
	assert.Equal(t, []string{"FV/NP/B"}, rowInvoices(v.Rows), "np before the loss is out of K_11/K_12")
	require.Len(t, ue.Services, 1)
	assert.Equal(t, "LT", ue.Services[0].Country)
	assert.Equal(t, NewWholePLN(saleOf(t, l, "FV/NP/A").VAT[0].PLN.Add(saleOf(t, l, "FV/NP/B").VAT[0].PLN.Decimal)).StringFixed(0), ue.Services[0].Amount.StringFixed(0), "VAT-UE: the whole month")
	require.Len(t, v.ImportRows, 2, "the imports of the whole month")
	require.Len(t, v.PurchaseRows, 1, "deducted only after the loss")
	assert.Equal(t, "IE-2", v.PurchaseRows[0].Document)
	assert.Contains(t, problemsOfKindText(l, KindVATDeductionLost), "an import of services taxed on 2026-10-10, a day of the exemption")
	assert.True(t, IsNote(KindVATDeductionLost))

	sept, ue := l.VAT(september)
	assert.True(t, sept.Exempt, "exempt all month: no JPK_V7M")
	assert.Empty(t, sept.Rows)
	assert.Len(t, ue.Services, 1, "VAT-UE as before")
	assert.False(t, l.HasActiveDay(september))
}

func TestExemptVAT_QuarterAllExempt(t *testing.T) {
	in := limitBooks(t, []VATStatus{exemptFrom("2026-01-01")})
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATFiling = VATFilingQuarterly
	}
	l := Replay(in, nil, nil)
	for _, m := range []Month{NewMonth(2026, time.July), NewMonth(2026, time.August), september} {
		v, _ := l.VAT(m)
		assert.True(t, v.Exempt, m.String())
		assert.Empty(t, v.Filing, "no ledger-only file either")
	}
}

// a Polish purchase's deduction is lost when it is bought or deducted on a
// day of the exemption; deduct_in never moves the day
func TestExemptVAT_DeductionLost(t *testing.T) {
	bought := func(number, sale, received string) DomesticPurchase {
		p := polishPurchase(t, number, sale, "23.00")
		r := mustDate(received)
		p.ReceivedDate = &r
		return p
	}
	cases := []struct {
		name    string
		records []VATStatus
		p       DomesticPurchase
		month   Month
	}{
		{"bought while active, received after the return", []VATStatus{returnFrom("2026-10-01")}, bought("FV/P/1", "2026-09-28", "2026-10-03"), october},
		{"bought while exempt, received after the loss", []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-10-01", VATCauseLimit)}, bought("FV/P/2", "2026-09-28", "2026-10-03"), october},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := limitBooks(t, c.records)
			in.DomesticPurchases = append(in.DomesticPurchases, StoredDomesticPurchase{Invoice: c.p})
			l := Replay(in, nil, nil)
			v, _ := l.VAT(c.month)
			assert.Empty(t, v.PurchaseRows)
			assert.Contains(t, problemsOfKindText(l, KindVATDeductionLost), "its VAT of 23.00 PLN is not deducted")
		})
	}

	p := bought("FV/P/3", "2026-10-05", "2026-10-05")
	nov := NewMonth(2026, time.November)
	p.DeductIn = &nov
	in := limitBooks(t, []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-10-20", VATCauseLimit)})
	in.DomesticPurchases = append(in.DomesticPurchases, StoredDomesticPurchase{Invoice: p})
	l := Replay(in, nil, nil)
	v, _ := l.VAT(nov)
	assert.Empty(t, v.PurchaseRows, "deduct_in moves the month, not the day the purchase was made")
	assert.Contains(t, problemsOfKindText(l, KindVATDeductionLost), "sale 2026-10-05, deduction 2026-10-05")

	ok := bought("FV/P/4", "2026-10-22", "2026-10-22")
	in = limitBooks(t, []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-10-20", VATCauseLimit)})
	in.DomesticPurchases = append(in.DomesticPurchases, StoredDomesticPurchase{Invoice: ok})
	l = Replay(in, nil, nil)
	v, _ = l.VAT(october)
	assert.Len(t, v.PurchaseRows, 1, "bought and received after the loss")
	assert.Empty(t, problemsOfKind(l, KindVATDeductionLost))
}

// a return with a VAT surplus: refunded in the last declaration before it,
// in an open month and in a closed one
func TestExemptVAT_CarryAtReturn(t *testing.T) {
	carry := func(t *testing.T) Inputs {
		in := closableInputs(t)
		accrual(&in)
		in.VATStatuses = []VATStatus{returnFrom("2026-10-01")}
		in.DomesticPurchases = append(in.DomesticPurchases, StoredDomesticPurchase{Invoice: polishPurchase(t, "FV/P/1", "2026-09-10", "23.00")})
		return in
	}
	in := carry(t)
	l := Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATStatusCarry),
		"2026-09 carries a VAT surplus of 23 PLN into 2026-10, a month of the exemption, which has no declaration to take it: refund the whole surplus with 2026-09's declaration: aga books vat-refund 2026-09 --amount 23")

	in.VATRefunds = []VATRefund{{Schema: SchemaVATRefund, Month: september, Amount: NewWholePLN(dec("23")), Days: 60, RecordedOn: mustDate("2026-10-10")}}
	l = Replay(in, nil, nil)
	assert.Empty(t, problemsOfKind(l, KindVATStatusCarry), "the open month refunds it")

	// closed with the surplus carried: the refund is recorded for the
	// closed month, which then needs its korekta
	in = carry(t)
	sep := closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Contains(t, problemsOfKindText(l, KindVATStatusCarry), "aga books vat-refund 2026-09 --amount 23 --reason ..., then file its korekta and run aga books period amend 2026-09")

	in.VATRefunds = []VATRefund{{Schema: SchemaVATRefund, Month: september, Amount: NewWholePLN(dec("23")), Days: 60, RecordedOn: mustDate("2026-10-10"), Reason: "back to the exemption"}}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, problemsOfKind(l, KindVATStatusCarry))
	assert.Contains(t, problemsOfKindText(l, KindClosedVATChanged), "refund P_54 0")
	amended, err := l.Amend(september, "the refund at the return to the exemption")
	require.NoError(t, err)
	l = Replay(in, nil, ClosedFrom([]PeriodExport{roundTrip(t, amended)}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged))
	assert.Empty(t, problemsOfKind(l, KindVATStatusCarry))
}

// VAT of a sale still pending under the cash method blocks a return
func TestExemptVAT_PendingCashAtReturn(t *testing.T) {
	in := testInputs(t) // the cash method
	in.VATStatuses = []VATStatus{returnFrom("2026-10-01")}
	in = withSale(in, polishSale(t, "FV/D/1", "2026-09-01", "2026-09-30", "1000.00", true))
	l := Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATStatusPending),
		"invoice FV/D/1 still has 230.00 PLN of VAT taxed only when paid (the cash method) on 2026-10-01, the day of the return to the exemption")

	in.Payments = append(in.Payments, Payment{Schema: SchemaPayment, Invoice: "FV/D/1", Date: mustDate("2026-09-30"), Amount: NewMoney(dec("1230.00")), Currency: "PLN", Seq: 1})
	l = Replay(in, nil, nil)
	assert.Empty(t, problemsOfKind(l, KindVATStatusPending), "paid before the return")
}

// aga next in exempt books: the month closes without JPK_V7M, VAT-UE as
// before, with what the limit leaves
func TestNextSteps_ExemptMonth(t *testing.T) {
	in := closableInputs(t)
	in.VATStatuses = []VATStatus{exemptFrom("2026-01-01")}
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-10-10"), NextOptions{})
	close := stepTitled(t, steps, "File 2026-09 and close it")
	why := strings.Join(close.Why, "\n")
	assert.Contains(t, why, "2026-09 is complete: PPE and DRA are due on 2026-10-20, VAT-UE on 2026-10-25; no JPK_V7M, as you are exempt from VAT (art. 113) all month")
	assert.Contains(t, why, "VAT exemption limit 2026: 0.00 of 240000.00 PLN counted by 2026-09-30, 240000.00 PLN left (aga books vat-limit 2026)")
	for _, c := range close.Commands {
		assert.NotContains(t, c, "jpk-v7m")
	}

	// a loss in September: its JPK_V7M lists the days with VAT
	in.VATStatuses = append(in.VATStatuses, activeFrom("2026-09-20", VATCauseLimit))
	steps = Replay(in, nil, nil).NextSteps(mustDate("2026-10-10"), NextOptions{})
	why = strings.Join(stepTitled(t, steps, "File 2026-09 and close it").Why, "\n")
	assert.Contains(t, why, "the VAT status changes on 2026-09-20 (active, limit): file the VAT-R update with the tax office, if you have not")
	assert.Contains(t, why, "2026-09 has days exempt from VAT (art. 113) and days with Polish VAT: its JPK_V7M lists the sales of the days with VAT, VAT-UE the whole month")
	assert.Contains(t, why, "JPK_V7M and VAT-UE on 2026-10-25")
}

// a month closed while exempt stays as filed: its np sale and its import,
// which no JPK_V7M lists, are not compared as changes (the closed-month
// differences and verify read K_11 and the deductions as the rows do)
func TestExemptVAT_ClosedMonthStaysFiled(t *testing.T) {
	in := closableInputs(t)
	in.VATStatuses = []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-10-20", VATCauseLimit)}
	in.Purchases = append(in.Purchases, StoredPurchase{Invoice: importOn(t, "IE-1", "2026-10-10")})
	sep := closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged), "the np sale of an exempt month as filed")
	assert.Empty(t, l.ChangedClosedMonths())

	// october, the month of the loss, closed with its import undeducted
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-11-18"), ForMonth: NewMonth(2026, time.November), Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))})
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	oct, err := l.Close(october)
	require.NoError(t, err)
	oct = roundTrip(t, oct)
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
	assert.Empty(t, problemsOfKind(l, KindClosedVATChanged), "the import of an exempt day, undeducted as filed")
	assert.Empty(t, l.ChangedClosedMonths())
}

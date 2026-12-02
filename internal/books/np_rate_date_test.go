package books

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the books' test fetches give 4.2028 on 2026-09-28 and 4.2029 on
// 2026-09-29, so the np sale of 5000.00 EUR (services to 2026-09-30) is
// 21014.00 PLN at the first and 21014.50 at the second
const (
	k11IssueRate = "21014.00"
	k11EndRate   = "21014.50"
)

// an np invoice issued strictly before its services end is converted at the
// rate before its issue date (art. 31a ust. 2); on the day they end or after,
// at the rate before that day; its tax point and month never move
func TestNPRateDate(t *testing.T) {
	tests := []struct {
		name, issued, rateDate, rateDay, k11 string
	}{
		{"issued on the 29th for a month ending on the 30th", "2026-09-29", "2026-09-29", "2026-09-28", k11IssueRate},
		{"issued on the 30th", "2026-09-30", "", "2026-09-29", k11EndRate},
		{"issued after", "2026-10-06", "", "2026-09-29", k11EndRate},
	}
	for _, buyer := range []Buyer{
		{Name: "UAB Example", Country: "LT", VATID: "LT123456789"},
		{Name: "Example Inc.", Country: "US"},
	} {
		for _, tt := range tests {
			t.Run(buyer.Country+" "+tt.name, func(t *testing.T) {
				in := testInputs(t)
				in.Sales[0].Invoice.IssueDate = mustDate(tt.issued)
				in.Sales[0].Invoice.Buyer = buyer
				l := Replay(in, nil, nil)
				s := saleOf(t, l, "FV/2026/09/001")
				require.Len(t, s.VAT, 1)
				p := s.VAT[0]
				assert.Equal(t, "2026-09-30 2026-09", p.TaxPoint.String()+" "+p.Period.String(), "the tax point stays the completion")
				if tt.rateDate == "" {
					assert.True(t, p.RateDate.IsZero())
				} else {
					assert.Equal(t, tt.rateDate, p.RateDate.String())
				}
				assert.Equal(t, tt.rateDay, p.Rate.EffectiveDate.String())
				v, ue := l.VAT(september)
				require.Len(t, v.Rows, 1)
				assert.Equal(t, tt.k11, v.Rows[0].K11.StringFixed(2))
				if buyer.Country == "LT" {
					require.Len(t, ue.Services, 1)
					assert.Equal(t, NewWholePLN(dec(tt.k11)).String(), ue.Services[0].Amount.String(), "VAT-UE sums the same PLN")
				}
				assert.Equal(t, "2026-09-29", s.PIT.Rate.EffectiveDate.String(), "PIT keeps the rate before the revenue date")
			})
		}
	}
}

// the rate date travels in the export only when it differs from the tax
// point, so the exports of invoices issued after their services end stay as
// they were
func TestNPRateDate_JSON(t *testing.T) {
	p := VATPortion{TaxPoint: mustDate("2026-09-30"), Period: september, Cause: "completion", Amount: NewMoney(dec("5000.00"))}
	out, err := json.Marshal(p)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "rate_date")
	p.RateDate = mustDate("2026-09-29")
	out, err = json.Marshal(p)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"rate_date":"2026-09-29"`)
}

// asBeforeTheRateDate makes a snapshot's rows of invoice look as aga wrote
// them before plan 3b, at the rate before the services' end: K_11 and K_12
// k11, and VAT-UE the same
func asBeforeTheRateDate(e *PeriodExport, invoice, k11 string) {
	for i, r := range e.VAT.Rows {
		if r.Invoice == invoice {
			e.VAT.Rows[i].K11, e.VAT.Rows[i].K12 = NewMoney(dec(k11)), NewMoney(dec(k11))
		}
	}
	for i := range e.VATUE.Services {
		e.VATUE.Services[i].Amount = NewWholePLN(dec(k11))
	}
}

// a month closed under the old rule with such an invoice: its K_11 moved and
// its PIT did not, so it needs no books correct decision, a recorded one is
// not needed, and amending it records a korekta of its own kind
func TestNPRateDate_ClosedUnderTheOldRule(t *testing.T) {
	in := closableInputs(t)
	in.Sales[0].Invoice.IssueDate = mustDate("2026-09-29")
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	asBeforeTheRateDate(&snap, "FV/2026/09/001", k11EndRate)
	snap = roundTrip(t, snap)

	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Equal(t, "invoice FV/2026/09/001 in 2026-09: closed with K_11 21014.50 PLN, it is 21014.00 PLN now, with no change of PIT; file a JPK_V7M korekta and the month's VAT-UE as it is now (aga books vat-ue 2026-09), then run: aga books period amend 2026-09",
		problemsOf(l, KindClosedVATChanged))
	assert.Empty(t, problemsOfKind(l, KindUnresolvedCorrection), "no books correct decision")
	change := ClassifyChange(snap, l, Replay(in, nil, ClosedFrom([]PeriodExport{snap})))
	assert.True(t, change.Logic, "the same inputs, figured by the new rule")

	decided := in
	decided.Corrections = []Correction{{Schema: SchemaCorrection, Invoice: "FV/2026/09/001", Period: september, Target: CorrectCurrent, DecidedOn: mustDate("2026-10-10"), Reason: "x"}}
	ld := Replay(decided, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, problemsOfKind(ld, KindUnresolvedCorrection), "a recorded decision stays valid and is not needed")
	assert.NotEmpty(t, problemsOf(ld, KindClosedVATChanged))

	v2, err := l.Amend(september, "the rate before the issue date")
	require.NoError(t, err)
	v2 = roundTrip(t, v2)
	require.Len(t, v2.KorektaNeeded, 1)
	k := v2.KorektaNeeded[0]
	assert.Equal(t, "FV/2026/09/001 np_vat original [jpk_v7m vat_ue] 21014.50 21014.00",
		k.Invoice+" "+k.Document+" "+k.Target+" "+fmt.Sprint(k.Declarations)+" "+k.OldPLN.StringFixed(2)+" "+k.NewPLN.StringFixed(2))
	after := Replay(in, nil, ClosedFrom(LatestSnapshots([]PeriodExport{snap, v2})))
	assert.Empty(t, problemsOfKind(after, KindClosedVATChanged))
	assert.Empty(t, after.ChangedClosedMonths())
}

// a correction of such an invoice in a later month keeps the original's
// rate, the one before its issue date
func TestNPRateDate_CorrectionKeepsTheRate(t *testing.T) {
	c := laterCorrection(t, "KOR/2026/11/001", "5555555555-20261120-0A1B2C3D4E5F-09", "2026-11-10", 1, "4000.00", "3800.00")
	c.Corrects.IssueDate = mustDate("2026-09-29")
	in := correctionInputs(t, c)
	in.Sales[0].Invoice.IssueDate = mustDate("2026-09-29")
	l := Replay(in, nil, nil)
	s := saleOf(t, l, "FV/2026/09/001")
	require.Len(t, s.Corrections, 1, problemTexts(l))
	b := s.Corrections[0]
	require.NotNil(t, b.VAT)
	require.NotNil(t, b.VAT.Rate)
	assert.Equal(t, "2026-09-28", b.VAT.Rate.EffectiveDate.String(), "the original's rate, before its issue date")
	assert.Equal(t, "-840.56", b.VAT.PLN.StringFixed(2), "-200.00 × 4.2028")
}

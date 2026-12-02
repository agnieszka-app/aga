package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// inEUR turns the domestic FV/2026/10/007 of in into an invoice in EUR at
// rate, its VAT in PLN as aga writes it: the VAT in EUR × rate, rounded
func inEUR(in *Inputs, rate string) {
	inv := &in.Sales[1].Invoice
	inv.Currency = "EUR"
	r := NewRate(dec(rate))
	inv.ExchangeRate = &r
	for i := range inv.VAT {
		v := NewMoney(RoundGrosze(inv.VAT[i].VAT.Mul(r.Decimal)))
		inv.VAT[i].VATPLN = &v
	}
}

// NBP's rate of the books' test fetches for a reference date of 2026-10-31
// (a Saturday): Friday 2026-10-30, 4.2030
const nbpOctober30 = "4.2030"

func exchangeRateNotes(l *Ledger) []string {
	var out []string
	for _, p := range l.Problems {
		if p.Kind == KindExchangeRateNote {
			out = append(out, ProblemText(p))
		}
	}
	return out
}

func TestVATRateDate(t *testing.T) {
	inv := validDomestic(t) // services 2026-10-01 to 2026-10-31
	tests := []struct {
		name   string
		issued string
		cash   bool
		want   string
	}{
		{"accrual, issued after the services end: the completion", "2026-11-02", false, "2026-10-31"},
		{"accrual, issued strictly before: the issue date", "2026-10-28", false, "2026-10-28"},
		{"accrual, issued on the day the services end: the completion", "2026-10-31", false, "2026-10-31"},
		{"cash method: the issue date, before any payment", "2026-11-02", true, "2026-11-02"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv.IssueDate = mustDate(tt.issued)
			assert.Equal(t, tt.want, inv.VATRateDate(tt.cash).String())
		})
	}
}

// the JPK row of an invoice in EUR is in PLN: the VAT in PLN as printed, the
// base converted at the printed rate; what the buyer owes stays in EUR, and
// the VAT takes no rate of its own from NBP
func TestForeignCurrencyDomestic_JPKRow(t *testing.T) {
	in := accrualDomestic(t)
	inEUR(&in, nbpOctober30)
	l := Replay(in, nil, nil)
	assert.Empty(t, exchangeRateNotes(l), "NBP's rate for the rule's date")
	for _, p := range l.Problems {
		assert.NotEqual(t, KindFXMissing, p.Kind, ProblemText(p))
	}

	v, ue := l.VAT(october)
	require.Len(t, v.Rows, 1)
	r := v.Rows[0]
	assert.Equal(t, "K_15 420.30, K_16 21.02, K_17 2101.50, K_18 168.12, K_19 4203.00, K_20 966.69", r.domestic().String())
	assert.Equal(t, "1155.83", r.domestic().VAT().StringFixed(2))
	assert.Equal(t, "1156", v.P38.StringFixed(0))
	assert.Empty(t, ue.Services)

	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, "1875.00", s.CorrectedGross().StringFixed(2), "the buyer owes the gross in EUR")
	require.Len(t, s.VAT, 1)
	assert.Equal(t, "PLN", s.VAT[0].Rate.Table, "the portion is PLN already")
	assert.Equal(t, "6724.80", s.VAT[0].PLN.StringFixed(2))

	uses := fxUses(l.Sales, l.Purchases, october)
	var listed []string
	for _, u := range uses {
		listed = append(listed, u.Currency+" "+u.EffectiveDate.String()+" "+strings.Join(u.UsedFor, ","))
	}
	assert.Equal(t, []string{"EUR 2026-10-30 pit"}, listed, "the EUR rate PIT used, and no identity rate for the VAT")

	model, err := l.JPKV7MModel(october)
	require.NoError(t, err)
	assert.NotNil(t, model)
}

// a printed rate the books cannot take as it stands is a note, never a
// refusal; the month's filings are written and the note never blocks
func TestForeignCurrencyDomestic_RateNotes(t *testing.T) {
	t.Run("not NBP's rate", func(t *testing.T) {
		in := accrualDomestic(t)
		inEUR(&in, "4.2100") // an ECB-like rate, its VAT in PLN consistent
		l := Replay(in, nil, nil)
		notes := exchangeRateNotes(l)
		require.Len(t, notes, 1)
		assert.Contains(t, notes[0], "the invoice's rate 4.2100 is not NBP's 4.2030 of 2026-10-30")
		assert.Contains(t, notes[0], "the last before 2026-10-31; the books take the invoice as printed")
		v, _ := l.VAT(october)
		require.Len(t, v.Rows, 1)
		assert.Equal(t, "4210.00", v.Rows[0].K19.StringFixed(2), "as printed")
		assert.Empty(t, l.JPKV7MBlockers(october))
		assert.True(t, IsNote(KindExchangeRateNote))
		assert.NotEmpty(t, l.cashMarkerNotes(october), "the close step says it")
	})
	t.Run("no rate printed", func(t *testing.T) {
		in := accrualDomestic(t)
		inEUR(&in, nbpOctober30)
		in.Sales[1].Invoice.ExchangeRate = nil
		l := Replay(in, nil, nil)
		notes := exchangeRateNotes(l)
		require.Len(t, notes, 1)
		assert.Contains(t, notes[0], "the invoice prints no exchange rate (KursWaluty)")
		v, _ := l.VAT(october)
		require.Len(t, v.Rows, 1)
		assert.Equal(t, "4203.00", v.Rows[0].K19.StringFixed(2), "1000.00 × 966.69 / 230.00")
	})
	t.Run("a rate that does not give the VAT in PLN", func(t *testing.T) {
		in := accrualDomestic(t)
		inEUR(&in, nbpOctober30)
		pln23 := NewMoney(dec("980.00")) // the VAT from another, full rate
		in.Sales[1].Invoice.VAT[0].VATPLN = &pln23
		l := Replay(in, nil, nil)
		notes := exchangeRateNotes(l)
		require.Len(t, notes, 1)
		assert.Contains(t, notes[0], "the invoice's rate 4.2030 does not give its VAT in PLN at 23%")
		v, _ := l.VAT(october)
		require.Len(t, v.Rows, 1)
		assert.Equal(t, "K_15 420.30, K_16 21.02, K_17 2101.50, K_18 168.12, K_19 4260.87, K_20 980.00", v.Rows[0].domestic().String(),
			"the base at 23% from the VAT in PLN, 1000.00 × 980.00 / 230.00; the others at the rate")
	})
	t.Run("a month carrying the note closes", func(t *testing.T) {
		in := accrualDomestic(t)
		inEUR(&in, "4.2100")
		l := Replay(in, nil, nil)
		sept := closeMonth(t, l, september, "c1")
		l = Replay(in, nil, ClosedFrom([]PeriodExport{sept}))
		oct := closeMonth(t, l, october, "c2")
		for _, p := range oct.Problems {
			assert.NotEqual(t, KindExchangeRateNote, p.Kind, "the snapshot carries no note")
		}
		l = Replay(in, nil, ClosedFrom([]PeriodExport{sept, oct}))
		assert.Empty(t, exchangeRateNotes(l), "a closed month with no difference carries no standing note")
	})
}

// the rate the printed one is compared with is asked for the rule's date;
// without it the books cannot tell, a missing rate like any other
func TestForeignCurrencyDomestic_RateNotFetched(t *testing.T) {
	in := cashDomestic(t, BuyerActive)
	inEUR(&in, nbpOctober30)
	in.Sales[1].Invoice.IssueDate = mustDate("2026-11-25") // after the fetches end
	l := Replay(in, nil, nil)
	assert.Contains(t, l.NeededFXDates()["EUR"], mustDate("2026-11-25"))
	var missing []string
	for _, p := range l.Problems {
		if p.Kind == KindFXMissing {
			missing = append(missing, ProblemText(p))
		}
	}
	assert.Contains(t, strings.Join(missing, "\n"), "EUR rate for 2026-11-25")
}

// a sale with payments is booked as one without: the books share them
func TestForeignCurrencyDomestic_BookedWithPayments(t *testing.T) {
	in := accrualDomestic(t)
	inEUR(&in, nbpOctober30)
	in.Payments = []Payment{{Schema: SchemaPayment, Invoice: "FV/2026/10/007", Date: mustDate("2026-11-10"), Amount: NewMoney(dec("1875.00")), Currency: "EUR", Seq: 1}}
	l := Replay(in, nil, nil)
	assert.NotContains(t, problemTexts(l), "is not booked by this version yet")
	s := saleOf(t, l, "FV/2026/10/007")
	require.Len(t, s.FXDifferences, 1)
	assert.Equal(t, "1600.00", s.FXDifferences[0].Amount.StringFixed(2), "the difference of the payment's net, not of the gross")
}

// a PLN sale is as it was: its figures, its rows and its rates
func TestForeignCurrencyDomestic_PLNUnchanged(t *testing.T) {
	l := Replay(accrualDomestic(t), nil, nil)
	v, _ := l.VAT(october)
	require.Len(t, v.Rows, 1)
	assert.Equal(t, "K_15 100.00, K_16 5.00, K_17 500.00, K_18 40.00, K_19 1000.00, K_20 230.00", v.Rows[0].domestic().String())
	assert.Empty(t, exchangeRateNotes(l))
	for _, p := range l.pendingIn(october) {
		assert.Equal(t, "PLN", p.Currency)
	}
}

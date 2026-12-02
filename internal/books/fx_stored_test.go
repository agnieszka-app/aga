package books

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaymentFXDifference_RoundTrip(t *testing.T) {
	plain := `{"schema":"payment/v1","invoice":"FV/2026/09/001","date":"2026-10-14","amount":"5000.00","currency":"EUR","seq":1}`
	p, err := Decode[Payment]([]byte(plain))
	require.NoError(t, err)
	assert.Nil(t, p.FXDifference)
	b, err := json.Marshal(p)
	require.NoError(t, err)
	assert.JSONEq(t, plain, string(b), "a payment without a block saves as before")

	stored := `{"schema":"payment/v1","invoice":"FV/2026/09/001","date":"2026-10-14","amount":"5000.00","currency":"EUR","seq":1,
	  "fx_difference":{"rate":{"table":"199/A/NBP/2026","effective_date":"2026-10-13","rate":"4.2013"},"pln":"21006.50","difference":"-9.50","set_by":"app"}}`
	p, err = Decode[Payment]([]byte(stored))
	require.NoError(t, err)
	require.NotNil(t, p.FXDifference)
	assert.Equal(t, "-9.50", p.FXDifference.Difference.StringFixed(2))
	assert.Empty(t, p.Validate())
	b, err = json.Marshal(p)
	require.NoError(t, err)
	assert.JSONEq(t, stored, string(b))
}

func TestPaymentFXDifference_Validate(t *testing.T) {
	rate := FXRate{Table: "199/A/NBP/2026", EffectiveDate: mustDate("2026-10-13"), Rate: Rate{dec("4.2013")}}
	pln := NewMoney(dec("21006.50"))
	cases := []struct {
		name string
		edit func(p *Payment)
		want string
	}{
		{"app without rate", func(p *Payment) { p.FXDifference = &PaymentFXDifference{SetBy: SetByApp, PLN: &pln} }, "fx_difference set by aga needs its rate and pln"},
		{"app without pln", func(p *Payment) { p.FXDifference = &PaymentFXDifference{SetBy: SetByApp, Rate: &rate} }, "fx_difference set by aga needs its rate and pln"},
		{"user without reason", func(p *Payment) { p.FXDifference = &PaymentFXDifference{SetBy: SetByUser, Reason: " "} }, "fx_difference set by you needs a reason"},
		{"unknown set_by", func(p *Payment) { p.FXDifference = &PaymentFXDifference{SetBy: "bank", Reason: "x"} }, `fx_difference set_by "bank" is not supported, expected "app" or "user"`},
		{"PLN payment", func(p *Payment) {
			p.Currency = "PLN"
			p.FXDifference = &PaymentFXDifference{SetBy: SetByUser, Reason: "x"}
		}, "fx_difference is only for a sale payment in a foreign currency"},
		{"purchase payment", func(p *Payment) {
			p.Document, p.Supplier = DocumentPurchase, "acme"
			p.FXDifference = &PaymentFXDifference{SetBy: SetByUser, Reason: "x"}
		}, "fx_difference is only for a sale payment in a foreign currency"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := pay("FV/2026/09/001", "2026-10-14", "5000.00", 1)
			c.edit(&p)
			probs := p.Validate()
			require.Len(t, probs, 1)
			assert.Contains(t, probs[0].String(), c.want)
		})
	}

	ok := pay("FV/2026/09/001", "2026-10-14", "5000.00", 1)
	ok.FXDifference = &PaymentFXDifference{SetBy: SetByUser, Reason: "booked by the previous bookkeeping"}
	assert.Empty(t, ok.Validate(), "a skip needs only its reason")
}

// storedFX gives every sale payment of in without a block the block aga
// computes for it, as books fx-fetch does
func storedFX(in Inputs) Inputs {
	l := Replay(in, nil, nil)
	out := in
	out.Payments = append([]Payment(nil), in.Payments...)
	for i, p := range out.Payments {
		if p.FXDifference != nil || p.ForPurchase() {
			continue
		}
		if b, ok := l.ComputedFXDifference(in.FX, p.Invoice, p); ok {
			out.Payments[i].FXDifference = &b
		}
	}
	return out
}

func kindsOf(probs []Problem) []string {
	var out []string
	for _, p := range probs {
		out = append(out, p.Kind+" "+p.Period)
	}
	return out
}

func TestStoredFX_FallbackAndAppBlocks(t *testing.T) {
	in := closableInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}

	// no block: the difference as computed, and a problem in the open month
	l := Replay(in, nil, nil)
	assert.Equal(t, []string{"fx_not_stored 2026-10"}, kindsOf(l.Problems))
	require.Len(t, l.Sales[0].FXDifferences, 1)
	assert.Equal(t, "-8.00", l.Sales[0].FXDifferences[0].Difference.StringFixed(2))
	assert.Empty(t, l.Sales[0].FXDifferences[0].SetBy)
	sep := closeMonth(t, l, september, "c1")
	_, err := Replay(in, nil, ClosedFrom([]PeriodExport{sep})).Close(october)
	assert.ErrorContains(t, err, "exchange difference of the payment of 2026-10-14 not stored yet (run: aga books fx-fetch)")

	// aga's block: the same figure, nothing to fix
	stored := storedFX(in)
	l = Replay(stored, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, l.Problems)
	assert.Equal(t, SetByApp, l.Sales[0].FXDifferences[0].SetBy)
	oct := closeMonth(t, l, october, "c2")

	// a closed month needs no block: the computation equals its snapshot
	after := Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
	assert.Empty(t, after.Problems)
	assert.Empty(t, after.diffs)

	// a stale aga block: the computation wins, as a problem while open
	stale := storedFX(in)
	stale.Payments[0].FXDifference.Difference = NewMoney(dec("-9.00"))
	l = Replay(stale, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Equal(t, []string{"fx_stale 2026-10"}, kindsOf(l.Problems))
	assert.Contains(t, l.Problems[0].String(), "is stored as -9.00; aga now computes -8.00 (run: aga books fx-fetch)")
	assert.Equal(t, "-8.00", l.Sales[0].FXDifferences[0].Difference.StringFixed(2))
	// and silently once closed, so a real change still reaches the correction flow
	after = Replay(stale, nil, ClosedFrom([]PeriodExport{sep, oct}))
	assert.Empty(t, after.Problems)
	assert.Empty(t, after.diffs)
}

func TestStoredFX_MissingRateIsOneProblem(t *testing.T) {
	in := testInputs(t)
	// no rate fetched for 24 November
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-11-25", "5000", 1)}
	assert.Equal(t, []string{"fx_missing 2026-11"}, kindsOf(Replay(in, nil, nil).Problems), "not also fx_not_stored")
}

func TestStoredFX_SetByUser(t *testing.T) {
	in := closableInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}
	in.Payments[0].FXDifference = &PaymentFXDifference{Difference: NewMoney(dec("0")), SetBy: SetByUser, Reason: "booked by the previous bookkeeping"}

	l := Replay(in, nil, nil)
	assert.Equal(t, "5000.00", l.Sales[0].Paid.StringFixed(2), "the invoice is paid")
	assert.Equal(t, []string{"fx_set_by_user_differs 2026-10"}, kindsOf(l.Problems))
	assert.Contains(t, l.Problems[0].String(), "is set by you to 0.00; aga computes -8.00")
	assert.Empty(t, l.Export(october).Register, "a skipped difference books nothing")
	assert.Empty(t, l.Export(october).FX, "and uses no rate")
	data, err := json.Marshal(l.Sales[0].FXDifferences[0])
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"rate":{`)
	assert.NotContains(t, string(data), `"pln"`)
	assert.Contains(t, string(data), `"set_by":"user","reason":"booked by the previous bookkeeping"`)

	// the note never blocks, and stays out of the snapshot
	sep := closeMonth(t, l, september, "c1")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})), october, "c2")
	assert.Empty(t, oct.Problems)

	// an own amount is an ordinary line, split by rate
	mixed := mixedInputs(t)
	mixed.Payments[0].FXDifference = &PaymentFXDifference{Difference: NewMoney(dec("-14.20")), SetBy: SetByUser, Reason: "bank rate"}
	reg := Replay(mixed, nil, nil).Export(october).Register
	require.Len(t, reg, 1)
	assert.Equal(t, "DW/RK/P/FV/2026/09/001", reg[0].Document)
	assert.Equal(t, []string{"0.12=-11.36", "0.085=-2.84"}, parts(reg[0].Parts()))
}

func TestStoredFX_PreStartInvoiceSetByUserNeedsNoRate(t *testing.T) {
	in := startInputs(t, october)
	in.FX = nil
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}
	assert.NotEmpty(t, Replay(in, nil, nil).Problems, "aga needs the September rate to compute it")

	in.Payments[0].FXDifference = &PaymentFXDifference{Difference: NewMoney(dec("-14.20")), SetBy: SetByUser, Reason: "bank rate"}
	l := Replay(in, nil, nil)
	assert.Empty(t, l.Problems)
	assert.Equal(t, "-14.20", l.Export(october).PIT.Revenue.StringFixed(2))
}

func TestStoredFX_NumberingAfterAClosedSkip(t *testing.T) {
	in := closableInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "2000", 1), pay("FV/2026/09/001", "2026-11-12", "3000", 1)}
	in = storedFX(in)
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})), october, "c2")
	require.Equal(t, "DW/RK/P/FV/2026/09/001", oct.Register[0].Document)

	// October's difference is dropped after it was filed: November keeps /2
	in.Payments[0].FXDifference = &PaymentFXDifference{Difference: NewMoney(dec("0")), SetBy: SetByUser, Reason: "booked elsewhere"}
	nov := Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct})).Export(november).Register
	require.Len(t, nov, 1)
	assert.Equal(t, "DW/RK/P/FV/2026/09/001/2", nov[0].Document, "a filed number is never reused")
}

func TestStoredFX_Output(t *testing.T) {
	in := closableInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}

	// not stored: the fx-fetch step says so
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-10-20"), NextOptions{})
	fetch := stepTitled(t, steps, "Fetch the NBP exchange rates")
	assert.Equal(t, []string{"invoice FV/2026/09/001: exchange difference of the payment of 2026-10-14 not stored yet (run: aga books fx-fetch)"}, fetch.Why)
	for _, s := range steps {
		assert.NotEqual(t, "Fix the problems in the books", s.Title)
	}

	// set by you: a line in period show, a note without a command in aga next
	in.Payments[0].FXDifference = &PaymentFXDifference{Difference: NewMoney(dec("0")), SetBy: SetByUser, Reason: "booked elsewhere"}
	l := Replay(in, nil, nil)
	var out bytes.Buffer
	WriteSummary(&out, l.Export(october))
	assert.Contains(t, out.String(), "  no entries\n  exchange difference of FV/2026/09/001 (payment 2026-10-14) set by you: none — booked elsewhere (aga computes -8.00)\n")
	note := stepTitled(t, l.NextSteps(mustDate("2026-10-20"), NextOptions{}), "Fix the problems in the books")
	assert.Equal(t, []string{"invoice FV/2026/09/001: exchange difference of the payment of 2026-10-14 is set by you to 0.00; aga computes -8.00"}, note.Why)
	assert.Empty(t, note.Commands, "a note asks for nothing")

	in.Payments[0].FXDifference = &PaymentFXDifference{Difference: NewMoney(dec("-8.00")), SetBy: SetByUser, Reason: "checked"}
	out.Reset()
	WriteSummary(&out, Replay(in, nil, nil).Export(october))
	assert.Contains(t, out.String(), "set by you: -8.00 — checked\n", "no hint when aga agrees")
}

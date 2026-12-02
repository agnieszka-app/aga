package books

import (
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// steppedRates gives currency the rate before on every weekday of autumn
// 2026 until step, and after from step on
func steppedRates(currency, before, after, step string) FXRates {
	f := flatRates(currency, before)
	for i, r := range f.Rates {
		if !r.EffectiveDate.Before(mustDate(step)) {
			f.Rates[i].Rate = NewRate(dec(after))
		}
	}
	return f
}

func TestRate_KeepsItsDecimals(t *testing.T) {
	for in, want := range map[string]string{
		"4.2029":     `"4.2029"`,
		"4.2":        `"4.2000"`,
		"4.20290":    `"4.2029"`,
		"0.025589":   `"0.025589"`,
		"0.00022236": `"0.00022236"`,
		"0.003036":   `"0.003036"`,
		"1":          `"1.0000"`,
	} {
		b, err := json.Marshal(NewRate(dec(in)))
		require.NoError(t, err)
		assert.Equal(t, want, string(b), in)
	}
}

// one month with sales in EUR, USD and JPY: a rate fetch per currency, PLN
// amounts at each currency's rate, and exchange differences of payments in
// USD and JPY
func TestCurrencies_EURUSDAndJPY(t *testing.T) {
	in := testInputs(t)
	in.Sales = append(in.Sales,
		npSale(t, "FV/2026/09/002", "USD", "1000", Buyer{Name: "Example Inc.", Country: "US"}, ""),
		npSale(t, "FV/2026/09/003", "JPY", "500000", Buyer{Name: "Example KK", Country: "JP"}, ""))
	in.FX = append(in.FX, steppedRates("USD", "4.0000", "4.1000", "2026-10-01"), steppedRates("JPY", "0.025589", "0.026000", "2026-10-01"))
	in.Payments = []Payment{
		{Schema: SchemaPayment, Invoice: "FV/2026/09/002", Date: mustDate("2026-10-14"), Amount: NewMoney(dec("1000")), Currency: "USD", Seq: 1},
		{Schema: SchemaPayment, Invoice: "FV/2026/09/003", Date: mustDate("2026-10-14"), Amount: NewMoney(dec("500000")), Currency: "JPY", Seq: 1},
	}

	needed := Replay(in, nil, nil).NeededFXDates()
	var currencies []string
	for c := range needed {
		currencies = append(currencies, c)
	}
	sort.Strings(currencies)
	assert.Equal(t, []string{"EUR", "JPY", "USD"}, currencies, "a rate fetch per currency")

	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, joinProblems(l.Problems))
	pln := map[string]string{}
	diff := map[string]string{}
	for _, s := range l.Sales {
		pln[s.Invoice.Number] = s.PIT.PLN.StringFixed(2)
		for _, d := range s.FXDifferences {
			diff[s.Invoice.Number] = d.Difference.StringFixed(2)
		}
	}
	assert.Equal(t, map[string]string{"FV/2026/09/001": "21014.50", "FV/2026/09/002": "4000.00", "FV/2026/09/003": "12794.50"}, pln)
	assert.Equal(t, map[string]string{"FV/2026/09/002": "100.00", "FV/2026/09/003": "205.50"}, diff, "1000 × 0.1; 500000 × 0.000411")
	assert.Equal(t, "305.50", l.Export(october).PIT.Revenue.StringFixed(2), "both differences are October revenue")
}

// an IDR and a KRW rate keep every decimal NBP gives through the fetch's
// file, its load, the replay, the period snapshot and its reload
func TestCurrencies_RatesWithManyDecimals(t *testing.T) {
	in := testInputs(t)
	in.Sales = append(in.Sales,
		npSale(t, "FV/2026/09/002", "IDR", "100000000", Buyer{Name: "PT Contoh", Country: "ID"}, ""),
		npSale(t, "FV/2026/09/003", "KRW", "10000000", Buyer{Name: "Example Co.", Country: "KR"}, ""))
	for _, f := range []FXRates{flatRates("IDR", "0.00022236"), flatRates("KRW", "0.003036")} {
		b, err := MarshalDocument(f)
		require.NoError(t, err)
		back, err := Decode[FXRates](b)
		require.NoError(t, err)
		assert.Equal(t, f.Rates[0].Rate.String(), back.Rates[0].Rate.String(), f.Currency)
		in.FX = append(in.FX, back)
	}
	l := Replay(in, nil, nil)
	require.Empty(t, joinProblems(l.Problems))
	v, _ := l.VAT(september)
	assert.Equal(t, "22236.00", rowOf(t, v.Rows, "FV/2026/09/002").K11.StringFixed(2), "100000000 × 0.00022236; 4 decimals would give 22000.00")
	assert.Equal(t, "30360.00", rowOf(t, v.Rows, "FV/2026/09/003").K11.StringFixed(2))

	snap := closeMonth(t, Replay(withKSeF(in), nil, nil), september, "c1")
	rates := map[string]string{}
	for _, fx := range snap.FX {
		rates[fx.Currency] = fx.Rate.Text()
	}
	assert.Equal(t, "0.00022236", rates["IDR"])
	assert.Equal(t, "0.003036", rates["KRW"])
	assert.Equal(t, "4.2029", rates["EUR"])
	after := Replay(withKSeF(in), nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, after.ChangedClosedMonths(), "the reloaded snapshot matches the books")
}

// withKSeF gives every sale of in a KSeF number and pays September's ZUS,
// so its month closes
func withKSeF(in Inputs) Inputs {
	out := in
	out.KSeF = nil
	for i, s := range in.Sales {
		out.KSeF = append(out.KSeF, KSeFNumber{Invoice: s.Invoice.Number, KSeFNumber: "K-" + string(rune('1'+i)), RecordedOn: mustDate("2026-10-06")})
	}
	out.ZUS = []ZUSPayment{{Date: mustDate("2026-10-18"), ForMonth: october, Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))}}
	return out
}

// a closed EUR month's snapshot is written byte for byte as before: its
// rates keep 4 decimals
func TestCurrencies_EURSnapshotUnchanged(t *testing.T) {
	snap := closeMonth(t, Replay(closableInputs(t), nil, nil), september, "c1")
	b, err := MarshalExport(snap)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"rate": "4.2029"`)
	again, err := MarshalExport(roundTrip(t, snap))
	require.NoError(t, err)
	assert.Equal(t, string(b), string(again))
}

func TestCurrencies_Refusals(t *testing.T) {
	// a missing USD rate blocks the close, naming USD
	in := closableInputs(t)
	in.Sales = append(in.Sales, npSale(t, "FV/2026/09/002", "USD", "1000", Buyer{Name: "Example Inc.", Country: "US"}, ""))
	in.KSeF = append(in.KSeF, KSeFNumber{Invoice: "FV/2026/09/002", KSeFNumber: "K-2", RecordedOn: mustDate("2026-10-06")})
	_, err := Replay(in, nil, nil).Close(september)
	assert.ErrorContains(t, err, "USD rate for 2026-09-30: not fetched yet (run: aga books fx-fetch)")

	// a payment in USD of an invoice in EUR
	in = testInputs(t)
	in.Payments = []Payment{{Schema: SchemaPayment, Invoice: "FV/2026/09/001", Date: mustDate("2026-10-14"), Amount: NewMoney(dec("5000")), Currency: "USD", Seq: 1}}
	assert.Contains(t, joinProblems(Replay(in, nil, nil).Problems), "payment of 2026-10-14 is in USD, the invoice in EUR")
}

// a currency NBP no longer publishes, such as BGN since Bulgaria joined the
// euro, replays from the rates stored when it was
func TestCurrencies_DroppedCurrencyReplays(t *testing.T) {
	in := testInputs(t)
	sale := npSale(t, "FV/2025/12/001", "BGN", "2000", Buyer{Name: "Example EOOD", Country: "BG", VATID: "BG123456789"}, "")
	sale.Invoice.ServicePeriod = Period{From: mustDate("2025-12-01"), To: mustDate("2025-12-31")}
	sale.Invoice.IssueDate, sale.Meta.ImportedOn = mustDate("2025-12-31"), mustDate("2026-01-05")
	in.Sales = []StoredSale{sale}
	bgn := FXRates{Schema: SchemaFXRates, Source: "nbp", Currency: "BGN", Covered: Period{From: mustDate("2025-12-01"), To: mustDate("2025-12-31")}}
	for d := mustDate("2025-12-01"); !d.After(mustDate("2025-12-31")); d = d.AddDays(1) {
		if wd := d.Time().Weekday(); wd != time.Saturday && wd != time.Sunday {
			bgn.Rates = append(bgn.Rates, FXRate{Table: tableNo(len(bgn.Rates) + 1), EffectiveDate: d, Rate: NewRate(dec("2.1500"))})
		}
	}
	in.FX = []FXRates{bgn}
	in.Settings.Periods[0].From = NewMonth(2025, time.December)
	l := Replay(in, nil, nil)
	assert.Empty(t, problemsOfKind(l, KindFXMissing))
	v, ue := l.VAT(NewMonth(2025, time.December))
	require.Len(t, v.Rows, 1)
	assert.Equal(t, "4300.00", v.Rows[0].K11.StringFixed(2))
	require.Len(t, ue.Services, 1)
}

package books

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func registerInputs(t *testing.T) Inputs {
	t.Helper()
	in := testInputs(t)
	in.Adjustments = []RegisterAdjustment{adjustment("2026-11-15", "FV/2026/08/003", "-120.00")}
	return in
}

func TestRegisterYear(t *testing.T) {
	l := Replay(registerInputs(t), nil, nil)
	require.Empty(t, l.Problems)

	e := l.RegisterYear(2026, EntryDateImport)
	assert.Equal(t, SchemaRegister, e.Schema)
	assert.Equal(t, 2026, e.Year)
	assert.Nil(t, e.Period)
	assert.Nil(t, e.Opening)
	assert.Equal(t, l.Settings.TaxpayerNIP, e.TaxpayerNIP)

	require.Len(t, e.Months, 3, "October has no entries but is printed between September and November")
	assert.Equal(t, []string{"2026-09", "2026-10", "2026-11"}, []string{e.Months[0].Period.String(), e.Months[1].Period.String(), e.Months[2].Period.String()})
	assert.Equal(t, "21014.50", e.Months[0].Totals.Total.StringFixed(2))
	assert.Empty(t, e.Months[1].Entries)
	assert.Equal(t, "0.00", e.Months[1].Totals.Total.StringFixed(2))
	assert.Equal(t, "-120.00", e.Months[2].Totals.Total.StringFixed(2))
	assert.Equal(t, "21014.50", e.Months[1].YTDTotal.StringFixed(2))
	assert.Equal(t, "20894.50", e.Months[2].YTDTotal.StringFixed(2))

	assert.Equal(t, "20894.50", e.Totals.Total.StringFixed(2))
	require.Len(t, e.Totals.ByRate, 1)
	assert.Equal(t, "0.12", e.Totals.ByRate[0].Rate.String())

	assert.Empty(t, l.RegisterYear(2025, EntryDateImport).Months)
	assert.Empty(t, l.RegisterYear(2027, EntryDateImport).Months)
}

func TestRegisterYear_ClosedMonths(t *testing.T) {
	in := registerInputs(t)
	frozen := []RegisterEntry{{LP: 1, EntryDate: mustDate("2026-10-06"), RevenueDate: mustDate("2026-09-30"), Document: "FV/2026/09/001", Rate: in.Settings.RyczaltRate, Amount: NewMoney(dec("21000.00"))}}
	l := Replay(in, nil, []Closed{{Month: september, Version: 2, Register: frozen}})

	e := l.RegisterYear(2026, EntryDateImport)
	require.Len(t, e.Months, 3)
	assert.Equal(t, StatusClosed, e.Months[0].Status)
	assert.Equal(t, 2, e.Months[0].Version)
	assert.Equal(t, "21000.00", e.Months[0].Totals.Total.StringFixed(2), "a closed month keeps its filed lines")
	assert.Equal(t, StatusOpen, e.Months[1].Status)
	assert.Zero(t, e.Months[1].Version)
}

func TestRegisterMonthExport(t *testing.T) {
	l := Replay(registerInputs(t), nil, nil)

	e, err := l.RegisterMonthExport(november, EntryDateImport)
	require.NoError(t, err)
	require.NotNil(t, e.Period)
	assert.Equal(t, "2026-11", e.Period.String())
	require.Len(t, e.Months, 1)
	assert.Equal(t, "-120.00", e.Totals.Total.StringFixed(2))
	assert.Equal(t, "20894.50", e.Months[0].YTDTotal.StringFixed(2), "the year to date counts the months before")
}

func TestRegister_Opening(t *testing.T) {
	in := startInputs(t, october)
	in.Opening.RegisterLastLP = 14
	in.Opening.YTDRevenue = NewMoney(dec("126000.00"))
	in.Adjustments = []RegisterAdjustment{adjustment("2026-10-15", "FV/2026/08/003", "-120.00")}
	l := Replay(in, nil, nil)
	require.Empty(t, l.Problems)

	e := l.RegisterYear(2026, EntryDateImport)
	require.NotNil(t, e.Opening)
	assert.Equal(t, RegisterOpening{Start: october, LastLP: 14, YTDRevenue: NewMoney(dec("126000.00"))}, *e.Opening)
	require.Len(t, e.Months, 1, "the months before the start are outside the books")
	assert.Equal(t, 15, e.Months[0].Entries[0].LP)
	assert.Equal(t, "125880.00", e.Months[0].YTDTotal.StringFixed(2))
	assert.Equal(t, "-120.00", e.Totals.Total.StringFixed(2), "the totals are of the exported months only")

	_, err := l.RegisterMonthExport(september, EntryDateImport)
	assert.ErrorContains(t, err, "before the books start")
}

func TestRegisterTotals_PerRate(t *testing.T) {
	entry := func(rate, amount string) RegisterEntry {
		return RegisterEntry{Rate: NewFraction(dec(rate)), Amount: NewMoney(dec(amount))}
	}
	got := registerTotals([]RegisterEntry{entry("0.085", "100.00"), entry("0.12", "200.00"), entry("0.085", "50.50")})
	assert.Equal(t, "350.50", got.Total.StringFixed(2))
	require.Len(t, got.ByRate, 2)
	assert.Equal(t, "0.12", got.ByRate[0].Rate.String(), "highest rate first")
	assert.Equal(t, "200.00", got.ByRate[0].Amount.StringFixed(2))
	assert.Equal(t, "150.50", got.ByRate[1].Amount.StringFixed(2))

	empty := registerTotals(nil)
	assert.Empty(t, empty.ByRate)
	assert.Equal(t, "0.00", empty.Total.StringFixed(2))
}

func TestWriteRegister(t *testing.T) {
	var buf bytes.Buffer
	WriteRegister(&buf, Replay(registerInputs(t), nil, nil).RegisterYear(2026, EntryDateImport))
	out := buf.String()
	assert.Contains(t, out, "EWIDENCJA PRZYCHODÓW 2026")
	assert.Contains(t, out, "2026-10 (open)\n  no entries\n")
	assert.Contains(t, out, "FV/2026/09/001")
	assert.Contains(t, out, "  year to date: 20894.50\n")
	assert.Contains(t, out, "\ntotal: 20894.50\n")
}

// the schema and the Go export must agree on the fields
func TestRegisterExport_MatchesSchema(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/register.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required   []string       `json:"required"`
		Properties map[string]any `json:"properties"`
		Defs       struct {
			Entry struct {
				Properties map[string]any `json:"properties"`
			} `json:"entry"`
			PIT struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"pit"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	month := schema.Properties["months"].(map[string]any)["items"].(map[string]any)
	monthRequired := month["required"].([]any)
	monthProps := month["properties"].(map[string]any)

	in := startInputs(t, october)
	in.Adjustments = []RegisterAdjustment{adjustment("2026-10-15", "FV/2026/08/003", "-120.00")}
	l := Replay(in, nil, nil)
	monthly, err := l.RegisterMonthExport(october, EntryDateImport)
	require.NoError(t, err)

	for name, e := range map[string]RegisterExport{"year": l.RegisterYear(2026, EntryDateImport), "month": monthly} {
		t.Run(name, func(t *testing.T) {
			b, err := MarshalRegister(e)
			require.NoError(t, err)
			var doc map[string]any
			require.NoError(t, json.Unmarshal(b, &doc))
			for _, field := range schema.Required {
				assert.Contains(t, doc, field)
			}
			for field := range doc {
				assert.Contains(t, schema.Properties, field)
			}
			m := doc["months"].([]any)[0].(map[string]any)
			for _, field := range monthRequired {
				assert.Contains(t, m, field)
			}
			for field := range m {
				assert.Contains(t, monthProps, field)
			}
			for field := range m["entries"].([]any)[0].(map[string]any) {
				assert.Contains(t, schema.Defs.Entry.Properties, field)
			}
			pit := m["pit"].(map[string]any)
			for _, field := range schema.Defs.PIT.Required {
				assert.Contains(t, pit, field)
			}
			for field := range pit {
				assert.Contains(t, schema.Defs.PIT.Properties, field)
			}
		})
	}
}

func TestRegisterLines_KindsAndInvoiceColumns(t *testing.T) {
	in := closableInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}
	in.Adjustments = []RegisterAdjustment{adjustment("2026-10-20", "FV/2026/09/001", "-1.00")}
	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, l.Problems)

	sep := l.RegisterYear(2026, EntryDateImport).Months[0].Entries
	require.Len(t, sep, 1)
	assert.Equal(t, LineInvoice, sep[0].Kind)
	assert.Equal(t, "K-1", sep[0].KSeFNumber)
	assert.Equal(t, "LT123456789", sep[0].BuyerTaxID)
	assert.Equal(t, "2026-10-06", sep[0].EntryDate.String(), "the import date")

	oct := l.RegisterYear(2026, EntryDateImport).Months[1].Entries
	require.Len(t, oct, 2)
	assert.Equal(t, LineFXDifference, oct[0].Kind)
	assert.Empty(t, oct[0].KSeFNumber, "an internal document has no KSeF number")
	assert.Empty(t, oct[0].BuyerTaxID)
	assert.Equal(t, LineAdjustment, oct[1].Kind, "an adjustment naming an invoice is still an adjustment")
	assert.Empty(t, oct[1].KSeFNumber)

	revenue := l.RegisterYear(2026, EntryDateRevenue)
	assert.Equal(t, EntryDateRevenue, revenue.EntryDates)
	assert.Equal(t, "2026-09-30", revenue.Months[0].Entries[0].EntryDate.String(), "the revenue date")
	assert.Equal(t, "2026-10-06", l.Register[2026][0].EntryDate.String(), "the books keep the import date")
}

func TestRegisterLines_ClosedMonths(t *testing.T) {
	in := closableInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000", 1)}
	period := september
	legacyFX := RegisterEntry{LP: 2, EntryDate: mustDate("2026-10-14"), RevenueDate: mustDate("2026-10-14"), Document: "FV/2026/09/001",
		Rate: in.Settings.RyczaltRate, Amount: NewMoney(dec("-8.00")), Notes: "różnice kursowe FV/2026/09/001 (wpłata 2026-10-14)"}
	correction := RegisterEntry{LP: 3, EntryDate: mustDate("2026-10-20"), RevenueDate: mustDate("2026-10-20"), Document: "FV/2026/09/001",
		Rate: in.Settings.RyczaltRate, Amount: NewMoney(dec("1.00")), Notes: "korekta", CorrectsPeriod: &period}
	l := Replay(in, nil, []Closed{{Month: october, Register: []RegisterEntry{legacyFX, correction}}})

	lines := l.registerMonth(october, EntryDateImport).Entries
	require.Len(t, lines, 2)
	assert.Equal(t, LineFXDifference, lines[0].Kind, "a line closed before internal documents is known by its notes")
	assert.Equal(t, LineCorrection, lines[1].Kind)
}

func TestRegisterExport_Taxpayer(t *testing.T) {
	in := testInputs(t)
	in.Settings.TaxpayerName = "Jan Kowalski"
	in.Settings.TaxpayerAddress = "ul. Prosta 1, 00-001 Warszawa"
	e := Replay(in, nil, nil).RegisterYear(2026, EntryDateImport)
	assert.Equal(t, "Jan Kowalski", e.TaxpayerName)
	assert.Equal(t, "ul. Prosta 1, 00-001 Warszawa", e.TaxpayerAddress)
	assert.Equal(t, EntryDateImport, e.EntryDates)
}

func TestRegisterPIT(t *testing.T) {
	in := closableInputs(t)
	in.Adjustments = []RegisterAdjustment{adjustment("2026-11-15", "FV/2026/08/003", "100.00")}
	sepSnap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sepSnap}))

	months := l.RegisterYear(2026, EntryDateImport).Months
	sep, oct := months[0].PIT, months[1].PIT
	require.NotNil(t, sep)
	assert.Equal(t, PITFiled, sep.Status)
	assert.Equal(t, "21015", sep.Base.StringFixed(0))
	require.Len(t, sep.ByRate, 1)
	assert.Equal(t, "2521.80", sep.ByRate[0].Tax.StringFixed(2), "21015 × 12% before rounding")
	assert.Equal(t, "2522", sep.TaxDue.StringFixed(0))
	assert.Equal(t, "2026-10-20", sep.Due.String())

	require.NotNil(t, oct)
	assert.Equal(t, PITComputed, oct.Status)
	assert.Equal(t, "1788.29", oct.SocialPaid.StringFixed(2))
	require.NotNil(t, oct.HealthPaid)
	assert.Equal(t, "483.95", oct.HealthPaid.StringFixed(2))
	assert.Equal(t, "241.98", oct.HealthDeducted.StringFixed(2))
	assert.Equal(t, "2030.27", oct.CarryOut.StringFixed(2), "deductions larger than revenue carry over")
	assert.Equal(t, "0", oct.TaxDue.StringFixed(0))

	// October is closed, then its ZUS payment is edited: the register keeps
	// the filed PPE and November carries the filed amount
	octSnap := closeMonth(t, l, october, "c2")
	in.ZUS[0].Social = NewMoney(dec("2000.00"))
	after := Replay(in, nil, ClosedFrom([]PeriodExport{sepSnap, octSnap})).RegisterYear(2026, EntryDateImport).Months
	assert.Equal(t, PITFiled, after[1].PIT.Status)
	assert.Equal(t, "1788.29", after[1].PIT.SocialPaid.StringFixed(2))
	assert.Equal(t, "2030.27", after[2].PIT.CarryIn.StringFixed(2), "the carry continues from the filed month")
	assert.Equal(t, "1930.27", after[2].PIT.CarryOut.StringFixed(2))

	// a snapshot closed before aga recorded the whole health contribution
	octSnap.PIT.HealthPaid = nil
	legacy := Replay(in, nil, ClosedFrom([]PeriodExport{sepSnap, octSnap})).RegisterYear(2026, EntryDateImport).Months
	assert.Nil(t, legacy[1].PIT.HealthPaid)
	assert.Equal(t, "241.98", legacy[1].PIT.HealthDeducted.StringFixed(2))
}

// mixedInputs is testInputs with the consulting item at 8.5% and a partial
// payment in October
func mixedInputs(t *testing.T) Inputs {
	t.Helper()
	in := testInputs(t)
	r, err := ResolveRates(in.Sales[0].Invoice, *in.Settings, RateChoice{Items: map[int]Fraction{2: rate("0.085")}}, nil)
	require.NoError(t, err)
	in.Sales[0].Rates = &r
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "2000", 1)}
	return in
}

func TestRegister_MixedRateRows(t *testing.T) {
	l := Replay(storedFX(mixedInputs(t)), nil, nil)
	require.Empty(t, withoutKind(l.Problems, KindNegativeRateRevenue), "October has only the exchange loss")
	reg := l.Register[2026]
	require.Len(t, reg, 2)

	inv := reg[0]
	assert.True(t, inv.Rate.IsZero(), "a line with several rates has no single rate")
	assert.Equal(t, "21014.50", inv.Amount.StringFixed(2))
	assert.Equal(t, []string{"0.12=16811.60", "0.085=4202.90"}, parts(inv.Parts()))
	assert.Equal(t, "12%+8.5%", inv.ratesLabel())
	data, err := json.Marshal(inv)
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"rate":"0"`)
	assert.Contains(t, string(data), `"by_rate":[{"rate":"0.12","amount":"16811.60"},{"rate":"0.085","amount":"4202.90"}]`)

	fx := reg[1]
	assert.Equal(t, "DW/RK/P/FV/2026/09/001", fx.Document)
	assert.Equal(t, []string{"0.12=-2.56", "0.085=-0.64"}, parts(fx.Parts()))

	csv := string(RegisterCSV(reg))
	assert.Contains(t, csv, "1,2026-10-06,2026-09-30,FV/2026/09/001,0.12,16811.60,\n1,2026-10-06,2026-09-30,FV/2026/09/001,0.085,4202.90,\n")

	e := l.RegisterYear(2026, EntryDateImport)
	assert.Equal(t, []string{"0.12=16811.60", "0.085=4202.90"}, parts(e.Months[0].Totals.ByRate))
	assert.Equal(t, []string{"0.12=-2.56", "0.085=-0.64"}, parts(e.Months[1].Totals.ByRate))
	assert.Equal(t, []string{"0.12=16811.60", "0.085=4202.90"}, parts(e.Months[0].Entries[0].Rates))
	assert.Equal(t, []string{"0.12=21014.50"}, parts(Replay(testInputs(t), nil, nil).RegisterYear(2026, EntryDateImport).Months[0].Entries[0].Rates),
		"a single-rate line still lists its rate")

	var out bytes.Buffer
	WriteRegister(&out, e)
	assert.Contains(t, out.String(), "12%+8.5%")
}

func TestRegisterEntry_LegacyPartsUseTheirOwnRate(t *testing.T) {
	in := testInputs(t)
	in.Settings.RyczaltRate = rate("0.085")
	frozen := []RegisterEntry{{LP: 1, EntryDate: mustDate("2026-10-06"), RevenueDate: mustDate("2026-09-30"), Document: "FV/2026/09/001", Rate: rate("0.12"), Amount: NewMoney(dec("21014.50"))}}
	l := Replay(in, nil, []Closed{{Month: september, Register: frozen}})
	assert.Equal(t, []string{"0.12=21014.50"}, parts(l.Register[2026][0].Parts()), "never the current settings")
	assert.Equal(t, []string{"0.12=21014.50"}, parts(l.RegisterYear(2026, EntryDateImport).Totals.ByRate))
}

func TestRegisterExport_MixedLinesMatchSchema(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/register.v1.json")
	require.NoError(t, err)
	var schema struct {
		Defs struct {
			Entry struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"entry"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	b, err := MarshalRegister(Replay(mixedInputs(t), nil, nil).RegisterYear(2026, EntryDateImport))
	require.NoError(t, err)
	var doc struct {
		Months []struct {
			Entries []map[string]any `json:"entries"`
		} `json:"months"`
	}
	require.NoError(t, json.Unmarshal(b, &doc))
	line := doc.Months[0].Entries[0]
	assert.NotContains(t, line, "rate")
	for _, field := range schema.Defs.Entry.Required {
		assert.Contains(t, line, field)
	}
	for field := range line {
		assert.Contains(t, schema.Defs.Entry.Properties, field)
	}
}

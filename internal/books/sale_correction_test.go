package books

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// KSeF numbers of the test sale FV/2026/09/001 and of its corrections
const (
	saleKSeF = "5555555555-20261006-0000000000A1-A1"
	korKSeF  = "5555555555-20261104-0000000000B2-B2"
	kor2KSeF = "5555555555-20261110-0000000000C3-C3"
)

// validCorrectionJSON lowers the consulting item (item 2) of the test sale
// from EUR 1000 to EUR 800
const validCorrectionJSON = `{
  "schema": "sale-correction/v1",
  "number": "KOR/2026/11/001",
  "issue_date": "2026-11-04",
  "booked_on": "2026-11-04",
  "ksef_number": "` + korKSeF + `",
  "corrects": {"number": "FV/2026/09/001", "issue_date": "2026-10-06", "ksef_number": "` + saleKSeF + `", "period": "2026-09"},
  "cause": "mistake",
  "reason": "2 h of consulting, not 2.5",
  "currency": "EUR",
  "items": [{"item": 2, "net_before": "1000.00", "net_after": "800.00"}],
  "source": {"file": "documents/sales/2026/KOR-2026-11-001.xml", "sha256": "` + testSHA + `"}
}`

func validCorrection(t *testing.T) SaleCorrection {
	t.Helper()
	c, err := Decode[SaleCorrection]([]byte(validCorrectionJSON))
	require.NoError(t, err)
	return c
}

// correctionInputs is testInputs with the sale in KSeF and corrections of it
func correctionInputs(t *testing.T, corrections ...SaleCorrection) Inputs {
	t.Helper()
	in := testInputs(t)
	in.KSeF = []KSeFNumber{{Schema: SchemaKSeFNumber, Invoice: "FV/2026/09/001", KSeFNumber: saleKSeF, RecordedOn: mustDate("2026-10-06")}}
	in.SaleCorrections = corrections
	return in
}

func TestSaleCorrection_Valid(t *testing.T) {
	c := validCorrection(t)
	assert.Empty(t, c.Validate())
	assert.Equal(t, "inputs/sale-corrections/2026/KOR-2026-11-001.json", c.Path())
	assert.Equal(t, "-200.00", c.Delta().StringFixed(2))
}

func TestSaleCorrection_ValidateFailures(t *testing.T) {
	cases := []struct {
		name string
		edit func(c *SaleCorrection)
		want string
	}{
		{"no number", func(c *SaleCorrection) { c.Number = "" }, "number, issue_date and booked_on are required"},
		{"booked before issued", func(c *SaleCorrection) { c.BookedOn = mustDate("2026-11-03") }, "booked_on 2026-11-03 is before issue_date 2026-11-04"},
		{"bad KSeF number", func(c *SaleCorrection) { c.KSeFNumber = "K-1" }, `ksef_number "K-1" is not a KSeF number`},
		{"no corrected period", func(c *SaleCorrection) { c.Corrects.Period = Month{} }, "corrects.number, corrects.issue_date and corrects.period are required"},
		{"before the original", func(c *SaleCorrection) { c.IssueDate, c.BookedOn = mustDate("2026-10-05"), mustDate("2026-10-05") }, "issued 2026-10-05, before the invoice it corrects (2026-10-06)"},
		{"bad corrected KSeF number", func(c *SaleCorrection) { c.Corrects.KSeFNumber = "" }, `corrects.ksef_number "" is not a KSeF number`},
		{"currency", func(c *SaleCorrection) { c.Currency = "euro" }, `currency "euro" is not a 3-letter code`},
		{"no reason", func(c *SaleCorrection) { c.Reason = "" }, "reason is required"},
		{"long reason", func(c *SaleCorrection) { c.Reason = strings.Repeat("x", 257) }, "reason is longer than 256 characters"},
		{"unknown cause", func(c *SaleCorrection) { c.Cause = "rabat" }, `cause "rabat" must be mistake or later`},
		{"amounts without cause", func(c *SaleCorrection) { c.Cause = "" }, "a correction of amounts needs a cause: mistake or later"},
		{"cause without amounts", func(c *SaleCorrection) {
			c.Items, c.Buyer = nil, &CorrectionBuyer{Name: "UAB Example Group"}
		}, "cause is only for a correction of amounts"},
		{"nothing changes", func(c *SaleCorrection) { c.Items, c.Cause = nil, "" }, "the correction changes nothing: no items and no buyer"},
		{"item zero", func(c *SaleCorrection) { c.Items[0].Item = 0 }, "items[0].item must be 1 or more"},
		{"item twice", func(c *SaleCorrection) { c.Items = append(c.Items, c.Items[0]) }, "item 2 is listed twice"},
		{"negative", func(c *SaleCorrection) { c.Items[0].NetAfter = NewMoney(dec("-1")) }, "items[0]: net amounts cannot be negative"},
		{"unchanged", func(c *SaleCorrection) { c.Items[0].NetAfter = c.Items[0].NetBefore }, "items[0]: the net amount does not change"},
		{"buyer without name", func(c *SaleCorrection) { c.Buyer = &CorrectionBuyer{} }, "buyer.name is required"},
		{"no source", func(c *SaleCorrection) { c.Source.SHA256 = "" }, "source.file and a lowercase hex source.sha256 are required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := validCorrection(t)
			tc.edit(&c)
			assert.Contains(t, joinProblems(c.Validate()), tc.want)
		})
	}
}

func TestSaleCorrectionSchema_RequiredFieldsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/sale-correction.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required []string `json:"required"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	require.NotEmpty(t, schema.Required)
	for _, field := range schema.Required {
		t.Run(field, func(t *testing.T) {
			var doc map[string]any
			require.NoError(t, json.Unmarshal([]byte(validCorrectionJSON), &doc))
			delete(doc, field)
			b, err := json.Marshal(doc)
			require.NoError(t, err)
			c, err := Decode[SaleCorrection](b)
			if err == nil {
				assert.NotEmpty(t, c.Validate(), "missing %q must be reported", field)
			}
		})
	}
}

func TestLoadInputs_SaleCorrections(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/sale-corrections/2026/KOR-2026-11-001.json"] = &fstest.MapFile{Data: []byte(validCorrectionJSON)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.Len(t, in.SaleCorrections, 1)
	assert.Equal(t, "KOR/2026/11/001", in.SaleCorrections[0].Number)

	fsys = validInputsFS()
	fsys["inputs/sale-corrections/2027/KOR-2026-11-001.json"] = &fstest.MapFile{Data: []byte(validCorrectionJSON)}
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	assert.Contains(t, joinProblems(probs), "correction KOR/2026/11/001 belongs at inputs/sale-corrections/2026/KOR-2026-11-001.json")
}

func TestReplay_JoinsCorrections(t *testing.T) {
	first := validCorrection(t)
	second := validCorrection(t)
	second.Number, second.KSeFNumber = "KOR/2026/11/002", kor2KSeF
	second.IssueDate, second.BookedOn = mustDate("2026-11-10"), mustDate("2026-11-10")
	second.Items = []CorrectionItem{{Item: 2, NetBefore: NewMoney(dec("800")), NetAfter: NewMoney(dec("900"))}}

	// listed out of order: the replay takes them in the order they were issued
	l := Replay(correctionInputs(t, second, first), nil, nil)
	assert.Empty(t, l.Problems)
	require.Len(t, l.Sales[0].Corrections, 2)
	assert.Equal(t, "KOR/2026/11/001", l.Sales[0].Corrections[0].Correction.Number)
	assert.Equal(t, []string{"4000.00", "900.00"}, netStrings(l.Sales[0].correctedNets()))
	assert.Contains(t, monthStrings(l.Open), "2026-11", "a correction opens the month it was issued in")
}

func netStrings(nets []decimal.Decimal) []string {
	out := make([]string, len(nets))
	for i, n := range nets {
		out[i] = n.StringFixed(2)
	}
	return out
}

func TestReplay_CorrectionProblems(t *testing.T) {
	cases := []struct {
		name string
		edit func(in *Inputs, c *SaleCorrection)
		want string
	}{
		{"unknown original", func(_ *Inputs, c *SaleCorrection) { c.Corrects.Number = "FV/2026/09/009" }, "corrects FV/2026/09/009, which is not in the books"},
		{"original not in KSeF", func(in *Inputs, _ *SaleCorrection) { in.KSeF = nil }, "corrects FV/2026/09/001, which has no KSeF number in the books"},
		{"another KSeF number", func(_ *Inputs, c *SaleCorrection) { c.Corrects.KSeFNumber = kor2KSeF }, "corrects FV/2026/09/001 with KSeF number " + kor2KSeF + "; the books have " + saleKSeF},
		{"another issue date", func(_ *Inputs, c *SaleCorrection) { c.Corrects.IssueDate = mustDate("2026-10-01") }, "corrects FV/2026/09/001 issued 2026-10-01; the books have 2026-10-06"},
		{"another period", func(_ *Inputs, c *SaleCorrection) { c.Corrects.Period = october }, "corrects.period 2026-10: invoice FV/2026/09/001 is for 2026-09"},
		{"another currency", func(_ *Inputs, c *SaleCorrection) { c.Currency = "USD" }, "is in USD, invoice FV/2026/09/001 in EUR"},
		{"no such item", func(_ *Inputs, c *SaleCorrection) { c.Items[0].Item = 3 }, "invoice FV/2026/09/001 has no item 3"},
		{"before differs", func(_ *Inputs, c *SaleCorrection) { c.Items[0].NetBefore = NewMoney(dec("900")) }, "item 2 was 900.00 before the correction; the books have 1000.00"},
		{"number of a sale", func(_ *Inputs, c *SaleCorrection) { c.Number = "FV/2026/09/001" }, "the number is used by another invoice or correction"},
		{"followed by, not zero", func(_ *Inputs, c *SaleCorrection) { c.FollowedBy = "FV/2026/11/002" }, "followed_by is only for a correction to zero"},
		{"kasowy PIT", func(in *Inputs, _ *SaleCorrection) {
			in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
		}, "invoice FV/2026/09/001 is booked under kasowy PIT; aga does not book its corrections yet"},
		{"later before the services", func(in *Inputs, c *SaleCorrection) {
			// invoiced in advance, on 25 August, for September
			in.Sales[0].Invoice.IssueDate = mustDate("2026-08-25")
			c.Cause, c.Corrects.IssueDate = CauseLater, mustDate("2026-08-25")
			c.IssueDate, c.BookedOn = mustDate("2026-08-28"), mustDate("2026-08-28")
		}, "a later correction dated 2026-08-28, before the services it corrects (2026-09)"},
		{"before the books start", func(in *Inputs, _ *SaleCorrection) {
			in.Opening = &Opening{Schema: SchemaOpening, Start: october, YTDRevenue: NewMoney(dec("0")), PITCarry: NewMoney(dec("0"))}
		}, "corrects FV/2026/09/001, from before the books start"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := validCorrection(t)
			in := correctionInputs(t)
			tc.edit(&in, &c)
			in.SaleCorrections = []SaleCorrection{c}
			l := Replay(in, nil, nil)
			assert.Contains(t, joinProblems(l.Problems), tc.want)
		})
	}
}

func TestReplay_CorrectionToZeroFollowed(t *testing.T) {
	c := validCorrection(t)
	c.Items = []CorrectionItem{
		{Item: 1, NetBefore: NewMoney(dec("4000")), NetAfter: NewMoney(dec("0"))},
		{Item: 2, NetBefore: NewMoney(dec("1000")), NetAfter: NewMoney(dec("0"))},
	}
	c.FollowedBy = "FV/2026/11/002"
	l := Replay(correctionInputs(t, c), nil, nil)
	assert.Empty(t, l.Problems)
	assert.Equal(t, []string{"0.00", "0.00"}, netStrings(l.Sales[0].correctedNets()))
}

func TestReplay_LaterCorrectionPlacement(t *testing.T) {
	t.Run("in a closed month", func(t *testing.T) {
		in := closableInputs(t)
		in.KSeF[0].KSeFNumber = saleKSeF
		sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
		oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})), october, "c2")

		c := validCorrection(t)
		c.Cause = CauseLater
		c.IssueDate, c.BookedOn = mustDate("2026-10-20"), mustDate("2026-10-20")
		in.SaleCorrections = []SaleCorrection{c}
		l := Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
		assert.Contains(t, joinProblems(l.Problems), "a later correction dated 2026-10-20, in closed month 2026-10")
	})

	t.Run("its month closed with it", func(t *testing.T) {
		in := closableInputs(t)
		in.KSeF[0].KSeFNumber = saleKSeF
		sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
		c := validCorrection(t)
		c.Cause = CauseLater
		c.IssueDate, c.BookedOn = mustDate("2026-10-20"), mustDate("2026-10-20")
		in.SaleCorrections = []SaleCorrection{c}
		open := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
		require.Empty(t, open.Problems)
		oct := closeMonth(t, open, october, "c2")
		l := Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
		assert.NotContains(t, joinProblems(l.Problems), "in closed month", "booked while October was open, it is part of what October filed")
	})

	t.Run("a mistake may correct a closed month", func(t *testing.T) {
		in := closableInputs(t)
		in.KSeF[0].KSeFNumber = saleKSeF
		sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
		in.SaleCorrections = []SaleCorrection{validCorrection(t)}
		l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
		assert.NotContains(t, joinProblems(l.Problems), "in closed month")
	})
}

// laterCorrection is validCorrection agreed after the sale, issued on day
func laterCorrection(t *testing.T, number, ksefNumber, day string, item int, before, after string) SaleCorrection {
	t.Helper()
	c := validCorrection(t)
	c.Number, c.KSeFNumber, c.Cause = number, ksefNumber, CauseLater
	c.IssueDate, c.BookedOn = mustDate(day), mustDate(day)
	c.Items = []CorrectionItem{{Item: item, NetBefore: NewMoney(dec(before)), NetAfter: NewMoney(dec(after))}}
	return c
}

func registerOf(l *Ledger, m Month) []RegisterEntry {
	var out []RegisterEntry
	for _, e := range l.Register[m.Year()] {
		if e.RevenueDate.Month() == m {
			out = append(out, e)
		}
	}
	return out
}

func TestCorrectionFigures_MistakeInAnOpenMonth(t *testing.T) {
	// EUR 1000 -> 800 of the consulting item, at the original's rate 4.2029
	l := Replay(correctionInputs(t, validCorrection(t)), nil, nil)
	require.Empty(t, l.Problems)
	b := l.Sales[0].Corrections[0]
	require.NotNil(t, b.PIT)
	assert.Equal(t, "2026-09 2026-09-30 -200.00 -840.58", b.PIT.Period.String()+" "+b.PIT.Date.String()+" "+b.PIT.Amount.StringFixed(2)+" "+b.PIT.PLN.StringFixed(2))
	assert.Equal(t, "2026-09-29", b.PIT.Rate.EffectiveDate.String(), "the original's rate")
	assert.Equal(t, "2026-09 -840.58", b.VAT.Period.String()+" "+b.VAT.PLN.StringFixed(2))

	assert.Equal(t, "20173.92", l.pitAmounts(september)["FV/2026/09/001"].total().StringFixed(2))
	reg := registerOf(l, september)
	require.Len(t, reg, 2)
	kor := reg[1]
	assert.Equal(t, "2 2026-11-04 2026-09-30 KOR/2026/11/001 FV/2026/09/001 -840.58 korekta FV/2026/09/001",
		fmt.Sprint(kor.LP, " ", kor.EntryDate, " ", kor.RevenueDate, " ", kor.Document, " ", kor.Corrects, " ", kor.Amount.StringFixed(2), " ", kor.Notes))

	line := l.registerLine(kor, EntryDateImport)
	assert.Equal(t, LineCorrection, line.Kind)
	assert.Equal(t, korKSeF, line.KSeFNumber)
	assert.Equal(t, "LT123456789", line.BuyerTaxID)

	vat, ue := l.VAT(september)
	require.Len(t, vat.Rows, 2)
	row := vat.Rows[1]
	assert.Equal(t, "KOR/2026/11/001 FV/2026/09/001 "+korKSeF+" 2026-11-04 2026-09-30 2026-09-30 correction -840.58",
		fmt.Sprint(row.Invoice, " ", row.Corrects, " ", row.KSeFNumber, " ", row.IssueDate, " ", row.SaleDate, " ", row.TaxPoint, " ", row.Cause, " ", row.K11.StringFixed(2)))
	assert.Equal(t, "20174", vat.P11.String())
	require.Len(t, ue.Services, 1)
	assert.Equal(t, "20174", ue.Services[0].Amount.String())
}

func TestCorrectionFigures_LaterInAnotherMonth(t *testing.T) {
	c := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "3700.00")
	l := Replay(correctionInputs(t, c), nil, nil)
	require.Empty(t, l.Problems)
	assert.Equal(t, "21014.50", l.pitAmounts(september)["FV/2026/09/001"].total().StringFixed(2), "September stays as invoiced")
	assert.Equal(t, "-1260.87", l.pitAmounts(october)["FV/2026/09/001"].total().StringFixed(2))

	reg := registerOf(l, october)
	require.Len(t, reg, 1)
	assert.Equal(t, "2026-10-20 KOR/2026/10/001", reg[0].RevenueDate.String()+" "+reg[0].Document)
	vat, _ := l.VAT(october)
	require.Len(t, vat.Rows, 1)
	assert.Equal(t, "2026-10-20 -1260.87", vat.Rows[0].TaxPoint.String()+" "+vat.Rows[0].K11.StringFixed(2))

	e := l.Export(october)
	require.Len(t, e.Sales, 1, "the original is listed in its correction's month")
	assert.Equal(t, "FV/2026/09/001", e.Sales[0].Invoice.Number)
	require.Len(t, e.FX, 1)
	assert.Equal(t, "2026-09-29 [pit vat]", fmt.Sprint(e.FX[0].EffectiveDate, " ", e.FX[0].UsedFor))
}

func TestCorrectionFigures_IncreaseAndTwoRates(t *testing.T) {
	first := validCorrection(t) // item 2 at 8.5%: 1000 -> 800
	second := laterCorrection(t, "KOR/2026/11/002", kor2KSeF, "2026-11-10", 1, "4000.00", "4300.00")
	in := ratedInputs(t, "0.085")
	in.KSeF[0].KSeFNumber = saleKSeF
	in.SaleCorrections = []SaleCorrection{first, second}
	l := Replay(in, nil, nil)
	require.Empty(t, l.Problems)
	assert.Equal(t, []string{"0.085=-840.58"}, parts(l.Sales[0].Corrections[0].PIT.ByRate))
	assert.Equal(t, []string{"0.12=1260.87"}, parts(l.Sales[0].Corrections[1].PIT.ByRate))
	assert.Equal(t, "5100.00", l.Sales[0].CorrectedTotal().StringFixed(2))
	reg := registerOf(l, november)
	require.Len(t, reg, 1)
	assert.Equal(t, "0.12 1260.87", reg[0].Rate.String()+" "+reg[0].Amount.StringFixed(2))
}

func TestCorrectionFigures_MissingRate(t *testing.T) {
	in := correctionInputs(t, validCorrection(t))
	in.FX = nil
	l := Replay(in, nil, nil)
	b := l.Sales[0].Corrections[0]
	require.NotNil(t, b.PIT)
	assert.Nil(t, b.PIT.PLN)
	assert.True(t, l.Sales[0].pitIncompleteIn(september))
	assert.Len(t, registerOf(l, september), 0)
}

func TestCorrectionFigures_TextOnly(t *testing.T) {
	c := validCorrection(t)
	c.Items, c.Cause, c.Buyer = nil, "", &CorrectionBuyer{Name: "UAB Example Group", Address: "Vilnius"}
	l := Replay(correctionInputs(t, c), nil, nil)
	require.Empty(t, l.Problems)
	b := l.Sales[0].Corrections[0]
	assert.Nil(t, b.PIT)
	assert.Nil(t, b.VAT)
	assert.Len(t, registerOf(l, september), 1)
	vat, _ := l.VAT(september)
	assert.Len(t, vat.Rows, 1)
	assert.Equal(t, "5000.00", l.Sales[0].CorrectedTotal().StringFixed(2))
}

func TestCorrectionFigures_PaymentsAndExchangeDifferences(t *testing.T) {
	t.Run("a decrease after full payment: overpaid, not an overpayment", func(t *testing.T) {
		c := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "3800.00")
		in := correctionInputs(t, c)
		in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000.00", 1)}
		l := Replay(storedFX(in), nil, nil)
		assert.Empty(t, problemsOfKind(l, "overpayment"))
		assert.Equal(t, "4800.00", l.Sales[0].CorrectedTotal().StringFixed(2))
		_, listed := l.paymentsStep(mustDate("2026-11-01"))
		assert.False(t, listed)
		require.Len(t, l.Sales[0].FXDifferences, 1)
		assert.Equal(t, "5000.00", l.Sales[0].FXDifferences[0].Amount.StringFixed(2), "paid before the decrease: its difference stays")
	})
	t.Run("a decrease before the payment caps it", func(t *testing.T) {
		c := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-10", 1, "4000.00", "3800.00")
		in := correctionInputs(t, c)
		in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000.00", 1)}
		l := Replay(storedFX(in), nil, nil)
		require.Len(t, l.Sales[0].FXDifferences, 1)
		assert.Equal(t, "4800.00", l.Sales[0].FXDifferences[0].Amount.StringFixed(2))
	})
	t.Run("an increase is still owed", func(t *testing.T) {
		c := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "4300.00")
		in := correctionInputs(t, c)
		in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5000.00", 1), pay("FV/2026/09/001", "2026-11-05", "300.00", 2)}
		l := Replay(storedFX(in), nil, nil)
		assert.Empty(t, problemsOfKind(l, "overpayment"), "paid within the corrected total")
		require.Len(t, l.Sales[0].FXDifferences, 2)
		assert.Equal(t, "300.00", l.Sales[0].FXDifferences[1].Amount.StringFixed(2))
	})
	t.Run("more than both totals", func(t *testing.T) {
		in := correctionInputs(t, validCorrection(t))
		in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "5100.00", 1)}
		l := Replay(in, nil, nil)
		assert.Contains(t, joinProblems(problemsOfKind(l, "overpayment")), "paid 5100.00, invoice total 5000.00")
	})
}

func TestCorrectionFigures_ClosedMonths(t *testing.T) {
	in := closableInputs(t)
	in.KSeF[0].KSeFNumber = saleKSeF
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "2000.00", 1), pay("FV/2026/09/001", "2026-11-05", "2800.00", 2)}
	in.SaleCorrections = []SaleCorrection{laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "3800.00")}
	in = storedFX(in)
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")
	oct := closeMonth(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})), october, "c2")

	var kor []JPKRow
	for _, r := range oct.VAT.Rows {
		if r.Corrects != "" {
			kor = append(kor, r)
		}
	}
	require.Len(t, kor, 1, "October filed the correction's row")

	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep, oct}))
	assert.Empty(t, l.diffs, "a closed month with a correction shows no difference")
	nov := registerOf(l, november)
	require.Len(t, nov, 1)
	assert.Equal(t, "DW/RK/P/FV/2026/09/001/2", nov[0].Document, "the correction line is no internal document of an exchange difference")
}

// closedSeptember is closableInputs with the sale in KSeF, and September
// closed from it
func closedSeptember(t *testing.T) (Inputs, PeriodExport) {
	t.Helper()
	in := closableInputs(t)
	in.KSeF[0].KSeFNumber = saleKSeF
	return in, closeMonth(t, Replay(in, nil, nil), september, "c1")
}

func TestCorrectionOfAClosedMonth_KorektaAndAmend(t *testing.T) {
	in, sep := closedSeptember(t)
	in.SaleCorrections = []SaleCorrection{validCorrection(t)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, problemsOfKind(l, "unresolved_correction"), "the correction decides it: target original")

	ks := l.korekty()
	require.Len(t, ks, 1)
	k := ks[0]
	assert.Equal(t, "2026-09 FV/2026/09/001 original [ppe jpk_v7m vat_ue] 21014.50 20173.92 [KOR/2026/11/001] 2026-10",
		fmt.Sprint(k.Period, " ", k.Invoice, " ", k.Target, " ", k.Declarations, " ", k.OldPLN.StringFixed(2), " ", k.NewPLN.StringFixed(2), " ", k.Corrections, " ", k.enteredIn))
	assert.Equal(t, "2 h of consulting, not 2.5", k.Reason, "the correction's reason")
	assert.Len(t, l.Export(october).KorektaNeeded, 1)
	step := stepTitled(t, l.NextSteps(mustDate("2026-11-05"), NextOptions{}), "File the korekty of closed months")
	assert.Equal(t, []string{"2026-09: FV/2026/09/001 (KOR/2026/11/001) changed; file the korekta of PPE, JPK_V7M, VAT-UE (21014.50 -> 20173.92 PLN)"}, step.Why)
	assert.Equal(t, []string{`aga books period amend 2026-09 --reason "korekta filed on YYYY-MM-DD"`}, step.Commands)

	// the korekta does not block the open month, as with books correct
	_, err := l.Close(october)
	assert.NoError(t, err)

	v2, err := l.Amend(september, "korekta filed 2026-11-06")
	require.NoError(t, err)
	v2 = roundTrip(t, v2)
	require.Len(t, v2.Register, 2)
	line := v2.Register[1]
	assert.Equal(t, "2 2026-11-04 2026-09-30 KOR/2026/11/001 FV/2026/09/001 2026-09 -840.58",
		fmt.Sprint(line.LP, " ", line.EntryDate, " ", line.RevenueDate, " ", line.Document, " ", line.Corrects, " ", *line.CorrectsPeriod, " ", line.Amount.StringFixed(2)))
	require.Len(t, v2.VAT.Rows, 2)
	assert.Equal(t, "KOR/2026/11/001 FV/2026/09/001", v2.VAT.Rows[1].Invoice+" "+v2.VAT.Rows[1].Corrects)
	require.Len(t, v2.KorektaNeeded, 1)

	after := Replay(in, nil, ClosedFrom([]PeriodExport{v2}))
	assert.Empty(t, after.diffs, "the amend filed the correction")
	assert.Empty(t, after.korekty())
	assert.Empty(t, registerOf(after, october))
}

func TestCorrectionOfAClosedMonth_TwoCorrections(t *testing.T) {
	in, sep := closedSeptember(t)
	second := validCorrection(t)
	second.Number, second.KSeFNumber = "KOR/2026/11/002", kor2KSeF
	second.IssueDate, second.BookedOn = mustDate("2026-11-10"), mustDate("2026-11-10")
	second.Items = []CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("4000")), NetAfter: NewMoney(dec("4100"))}}
	in.SaleCorrections = []SaleCorrection{validCorrection(t), second}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	require.Len(t, l.diffs, 1)
	assert.Equal(t, []string{"KOR/2026/11/001", "KOR/2026/11/002"}, l.diffs[0].Documents)
	lines := l.amendLines(september)
	require.Len(t, lines, 2)
	assert.Equal(t, "KOR/2026/11/001 -840.58 KOR/2026/11/002 420.29",
		fmt.Sprint(lines[0].Document, " ", lines[0].Amount.StringFixed(2), " ", lines[1].Document, " ", lines[1].Amount.StringFixed(2)))
}

func TestCorrectionOfAClosedMonth_AndAnotherChange(t *testing.T) {
	// September filed both items at 12%; then item 2 moves to 8.5% and item 1
	// gets a correction invoice
	in := ratedInputs(t, "0.12")
	in.KSeF[0].KSeFNumber = saleKSeF
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")

	in = ratedInputs(t, "0.085")
	in.KSeF[0].KSeFNumber = saleKSeF
	c := validCorrection(t)
	c.Items = []CorrectionItem{{Item: 1, NetBefore: NewMoney(dec("4000")), NetAfter: NewMoney(dec("3700"))}}
	in.SaleCorrections = []SaleCorrection{c}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Contains(t, joinProblems(problemsOfKind(l, "unresolved_correction")), "only the ryczałt rates changed; record a decision",
		"the rate change is no correction invoice's: it needs a decision")
	_, err := l.Amend(september, "korekta")
	assert.ErrorContains(t, err, "record a correction decision first for: FV/2026/09/001")

	decideRate(&in, CorrectOriginal)
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, problemsOfKind(l, "unresolved_correction"))
	lines := l.amendLines(september)
	require.Len(t, lines, 2)
	assert.Equal(t, "KOR/2026/11/001 [0.12=-1260.87]", lines[0].Document+" "+fmt.Sprint(parts(lines[0].Parts())))
	assert.Equal(t, "FV/2026/09/001 [0.12=-4202.90 0.085=4202.90]", lines[1].Document+" "+fmt.Sprint(parts(lines[1].Parts())))
}

func TestCorrectionOfAClosedMonth_ZeroAndANewInvoice(t *testing.T) {
	in, sep := closedSeptember(t)
	zero := validCorrection(t)
	zero.Reason = "wrong VAT ID"
	zero.Items = []CorrectionItem{
		{Item: 1, NetBefore: NewMoney(dec("4000")), NetAfter: NewMoney(dec("0"))},
		{Item: 2, NetBefore: NewMoney(dec("1000")), NetAfter: NewMoney(dec("0"))},
	}
	zero.FollowedBy = "FV/2026/09/002"
	in.SaleCorrections = []SaleCorrection{zero}
	addSale(t, &in, "FV/2026/09/002", "2026-09-30", "5000", "2026-11-04")
	in.Sales[1].Invoice.IssueDate = mustDate("2026-11-04")
	in.Sales[1].Invoice.Buyer.VATID = "LT999999999"
	in.KSeF = append(in.KSeF, KSeFNumber{Schema: SchemaKSeFNumber, Invoice: "FV/2026/09/002", KSeFNumber: kor2KSeF, RecordedOn: mustDate("2026-11-04")})

	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	assert.Empty(t, problemsOfKind(l, "unresolved_correction"))
	require.Len(t, l.diffs, 2)
	assert.Equal(t, []string{"KOR/2026/11/001"}, l.diffs[0].Documents)
	assert.Equal(t, []string{"FV/2026/09/002"}, l.diffs[1].Documents)

	v2, err := l.Amend(september, "korekta filed")
	require.NoError(t, err)
	var docs []string
	for _, e := range v2.Register {
		docs = append(docs, e.Document+" "+e.Amount.StringFixed(2))
	}
	assert.Equal(t, []string{"FV/2026/09/001 21014.50", "KOR/2026/11/001 -21014.50", "FV/2026/09/002 21014.50"}, docs)
	ue := v2.VATUE.Services
	require.Len(t, ue, 1, "the sum moves from the wrong VAT ID, cancelled in its month, to the right one")
	assert.Equal(t, "999999999 21015", ue[0].VATID+" "+ue[0].Amount.String())
}

func TestCorrection_JPKEWPRow(t *testing.T) {
	l := Replay(correctionInputs(t, validCorrection(t)), nil, nil)
	rows, _, err := l.EWPRowsOf(2026)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "KOR/2026/11/001 "+korKSeF+" LT 123456789 -840.58", rows[1].K4+" "+rows[1].K5+" "+rows[1].K6+" "+rows[1].K7+" "+rows[1].K8)
}

// an invoice corrected to zero by a mistake in its own month should never
// have been issued: VAT-UE leaves it out, JPK_V7M keeps both rows
func TestVATUE_CancelledInvoice(t *testing.T) {
	zero := validCorrection(t)
	zero.Items = []CorrectionItem{
		{Item: 1, NetBefore: NewMoney(dec("4000")), NetAfter: NewMoney(dec("0"))},
		{Item: 2, NetBefore: NewMoney(dec("1000")), NetAfter: NewMoney(dec("0"))},
	}
	l := Replay(correctionInputs(t, zero), nil, nil)
	require.Empty(t, l.Problems)
	vat, ue := l.VAT(september)
	assert.Len(t, vat.Rows, 2, "the invoice and its correction")
	assert.Empty(t, ue.Services)
}

// two later corrections that undo each other leave the invoice as issued:
// its buyer keeps a row at 0 in their month
func TestVATUE_OffsettingLaterCorrectionsKeepARow(t *testing.T) {
	up := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "4100.00")
	down := laterCorrection(t, "KOR/2026/10/002", kor2KSeF, "2026-10-21", 1, "4100.00", "4000.00")
	l := Replay(correctionInputs(t, up, down), nil, nil)
	require.Empty(t, l.Problems)
	_, ue := l.VAT(october)
	require.Len(t, ue.Services, 1)
	assert.Equal(t, "LT 123456789 0", ue.Services[0].Country+" "+ue.Services[0].VATID+" "+ue.Services[0].Amount.String())
}

// a later correction of an earlier invoice counts in its own month, where
// the buyer's total may be negative
func TestVATUE_LaterCorrectionInAnotherMonth(t *testing.T) {
	c := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "3700.00")
	l := Replay(correctionInputs(t, c), nil, nil)
	require.Empty(t, l.Problems)
	_, ue := l.VAT(october)
	require.Len(t, ue.Services, 1)
	assert.Equal(t, "-1261", ue.Services[0].Amount.String())
	_, ue = l.VAT(september)
	assert.Equal(t, "21015", ue.Services[0].Amount.String(), "September stays as invoiced")
}

// a total under 0.50 PLN rounds to a row at 0, not to no row
func TestVATUE_SubZlotyTotalKeepsARow(t *testing.T) {
	in := testInputs(t)
	addSale(t, &in, "FV/2026/09/002", "2026-09-30", "0.10", "2026-10-06")
	in.Sales[1].Invoice.Buyer.VATID = "LT999999999"
	l := Replay(in, nil, nil)
	_, ue := l.VAT(september)
	require.Len(t, ue.Services, 2)
	assert.Equal(t, "999999999 0", ue.Services[1].VATID+" "+ue.Services[1].Amount.String())
}

func TestCancelledIn(t *testing.T) {
	portion := func(m Month, amount string) VATPortion { return VATPortion{Period: m, Amount: NewMoney(dec(amount))} }
	correction := func(cause string, m Month, amount string) BookedCorrection {
		return BookedCorrection{Correction: SaleCorrection{Cause: cause}, VAT: &CorrectionPortion{Period: m, Amount: NewMoney(dec(amount))}}
	}
	sale := func(p VATPortion, cs ...BookedCorrection) Sale { return Sale{VAT: []VATPortion{p}, Corrections: cs} }

	assert.True(t, cancelledIn(sale(portion(september, "100"), correction(CauseMistake, september, "-100")), september))
	assert.False(t, cancelledIn(sale(portion(september, "100"), correction(CauseMistake, september, "-60")), september), "only partly")
	assert.False(t, cancelledIn(sale(portion(september, "100"), correction(CauseLater, september, "-100")), september), "a later cause is a refund, not a cancellation")
	assert.False(t, cancelledIn(sale(portion(september, "100"), correction(CauseMistake, september, "-100"), correction(CauseLater, september, "50")), september))
	assert.False(t, cancelledIn(sale(portion(september, "100"), correction(CauseLater, october, "-100")), october), "the original is in another month")
	assert.False(t, cancelledIn(sale(portion(september, "100")), september), "nothing corrected")
}

// closed months carry the VAT-UE rows their snapshot stored
func TestClosedFrom_VATUE(t *testing.T) {
	_, sep := closedSeptember(t)
	require.NotEmpty(t, sep.VATUE.Services)
	assert.Equal(t, sep.VATUE.Services, ClosedFrom([]PeriodExport{sep})[0].VATUE)
}

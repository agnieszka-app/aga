package books

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var september = NewMonth(2026, time.September)

func TestVAT_CompletionMonth(t *testing.T) {
	in := testInputs(t)
	in.KSeF = []KSeFNumber{{Invoice: "FV/2026/09/001", KSeFNumber: "5555555555-20261006-ABC-01"}}
	addSale(t, &in, "FV/2026/09/002", "2026-09-30", "1000", "2026-10-06")

	l := Replay(in, nil, nil)
	require.Empty(t, l.Problems)
	vat, ue := l.VAT(september)

	require.Len(t, vat.Rows, 2)
	r := vat.Rows[0]
	assert.Equal(t, "FV/2026/09/001", r.Invoice)
	assert.Equal(t, "5555555555-20261006-ABC-01", r.KSeFNumber)
	assert.Equal(t, "LT", r.BuyerCountry)
	assert.Equal(t, "123456789", r.BuyerVATID)
	assert.Equal(t, "2026-09-30", r.SaleDate.String())
	assert.Equal(t, "2026-10-06", r.IssueDate.String())
	assert.Equal(t, "21014.50", r.K11.StringFixed(2))
	assert.Equal(t, r.K11, r.K12)

	// 21014.50 + 4202.90 = 25217.40
	assert.Equal(t, "25217", vat.P11.StringFixed(0))
	assert.Equal(t, "25217", vat.P12.StringFixed(0))
	assert.Equal(t, "0", vat.VATDue.StringFixed(0))
	assert.Equal(t, "2026-10-25", vat.Due.String())

	require.Len(t, ue.Services, 1, "two invoices to one buyer are one VAT-UE line")
	assert.Equal(t, VATUEService{Country: "LT", VATID: "123456789", Amount: NewWholePLN(dec("25217.40"))}, ue.Services[0])
}

func TestVAT_PaidLaterStaysInTheServiceMonth(t *testing.T) {
	in := testInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-11-12", "5000", 1)}

	l := Replay(in, nil, nil)
	sep, sepUE := l.VAT(september)
	require.Len(t, sep.Rows, 1, "September's service, paid in November, is September's JPK_V7M row")
	assert.Equal(t, "completion", sep.Rows[0].Cause)
	assert.Len(t, sepUE.Services, 1)
	assert.Empty(t, sep.Pending, "nothing waits for a payment")

	nov, novUE := l.VAT(NewMonth(2026, time.November))
	assert.Empty(t, nov.Rows)
	assert.Empty(t, novUE.Services)
}

func TestExport_September(t *testing.T) {
	in := testInputs(t)
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-09-18"), ForMonth: NewMonth(2026, time.August),
		Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))}}

	l := Replay(in, nil, nil)
	e := l.Export(september)

	assert.Equal(t, SchemaPeriod, e.Schema)
	assert.Equal(t, StatusOpen, e.Status)
	assert.Equal(t, "test", e.InputsHash)
	require.NotNil(t, e.Settings)
	assert.Equal(t, ZUSFull, e.Settings.ZUSType)
	require.Len(t, e.Sales, 1)
	require.Len(t, e.Register, 1)
	require.Len(t, e.FX, 1)
	assert.Equal(t, []string{"pit", "vat"}, e.FX[0].UsedFor, "one rate serves both under the completion tax point")
	// 21014.50 - 1788.29 - 241.98 = 18984.23 -> 18984; 12% = 2278.08 -> 2278
	assert.Equal(t, "2278", e.PIT.Tax.StringFixed(0))
	assert.Len(t, e.Deadlines, 4)
	assert.Empty(t, e.Problems)
}

func TestExport_ProblemsScopedToMonth(t *testing.T) {
	in := testInputs(t)
	in.FX = nil
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-10-18"), ForMonth: NewMonth(2026, time.October), Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))}}

	l := Replay(in, nil, nil)
	sep := l.Export(september)
	oct := l.Export(NewMonth(2026, time.October))

	assert.NotEmpty(t, sep.Problems)
	assert.Empty(t, oct.Problems, "a missing September rate does not block October")
}

// the schema and the Go export must agree on the required top-level fields
func TestExport_MatchesSchemaRequiredFields(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/period.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required   []string `json:"required"`
		Properties struct {
			Settings struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"settings"`
			ZUS struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"zus"`
			VAT struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"vat"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))

	exports := map[string]PeriodExport{
		"legacy settings": Replay(testInputs(t), nil, nil).Export(september),
		"start_relief":    Replay(recordInputs(t, zusRecord("2026-09", ZUSStartRelief, `"business_start":"2026-09-01"`)), nil, nil).Export(september),
		"partial_month":   Replay(recordInputs(t, zusRecord("2026-09", ZUSPreferential, `"business_start":"2026-09-16"`)), nil, nil).Export(september),
		"small_plus": Replay(recordInputs(t, zusRecord("2026-09", ZUSSmallPlus,
			`"small_plus":{"income_year":2025,"annual_revenue":"84000.00","business_days":319}`)), nil, nil).Export(september),
		"holiday":            Replay(holidayRecordInputs(t), nil, nil).Export(september),
		"purchases":          Replay(purchaseInputs(t, decodePurchase(t, usPurchaseJSON), decodePurchase(t, iePurchaseJSON)), nil, nil).Export(september),
		"domestic purchases": Replay(accrualInputs(t, decodeDomestic(t, domesticJSON)), nil, nil).Export(october),
		"quarterly month 1":  Replay(quarterlyInputs(t), nil, nil).Export(october),
		"quarterly month 3":  Replay(quarterlyInputs(t), nil, nil).Export(NewMonth(2026, time.December)),
	}
	for name, e := range exports {
		t.Run(name, func(t *testing.T) {
			b, err := MarshalExport(e)
			require.NoError(t, err)
			var doc map[string]any
			require.NoError(t, json.Unmarshal(b, &doc))

			for _, field := range schema.Required {
				assert.Contains(t, doc, field)
			}
			for field := range doc {
				if field != "version" && field != "input_commit" {
					assert.Contains(t, schema.Required, field, "field %q is not in the schema", field)
				}
			}

			settings := doc["settings"].(map[string]any)
			for _, field := range schema.Properties.Settings.Required {
				assert.Contains(t, settings, field)
			}
			for field := range settings {
				assert.Contains(t, schema.Properties.Settings.Properties, field, "settings field %q is not in the schema", field)
			}
			zus := doc["zus"].(map[string]any)
			for _, field := range schema.Properties.ZUS.Required {
				assert.Contains(t, zus, field)
			}
			if name == "partial_month" || name == "holiday" {
				assert.Contains(t, zus, name, "the export has the block")
			}
			for _, field := range []string{"relief_ends", "small_plus", "partial_month", "holiday"} {
				if _, ok := zus[field]; ok {
					assert.Contains(t, schema.Properties.ZUS.Properties, field)
				}
			}
			vat := doc["vat"].(map[string]any)
			for _, field := range schema.Properties.VAT.Required {
				assert.Contains(t, vat, field)
			}
			for field := range vat {
				if field != "due" && field != "pending" && field != "rows" {
					assert.Contains(t, schema.Properties.VAT.Properties, field, "vat field %q is not in the schema", field)
				}
			}
			if name == "quarterly month 1" {
				// the schema's then: the ledger, the filing and the carry
				for _, field := range []string{"filing", "carry"} {
					assert.Contains(t, vat, field)
				}
				for _, field := range []string{"p_11", "p_12", "vat_due", "p_38", "p_51", "quarter"} {
					assert.NotContains(t, vat, field, "a ledger-only month has no declaration")
				}
				return
			}
			// the schema's else: every other month has the declaration's fields
			for _, field := range []string{"p_11", "p_12", "vat_due"} {
				assert.Contains(t, vat, field)
			}
			switch name {
			case "quarterly month 3":
				assert.Equal(t, "quarterly", vat["filing"])
				assert.Equal(t, map[string]any{"from": "2026-10-01", "to": "2026-12-31"}, vat["quarter"])
				assert.NotContains(t, vat, "carry")
			case "domestic purchases":
				assert.Contains(t, vat, "purchase_rows")
				assert.Contains(t, vat, "p_41")
			case "purchases":
				assert.Contains(t, vat, "import_rows")
				assert.Contains(t, vat, "p_28")
			default:
				assert.NotContains(t, vat, "import_rows", "no purchase fields without purchases")
				assert.NotContains(t, vat, "p_27")
				assert.NotContains(t, vat, "filing", "a monthly month has no filing")
			}
		})
	}
}

// quarterlyInputs are the test inputs filed quarterly from Q4 2026, after
// monthly months
func quarterlyInputs(t *testing.T) Inputs {
	t.Helper()
	in := testInputs(t)
	in.Settings.Periods = append(in.Settings.Periods, SettingsPeriod{From: month("2026-10"), VATMethod: VATCash, EUServicesVATTaxPoint: TaxPointCompletion, VATFiling: VATFilingQuarterly})
	return in
}

func TestDerived_Deterministic(t *testing.T) {
	in := testInputs(t)
	addSale(t, &in, "FV/2026/10/001", "2026-10-31", "1000", "2026-11-05")
	addSale(t, &in, "FV/2026/09/002", "2026-09-30", "250", "2026-10-06")
	in.ZUS = []ZUSPayment{
		{Date: mustDate("2026-10-18"), ForMonth: NewMonth(2026, time.October), Social: NewMoney(dec("1"))},
		{Date: mustDate("2026-09-18"), ForMonth: NewMonth(2026, time.September), Social: NewMoney(dec("2"))},
	}

	first, err := Replay(in, nil, nil).Derived()
	require.NoError(t, err)

	// the same documents in another order
	in.Sales[0], in.Sales[2] = in.Sales[2], in.Sales[0]
	in.ZUS[0], in.ZUS[1] = in.ZUS[1], in.ZUS[0]
	second, err := Replay(in, nil, nil).Derived()
	require.NoError(t, err)

	require.Equal(t, keys(first), keys(second))
	for name := range first {
		assert.True(t, bytes.Equal(first[name], second[name]), "%s differs", name)
	}
	assert.Contains(t, first, "derived/register/2026.csv")
	assert.Contains(t, first, "derived/periods/2026-09.json")
	assert.Contains(t, first, "derived/periods/2026-10.json")
	assert.True(t, bytes.HasSuffix(first["derived/periods/2026-09.json"], []byte("}\n")))
}

func TestWriteSummary(t *testing.T) {
	in := testInputs(t)
	in.KSeF = []KSeFNumber{{Invoice: "FV/2026/09/001", KSeFNumber: "K-1"}}
	var buf bytes.Buffer
	WriteSummary(&buf, Replay(in, nil, nil).Export(september))
	out := buf.String()

	assert.Contains(t, out, "2026-09 (open)\n")
	assert.Contains(t, out, "rate NBP")
	assert.Contains(t, out, "4.2029 EUR/PLN (pit, vat)")
	assert.Contains(t, out, "FV/2026/09/001")
	assert.Contains(t, out, "12%")
	assert.Contains(t, out, "PPE 2026-09 (due 2026-10-20)")
	assert.Contains(t, out, "KSeF K-1")
	assert.Contains(t, out, "P_11 21015  P_12 21015  VAT due 0")
	assert.Contains(t, out, "LT  123456789  21015")
	assert.NotContains(t, out, "PROBLEMS")
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// holidayRecordInputs is recordInputs with preferential ZUS from 2026-09 and
// wakacje składkowe in it
func holidayRecordInputs(t *testing.T) Inputs {
	t.Helper()
	in := recordInputs(t, zusRecord("2026-09", ZUSPreferential, ""))
	in.ZUSHolidays = []ZUSHoliday{zusHoliday("2026-09")}
	return in
}

// recordInputs is testInputs with the ZUS status in a zus-status record
// instead of the settings
func recordInputs(t *testing.T, record string) Inputs {
	t.Helper()
	in := testInputs(t)
	settings := *in.Settings
	settings.Periods = nil
	for _, sp := range in.Settings.Periods {
		sp.ZUSType, sp.SicknessInsurance = "", nil
		settings.Periods = append(settings.Periods, sp)
	}
	in.Settings = &settings
	z, err := Decode[ZUSStatus]([]byte(record))
	require.NoError(t, err)
	in.ZUSStatuses = []ZUSStatus{z}
	return in
}

func TestExport_StartRelief(t *testing.T) {
	in := recordInputs(t, zusRecord("2026-09", ZUSStartRelief, `"business_start":"2026-09-01"`))
	e := Replay(in, nil, nil).Export(september)
	assert.Nil(t, e.Settings.SicknessInsurance)

	b, err := MarshalExport(e)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"zus_type": "start_relief"`)
	assert.Contains(t, string(b), `"relief_ends": "2027-02-28"`)
	assert.NotContains(t, string(b), `"small_plus"`)
	settings := string(b)[strings.Index(string(b), `"settings"`):strings.Index(string(b), `"fx"`)]
	assert.NotContains(t, settings, "zus_type", "no legacy ZUS in the settings")

	var buf bytes.Buffer
	WriteSummary(&buf, e)
	assert.Contains(t, buf.String(), "  ulga na start, contribution base (podstawa wymiaru) 0.00\n  ulga na start until 2027-02-28, no social contributions\n")
}

func TestExport_SmallPlus(t *testing.T) {
	in := recordInputs(t, zusRecord("2026-09", ZUSSmallPlus, `"small_plus":{"income_year":2025,"annual_revenue":"84000.00","business_days":319}`))
	e := Replay(in, nil, nil).Export(september)

	b, err := MarshalExport(e)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"small_plus": {
      "income_year": 2025,
      "annual_revenue": "84000.00",
      "annual_income": "42000.00",
      "income_source": "record",
      "business_days": 319,
      "days_source": "record",
      "computed_base": "1974.92"
    }`)

	var buf bytes.Buffer
	WriteSummary(&buf, e)
	assert.Contains(t, buf.String(), "  Mały ZUS Plus, contribution base (podstawa wymiaru) 1974.92\n"+
		"  Mały ZUS Plus: 2025 revenue 84000.00 (record), income 42000.00, 319 days (record), computed base 1974.92\n")

	// a snapshot frozen before annual_revenue prints what it holds
	old := e
	old.ZUS.SmallPlus = &SmallPlusBase{IncomeYear: 2025, AnnualIncome: NewMoney(dec("84000.00")), IncomeSource: "record",
		BusinessDays: 319, DaysSource: "record", ComputedBase: NewMoney(dec("3949.84"))}
	buf.Reset()
	WriteSummary(&buf, old)
	assert.Contains(t, buf.String(), "  Mały ZUS Plus: 2025 income 84000.00 (record), 319 days (record), computed base 3949.84\n")

	in = recordInputs(t, zusRecord("2026-09", ZUSSmallPlus, `"small_plus":{"income_year":2025}`))
	buf.Reset()
	WriteSummary(&buf, Replay(in, nil, nil).Export(september))
	assert.Contains(t, buf.String(), "Mały ZUS Plus: no contribution base, the income figures are missing")
	assert.Contains(t, buf.String(), "the books do not hold 2025: small_plus needs annual_revenue and business_days")
}

func TestWriteSummaryStyled(t *testing.T) {
	mark := func(tag string) func(string) string {
		return func(s string) string { return "<" + tag + ">" + s + "</" + tag + ">" }
	}
	st := SummaryStyle{Heading: mark("h"), Alert: mark("a"), Problem: mark("p")}
	unmark := strings.NewReplacer("<h>", "", "</h>", "", "<a>", "", "</a>", "", "<p>", "", "</p>", "")

	in := testInputs(t)
	e := Replay(in, nil, nil).Export(september)
	e.Problems = append(e.Problems, newProblem("fx", "EUR", "2026-09",
		i18n.M("no stored fetch covers %s..%s (run: aga books fx-fetch)", "2026-09-20", "2026-09-29")))
	var plain, styled bytes.Buffer
	WriteSummary(&plain, e)
	WriteSummaryStyled(&styled, e, st)
	out := styled.String()
	assert.Equal(t, plain.String(), unmark.Replace(out), "without the marks, the plain summary")
	assert.True(t, strings.HasPrefix(out, "<h>2026-09 (open)</h>\n"), out)
	for _, h := range []string{"EWIDENCJA PRZYCHODÓW", "PPE 2026-09 (due 2026-10-20)", "ZUS DRA 2026-09 (due 2026-10-20)",
		"JPK_V7M 2026-09 (due 2026-10-25)", "VAT-UE 2026-09 part E (due 2026-10-25)"} {
		assert.Contains(t, out, "\n\n<h>"+h+"</h>\n", "the heading painted, its newlines outside")
	}
	assert.Contains(t, out, "\n\n<a>PROBLEMS</a>\n  <p>")

	var pre bytes.Buffer
	WritePreStartSummaryStyled(&pre, PreStartExport{Period: september}, st)
	assert.True(t, strings.HasPrefix(pre.String(), "<h>2026-09 (before the books start: ZUS DRA only)</h>\n"), pre.String())
}

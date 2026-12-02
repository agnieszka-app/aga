package books

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testInputs is one September invoice of 5000 EUR, imported 2026-10-06, with
// autumn EUR rates; eurAutumn2026 gives day D the rate 4.2000 + D/10000
func testInputs(t *testing.T) Inputs {
	t.Helper()
	settings, err := Decode[Settings]([]byte(validSettingsJSON))
	require.NoError(t, err)
	params, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	inv := validInvoice(t)

	return Inputs{
		Settings: &settings,
		Params:   map[int]Params{2026: params},
		Sales: []StoredSale{{
			Invoice: inv,
			Meta:    ImportMeta{Schema: SchemaImportMeta, Invoice: inv.Number, ImportedOn: mustDate("2026-10-06"), SourceFile: "FV.pdf"},
		}},
		FX:          []FXRates{eurAutumn2026()},
		HealthModes: healthModes(HealthCurrentYear, 2025, 2026, 2027),
		Hash:        "test",
	}
}

// healthModes records mode for each year
func healthModes(mode string, years ...int) []HealthMode {
	var out []HealthMode
	for _, y := range years {
		out = append(out, HealthMode{Schema: SchemaHealthMode, Year: y, Mode: mode, RecordedOn: mustDate("2026-01-10")})
	}
	return out
}

func setTaxPoint(in *Inputs, point string) {
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].EUServicesVATTaxPoint = point
	}
}

func pay(number, date, amount string, seq int) Payment {
	return Payment{Schema: SchemaPayment, Invoice: number, Date: mustDate(date), Amount: NewMoney(dec(amount)), Currency: "EUR", Seq: seq}
}

func addSale(t *testing.T, in *Inputs, number, to, net, imported string) {
	t.Helper()
	inv := validInvoice(t)
	inv.Number = number
	inv.ServicePeriod = Period{From: mustDate(to).Month().FirstDay(), To: mustDate(to)}
	inv.Items = []InvoiceItem{{Name: "Work", Quantity: NewFraction(dec("1")), Unit: "service", NetPrice: NewMoney(dec(net))}}
	inv.NetTotal = NewMoney(dec(net))
	in.Sales = append(in.Sales, StoredSale{Invoice: inv, Meta: ImportMeta{Invoice: number, ImportedOn: mustDate(imported)}})
}

func TestReplay_CompletionTaxPoint(t *testing.T) {
	l := Replay(testInputs(t), nil, nil)
	require.Empty(t, l.Problems)
	require.Len(t, l.Sales, 1)
	s := l.Sales[0]

	assert.Equal(t, "2026-09", s.PITPeriod.String())
	require.NotNil(t, s.PIT)
	assert.Equal(t, "2026-09-29", s.PIT.Rate.EffectiveDate.String())
	assert.Equal(t, "4.2029", s.PIT.Rate.Rate.StringFixed(4))
	assert.Equal(t, "21014.50", s.PIT.PLN.StringFixed(2))

	require.Len(t, s.VAT, 1)
	v := s.VAT[0]
	assert.Equal(t, "completion", v.Cause)
	assert.Equal(t, "2026-09", v.Period.String())
	require.NotNil(t, v.PLN)
	assert.Equal(t, "21014.50", v.PLN.StringFixed(2))

	assert.Equal(t, []string{"2026-09"}, monthStrings(l.Open))
}

func TestReplay_EUServicesTaxedAtCompletion(t *testing.T) {
	// art. 28b services: VAT in the month the service is completed, also under
	// the cash method and whenever the invoice is paid
	in := testInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-11-12", "3000", 1), pay("FV/2026/09/001", "2026-10-14", "2000", 2)}

	l := Replay(storedFX(in), nil, nil)
	require.Empty(t, l.Problems)
	vat := l.Sales[0].VAT
	require.Len(t, vat, 1, "one portion, not one per payment")
	assert.Equal(t, "completion", vat[0].Cause)
	assert.Equal(t, "2026-09", vat[0].Period.String())
	assert.Equal(t, "5000.00", vat[0].Amount.StringFixed(2))
	assert.Equal(t, VATCash, in.Settings.Periods[0].VATMethod, "the test books use the cash method")
}

func TestSettings_PaymentTaxPointIsInvalid(t *testing.T) {
	in := testInputs(t)
	setTaxPoint(&in, "payment")
	msg := joinProblems(in.Settings.Validate())
	assert.Contains(t, msg, `eu_services_vat_tax_point "payment" is not allowed: services to businesses abroad, in the EU or outside it (art. 28b, reverse charge), are reported in the month the service is completed`)
}

func TestReplay_ProblemsAreCollected(t *testing.T) {
	in := testInputs(t)
	in.Sales = append(in.Sales, in.Sales[0])
	in.KSeF = []KSeFNumber{{Invoice: "FV/404", KSeFNumber: "K-404"}}
	in.Payments = []Payment{
		pay("FV/404", "2026-10-14", "1", 1),
		{Invoice: "FV/2026/09/001", Date: mustDate("2026-10-14"), Amount: NewMoney(dec("1")), Currency: "USD", Seq: 1},
		pay("FV/2026/09/001", "2026-10-15", "6000", 1),
	}
	in.Settings.TaxpayerNIP = "1234563218"

	l := Replay(in, nil, nil)
	kinds := map[string]bool{}
	for _, p := range l.Problems {
		kinds[p.Kind] = true
	}
	for _, want := range []string{"duplicate_invoice", "unknown_invoice", "payment_currency", "overpayment", "foreign_seller"} {
		assert.True(t, kinds[want], "missing problem %s in %v", want, l.Problems)
	}
}

func TestReplay_MissingRateAndSettingsAreScopedToTheMonth(t *testing.T) {
	in := testInputs(t)
	in.FX = nil

	l := Replay(in, nil, nil)
	require.Len(t, l.Problems, 1, "PIT and VAT need the same rate; reported once")
	assert.Equal(t, "fx_missing", l.Problems[0].Kind)
	assert.Equal(t, "2026-09", l.Problems[0].Period)
	assert.Nil(t, l.Sales[0].PIT)

	in = testInputs(t)
	in.Settings.Periods = in.Settings.Periods[1:] // settings only from July
	addSale(t, &in, "FV/2026/05/001", "2026-05-31", "100", "2026-06-02")
	l = Replay(in, nil, nil)
	var found bool
	for _, p := range l.Problems {
		if p.Kind == "missing_settings" {
			found = true
			assert.Equal(t, "2026-05", p.Period)
		}
	}
	assert.True(t, found)
}

func TestReplay_OpenMonths(t *testing.T) {
	in := testInputs(t)
	in.ZUS = []ZUSPayment{{Date: mustDate("2026-10-18"), ForMonth: NewMonth(2026, time.October), Social: NewMoney(dec("1")), Health: NewMoney(dec("1"))}}

	l := Replay(in, nil, nil)
	assert.Equal(t, []string{"2026-09", "2026-10"}, monthStrings(l.Open))

	closed := []Closed{{Month: NewMonth(2026, time.September)}}
	l = Replay(in, nil, closed)
	assert.Equal(t, []string{"2026-10"}, monthStrings(l.Open))
	assert.True(t, l.IsClosed(NewMonth(2026, time.September)))

	closed = append(closed, Closed{Month: NewMonth(2026, time.October)})
	l = Replay(in, nil, closed)
	assert.Equal(t, []string{"2026-11"}, monthStrings(l.Open), "after the last closed month there is always one open month")

	empty := Replay(Inputs{Settings: in.Settings}, nil, nil)
	assert.Empty(t, empty.Open)
}

func TestRegister_NumberingAndFreezing(t *testing.T) {
	in := testInputs(t)
	addSale(t, &in, "FV/2026/10/001", "2026-10-31", "1000", "2026-11-05")
	addSale(t, &in, "FV/2026/10/002", "2026-10-31", "500", "2026-11-05")

	l := Replay(in, nil, nil)
	reg := l.Register[2026]
	require.Len(t, reg, 3)
	assert.Equal(t, []string{"FV/2026/09/001", "FV/2026/10/001", "FV/2026/10/002"}, documents(reg))
	assert.Equal(t, []int{1, 2, 3}, lps(reg))
	assert.Equal(t, "2026-10-06", reg[0].EntryDate.String())
	assert.Equal(t, "0.12", reg[0].Rate.String())

	// September closed with its entry frozen as lp 1; a late import dated in
	// August (a closed-month change, handled as a correction) must not renumber
	frozen := []RegisterEntry{{LP: 1, EntryDate: mustDate("2026-10-06"), RevenueDate: mustDate("2026-09-30"), Document: "FV/2026/09/001", Rate: in.Settings.RyczaltRate, Amount: NewMoney(dec("21014.50"))}}
	closed := []Closed{{Month: NewMonth(2026, time.August)}, {Month: NewMonth(2026, time.September), Register: frozen}}
	addSale(t, &in, "FV/2026/08/009", "2026-08-31", "100", "2026-11-06")

	l = Replay(in, nil, closed)
	reg = l.Register[2026]
	assert.Equal(t, []string{"FV/2026/09/001", "FV/2026/10/001", "FV/2026/10/002"}, documents(reg))
	assert.Equal(t, []int{1, 2, 3}, lps(reg))
}

func TestRegisterCSV(t *testing.T) {
	l := Replay(testInputs(t), nil, nil)
	assert.Equal(t,
		"lp,entry_date,revenue_date,document,rate,amount,notes\n"+
			"1,2026-10-06,2026-09-30,FV/2026/09/001,0.12,21014.50,\n",
		string(RegisterCSV(l.Register[2026])))
}

func TestNeededFXDates(t *testing.T) {
	in := testInputs(t)
	in.Payments = []Payment{pay("FV/2026/09/001", "2026-10-14", "1000", 1)}
	in.FX = nil

	l := Replay(in, nil, nil)
	got := l.NeededFXDates()
	assert.Equal(t, []string{"2026-09-30", "2026-10-14"}, dateStrings(got["EUR"]), "the revenue date, and the payment for its exchange difference")
}

func monthStrings(ms []Month) []string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.String())
	}
	return out
}

func dateStrings(ds []Date) []string {
	out := []string{}
	for _, d := range ds {
		out = append(out, d.String())
	}
	return out
}

func documents(entries []RegisterEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Document)
	}
	return out
}

func lps(entries []RegisterEntry) []int {
	var out []int
	for _, e := range entries {
		out = append(out, e.LP)
	}
	return out
}

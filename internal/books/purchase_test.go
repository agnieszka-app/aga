package books

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// a US annual subscription paid by card on the day of the invoice
const usPurchaseJSON = `{
  "schema": "purchase-invoice/v1",
  "number": "INV-2026-0912",
  "issue_date": "2026-09-03",
  "service_period": {"from": "2026-09-03", "to": "2027-09-02"},
  "currency": "USD",
  "supplier": {"name": "Acme Software Inc.", "country": "US", "vat_id": ""},
  "items": [{"name": "Pro plan, annual", "quantity": "1", "unit": "service", "net_price": "199.00"}],
  "net_total": "199.00",
  "vat_treatment": "reverse_charge",
  "payments": [{"date": "2026-09-03", "amount": "199.00"}],
  "source": {"file": "Acme-receipt-0912.pdf", "sha256": "` + testSHA + `"}
}`

// an Irish monthly subscription, unpaid on the document, with a discount line
const iePurchaseJSON = `{
  "schema": "purchase-invoice/v1",
  "number": "IE-5501",
  "issue_date": "2026-09-30",
  "received_date": "2026-10-01",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "supplier": {"name": "Cloud Ireland Ltd", "country": "IE", "vat_id": "IE1234567T"},
  "items": [
    {"name": "Workspace, September", "quantity": "2", "unit": "seat", "net_price": "12.00"},
    {"name": "Discount", "quantity": "1", "unit": "service", "net_price": "-4.00"}
  ],
  "net_total": "20.00",
  "vat_treatment": "reverse_charge",
  "deductible": true,
  "vat_rate": "23",
  "source": {"file": "IE-5501.pdf", "sha256": "` + testSHA + `"}
}`

func decodePurchase(t *testing.T, s string) PurchaseInvoice {
	t.Helper()
	p, err := Decode[PurchaseInvoice]([]byte(s))
	require.NoError(t, err)
	return p
}

func TestPurchaseInvoice_Valid(t *testing.T) {
	us := decodePurchase(t, usPurchaseJSON)
	assert.Empty(t, us.Validate())
	assert.False(t, us.FromEU())
	assert.True(t, us.IsDeductible(), "deductible by default")
	assert.Equal(t, "23", us.Rate(), "23 by default")
	assert.True(t, us.VATFraction().Equal(dec("0.23")))
	assert.Equal(t, "2026-09-03", us.Received().String(), "received defaults to the issue date")
	assert.Equal(t, "acme-software-inc--INV-2026-0912", us.ID())

	ie := decodePurchase(t, iePurchaseJSON)
	assert.Empty(t, ie.Validate(), "a negative discount line is fine")
	assert.True(t, ie.FromEU())
	assert.Equal(t, "2026-10-01", ie.Received().String())
}

func TestPurchaseInvoice_Failures(t *testing.T) {
	no := false
	tests := []struct {
		name    string
		edit    func(*PurchaseInvoice)
		wantMsg string
	}{
		{"no number", func(p *PurchaseInvoice) { p.Number = "" }, "number is required"},
		{"received before issue", func(p *PurchaseInvoice) { d := NewDate(2026, time.September, 1); p.ReceivedDate = &d }, "received_date 2026-09-01 is before issue_date 2026-09-03"},
		{"period reversed", func(p *PurchaseInvoice) { p.ServicePeriod.To = NewDate(2026, time.August, 1) }, "ends (2026-08-01) before it starts"},
		{"bad currency", func(p *PurchaseInvoice) { p.Currency = "usd" }, `currency "usd"`},
		{"no supplier name", func(p *PurchaseInvoice) { p.Supplier.Name = "" }, "supplier.name is required"},
		{"supplier name without letters", func(p *PurchaseInvoice) { p.Supplier.Name = "ООО" }, "has no letters or digits"},
		{"bad country", func(p *PurchaseInvoice) { p.Supplier.Country = "USA" }, `supplier.country "USA"`},
		{"polish supplier", func(p *PurchaseInvoice) { p.Supplier.Country = "PL" }, "a Polish supplier's invoice is a domestic-purchase/v1 document"},
		{"EU without VAT ID", func(p *PurchaseInvoice) { p.Supplier.Country = "DE" }, `supplier.vat_id "" must start with DE`},
		{"greek VAT prefix", func(p *PurchaseInvoice) { p.Supplier.Country, p.Supplier.VATID = "GR", "GR123" }, "must start with EL"},
		{"totals mismatch", func(p *PurchaseInvoice) { p.NetTotal = NewMoney(dec("199.01")) }, "net_total 199.01 does not match the items (199.00)"},
		{"zero price", func(p *PurchaseInvoice) { p.Items[0].NetPrice = NewMoney(dec("0")) }, "items[0].net_price must not be zero"},
		{"negative total", func(p *PurchaseInvoice) {
			p.Items[0].NetPrice, p.NetTotal = NewMoney(dec("-5")), NewMoney(dec("-5"))
			p.Payments = nil
		}, "net_total must be positive"},
		{"other treatment", func(p *PurchaseInvoice) { p.VATTreatment = "standard" }, `vat_treatment "standard"`},
		{"bad rate", func(p *PurchaseInvoice) { p.VATRate = "22" }, `vat_rate "22" is not one of 23, 8, 5, 0`},
		{"payment without date", func(p *PurchaseInvoice) { p.Payments[0].Date = Date{} }, "payments[0].date is required"},
		{"payment not positive", func(p *PurchaseInvoice) { p.Payments[0].Amount = NewMoney(dec("0")) }, "payments[0].amount must be positive"},
		{"overpaid", func(p *PurchaseInvoice) { p.Payments[0].Amount = NewMoney(dec("200")) }, "payments total 200.00, more than net_total 199.00"},
		{"no source", func(p *PurchaseInvoice) { p.Source.SHA256 = "" }, "source.sha256"},
		{"not deductible is fine", func(p *PurchaseInvoice) { p.Deductible = &no }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := decodePurchase(t, usPurchaseJSON)
			tt.edit(&p)
			got := joinProblems(p.Validate())
			if tt.wantMsg == "" {
				assert.Empty(t, got)
				return
			}
			assert.Contains(t, got, tt.wantMsg)
		})
	}
}

func TestPurchaseInvoice_Strict(t *testing.T) {
	_, err := Decode[PurchaseInvoice]([]byte(strings.Replace(usPurchaseJSON, `"vat_treatment"`, `"colour": "red", "vat_treatment"`, 1)))
	assert.ErrorContains(t, err, `unknown field "colour"`)
	_, err = Decode[PurchaseInvoice]([]byte(validInvoiceJSON))
	assert.Error(t, err, "a sale invoice is not a purchase")
}

func TestPurchaseSchema_RequiredFieldsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/purchase-invoice.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required []string `json:"required"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	require.NotEmpty(t, schema.Required)

	for _, field := range schema.Required {
		t.Run(field, func(t *testing.T) {
			var doc map[string]any
			require.NoError(t, json.Unmarshal([]byte(usPurchaseJSON), &doc))
			delete(doc, field)
			b, err := json.Marshal(doc)
			require.NoError(t, err)
			p, err := Decode[PurchaseInvoice](b)
			if err == nil {
				assert.NotEmpty(t, p.Validate(), "missing %q must be reported", field)
			}
		})
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Acme Software Inc.":   "acme-software-inc",
		"Łódź Soft sp. z o.o.": "lodz-soft-sp-z-o-o",
		"  Café -- Zürich  ":   "cafe-zurich",
		"ООО":                  "",
	} {
		assert.Equal(t, want, Slug(in), in)
	}
	assert.Equal(t, "acme--INV-1", PurchaseID("ACME", "INV 1"))
	assert.Equal(t, "inputs/purchases/2026/acme--INV-1.json", PurchasePath(2026, "acme--INV-1"))
	assert.Equal(t, "inputs/purchases/2026/acme--INV-1.meta.json", PurchaseMetaPath(2026, "acme--INV-1"))
}

func purchaseMeta(number string) []byte {
	return []byte(`{"schema":"import-meta/v1","invoice":"` + number + `","imported_on":"2026-10-06","source_file":"x.pdf"}`)
}

func TestLoadInputs_Purchases(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/purchases/2026/acme-software-inc--INV-2026-0912.json"] = &fstest.MapFile{Data: []byte(usPurchaseJSON)}
	fsys["inputs/purchases/2026/acme-software-inc--INV-2026-0912.meta.json"] = &fstest.MapFile{Data: purchaseMeta("INV-2026-0912")}
	fsys["inputs/purchases/2026/cloud-ireland-ltd--IE-5501.json"] = &fstest.MapFile{Data: []byte(iePurchaseJSON)}
	fsys["inputs/purchases/2026/cloud-ireland-ltd--IE-5501.meta.json"] = &fstest.MapFile{Data: purchaseMeta("IE-5501")}

	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.Len(t, in.Purchases, 2)
	assert.Equal(t, "INV-2026-0912", in.Purchases[0].Meta.Invoice)

	l := Replay(in, probs, nil)
	require.Len(t, l.Purchases, 2)
	assert.Equal(t, "acme-software-inc--INV-2026-0912", l.Purchases[0].ID)
	assert.Equal(t, "cloud-ireland-ltd--IE-5501", l.Purchases[1].ID)
}

func TestLoadInputs_PurchaseProblems(t *testing.T) {
	fsys := validInputsFS()
	// stored under the wrong year and without metadata
	fsys["inputs/purchases/2027/acme-software-inc--INV-2026-0912.json"] = &fstest.MapFile{Data: []byte(usPurchaseJSON)}
	// metadata left behind
	fsys["inputs/purchases/2026/gone--X.meta.json"] = &fstest.MapFile{Data: purchaseMeta("X")}
	// no metadata
	fsys["inputs/purchases/2026/cloud-ireland-ltd--IE-5501.json"] = &fstest.MapFile{Data: []byte(iePurchaseJSON)}

	_, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	msg := joinProblems(probs)
	assert.Contains(t, msg, "purchase INV-2026-0912 belongs at inputs/purchases/2026/acme-software-inc--INV-2026-0912.json")
	assert.Contains(t, msg, "inputs/purchases/2026/gone--X.meta.json: import metadata without an invoice")
	assert.Contains(t, msg, "inputs/purchases/2026/cloud-ireland-ltd--IE-5501.json: missing import metadata")
}

func TestReplay_SameNumberFromTwoSuppliers(t *testing.T) {
	other := strings.Replace(usPurchaseJSON, "Acme Software Inc.", "Other Corp", 1)
	in := Inputs{Purchases: []StoredPurchase{
		{Invoice: decodePurchase(t, usPurchaseJSON)},
		{Invoice: decodePurchase(t, other)},
		{Invoice: decodePurchase(t, usPurchaseJSON)},
	}}
	l := &Ledger{}
	l.joinPurchases(in)
	require.Len(t, l.Purchases, 2, "same number, different suppliers: two purchases")
	assert.Equal(t, "other-corp--INV-2026-0912", l.Purchases[1].ID)
	assert.Contains(t, joinProblems(l.Problems), "purchase INV-2026-0912 from Acme Software Inc.: imported more than once")
}

func purchasePayment(supplier, number, date, amount, currency string, seq int) Payment {
	return Payment{Schema: SchemaPayment, Invoice: number, Date: mustDate(date), Amount: NewMoney(dec(amount)),
		Currency: currency, Seq: seq, Document: DocumentPurchase, Supplier: supplier}
}

func TestPayment_PurchaseFields(t *testing.T) {
	ok := purchasePayment("cloud-ireland-ltd", "IE-5501", "2026-10-05", "20", "EUR", 1)
	assert.Empty(t, ok.Validate())

	bad := ok
	bad.Document = "sale"
	assert.Contains(t, joinProblems(bad.Validate()), `document "sale" is not supported`)
	bad = ok
	bad.Supplier = ""
	assert.Contains(t, joinProblems(bad.Validate()), "a purchase payment needs the supplier slug")
	bad.Supplier = "Cloud Ireland"
	assert.Contains(t, joinProblems(bad.Validate()), "needs the supplier slug")
	sale := pay("FV/1", "2026-10-05", "10", 1)
	sale.Supplier = "x"
	assert.Contains(t, joinProblems(sale.Validate()), "supplier is only for a purchase payment")

	b, err := MarshalDocument(pay("FV/1", "2026-10-05", "10", 1))
	require.NoError(t, err)
	assert.NotContains(t, string(b), "document", "sale payments are written as before")
	assert.Equal(t, "inputs/payments/2026/purchases/2026-10-05_cloud-ireland-ltd--IE-5501_01.json",
		PurchasePaymentPath(mustDate("2026-10-05"), "cloud-ireland-ltd--IE-5501", 1))
}

func TestLoadInputs_PurchasePaymentPaths(t *testing.T) {
	payJSON := `{"schema":"payment/v1","invoice":"IE-5501","date":"2026-10-05","amount":"20","currency":"EUR","seq":1,"document":"purchase","supplier":"cloud-ireland-ltd"}`
	fsys := validInputsFS()
	fsys["inputs/payments/2026/purchases/2026-10-05_cloud-ireland-ltd--IE-5501_01.json"] = &fstest.MapFile{Data: []byte(payJSON)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	assert.Len(t, in.Payments, 2)

	fsys = validInputsFS()
	fsys["inputs/payments/2026/2026-10-05_IE-5501_01.json"] = &fstest.MapFile{Data: []byte(payJSON)}
	fsys["inputs/payments/2026/purchases/2026-10-14_FV-2026-09-001_01.json"] = fsys["inputs/payments/2026/2026-10-14_FV-2026-09-001_01.json"]
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	msg := joinProblems(probs)
	assert.Contains(t, msg, "purchase payment belongs at inputs/payments/2026/purchases/2026-10-05_cloud-ireland-ltd--IE-5501_01.json")
	assert.Contains(t, msg, "inputs/payments/2026/purchases/2026-10-14_FV-2026-09-001_01.json: payment belongs at inputs/payments/2026/2026-10-14_FV-2026-09-001_01.json")
}

func TestReplay_PurchasePayments(t *testing.T) {
	ie := decodePurchase(t, iePurchaseJSON)
	us := decodePurchase(t, usPurchaseJSON)
	in := testInputs(t)
	in.Purchases = []StoredPurchase{{Invoice: ie}, {Invoice: us}}
	in.Payments = append(in.Payments,
		purchasePayment("cloud-ireland-ltd", "IE-5501", "2026-10-20", "5", "EUR", 1),
		purchasePayment("cloud-ireland-ltd", "IE-5501", "2026-10-05", "10", "EUR", 1),
		purchasePayment("cloud-ireland-ltd", "IE-404", "2026-10-05", "10", "EUR", 1),
		purchasePayment("cloud-ireland-ltd", "IE-5501", "2026-10-06", "1", "USD", 1),
		purchasePayment("acme-software-inc", "INV-2026-0912", "2026-09-04", "1", "USD", 1),
	)
	l := Replay(in, nil, nil)

	require.Len(t, l.Purchases, 2)
	byID := map[string]Purchase{}
	for _, p := range l.Purchases {
		byID[p.ID] = p
	}
	irish := byID["cloud-ireland-ltd--IE-5501"]
	require.Len(t, irish.Payments, 2)
	assert.Equal(t, "2026-10-05", irish.Payments[0].Date.String(), "in date order")
	assert.Equal(t, "15.00", irish.Paid.StringFixed(2))
	acme := byID["acme-software-inc--INV-2026-0912"]
	require.Len(t, acme.Payments, 1, "only the document's payment")
	assert.Equal(t, "199.00", acme.Paid.StringFixed(2))

	msg := joinProblems(l.Problems)
	assert.Contains(t, msg, "refers to unknown purchase IE-404 from cloud-ireland-ltd")
	assert.Contains(t, msg, "payment of 2026-10-06 is in USD, the invoice in EUR")
	assert.Contains(t, msg, "the document already lists its payments")
	for _, s := range l.Sales {
		for _, p := range s.Payments {
			assert.False(t, p.ForPurchase(), "sales never get purchase payments")
		}
	}
	assert.NotContains(t, msg, "refers to unknown invoice IE-5501")
}

func TestReplay_PurchaseOverpayment(t *testing.T) {
	in := testInputs(t)
	in.Purchases = []StoredPurchase{{Invoice: decodePurchase(t, iePurchaseJSON)}}
	in.Payments = append(in.Payments,
		purchasePayment("cloud-ireland-ltd", "IE-5501", "2026-10-05", "15", "EUR", 1),
		purchasePayment("cloud-ireland-ltd", "IE-5501", "2026-10-05", "15", "EUR", 2))
	l := Replay(in, nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "purchase IE-5501 from Cloud Ireland Ltd: paid 30.00, invoice total 20.00")
}

// usdRates covers from..to with business-day USD rates 3.8000 + day/10000
func usdRates(from, to string) FXRates {
	f := rates(from, to)
	f.Currency = "USD"
	for i := range f.Rates {
		f.Rates[i].Rate = NewRate(f.Rates[i].Rate.Sub(dec("0.4")))
	}
	return f
}

// purchaseInputs are the test inputs with the given purchases and USD rates
// for August to October
func purchaseInputs(t *testing.T, purchases ...PurchaseInvoice) Inputs {
	t.Helper()
	in := testInputs(t)
	in.FX = append(in.FX, usdRates("2026-08-20", "2026-10-31"))
	for _, p := range purchases {
		in.Purchases = append(in.Purchases, StoredPurchase{Invoice: p})
	}
	return in
}

func portionStrings(ps []PurchasePortion) []string {
	var out []string
	for _, p := range ps {
		s := p.TaxPoint.String() + " " + p.Cause + " " + p.Amount.StringFixed(2)
		if p.NetPLN != nil {
			s += " → " + p.NetPLN.StringFixed(2) + " PLN, VAT " + p.VAT.StringFixed(2) + " @" + p.Rate.EffectiveDate.String()
		}
		out = append(out, s)
	}
	return out
}

func TestPurchasePortions_AnnualPaidUpFront(t *testing.T) {
	l := Replay(purchaseInputs(t, decodePurchase(t, usPurchaseJSON)), nil, nil)

	require.Len(t, l.Purchases, 1)
	// rate of the last business day before 2026-09-03: 3.8002; 199 × 3.8002 = 756.2398
	assert.Equal(t, []string{"2026-09-03 payment 199.00 → 756.24 PLN, VAT 173.94 @2026-09-02"}, portionStrings(l.Purchases[0].Portions))
	assert.Equal(t, []string{"2026-09"}, monthStrings(l.Open), "the service end in 2027 opens no months")
	assert.Equal(t, []string{"2026-09-03"}, dateStrings(l.NeededFXDates()["USD"]))

	var usd []string
	for _, u := range l.Export(NewMonth(2026, time.September)).FX {
		if u.Currency == "USD" {
			usd = append(usd, u.EffectiveDate.String()+" "+strings.Join(u.UsedFor, ","))
		}
	}
	assert.Equal(t, []string{"2026-09-02 vat"}, usd, "the export lists the purchase rate")
}

func TestPurchasePortions_MonthlyUnpaid(t *testing.T) {
	ie := decodePurchase(t, iePurchaseJSON)
	ie.IssueDate, ie.ReceivedDate = mustDate("2026-09-30"), nil
	ie.ServicePeriod = Period{From: mustDate("2026-10-01"), To: mustDate("2026-10-31")}
	l := Replay(purchaseInputs(t, ie), nil, nil)

	// EUR rate of 2026-10-30: 4.2030; 20 × 4.2030 = 84.06
	assert.Equal(t, []string{"2026-10-31 completion 20.00 → 84.06 PLN, VAT 19.33 @2026-10-30"}, portionStrings(l.Purchases[0].Portions))
	assert.Equal(t, []string{"2026-09", "2026-10"}, monthStrings(l.Open), "the unpaid rest opens its month")
}

func TestPurchasePortions_PartPayments(t *testing.T) {
	ie := decodePurchase(t, iePurchaseJSON)
	ie.Payments = []DocumentPayment{
		{Date: mustDate("2026-09-25"), Amount: NewMoney(dec("10"))},
		{Date: mustDate("2026-09-28"), Amount: NewMoney(dec("5"))},
		{Date: mustDate("2026-10-05"), Amount: NewMoney(dec("5"))},
	}
	l := Replay(purchaseInputs(t, ie), nil, nil)

	assert.Equal(t, []string{
		"2026-09-25 payment 10.00 → 42.02 PLN, VAT 9.66 @2026-09-24",
		"2026-09-28 payment 5.00 → 21.01 PLN, VAT 4.83 @2026-09-25",
		"2026-09-30 completion 5.00 → 21.01 PLN, VAT 4.83 @2026-09-29",
	}, portionStrings(l.Purchases[0].Portions), "the payment after completion adds nothing")
	assert.Equal(t, []string{"2026-09", "2026-10"}, monthStrings(l.Open), "its month still opens")
}

func TestPurchasePortions_OverlappingPaymentsCapAtTotal(t *testing.T) {
	p := Purchase{Invoice: decodePurchase(t, usPurchaseJSON), Payments: []DocumentPayment{
		{Date: mustDate("2026-09-03"), Amount: NewMoney(dec("150"))},
		{Date: mustDate("2026-09-10"), Amount: NewMoney(dec("100"))},
		{Date: mustDate("2026-09-11"), Amount: NewMoney(dec("100"))},
	}}
	assert.Equal(t, []string{"2026-09-03 payment 150.00", "2026-09-10 payment 49.00"}, portionStrings(purchasePortions(p)))
}

func TestPurchasePortions_RateAndConversion(t *testing.T) {
	us := decodePurchase(t, usPurchaseJSON)
	us.VATRate = "8"
	l := Replay(purchaseInputs(t, us), nil, nil)
	assert.Equal(t, []string{"2026-09-03 payment 199.00 → 756.24 PLN, VAT 60.50 @2026-09-02"}, portionStrings(l.Purchases[0].Portions))

	in := testInputs(t) // no USD rates
	in.Purchases = []StoredPurchase{{Invoice: decodePurchase(t, usPurchaseJSON)}}
	l = Replay(in, nil, nil)
	assert.Equal(t, []string{"2026-09-03 payment 199.00"}, portionStrings(l.Purchases[0].Portions), "no rate, no amounts")
	var missing []Problem
	for _, p := range l.Problems {
		if p.Kind == "fx_missing" {
			missing = append(missing, p)
		}
	}
	require.Len(t, missing, 1)
	assert.Equal(t, "2026-09", missing[0].Period)
}

func TestPurchasePortions_BeforeTheBooksStart(t *testing.T) {
	in := startInputs(t, october)
	in.FX = append(in.FX, usdRates("2026-08-20", "2026-10-31"))
	in.Purchases = []StoredPurchase{{Invoice: decodePurchase(t, usPurchaseJSON)}}
	l := Replay(in, nil, nil)

	assert.Equal(t, []string{"2026-09-03 payment 199.00"}, portionStrings(l.Purchases[0].Portions), "settled before the books")
	assert.Empty(t, l.NeededFXDates()["USD"])
	assert.NotContains(t, monthStrings(l.Open), "2026-09")
}

func TestPurchasePortions_UnpaidLongerThanAYear(t *testing.T) {
	us := decodePurchase(t, usPurchaseJSON)
	us.ServicePeriod.To = mustDate("2027-09-03")
	l := Replay(purchaseInputs(t, us), nil, nil)
	assert.NotContains(t, joinProblems(l.Problems), "longer than a year", "paid up front: fine")

	us.Payments = nil
	l = Replay(purchaseInputs(t, us), nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "purchase INV-2026-0912 from Acme Software Inc.: unpaid services longer than a year are not supported yet")
	assert.Empty(t, l.Purchases[0].Portions)

	us.ServicePeriod.To = mustDate("2027-09-02")
	assert.False(t, longerThanYear(us.ServicePeriod), "exactly a year")
}

func TestPurchaseVAT_RowsAndTotals(t *testing.T) {
	l := Replay(purchaseInputs(t, decodePurchase(t, usPurchaseJSON), decodePurchase(t, iePurchaseJSON)), nil, nil)
	vat, ue := l.VAT(september)

	require.Len(t, vat.ImportRows, 2)
	us, ie := vat.ImportRows[0], vat.ImportRows[1]
	assert.Equal(t, "acme-software-inc--INV-2026-0912", us.Purchase)
	assert.Equal(t, FieldImportNonEU, us.Field)
	assert.Equal(t, "", us.SupplierVATID)
	assert.Equal(t, "756.24 173.94", us.Net.StringFixed(2)+" "+us.VAT.StringFixed(2))
	assert.Equal(t, FieldImportEU, ie.Field)
	assert.Equal(t, "1234567T", ie.SupplierVATID, "without the country prefix")
	assert.Equal(t, "2026-10-01", ie.ReceivedDate.String())
	assert.Equal(t, "completion", ie.Cause)
	// EUR rate of 2026-09-29: 4.2029; 20 × 4.2029 = 84.06
	assert.Equal(t, "84.06 19.33", ie.Net.StringFixed(2)+" "+ie.VAT.StringFixed(2))

	require.Len(t, vat.PurchaseRows, 2)
	assert.Equal(t, "84.06 19.33", vat.PurchaseRows[1].K42.StringFixed(2)+" "+vat.PurchaseRows[1].K43.StringFixed(2))
	// a foreign supplier's invoice is issued outside KSeF, on both sides
	for _, marker := range []string{us.KSeFMarker, ie.KSeFMarker, vat.PurchaseRows[0].KSeFMarker, vat.PurchaseRows[1].KSeFMarker} {
		assert.Equal(t, MarkerOutsideKSeF, marker)
	}
	assert.Empty(t, vat.PurchaseRows[0].KSeFNumber+vat.PurchaseRows[1].KSeFNumber)
	totals := strings.Join([]string{vat.P27.StringFixed(0), vat.P28.StringFixed(0), vat.P29.StringFixed(0),
		vat.P30.StringFixed(0), vat.P42.StringFixed(0), vat.P43.StringFixed(0), vat.VATDue.StringFixed(0), vat.P38.StringFixed(0), vat.P48.StringFixed(0), vat.P53.StringFixed(0)}, " ")
	assert.Equal(t, "756 174 84 19 840 193 0 193 193 0", totals)
	assert.Len(t, ue.Services, 1, "purchases are not in VAT-UE")
}

func TestPurchaseVAT_NotDeductible(t *testing.T) {
	no := false
	us := decodePurchase(t, usPurchaseJSON)
	us.Deductible = &no
	vat, _ := Replay(purchaseInputs(t, us), nil, nil).VAT(september)

	assert.Len(t, vat.ImportRows, 1)
	assert.Empty(t, vat.PurchaseRows)
	assert.Equal(t, "174", vat.VATDue.StringFixed(0))
	assert.True(t, vat.P43.IsZero())
}

func TestPurchaseVAT_RoundingSurplus(t *testing.T) {
	portion := func(net, vat string) []PurchasePortion {
		n, v := NewMoney(dec(net)), NewMoney(dec(vat))
		return []PurchasePortion{{TaxPoint: mustDate("2026-09-10"), Period: september, Cause: CausePayment, NetPLN: &n, VAT: &v}}
	}
	us, ie := decodePurchase(t, usPurchaseJSON), decodePurchase(t, iePurchaseJSON)
	l := &Ledger{Purchases: []Purchase{
		{ID: "a", Invoice: us, Portions: portion("1.74", "0.40")},
		{ID: "b", Invoice: ie, Portions: portion("1.74", "0.40")},
	}}
	vat, _ := l.VAT(september)
	// P_28 and P_30 round 0.40 down to 0, P_43 rounds 0.80 up to 1
	assert.Equal(t, "0 0 1", vat.P28.StringFixed(0)+" "+vat.P30.StringFixed(0)+" "+vat.P43.StringFixed(0))
	assert.Equal(t, "0", vat.VATDue.StringFixed(0))
	assert.Equal(t, "1 1", vat.P53.StringFixed(0)+" "+vat.P62.StringFixed(0), "the rounding surplus is carried")
}

func TestExport_WithoutPurchasesHasNoPurchaseFields(t *testing.T) {
	b, err := MarshalExport(Replay(testInputs(t), nil, nil).Export(september))
	require.NoError(t, err)
	for _, field := range []string{"import_rows", "purchase_rows", "p_27", "p_43", "p_38", "p_48", "p_62", "vat_surplus"} {
		assert.NotContains(t, string(b), field)
	}
}

func TestWriteSummary_Purchases(t *testing.T) {
	in := purchaseInputs(t, decodePurchase(t, usPurchaseJSON), decodePurchase(t, iePurchaseJSON))

	en := squash(summaryIn(t, i18n.EN, in))
	assert.Contains(t, en, " import of services (import usług)\n US Acme Software Inc. INV-2026-0912 tax point 2026-09-03 K_27 756.24 K_28 173.94\n")
	assert.Contains(t, en, " IE1234567T Cloud Ireland Ltd IE-5501 tax point 2026-09-30 K_29 84.06 K_30 19.33\n")
	assert.Contains(t, en, " deduction (VAT naliczony)\n")
	assert.Contains(t, en, " P_27 756 P_28 174 P_29 84 P_30 19 P_40 0 P_41 0 P_42 840 P_43 193\n")

	pl := squash(summaryIn(t, i18n.PL, in))
	assert.Contains(t, pl, " import usług\n")
	assert.Contains(t, pl, "obowiązek podatkowy 2026-09-03 K_27 756.24 K_28 173.94")
	assert.Contains(t, pl, " odliczenie (VAT naliczony)\n")
	assert.Contains(t, pl, "VAT do zapłaty 0")
}

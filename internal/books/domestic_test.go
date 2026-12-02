package books

import (
	"bytes"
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

// an accounting office, a mixed-use car's fuel and a workstation, received
// through KSeF the day after issue
const domesticJSON = `{
  "schema": "domestic-purchase/v1",
  "number": "FV/0412/09/2026",
  "issue_date": "2026-09-30",
  "sale_date": "2026-09-30",
  "ksef_number": "1234563218-20261001-ABCDEF123456-01",
  "currency": "PLN",
  "supplier": {"name": "Biuro Rachunkowe Sp. z o.o.", "nip": "1234563218"},
  "lines": [
    {"name": "Accounting, September", "net": "400.00", "vat_rate": "23", "vat": "92.00"},
    {"name": "Fuel", "quantity": "40", "unit": "l", "net": "200.00", "vat_rate": "23", "vat": "46.00", "deduction": "half"},
    {"name": "Workstation", "net": "12000.00", "vat_rate": "23", "vat": "2760.00", "fixed_asset": true},
    {"name": "Training", "net": "100.00", "vat_rate": "zw", "vat": "0.00"}
  ],
  "net_total": "12700.00",
  "vat_total": "2898.00",
  "gross_total": "15598.00",
  "source": {"file": "FV_0412.pdf", "sha256": "` + testSHA + `"}
}`

// a correction lowering the accounting line by 100 net
const domesticCorrectionJSON = `{
  "schema": "domestic-purchase/v1",
  "number": "KOR/0012/10/2026",
  "issue_date": "2026-10-10",
  "currency": "PLN",
  "supplier": {"name": "Biuro Rachunkowe Sp. z o.o.", "nip": "1234563218"},
  "corrects": {"number": "FV/0412/09/2026", "issue_date": "2026-09-30"},
  "lines": [{"name": "Accounting, September", "net": "-100.00", "vat_rate": "23", "vat": "-23.00"}],
  "net_total": "-100.00",
  "vat_total": "-23.00",
  "gross_total": "-123.00",
  "source": {"file": "KOR_0012.pdf", "sha256": "` + testSHA + `"}
}`

// an invoice in EUR from a Polish supplier, with the PLN VAT printed on it
const domesticEURJSON = `{
  "schema": "domestic-purchase/v1",
  "number": "FV/EUR/7",
  "issue_date": "2026-09-15",
  "currency": "EUR",
  "supplier": {"name": "Hosting PL", "nip": "3333333333"},
  "lines": [{"name": "Servers", "net": "100.00", "vat_rate": "23", "vat": "23.00"}],
  "net_total": "100.00",
  "vat_total": "23.00",
  "gross_total": "123.00",
  "pln": {"rate": "4.2512", "vat_total": "97.78"},
  "source": {"file": "FV_EUR_7.pdf", "sha256": "` + testSHA + `"}
}`

func decodeDomestic(t *testing.T, s string) DomesticPurchase {
	t.Helper()
	p, err := Decode[DomesticPurchase]([]byte(s))
	require.NoError(t, err)
	return p
}

func TestDomesticPurchase_Valid(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	assert.Empty(t, d.Validate())
	assert.Equal(t, "biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026", d.ID())
	assert.Equal(t, "2026-10-01", d.Received().String(), "received on the KSeF number's date")
	assert.Equal(t, "2026-09-30", d.Sale().String())
	assert.Equal(t, DeductFull, d.Lines[0].Deduct())
	assert.False(t, d.IsCorrection())

	c := decodeDomestic(t, domesticCorrectionJSON)
	assert.Empty(t, c.Validate(), "negative correction lines")
	assert.True(t, c.IsCorrection())
	assert.Equal(t, "2026-10-10", c.Received().String(), "no KSeF number: the issue date")

	assert.Empty(t, decodeDomestic(t, domesticEURJSON).Validate())
}

func TestDomesticPurchase_GrossPricedRoundingTolerance(t *testing.T) {
	// fuel priced gross: 3 × 6.99 gross; net and VAT per line differ by a grosz
	// from the per-rate computation
	d := decodeDomestic(t, domesticJSON)
	d.Lines = []PurchaseLine{
		{Name: "Fuel 1", Net: NewMoney(dec("5.68")), VATRate: "23", VAT: NewMoney(dec("1.31"))},
		{Name: "Fuel 2", Net: NewMoney(dec("5.68")), VATRate: "23", VAT: NewMoney(dec("1.31"))},
		{Name: "Fuel 3", Net: NewMoney(dec("5.68")), VATRate: "23", VAT: NewMoney(dec("1.31"))},
	}
	// 17.04 × 23% = 3.92; the lines sum to 3.93
	d.NetTotal, d.VATTotal, d.GrossTotal = NewMoney(dec("17.04")), NewMoney(dec("3.93")), NewMoney(dec("20.97"))
	assert.Empty(t, d.Validate(), "a grosz per rate is tolerated")

	d.Lines[0].VAT = NewMoney(dec("1.33"))
	d.VATTotal, d.GrossTotal = NewMoney(dec("3.95")), NewMoney(dec("20.99"))
	assert.Contains(t, joinProblems(d.Validate()), "VAT at 23% is 3.95, but the net 17.04 gives 3.92")
}

func TestDomesticPurchase_Failures(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(*DomesticPurchase)
		wantMsg string
	}{
		{"bad NIP", func(p *DomesticPurchase) { p.Supplier.NIP = "1234567890" }, "supplier.nip"},
		{"bad KSeF number", func(p *DomesticPurchase) { p.KSeFNumber = "K-1" }, `ksef_number "K-1" is not a KSeF number`},
		{"KSeF number of another NIP", func(p *DomesticPurchase) { p.KSeFNumber = "3333333333-20261001-ABCDEF123456-01" }, "was not issued by the supplier NIP 1234563218"},
		{"received date not the KSeF date", func(p *DomesticPurchase) { d := mustDate("2026-10-02"); p.ReceivedDate = &d }, "differs from the date of the KSeF number 2026-10-01"},
		{"unsupported rate", func(p *DomesticPurchase) { p.Lines[0].VATRate = "oo" }, `lines[0].vat_rate "oo" is not supported`},
		{"unknown rate", func(p *DomesticPurchase) { p.Lines[0].VATRate = "7" }, `lines[0].vat_rate "7" is not one of`},
		{"VAT on an exempt line", func(p *DomesticPurchase) { p.Lines[3].VAT = NewMoney(dec("1")) }, "lines[3] at zw carries VAT 1.00"},
		{"half on an exempt line", func(p *DomesticPurchase) { p.Lines[3].Deduction = DeductHalf }, "lines[3] at zw has no VAT to deduct"},
		{"fixed asset on an exempt line", func(p *DomesticPurchase) { p.Lines[3].FixedAsset = true }, "half and fixed_asset need a 23, 8 or 5 line"},
		{"bad deduction", func(p *DomesticPurchase) { p.Lines[0].Deduction = "some" }, `lines[0].deduction "some"`},
		{"net total", func(p *DomesticPurchase) { p.NetTotal = NewMoney(dec("1")) }, "net_total 1.00 does not match the lines (12700.00)"},
		{"vat total", func(p *DomesticPurchase) { p.VATTotal = NewMoney(dec("1")) }, "vat_total 1.00 does not match the lines (2898.00)"},
		{"gross total", func(p *DomesticPurchase) { p.GrossTotal = NewMoney(dec("1")) }, "gross_total 1.00 is not net_total plus vat_total"},
		{"no lines", func(p *DomesticPurchase) { p.Lines = nil }, "at least one line is required"},
		{"PLN block on a PLN invoice", func(p *DomesticPurchase) { p.PLN = &PrintedPLN{Rate: NewFraction(dec("1"))} }, "pln is only for a foreign-currency invoice"},
		{"foreign currency without PLN", func(p *DomesticPurchase) { p.Currency = "EUR" }, "a EUR invoice needs pln.rate and pln.vat_total"},
		{"overpaid", func(p *DomesticPurchase) {
			p.Payments = []DocumentPayment{{Date: mustDate("2026-10-03"), Amount: NewMoney(dec("16000"))}}
		}, "payments total 16000.00, more than gross_total 15598.00"},
		{"payment without date", func(p *DomesticPurchase) { p.Payments = []DocumentPayment{{Amount: NewMoney(dec("1"))}} }, "payments[0].date is required"},
		{"no source", func(p *DomesticPurchase) { p.Source.SHA256 = "" }, "source.sha256"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := decodeDomestic(t, domesticJSON)
			tt.edit(&d)
			assert.Contains(t, joinProblems(d.Validate()), tt.wantMsg)
		})
	}

	c := decodeDomestic(t, domesticCorrectionJSON)
	c.Payments = []DocumentPayment{{Date: mustDate("2026-10-03"), Amount: NewMoney(dec("1"))}}
	c.Corrects.Number = ""
	msg := joinProblems(c.Validate())
	assert.Contains(t, msg, "a correction invoice cannot list payments")
	assert.Contains(t, msg, "corrects.number and corrects.issue_date are required")
}

func TestDomesticSchema_RequiredFieldsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/domestic-purchase.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required []string `json:"required"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	require.NotEmpty(t, schema.Required)
	for _, field := range schema.Required {
		t.Run(field, func(t *testing.T) {
			var doc map[string]any
			require.NoError(t, json.Unmarshal([]byte(domesticJSON), &doc))
			delete(doc, field)
			b, err := json.Marshal(doc)
			require.NoError(t, err)
			p, err := Decode[DomesticPurchase](b)
			if err == nil {
				assert.NotEmpty(t, p.Validate(), "missing %q must be reported", field)
			}
		})
	}
}

func TestLoadInputs_DomesticPurchases(t *testing.T) {
	const id = "biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026"
	fsys := validInputsFS()
	fsys["inputs/purchases/2026/"+id+".json"] = &fstest.MapFile{Data: []byte(domesticJSON)}
	fsys["inputs/purchases/2026/"+id+".meta.json"] = &fstest.MapFile{Data: purchaseMeta("FV/0412/09/2026")}
	fsys["inputs/purchases/2026/acme-software-inc--INV-2026-0912.json"] = &fstest.MapFile{Data: []byte(usPurchaseJSON)}
	fsys["inputs/purchases/2026/acme-software-inc--INV-2026-0912.meta.json"] = &fstest.MapFile{Data: purchaseMeta("INV-2026-0912")}
	fsys["inputs/purchases/2027/hosting-pl--FV-EUR-7.json"] = &fstest.MapFile{Data: []byte(domesticEURJSON)}

	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	require.Len(t, in.DomesticPurchases, 1, "the misplaced one is not loaded")
	require.Len(t, in.Purchases, 1, "foreign and domestic documents share the directory")
	assert.Equal(t, "FV/0412/09/2026", in.DomesticPurchases[0].Meta.Invoice)
	msg := joinProblems(probs)
	assert.Contains(t, msg, "purchase FV/EUR/7 belongs at inputs/purchases/2026/hosting-pl--FV-EUR-7.json")

	l := Replay(in, nil, nil)
	require.Len(t, l.DomesticPurchases, 1)
	assert.Equal(t, id, l.DomesticPurchases[0].ID)
	require.Len(t, l.Purchases, 1)
}

func TestReplay_DomesticIdentity(t *testing.T) {
	in := testInputs(t)
	d := decodeDomestic(t, domesticJSON)
	own := decodeDomestic(t, domesticEURJSON)
	own.Supplier.NIP = "5555555555"
	// a foreign document with the same supplier name and number takes the id
	us := decodePurchase(t, usPurchaseJSON)
	us.Supplier.Name, us.Number = d.Supplier.Name, d.Number
	in.Purchases = []StoredPurchase{{Invoice: us}}
	in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: d}, {Invoice: own}}

	l := Replay(in, nil, nil)
	msg := joinProblems(l.Problems)
	assert.Contains(t, msg, "purchase FV/0412/09/2026 from Biuro Rachunkowe Sp. z o.o.: imported more than once")
	assert.Contains(t, msg, "purchase FV/EUR/7 from Hosting PL: the supplier NIP 5555555555 is your own NIP")
	assert.Len(t, l.DomesticPurchases, 1)
	assert.False(t, strings.Contains(msg, "Biuro Rachunkowe Sp. z o.o.: the supplier NIP"))
}

const biuro = "biuro-rachunkowe-sp-z-o-o"

func domesticInputs(t *testing.T, docs ...DomesticPurchase) Inputs {
	t.Helper()
	in := testInputs(t)
	for _, d := range docs {
		in.DomesticPurchases = append(in.DomesticPurchases, StoredDomesticPurchase{Invoice: d})
	}
	return in
}

func domesticByID(l *Ledger, id string) DomesticBuy {
	for _, d := range l.DomesticPurchases {
		if d.ID == id {
			return d
		}
	}
	return DomesticBuy{}
}

func TestReplay_DomesticPayments(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	paidOnDoc := decodeDomestic(t, domesticEURJSON)
	paidOnDoc.Payments = []DocumentPayment{{Date: mustDate("2026-09-15"), Amount: NewMoney(dec("123"))}}
	in := domesticInputs(t, d, paidOnDoc)
	in.Payments = append(in.Payments,
		purchasePayment(biuro, "FV/0412/09/2026", "2026-10-20", "5598.00", "PLN", 1),
		purchasePayment(biuro, "FV/0412/09/2026", "2026-10-03", "10000.00", "PLN", 1),
		purchasePayment("hosting-pl", "FV/EUR/7", "2026-09-20", "1", "EUR", 1),
	)
	l := Replay(in, nil, nil)

	got := domesticByID(l, biuro+"--FV-0412-09-2026")
	require.Len(t, got.Payments, 2)
	assert.Equal(t, "2026-10-03", got.Payments[0].Date.String(), "in date order")
	assert.Equal(t, "15598.00", got.Paid.StringFixed(2))
	msg := joinProblems(l.Problems)
	assert.Contains(t, msg, "purchase FV/EUR/7 from Hosting PL: payment of 2026-09-20 recorded with books pay, but the document already lists its payments")
	assert.NotContains(t, msg, "overpayment")

	in.Payments = append(in.Payments, purchasePayment(biuro, "FV/0412/09/2026", "2026-10-21", "1", "PLN", 1))
	l = Replay(in, nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "purchase FV/0412/09/2026 from Biuro Rachunkowe Sp. z o.o.: paid 15599.00, invoice total 15598.00", "checked against the gross total")

	in.Payments = append(in.Payments, purchasePayment(biuro, "FV/0412/09/2026", "2026-10-22", "1", "EUR", 1))
	assert.Contains(t, joinProblems(Replay(in, nil, nil).Problems), "payment of 2026-10-22 is in EUR, the invoice in PLN")
}

func TestReplay_DomesticCorrectionLinks(t *testing.T) {
	d, c := decodeDomestic(t, domesticJSON), decodeDomestic(t, domesticCorrectionJSON)
	l := Replay(domesticInputs(t, d, c), nil, nil)
	assert.Equal(t, biuro+"--FV-0412-09-2026", domesticByID(l, biuro+"--KOR-0012-10-2026").Corrects)
	assert.NotContains(t, joinProblems(l.Problems), "not in the books")

	l = Replay(domesticInputs(t, c), nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "purchase KOR/0012/10/2026 from Biuro Rachunkowe Sp. z o.o.: corrects FV/0412/09/2026, which is not in the books")

	in := startInputs(t, october)
	in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: c}}
	l = Replay(in, nil, nil)
	assert.NotContains(t, joinProblems(l.Problems), "not in the books", "the original is from before the books start")
	assert.Empty(t, domesticByID(l, biuro+"--KOR-0012-10-2026").Corrects)
}

// accrualInputs are domesticInputs with the taxpayer on the accrual method
func accrualInputs(t *testing.T, docs ...DomesticPurchase) Inputs {
	t.Helper()
	in := domesticInputs(t, docs...)
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
	return in
}

func portionsOf(t *testing.T, l *Ledger, id string) []string {
	t.Helper()
	var out []string
	for _, p := range domesticByID(l, id).Portions {
		out = append(out, strings.Join([]string{p.Period.String(), p.Date.String(), p.Cause,
			p.K40.StringFixed(2), p.K41.StringFixed(2), p.K42.StringFixed(2), p.K43.StringFixed(2)}, " "))
	}
	return out
}

const biuroInvoice = biuro + "--FV-0412-09-2026"

func TestDeduction_Accrual(t *testing.T) {
	l := Replay(accrualInputs(t, decodeDomestic(t, domesticJSON)), nil, nil)
	// workstation in K_40/K_41; accounting plus half the fuel in K_42/K_43;
	// the exempt training deducts nothing. Received 1 October through KSeF.
	assert.Equal(t, []string{"2026-10 2026-10-01 invoice 12000.00 2760.00 500.00 115.00"}, portionsOf(t, l, biuroInvoice))
	assert.Equal(t, []string{"2026-09", "2026-10"}, monthStrings(l.Open), "the issue month and the deduction month")
	assert.NotContains(t, joinProblems(l.Problems), "deduct_in")
}

func TestDeduction_EarliestMonthIsTheLaterDate(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	d.KSeFNumber = ""
	sale := mustDate("2026-11-02")
	d.SaleDate = &sale
	l := Replay(accrualInputs(t, d), nil, nil)
	assert.Equal(t, "2026-11", domesticByID(l, biuroInvoice).Portions[0].Period.String(), "delivered after the invoice arrived")
}

func TestDeduction_DeductIn(t *testing.T) {
	for _, tt := range []struct {
		month, want, problem string
	}{
		{"2026-12", "2026-12", ""},
		{"2027-01", "2027-01", ""},
		{"2026-09", "2026-10", "deduct_in 2026-09 is before 2026-10, the first month the VAT may be deducted"},
		{"2027-02", "2026-10", "deduct_in 2027-02 is after 2027-01: a later deduction needs a korekta of a month from 2026-10 to 2027-01"},
	} {
		t.Run(tt.month, func(t *testing.T) {
			d := decodeDomestic(t, domesticJSON)
			m, err := ParseMonth(tt.month)
			require.NoError(t, err)
			d.DeductIn = &m
			l := Replay(accrualInputs(t, d), nil, nil)
			assert.Equal(t, tt.want, domesticByID(l, biuroInvoice).Portions[0].Period.String())
			if tt.problem == "" {
				assert.NotContains(t, joinProblems(l.Problems), "deduct_in")
			} else {
				assert.Contains(t, joinProblems(l.Problems), tt.problem)
			}
		})
	}
}

func TestDeduction_TaxpayerOnTheCashMethod(t *testing.T) {
	// testInputs settle VAT by the cash method
	in := domesticInputs(t, decodeDomestic(t, domesticJSON))
	l := Replay(in, nil, nil)
	assert.Empty(t, portionsOf(t, l, biuroInvoice), "not paid, nothing deducted")

	in.Payments = append(in.Payments,
		purchasePayment(biuro, "FV/0412/09/2026", "2026-09-25", "10000.00", "PLN", 1),
		purchasePayment(biuro, "FV/0412/09/2026", "2026-11-05", "5598.00", "PLN", 1))
	l = Replay(in, nil, nil)
	// 10000 / 15598 of each amount, paid before receipt so deducted when
	// received; the rest when paid in November
	assert.Equal(t, []string{
		"2026-10 2026-10-01 payment 7693.29 1769.46 320.55 73.73",
		"2026-11 2026-11-05 payment 4306.71 990.54 179.45 41.27",
	}, portionsOf(t, l, biuroInvoice))

	d := decodeDomestic(t, domesticJSON)
	m := NewMonth(2026, time.December)
	d.DeductIn = &m
	l = Replay(domesticInputs(t, d), nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "deduct_in is not available under the cash method")
}

func TestDeduction_PartPaidUnderTheCashMethod(t *testing.T) {
	in := domesticInputs(t, decodeDomestic(t, domesticJSON))
	in.Payments = append(in.Payments, purchasePayment(biuro, "FV/0412/09/2026", "2026-10-20", "1559.80", "PLN", 1))
	l := Replay(in, nil, nil)
	assert.Equal(t, []string{"2026-10 2026-10-20 payment 1200.00 276.00 50.00 11.50"}, portionsOf(t, l, biuroInvoice), "a tenth paid, a tenth deducted")
}

func TestDeduction_SupplierOnTheCashMethod(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	d.CashMethod = true
	d.Payments = []DocumentPayment{{Date: mustDate("2026-11-05"), Amount: NewMoney(dec("15598.00"))}}
	l := Replay(accrualInputs(t, d), nil, nil)
	assert.Equal(t, []string{"2026-11 2026-11-05 payment 12000.00 2760.00 500.00 115.00"}, portionsOf(t, l, biuroInvoice), "metoda kasowa on the invoice")
}

func TestDeduction_ForeignCurrency(t *testing.T) {
	d := decodeDomestic(t, domesticEURJSON)
	d.Lines = []PurchaseLine{
		{Name: "Servers", Net: NewMoney(dec("60.00")), VATRate: "23", VAT: NewMoney(dec("13.80"))},
		{Name: "Backup", Net: NewMoney(dec("40.00")), VATRate: "23", VAT: NewMoney(dec("9.20"))},
	}
	l := Replay(accrualInputs(t, d), nil, nil)
	// net at the printed rate 4.2512: 255.07 + 170.05; printed VAT 97.78 split
	// 13.80 : 9.20 = 58.67 + the rest 39.11
	assert.Equal(t, []string{"2026-09 2026-09-15 invoice 0.00 0.00 425.12 97.78"}, portionsOf(t, l, "hosting-pl--FV-EUR-7"))
	net, vat := d.linesPLN()
	assert.Equal(t, "255.07 170.05 58.67 39.11", strings.Join([]string{net[0].StringFixed(2), net[1].StringFixed(2), vat[0].StringFixed(2), vat[1].StringFixed(2)}, " "))
}

func TestDeduction_Corrections(t *testing.T) {
	c := decodeDomestic(t, domesticCorrectionJSON)
	recv := mustDate("2026-10-12")
	c.ReceivedDate = &recv
	l := Replay(accrualInputs(t, decodeDomestic(t, domesticJSON), c), nil, nil)
	assert.Equal(t, []string{"2026-10 2026-10-12 correction 0.00 0.00 -100.00 -23.00"}, portionsOf(t, l, biuro+"--KOR-0012-10-2026"), "lowered when received")

	m := NewMonth(2026, time.December)
	c.DeductIn = &m
	l = Replay(accrualInputs(t, c), nil, nil)
	assert.Contains(t, joinProblems(l.Problems), "deduct_in is not available for a correction lowering the deduction")

	up := decodeDomestic(t, domesticCorrectionJSON)
	up.Lines[0].Net, up.Lines[0].VAT = NewMoney(dec("100.00")), NewMoney(dec("23.00"))
	up.NetTotal, up.VATTotal, up.GrossTotal = NewMoney(dec("100.00")), NewMoney(dec("23.00")), NewMoney(dec("123.00"))
	l = Replay(accrualInputs(t, up), nil, nil)
	assert.Equal(t, []string{"2026-10 2026-10-10 correction 0.00 0.00 100.00 23.00"}, portionsOf(t, l, biuro+"--KOR-0012-10-2026"), "raised like an invoice")
}

func TestDeduction_BeforeTheBooksStart(t *testing.T) {
	in := startInputs(t, NewMonth(2026, time.November))
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
	in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: decodeDomestic(t, domesticJSON)}}
	l := Replay(in, nil, nil)
	assert.Empty(t, portionsOf(t, l, biuroInvoice), "deducted in October, before the books")
	assert.NotContains(t, monthStrings(l.Open), "2026-10")
}

func TestDeduction_NothingDeductible(t *testing.T) {
	d := decodeDomestic(t, domesticEURJSON)
	d.Lines[0].Deduction = DeductNone
	l := Replay(accrualInputs(t, d), nil, nil)
	assert.Empty(t, portionsOf(t, l, "hosting-pl--FV-EUR-7"))
}

func TestDomesticVAT_Rows(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	cash := decodeDomestic(t, domesticEURJSON)
	cash.CashMethod = true
	cash.IssueDate = mustDate("2026-10-05")
	cash.Payments = []DocumentPayment{{Date: mustDate("2026-10-06"), Amount: NewMoney(dec("123"))}}
	l := Replay(accrualInputs(t, d, cash), nil, nil)
	vat, ue := l.VAT(october)

	require.Len(t, vat.PurchaseRows, 2)
	r := vat.PurchaseRows[0]
	assert.Equal(t, biuroInvoice, r.Purchase)
	assert.Equal(t, "PL 1234563218", r.SupplierCountry+" "+r.SupplierVATID, "the NIP in the VAT ID")
	assert.Equal(t, "1234563218-20261001-ABCDEF123456-01", r.KSeFNumber)
	assert.Empty(t, r.KSeFMarker)
	assert.Empty(t, r.DocumentType)
	assert.Equal(t, "2026-09-30 2026-10-01 2026-10-01", r.SaleDate.String()+" "+r.ReceivedDate.String()+" "+r.TaxPoint.String())
	assert.Equal(t, "12000.00 2760.00 500.00 115.00", strings.Join([]string{r.K40.StringFixed(2), r.K41.StringFixed(2), r.K42.StringFixed(2), r.K43.StringFixed(2)}, " "))

	h := vat.PurchaseRows[1]
	assert.Equal(t, "BFK MK", h.KSeFMarker+" "+h.DocumentType, "outside KSeF, supplier on the metoda kasowa")
	assert.Equal(t, "425.12 97.78", h.K42.StringFixed(2)+" "+h.K43.StringFixed(2))

	assert.Empty(t, vat.ImportRows)
	totals := strings.Join([]string{vat.P40.StringFixed(0), vat.P41.StringFixed(0), vat.P42.StringFixed(0), vat.P43.StringFixed(0)}, " ")
	assert.Equal(t, "12000 2760 925 213", totals, "a month with domestic purchases only gets its totals")
	assert.Equal(t, "0", vat.VATDue.StringFixed(0))
	assert.Empty(t, ue.Services, "no VAT-UE")

	b, err := MarshalExport(l.Export(october))
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"import_rows"`)
	assert.Contains(t, string(b), `"k_40": "12000.00"`)
}

func TestDomesticVAT_HalfLine(t *testing.T) {
	d := decodeDomestic(t, domesticJSON)
	d.Lines = []PurchaseLine{{Name: "Fuel", Net: NewMoney(dec("200.01")), VATRate: "23", VAT: NewMoney(dec("46.00")), Deduction: DeductHalf}}
	d.NetTotal, d.VATTotal, d.GrossTotal = NewMoney(dec("200.01")), NewMoney(dec("46.00")), NewMoney(dec("246.01"))
	vat, _ := Replay(accrualInputs(t, d), nil, nil).VAT(october)
	require.Len(t, vat.PurchaseRows, 1)
	assert.Equal(t, "100.01 23.00", vat.PurchaseRows[0].K42.StringFixed(2)+" "+vat.PurchaseRows[0].K43.StringFixed(2), "half of the net and VAT, rounded")
	assert.True(t, vat.PurchaseRows[0].K40.IsZero())
}

func TestWriteSummary_DomesticPurchases(t *testing.T) {
	in := accrualInputs(t, decodeDomestic(t, domesticJSON))
	print := func(l i18n.Lang) string {
		setLang(t, l)
		var buf bytes.Buffer
		WriteSummary(&buf, Replay(in, nil, nil).Export(october))
		return squash(buf.String())
	}
	en := print(i18n.EN)
	assert.NotContains(t, en, "import of services")
	assert.Contains(t, en, " deduction (VAT naliczony)\n NIP 1234563218 Biuro Rachunkowe Sp. z o.o. FV/0412/09/2026 KSeF 1234563218-20261001-ABCDEF123456-01 from 2026-10-01 K_40 12000.00 K_41 2760.00 K_42 500.00 K_43 115.00\n")
	assert.Contains(t, en, " P_27 0 P_28 0 P_29 0 P_30 0 P_40 12000 P_41 2760 P_42 500 P_43 115\n")
	assert.Contains(t, print(i18n.PL), " odliczenie (VAT naliczony)\n NIP 1234563218 Biuro Rachunkowe Sp. z o.o. FV/0412/09/2026 KSeF 1234563218-20261001-ABCDEF123456-01 od 2026-10-01")
}

func TestDeductInProblem(t *testing.T) {
	l := &Ledger{}
	p := decodeDomestic(t, domesticJSON) // received 2026-10-01: from October
	assert.True(t, l.DeductInProblem(p).IsZero(), "no deduct_in")
	for _, tc := range []struct {
		month Month
		want  string
	}{
		{NewMonth(2026, 10), ""},
		{NewMonth(2027, 1), ""},
		{NewMonth(2026, 9), "deduct_in 2026-09 is before 2026-10"},
		{NewMonth(2027, 2), "deduct_in 2027-02 is after 2027-01"},
	} {
		m := tc.month
		p.DeductIn = &m
		assert.Equal(t, tc.want, firstPart(l.DeductInProblem(p).English()), tc.month.String())
	}

	c := decodeDomestic(t, domesticCorrectionJSON)
	nov := NewMonth(2026, 11)
	c.DeductIn = &nov
	assert.Contains(t, l.DeductInProblem(c).English(), "not available for a correction lowering the deduction")
	p.CashMethod = true
	assert.Contains(t, l.DeductInProblem(p).English(), "not available under the cash method")
}

// firstPart is a message up to its first comma or colon
func firstPart(s string) string {
	if i := strings.IndexAny(s, ",:"); i >= 0 {
		return s[:i]
	}
	return s
}

func TestOpenDeductionMonth(t *testing.T) {
	closed := func(months ...Month) *Ledger {
		l := &Ledger{}
		for _, m := range months {
			l.Closed = append(l.Closed, Closed{Month: m})
		}
		return l
	}
	oct, nov, dec, jan := NewMonth(2026, 10), NewMonth(2026, 11), NewMonth(2026, 12), NewMonth(2027, 1)
	p := decodeDomestic(t, domesticJSON) // earliest month October

	_, ok := closed().OpenDeductionMonth(p)
	assert.False(t, ok, "October is open")
	m, ok := closed(oct).OpenDeductionMonth(p)
	require.True(t, ok)
	assert.Equal(t, nov, m)
	m, ok = closed(oct, nov).OpenDeductionMonth(p)
	require.True(t, ok)
	assert.Equal(t, dec, m)
	_, ok = closed(oct, nov, dec, jan).OpenDeductionMonth(p)
	assert.False(t, ok, "every allowed month closed")

	p.DeductIn = &nov
	m, ok = closed(oct, nov).OpenDeductionMonth(p)
	require.True(t, ok, "deduct_in names a closed month")
	assert.Equal(t, dec, m)

	p.DeductIn = nil
	p.CashMethod = true
	_, ok = closed(oct).OpenDeductionMonth(p)
	assert.False(t, ok, "the cash method waits for payment")
	_, ok = closed(oct).OpenDeductionMonth(decodeDomestic(t, domesticCorrectionJSON))
	assert.False(t, ok, "a correction lowering the deduction")
}

package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// validExemptJSON is an invoice exempt under art. 113 to a Polish business:
// its lines carry no rate, it has no VAT and no gross
const validExemptJSON = `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/10/008",
  "issue_date": "2026-10-28",
  "service_period": {"from": "2026-10-01", "to": "2026-10-31"},
  "currency": "PLN",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "ACME Sp. z o.o.", "country": "PL", "nip": "5260250274", "address": "ul. Świętokrzyska 12, 00-916 Warszawa"},
  "items": [
    {"name": "Software development", "quantity": "1", "unit": "service", "net_price": "1000.00"},
    {"name": "Training", "quantity": "2", "unit": "h", "net_price": "250.00"},
    {"name": "Books", "quantity": "1", "unit": "service", "net_price": "100.00"}
  ],
  "net_total": "1600.00",
  "vat_treatment": "exempt",
  "payment": {"due_date": "2026-11-11", "bank_account": "PL61109010140000071219812874"},
  "source": {"file": "FV_2026_10_008.xml", "sha256": "` + testSHA + `"}
}`

func validExempt(t *testing.T) SaleInvoice {
	t.Helper()
	inv, err := Decode[SaleInvoice]([]byte(validExemptJSON))
	require.NoError(t, err)
	return inv
}

// exemptBooks are testInputs exempt from the books' first day, 2026-01-01
func exemptBooks(t *testing.T) Inputs {
	t.Helper()
	in := testInputs(t)
	in.VATStatuses = []VATStatus{exemptFrom("2026-01-01")}
	return in
}

// withSale adds inv to in with its import record
func withSale(in Inputs, inv SaleInvoice) Inputs {
	in.Sales = append(in.Sales, StoredSale{Invoice: inv, Meta: ImportMeta{Schema: SchemaImportMeta, Invoice: inv.Number, ImportedOn: mustDate("2026-11-03"), SourceFile: "FV.xml"}})
	return in
}

func TestExemptSale_Valid(t *testing.T) {
	inv := validExempt(t)
	assert.Empty(t, inv.Validate())
	assert.True(t, inv.Exempt())
	assert.True(t, inv.PolishBuyer())
	assert.False(t, inv.PolishVAT())
	assert.False(t, inv.ForeignCurrency())
	assert.Empty(t, inv.NPKind())
	assert.Equal(t, "1600.00", inv.Gross().StringFixed(2), "the gross is the net")

	eur := inv
	eur.Currency = "EUR"
	assert.Empty(t, eur.Validate(), "any NBP currency: there is no VAT to convert")
	assert.False(t, eur.ForeignCurrency(), "no VAT in PLN to print")
}

func TestExemptSale_Refused(t *testing.T) {
	money := NewMoney(dec("1600.00"))
	rate := NewRate(dec("4.25"))
	cases := []struct {
		name string
		edit func(*SaleInvoice)
		want string
	}{
		{"a rate on a line", func(i *SaleInvoice) { i.Items[0].VATRate = "23" }, `items[0].vat_rate: an exempt line carries no rate (P_12 "zw")`},
		{"annex 15", func(i *SaleInvoice) { i.Items[0].Annex15 = true }, "items[0].annex_15 is only on a domestic invoice"},
		{"vat", func(i *SaleInvoice) { i.VAT = []RateVAT{{Rate: "23", Net: money, VAT: money}} }, "vat, gross_total, split_payment and cash_method are only on a domestic invoice"},
		{"a gross", func(i *SaleInvoice) { i.GrossTotal = &money }, "vat, gross_total, split_payment and cash_method are only on a domestic invoice"},
		{"split payment", func(i *SaleInvoice) { i.SplitPayment = true }, "vat, gross_total, split_payment and cash_method are only on a domestic invoice"},
		{"metoda kasowa", func(i *SaleInvoice) { i.CashMethod = true }, "vat, gross_total, split_payment and cash_method are only on a domestic invoice"},
		{"a rate", func(i *SaleInvoice) { i.ExchangeRate = &rate }, "exchange_rate and vat_in_pln are only on a domestic invoice in another currency than PLN"},
		{"np", func(i *SaleInvoice) { i.NP = NPII }, "np is for a reverse-charge invoice; an exempt one has none"},
		{"XDR", func(i *SaleInvoice) { i.Currency = "XDR" }, "currency XDR: NBP's special drawing rights are not a currency an invoice is paid in"},
		{"an EU buyer", func(i *SaleInvoice) { i.Buyer = Buyer{Name: "UAB", Country: "LT", VATID: "LT123456789"} }, `buyer.country "LT": a domestic invoice is for a buyer seated in Poland (PL)`},
		{"no NIP", func(i *SaleInvoice) { i.Buyer.NIP = "" }, "buyer.nip:"},
		{"an unknown treatment", func(i *SaleInvoice) { i.VATTreatment = "zw" }, `vat_treatment "zw" is not supported, expected "reverse_charge", "domestic" or "exempt"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inv := validExempt(t)
			c.edit(&inv)
			assert.Contains(t, joinProblems(inv.Validate()), c.want)
		})
	}

	np := validInvoice(t)
	np.Buyer.NIP = "5260250274"
	assert.Contains(t, joinProblems(np.Validate()), `buyer.nip is for a Polish buyer, whose invoice is vat_treatment "domestic" or "exempt"`)
}

func TestExemptSale_Replay(t *testing.T) {
	l := Replay(withSale(exemptBooks(t), validExempt(t)), nil, nil)
	require.Empty(t, problemTexts(l))
	s := saleOf(t, l, "FV/2026/10/008")
	assert.Empty(t, s.VAT, "no VAT portions: nothing for JPK")
	require.NotNil(t, s.PIT)
	assert.Equal(t, "1600.00", s.PIT.PLN.StringFixed(2), "ryczałt revenue is the amount, there being no VAT")
	require.NotNil(t, s.LimitNet)
	assert.Equal(t, "1600.00", s.LimitNet.PLN.StringFixed(2))
	assert.Equal(t, "1600.00", s.CorrectedGross().StringFixed(2))

	v, ue := l.VAT(october)
	for _, r := range v.Rows {
		assert.NotEqual(t, "FV/2026/10/008", r.Invoice, "no JPK row")
	}
	for _, u := range ue.Services {
		assert.NotEqual(t, "PL", u.Country, "no VAT-UE row")
	}
}

// an exempt sale in EUR: the limit counts its net at NBP's rate for its
// art. 31a day (the issue date, before the services end), PIT at art. 11a's
func TestExemptSale_InEUR(t *testing.T) {
	inv := validExempt(t)
	inv.Currency = "EUR"
	l := Replay(withSale(exemptBooks(t), inv), nil, nil)
	require.Empty(t, problemTexts(l))
	s := saleOf(t, l, "FV/2026/10/008")
	require.NotNil(t, s.LimitNet)
	assert.Equal(t, "2026-10-27", s.LimitNet.Rate.EffectiveDate.String(), "the table before the issue date, 2026-10-28")
	assert.Equal(t, "6724.32", s.LimitNet.PLN.StringFixed(2), "1600.00 × 4.2027")
	require.NotNil(t, s.PIT)
	assert.Equal(t, "2026-10-30", s.PIT.Rate.EffectiveDate.String(), "PIT: the day before the revenue date")

	dates := l.NeededFXDates()["EUR"]
	var asked []string
	for _, d := range dates {
		asked = append(asked, d.String())
	}
	assert.Contains(t, asked, "2026-10-28", "the limit's reference date")

	e := l.Export(october)
	var uses []string
	for _, u := range e.FX {
		uses = append(uses, u.EffectiveDate.String()+" "+strings.Join(u.UsedFor, ","))
	}
	assert.Contains(t, uses, "2026-10-27 limit")
}

// a payment of an exempt sale in a month before its services end is
// refused whether it comes before the issue date or after it
func TestExemptSale_EarlyPayment(t *testing.T) {
	for name, issued := range map[string]string{"after the issue date": "2026-09-25", "before it": "2026-10-05"} {
		t.Run(name, func(t *testing.T) {
			inv := validExempt(t)
			inv.IssueDate = mustDate(issued)
			in := withSale(exemptBooks(t), inv)
			in.Payments = append(in.Payments, Payment{Schema: SchemaPayment, Invoice: inv.Number, Date: mustDate("2026-09-28"), Amount: NewMoney(dec("100")), Currency: "PLN", Seq: 1})
			l := Replay(in, nil, nil)
			assert.Contains(t, problemTexts(l), "the payment of 2026-09-28 is in a month before the services of exempt invoice FV/2026/10/008 end on 2026-10-31")
			assert.Error(t, l.PaymentBeforeInvoice(inv, mustDate("2026-09-28")))
			assert.NoError(t, l.PaymentBeforeInvoice(inv, mustDate("2026-10-02")), "in the month the services end")
		})
	}
}

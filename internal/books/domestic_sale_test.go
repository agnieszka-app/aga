package books

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// validDomesticJSON is a PLN invoice to a Polish business at all three rates
const validDomesticJSON = `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/10/007",
  "issue_date": "2026-11-02",
  "service_period": {"from": "2026-10-01", "to": "2026-10-31"},
  "currency": "PLN",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "ACME Sp. z o.o.", "country": "PL", "nip": "5260250274", "address": "ul. Świętokrzyska 12, 00-916 Warszawa"},
  "items": [
    {"name": "Software development", "quantity": "1", "unit": "service", "net_price": "1000.00", "vat_rate": "23"},
    {"name": "Training", "quantity": "2", "unit": "h", "net_price": "250.00", "vat_rate": "8"},
    {"name": "Books", "quantity": "1", "unit": "service", "net_price": "100.00", "vat_rate": "5"}
  ],
  "net_total": "1600.00",
  "vat": [
    {"rate": "23", "net": "1000.00", "vat": "230.00"},
    {"rate": "8", "net": "500.00", "vat": "40.00"},
    {"rate": "5", "net": "100.00", "vat": "5.00"}
  ],
  "gross_total": "1875.00",
  "vat_treatment": "domestic",
  "payment": {"due_date": "2026-11-16", "bank_account": "PL61109010140000071219812874"},
  "source": {"file": "FV_2026_10_007.xml", "sha256": "` + testSHA + `"}
}`

func validDomestic(t *testing.T) SaleInvoice {
	t.Helper()
	inv, err := Decode[SaleInvoice]([]byte(validDomesticJSON))
	require.NoError(t, err)
	return inv
}

func TestDomesticSale_Valid(t *testing.T) {
	inv := validDomestic(t)
	assert.Empty(t, inv.Validate())
	assert.True(t, inv.PolishVAT())
	assert.Equal(t, "1875.00", inv.Gross().StringFixed(2))
	assert.Equal(t, "5260250274", inv.Buyer.NIP)

	out, err := MarshalDocument(inv)
	require.NoError(t, err)
	assert.NotContains(t, string(out), `"vat_id"`, "a Polish buyer has no EU VAT ID, not an empty one")
	again, err := Decode[SaleInvoice](out)
	require.NoError(t, err)
	assert.Equal(t, inv, again)
}

// a domestic zero is written: a gross or VAT of 0.00 is a fact, not an
// absence
func TestDomesticSale_ZeroAmountsWritten(t *testing.T) {
	inv := validDomestic(t)
	zero := NewMoney(dec("0"))
	inv.GrossTotal = &zero
	inv.VAT[2].VAT = zero
	out, err := json.Marshal(inv)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"gross_total":"0.00"`)
	assert.Contains(t, string(out), `{"rate":"5","net":"100.00","vat":"0.00"}`)
}

// an np invoice marshals as before: none of the domestic fields appear
func TestReverseChargeSale_Unchanged(t *testing.T) {
	inv := validInvoice(t)
	assert.Empty(t, inv.Validate())
	assert.False(t, inv.PolishVAT())
	assert.Equal(t, inv.NetTotal, inv.Gross(), "an np invoice's gross is its net")
	out, err := json.Marshal(inv)
	require.NoError(t, err)
	for _, key := range []string{"nip\":\"5", "vat_rate", "annex_15", `"vat":`, "gross_total", "split_payment", "cash_method"} {
		if key == "nip\":\"5" {
			assert.Equal(t, 1, strings.Count(string(out), key), "only the seller's NIP")
			continue
		}
		assert.NotContains(t, string(out), key)
	}
	assert.Contains(t, string(out), `"vat_id":"LT123456789"`)
}

func TestDomesticSale_Failures(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(*SaleInvoice)
		wantMsg string
	}{
		{"polish buyer under reverse charge", func(i *SaleInvoice) { i.VATTreatment = VATReverseCharge }, "buyer.country PL is not supported for reverse charge services"},
		{"eu buyer", func(i *SaleInvoice) { i.Buyer.Country, i.Buyer.NIP, i.Buyer.VATID = "LT", "", "LT123456789" }, `buyer.country "LT": a domestic invoice is for a buyer seated in Poland`},
		{"no nip", func(i *SaleInvoice) { i.Buyer.NIP = "" }, "buyer.nip: validation failed for nip: NIP cannot be empty"},
		{"bad nip", func(i *SaleInvoice) { i.Buyer.NIP = "5260250275" }, "buyer.nip:"},
		{"nip written with dashes", func(i *SaleInvoice) { i.Buyer.NIP = "526-025-02-74" }, `must be written as its 10 digits, 5260250274`},
		{"an eu vat id beside the nip", func(i *SaleInvoice) { i.Buyer.VATID = "PL5260250274" }, "buyer.vat_id is for a buyer outside Poland"},
		{"missing rate", func(i *SaleInvoice) { i.Items[0].VATRate = "" }, `items[0].vat_rate "": a domestic line carries 23, 8 or 5`},
		{"old rate", func(i *SaleInvoice) { i.Items[0].VATRate = "22" }, `items[0].vat_rate "22"`},
		{"zero rate", func(i *SaleInvoice) { i.Items[0].VATRate = "0" }, `items[0].vat_rate "0"`},
		{"rate no item has", func(i *SaleInvoice) { i.Items[2].VATRate = "8"; i.VAT[1].Net = NewMoney(dec("600.00")) }, "vat lists rate 5, which no item has"},
		{"rate listed twice", func(i *SaleInvoice) { i.VAT = append(i.VAT, i.VAT[0]) }, "vat lists rate 23 twice"},
		{"rate missing from vat", func(i *SaleInvoice) { i.VAT = i.VAT[:2] }, "vat has no entry for rate 5, which items have"},
		{"net off by a grosz", func(i *SaleInvoice) { i.VAT[0].Net = NewMoney(dec("1000.01")) }, "vat at 23%: net 1000.01 does not match the items (1000.00)"},
		{"vat off by two groszy on one line", func(i *SaleInvoice) { i.VAT[0].VAT = NewMoney(dec("230.02")) }, "vat at 23%: 230.02 is not 23% of 1000.00 (230.00, within a grosz per line)"},
		{"gross off", func(i *SaleInvoice) { g := NewMoney(dec("1875.01")); i.GrossTotal = &g }, "gross_total 1875.01 is not net_total plus the VAT (1875.00)"},
		{"no gross", func(i *SaleInvoice) { i.GrossTotal = nil }, "gross_total is required on a domestic invoice"},
		{"eur", func(i *SaleInvoice) { i.Currency = "EUR" }, "vat at 23%: vat_pln, the VAT in PLN as printed (P_14_xW), is required on an invoice in EUR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := validDomestic(t)
			tt.edit(&inv)
			problems := inv.Validate()
			require.NotEmpty(t, problems)
			assert.Contains(t, joinProblems(problems), tt.wantMsg)
		})
	}
}

// a grosz per line: a program rounding VAT per line may differ from net ×
// rate rounded once by up to that
func TestDomesticSale_VATRoundedPerLine(t *testing.T) {
	inv := validDomestic(t)
	inv.Items[1] = InvoiceItem{Name: "Training", Quantity: NewFraction(dec("1")), Unit: "h", NetPrice: NewMoney(dec("250.00")), VATRate: "8"}
	inv.Items = append(inv.Items, InvoiceItem{Name: "Training", Quantity: NewFraction(dec("1")), Unit: "h", NetPrice: NewMoney(dec("250.00")), VATRate: "8"})
	inv.VAT[1].VAT = NewMoney(dec("40.02"))
	g := NewMoney(dec("1875.02"))
	inv.GrossTotal = &g
	assert.Empty(t, inv.Validate(), "two 8% lines allow two groszy")
	inv.VAT[1].VAT = NewMoney(dec("40.03"))
	g = NewMoney(dec("1875.03"))
	assert.NotEmpty(t, inv.Validate(), "but not three")
}

func TestReverseChargeSale_RefusesDomesticFields(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(*SaleInvoice)
		wantMsg string
	}{
		{"a rate on an np line", func(i *SaleInvoice) { i.Items[0].VATRate = "23" }, "items[0].vat_rate: a reverse-charge line carries no Polish rate"},
		{"annex 15 on an np line", func(i *SaleInvoice) { i.Items[1].Annex15 = true }, "items[1].annex_15 is only on a domestic invoice"},
		{"cash method", func(i *SaleInvoice) { i.CashMethod = true }, "vat, gross_total, split_payment and cash_method are only on a domestic invoice"},
		{"a gross", func(i *SaleInvoice) { g := NewMoney(dec("5000.00")); i.GrossTotal = &g }, "are only on a domestic invoice"},
		{"a nip", func(i *SaleInvoice) { i.Buyer.NIP = "5260250274" }, "buyer.nip is for a Polish buyer"},
		{"another treatment", func(i *SaleInvoice) { i.VATTreatment = "zw" }, `vat_treatment "zw" is not supported, expected "reverse_charge", "domestic" or "exempt"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := validInvoice(t)
			tt.edit(&inv)
			assert.Contains(t, joinProblems(inv.Validate()), tt.wantMsg)
		})
	}
}

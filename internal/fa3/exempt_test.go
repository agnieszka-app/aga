package fa3

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exemptDraft is a PLN draft to a Polish business exempt under art. 113
func exemptDraft() Draft {
	cash := false
	item := func(price string) books.InvoiceItem {
		return books.InvoiceItem{Name: "Usługi", Quantity: books.NewFraction(decimal.NewFromInt(1)), Unit: "usł.", NetPrice: books.NewMoney(decimal.RequireFromString(price))}
	}
	return Draft{
		Schema: SchemaDraft, Number: "FV/2026/10/008", IssueDate: books.NewDate(2026, 10, 31),
		ServicePeriod: books.Period{From: books.NewDate(2026, 10, 1), To: books.NewDate(2026, 10, 31)},
		Currency:      "PLN",
		Seller:        Seller{Name: "Jan Kowalski", NIP: "5555555555", Address: Address{Line1: "ul. Prosta 1", Line2: "00-001 Warszawa"}},
		Buyer:         Buyer{Name: "ACME Sp. z o.o.", Country: "PL", NIP: "5260250274", Address: Address{Line1: "ul. Świętokrzyska 12", Line2: "00-916 Warszawa"}},
		Items:         []books.InvoiceItem{item("1000.00"), item("600.00")}, VATTreatment: books.VATExempt, CashAccounting: &cash,
		Payment: Payment{DueDate: books.NewDate(2026, 11, 14), BankAccount: "PL27114020040000300201355387"},
	}
}

func buildExempt(t *testing.T, d Draft) string {
	t.Helper()
	xml, err := Build(d, time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC), "aga test")
	require.NoError(t, err)
	return string(xml)
}

func TestExemptInvoice_XML(t *testing.T) {
	d := exemptDraft()
	require.Empty(t, d.Validate())
	xml := buildExempt(t, d)
	for _, want := range []string{
		"<P_13_7>1600.00</P_13_7>", "<P_15>1600.00</P_15>",
		"<P_16>2</P_16>", "<P_18>2</P_18>", "<P_18A>2</P_18A>",
		"<Zwolnienie>\n        <P_19>1</P_19>\n        <P_19A>art. 113 ust. 1 ustawy o VAT</P_19A>\n      </Zwolnienie>",
		"<P_12>zw</P_12>",
	} {
		assert.Contains(t, xml, want)
	}
	for _, absent := range []string{"<P_19N>", "<P_13_1>", "<P_14_1>", "<P_13_9>", "<KursWaluty>"} {
		assert.NotContains(t, xml, absent)
	}
	assert.Equal(t, 2, strings.Count(xml, "<P_12>zw</P_12>"))
	requireXmllint(t)
	assert.NoError(t, Validate(context.Background(), []byte(xml)), "valid FA(3)")

	eur := exemptDraft()
	eur.Currency = "EUR"
	eur.ExemptionBasis = "art. 113 ust. 9 ustawy o VAT"
	xml = buildExempt(t, eur)
	assert.Contains(t, xml, "<KodWaluty>EUR</KodWaluty>")
	assert.Contains(t, xml, "<P_19A>art. 113 ust. 9 ustawy o VAT</P_19A>")
	assert.NotContains(t, xml, "<KursWaluty>", "no VAT to convert")
	assert.NoError(t, Validate(context.Background(), []byte(xml)))
}

// aga reads back what it wrote: Parse, ToDraft and the print
func TestExemptInvoice_RoundTrip(t *testing.T) {
	d := exemptDraft()
	d.ExemptionBasis = "art. 113 ust. 9 ustawy o VAT"
	xml := []byte(buildExempt(t, d))

	inv, err := Parse(xml, "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, books.VATExempt, inv.VATTreatment)
	assert.Equal(t, "1600.00", inv.NetTotal.StringFixed(2))
	assert.Empty(t, inv.VAT)
	assert.Nil(t, inv.GrossTotal)
	assert.Empty(t, inv.Validate())
	for _, item := range inv.Items {
		assert.Empty(t, item.VATRate)
	}

	back, skipped, err := ToDraft(xml)
	require.NoError(t, err)
	assert.Empty(t, skipped)
	assert.Equal(t, books.VATExempt, back.VATTreatment)
	assert.Equal(t, "art. 113 ust. 9 ustawy o VAT", back.ExemptionBasis)
	assert.Empty(t, back.Validate())

	v, err := View(xml, "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, books.VATExempt, v.VATTreatment)
	assert.Contains(t, v.Notes, "Zwolnienie z VAT: art. 113 ust. 9 ustawy o VAT / Exempt from VAT under art. 113 of the Polish VAT Act")
	require.Len(t, v.RateSummary, 1)
	assert.Equal(t, "zw", v.RateSummary[0].VATRate)
	assert.Equal(t, "zw", v.Items[0].VATRate)
	assert.Equal(t, "1600.00", v.AmountDue.StringFixed(2), "the gross is the net")

	page, err := RenderHTML(v)
	require.NoError(t, err)
	assert.Contains(t, string(page), "Zwolnienie z VAT: art. 113 ust. 9 ustawy o VAT")
	assert.Contains(t, string(page), ">zw./ex.<", "zw, as np prints np./na.")
	assert.NotContains(t, string(page), "zw%")
}

func TestExemptInvoice_Refused(t *testing.T) {
	yes := true
	gross := books.NewMoney(decimal.RequireFromString("1600.00"))
	cases := []struct {
		name string
		edit func(*Draft)
		want string
	}{
		{"a rate on an item", func(d *Draft) { d.Items[0].VATRate = "23" }, `items[0].vat_rate: an exempt line carries no rate (P_12 "zw")`},
		{"a gross", func(d *Draft) { d.GrossTotal = &gross }, "vat, gross_total and split_payment are only on a draft taxed at Polish rates; an exempt one has none"},
		{"split payment", func(d *Draft) { d.SplitPayment = true }, "vat, gross_total and split_payment are only on a draft taxed at Polish rates"},
		{"metoda kasowa", func(d *Draft) { d.CashAccounting = &yes }, "cash_accounting (metoda kasowa) is not on an invoice exempt from VAT"},
		{"another provision", func(d *Draft) { d.ExemptionBasis = "art. 43 ust. 1 pkt 37" }, `exemption_basis "art. 43 ust. 1 pkt 37": an exempt invoice of aga cites art. 113`},
		{"an EU buyer", func(d *Draft) { d.Buyer = Buyer{Name: "UAB", Country: "LT", VATID: "LT123456789"} }, `buyer.country "LT": a domestic invoice is for a buyer seated in Poland (PL)`},
		{"a VAT account", func(d *Draft) { d.Payment.VATAccount = &Account{BankAccount: "PL27114020040000300201355387"} }, "exchange_rate, vat_in_pln and payment.vat_account are only on a draft to a Polish buyer in another currency than PLN"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := exemptDraft()
			c.edit(&d)
			assert.Contains(t, texts(d.Validate()), c.want)
		})
	}
	np := exampleDraft(t)
	np.ExemptionBasis = DefaultExemptionBasis
	assert.Contains(t, texts(np.Validate()), "exemption_basis is only on a draft exempt under art. 113")
}

// a correction of an exempt invoice prints the difference as P_13_7 and the
// same provision
func TestExemptInvoice_Correction(t *testing.T) {
	orig := exemptDraft()
	d := orig
	d.Number, d.IssueDate = "KOR/2026/11/001", books.NewDate(2026, 11, 20)
	d.Payment.DueDate = books.NewDate(2026, 12, 4)
	d.Items = append([]books.InvoiceItem(nil), orig.Items...)
	d.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString("900.00"))
	d.Correction = &Correction{Cause: books.CauseLater, Reason: "rabat", Corrects: Corrected{Number: orig.Number, IssueDate: orig.IssueDate,
		KSeFNumber: "5555555555-20261031-0A1B2C3D4E5F-02"}, ItemsBefore: orig.Items}
	require.Empty(t, d.Validate())
	xml := buildExempt(t, d)
	assert.Contains(t, xml, "<P_13_7>-100.00</P_13_7>")
	assert.Contains(t, xml, "<P_19A>art. 113 ust. 1 ustawy o VAT</P_19A>")
	assert.Contains(t, xml, "<TypKorekty>2</TypKorekty>", "a later cause counts in the correction's period")
	requireXmllint(t)
	assert.NoError(t, Validate(context.Background(), []byte(xml)))
}

package fa3

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func domesticItem(price, rate string) books.InvoiceItem {
	return books.InvoiceItem{Name: "Usługi", Quantity: books.NewFraction(decimal.NewFromInt(1)), Unit: "usł.", NetPrice: books.NewMoney(decimal.RequireFromString(price)), VATRate: rate}
}

// domesticDraft is a PLN draft to a Polish business of items
func domesticDraft(items ...books.InvoiceItem) Draft {
	cash := false
	d := Draft{
		Schema: SchemaDraft, Number: "FV/2026/10/007", IssueDate: books.NewDate(2026, 11, 2),
		ServicePeriod: books.Period{From: books.NewDate(2026, 10, 1), To: books.NewDate(2026, 10, 31)},
		Currency:      "PLN",
		Seller:        Seller{Name: "Jan Kowalski", NIP: "5555555555", Address: Address{Line1: "ul. Prosta 1", Line2: "00-001 Warszawa"}},
		Buyer:         Buyer{Name: "ACME Sp. z o.o.", Country: "PL", NIP: "5260250274", Address: Address{Line1: "ul. Świętokrzyska 12", Line2: "00-916 Warszawa"}},
		Items:         items, VATTreatment: books.VATDomestic, CashAccounting: &cash,
		Payment: Payment{DueDate: books.NewDate(2026, 11, 16), BankAccount: "PL27114020040000300201355387"},
	}
	d.ComputeDomestic()
	return d
}

func texts(probs []books.Problem) string {
	var out []string
	for _, p := range probs {
		out = append(out, books.ProblemText(p))
	}
	return strings.Join(out, "\n")
}

func TestComputeDomestic(t *testing.T) {
	d := domesticDraft(domesticItem("1000.00", "23"), domesticItem("333.33", "8"), domesticItem("333.34", "8"), domesticItem("100.00", "5"))
	assert.Empty(t, texts(d.Validate()))
	require.Len(t, d.VAT, 3)
	assert.Equal(t, "23 1000.00 230.00", d.VAT[0].Rate+" "+d.VAT[0].Net.StringFixed(2)+" "+d.VAT[0].VAT.StringFixed(2))
	assert.Equal(t, "8 666.67 53.33", d.VAT[1].Rate+" "+d.VAT[1].Net.StringFixed(2)+" "+d.VAT[1].VAT.StringFixed(2), "the rate's nets summed, then rounded once")
	assert.Equal(t, "5 100.00 5.00", d.VAT[2].Rate+" "+d.VAT[2].Net.StringFixed(2)+" "+d.VAT[2].VAT.StringFixed(2))
	assert.Equal(t, "2055.00", d.GrossTotal.StringFixed(2))
	assert.False(t, d.SplitPayment)

	inv := d.SaleInvoice()
	assert.True(t, inv.PolishVAT())
	assert.Equal(t, "5260250274", inv.Buyer.NIP)
	assert.Equal(t, "2055.00", inv.Gross().StringFixed(2))
	assert.False(t, inv.CashMethod)
	assert.Empty(t, inv.ValidateFacts())

	for _, rate := range []string{"23", "8", "5"} {
		one := domesticDraft(domesticItem("200.00", rate))
		assert.Empty(t, texts(one.Validate()), rate)
		assert.Len(t, one.VAT, 1)
	}
}

// "przekracza 15 000 zł": the gross of the whole invoice, with an annex 15
// item, whatever that item's own value
func TestComputeDomestic_SplitPayment(t *testing.T) {
	annex := func(price string) books.InvoiceItem {
		i := domesticItem(price, "23")
		i.Annex15 = true
		return i
	}
	// 12195.12 + 23% = 14999.99 + ... chosen to land on the threshold
	at := domesticDraft(annex("100.00"), domesticItem("12095.12", "23"))
	assert.Equal(t, "15000.00", at.GrossTotal.StringFixed(2))
	assert.False(t, at.SplitPayment, "15000.00 does not exceed 15000")
	over := domesticDraft(annex("100.00"), domesticItem("12095.13", "23"))
	assert.Equal(t, "15000.01", over.GrossTotal.StringFixed(2))
	assert.True(t, over.SplitPayment, "a small annex 15 item on a large invoice")
	assert.True(t, over.SaleInvoice().SplitPayment)
	none := domesticDraft(domesticItem("20000.00", "23"))
	assert.False(t, none.SplitPayment, "no annex 15 item")
}

func TestDomesticDraft_Refusals(t *testing.T) {
	d := domesticDraft(domesticItem("1000.00", "23"))
	d.VAT[0].VAT = books.NewMoney(decimal.RequireFromString("229.00"))
	assert.Contains(t, texts(d.Validate()), "vat at 23% does not follow from the items: make the draft again with aga invoice new --replace")

	d = domesticDraft(domesticItem("1000.00", "23"))
	d.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString("900.00"))
	assert.Contains(t, texts(d.Validate()), "vat and gross_total do not follow from the items (gross 1107.00)")

	d = domesticDraft(domesticItem("1000.00", "23"))
	d.SplitPayment = true
	assert.Contains(t, texts(d.Validate()), "split_payment is set, but only an annex 15 item and a gross above 15000.00")

	d = domesticDraft(domesticItem("1000.00", "23"))
	d.Currency = "EUR"
	assert.Contains(t, texts(d.Validate()), "vat at 23%: vat_pln, the VAT in PLN as printed (P_14_xW), is required on an invoice in EUR", "a draft in another currency needs its VAT in PLN (plan 3b, Task 8)")

	d = domesticDraft(domesticItem("1000.00", "23"))
	d.Buyer.NIP = ""
	assert.Contains(t, texts(d.Validate()), "buyer.nip")

}

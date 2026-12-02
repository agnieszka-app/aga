package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// treatmentDraft is the example draft with vat_treatment treatment: np II
// to its Lithuanian buyer, or a Polish buyer at 23%
func treatmentDraft(t *testing.T, treatment string) fa3.Draft {
	t.Helper()
	d := readDraftFile(t, exampleDraftFile)
	if treatment == books.VATReverseCharge {
		return d
	}
	d.VATTreatment = treatment
	d.Currency = "PLN"
	d.Buyer = fa3.Buyer{Name: "ACME sp. z o.o.", Country: "PL", NIP: "5260250274", Address: fa3.Address{Line1: "ul. Długa 1", Line2: "00-001 Warszawa"}}
	if treatment == books.VATDomestic {
		for i := range d.Items {
			d.Items[i].VATRate = "23"
		}
		d.ComputeDomestic()
	}
	if treatment == books.VATExempt {
		no := false
		d.CashAccounting = &no
	}
	return d
}

// routes are what aga does with an invoice of one VAT treatment, wherever
// it meets one: the predicate each route calls, or the route itself
type routes struct {
	// WhiteList: the buyer's white-list answer asked at client add and issue
	// and stored with the invoice
	WhiteList bool
	// BuyerStatus: the buyer status the cash method's 180 days need
	BuyerStatus bool
	// Advance: a payment before the issue date in an earlier month than the
	// services' end refused
	Advance bool
	// VATRows: Polish VAT rows (K_15..K_20), P_13_x and P_14_x
	VATRows bool
	// NPKind: an np kind (I or II) for K_11 and VAT-UE
	NPKind bool
	// P13x: the XML's sums are P_13_1..P_13_3 rather than P_13_8/P_13_9
	P13x bool
}

// the VAT treatments route by route (plan 5a, Task 2): each route calls
// PolishBuyer or PolishVAT, never the treatment by name, so a new treatment
// takes its place by filling its column
func TestVATTreatment_Routes(t *testing.T) {
	want := map[string]routes{
		books.VATReverseCharge: {NPKind: true},
		books.VATDomestic:      {WhiteList: true, BuyerStatus: true, Advance: true, VATRows: true, P13x: true},
		// the buyer's white list asked, a payment before the services'
		// month refused; no buyer status, no VAT rows, P_13_7
		books.VATExempt: {WhiteList: true, Advance: true},
	}
	for treatment, w := range want {
		t.Run(treatment, func(t *testing.T) {
			d := treatmentDraft(t, treatment)
			require.Empty(t, d.Validate(), "a valid %s draft", treatment)
			inv := d.SaleInvoice()
			xml, err := fa3.Build(d, time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC), "aga test")
			require.NoError(t, err)
			paid := inv.IssueDate.Month().Prev().Day(15)
			got := routes{
				WhiteList:   inv.PolishBuyer(),
				BuyerStatus: inv.PolishVAT(),
				Advance:     books.Advance(inv, paid),
				VATRows:     inv.PolishVAT() && d.PolishVAT(),
				NPKind:      inv.NPKind() != "",
				P13x:        strings.Contains(string(xml), "<P_13_1>"),
			}
			assert.Equal(t, w, got)
		})
	}
}

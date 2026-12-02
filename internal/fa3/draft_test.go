package fa3

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const exampleDraftPath = "../../schemas/examples/invoice-draft.json"

func exampleDraft(t *testing.T) Draft {
	t.Helper()
	data, err := os.ReadFile(exampleDraftPath)
	require.NoError(t, err)
	d, err := DecodeDraft(data)
	require.NoError(t, err)
	return d
}

func messages(probs []books.Problem) []string {
	var out []string
	for _, p := range probs {
		out = append(out, p.Message)
	}
	return out
}

func mustDate(t *testing.T, s string) books.Date {
	t.Helper()
	d, err := books.ParseDate(s)
	require.NoError(t, err)
	return d
}

func TestExampleDraftIsValid(t *testing.T) {
	d := exampleDraft(t)
	assert.Empty(t, messages(d.Validate()))
	assert.Equal(t, "8000.00", d.NetTotal().StringFixed(2))
}

func TestDecodeDraft(t *testing.T) {
	_, err := DecodeDraft([]byte(`{"schema":"sale-invoice/v1"}`))
	assert.ErrorContains(t, err, `unsupported schema "sale-invoice/v1"`)

	_, err = DecodeDraft([]byte(`{"schema":"invoice-draft/v1","net_total":"1.00"}`))
	assert.ErrorContains(t, err, "net_total")

	_, err = DecodeDraft([]byte(`{"schema":"invoice-draft/v1"} {}`))
	assert.ErrorContains(t, err, "trailing data")
}

func TestDraftSaleInvoice(t *testing.T) {
	d := exampleDraft(t)
	d.Items = append(d.Items, books.InvoiceItem{Name: "Hours", Quantity: books.NewFraction(decimal.RequireFromString("2.5")),
		Unit: "h", NetPrice: books.NewMoney(decimal.RequireFromString("33.33"))})

	inv := d.SaleInvoice()
	assert.Equal(t, books.SchemaSaleInvoice, inv.Schema)
	assert.Equal(t, "8083.33", inv.NetTotal.StringFixed(2)) // 2.5 * 33.33 = 83.325 rounds to 83.33
	assert.Equal(t, "ul. Prosta 1/2, 00-001 Warszawa", inv.Seller.Address)
	assert.Equal(t, "Gedimino pr. 1, 01103 Vilnius", inv.Buyer.Address)
	require.NotNil(t, inv.Payment)
	assert.Equal(t, "PL61109010140000071219812874", inv.Payment.BankAccount)
	assert.Empty(t, inv.ValidateFacts())
}

func TestDraftValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(d *Draft)
		want   string
	}{
		{"books check: seller NIP", func(d *Draft) { d.Seller.NIP = "1234567890" }, "seller.nip"},
		{"books check: buyer VAT ID prefix", func(d *Draft) { d.Buyer.VATID = "DE123456789" }, "must start with the country code LT"},
		{"books check: no items", func(d *Draft) { d.Items = nil }, "at least one item is required"},
		{"no currency of an invoice", func(d *Draft) { d.Currency = "XDR" }, "currency XDR is the IMF's special drawing right"},
		{"no currency FA(3) knows", func(d *Draft) { d.Currency = "ABC" }, `currency "ABC" is not a code FA(3) knows`},
		{"Greek buyer", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "GR", "EL123456789" }, "Greek VAT IDs start with EL"},
		{"buyer outside the EU with a VAT ID", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "NO", "NO123456789" }, "buyer.vat_id is for a buyer in another EU member state; a buyer outside the EU has buyer.tax_id"},
		{"no country FA(3) knows", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "ZZ", "" }, `buyer.country "ZZ" is not a country code FA(3) knows`},
		{"buyer in Greece as EL", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "EL", "EL123456789" }, "buyer.country EL: aga does not invoice a buyer in Greece yet"},
		{"Polish buyer", func(d *Draft) { d.Buyer.Country, d.Buyer.VATID = "PL", "PL5555555555" }, "buyer.country PL is not supported"},
		{"VAT ID with lowercase letters", func(d *Draft) { d.Buyer.VATID = "LTabc" }, "up to 12 digits or capital letters"},
		{"VAT ID too long", func(d *Draft) { d.Buyer.VATID = "LT1234567890123" }, "up to 12 digits or capital letters"},
		{"period across months", func(d *Draft) { d.ServicePeriod.To = mustDate(t, "2026-11-02") }, "must lie within one month"},
		{"missing due date", func(d *Draft) { d.Payment.DueDate = books.Date{} }, "payment.due_date is required"},
		{"due before issue", func(d *Draft) { d.Payment.DueDate = mustDate(t, "2026-10-30") }, "payment.due_date 2026-10-30 is before issue_date 2026-10-31"},
		{"bank account with spaces", func(d *Draft) { d.Payment.BankAccount = "PL61 1090 1014 0000 0712 1981 2874" }, "without spaces"},
		{"missing bank account", func(d *Draft) { d.Payment.BankAccount = "" }, "without spaces"},
		{"missing seller address", func(d *Draft) { d.Seller.Address = Address{} }, "seller.address.line1 is required"},
		{"missing buyer address", func(d *Draft) { d.Buyer.Address = Address{} }, "buyer.address.line1 is required"},
		{"long buyer name", func(d *Draft) { d.Buyer.Name = strings.Repeat("a", 513) }, "buyer.name is longer than 512 characters"},
		{"long address line", func(d *Draft) { d.Seller.Address.Line2 = strings.Repeat("ą", 513) }, "seller.address.line2 is longer than 512 characters"},
		{"long number", func(d *Draft) { d.Number = strings.Repeat("1", 257) }, "number is longer than 256 characters"},
		{"long item name", func(d *Draft) { d.Items[0].Name = strings.Repeat("a", 513) }, "items[0].name is longer than 512 characters"},
		{"missing cash accounting", func(d *Draft) { d.CashAccounting = nil }, "cash_accounting is required"},
		{"bad SWIFT", func(d *Draft) { d.Payment.SWIFT = "WBK PPLPP" }, "payment.swift WBK PPLPP is not a SWIFT/BIC code"},
		{"long bank name", func(d *Draft) { d.Payment.BankName = strings.Repeat("b", 257) }, "payment.bank_name is longer than 256 characters"},
		{"long unit", func(d *Draft) { d.Items[0].Unit = strings.Repeat("a", 257) }, "items[0].unit is longer than 256 characters"},
		{"empty contact", func(d *Draft) { d.Seller.Contact = &Contact{Email: " "} }, "seller.contact needs an email or a phone"},
		{"contact email without @", func(d *Draft) { d.Seller.Contact = &Contact{Email: "jan.example.com"} },
			`seller.contact.email "jan.example.com" is not an e-mail address`},
		{"contact email too short", func(d *Draft) { d.Seller.Contact = &Contact{Email: "@"} }, `seller.contact.email "@" is not an e-mail address`},
		{"contact email too long", func(d *Draft) { d.Seller.Contact = &Contact{Email: "a@" + strings.Repeat("b", 254)} },
			"is not an e-mail address of up to 255 characters"},
		{"contact phone too long", func(d *Draft) { d.Seller.Contact = &Contact{Phone: "+48 123 456 789 12"} }, "seller.contact.phone is longer than 16 characters"},
		{"quantity with 7 decimals", func(d *Draft) {
			d.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("1.0000001"))
		}, "items[0].quantity has more than 6 decimal places"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := exampleDraft(t)
			tt.change(&d)
			msgs := messages(d.Validate())
			assert.True(t, containsSubstring(msgs, tt.want), "want %q in %q", tt.want, msgs)
		})
	}
}

func TestDraftValidateOptionalParts(t *testing.T) {
	d := exampleDraft(t)
	d.Items[0].Unit = ""
	d.Payment.SWIFT, d.Payment.BankName = "", ""
	assert.Empty(t, messages(d.Validate()))

	for _, c := range []Contact{{Email: "jan@example.com"}, {Phone: "123456789"}, {Email: "a@b", Phone: "+48 123 456 789"}} {
		d.Seller.Contact = &c
		assert.Empty(t, messages(d.Validate()), "contact %+v", c)
	}
}

func TestDraftValidateQuantityTrailingZeros(t *testing.T) {
	d := exampleDraft(t)
	d.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("1.50000000"))
	assert.Empty(t, messages(d.Validate()))
}

func containsSubstring(list []string, s string) bool {
	for _, m := range list {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// the schema file and the Go decoder must agree on which top-level fields are
// required: dropping any of them must fail decoding or validation
func TestDraftSchema_RequiredFieldsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/invoice-draft.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	require.NotEmpty(t, schema.Required)

	example, err := os.ReadFile(exampleDraftPath)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(example, &doc))
	for field := range doc {
		assert.Contains(t, schema.Properties, field, "the example uses %q, the schema must define it", field)
	}

	for _, field := range schema.Required {
		t.Run(field, func(t *testing.T) {
			var doc map[string]any
			require.NoError(t, json.Unmarshal(example, &doc))
			delete(doc, field)
			b, err := json.Marshal(doc)
			require.NoError(t, err)

			d, err := DecodeDraft(b)
			if err == nil {
				assert.NotEmpty(t, d.Validate(), "missing %q must be reported", field)
			}
		})
	}
}

// the KSeF number of the example draft's invoice once it is issued
const exampleKSeF = "5555555555-20261031-0000000000A1-A1"

// correctionDraft is a correction of the example invoice issued on 4
// November: its one item from EUR 8000 to price, by cause
func correctionDraft(t *testing.T, cause, price string) Draft {
	t.Helper()
	original := exampleDraft(t)
	d := exampleDraft(t)
	d.Number, d.IssueDate = "KOR/2026/11/001", mustDate(t, "2026-11-04")
	d.Payment.DueDate = mustDate(t, "2026-11-18")
	d.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString(price))
	d.Correction = &Correction{
		Cause:       cause,
		Reason:      "150 h, not 160",
		Corrects:    Corrected{Number: original.Number, IssueDate: original.IssueDate, KSeFNumber: exampleKSeF},
		ItemsBefore: original.Items,
	}
	return d
}

func TestCorrectionDraft_Valid(t *testing.T) {
	t.Run("decrease", func(t *testing.T) {
		d := correctionDraft(t, books.CauseMistake, "7500")
		// the client is owed money: no payment is asked for, even one already due
		d.Payment.DueDate = mustDate(t, "2026-11-01")
		assert.Empty(t, messages(d.Validate()))
		assert.True(t, d.IsCorrection())
		assert.Equal(t, []int{1}, d.ChangedItems())
		assert.Equal(t, "-500.00", d.Difference().StringFixed(2))
	})
	t.Run("increase", func(t *testing.T) {
		d := correctionDraft(t, books.CauseLater, "8400")
		assert.Empty(t, messages(d.Validate()))
		assert.Equal(t, "400.00", d.Difference().StringFixed(2))
		d.Payment.DueDate = mustDate(t, "2026-11-01")
		assert.Contains(t, messages(d.Validate()), "payment.due_date 2026-11-01 is before issue_date 2026-11-04")
	})
	t.Run("zero", func(t *testing.T) {
		d := correctionDraft(t, books.CauseMistake, "8000")
		d.Items[0].Quantity = books.NewFraction(decimal.Zero)
		assert.Empty(t, messages(d.Validate()))
		assert.Equal(t, "-8000.00", d.Difference().StringFixed(2))
	})
	t.Run("buyer's name", func(t *testing.T) {
		d := correctionDraft(t, "", "8000")
		before := d.Buyer
		d.Correction.BuyerBefore = &before
		d.Buyer.Name = "UAB Example Group"
		assert.Empty(t, messages(d.Validate()))
		assert.Empty(t, d.ChangedItems())
		assert.True(t, d.Difference().IsZero())
	})
	t.Run("item's name", func(t *testing.T) {
		d := correctionDraft(t, "", "8000")
		d.Items[0].Name = "Software development services, October 2026 (contract 7/2026)"
		assert.Empty(t, messages(d.Validate()))
		assert.Equal(t, []int{1}, d.ChangedItems())
		assert.True(t, d.Difference().IsZero())
	})
	t.Run("only the second item", func(t *testing.T) {
		d := correctionDraft(t, books.CauseMistake, "8000")
		hours := books.InvoiceItem{Name: "Consulting", Quantity: books.NewFraction(decimal.RequireFromString("10")), Unit: "h", NetPrice: books.NewMoney(decimal.RequireFromString("50"))}
		d.Correction.ItemsBefore = append(d.Correction.ItemsBefore, hours)
		hours.Quantity = books.NewFraction(decimal.RequireFromString("8"))
		d.Items = append(d.Items, hours)
		assert.Empty(t, messages(d.Validate()))
		assert.Equal(t, []int{2}, d.ChangedItems())
		assert.Equal(t, "-100.00", d.Difference().StringFixed(2))
	})
}

func TestCorrectionDraft_Invalid(t *testing.T) {
	tests := []struct {
		name   string
		change func(d *Draft)
		want   string
	}{
		{"nothing changes", func(d *Draft) { d.Items[0] = d.Correction.ItemsBefore[0]; d.Correction.Cause = "" }, "the correction changes nothing"},
		{"amounts without a cause", func(d *Draft) { d.Correction.Cause = "" }, "a change of amounts needs correction.cause: mistake (an error on the invoice) or later (agreed after the sale)"},
		{"a cause without amounts", func(d *Draft) { d.Items[0].NetPrice = d.Correction.ItemsBefore[0].NetPrice; d.Items[0].Name = "Other" }, "correction.cause is only for a change of amounts"},
		{"unknown cause", func(d *Draft) { d.Correction.Cause = "rabat" }, `correction.cause "rabat" must be mistake or later`},
		{"an item added", func(d *Draft) { d.Items = append(d.Items, d.Items[0]) }, "correction.items_before has 1 items, items 2: a correction never adds or removes an item"},
		{"negative quantity", func(d *Draft) { d.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("-1")) }, "items[0].quantity cannot be negative"},
		{"no reason", func(d *Draft) { d.Correction.Reason = "  " }, "correction.reason is required"},
		{"long reason", func(d *Draft) { d.Correction.Reason = strings.Repeat("x", 257) }, "correction.reason is longer than 256 characters"},
		{"no corrected invoice", func(d *Draft) { d.Correction.Corrects.Number = "" }, "correction.corrects.number and correction.corrects.issue_date are required"},
		{"no KSeF number", func(d *Draft) { d.Correction.Corrects.KSeFNumber = "" }, `correction.corrects.ksef_number "" is not a KSeF number`},
		{"issued before the original", func(d *Draft) { d.IssueDate = mustDate(t, "2026-10-30") }, "issue_date 2026-10-30 is before the corrected invoice's issue date 2026-10-31"},
		{"buyer's VAT ID", func(d *Draft) {
			before := d.Buyer
			d.Correction.BuyerBefore = &before
			d.Buyer.VATID = "LT999999999"
		}, "correction.buyer_before: a correction cannot change the buyer's VAT ID, NIP, tax ID or country; correct the invoice to zero and issue a new one"},
		{"buyer unchanged", func(d *Draft) { before := d.Buyer; d.Correction.BuyerBefore = &before }, "correction.buyer_before is the buyer as it is"},
		{"items before broken", func(d *Draft) { d.Correction.ItemsBefore[0].Quantity = books.NewFraction(decimal.Zero) }, "items[0].quantity must be positive"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := correctionDraft(t, books.CauseMistake, "7500")
			tc.change(&d)
			assert.Contains(t, messages(d.Validate()), tc.want)
		})
	}
}

func TestCorrectionDraft_SaleCorrection(t *testing.T) {
	src := books.Source{File: "documents/sales/2026/KOR-2026-11-001.xml", SHA256: strings.Repeat("a", 64)}
	const korKSeF = "5555555555-20261104-0000000000B2-B2"

	d := correctionDraft(t, books.CauseMistake, "7500")
	c := d.SaleCorrection(korKSeF, mustDate(t, "2026-11-04"), src)
	assert.Empty(t, c.Validate())
	assert.Equal(t, "KOR/2026/11/001", c.Number)
	assert.Equal(t, books.CorrectedSale{Number: "FV/2026/10/001", IssueDate: mustDate(t, "2026-10-31"), KSeFNumber: exampleKSeF,
		Period: books.NewMonth(2026, 10)}, c.Corrects)
	require.Len(t, c.Items, 1)
	assert.Equal(t, "1 8000.00 7500.00", fmt.Sprint(c.Items[0].Item, " ", c.Items[0].NetBefore.StringFixed(2), " ", c.Items[0].NetAfter.StringFixed(2)))
	assert.Nil(t, c.Buyer)

	d = correctionDraft(t, "", "8000")
	before := d.Buyer
	d.Correction.BuyerBefore = &before
	d.Buyer.Name = "UAB Example Group"
	c = d.SaleCorrection(korKSeF, mustDate(t, "2026-11-04"), src)
	assert.Empty(t, c.Validate())
	assert.Empty(t, c.Items)
	assert.Equal(t, &books.CorrectionBuyer{Name: "UAB Example Group", Address: "Gedimino pr. 1, 01103 Vilnius"}, c.Buyer)

	d = correctionDraft(t, "", "8000")
	d.Items[0].Name = "Software development"
	c = d.SaleCorrection(korKSeF, mustDate(t, "2026-11-04"), src)
	assert.Empty(t, c.Items, "a new name changes no amount")
	assert.Equal(t, []int{1}, c.Renamed)
	assert.Empty(t, c.Validate(), "a correction of an item's text is booked, without figures")
}

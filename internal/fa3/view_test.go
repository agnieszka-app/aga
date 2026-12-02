package fa3

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func acceptedSubmission(xml []byte) *ksef.Submission {
	sub := ksef.NewSubmission(ksef.EnvTest, "5555555555", "FV/2026/10/001", xml)
	at := time.Date(2026, 10, 31, 10, 0, 0, 0, time.UTC)
	sub.Status, sub.KSeFNumber, sub.AcceptedAt = ksef.StatusAccepted, "5555555555-20261031-0123456789AB-01", &at
	return sub
}

func TestViewAccepted(t *testing.T) {
	xml := []byte(golden(t, "one-item"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewOnlyAccepted)
	require.NoError(t, err)

	assert.Equal(t, SchemaView, v.Schema)
	assert.Equal(t, "FV/2026/10/001", v.Number)
	assert.Equal(t, ViewParty{Name: "Jan Kowalski Software", NIP: "5555555555", VATID: "PL5555555555", Country: "PL",
		Address: []string{"ul. Prosta 1/2", "00-001 Warszawa"}}, v.Seller)
	assert.Equal(t, ViewParty{Name: "UAB Example", VATID: "LT123456789", Country: "LT",
		Address: []string{"Gedimino pr. 1", "01103 Vilnius"}}, v.Buyer)
	require.Len(t, v.Items, 1)
	assert.Equal(t, "8000.00", v.Items[0].NetAmount.StringFixed(2))
	assert.Equal(t, "np", v.Items[0].VATRate)
	assert.Equal(t, "8000.00", v.AmountDue.StringFixed(2))
	assert.Equal(t, []string{noteReverseCharge, noteNotTaxed}, v.Notes)
	assert.Equal(t, ViewPayment{Method: "transfer", DueDate: v.Payment.DueDate, BankAccount: "PL61109010140000071219812874",
		SWIFT: "WBKPPLPP", BankName: "Santander Bank Polska S.A."}, v.Payment)

	assert.Equal(t, ViewAccepted, v.KSeF.Status)
	assert.Equal(t, "5555555555-20261031-0123456789AB-01", v.KSeF.Number)
	assert.Equal(t, "test", v.KSeF.Environment)
	require.NotNil(t, v.KSeF.QR)
	assert.Equal(t, VerificationURL(ksef.EnvTest, "5555555555", v.IssueDate.Time(), xml), v.KSeF.QR.URL)
	assert.Equal(t, v.KSeF.Number, v.KSeF.QR.Label)
	code, err := EncodeQR(v.KSeF.QR.URL)
	require.NoError(t, err)
	assert.Equal(t, code.SVG, v.KSeF.QR.SVG)
}

func TestViewPrintedExtras(t *testing.T) {
	xml := []byte(golden(t, "with-contact"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewOnlyAccepted)
	require.NoError(t, err)

	assert.Equal(t, &Contact{Email: "jan@example.com", Phone: "123456789"}, v.Seller.Contact)
	assert.Nil(t, v.Buyer.Contact)
	require.Len(t, v.Items, 1)
	assert.Equal(t, "0.00", v.Items[0].VATAmount.StringFixed(2))
	assert.Equal(t, "8000.00", v.Items[0].GrossAmount.StringFixed(2))
	assert.Equal(t, []ViewRateTotal{{VATRate: "np", Net: v.NetTotal, VAT: v.Items[0].VATAmount, Gross: v.NetTotal}}, v.RateSummary)
	require.NotNil(t, v.AmountDueWords)
	assert.Equal(t, AmountWords{PL: "osiem tysięcy EUR 0/100", EN: "Eight thousand EUR 0/100"}, *v.AmountDueWords)
	assert.Empty(t, v.Issuer, "the books add the issuer")
	assert.Nil(t, v.Paid)

	// several items: the summary adds them up
	xml = []byte(golden(t, "several-items"))
	v, err = View(xml, "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	require.Len(t, v.RateSummary, 1)
	assert.Equal(t, "9520.83", v.RateSummary[0].Gross.StringFixed(2))
	assert.Equal(t, "dziewięć tysięcy pięćset dwadzieścia EUR 83/100", v.AmountDueWords.PL)
}

func TestViewWithBooks(t *testing.T) {
	xml := []byte(golden(t, "one-item"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewOnlyAccepted)
	require.NoError(t, err)

	w := v.WithBooks("Jan Kowalski", books.NewMoney(decimal.RequireFromString("3000")), nil)
	assert.Equal(t, "Jan Kowalski", w.Issuer)
	assert.Equal(t, "3000.00", w.Paid.StringFixed(2))
	assert.Equal(t, "5000.00", w.Outstanding.StringFixed(2))
	assert.Nil(t, v.Paid, "the view itself is unchanged")

	w = v.WithBooks("", books.NewMoney(decimal.RequireFromString("8100")), nil)
	assert.Equal(t, "0.00", w.Outstanding.StringFixed(2), "an overpayment leaves nothing to pay")
}

func TestViewCashAccountingNote(t *testing.T) {
	xml := []byte(golden(t, "one-line-addresses"))
	v, err := View(xml, "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Contains(t, v.Notes, noteCash)
	assert.Equal(t, []string{"ul. Prosta 1/2, 00-001 Warszawa"}, v.Seller.Address)
}

func TestViewStatuses(t *testing.T) {
	xml := []byte(golden(t, "one-item"))
	pending := ksef.NewSubmission(ksef.EnvProd, "5555555555", "FV/2026/10/001", xml)
	pending.Status = ksef.StatusPending
	rejected := ksef.NewSubmission(ksef.EnvTest, "5555555555", "FV/2026/10/001", xml)
	rejected.Status = ksef.StatusRejected

	_, err := View(xml, "fv.xml", pending, ViewOnlyAccepted)
	assert.ErrorContains(t, err, "has no KSeF number yet")
	v, err := View(xml, "fv.xml", pending, ViewAllowPending)
	require.NoError(t, err)
	assert.Equal(t, ViewPending, v.KSeF.Status)
	assert.Empty(t, v.KSeF.Number)
	require.NotNil(t, v.KSeF.QR)
	assert.Equal(t, "OFFLINE", v.KSeF.QR.Label)
	assert.Contains(t, v.KSeF.QR.URL, "https://qr.ksef.mf.gov.pl/invoice/")

	_, err = View(xml, "fv.xml", nil, ViewAllowPending)
	assert.ErrorContains(t, err, "was not sent to KSeF")
	v, err = View(xml, "fv.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, ViewDraft, v.KSeF.Status)
	assert.Nil(t, v.KSeF.QR)

	_, err = View(xml, "fv.xml", rejected, ViewAllowPending)
	assert.ErrorContains(t, err, "is rejected in KSeF, without a KSeF number")
	v, err = View(xml, "fv.xml", rejected, ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, ViewDraft, v.KSeF.Status)

	other := acceptedSubmission([]byte(golden(t, "several-items")))
	_, err = View(xml, "fv.xml", other, ViewOnlyAccepted)
	assert.ErrorContains(t, err, "was made for other XML bytes")
}

// the schema and the Go view must agree on the fields
func TestInvoiceViewSchema(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/invoice-view.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	var ksefSchema struct {
		Properties map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(schema.Properties["ksef"], &ksefSchema))

	// every field: a contact in the XML, and what the books add
	xml := []byte(golden(t, "with-contact"))
	v, err := View(xml, "fv.xml", acceptedSubmission(xml), ViewOnlyAccepted)
	require.NoError(t, err)
	v = v.WithBooks("Jan Kowalski", books.NewMoney(decimal.RequireFromString("100")), nil)
	b, err := json.Marshal(v)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(b, &doc))
	for _, field := range schema.Required {
		assert.Contains(t, doc, field)
	}
	for field := range doc {
		assert.Contains(t, schema.Properties, field)
	}
	k := doc["ksef"].(map[string]any)
	for field := range k {
		assert.Contains(t, ksefSchema.Properties, field)
	}
	for field := range k["qr"].(map[string]any) {
		assert.Contains(t, ksefSchema.Properties["qr"].Properties, field)
	}
	assert.Equal(t, "8000.00", doc["net_total"], "money is a decimal string with 2 places")

	var party struct {
		Defs map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(raw, &party))
	for field := range doc["seller"].(map[string]any) {
		assert.Contains(t, party.Defs["party"].Properties, field)
	}
	var items struct {
		Items struct {
			Properties map[string]any `json:"properties"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(schema.Properties["items"], &items))
	for field := range doc["items"].([]any)[0].(map[string]any) {
		assert.Contains(t, items.Items.Properties, field)
	}
}

func TestViewCorrection(t *testing.T) {
	xml := []byte(golden(t, "correction-decrease"))
	v, err := View(xml, "kor.xml", acceptedSubmission(xml), ViewOnlyAccepted)
	require.NoError(t, err)
	assert.Equal(t, "KOR/2026/11/001", v.Number)
	assert.Equal(t, "-500.00", v.AmountDue.StringFixed(2))
	assert.Equal(t, "-500.00", v.NetTotal.StringFixed(2))
	assert.Nil(t, v.AmountDueWords, "words of the difference are in the correction block")
	assert.Empty(t, v.Payment.BankAccount, "a decrease asks for no payment")
	assert.Equal(t, ViewAccepted, v.KSeF.Status)
	require.NotNil(t, v.Correction)
	c := v.Correction
	assert.Equal(t, "FV/2026/10/001 2026-10-31 "+exampleKSeF+" 150 h, not 160", c.Corrects+" "+c.CorrectsIssueDate.String()+" "+c.CorrectsKSeF+" "+c.Reason)
	require.Len(t, c.Before, 1)
	require.Len(t, c.After, 1)
	assert.Equal(t, "8000.00 7500.00", c.Before[0].NetAmount.StringFixed(2)+" "+c.After[0].NetAmount.StringFixed(2))
	assert.Equal(t, c.After, v.Items)
	assert.Equal(t, AmountWords{PL: "pięćset EUR 0/100", EN: "Five hundred EUR 0/100"}, c.DifferenceWords)

	increase := []byte(golden(t, "correction-increase"))
	v, err = View(increase, "kor.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	assert.Equal(t, ViewDraft, v.KSeF.Status)
	assert.Equal(t, "2026-11-18", v.Payment.DueDate.String())

	buyer := []byte(golden(t, "correction-buyer"))
	v, err = View(buyer, "kor.xml", nil, ViewAllowDraft)
	require.NoError(t, err)
	require.NotNil(t, v.Correction.BuyerBefore)
	assert.Equal(t, "UAB Example", v.Correction.BuyerBefore.Name)
	assert.Equal(t, "UAB Example Group", v.Buyer.Name)

	// every field of the block is in the schema
	data, err := json.Marshal(v)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(data, &doc))
	raw, err := os.ReadFile("../../schemas/invoice-view.v1.json")
	require.NoError(t, err)
	var schema struct {
		Properties struct {
			Correction struct {
				Properties map[string]any `json:"properties"`
			} `json:"correction"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	for field := range doc["correction"].(map[string]any) {
		assert.Contains(t, schema.Properties.Correction.Properties, field)
	}
}

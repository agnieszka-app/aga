package fa3

import (
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentAt is when an earlier aga, of another version, wrote the XML in KSeF
var sentAt = time.Date(2026, 10, 6, 14, 2, 3, 0, time.UTC)

func buildAt(t *testing.T, d Draft, at time.Time, systemInfo string) []byte {
	t.Helper()
	data, err := Build(d, at, systemInfo)
	require.NoError(t, err)
	return data
}

func TestDifferences_SameDraft(t *testing.T) {
	drafts := goldenDrafts(t)
	for name, d := range correctionDrafts(t) {
		drafts[name] = d
	}
	for name, d := range drafts {
		t.Run(name, func(t *testing.T) {
			// written at another time by another version: still this draft
			sent := buildAt(t, d, sentAt, "Agnieszka (aga) 0.9.1")
			diffs, err := d.Differences(sent)
			require.NoError(t, err)
			assert.Empty(t, diffs)
		})
	}
}

// a draft edited by hand carries text and decimals as Build would not write
// them; it is still the invoice its XML says
func TestDifferences_Normalised(t *testing.T) {
	d := exampleDraft(t)
	sent := buildAt(t, d, sentAt, "Agnieszka (aga) test")

	messy := exampleDraft(t)
	messy.Number = " FV/2026/10/001 "
	messy.Seller.Name = "Jan  Kowalski Software "
	messy.Buyer.Name = " UAB  Example"
	messy.Buyer.Address.Line1 = "Gedimino  pr. 1"
	messy.Items = []books.InvoiceItem{d.Items[0]}
	messy.Items[0].Name = "Software development services,  October 2026 "
	messy.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("1.000"))
	messy.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString("8000"))
	messy.Payment.BankName = " Santander  Bank Polska S.A."
	diffs, err := messy.Differences(sent)
	require.NoError(t, err)
	assert.Empty(t, diffs)

	// a quantity of 1.50 is 1.5 in the XML
	half := exampleDraft(t)
	half.Items = []books.InvoiceItem{d.Items[0]}
	half.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("1.5"))
	sent = buildAt(t, half, sentAt, "Agnieszka (aga) test")
	half.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("1.50"))
	diffs, err = half.Differences(sent)
	require.NoError(t, err)
	assert.Empty(t, diffs)
}

func TestDifferences_Fields(t *testing.T) {
	sent := buildAt(t, exampleDraft(t), sentAt, "Agnieszka (aga) test")
	tests := []struct {
		name   string
		change func(d *Draft)
		want   []string
	}{
		{"number", func(d *Draft) { d.Number = "FV/2026/10/002" }, []string{"number"}},
		{"issue date", func(d *Draft) { d.IssueDate = mustDate(t, "2026-10-30") }, []string{"issue date"}},
		{"service period", func(d *Draft) { d.ServicePeriod.From = mustDate(t, "2026-10-02") }, []string{"service period"}},
		{"seller", func(d *Draft) { d.Seller.Name = "Jan Kowalski" }, []string{"seller"}},
		{"seller contact", func(d *Draft) { d.Seller.Contact = &Contact{Email: "jan@example.com"} }, []string{"seller"}},
		{"buyer", func(d *Draft) { d.Buyer.VATID = "LT999999999" }, []string{"buyer"}},
		{"price", func(d *Draft) {
			d.Items = []books.InvoiceItem{d.Items[0]}
			d.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString("7480"))
		}, []string{"items"}},
		{"an item more", func(d *Draft) {
			d.Items = append([]books.InvoiceItem{d.Items[0]}, item("Support", "1", "month", "500.00"))
		}, []string{"items"}},
		{"VAT treatment", func(d *Draft) { d.VATTreatment = "other" }, []string{"VAT treatment"}},
		{"cash accounting", func(d *Draft) { cash := true; d.CashAccounting = &cash }, []string{"cash accounting"}},
		{"due date", func(d *Draft) { d.Payment.DueDate = mustDate(t, "2026-11-30") }, []string{"payment"}},
		{"bank account", func(d *Draft) { d.Payment.BankAccount = "PL10105000997603123456789123" }, []string{"payment"}},
		{"two at once", func(d *Draft) {
			d.Items = []books.InvoiceItem{d.Items[0]}
			d.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("2"))
			d.Payment.DueDate = mustDate(t, "2026-11-30")
		}, []string{"items", "payment"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := exampleDraft(t)
			tt.change(&d)
			diffs, err := d.Differences(sent)
			require.NoError(t, err)
			assert.Equal(t, tt.want, diffs)
		})
	}
}

func TestDifferences_Correction(t *testing.T) {
	d := correctionDrafts(t)["correction-decrease"]
	sent := buildAt(t, d, sentAt, "Agnieszka (aga) test")

	d.Correction.Reason = "another reason"
	diffs, err := d.Differences(sent)
	require.NoError(t, err)
	assert.Equal(t, []string{"reason"}, diffs)

	// MatchesCorrection keeps its error over the same fields
	p, err := ParseCorrection(sent, "kor.xml")
	require.NoError(t, err)
	assert.EqualError(t, d.MatchesCorrection(p), "the XML of correction KOR/2026/11/001 does not match its draft: reason")
}

func TestDifferences_Kind(t *testing.T) {
	invoice := exampleDraft(t)
	correction := correctionDrafts(t)["correction-decrease"]

	diffs, err := invoice.Differences(buildAt(t, correction, sentAt, "Agnieszka (aga) test"))
	require.NoError(t, err)
	assert.Equal(t, []string{"kind"}, diffs)

	diffs, err = correction.Differences(buildAt(t, invoice, sentAt, "Agnieszka (aga) test"))
	require.NoError(t, err)
	assert.Equal(t, []string{"kind"}, diffs)
}

func TestDifferences_Unreadable(t *testing.T) {
	d := exampleDraft(t)
	sent := string(buildAt(t, d, sentAt, "Agnieszka (aga) test"))
	tests := map[string]string{
		// ToDraft refuses a row taxed in Poland
		"taxed row": replaceOnce(t, sent, "<P_12>np II</P_12>", "<P_12>23</P_12>"),
		// ToDraft keeps the first contact; the strict reader of the books refuses a second
		"two contacts": replaceOnce(t, string(buildAt(t, goldenDrafts(t)["with-contact"], sentAt, "Agnieszka (aga) test")),
			"    </DaneKontaktowe>\n", "    </DaneKontaktowe>\n    <DaneKontaktowe><Email>b@example.com</Email></DaneKontaktowe>\n"),
		"not XML": "<Faktura",
	}
	for name, xml := range tests {
		t.Run(name, func(t *testing.T) {
			diffs, err := d.Differences([]byte(xml))
			assert.Error(t, err)
			assert.Empty(t, diffs)
		})
	}

	correction := correctionDrafts(t)["correction-decrease"]
	_, err := correction.Differences([]byte("<Faktura"))
	assert.Error(t, err)
}

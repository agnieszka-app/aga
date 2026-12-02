package invoices

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func exampleRecord[T document](t *testing.T, name string) T {
	t.Helper()
	data, err := os.ReadFile("../../schemas/examples/" + name + ".json")
	require.NoError(t, err)
	rec, err := decode[T](data)
	require.NoError(t, err)
	return rec
}

type validator interface{ Validate() []books.Problem }

func checkRecord[T interface {
	document
	validator
}](data []byte) []books.Problem {
	rec, err := decode[T](data)
	if err != nil {
		return []books.Problem{books.InputProblem("decode", errorMsg(err))}
	}
	return rec.Validate()
}

func TestRecordSchemas_RequiredFieldsMatchGo(t *testing.T) {
	t.Run("sale", func(t *testing.T) {
		requiredFieldsMatch(t, "../../schemas/invoice-sale.v1.json", "../../schemas/examples/invoice-sale.json", checkRecord[SaleRecord])
	})
	t.Run("purchase", func(t *testing.T) {
		requiredFieldsMatch(t, "../../schemas/invoice-purchase.v1.json", "../../schemas/examples/invoice-purchase.json", checkRecord[PurchaseRecord])
	})
	t.Run("ksef sale", func(t *testing.T) {
		requiredFieldsMatch(t, "../../schemas/ksef-sale.v1.json", "../../schemas/examples/ksef-sale.json", checkRecord[KSeFSaleRecord])
	})
}

func TestSaleRecordPaths(t *testing.T) {
	rec := exampleRecord[SaleRecord](t, "invoice-sale")
	assert.Equal(t, "FV/2026/10/001", rec.Number())
	assert.Equal(t, 2026, rec.Year())
	assert.Equal(t, "invoices/sales/2026/FV-2026-10-001.json", rec.Path())

	// a January invoice for December is filed under December's year
	rec.Draft.ServicePeriod = books.Period{From: books.NewDate(2026, 12, 1), To: books.NewDate(2026, 12, 31)}
	rec.Draft.IssueDate, rec.Draft.Number = books.NewDate(2027, 1, 4), "FV/2027/01/001"
	assert.Equal(t, "invoices/sales/2026/FV-2027-01-001.json", rec.Path())

	p := exampleRecord[PurchaseRecord](t, "invoice-purchase")
	assert.Equal(t, "biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026", p.ID())
	assert.Equal(t, "invoices/purchases/2026/biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026.json", p.Path())

	k := exampleRecord[KSeFSaleRecord](t, "ksef-sale")
	assert.Equal(t, "invoices/ksef-sales/2026/123-092026-5.json", k.Path())
}

func TestBookingRateChoice(t *testing.T) {
	c, err := Booking{Rate: "8.5", ItemRates: map[string]string{"2": "12"}}.RateChoice()
	require.NoError(t, err)
	require.NotNil(t, c.Invoice)
	assert.True(t, c.Invoice.Equal(decimal.RequireFromString("0.085")))
	assert.True(t, c.Items[2].Equal(decimal.RequireFromString("0.12")))

	c, err = Booking{}.RateChoice()
	require.NoError(t, err)
	assert.True(t, c.IsZero())
}

func TestSaleRecordValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(r *SaleRecord)
		want   string
	}{
		{"draft problem", func(r *SaleRecord) { r.Draft.Payment.BankAccount = "" }, "payment.bank_account must be"},
		{"unsupported rate", func(r *SaleRecord) { r.Booking.Rate = "13" }, "13"},
		{"item that is not there", func(r *SaleRecord) { r.Booking.ItemRates = map[string]string{"3": "12"} }, "booking.item_rates: the invoice has no item 3"},
		{"bad PIT method", func(r *SaleRecord) { r.Booking.PIT = "kasowy" }, `booking.pit "kasowy" is not accrual or cash`},
		{"bad client id", func(r *SaleRecord) { r.Client = "UAB Example" }, `client "UAB Example" is not a client id`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := exampleRecord[SaleRecord](t, "invoice-sale")
			tt.change(&rec)
			got := texts(rec.Validate())
			assert.True(t, containsText(got, tt.want), "want %q in %q", tt.want, got)
		})
	}
}

func TestFetchedRecordsValidate(t *testing.T) {
	p := exampleRecord[PurchaseRecord](t, "invoice-purchase")
	p.Environment, p.XMLSHA256, p.Supplier.NIP, p.Currency = "Prod", "ABC", "1234567890", "zł"
	p.Skip = &Skip{Reason: " "}
	got := texts(p.Validate())
	for _, want := range []string{
		`environment "Prod" is not test, demo or prod`,
		"xml_sha256 must be 64 lowercase hex digits",
		"supplier.nip:",
		`currency "zł" is not a currency code`,
		"skip.reason is required",
	} {
		assert.True(t, containsText(got, "purchase biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026: "+want), "want %q in %q", want, got)
	}

	k := exampleRecord[KSeFSaleRecord](t, "ksef-sale")
	k.KSeFNumber, k.IssueDate = "", books.Date{}
	got = texts(k.Validate())
	assert.True(t, containsText(got, "invoice 123/092026/5: ksef_number is required"), "%q", got)
	assert.True(t, containsText(got, "invoice 123/092026/5: issue_date is required"), "%q", got)
}

// a record from before fetch downloaded sales has no XML; one with it names
// the hash and the service end together
func TestKSeFSaleRecordXML(t *testing.T) {
	k := exampleRecord[KSeFSaleRecord](t, "ksef-sale")
	assert.Empty(t, k.Validate(), "a record without XML is valid")
	assert.False(t, k.HasXML())
	assert.Equal(t, "", k.XMLPath())

	// a January invoice for December's services: the XML goes with December
	end := books.NewDate(2025, 12, 31)
	k.XMLSHA256, k.ServiceEnd = strings.Repeat("a", 64), &end
	assert.Empty(t, k.Validate())
	assert.True(t, k.HasXML())
	assert.Equal(t, "documents/sales/2025/123-092026-5.xml", k.XMLPath())
	assert.Equal(t, "invoices/ksef-sales/2026/123-092026-5.json", k.Path(), "the record stays with its issue year")

	data, err := books.MarshalDocument(k)
	require.NoError(t, err)
	back, err := decode[KSeFSaleRecord](data)
	require.NoError(t, err)
	assert.Equal(t, k, back)

	bad := k
	bad.XMLSHA256 = "ABC"
	assert.True(t, containsText(texts(bad.Validate()), "xml_sha256 must be 64 lowercase hex digits"))

	alone := k
	alone.ServiceEnd = nil
	assert.True(t, containsText(texts(alone.Validate()), "xml_sha256 and service_end come together, with the XML"))
	alone = k
	alone.XMLSHA256 = ""
	assert.True(t, containsText(texts(alone.Validate()), "xml_sha256 and service_end come together, with the XML"))
}

func TestLoadRecords(t *testing.T) {
	read := func(name string) []byte {
		data, err := os.ReadFile("../../schemas/examples/" + name + ".json")
		require.NoError(t, err)
		return data
	}
	fsys := fstest.MapFS{
		"invoices/sales/2026/FV-2026-10-001.json":                                 {Data: read("invoice-sale")},
		"invoices/purchases/2026/biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026.json": {Data: read("invoice-purchase")},
		"invoices/ksef-sales/2026/123-092026-5.json":                              {Data: read("ksef-sale")},
		"invoices/clients/uab-example.json":                                       {Data: read("client")},
		ProfilePath:                                                               {Data: read("invoice-profile")},
	}
	recs, err := LoadRecords(fsys)
	require.NoError(t, err)
	require.Len(t, recs.Sales, 1)
	require.Len(t, recs.Purchases, 1)
	require.Len(t, recs.KSeFSales, 1)

	sale, ok := recs.Sale("FV/2026/10/001")
	require.True(t, ok)
	assert.Equal(t, "uab-example", sale.Client)
	_, ok = recs.Sale("FV/2026/10/002")
	assert.False(t, ok)

	empty, err := LoadRecords(fstest.MapFS{})
	require.NoError(t, err)
	assert.Empty(t, empty.Sales)
}

func TestLoadRecordsErrors(t *testing.T) {
	data, err := os.ReadFile("../../schemas/examples/invoice-sale.json")
	require.NoError(t, err)

	_, err = LoadRecords(fstest.MapFS{"invoices/sales/2025/FV-2026-10-001.json": {Data: data}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invoices/sales/2025/FV-2026-10-001.json should be at invoices/sales/2026/FV-2026-10-001.json")

	broken := strings.Replace(string(data), `"booking"`, `"bookings"`, 1)
	_, err = LoadRecords(fstest.MapFS{"invoices/sales/2026/FV-2026-10-001.json": {Data: []byte(broken)}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invoices/sales/2026/FV-2026-10-001.json")
	assert.Contains(t, err.Error(), "bookings")
}

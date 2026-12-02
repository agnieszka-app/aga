package cmd

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentEarlier is when an earlier aga, of another version, sent the invoice
// the books lost the record of
var sentEarlier = time.Date(2026, 10, 6, 8, 30, 0, 0, time.UTC)

// booksAPI is the KSeF API of the books, against the fake
func booksAPI(t *testing.T, r *repo.Repo) (*ksef.API, string) {
	t.Helper()
	creds, err := booksKSeF(r)
	require.NoError(t, err)
	env, err := ksef.ParseEnvironment(creds.Environment)
	require.NoError(t, err)
	auth, err := ksefAuthenticator(io.Discard, creds, time.Now(), false)
	require.NoError(t, err)
	return newKSeFAPI(env, auth), creds.NIP
}

// seedSent puts into the fake, as a sale it holds, the XML of d written by
// systemInfo: what KSeF keeps of a send the books lost
func seedSent(t *testing.T, f *fake.Server, d fa3.Draft, systemInfo, ksefNumber string) []byte {
	t.Helper()
	xml, err := fa3.Build(d, sentEarlier, systemInfo)
	require.NoError(t, err)
	kind := ""
	if d.IsCorrection() {
		kind = "Kor"
	}
	f.AddSale(fake.Sale{KSeFNumber: ksefNumber, InvoiceNumber: d.Number, BuyerName: d.Buyer.Name, BuyerID: d.Buyer.VATID,
		Currency: d.Currency, IssueDate: d.IssueDate.Time(), Invoicing: sentEarlier.Add(time.Minute),
		Net: d.NetTotal().StringFixed(2), Gross: d.NetTotal().StringFixed(2), XML: xml, Type: kind})
	return xml
}

const takenKSeF = "5555555555-20261006-0000000000C1-C1"

func TestLookUpInKSeF(t *testing.T) {
	byAga := fa3.SystemInfoPrefix + " 0.9.1"
	priced := func(d fa3.Draft) fa3.Draft {
		d.Items = append([]books.InvoiceItem(nil), d.Items...)
		d.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString("7480"))
		return d
	}
	tests := []struct {
		name string
		seed func(t *testing.T, f *fake.Server, d fa3.Draft) []byte
		kind counterpartKind
	}{
		{"nothing in KSeF", func(*testing.T, *fake.Server, fa3.Draft) []byte { return nil }, counterpartNone},
		{"the same invoice", func(t *testing.T, f *fake.Server, d fa3.Draft) []byte { return seedSent(t, f, d, byAga, takenKSeF) }, counterpartSame},
		{"another price", func(t *testing.T, f *fake.Server, d fa3.Draft) []byte {
			return seedSent(t, f, priced(d), byAga, takenKSeF)
		}, counterpartDiffers},
		{"written by inFakt", func(t *testing.T, f *fake.Server, d fa3.Draft) []byte { return seedSent(t, f, d, "inFakt", takenKSeF) }, counterpartElsewhere},
		{"another seller", func(t *testing.T, f *fake.Server, d fa3.Draft) []byte {
			d.Seller.NIP = "1234563218"
			return seedSent(t, f, d, byAga, takenKSeF)
		}, counterpartElsewhere},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, f := issueBooks(t, "prod")
			rec := loadSale(t, r, issued)
			xml := tt.seed(t, f, rec.Draft)
			api, nip := booksAPI(t, r)

			c, err := lookUpInKSeF(context.Background(), api, rec, nip)
			require.NoError(t, err)
			assert.Equal(t, tt.kind, c.kind)
			if tt.kind == counterpartNone {
				return
			}
			assert.Equal(t, xml, c.xml, "KSeF's exact bytes")
			assert.Equal(t, takenKSeF, c.meta.KSeFNumber)
			if tt.kind == counterpartDiffers {
				assert.Equal(t, []string{"items"}, c.diffs)
			}
		})
	}
}

// an XML aga wrote that this aga cannot read is not the draft
func TestLookUpInKSeF_Unreadable(t *testing.T) {
	r, f := issueBooks(t, "prod")
	rec := loadSale(t, r, issued)
	xml, err := fa3.Build(rec.Draft, sentEarlier, fa3.SystemInfoPrefix+" 0.9.1")
	require.NoError(t, err)
	taxed := []byte(strings.Replace(string(xml), "<P_12>np II</P_12>", "<P_12>23</P_12>", 1))
	f.AddSale(fake.Sale{KSeFNumber: takenKSeF, InvoiceNumber: issued, Currency: "EUR", IssueDate: rec.Draft.IssueDate.Time(),
		Net: "8000.00", Gross: "8000.00", XML: taxed})
	api, nip := booksAPI(t, r)

	c, err := lookUpInKSeF(context.Background(), api, rec, nip)
	require.NoError(t, err)
	assert.Equal(t, counterpartDiffers, c.kind)
	assert.Error(t, c.readErr)
	assert.Contains(t, differsError(rec, c).Error(), "and this aga cannot read its XML: ")
}

func TestTakeOver_Writes(t *testing.T) {
	r, f := issueBooks(t, "prod")
	rec := loadSale(t, r, issued)
	xml := seedSent(t, f, rec.Draft, fa3.SystemInfoPrefix+" 0.9.1", takenKSeF)
	api, nip := booksAPI(t, r)
	c, err := lookUpInKSeF(context.Background(), api, rec, nip)
	require.NoError(t, err)
	require.Equal(t, counterpartSame, c.kind)

	sub := ksef.TakenOver(ksef.EnvProd, nip, issued, c.xml, c.meta.KSeFNumber, c.meta.AcquisitionDate, time.Now())
	require.NoError(t, takeOver(r, rec.Year(), issued, c.xml, sub))
	got, err := r.ReadFile(books.DocumentPath(rec.Year(), issued, ".xml"))
	require.NoError(t, err)
	assert.Equal(t, xml, got)
	saved, err := saleJournal(r, rec)
	require.NoError(t, err)
	require.NotNil(t, saved)
	assert.NoError(t, saved.Check(got, nip))
	assert.Equal(t, takenKSeF, saved.KSeFNumber)
	assert.True(t, saved.Finished())
}

func TestTakeOver_Messages(t *testing.T) {
	r, _ := issueBooks(t, "prod")
	rec := loadSale(t, r, issued)
	c := ksefCounterpart{kind: counterpartDiffers, meta: ksef.InvoiceMetadata{KSeFNumber: takenKSeF}, diffs: []string{"items", "payment"}}
	assert.EqualError(t, differsError(rec, c), "KSeF already has invoice FV/2026/10/001 from this seller (KSeF "+takenKSeF+"), written by aga, and it differs from this draft in: items, payment. "+
		"An invoice in KSeF cannot be withdrawn; reverting the books does not take it out of KSeF. Give this draft another number with aga invoice new --replace FV/2026/10/001 --number <new>, "+
		"or delete it with aga invoice delete FV/2026/10/001; then aga invoice fetch and aga invoice book FV/2026/10/001 bring invoice FV/2026/10/001 back into the books, and aga invoice correct FV/2026/10/001 changes it")
	assert.EqualError(t, elsewhereError(rec, c), "The number FV/2026/10/001 is taken in KSeF by an invoice issued elsewhere (KSeF "+takenKSeF+"); give the draft another number with aga invoice new --replace FV/2026/10/001 --number <new>")

	kor := invoices.SaleRecord{Draft: rec.Draft}
	kor.Draft.Number = "KOR/2026/11/001"
	kor.Draft.Correction = &fa3.Correction{Corrects: fa3.Corrected{Number: issued}}
	assert.ErrorContains(t, differsError(kor, c), "KSeF already has correction KOR/2026/11/001 from this seller")
	assert.ErrorContains(t, differsError(kor, c), "Make this correction again under another number with aga invoice correct FV/2026/10/001 --replace KOR/2026/11/001 --number <new>")
	assert.ErrorContains(t, elsewhereError(kor, c), "make the correction again under another number with aga invoice correct FV/2026/10/001 --replace KOR/2026/11/001 --number <new>")
}

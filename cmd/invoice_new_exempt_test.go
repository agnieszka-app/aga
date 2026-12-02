package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordVATStatus writes a VAT status record by hand and replays the books
func recordVATStatus(t *testing.T, r *repo.Repo, args ...string) {
	t.Helper()
	_, err := runVATStatus(t, r, args...)
	require.NoError(t, err)
}

// draftOf is client's draft of service-end month period
func draftOf(t *testing.T, r *repo.Repo, client string) fa3.Draft {
	t.Helper()
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	var found *fa3.Draft
	for _, s := range recs.Sales {
		if s.Client == client {
			d := s.Draft
			found = &d
		}
	}
	require.NotNil(t, found, "a draft for %s", client)
	return *found
}

// a Polish client's draft follows the VAT status of the day its services
// end: exempt on a day of the exemption, taxed on an active one, either on
// the day the limit is passed
func TestInvoiceNew_Exempt(t *testing.T) {
	r := polishClientBooks(t)
	recordVATStatus(t, r, "--from", "2026-01-01", "--exempt", "--no-excluded-services")
	recordVATStatus(t, r, "--from", "2026-09-30", "--active", "--cause", "limit")

	out, err := runNew(t, r, "--client", "acme", "--period", "2026-08")
	require.NoError(t, err)
	assert.NotContains(t, out, "+ 23% VAT")
	d := draftOf(t, r, "acme")
	assert.Equal(t, books.VATExempt, d.VATTreatment)
	assert.Empty(t, d.Items[0].VATRate)
	assert.Nil(t, d.GrossTotal)
	assert.False(t, *d.CashAccounting)
	assert.Equal(t, "art. 113 ust. 1 ustawy o VAT", d.ExemptionBasis)
	assert.Empty(t, d.Validate())

	_, err = runNew(t, r, "--client", "acme", "--period", "2026-10", "--exempt")
	assert.EqualError(t, err, "the services end on 2026-10-31, a day of Polish VAT: an exempt invoice is only for a day of the exemption, or the day its limit is passed")
	_, err = runNew(t, r, "--client", "acme", "--period", "2026-10")
	require.NoError(t, err)
	assert.Equal(t, books.VATDomestic, draftOf(t, r, "acme").VATTreatment, "taxed after the loss")
}

// on the day the limit is passed the user says which sale was first
func TestInvoiceNew_ExemptOnTheLossDay(t *testing.T) {
	r := polishClientBooks(t)
	recordVATStatus(t, r, "--from", "2026-01-01", "--exempt", "--no-excluded-services")
	recordVATStatus(t, r, "--from", "2026-09-30", "--active", "--cause", "limit")

	_, err := runNew(t, r, "--client", "acme", "--period", "2026-09")
	require.NoError(t, err)
	assert.Equal(t, books.VATDomestic, draftOf(t, r, "acme").VATTreatment, "taxed unless asked")
	_, err = runNew(t, r, "--client", "acme", "--period", "2026-09", "--again", "--exempt")
	require.NoError(t, err)
	assert.Equal(t, books.VATExempt, draftOf(t, r, "acme").VATTreatment)

	_, err = runNew(t, r, "--client", "uab-example", "--period", "2026-09", "--again", "--exempt")
	assert.EqualError(t, err, "--exempt is for an invoice to a Polish business; services taxed abroad are np whatever the VAT status")
}

// the early refusal at issue: an exempt draft that passes the limit, a
// treatment its day does not allow
func TestCheckDraftVATStatus(t *testing.T) {
	r := polishClientBooks(t)
	recordVATStatus(t, r, "--from", "2026-01-01", "--exempt", "--no-excluded-services")
	_, err := runImport(t, r, "", writeInvoice(t, exemptJSON("FV/2026/06/001", "2026-06-30", "2026-06-30", "239000.00")), "--yes")
	require.NoError(t, err)
	_, err = runNew(t, r, "--client", "acme", "--period", "2026-08")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	rec := invoices.SaleRecord{Schema: invoices.SchemaSale, Client: "acme", Draft: draftOf(t, r, "acme")}
	err = checkDraftVATStatus(state, rec)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not sent:")
	assert.Contains(t, err.Error(), "the exempt sales completed on 2026-08-31 (")
	assert.Contains(t, err.Error(), ") take the year's domestic sales from 239000.00 to 251000.00 PLN, above the limit of 240000.00 PLN for 2026")

	line, ok := exemptLimitLine(state, rec.Draft)
	require.True(t, ok)
	assert.Equal(t, "Limit:     -11000.00 PLN left in 2026 once it is booked (art. 113; aga books vat-limit)\n", line)

	taxed := rec
	taxed.Draft = draftOf(t, r, "acme")
	taxed.Draft.VATTreatment = books.VATDomestic
	for i := range taxed.Draft.Items {
		taxed.Draft.Items[i].VATRate = "23"
	}
	taxed.Draft.ExemptionBasis = ""
	taxed.Draft.ComputeDomestic()
	err = checkDraftVATStatus(state, taxed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "carries Polish VAT, but 2026-08-31, the day its services end, is a day of the exemption")
}

// a correction of an exempt invoice says on which day the limit counts it
func TestPrintCorrectionDraft_Exempt(t *testing.T) {
	d := draftOf(t, func() *repo.Repo {
		r := polishClientBooks(t)
		recordVATStatus(t, r, "--from", "2026-01-01", "--exempt", "--no-excluded-services")
		_, err := runNew(t, r, "--client", "acme", "--period", "2026-08")
		require.NoError(t, err)
		return r
	}(), "acme")
	kor := d
	kor.Number, kor.IssueDate = "KOR/1", books.NewDate(2026, 10, 5)
	kor.Items = append([]books.InvoiceItem(nil), d.Items...)
	kor.Items[0].NetPrice = books.NewMoney(decimal.RequireFromString("11000.00"))
	kor.Correction = &fa3.Correction{Cause: books.CauseLater, Reason: "rabat", Corrects: fa3.Corrected{Number: d.Number, IssueDate: d.IssueDate, KSeFNumber: "K-1"}, ItemsBefore: d.Items}
	var out bytes.Buffer
	printCorrectionDraft(&out, invoices.SaleRecord{Schema: invoices.SchemaSale, Draft: kor})
	assert.Contains(t, out.String(), "counted on 2026-10-05, the correction's day (a later cause), in 2026")
	kor.Correction.Cause = books.CauseMistake
	out.Reset()
	printCorrectionDraft(&out, invoices.SaleRecord{Schema: invoices.SchemaSale, Draft: kor})
	assert.Contains(t, out.String(), "counted on the day the corrected services end (a mistake), in 2026")
}

// invoice setup from an exempt invoice: the Polish client's items need the
// rate a day of Polish VAT takes
func TestInvoiceSetup_FromAnExemptInvoice(t *testing.T) {
	r := newTestBooks(t)
	path := filepath.Join(t.TempDir(), "zw.xml")
	require.NoError(t, os.WriteFile(path, exemptElsewhereXML(t), 0o600))
	_, _, err := runInvoiceSetup(t, r, "--from", path, "--client-id", "acme")
	assert.EqualError(t, err, path+" is exempt from VAT (art. 113), its items without a rate, and a Polish client's items carry the rate a day of Polish VAT needs: give it with --item-vat-rate 23 (or 8, 5)")
	_, _, err = runInvoiceSetup(t, r, "--from", path, "--client-id", "acme", "--item-vat-rate", "23")
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "acme")
	require.NoError(t, err)
	assert.Equal(t, "5260250274", c.NIP)
	assert.Equal(t, "23", c.Items[0].VATRate)

	other := newTestBooks(t)
	_, _, err = runInvoiceSetup(t, other, "--from", infaktXML, "--item-vat-rate", "23")
	assert.ErrorContains(t, err, "--item-vat-rate is for an invoice exempt from VAT")
}

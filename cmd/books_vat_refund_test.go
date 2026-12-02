package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runVATRefund(t *testing.T, r *repo.Repo, month string, args ...string) (string, error) {
	t.Helper()
	o := &booksVATRefundOptions{}
	parseOpts(t, o, args...)
	o.month = month
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// domesticJSONDoc is a PLN invoice from a Polish supplier with 2300 VAT
const domesticJSONDoc = `{"schema":"domestic-purchase/v1","number":"FV/1/10/2026","issue_date":"2026-10-05",
  "currency":"PLN","supplier":{"name":"Sklep PL","nip":"1234563218"},
  "lines":[{"name":"Monitor","net":"10000.00","vat_rate":"23","vat":"2300.00"}],
  "net_total":"10000.00","vat_total":"2300.00","gross_total":"12300.00",
  "source":{"file":"FV_1.pdf","sha256":"` + "1111111111111111111111111111111111111111111111111111111111111111" + `"}}`

func TestBooksVATRefund(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "accrual")
	writeDomestic(t, r, domesticJSONDoc, "inputs/purchases/2026/sklep-pl--FV-1-10-2026")

	_, err := runVATRefund(t, r, "2026-10", "--amount", "2301")
	assert.EqualError(t, err, "2026-10 has a VAT surplus of 2300 PLN; a refund of 2301 PLN is more")
	_, err = runVATRefund(t, r, "2026-10", "--amount", "10.50")
	assert.ErrorContains(t, err, "whole PLN")
	_, err = runVATRefund(t, r, "2027-03", "--amount", "1")
	assert.EqualError(t, err, "2027-03 is not an open month")

	_, err = runVATRefund(t, r, "2026-10", "--amount", "2000", "--days", "60")
	assert.EqualError(t, err, "2026-10 has a refund term of 40 or 180 days, not 60")
	_, err = runVATRefund(t, r, "2026-10", "--amount", "2000")
	require.NoError(t, err)
	assert.Equal(t, "books: vat-refund 2026-10 2000 PLN 40 days", lastCommitMessage(t, r), "the shorter term by default")
	assert.True(t, r.Exists(books.VATRefundPath(books.NewMonth(2026, 10))))

	out, err := runVATRefund(t, r, "2026-10", "--amount", "2000", "--days", "40")
	require.NoError(t, err)
	assert.Contains(t, out, "2026-10 already has this refund recorded")
	_, err = runVATRefund(t, r, "2026-10", "--amount", "1000")
	assert.EqualError(t, err, "2026-10 already has a refund of 2000 PLN recorded; to change it add --reason")
	_, err = runVATRefund(t, r, "2026-10", "--amount", "1000", "--days", "180", "--reason", "smaller refund")
	require.NoError(t, err)
	assert.Equal(t, "books: vat-refund 2026-10 1000 PLN 180 days\n\nReason: smaller refund", lastCommitMessage(t, r))

	_, err = runVATRefund(t, r, "2026-10", "--amount", "5", "--days", "25", "--reason", "x")
	assert.ErrorContains(t, err, "2026-10 has a refund term of 40 or 180 days, not 25")
	assert.NoError(t, r.RequireClean(context.Background()))
}

// writeDomestic stores a domestic purchase and its meta and commits them
func writeDomestic(t *testing.T, r *repo.Repo, doc, stem string) {
	t.Helper()
	require.NoError(t, r.WriteFile(stem+".json", []byte(doc+"\n")))
	require.NoError(t, r.WriteFile(stem+".meta.json", []byte(`{"schema":"import-meta/v1","invoice":"x","imported_on":"2026-10-06","source_file":"x.pdf"}`+"\n")))
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "test purchase", ""))
}

// in books filing quarterly, the refund is the quarter's: never recorded for
// a month 1 or 2
func TestBooksVATRefund_QuarterlyMonth(t *testing.T) {
	r := v7kBooks(t, true)
	_, err := runVATRefund(t, r, "2026-10", "--amount", "1")
	assert.EqualError(t, err, "2026-10 is a month of a quarter filed quarterly, which has no declaration of its own: the quarter's refund goes with its third month: aga books vat-refund 2026-12 --amount 1")
}

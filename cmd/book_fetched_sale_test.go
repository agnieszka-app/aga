package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// figures are what the books make of September, with its NBP rates: its
// period/v1 and its register without what names the invoice's source
// document (its file and hash, and the hash of the inputs that holds them)
func figures(t *testing.T, r *repo.Repo) (period, register string) {
	t.Helper()
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	data, err := r.ReadFile("derived/periods/2026-09.json")
	require.NoError(t, err)
	o := &booksRegisterOptions{json: true}
	s, buf, _ := testStreams("")
	require.NoError(t, o.run(r, "2026-09", s))
	return withoutSource(t, data), withoutSource(t, buf.Bytes())
}

func withoutSource(t *testing.T, data []byte) string {
	t.Helper()
	var doc any
	require.NoError(t, json.Unmarshal(data, &doc))
	var strip func(any)
	strip = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, k := range []string{"inputs_hash", "source", "source_file"} {
				delete(x, k)
			}
			for _, c := range x {
				strip(c)
			}
		case []any:
			for _, c := range x {
				strip(c)
			}
		}
	}
	strip(doc)
	out, err := json.MarshalIndent(doc, "", "  ")
	require.NoError(t, err)
	return string(out)
}

// a sale issued elsewhere booked from its KSeF XML gives the same figures as
// the same invoice parsed from its PDF: the new route changes nothing in the
// period, its JPK_V7M rows or the register
func TestBookFetchedSale_SameFiguresAsThePDF(t *testing.T) {
	xml := infaktSale(t)

	fromXML, _ := issueBooks(t, "prod")
	storeFetchedSale(t, fromXML, "001/092026/1", xml)
	_, err := runBook(t, fromXML, "001/092026/1", "", "--yes")
	require.NoError(t, err)

	fromPDF, _ := issueBooks(t, "prod")
	read, err := fa3.ReadSale([]byte(xml), "FV_001_092026_1.pdf")
	require.NoError(t, err)
	parsed := read.Invoice
	parsed.Source.SHA256 = strings.Repeat("f", 64) // the PDF's bytes
	data, err := json.Marshal(parsed)
	require.NoError(t, err)
	_, err = runImport(t, fromPDF, "", writeInvoice(t, string(data)), "--yes", "--ksef-number", infaktKSeF)
	require.NoError(t, err)

	periodXML, registerXML := figures(t, fromXML)
	periodPDF, registerPDF := figures(t, fromPDF)
	assert.Equal(t, periodPDF, periodXML)
	assert.Equal(t, registerPDF, registerXML)
	assert.Contains(t, periodXML, "001/092026/1", "the sale is in September's figures")
	assert.Contains(t, periodXML, infaktKSeF, "its JPK_V7M row carries its KSeF number")
	assert.Contains(t, registerXML, "001/092026/1")
}

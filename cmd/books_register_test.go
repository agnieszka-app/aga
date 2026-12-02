package cmd

import (
	"encoding/json"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBooksRegister(t *testing.T) {
	r := septemberBooks(t)
	o := &booksRegisterOptions{}

	s, out, _ := testStreams("")
	require.NoError(t, o.run(r, "", s))
	assert.Contains(t, out.String(), "EWIDENCJA PRZYCHODÓW 2026")
	assert.Contains(t, out.String(), "2026-09 (open)")
	assert.Contains(t, out.String(), "21014.50")

	o.json = true
	for _, which := range []string{"", "2026", "2026-09"} {
		s, out, _ = testStreams("")
		require.NoError(t, o.run(r, which, s), which)
		var e books.RegisterExport
		require.NoError(t, json.Unmarshal(out.Bytes(), &e), which)
		state, err := loadBooks(r)
		require.NoError(t, err)
		export, err := registerExport(state.ledger, which, o.entryDate)
		require.NoError(t, err)
		want, err := books.MarshalRegister(export)
		require.NoError(t, err)
		assert.Equal(t, string(want), out.String(), "%s: the export's bytes, as they are", which)
		assert.Equal(t, books.SchemaRegister, e.Schema)
		require.Len(t, e.Months, 1, which)
		assert.Equal(t, "21014.50", e.Months[0].YTDTotal.StringFixed(2))
		assert.Equal(t, which == "2026-09", e.Period != nil, which)
	}

	o.entryDate = "revenue"
	s, out, _ = testStreams("")
	require.NoError(t, o.run(r, "2026-09", s))
	assert.Contains(t, out.String(), `"entry_date": "2026-09-30"`)
	assert.Contains(t, out.String(), `"ksef_number": "K-1"`)
	assert.Contains(t, out.String(), `"kind": "invoice"`)

	o.entryDate = "booked"
	assert.ErrorContains(t, o.run(r, "2026", s), "use import or revenue")
	o.entryDate = ""

	assert.ErrorContains(t, o.run(r, "20x6", s), "invalid year")
	assert.ErrorContains(t, o.run(r, "2026/09", s), "invalid month")
}

func TestBooksRegister_EmptyBooks(t *testing.T) {
	s, _, _ := testStreams("")
	assert.ErrorContains(t, (&booksRegisterOptions{}).run(newTestBooks(t), "", s), "no open month yet")
}

func TestBooksInit_NameAndAddress(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--name", " Jan Kowalski ", "--address", "ul. Prosta 1, 00-001 Warszawa")
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	settings, err := books.Decode[books.Settings](data)
	require.NoError(t, err)
	assert.Equal(t, "Jan Kowalski", settings.TaxpayerName)
	assert.Equal(t, "ul. Prosta 1, 00-001 Warszawa", settings.TaxpayerAddress)

	data, err = newTestBooks(t).ReadFile(books.SettingsFile)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "taxpayer_name", "unset fields stay out of the file")
}

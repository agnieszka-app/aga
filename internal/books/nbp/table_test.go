package nbp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tableAJSON is the shape of NBP's current table A, shortened
const tableAJSON = `[{"table":"A","no":"226/A/NBP/2026","effectiveDate":"2026-11-20","rates":[
	{"currency":"bat (Tajlandia)","code":"THB","mid":0.1246},
	{"currency":"dolar amerykański","code":"USD","mid":4.0613},
	{"currency":"euro","code":"EUR","mid":4.4559},
	{"currency":"jen (Japonia)","code":"JPY","mid":0.025589},
	{"currency":"rupia indonezyjska","code":"IDR","mid":0.00022236},
	{"currency":"SDR (MFW)","code":"XDR","mid":5.4498}]}]`

func TestTableA(t *testing.T) {
	var path string
	c := server(t, http.StatusOK, tableAJSON, &path)
	codes, err := c.TableA(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/api/exchangerates/tables/A/?format=json", path)
	assert.Equal(t, map[string]bool{"THB": true, "USD": true, "EUR": true, "JPY": true, "IDR": true, "XDR": true}, codes)
	assert.False(t, codes["BGN"], "BGN left table A when Bulgaria joined the euro")
}

func TestTableA_Errors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"server error", http.StatusServiceUnavailable, "maintenance", "NBP API returned 503 Service Unavailable: maintenance"},
		{"not found", http.StatusNotFound, "404 NotFound", "NBP API returned 404 Not Found"},
		{"html instead of json", http.StatusOK, "<html>maintenance</html>", "parse NBP response"},
		{"no rates", http.StatusOK, `[{"table":"A","rates":[]}]`, "NBP returned no table A"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := server(t, tt.status, tt.body, nil).TableA(context.Background())
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
	_, err := (&Client{BaseURL: "http://127.0.0.1:1", HTTP: http.DefaultClient}).TableA(context.Background())
	assert.ErrorContains(t, err, "fetch NBP table A")
}

// why TableA is a call of its own: for a code NBP does not publish, the
// range fetch answers 404, which Fetch reads as no table in the range
func TestFetch_UnknownCodeLooksLikeNoTable(t *testing.T) {
	c := server(t, http.StatusNotFound, "404 NotFound - Not Found - Brak danych", nil)
	doc, err := c.Fetch(context.Background(), "BGN", period(t, "2026-11-02", "2026-11-06"))
	require.NoError(t, err)
	assert.Empty(t, doc.Rates)
}

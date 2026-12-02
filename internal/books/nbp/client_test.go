package nbp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func period(t *testing.T, from, to string) books.Period {
	t.Helper()
	f, err := books.ParseDate(from)
	require.NoError(t, err)
	tt, err := books.ParseDate(to)
	require.NoError(t, err)
	return books.Period{From: f, To: tt}
}

func server(t *testing.T, status int, body string, gotPath *string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotPath != nil {
			*gotPath = r.URL.RequestURI()
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, HTTP: srv.Client()}
}

func TestFetch(t *testing.T) {
	var path string
	c := server(t, http.StatusOK, `{"table":"A","currency":"euro","code":"EUR","rates":[
		{"no":"188/A/NBP/2026","effectiveDate":"2026-09-28","mid":4.2650},
		{"no":"189/A/NBP/2026","effectiveDate":"2026-09-29","mid":4.27}]}`, &path)

	doc, err := c.Fetch(context.Background(), "EUR", period(t, "2026-09-20", "2026-09-30"))
	require.NoError(t, err)

	assert.Equal(t, "/api/exchangerates/rates/A/eur/2026-09-20/2026-09-30/?format=json", path)
	assert.Empty(t, doc.Validate())
	require.Len(t, doc.Rates, 2)
	assert.Equal(t, "189/A/NBP/2026", doc.Rates[1].Table)
	assert.Equal(t, "4.2700", doc.Rates[1].Rate.StringFixed(4))
	assert.Equal(t, "2026-09-20", doc.Covered.From.String())
}

func TestFetch_SendsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.UserAgent()
		w.Write([]byte(`{"code":"EUR","rates":[]}`))
	}))
	t.Cleanup(srv.Close)
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}

	_, err := c.Fetch(context.Background(), "EUR", period(t, "2026-09-20", "2026-09-30"))
	require.NoError(t, err)
	assert.Equal(t, userAgent, got, "NBP refuses Go's default user agent")
}

func TestFetch_NotFoundMeansNoTables(t *testing.T) {
	c := server(t, http.StatusNotFound, "404 NotFound - Not Found - Brak danych", nil)

	doc, err := c.Fetch(context.Background(), "EUR", period(t, "2026-11-11", "2026-11-11"))
	require.NoError(t, err)
	assert.Empty(t, doc.Rates)
	assert.Equal(t, "2026-11-11", doc.Covered.To.String(), "the range still counts as covered")
}

func TestFetch_Errors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"server error", http.StatusBadRequest, "400 BadRequest - Przekroczony limit", "NBP API returned 400 Bad Request: 400 BadRequest - Przekroczony limit"},
		{"html instead of json", http.StatusOK, "<html>maintenance</html>", "parse NBP response"},
		{"other currency", http.StatusOK, `{"code":"USD","rates":[]}`, `NBP returned rates for "USD"`},
		{"bad date", http.StatusOK, `{"code":"EUR","rates":[{"no":"1/A/NBP/2026","effectiveDate":"29.09.2026","mid":4.27}]}`, "parse NBP response"},
		{"zero rate", http.StatusOK, `{"code":"EUR","rates":[{"no":"1/A/NBP/2026","effectiveDate":"2026-09-29","mid":0}]}`, "invalid rate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := server(t, tt.status, tt.body, nil)
			_, err := c.Fetch(context.Background(), "EUR", period(t, "2026-09-20", "2026-09-30"))
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestFetch_RangeTooLong(t *testing.T) {
	c := &Client{BaseURL: "http://unused", HTTP: http.DefaultClient}
	_, err := c.Fetch(context.Background(), "EUR", period(t, "2026-01-01", "2026-06-30"))
	assert.ErrorContains(t, err, "longer than 93 days")
}

func TestNewClient_EnvOverride(t *testing.T) {
	t.Setenv(BaseURLEnv, "http://127.0.0.1:9/")
	assert.Equal(t, "http://127.0.0.1:9", NewClient().BaseURL)

	t.Setenv(BaseURLEnv, "")
	assert.Equal(t, DefaultBaseURL, NewClient().BaseURL)
}

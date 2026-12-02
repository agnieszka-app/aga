// Package nbp fetches exchange rates from the National Bank of Poland API
package nbp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// DefaultBaseURL is the public NBP API
const DefaultBaseURL = "https://api.nbp.pl"

// BaseURLEnv overrides the API base URL, for tests against a fake server
const BaseURLEnv = "AGA_NBP_URL"

// MaxRangeDays is the longest range the NBP API answers in one request
const MaxRangeDays = 93

// userAgent is a browser's: the NBP API answers 403 to Go's default
// Go-http-client user agent
const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

// Client fetches table A average rates
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient returns a client for the NBP API, or the URL in AGA_NBP_URL
func NewClient() *Client {
	base := os.Getenv(BaseURLEnv)
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// response is the NBP JSON for a series of table A rates
type response struct {
	Code  string `json:"code"`
	Rates []struct {
		No            string      `json:"no"`
		EffectiveDate string      `json:"effectiveDate"`
		Mid           json.Number `json:"mid"`
	} `json:"rates"`
}

// Fetch returns every table A rate for currency published in period, as a
// fx-rates/v1 document covering period. A period without any table is
// valid and yields no rates.
func (c *Client) Fetch(ctx context.Context, currency string, period books.Period) (books.FXRates, error) {
	doc := books.FXRates{Schema: books.SchemaFXRates, Source: "nbp", Currency: currency, Covered: period, Rates: []books.FXRate{}}
	if days := int(period.To.Time().Sub(period.From.Time()).Hours()/24) + 1; days > MaxRangeDays {
		return doc, i18n.Errorf("range %s..%s is longer than %d days", period.From, period.To, MaxRangeDays)
	}

	url := fmt.Sprintf("%s/api/exchangerates/rates/A/%s/%s/%s/?format=json",
		c.BaseURL, strings.ToLower(currency), period.From, period.To)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return doc, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return doc, i18n.Errorf("fetch NBP rates: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return doc, i18n.Errorf("read NBP response: %w", err)
	}

	switch {
	case resp.StatusCode == http.StatusNotFound:
		// NBP answers 404 when no table was published in the range
		return doc, nil
	case resp.StatusCode != http.StatusOK:
		return doc, i18n.Errorf("NBP API returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var parsed response
	if err := json.Unmarshal(body, &parsed); err != nil {
		return doc, i18n.Errorf("parse NBP response: %w", err)
	}
	if !strings.EqualFold(parsed.Code, currency) {
		return doc, i18n.Errorf("NBP returned rates for %q, asked for %s", parsed.Code, currency)
	}

	for _, r := range parsed.Rates {
		date, err := books.ParseDate(r.EffectiveDate)
		if err != nil {
			return doc, i18n.Errorf("parse NBP response: %w", err)
		}
		mid, err := decimal.NewFromString(r.Mid.String())
		if err != nil || !mid.IsPositive() {
			return doc, i18n.Errorf("parse NBP response: invalid rate %q", r.Mid)
		}
		if r.No == "" {
			return doc, i18n.Errorf("parse NBP response: rate without a table number")
		}
		doc.Rates = append(doc.Rates, books.FXRate{Table: r.No, EffectiveDate: date, Rate: books.NewRate(mid)})
	}
	return doc, nil
}

// tableResponse is the NBP JSON of the current table A
type tableResponse []struct {
	No    string `json:"no"`
	Rates []struct {
		Code string `json:"code"`
	} `json:"rates"`
}

// TableA returns the codes of NBP's current table A, the currencies NBP
// publishes the average rate of. It is a call of its own: the range fetch
// reads a 404 as no table in the range, which a code NBP does not publish
// gets too
func (c *Client) TableA(ctx context.Context) (map[string]bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/exchangerates/tables/A/?format=json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, i18n.Errorf("fetch NBP table A: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, i18n.Errorf("read NBP response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, i18n.Errorf("NBP API returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var tables tableResponse
	if err := json.Unmarshal(body, &tables); err != nil {
		return nil, i18n.Errorf("parse NBP response: %w", err)
	}
	codes := map[string]bool{}
	for _, t := range tables {
		for _, r := range t.Rates {
			codes[strings.ToUpper(r.Code)] = true
		}
	}
	if len(codes) == 0 {
		return nil, i18n.Errorf("NBP returned no table A")
	}
	return codes, nil
}

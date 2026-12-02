package whitelist

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/whitelist/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the NIPs of the tests: valid checksums, not real businesses
const (
	nipActive        = "5260250274"
	nipExempt        = "1111111111"
	nipNotRegistered = "1234563218"
	nipUnlisted      = "5555555555"
)

func newFake(t *testing.T) (*fake.Server, *Client) {
	t.Helper()
	f := fake.New(t)
	f.Add(nipActive, fake.Entry{Name: "ACME SP. Z O.O.", Status: fake.Active,
		ResidenceAddress: "ŚWIĘTOKRZYSKA 12, 00-916 WARSZAWA", Accounts: []string{"59101010100075912222000000"}})
	f.Add(nipExempt, fake.Entry{Name: "JAN NOWAK", Status: fake.Exempt, WorkingAddress: "UL. DŁUGA 1, 31-147 KRAKÓW"})
	f.Add(nipNotRegistered, fake.Entry{Name: "OLD FIRM", Status: fake.NotRegistered})
	t.Setenv(BaseURLEnv, f.URL)
	return f, NewClient()
}

func TestSearchStates(t *testing.T) {
	f, c := newFake(t)
	day := books.NewDate(2026, 10, 31)
	tests := []struct {
		nip     string
		state   State
		name    string
		address string
	}{
		{nipActive, StateActive, "ACME SP. Z O.O.", "ŚWIĘTOKRZYSKA 12, 00-916 WARSZAWA"},
		{nipExempt, StateExempt, "JAN NOWAK", "UL. DŁUGA 1, 31-147 KRAKÓW"},
		{nipNotRegistered, StateNotRegistered, "OLD FIRM", ""},
		{nipUnlisted, StateNotFound, "", ""},
	}
	for _, tt := range tests {
		t.Run(string(tt.state), func(t *testing.T) {
			r, err := c.Search(context.Background(), tt.nip, day)
			require.NoError(t, err)
			assert.Equal(t, tt.state, r.State)
			assert.Equal(t, tt.nip, r.NIP)
			assert.Equal(t, tt.name, r.Name)
			assert.Equal(t, tt.address, r.Address, "the seat, else the working address")
			assert.Equal(t, day, r.ForDate)
			assert.Equal(t, books.NewDate(2026, 11, 14), r.AskedOn)
			assert.NotEmpty(t, r.RequestID)
		})
	}
	r, err := c.Search(context.Background(), "PL 526-025-02-74", day)
	require.NoError(t, err)
	assert.Equal(t, []string{"59101010100075912222000000"}, r.Accounts)
	asked := f.Asked()
	assert.Equal(t, fake.Asked{Kind: "search", NIP: nipActive, Date: "2026-10-31"}, asked[len(asked)-1], "the bare NIP and the date asked about")
}

func TestCheckAccount(t *testing.T) {
	f, c := newFake(t)
	day := books.NewDate(2026, 11, 14)
	r, err := c.CheckAccount(context.Background(), nipActive, "PL59 1010 1010 0075 9122 2200 0000", day)
	require.NoError(t, err)
	assert.True(t, r.Assigned)
	assert.Equal(t, "59101010100075912222000000", r.Account)
	assert.NotEmpty(t, r.RequestID)
	assert.Equal(t, day, r.ForDate)

	r, err = c.CheckAccount(context.Background(), nipActive, "61109010140000071219812874", day)
	require.NoError(t, err)
	assert.False(t, r.Assigned, "an account not on the entry")
	assert.Equal(t, "check", f.Asked()[1].Kind)
}

func TestLookupFailures(t *testing.T) {
	f, c := newFake(t)
	day := books.NewDate(2026, 11, 14)

	f.Limit()
	_, err := c.Search(context.Background(), nipActive, day)
	require.ErrorIs(t, err, ErrLookup, "the limit is a failed lookup, never not found")
	assert.Contains(t, err.Error(), "429")
	_, err = c.CheckAccount(context.Background(), nipActive, "59101010100075912222000000", day)
	require.ErrorIs(t, err, ErrLookup)

	f.Fail(http.StatusInternalServerError, "", "")
	_, err = c.Search(context.Background(), nipActive, day)
	require.ErrorIs(t, err, ErrLookup)

	f.Fail(0, "", "")
	_, err = c.Search(context.Background(), nipActive, books.NewDate(2026, 11, 15))
	require.ErrorIs(t, err, ErrLookup)
	assert.Contains(t, err.Error(), "WL-103", "the register's own code")
}

func TestLookupBadAnswers(t *testing.T) {
	day := books.NewDate(2026, 11, 14)
	for name, body := range map[string]string{
		"not JSON":       `<html>`,
		"no request id":  `{"result":{"subject":null,"requestDateTime":"14-11-2026 10:00:00"}}`,
		"unknown status": `{"result":{"subject":{"name":"X","statusVat":"Inny"},"requestId":"a","requestDateTime":"14-11-2026 10:00:00"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
			t.Cleanup(srv.Close)
			c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
			_, err := c.Search(context.Background(), nipActive, day)
			require.ErrorIs(t, err, ErrLookup)
		})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":{"accountAssigned":"MOŻE","requestId":"a","requestDateTime":"14-11-2026 10:00:00"}}`))
	}))
	t.Cleanup(srv.Close)
	_, err := (&Client{BaseURL: srv.URL, HTTP: srv.Client()}).CheckAccount(context.Background(), nipActive, "59101010100075912222000000", day)
	require.ErrorIs(t, err, ErrLookup)
}

func TestRefusedBeforeAnyCall(t *testing.T) {
	f, c := newFake(t)
	day := books.NewDate(2026, 11, 14)
	_, err := c.Search(context.Background(), "5260250275", day)
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrLookup), "an invalid NIP is the caller's mistake")
	_, err = c.CheckAccount(context.Background(), nipActive, "DE89370400440532013000", day)
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrLookup))
	assert.Empty(t, f.Asked(), "nothing sent")
}

func TestNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	_, err := (&Client{BaseURL: url, HTTP: http.DefaultClient}).Search(context.Background(), nipActive, books.NewDate(2026, 11, 14))
	require.ErrorIs(t, err, ErrLookup)
}

func TestDefaultBaseURL(t *testing.T) {
	t.Setenv(BaseURLEnv, "")
	assert.Equal(t, DefaultBaseURL, NewClient().BaseURL)
	t.Setenv(BaseURLEnv, "http://127.0.0.1:1/")
	assert.Equal(t, "http://127.0.0.1:1", NewClient().BaseURL)
}

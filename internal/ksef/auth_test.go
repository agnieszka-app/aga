package ksef

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testNIP   = "5555555555"
	testToken = "20261031-EC-0123456789-ABCDEF0123-AB|nip-5555555555|0123456789abcdef"
)

// newTestAPI is a client of a fake KSeF whose clock moves only when it sleeps
func newTestAPI(t *testing.T, f *fake.Server, auth Authenticator) *API {
	t.Helper()
	t.Setenv(BaseURLEnv, f.URL)
	api := NewAPI(EnvTest, auth)
	now := f.Now
	api.Now = func() time.Time { return now }
	api.Sleep = func(ctx context.Context, d time.Duration) error {
		now = now.Add(d)
		return ctx.Err()
	}
	return api
}

func ping(ctx context.Context, api *API) error {
	return api.call(ctx, http.MethodGet, "/auth/sessions", nil, nil)
}

func TestTokenAuthentication(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	f.AuthPolls = 2
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})

	require.NoError(t, ping(context.Background(), api))
	assert.Equal(t, []string{
		"GET /security/public-key-certificates",
		"POST /auth/challenge",
		"POST /auth/ksef-token",
		"GET /auth/20261031-AU-0000000002-00",
		"GET /auth/20261031-AU-0000000002-00",
		"GET /auth/20261031-AU-0000000002-00",
		"POST /auth/token/redeem",
		"GET /auth/sessions",
	}, f.Requests())

	// later calls reuse the tokens
	require.NoError(t, ping(context.Background(), api))
	assert.Equal(t, 1, f.Count("POST /auth/ksef-token"))
}

func TestTokenAuthenticationRefused(t *testing.T) {
	tests := []struct {
		name   string
		auth   TokenAuthenticator
		status int
		want   string
	}{
		{"wrong token", TokenAuthenticator{NIP: testNIP, Token: "wrong"}, 0, "KSeF refused the authentication: 450"},
		{"another NIP", TokenAuthenticator{NIP: "1234563218", Token: testToken}, 0, "KSeF refused the authentication: 415"},
		{"no permissions", TokenAuthenticator{NIP: testNIP, Token: testToken}, 415, "check the token and its permissions for the books' NIP"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fake.New(t, testNIP, testToken)
			f.AuthStatus = tt.status
			api := newTestAPI(t, f, tt.auth)
			err := ping(context.Background(), api)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			assert.Zero(t, f.Count("POST /auth/token/redeem"))
		})
	}
}

func TestTokenAuthenticationTimesOut(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	f.AuthPolls = 1000
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})
	err := ping(context.Background(), api)
	assert.ErrorContains(t, err, "KSeF did not finish the authentication within 2m0s")
}

func TestCallRefreshesAnExpiredAccessToken(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})
	ctx := context.Background()
	require.NoError(t, ping(ctx, api))

	f.ExpireAccessTokens()
	require.NoError(t, ping(ctx, api))
	assert.Equal(t, 1, f.Count("POST /auth/token/refresh"))
	assert.Equal(t, 1, f.Count("POST /auth/ksef-token"), "a refresh, not a new authentication")

	f.ExpireAccessTokens()
	f.ExpireRefreshTokens()
	require.NoError(t, ping(ctx, api))
	assert.Equal(t, 2, f.Count("POST /auth/ksef-token"), "the refresh token expired too: authenticate again")
}

func TestCallWithoutCredentials(t *testing.T) {
	f := fake.New(t, testNIP, testToken)
	api := newTestAPI(t, f, nil)
	assert.ErrorContains(t, ping(context.Background(), api), "no credentials")
}

func TestAPIErrors(t *testing.T) {
	body := []byte(`{"exception":{"exceptionDetailList":[{"exceptionCode":21405,"exceptionDescription":"Błąd walidacji danych wejściowych.","details":["NIP"]}]}}`)
	err := apiError("POST", "/sessions/online", 400, body)
	var e *APIError
	require.True(t, errors.As(err, &e))
	assert.Equal(t, APIError{Status: 400, Code: 21405, Description: "Błąd walidacji danych wejściowych.", Details: []string{"NIP"}}, *e)
	assert.Equal(t, "KSeF POST /sessions/online: HTTP 400, 21405 Błąd walidacji danych wejściowych. NIP", err.Error())

	err = apiError("POST", "/invoices/query/metadata", 403, nil)
	assert.Equal(t, "KSeF POST /invoices/query/metadata: the KSeF token lacks a permission for this (HTTP 403); aga ksef config stores another", err.Error())
	assert.Equal(t, http.StatusForbidden, statusOf(err))
	// a send with a token that may only read: KSeF refuses the session
	err = apiError("POST", "/sessions/online", 403, nil)
	assert.Equal(t, "KSeF POST /sessions/online: the KSeF token may not send invoices (HTTP 403): a token that may only read cannot issue; aga ksef config stores another", err.Error())
	assert.Equal(t, http.StatusForbidden, statusOf(err))
	assert.Contains(t, apiError("POST", "/sessions/online/REF/invoices", 403, nil).Error(), "may not send invoices")

	assert.Contains(t, apiError("GET", "/x", 429, nil).Error(), "try again in a minute")
	assert.Equal(t, "KSeF GET /x: HTTP 502", apiError("GET", "/x", 502, []byte("<html>")).Error())
}

func TestDoReportsUnreachableServer(t *testing.T) {
	api := NewAPI(EnvTest, nil)
	api.BaseURL = "http://127.0.0.1:1"
	err := api.do(context.Background(), http.MethodGet, "/x", "", nil, nil)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "KSeF GET /x: "), err.Error())
}

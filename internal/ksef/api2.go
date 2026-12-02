package ksef

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// API is a client of the KSeF 2.0 API. It authenticates on the first call
// that needs it and refreshes the access token once when KSeF answers 401
type API struct {
	BaseURL string
	HTTP    *http.Client
	Auth    Authenticator

	// Now and Sleep are the clock and the pause between polls; tests replace them
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error

	tokens *Tokens
	keys   []PublicKeyCertificate
}

// Tokens are the access and refresh tokens of an authenticated session
type Tokens struct {
	Access  TokenInfo `json:"accessToken"`
	Refresh TokenInfo `json:"refreshToken"`
}

// TokenInfo is a JWT and its expiry
type TokenInfo struct {
	Token      string    `json:"token"`
	ValidUntil time.Time `json:"validUntil"`
}

// NewAPI returns a client for env that authenticates with auth
func NewAPI(env Environment, auth Authenticator) *API {
	return &API{
		BaseURL: env.APIBaseURL(),
		HTTP:    &http.Client{Timeout: 60 * time.Second},
		Auth:    auth,
		Now:     time.Now,
		Sleep:   sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// APIError is an error answer of KSeF; find it with errors.As
type APIError struct {
	// Status is the HTTP status
	Status int
	// Code and Description are KSeF's first exception detail, when it gave one
	Code        int
	Description string
	Details     []string
}

// Error is the bare KSeF answer; the errors aga returns wrap it in a
// translated message
func (e *APIError) Error() string {
	return strings.TrimSpace(strconv.Itoa(e.Status) + " " + strconv.Itoa(e.Code) + " " + e.Description + " " + strings.Join(e.Details, "; "))
}

// problemDetails is the RFC 9457 error body some endpoints answer with
type problemDetails struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// exceptionResponse is the error body of the KSeF API
type exceptionResponse struct {
	Exception struct {
		ExceptionDetailList []struct {
			ExceptionCode        int      `json:"exceptionCode"`
			ExceptionDescription string   `json:"exceptionDescription"`
			Details              []string `json:"details"`
		} `json:"exceptionDetailList"`
	} `json:"exception"`
}

// do sends one request; bearer, when set, goes to the Authorization header.
// The JSON answer goes to out, which may be nil
func (a *API) do(ctx context.Context, method, path, bearer string, in, out any) error {
	data, err := a.doRaw(ctx, method, path, bearer, in)
	if err != nil {
		return err
	}
	return decodeAnswer(method, path, data, out)
}

// doXML sends an XML document without authorization; the JSON answer goes
// to out
func (a *API) doXML(ctx context.Context, method, path string, xml []byte, out any) error {
	data, err := a.send(ctx, method, path, "", "application/xml", xml)
	if err != nil {
		return err
	}
	return decodeAnswer(method, path, data, out)
}

// decodeAnswer reads a JSON answer into out, which may be nil
func decodeAnswer(method, path string, data []byte, out any) error {
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return i18n.Wrap(err, "KSeF %s %s: unexpected answer: %v", method, path, err)
	}
	return nil
}

// doRaw sends one request and returns the answer's body as it is
func (a *API) doRaw(ctx context.Context, method, path, bearer string, in any) ([]byte, error) {
	if in == nil {
		return a.send(ctx, method, path, bearer, "", nil)
	}
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	return a.send(ctx, method, path, bearer, "application/json", data)
}

// send sends one request with a body of contentType (none when it is empty)
// and returns the answer's body as it is
func (a *API) send(ctx context.Context, method, path, bearer, contentType string, payload []byte) ([]byte, error) {
	var body io.Reader
	if contentType != "" {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, i18n.Wrap(err, "KSeF %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, i18n.Wrap(err, "KSeF %s %s: %v", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, apiError(method, path, resp.StatusCode, data)
	}
	return data, nil
}

func apiError(method, path string, status int, body []byte) error {
	e := &APIError{Status: status}
	var resp exceptionResponse
	var problem problemDetails
	switch {
	case json.Unmarshal(body, &resp) == nil && len(resp.Exception.ExceptionDetailList) > 0:
		d := resp.Exception.ExceptionDetailList[0]
		e.Code, e.Description, e.Details = d.ExceptionCode, d.ExceptionDescription, d.Details
	case json.Unmarshal(body, &problem) == nil && (problem.Title != "" || problem.Detail != ""):
		e.Description = strings.TrimSpace(problem.Title + " " + problem.Detail)
	}
	switch status {
	case http.StatusUnauthorized:
		return i18n.Wrap(e, "KSeF %s %s: not authorized (HTTP 401)", method, path)
	case http.StatusForbidden:
		if strings.HasPrefix(path, "/sessions/") {
			// KSeF test answers a token that may only read so when a send
			// opens its session (POST /sessions/online)
			return i18n.Wrap(e, "KSeF %s %s: the KSeF token may not send invoices (HTTP 403): a token that may only read cannot issue; aga ksef config stores another", method, path)
		}
		return i18n.Wrap(e, "KSeF %s %s: the KSeF token lacks a permission for this (HTTP 403); aga ksef config stores another", method, path)
	case http.StatusTooManyRequests:
		return i18n.Wrap(e, "KSeF %s %s: too many requests (HTTP 429); try again in a minute", method, path)
	}
	if e.Description != "" {
		return i18n.Wrap(e, "KSeF %s %s: HTTP %d, %d %s %s", method, path, status, e.Code, e.Description, strings.Join(e.Details, "; "))
	}
	return i18n.Wrap(e, "KSeF %s %s: HTTP %d", method, path, status)
}

// statusOf returns the HTTP status behind err, or 0
func statusOf(err error) int {
	var e *APIError
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// call sends an authenticated request: it authenticates first when needed and,
// when KSeF answers 401, refreshes the access token (or authenticates again)
// and retries once
func (a *API) call(ctx context.Context, method, path string, in, out any) error {
	if a.tokens == nil {
		if err := a.authenticate(ctx); err != nil {
			return err
		}
	}
	err := a.do(ctx, method, path, a.tokens.Access.Token, in, out)
	if statusOf(err) != http.StatusUnauthorized {
		return err
	}
	if rerr := a.refresh(ctx); rerr != nil {
		if aerr := a.authenticate(ctx); aerr != nil {
			return aerr
		}
	}
	return a.do(ctx, method, path, a.tokens.Access.Token, in, out)
}

// callRaw is call for an answer that is not JSON, such as an UPO
func (a *API) callRaw(ctx context.Context, method, path string) ([]byte, error) {
	if a.tokens == nil {
		if err := a.authenticate(ctx); err != nil {
			return nil, err
		}
	}
	data, err := a.doRaw(ctx, method, path, a.tokens.Access.Token, nil)
	if statusOf(err) != http.StatusUnauthorized {
		return data, err
	}
	if rerr := a.refresh(ctx); rerr != nil {
		if aerr := a.authenticate(ctx); aerr != nil {
			return nil, aerr
		}
	}
	return a.doRaw(ctx, method, path, a.tokens.Access.Token, nil)
}

func (a *API) authenticate(ctx context.Context) error {
	if a.Auth == nil {
		return i18n.NewError("KSeF: no credentials to authenticate with")
	}
	tokens, err := a.Auth.Authenticate(ctx, a)
	if err != nil {
		return err
	}
	a.tokens = &tokens
	return nil
}

// refresh gets a new access token with the refresh token
func (a *API) refresh(ctx context.Context) error {
	var resp struct {
		AccessToken TokenInfo `json:"accessToken"`
	}
	if err := a.do(ctx, http.MethodPost, "/auth/token/refresh", a.tokens.Refresh.Token, nil, &resp); err != nil {
		return err
	}
	a.tokens.Access = resp.AccessToken
	return nil
}

// PublicKeys returns the MF public key certificates, fetched once
func (a *API) PublicKeys(ctx context.Context) ([]PublicKeyCertificate, error) {
	if a.keys == nil {
		var certs []PublicKeyCertificate
		if err := a.do(ctx, http.MethodGet, "/security/public-key-certificates", "", nil, &certs); err != nil {
			return nil, err
		}
		a.keys = certs
	}
	return a.keys, nil
}

// publicKey is the current RSA key for usage and its id
func (a *API) publicKey(ctx context.Context, usage string) (*rsaKey, error) {
	certs, err := a.PublicKeys(ctx)
	if err != nil {
		return nil, err
	}
	key, id, err := pickCertificate(certs, usage, a.Now())
	if err != nil {
		return nil, err
	}
	return &rsaKey{key: key, id: id}, nil
}

// pollSchedule is how long to wait before each next poll; the last pause
// repeats
var pollSchedule = []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 3 * time.Second, 5 * time.Second}

// poll calls check until it reports done, an error, or limit passes
func (a *API) poll(ctx context.Context, limit time.Duration, check func() (bool, error)) error {
	deadline := a.Now().Add(limit)
	for i := 0; ; i++ {
		done, err := check()
		if err != nil || done {
			return err
		}
		if !a.Now().Before(deadline) {
			return errPollTimeout
		}
		wait := pollSchedule[min(i, len(pollSchedule)-1)]
		if err := a.Sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// errPollTimeout means KSeF did not finish within the polling limit
var errPollTimeout = i18n.NewError("KSeF did not finish in time")
